package services

import (
	"context"
	"log"
	"math"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// AggregatorService computes hourly/daily uptime aggregations and prunes
// old raw check results
type AggregatorService struct {
	db            *gorm.DB
	retentionDays int
	wg            sync.WaitGroup
}

// NewAggregatorService creates a new AggregatorService. retentionDays controls
// how long raw check results are kept (aggregations are kept forever).
func NewAggregatorService(db *gorm.DB, retentionDays int) *AggregatorService {
	if retentionDays < 1 {
		retentionDays = 90
	}
	return &AggregatorService{db: db, retentionDays: retentionDays}
}

// Start begins the periodic aggregation workers. They stop when ctx is
// cancelled; Wait blocks until they have finished their current run.
func (s *AggregatorService) Start(ctx context.Context) {
	// Hourly stats every hour; today's daily stats hourly too, so a new
	// install doesn't show an empty status page until midnight
	s.every(ctx, time.Hour, func() { s.aggregate("hourly", time.Hour) })
	s.every(ctx, time.Hour, func() { s.aggregate("daily", 24*time.Hour) })
	// Once per start: correct past days from the raw results
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.rebuildHistory(ctx, time.Now().UTC())
	}()
	// Prune raw check results past the retention window once a day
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
	result := s.db.Where("checked_at < ?", cutoff).Delete(&models.CheckResult{})
	if result.Error != nil {
		log.Printf("⚠️  Check result retention failed: %v", result.Error)
	} else if result.RowsAffected > 0 {
		log.Printf("🧹 Pruned %d check results older than %d days", result.RowsAffected, s.retentionDays)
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
		currentStart = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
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
	AvgResponse float64
	Covered     float64 // seconds the checks say something about
	Up          float64 // seconds of those that the service was up
}

// periodStatsSQL adds up a service's checks in a period. A check speaks for
// the time until the next one, because failing services are checked more
// often than healthy ones: counting checks instead of time would make every
// outage look longer than it was. A check speaks for at most @reach seconds,
// so time without checks (agent offline) counts neither as up nor as down.
const periodStatsSQL = `
SELECT COUNT(*) FILTER (WHERE checked_at >= @start) AS total,
       COUNT(*) FILTER (WHERE checked_at >= @start AND is_up) AS successful,
       COALESCE(AVG(response_time) FILTER (WHERE checked_at >= @start), 0)::float8 AS avg_response,
       COALESCE(SUM(seconds), 0) AS covered,
       COALESCE(SUM(seconds) FILTER (WHERE is_up), 0) AS up
FROM (
    SELECT checked_at, is_up, response_time,
           GREATEST(0, EXTRACT(EPOCH FROM
               LEAST(next_at, checked_at + make_interval(secs => @reach), @end) - GREATEST(checked_at, @start)
           ))::float8 AS seconds
    FROM (
        SELECT checked_at, is_up, response_time,
               LEAD(checked_at) OVER (ORDER BY checked_at) AS next_at
        FROM check_results
        WHERE service_id = @service AND checked_at >= @from AND checked_at < @end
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

// loadPeriodStats adds up a service's checks between two moments
func loadPeriodStats(db *gorm.DB, svc models.Service, start, end time.Time) (periodStats, error) {
	// A running period only counts up to now
	if now := time.Now().UTC(); now.Before(end) {
		end = now
	}
	reach := checkReach(svc.CheckInterval)

	var stats periodStats
	err := db.Raw(periodStatsSQL, map[string]interface{}{
		"service": svc.ID,
		"start":   start,
		"end":     end,
		"from":    start.Add(-reach), // the check before the period covers its first moments
		"reach":   reach.Seconds(),
	}).Scan(&stats).Error
	return stats, err
}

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
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// The day the retention cutoff falls in is already partly deleted
	oldest := today.AddDate(0, 0, -s.retentionDays+1)

	var services []models.Service
	if err := s.db.Find(&services).Error; err != nil {
		log.Printf("⚠️  Rebuilding uptime history failed: %v", err)
		return
	}
	for _, svc := range services {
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
