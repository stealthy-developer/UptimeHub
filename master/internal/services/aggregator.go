package services

import (
	"context"
	"log"
	"math"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// AggregatorService computes hourly/daily uptime aggregations, sums up older
// check results and prunes the oldest ones
type AggregatorService struct {
	db            *gorm.DB
	retentionDays int
	rawDays       int
	wg            sync.WaitGroup
}

// NewAggregatorService creates a new AggregatorService. Every check result is
// kept for rawDays full days, then summed up (see summary.go) until it is
// retentionDays old. Aggregations are kept forever.
func NewAggregatorService(db *gorm.DB, retentionDays, rawDays int) *AggregatorService {
	if retentionDays < 1 {
		retentionDays = 90
	}
	if rawDays < 1 {
		rawDays = 1
	}
	return &AggregatorService{db: db, retentionDays: retentionDays, rawDays: rawDays}
}

// Start begins the periodic aggregation workers. They stop when ctx is
// cancelled; Wait blocks until they have finished their current run.
func (s *AggregatorService) Start(ctx context.Context) {
	// Hourly stats every hour; today's daily stats hourly too, so a new
	// install doesn't show an empty status page until midnight
	s.every(ctx, time.Hour, func() { s.aggregate("hourly", time.Hour) })
	s.every(ctx, time.Hour, func() { s.aggregate("daily", 24*time.Hour) })
	// Once per start: correct past days from the raw results. Only after
	// that are old results summed up, now and every hour.
	rebuilt := false
	s.every(ctx, time.Hour, func() {
		if !rebuilt {
			s.rebuildHistory(ctx, time.Now().UTC())
			rebuilt = true
		}
		s.summarizeOldChecks(ctx, time.Now().UTC())
	})
	// Prune check results past the retention window once a day
	s.every(ctx, 24*time.Hour, s.pruneCheckResults)
	log.Println("📊 Aggregation workers started")
}

// Wait blocks until all workers have stopped
func (s *AggregatorService) Wait() {
	s.wg.Wait()
}

// every runs fn now and then every interval until ctx is cancelled
func (s *AggregatorService) every(ctx context.Context, interval time.Duration, fn func()) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		fn()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				fn()
			}
		}
	}()
}

func (s *AggregatorService) pruneCheckResults() {
	cutoff := time.Now().UTC().AddDate(0, 0, -s.retentionDays)
	for _, old := range []struct {
		model interface{}
		where string
		what  string
	}{
		{&models.CheckResult{}, "checked_at < ?", "check results"},
		{&models.CheckSummary{}, "period_start < ?", "check summaries"},
		{&models.Change{}, "happened_at < ?", "changes"},
		{&models.AlertLog{}, "created_at < ?", "sent alerts"},
	} {
		result := s.db.Where(old.where, cutoff).Delete(old.model)
		if result.Error != nil {
			log.Printf("⚠️  Pruning %s failed: %v", old.what, result.Error)
		} else if result.RowsAffected > 0 {
			log.Printf("🧹 Pruned %d %s older than %d days", result.RowsAffected, old.what, s.retentionDays)
		}
	}
	if err := database.FreeSpace(s.db); err != nil {
		log.Printf("⚠️  Giving free space in the database file back failed: %v", err)
	}
}

func (s *AggregatorService) aggregate(periodType string, period time.Duration) {
	// Aggregate the previous complete period and the current partial one, so
	// the status page reflects data as soon as checks start flowing
	now := time.Now().UTC()
	var currentStart time.Time

	switch periodType {
	case "hourly":
		currentStart = now.Truncate(time.Hour)
	case "daily":
		currentStart = startOfDay(now)
	}

	s.aggregatePeriod(periodType, currentStart.Add(-period), currentStart)
	s.aggregatePeriod(periodType, currentStart, currentStart.Add(period))
}

func (s *AggregatorService) aggregatePeriod(periodType string, start, end time.Time) {
	var services []models.Service
	if err := s.db.Find(&services).Error; err != nil {
		log.Printf("⚠️  Aggregation failed: %v", err)
		return
	}
	for _, svc := range services {
		if err := s.aggregateService(svc, periodType, start, end); err != nil {
			log.Printf("⚠️  Aggregation of %s failed: %v", svc.Name, err)
		}
	}
}

// periodStats is what one service's check results add up to in a period
type periodStats struct {
	Total       int
	Successful  int
	AvgResponse float64 // of the successful checks: a failed one only took until it gave up
	Covered     float64 // seconds the checks say something about
	Up          float64 // seconds of those that the service was up
}

// periodStatsSQL adds up a service's checks in a period. A check speaks for
// the time until the next one, because failing services are checked more
// often than healthy ones: counting checks instead of time would make every
// outage look longer than it was. A check speaks for at most @reach seconds,
// so time without checks (agent offline) counts neither as up nor as down.
//
// Times are in seconds since 1970; see package dialect for EPOCH.
const periodStatsSQL = `
SELECT COUNT(*) FILTER (WHERE at >= @start) AS total,
       COUNT(*) FILTER (WHERE at >= @start AND is_up) AS successful,
       CAST(COALESCE(AVG(response_time) FILTER (WHERE at >= @start AND is_up), 0) AS double precision) AS avg_response,
       COALESCE(SUM(seconds), 0) AS covered,
       COALESCE(SUM(seconds) FILTER (WHERE is_up), 0) AS up
FROM (
    SELECT at, is_up, response_time,
           GREATEST(0, LEAST(COALESCE(next_at, @end), at + @reach, @end) - GREATEST(at, @start)) AS seconds
    FROM (
        SELECT EPOCH(checked_at) AS at, is_up, response_time,
               LEAD(EPOCH(checked_at)) OVER (ORDER BY checked_at) AS next_at
        FROM check_results
        WHERE service_id = @service AND checked_at >= @from AND checked_at < @to
    ) checks
) weighted`

// minReach is the shortest time a check speaks for when none follows it
const minReach = time.Minute

// checkReach returns how long a check speaks for when none follows it: two
// check intervals, so one late or lost result leaves no gap
func checkReach(checkInterval int) time.Duration {
	reach := 2 * time.Duration(checkInterval) * time.Second
	if reach < minReach {
		return minReach
	}
	return reach
}

// uptimePct returns the uptime percentage, rounded to two decimals
func (p periodStats) uptimePct() float64 {
	pct := 0.0
	switch {
	case p.Covered > 0:
		pct = p.Up / p.Covered * 100
	case p.Total > 0:
		pct = float64(p.Successful) / float64(p.Total) * 100
	}
	return math.Round(pct*100) / 100
}

// add puts the numbers of another part of the period on top
func (p periodStats) add(part periodStats) periodStats {
	if good := p.Successful + part.Successful; good > 0 {
		p.AvgResponse = (p.AvgResponse*float64(p.Successful) + part.AvgResponse*float64(part.Successful)) / float64(good)
	}
	p.Total += part.Total
	p.Successful += part.Successful
	p.Covered += part.Covered
	p.Up += part.Up
	return p
}

// span is the time from Start until End
type span struct{ Start, End time.Time }

// outside returns the parts of a period that are in none of the windows,
// which are ordered by their start
func outside(windows []models.MaintenanceWindow, start, end time.Time) []span {
	var out []span
	for _, w := range windows {
		if w.ScheduledStart.After(start) {
			out = append(out, span{start, earlier(w.ScheduledStart, end)})
		}
		if w.ScheduledEnd.After(start) {
			start = w.ScheduledEnd
		}
		if !start.Before(end) {
			return out
		}
	}
	return append(out, span{start, end})
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// loadPeriodStats adds up a service's checks between two moments. Planned
// maintenance is left out: it counts neither as up nor as down.
func loadPeriodStats(db *gorm.DB, svc models.Service, start, end time.Time) (periodStats, error) {
	// A running period only counts up to now
	end = earlier(end, time.Now().UTC())
	reach := checkReach(svc.CheckInterval)

	var windows []models.MaintenanceWindow
	if err := windowCoversService(db, svc.ID).Where("scheduled_start < ? AND scheduled_end > ?", end, start).
		Order("scheduled_start").Find(&windows).Error; err != nil {
		return periodStats{}, err
	}

	var all periodStats
	for _, part := range outside(windows, start, end) {
		var stats periodStats
		if err := db.Raw(dialect.SQL(db, periodStatsSQL), map[string]interface{}{
			"service": svc.ID,
			"start":   epoch(part.Start),
			"end":     epoch(part.End),
			"from":    part.Start.Add(-reach), // the check before the period covers its first moments
			"to":      part.End,
			"reach":   reach.Seconds(),
		}).Scan(&stats).Error; err != nil {
			return periodStats{}, err
		}
		all = all.add(stats)
	}
	return all, nil
}

// epoch returns t the way EPOCH does in a query
func epoch(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }

// UptimeSince returns a service's uptime percentage from start until now,
// worked out from its check results, or nil when it wasn't checked
func UptimeSince(db *gorm.DB, svc models.Service, start time.Time) (*float64, error) {
	stats, err := loadPeriodStats(db, svc, start, time.Now().UTC())
	if err != nil || stats.Total == 0 {
		return nil, err
	}
	pct := stats.uptimePct()
	return &pct, nil
}

func (s *AggregatorService) aggregateService(svc models.Service, periodType string, start, end time.Time) error {
	stats, err := loadPeriodStats(s.db, svc, start, end)
	if err != nil {
		return err
	}
	if stats.Total == 0 {
		return nil
	}

	agg := models.UptimeAggregation{
		ServiceID:     svc.ID,
		PeriodStart:   start,
		PeriodEnd:     end,
		PeriodType:    periodType,
		TotalChecks:   stats.Total,
		Successful:    stats.Successful,
		UptimePct:     stats.uptimePct(),
		AvgResponseMs: int(stats.AvgResponse),
	}

	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "service_id"}, {Name: "period_start"}, {Name: "period_type"}},
		DoUpdates: clause.AssignmentColumns([]string{"period_end", "total_checks", "successful", "uptime_pct", "avg_response_ms"}),
	}).Create(&agg).Error
}

// rebuildHistory recomputes the daily uptime of past days that still have
// all their raw check results. Days stored by versions before 0.1.1 counted
// checks instead of time and showed too little uptime. The last two days
// belong to the hourly run.
func (s *AggregatorService) rebuildHistory(ctx context.Context, now time.Time) {
	today := startOfDay(now)

	var services []models.Service
	if err := s.db.Find(&services).Error; err != nil {
		log.Printf("⚠️  Rebuilding uptime history failed: %v", err)
		return
	}
	for _, svc := range services {
		oldest, err := s.oldestFullDay(svc, today)
		if err != nil {
			log.Printf("⚠️  Rebuilding uptime history of %s failed: %v", svc.Name, err)
			continue
		}
		for day := today.AddDate(0, 0, -2); !day.Before(oldest); day = day.AddDate(0, 0, -1) {
			if ctx.Err() != nil {
				return
			}
			if err := s.aggregateService(svc, "daily", day, day.AddDate(0, 0, 1)); err != nil {
				log.Printf("⚠️  Rebuilding uptime history of %s failed: %v", svc.Name, err)
				break
			}
		}
	}
	log.Println("📊 Uptime history rebuilt from check results")
}

// oldestFullDay returns the first day of which all of a service's raw check
// results are still there
func (s *AggregatorService) oldestFullDay(svc models.Service, today time.Time) (time.Time, error) {
	var have struct{ FirstCheck, LastSummary *time.Time }
	if err := s.db.Raw(`
		SELECT (SELECT MIN(checked_at) FROM check_results WHERE service_id = @service) AS first_check,
		       (SELECT MAX(period_start) FROM check_summaries WHERE service_id = @service) AS last_summary`,
		map[string]interface{}{"service": svc.ID}).Scan(&have).Error; err != nil {
		return time.Time{}, err
	}
	if have.FirstCheck == nil {
		return today, nil
	}
	// The day the retention cutoff falls in is already partly deleted
	oldest := today.AddDate(0, 0, -s.retentionDays+1)
	if first := startOfDay(*have.FirstCheck); first.After(oldest) {
		oldest = first
	}
	// Results that arrive late for a summed-up day are not the whole day
	if have.LastSummary != nil {
		if next := startOfDay(*have.LastSummary).AddDate(0, 0, 1); next.After(oldest) {
			oldest = next
		}
	}
	return oldest, nil
}

// startOfDay returns midnight UTC of the day t is in
func startOfDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
