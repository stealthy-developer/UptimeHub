package services

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func (s *sent) NotifyTeam(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.NotifyAbout(svcs, write)
}

func TestReminders(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_reminders", true)
	reminders := NewReminders(o.db, o.sent, 30*time.Minute)
	start := time.Now()
	// at looks for outages this long after the start
	at := func(after time.Duration) *models.Incident {
		t.Helper()
		if err := reminders.look(start.Add(after)); err != nil {
			t.Fatal(err)
		}
		if len(o.sent.alerts) > 1 {
			t.Fatalf("%d messages at once", len(o.sent.alerts))
		}
		var got *models.Incident
		if len(o.sent.alerts) == 1 {
			got = &o.sent.alerts[0]
		}
		o.sent.alerts, o.sent.about = nil, nil
		return got
	}
	want := func(step string, got *models.Incident, title string, texts ...string) {
		t.Helper()
		if got == nil || title == "" {
			if (got == nil) != (title == "") {
				t.Errorf("%s: got %+v, want %q", step, got, title)
			}
			return
		}
		if got.Title != title {
			t.Errorf("%s: %q, want %q", step, got.Title, title)
		}
		for _, text := range texts {
			if !strings.Contains(got.Description, text) {
				t.Errorf("%s: no %q in %q", step, text, got.Description)
			}
		}
	}
	open := func(svc models.Service) uuid.UUID {
		t.Helper()
		var incident models.Incident
		if err := o.db.Where("service_id = ? AND resolved_at IS NULL", svc.ID).First(&incident).Error; err != nil {
			t.Fatal(err)
		}
		return incident.ID
	}

	eu, us := o.agent("eu"), o.agent("us")
	shop, blog := o.services(eu, "shop")[0], o.services(us, "blog")[0]
	o.check(false, shop)
	want("before people heard of it", at(time.Hour), "")
	o.after(0) // the alert

	want("too early", at(29*time.Minute), "")
	first := at(31 * time.Minute)
	want("nobody is on it", first, "Nobody is on it yet: shop is down", "Down for 31m: Connection refused", "I’m on it")
	if first != nil && strings.Contains(first.Description, "last") {
		t.Errorf("not the last one: %q", first.Description)
	}
	want("only once", at(32*time.Minute), "")

	// Another outage: whatever is due at the same moment is one message
	o.check(false, blog)
	o.after(0)
	want("both", at(62*time.Minute), "Nobody is on it yet: 2 services are down", "• shop, for 1h2m: Connection refused", "• blog, for 1h2m")
	want("the third time", at(93*time.Minute), "Nobody is on it yet: 2 services are down")
	o.db.Model(&models.Incident{}).Where("service_id = ?", blog.ID).Update("status", "identified")
	want("no more than three times, and not when somebody found out more", at(10*time.Hour), "")

	// Giving it back tells everybody, and starts over
	if _, err := TakeIncident(o.db, open(shop), "Sam", start.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	want("somebody is on it", at(12*time.Hour), "")
	if _, err := TakeIncident(o.db, open(shop), "", start.Add(12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	want("just given back", at(12*time.Hour+29*time.Minute), "")

	// Planned work, and an agent that stopped: nobody has to do anything now
	window := models.MaintenanceWindow{Title: "Update", ServiceIDs: models.UUIDArray{shop.ID}, ScheduledStart: start, ScheduledEnd: start.Add(13 * time.Hour)}
	if err := o.db.Create(&window).Error; err != nil {
		t.Fatal(err)
	}
	want("maintenance", at(12*time.Hour+45*time.Minute), "")
	o.db.Model(&models.Service{}).Where("id = ?", shop.ID).Update("status", "unknown")
	want("nobody knows how it is", at(13*time.Hour+time.Minute), "")
	o.db.Model(&models.Service{}).Where("id = ?", shop.ID).Update("status", "down")
	want("again after giving it back", at(13*time.Hour+2*time.Minute), "Nobody is on it yet: shop is down")
	want("twice", at(14*time.Hour), "Nobody is on it yet: shop is down")
	want("and the last", at(15*time.Hour), "Nobody is on it yet: shop is down", "This was the last reminder.")

	o.check(true, shop)
	o.db.Model(&models.Incident{}).Where("1 = 1").Update("reminders", 0)
	want("it is over", at(20*time.Hour), "")
}
