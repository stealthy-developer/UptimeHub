package services

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// How often maintenance comes back
const (
	Daily   = "daily"
	Weekly  = "weekly"
	Monthly = "monthly"
)

// SetUpMaintenance checks the times of a maintenance window, and prepares one
// that repeats
func SetUpMaintenance(w *models.MaintenanceWindow) error {
	if !w.ScheduledEnd.After(w.ScheduledStart) {
		return errors.New("scheduled_end must be after scheduled_start")
	}
	if w.Repeats == "" {
		w.RepeatDay, w.TimeZone = 0, ""
		return nil
	}
	longest, ok := map[string]time.Duration{Daily: 24 * time.Hour, Weekly: 7 * 24 * time.Hour, Monthly: 28 * 24 * time.Hour}[w.Repeats]
	if !ok {
		return errors.New("repeats must be daily, weekly, monthly or empty")
	}
	if w.ScheduledEnd.Sub(w.ScheduledStart) >= longest {
		return errors.New("maintenance must be over before it comes back")
	}
	if w.TimeZone == "" {
		w.TimeZone = "UTC"
	}
	zone, err := time.LoadLocation(w.TimeZone)
	if err != nil || w.TimeZone == "Local" {
		return errors.New("time_zone must be a name such as Europe/Berlin")
	}
	w.RepeatDay = w.ScheduledStart.In(zone).Day()
	return nil
}

// nextTime returns the next start of maintenance that repeats: the same time
// on the clock, also when daylight saving time begins or ends in between
func nextTime(w models.MaintenanceWindow, zone *time.Location) time.Time {
	at := w.ScheduledStart.In(zone)
	year, month, day := at.Date()
	switch w.Repeats {
	case Weekly:
		day += 7
	case Monthly:
		month++
		// Day 0 of the month after is the last one of this month
		day = min(max(w.RepeatDay, 1), time.Date(year, month+1, 0, 0, 0, 0, 0, zone).Day())
	default:
		day++
	}
	return time.Date(year, month, day, at.Hour(), at.Minute(), at.Second(), 0, zone)
}

// RepeatMaintenance moves maintenance that repeats on to its next time
type RepeatMaintenance struct {
	db       *gorm.DB
	keepDays int
}

// NewRepeatMaintenance creates it. Past times are kept for as many days as
// check results, because uptime can't be worked out again after that.
func NewRepeatMaintenance(db *gorm.DB, keepDays int) *RepeatMaintenance {
	return &RepeatMaintenance{db: db, keepDays: keepDays}
}

// Start moves them on until ctx is cancelled
func (r *RepeatMaintenance) Start(ctx context.Context) {
	go func() {
		for {
			if err := r.moveOn(time.Now()); err != nil {
				log.Printf("⚠️  Planning the next maintenance failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
			}
		}
	}()
}

func (r *RepeatMaintenance) moveOn(now time.Time) error {
	var over []models.MaintenanceWindow
	if err := r.db.Where("repeats <> '' AND scheduled_end <= ?", now).Find(&over).Error; err != nil {
		return err
	}
	for _, w := range over {
		zone, err := time.LoadLocation(w.TimeZone)
		if err != nil {
			zone = time.UTC
		}
		past, length := w, w.ScheduledEnd.Sub(w.ScheduledStart)
		past.ID, past.RepeatOf, past.Repeats, past.TimeZone, past.RepeatDay = uuid.New(), &w.ID, "", "", 0
		past.ServiceIDs = slices.Clone(w.ServiceIDs)
		if past.MailedAt == nil {
			past.MailedAt = &now // visitors don't get news of what is over
		}
		// Times that went by while UptimeHub was off have nothing to leave out
		for !w.ScheduledEnd.After(now) {
			w.ScheduledStart = nextTime(w, zone)
			w.ScheduledEnd = w.ScheduledStart.Add(length)
		}
		if err := r.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&past).Error; err != nil {
				return err
			}
			// Only if nobody changed it in the meantime
			moved := tx.Model(&models.MaintenanceWindow{}).Where("id = ? AND scheduled_end = ?", w.ID, past.ScheduledEnd).
				Updates(map[string]interface{}{"scheduled_start": w.ScheduledStart, "scheduled_end": w.ScheduledEnd})
			if moved.Error == nil && moved.RowsAffected == 0 {
				return tx.Delete(&models.MaintenanceWindow{}, "id = ?", past.ID).Error
			}
			return moved.Error
		}); err != nil {
			return err
		}
	}
	return r.db.Where("repeat_of IS NOT NULL AND scheduled_end < ?", now.AddDate(0, 0, -r.keepDays)).
		Delete(&models.MaintenanceWindow{}).Error
}

// AnnouncedFrom returns from when on visitors see a maintenance window. One
// that comes back every day would be there all the time, so it only shows
// while it runs, and a weekly or monthly one a day before.
func AnnouncedFrom(w models.MaintenanceWindow) time.Time {
	switch w.Repeats {
	case "":
		return time.Time{}
	case Daily:
		return w.ScheduledStart
	default:
		return w.ScheduledStart.Add(-24 * time.Hour)
	}
}
