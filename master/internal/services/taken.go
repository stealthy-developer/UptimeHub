package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// ErrIncidentOver is the answer to looking after an incident that is resolved
var ErrIncidentOver = errors.New("the incident is resolved")

// TakeIncident notes that somebody looks after an open incident, and after all
// others of the same outage. An empty name means that nobody does any more. It
// returns what to tell the team; nil when that is nothing new.
func TakeIncident(db *gorm.DB, id uuid.UUID, name string, now time.Time) (*models.Incident, error) {
	var alert *models.Incident
	err := db.Transaction(func(tx *gorm.DB) error {
		var incident models.Incident
		if err := tx.Preload("Service").First(&incident, "id = ?", id).Error; err != nil {
			return err
		}
		if incident.ResolvedAt != nil {
			return ErrIncidentOver
		}
		if incident.TakenBy == name {
			return nil
		}
		query := func() *gorm.DB {
			if incident.OutageID == nil {
				return tx.Model(&models.Incident{}).Where("id = ?", id)
			}
			return tx.Model(&models.Incident{}).Where("outage_id = ? AND resolved_at IS NULL", *incident.OutageID)
		}
		var together int64
		if err := query().Count(&together).Error; err != nil {
			return err
		}
		updates := map[string]interface{}{"taken_by": name, "taken_at": now}
		if name == "" {
			// Everybody hears it now, so reminders start over from here
			updates["taken_at"], updates["reminded_at"], updates["reminders"] = nil, now, 0
		}
		if err := query().Updates(updates).Error; err != nil {
			return err
		}
		alert = takenAlert(incident, name, together, now)
		return nil
	})
	return alert, err
}

// takenAlert tells the team who looks after an incident now
func takenAlert(incident models.Incident, name string, together int64, now time.Time) *models.Incident {
	what := incident.Title
	switch {
	case together > 1:
		what = fmt.Sprintf("%d services are down", together)
	case incident.Service != nil && !incident.IsManual:
		what = incident.Service.Name + " is down"
	}
	alert := &models.Incident{
		ID:        incident.ID,
		Title:     name + " is on it: " + what,
		Status:    "identified", // yellow, and not a new outage
		Severity:  incident.Severity,
		StartedAt: now,
		Link:      "/admin/incidents",
	}
	if name == "" {
		alert.Title = incident.TakenBy + " is not on it any more: " + what
		alert.Status = "investigating"
		alert.Description = "Nobody looks after it right now."
	}
	return alert
}

// takenOutage returns an open incident of an outage that somebody looks after,
// or an empty one. They look after what fails later in that outage too.
func takenOutage(tx *gorm.DB, outage uuid.UUID) (models.Incident, error) {
	var incident models.Incident
	err := tx.Where("outage_id = ? AND resolved_at IS NULL AND taken_by <> ''", outage).Order("taken_at DESC").Limit(1).Find(&incident).Error
	return incident, err
}
