package notifier

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// An alert that didn't get through is tried again, but not when the service
// has come back in the meantime
func TestOldNewsIsNotSentAgain(t *testing.T) {
	db := dbtest.New(t, "uptimehub_notifier_outdated")
	phone, phoneURL := newInbox(t, 1) // takes no message at first
	addChannel(t, db, "phone", "slack", phoneURL, true)

	s := NewService(db)
	s.retries = []time.Duration{500 * time.Millisecond, time.Millisecond}
	shop := models.Service{ID: uuid.New(), Name: "Shop"}
	tell := func(status string) {
		incident := testIncident()
		incident.Service, incident.Status = &shop, status
		s.Notify([]models.Service{shop}, func([]models.Service) (*models.Incident, []*models.Incident) {
			return incident, []*models.Incident{incident}
		})
	}
	logged := func(status string) models.AlertLog {
		t.Helper()
		var entry models.AlertLog
		for i := 0; i < 200; i++ {
			if db.Where("status = ?", status).Limit(1).Find(&entry); entry.Title != "" {
				return entry
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no alert is logged as %s", status)
		return entry
	}

	tell("investigating")
	time.Sleep(200 * time.Millisecond) // the first try has failed, the second is to come
	tell("resolved")
	if entry := logged("sent"); entry.Title != "Shop is back up" {
		t.Errorf("sent %q", entry.Title)
	}
	if entry := logged("failed"); entry.Title != "Shop is down" || !strings.Contains(entry.Error, "newer news") {
		t.Errorf("not sent: %q, %q", entry.Title, entry.Error)
	}
	if got := phone.got(); len(got) != 1 || !strings.Contains(got[0], "resolved") {
		t.Errorf("the phone got %q, want only that the shop is back", got)
	}
}

func TestOutdated(t *testing.T) {
	s := NewService(nil)
	channel, other := models.NotificationChannel{ID: uuid.New()}, models.NotificationChannel{ID: uuid.New()}
	shop, cart := models.Service{ID: uuid.New()}, models.Service{ID: uuid.New()}
	down, back := &models.Incident{Status: "investigating"}, &models.Incident{Status: "resolved"}

	first := s.outdated(channel, down, []models.Service{shop})
	elsewhere := s.outdated(other, down, []models.Service{shop})
	more := s.outdated(channel, down, []models.Service{shop, cart})
	if first() || more() {
		t.Error("one more service that is down makes the first alert old news")
	}
	over := s.outdated(channel, back, []models.Service{shop})
	if !first() || more() || over() || elsewhere() {
		t.Errorf("the shop is back: %v %v %v %v, want only the first alert to be old news", first(), more(), over(), elsewhere())
	}
	again := s.outdated(channel, down, []models.Service{shop})
	if !first() || !over() || again() {
		t.Errorf("the shop is down again: %v %v %v, want the first two to be old news", first(), over(), again())
	}
	if s.outdated(channel, down, nil)() {
		t.Error("an alert about no service is old news")
	}
}
