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

// TeamNews is a message to the team about these services; none when it is about
// an incident that belongs to no service. Write writes it for some of them.
type TeamNews struct {
	Services []models.Service
	Write    func([]models.Service) *models.Incident
}

// TakeIncident notes that somebody looks after an open incident, and after all
// others of the same outage. An empty name means that nobody does any more. It
// returns what to tell the team; nil when that is nothing new.
func TakeIncident(db *gorm.DB, id uuid.UUID, name string, now time.Time) (*TeamNews, error) {
	var news *TeamNews
	err := db.Transaction(func(tx *gorm.DB) error {
		var incident models.Incident
		if err := tx.First(&incident, "id = ?", id).Error; err != nil {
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
		svcs := []models.Service{}
		if err := tx.Where("id IN (?)", query().Select("service_id")).Order("name").Find(&svcs).Error; err != nil {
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
		news = &TeamNews{Services: svcs, Write: func(svcs []models.Service) *models.Incident { return takenAlert(incident, name, svcs, now) }}
		return nil
	})
	return news, err
}

// takenAlert tells the team who looks after an incident now, and with it after
// these services
func takenAlert(incident models.Incident, name string, svcs []models.Service, now time.Time) *models.Incident {
	what := incident.Title
	switch {
	case len(svcs) > 1:
		what = fmt.Sprintf("%d services are down", len(svcs))
	case len(svcs) == 1 && !incident.IsManual:
		what = svcs[0].Name + " is down"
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
