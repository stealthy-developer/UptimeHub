package services

import (
	"context"
	"log"
	"math"
	"sync"
	"time"

	"gorm.io/gorm"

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
	// Get all services
	var services []models.Service
	s.db.Find(&services)

	for _, svc := range services {
		var totalChecks int64
		var successfulChecks int64
		var avgResponseTime float64

		s.db.Model(&models.CheckResult{}).
			Where("service_id = ? AND checked_at >= ? AND checked_at < ?", svc.ID, start, end).
			Count(&totalChecks)

		if totalChecks == 0 {
			continue
		}

		s.db.Model(&models.CheckResult{}).
			Where("service_id = ? AND checked_at >= ? AND checked_at < ? AND is_up = true", svc.ID, start, end).
			Count(&successfulChecks)

		s.db.Model(&models.CheckResult{}).
			Where("service_id = ? AND checked_at >= ? AND checked_at < ?", svc.ID, start, end).
			Select("COALESCE(AVG(response_time), 0)").
			Row().Scan(&avgResponseTime)

		uptimePct := float64(successfulChecks) / float64(totalChecks) * 100
		uptimePct = math.Round(uptimePct*100) / 100

		agg := models.UptimeAggregation{
			ServiceID:     svc.ID,
			PeriodStart:   start,
			PeriodEnd:     end,
			PeriodType:    periodType,
			TotalChecks:   int(totalChecks),
			Successful:    int(successfulChecks),
			UptimePct:     uptimePct,
			AvgResponseMs: int(avgResponseTime),
		}

		// Upsert: insert or update if exists
		s.db.Where(
			"service_id = ? AND period_start = ? AND period_type = ?",
			svc.ID, start, periodType,
		).Assign(agg).FirstOrCreate(&agg)
	}
}
