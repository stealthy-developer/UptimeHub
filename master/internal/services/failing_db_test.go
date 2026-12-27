package services

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestFailingFor(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	// checks returns one for each time ago; a negative one passed
	checks := func(ago ...int) []models.CheckResult {
		var out []models.CheckResult
		for _, seconds := range ago {
			up := seconds < 0
			out = append(out, models.CheckResult{IsUp: up, CheckedAt: now.Add(-time.Duration(max(seconds, -seconds)) * time.Second)})
		}
		return out
	}
	for _, tt := range []struct {
		name   string
		checks []models.CheckResult
		want   time.Duration
	}{
		{"no checks", nil, 0},
		{"it works", checks(-5, 10, 20), 0},
		{"the first failure", checks(5, -10), 0},
		{"from the first to the last failure", checks(0, 40, 90, -150, 200), 90 * time.Second},
		{"it never worked", checks(0, 40), 40 * time.Second},
		{"nobody looked for a while", checks(0, 40, 400), 40 * time.Second},
	} {
		if got := failingFor(tt.checks, 2*time.Minute); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
	}
}

// People hear how long a service was down from its first failed check on
func TestOutageCountsFromTheFirstFailure(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_failing", true)
	svcs := o.services(o.agent("eu"), "shop", "blog")
	now := time.Now()
	add := func(svc models.Service, up bool, at time.Time) {
		t.Helper()
		if err := o.db.Create(&models.CheckResult{ServiceID: svc.ID, AgentID: *svc.AgentID, IsUp: up, CheckedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	incident := func(svc models.Service) (i models.Incident) {
		t.Helper()
		if err := o.db.Where("service_id = ? AND resolved_at IS NULL", svc.ID).First(&i).Error; err != nil {
			t.Fatal(err)
		}
		return i
	}
	near := func(what string, got, want time.Time) {
		t.Helper()
		if got.Sub(want).Abs() > time.Second {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	for _, svc := range svcs {
		if err := o.db.Model(&models.Service{}).Where("id = ?", svc.ID).
			Updates(map[string]interface{}{"failure_threshold": 3, "check_interval": 60}).Error; err != nil {
			t.Fatal(err)
		}
	}

	shop, blog := svcs[0], svcs[1]
	add(shop, true, now.Add(-150*time.Second))
	for _, ago := range []time.Duration{90, 50, 0} {
		add(shop, false, now.Add(-ago*time.Second))
	}
	if err := o.monitor.update(shop.ID, now); err != nil {
		t.Fatal(err)
	}
	i := incident(shop)
	near("the incident of the shop", i.StartedAt, now)
	near("the first failure of the shop", i.Began(), now.Add(-90*time.Second))

	// The blog began to fail during maintenance, which was planned
	window := models.MaintenanceWindow{Title: "New disks", ScheduledStart: now.Add(-time.Hour), ScheduledEnd: now.Add(-30 * time.Second), ServiceIDs: []uuid.UUID{blog.ID}}
	if err := o.db.Create(&window).Error; err != nil {
		t.Fatal(err)
	}
	for _, ago := range []time.Duration{100, 60, 20} {
		add(blog, false, now.Add(-ago*time.Second))
	}
	if err := o.monitor.update(blog.ID, now); err != nil {
		t.Fatal(err)
	}
	near("the blog after its maintenance", incident(blog).Began(), now.Add(-30*time.Second))

	o.after(0)
	back := now.Add(30 * time.Second)
	for _, svc := range svcs {
		add(svc, true, back)
		if err := o.monitor.update(svc.ID, back); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := o.alerts.process(t.Context(), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := len(o.sent.alerts); n != 1 || !strings.Contains(o.sent.alerts[0].Description, "The outage took: 2m") {
		t.Errorf("alerts: %+v, want one about an outage of 2 minutes", o.sent.alerts)
	}

	// Failing again right away doesn't bring back the time before
	for _, after := range []time.Duration{40, 50, 60} {
		add(shop, false, now.Add(after*time.Second))
	}
	if err := o.monitor.update(shop.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	near("the second outage of the shop", incident(shop).Began(), now.Add(40*time.Second))
}
