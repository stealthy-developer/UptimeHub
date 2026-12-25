package services

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

const (
	// maxReminders is how often people are reminded of one outage. Whoever
	// hasn't come after that needs another way to be reached, not more
	// messages.
	maxReminders = 3
	reminderLook = 30 * time.Second
)

// teamSender is a notifier.Service
type teamSender interface {
	NotifyTeam(svcs []models.Service, write func([]models.Service) *models.Incident)
}

// Reminders tells the team again about outages that nobody looks after: when
// people heard about one last this long ago, nobody said "I'm on it", and
// nobody has written what they found out.
type Reminders struct {
	db    *gorm.DB
	send  teamSender
	after time.Duration
}

// NewReminders creates the reminders; Start sends them
func NewReminders(db *gorm.DB, send teamSender, after time.Duration) *Reminders {
	return &Reminders{db: db, send: send, after: after}
}

// Start looks for such outages until ctx is cancelled
func (r *Reminders) Start(ctx context.Context) {
	if r.after <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(reminderLook)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := r.look(now); err != nil {
					log.Printf("⚠️  Looking for outages that nobody looks after failed: %v", err)
				}
			}
		}
	}()
}

// openOutage is what an outage has open right now
type openOutage struct {
	incidents []models.Incident // oldest first
	heard     time.Time         // when people heard about it last
	reminders int
	handled   bool // somebody looks after it
}

func (r *Reminders) look(now time.Time) error {
	var open []models.Incident
	if err := r.db.Where("is_manual = false AND resolved_at IS NULL AND outage_id IS NOT NULL").
		Preload("Service").Order("started_at").Find(&open).Error; err != nil || len(open) == 0 {
		return err
	}

	var ids []uuid.UUID
	var due []models.Incident
	last := true
	for _, outage := range byOutage(open) {
		if outage.handled || outage.heard.IsZero() || outage.reminders >= maxReminders || now.Sub(outage.heard) < r.after {
			continue
		}
		var down []models.Incident
		for _, i := range outage.incidents {
			// Not one that nobody can tell about, because its agent is offline
			if i.Service == nil || i.Service.Status != "down" {
				continue
			}
			quiet, err := InMaintenance(r.db, i.Service.ID, now)
			if err != nil {
				return err
			}
			if !quiet {
				down = append(down, i)
			}
		}
		if len(down) == 0 {
			continue
		}
		due = append(due, down...)
		last = last && outage.reminders+1 == maxReminders
		for _, i := range outage.incidents {
			ids = append(ids, i.ID)
		}
	}
	if len(due) == 0 {
		return nil
	}
	// Noted first, as SlowWarnings does: rather one reminder less than one
	// every 30 seconds when the database takes no changes
	if err := r.db.Model(&models.Incident{}).Where("id IN ?", ids).
		UpdateColumns(map[string]interface{}{"reminded_at": now, "reminders": gorm.Expr("reminders + 1")}).Error; err != nil {
		return err
	}
	slices.SortStableFunc(due, func(a, b models.Incident) int { return a.StartedAt.Compare(b.StartedAt) })
	svcs := make([]models.Service, 0, len(due))
	for _, i := range due {
		svcs = append(svcs, *i.Service)
	}
	r.send.NotifyTeam(svcs, func(svcs []models.Service) *models.Incident {
		var theirs []models.Incident
		for _, i := range due {
			if slices.ContainsFunc(svcs, func(svc models.Service) bool { return svc.ID == i.Service.ID }) {
				theirs = append(theirs, i)
			}
		}
		return reminder(theirs, last, now)
	})
	return nil
}

func byOutage(open []models.Incident) []*openOutage {
	var out []*openOutage
	at := map[uuid.UUID]*openOutage{}
	for _, i := range open {
		outage := at[*i.OutageID]
		if outage == nil {
			outage = &openOutage{}
			at[*i.OutageID] = outage
			out = append(out, outage)
		}
		outage.incidents = append(outage.incidents, i)
		outage.reminders = max(outage.reminders, i.Reminders)
		outage.handled = outage.handled || i.TakenBy != "" || i.Status != "investigating"
		for _, told := range []*time.Time{i.AlertedAt, i.RemindedAt} {
			if told != nil && told.After(outage.heard) {
				outage.heard = *told
			}
		}
	}
	return out
}

// reminder is the message about services that are down, oldest first
func reminder(down []models.Incident, last bool, now time.Time) *models.Incident {
	const ask = "Press “I’m on it” in the admin to tell the others that you look after it."
	message := &models.Incident{
		ID:        down[0].ID,
		Title:     "Nobody is on it yet: " + down[0].Service.Name + " is down",
		Severity:  "major",
		Status:    "investigating",
		StartedAt: now,
		Link:      "/admin/incidents",
	}
	lasts := func(i models.Incident) string { return notifier.HumanDuration(now.Sub(i.StartedAt)) }
	var lines []string
	if len(down) == 1 {
		line := "Down for " + lasts(down[0])
		if down[0].Cause != "" {
			line += ": " + down[0].Cause
		}
		lines = append(lines, line)
	} else {
		message.Title = fmt.Sprintf("Nobody is on it yet: %d services are down", len(down))
		for n, i := range down {
			if n == maxListed {
				lines = append(lines, fmt.Sprintf("and %d more", len(down)-n))
				break
			}
			line := "• " + i.Service.Name + ", for " + lasts(i)
			if i.Cause != "" {
				line += ": " + i.Cause
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, ask)
	if last {
		lines = append(lines, "This was the last reminder.")
	}
	message.Description = strings.Join(lines, "\n")
	return message
}
