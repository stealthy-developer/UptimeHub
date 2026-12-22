package services

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// heldBackGrace is how long after a maintenance window ends an outage that
// started during the window still gets its incident opened.
const heldBackGrace = 15 * time.Minute

// windowCoversService matches maintenance windows that apply to a service.
// A window with no services listed applies to every service.
func windowCoversService(db *gorm.DB, id uuid.UUID) *gorm.DB {
	return db.Where(dialect.SQL(db, "COVERS(service_ids, ?)"), id)
}

// InMaintenance reports whether the service is inside an active maintenance
// window at the given time. While it is, outages don't open incidents or
// send alerts.
func InMaintenance(db *gorm.DB, serviceID uuid.UUID, at time.Time) bool {
	var count int64
	err := windowCoversService(db, serviceID).Model(&models.MaintenanceWindow{}).
		Where("scheduled_start <= ? AND scheduled_end > ?", at, at).
		Count(&count).Error
	return err == nil && count > 0
}

// openHeldBackIncident opens the incident for a service that went down during
// a maintenance window and is still down now that the window has ended.
func (s *MonitorService) openHeldBackIncident(service *models.Service, now time.Time) {
	var window models.MaintenanceWindow
	err := windowCoversService(s.db, service.ID).
		Where("scheduled_end <= ? AND scheduled_end > ?", now, now.Add(-heldBackGrace)).
		Order("scheduled_end DESC").
		First(&window).Error
	if err != nil {
		return // no window ended recently, so nothing was held back
	}

	// An incident opened since the window started (even one an admin has
	// resolved) means this outage was already handled.
	var since int64
	s.db.Model(&models.Incident{}).
		Where("service_id = ? AND is_manual = false AND started_at >= ?", service.ID, window.ScheduledStart).
		Count(&since)
	if since > 0 {
		return
	}
	s.createAutoIncident(service)
}
