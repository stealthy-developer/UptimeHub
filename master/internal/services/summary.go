package services

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
)

// summarizePostgres replaces a service's check results in a period by one summary
// for every 15 minutes. It is a single statement, so a check is either
// still there or in a summary, never both or neither, whatever interrupts it.
// Results that arrive late are added to the summary that is already there.
const summarizePostgres = `
WITH old AS (
    DELETE FROM check_results
    WHERE service_id = @service AND checked_at >= @start AND checked_at < @end
    RETURNING service_id, checked_at, is_up, response_time
)
INSERT INTO check_summaries (service_id, period_start, total_ms, checks, failures, max_ms)
SELECT service_id, to_timestamp(floor(EXTRACT(EPOCH FROM checked_at) / 900) * 900),
       COALESCE(SUM(response_time) FILTER (WHERE is_up), 0),
       COUNT(*),
       COUNT(*) FILTER (WHERE NOT is_up),
       MAX(response_time) FILTER (WHERE is_up)
FROM old GROUP BY 1, 2
ON CONFLICT (service_id, period_start) DO UPDATE SET
    total_ms = check_summaries.total_ms + EXCLUDED.total_ms,
    checks   = check_summaries.checks + EXCLUDED.checks,
    failures = check_summaries.failures + EXCLUDED.failures,
    max_ms   = GREATEST(check_summaries.max_ms, EXCLUDED.max_ms)`

// summarizeSQLite does the same in two statements, which have to run in one
// transaction: SQLite can't insert what a DELETE returns.
var summarizeSQLite = []string{`
INSERT INTO check_summaries (service_id, period_start, total_ms, checks, failures, max_ms)
SELECT service_id, strftime('%Y-%m-%d %H:%M:%S', unixepoch(checked_at) / 900 * 900, 'unixepoch') || '.000000+00:00',
       COALESCE(SUM(response_time) FILTER (WHERE is_up), 0),
       COUNT(*),
       COUNT(*) FILTER (WHERE NOT is_up),
       MAX(response_time) FILTER (WHERE is_up)
FROM check_results
WHERE service_id = @service AND checked_at >= @start AND checked_at < @end
GROUP BY 1, 2
ON CONFLICT (service_id, period_start) DO UPDATE SET
    total_ms = total_ms + excluded.total_ms,
    checks   = checks + excluded.checks,
    failures = failures + excluded.failures,
    max_ms   = MAX(COALESCE(max_ms, excluded.max_ms), COALESCE(excluded.max_ms, max_ms))`, `
DELETE FROM check_results
WHERE service_id = @service AND checked_at >= @start AND checked_at < @end`,
}

// summarizeOldChecks sums up check results from before the last rawDays full
// days. It goes service by service and day by day, so the first run after an
// upgrade, with months of results to go through, never holds the database for
// long and carries on where it stopped.
func (s *AggregatorService) summarizeOldChecks(ctx context.Context, now time.Time) {
	if s.rawDays >= s.retentionDays {
		return // every result is kept until it is pruned
	}
	// Whole days only, so the uptime of a day is always worked out from all
	// of its results or not at all
	cutoff := startOfDay(now).AddDate(0, 0, -s.rawDays)

	// Deleted services too: their results take up space just the same
	var ids []uuid.UUID
	if err := s.db.Raw("SELECT id FROM services").Scan(&ids).Error; err != nil {
		log.Printf("⚠️  Summing up old checks failed: %v", err)
		return
	}
	var total int64
	for _, id := range ids {
		n, err := summarizeService(ctx, s.db, id, cutoff)
		total += n
		if err != nil {
			log.Printf("⚠️  Summing up old checks of service %s failed: %v", id, err)
		}
		if ctx.Err() != nil {
			break
		}
	}
	if total > 0 {
		log.Printf("🗜️  Summed up the checks from before %s into %d 15-minute summaries", cutoff.Format("2006-01-02"), total)
	}
}

// summarizeService sums up one service's results from before cutoff and
// returns how many summaries it wrote
func summarizeService(ctx context.Context, db *gorm.DB, id uuid.UUID, cutoff time.Time) (int64, error) {
	var total int64
	for ctx.Err() == nil {
		var first struct{ At *time.Time }
		if err := db.Raw("SELECT MIN(checked_at) AS at FROM check_results WHERE service_id = ? AND checked_at < ?", id, cutoff).
			Scan(&first).Error; err != nil {
			return total, err
		}
		if first.At == nil {
			return total, nil
		}
		day := startOfDay(*first.At)
		n, err := summarizePeriod(db, id, day, day.AddDate(0, 0, 1))
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// summarizePeriod sums up one service's results between two moments and
// returns how many summaries it wrote
func summarizePeriod(db *gorm.DB, id uuid.UUID, start, end time.Time) (int64, error) {
	args := map[string]interface{}{"service": id, "start": start, "end": end}
	if !dialect.IsSQLite(db) {
		result := db.Exec(summarizePostgres, args)
		return result.RowsAffected, result.Error
	}
	var written int64
	err := db.Transaction(func(tx *gorm.DB) error {
		for i, stmt := range summarizeSQLite {
			result := tx.Exec(stmt, args)
			if result.Error != nil {
				return result.Error
			}
			if i == 0 {
				written = result.RowsAffected
			}
		}
		return nil
	})
	return written, err
}
