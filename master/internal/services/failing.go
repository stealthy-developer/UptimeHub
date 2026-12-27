package services

import (
	"time"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// mostFailing is how many failed checks in a row are looked at
const mostFailing = 1000

// failingSince returns when a service that is down now began to fail. That is
// earlier than its incident, which only opens after several failed checks.
// Planned maintenance doesn't count, and neither does an outage that people
// were told about before.
func failingSince(tx *gorm.DB, service *models.Service, now time.Time) (time.Time, error) {
	var recent []models.CheckResult
	if err := tx.Select("is_up", "checked_at").Where("service_id = ?", service.ID).
		Order("checked_at DESC").Limit(mostFailing).Find(&recent).Error; err != nil {
		return now, err
	}
	// Two checks can be as far apart as the interval and the time that one of
	// them takes when every try times out
	gap := checkReach(service.CheckInterval) + time.Duration(service.Retries+1)*time.Duration(service.Timeout)*time.Second
	since := now.Add(-failingFor(recent, gap))

	var windows []models.MaintenanceWindow
	if err := windowCoversService(tx, service.ID).Where("scheduled_end > ? AND scheduled_end <= ?", since, now).
		Order("scheduled_end DESC").Limit(1).Find(&windows).Error; err != nil {
		return now, err
	}
	if len(windows) > 0 {
		since = windows[0].ScheduledEnd
	}
	var before []models.Incident
	if err := tx.Where("service_id = ? AND is_manual = false AND resolved_at > ?", service.ID, since).
		Order("resolved_at DESC").Limit(1).Find(&before).Error; err != nil {
		return now, err
	}
	if len(before) > 0 {
		since = *before[0].ResolvedAt
	}
	if since.After(now) {
		return now, nil
	}
	return since, nil
}

// failingFor returns the time from the first to the last failed check in a
// row. checks are ordered newest first. It ends at a gap, because nobody knows
// how the service was then. Both times are by the clock of whoever checks.
func failingFor(checks []models.CheckResult, gap time.Duration) time.Duration {
	if len(checks) == 0 || checks[0].IsUp {
		return 0
	}
	first := checks[0].CheckedAt
	for _, check := range checks[1:] {
		if check.IsUp || first.Sub(check.CheckedAt) > gap {
			break
		}
		first = check.CheckedAt
	}
	return checks[0].CheckedAt.Sub(first)
}
