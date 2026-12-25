package services

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/checks/internet"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func (s *sent) NotifyNow(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.NotifyAbout(svcs, write)
}

func TestSlowServices(t *testing.T) {
	o := newOutageTest(t, "uptimehub_slow", true)
	shop := o.services(o.agent("self"), "Shop")[0]
	o.db.Model(&shop).Updates(map[string]interface{}{"slow_ms": 1000, "failure_threshold": 2})
	warnings := NewSlowWarnings(o.db, o.sent)
	now := time.Now().Add(-time.Hour)

	step := func(name string, ms int, up bool, wantStatus string, wantSlow bool) models.Service {
		t.Helper()
		now = now.Add(30 * time.Second)
		if err := o.db.Create(&models.CheckResult{ServiceID: shop.ID, AgentID: *shop.AgentID, IsUp: up, ResponseTime: ms, CheckedAt: now}).Error; err != nil {
			t.Fatal(err)
		}
		if err := o.monitor.update(shop.ID, now); err != nil {
			t.Fatal(err)
		}
		var saved models.Service
		o.db.First(&saved, "id = ?", shop.ID)
		if saved.Status != wantStatus || (saved.SlowSince != nil) != wantSlow {
			t.Errorf("%s: %s, slow since %v", name, saved.Status, saved.SlowSince)
		}
		if err := warnings.look(now); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	step("fast", 200, true, "up", false)
	step("slow once", 3000, true, "up", false)
	step("slow twice", 2000, true, "degraded", true)
	step("a failure says nothing about that", 0, false, "degraded", true)
	step("answers again, slowly", 2000, true, "degraded", true)
	if got := o.sent.titles(); got != "" {
		t.Errorf("told after two minutes: %s", got)
	}

	// Slow all the way through an outage: it is resolved when it answers
	step("fails", 0, false, "degraded", true)
	step("is down", 0, false, "down", true)
	step("answers slowly", 2500, true, "degraded", true)
	var open int64
	if o.db.Model(&models.Incident{}).Where("resolved_at IS NULL").Count(&open); open != 0 {
		t.Error("the incident of a slow service that answers is still open")
	}
	o.db.Where("1 = 1").Delete(&models.Incident{})

	for range 8 {
		step("still slow", 2400, true, "degraded", true)
	}
	if len(o.sent.alerts) != 1 || !strings.Contains(o.sent.alerts[0].Description, "took 2.3 s on average in the last 5 minutes, more than 1 s") {
		t.Errorf("alerts: %+v", o.sent.alerts)
	}
	if got := o.sent.titles(); got != "Shop is slow [investigating]" {
		t.Errorf("told %q", got)
	}
	step("fast once", 100, true, "degraded", true)
	step("fast twice", 100, true, "up", false)
	if got := o.sent.titles(); got != "Shop is fast again [resolved]" {
		t.Errorf("told %q", got)
	}

	// Another limit ends it without a word
	step("slow", 3000, true, "up", false)
	saved := step("slow", 3000, true, "degraded", true)
	o.db.Model(&saved).UpdateColumn("slow_warned_at", now)
	if err := ChangeService(o.db, saved, map[string]interface{}{"slow_ms": 0}, now); err != nil {
		t.Fatal(err)
	}
	step("no limit", 3000, true, "up", false)
	if got := o.sent.titles(); got != "" {
		t.Errorf("told %q", got)
	}
}

// Slow services don't hold back the alert about one that is down
func TestSlowIsNotAboutToFail(t *testing.T) {
	o := newOutageTest(t, "uptimehub_slow_outage", true)
	agent := o.agent("self")
	svcs := o.services(agent, "Shop", "Blog")
	o.db.Model(&svcs[1]).Updates(map[string]interface{}{"status": "degraded", "slow_since": time.Now()})
	incident := &models.Incident{Service: &svcs[0], StartedAt: time.Now()}
	if hold, err := o.alerts.othersFailing([]*models.Incident{incident}, time.Now()); err != nil || hold {
		t.Errorf("held back: %v, %v", hold, err)
	}
	o.db.Model(&svcs[1]).UpdateColumn("slow_since", nil)
	if hold, err := o.alerts.othersFailing([]*models.Incident{incident}, time.Now()); err != nil || !hold {
		t.Errorf("one that fails doesn't hold it back: %v, %v", hold, err)
	}
}

func TestConnection(t *testing.T) {
	o := newOutageTest(t, "uptimehub_connection", true)
	self := models.Agent{Name: BuiltinAgentName, Token: "self", BuiltIn: true, Status: AgentStatusActive}
	if err := o.db.Create(&self).Error; err != nil {
		t.Fatal(err)
	}
	state := internet.State{Seen: true}
	c := NewConnection(o.db, o.sent, nil)
	c.state = func() internet.State { return state }
	now := time.Now().UTC().Truncate(time.Second)
	metadata := func() models.JSON {
		var saved models.Agent
		o.db.First(&saved, "id = ?", self.ID)
		return saved.Metadata
	}

	c.look(self.ID, now)
	if m := metadata(); m[metadataInternet] != true || m[metadataInternetLost] != nil {
		t.Errorf("metadata %v", m)
	}
	// A minute without is no news
	state.LostSince = now
	c.look(self.ID, now.Add(30*time.Second))
	state.LostSince = time.Time{}
	c.look(self.ID, now.Add(40*time.Second))
	if got := o.sent.titles(); got != "" {
		t.Errorf("told %q", got)
	}

	state.LostSince = now
	c.look(self.ID, now.Add(5*time.Second))
	if m := metadata(); m[metadataInternetLost] != now.Format(time.RFC3339) {
		t.Errorf("metadata %v", m)
	}
	c.look(self.ID, now.Add(time.Minute))
	c.look(self.ID, now.Add(2*time.Minute))
	if got := o.sent.titles(); got != "This server has no internet connection [investigating]" {
		t.Errorf("told %q", got)
	}
	state.LostSince = time.Time{}
	c.look(self.ID, now.Add(12*time.Minute))
	c.look(self.ID, now.Add(13*time.Minute))
	if len(o.sent.alerts) != 1 || !strings.Contains(o.sent.alerts[0].Description, "gone for 12m.") {
		t.Errorf("alerts: %+v", o.sent.alerts)
	}
	if got := o.sent.titles(); got != "This server's internet connection is back [resolved]" {
		t.Errorf("told %q", got)
	}

	// It knows after a restart that there is one, also while it is gone
	again := NewConnection(o.db, o.sent, []string{"127.0.0.1:1"})
	if guard := again.guard(); !guard.State().Seen {
		t.Error("forgotten over a restart")
	}

	// Nobody knows how these are; the one that was down still is
	svcs := o.services(self, "Shop", "Blog", "Mail")
	o.db.Model(&svcs[1]).Update("status", "down")
	if err := o.monitor.Unclear(self.ID, []uuid.UUID{svcs[0].ID, svcs[1].ID}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"unknown", "down", "up"} {
		var saved models.Service
		if o.db.First(&saved, "id = ?", svcs[i].ID); saved.Status != want {
			t.Errorf("%s is %s, want %s", saved.Name, saved.Status, want)
		}
	}
}

func TestSetUpMaintenance(t *testing.T) {
	start := time.Date(2026, 1, 31, 1, 0, 0, 0, time.UTC)
	window := func(repeats, zone string, length time.Duration) models.MaintenanceWindow {
		return models.MaintenanceWindow{ScheduledStart: start, ScheduledEnd: start.Add(length), Repeats: repeats, TimeZone: zone}
	}
	for _, tt := range []struct {
		name string
		w    models.MaintenanceWindow
		want string
	}{
		{"once", window("", "", 48*time.Hour), ""},
		{"backwards", window("", "", -time.Hour), "after scheduled_start"},
		{"daily", window(Daily, "Europe/Berlin", time.Hour), ""},
		{"all day, every day", window(Daily, "", 24*time.Hour), "must be over"},
		{"yearly", window("yearly", "", time.Hour), "repeats must be"},
		{"no such zone", window(Weekly, "Mars/Base", time.Hour), "time_zone"},
		{"the server's zone", window(Weekly, "Local", time.Hour), "time_zone"},
	} {
		err := SetUpMaintenance(&tt.w)
		if (err == nil) != (tt.want == "") || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
	// 1:00 UTC on the 31st is still the 30th in New York
	w := window(Monthly, "America/New_York", time.Hour)
	if err := SetUpMaintenance(&w); err != nil || w.RepeatDay != 30 {
		t.Errorf("day %d, %v", w.RepeatDay, err)
	}
}

func TestNextTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	at := func(text string) time.Time {
		parsed, err := time.ParseInLocation("2006-01-02 15:04", text, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	for _, tt := range []struct{ repeats, start, want string }{
		{Daily, "2026-12-31 03:00", "2027-01-01 03:00"},
		{Daily, "2026-03-28 03:00", "2026-03-29 03:00"}, // the clock goes forward
		{Weekly, "2026-10-20 03:00", "2026-10-27 03:00"},
		{Monthly, "2026-12-15 03:00", "2027-01-15 03:00"},
		{Monthly, "2027-01-31 03:00", "2027-02-28 03:00"},
	} {
		w := models.MaintenanceWindow{Repeats: tt.repeats, ScheduledStart: at(tt.start).UTC(), RepeatDay: at(tt.start).Day()}
		if got := nextTime(w, berlin); !got.Equal(at(tt.want)) {
			t.Errorf("%s after %s: %s, want %s", tt.repeats, tt.start, got, tt.want)
		}
	}
	// The 31st is back after February
	w := models.MaintenanceWindow{Repeats: Monthly, ScheduledStart: at("2027-02-28 03:00"), RepeatDay: 31}
	if got := nextTime(w, berlin); !got.Equal(at("2027-03-31 03:00")) {
		t.Errorf("after February: %s", got)
	}
}

func TestRepeatMaintenance(t *testing.T) {
	db := dbtest.New(t, "uptimehub_repeat")
	now := time.Now().UTC().Truncate(time.Minute)
	svc := uuid.New()
	w := models.MaintenanceWindow{Title: "Backup", ServiceIDs: models.UUIDArray{svc}, Repeats: Daily, TimeZone: "UTC",
		ScheduledStart: now.Add(-2 * time.Hour), ScheduledEnd: now.Add(-time.Hour)}
	old := models.MaintenanceWindow{Title: "Backup", RepeatOf: &svc, ScheduledStart: now.AddDate(0, 0, -91), ScheduledEnd: now.AddDate(0, 0, -91).Add(time.Hour)}
	once := models.MaintenanceWindow{Title: "Move", ScheduledStart: now.AddDate(0, 0, -100), ScheduledEnd: now.AddDate(0, 0, -99)}
	for _, row := range []*models.MaintenanceWindow{&w, &old, &once} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := NewRepeatMaintenance(db, 90)
	for range 2 { // the second time there is nothing to do
		if err := r.moveOn(now); err != nil {
			t.Fatal(err)
		}
	}
	var next models.MaintenanceWindow
	if db.First(&next, "id = ?", w.ID); !next.ScheduledStart.Equal(now.Add(22*time.Hour)) || !next.ScheduledEnd.Equal(now.Add(23*time.Hour)) || next.Repeats != Daily {
		t.Errorf("next: %+v", next)
	}
	var past []models.MaintenanceWindow
	db.Where("repeat_of IS NOT NULL").Find(&past)
	if len(past) != 1 || *past[0].RepeatOf != w.ID || past[0].Repeats != "" || past[0].MailedAt == nil || !past[0].ScheduledEnd.Equal(w.ScheduledEnd) {
		t.Errorf("past: %+v", past)
	}
	// The time that is over still counts neither as up nor as down
	for id, want := range map[uuid.UUID]bool{svc: true, uuid.New(): false} {
		if quiet, err := InMaintenance(db, id, now.Add(-90*time.Minute)); err != nil || quiet != want {
			t.Errorf("in maintenance then: %v, %v", quiet, err)
		}
	}
	var left int64
	if db.Model(&models.MaintenanceWindow{}).Where("title = 'Move'").Count(&left); left != 1 {
		t.Error("maintenance of a single time was deleted")
	}

	// Three days without UptimeHub: only the last time it was there is kept
	if err := r.moveOn(now.AddDate(0, 0, 4)); err != nil {
		t.Fatal(err)
	}
	if db.First(&next, "id = ?", w.ID); !next.ScheduledStart.Equal(now.AddDate(0, 0, 4).Add(22 * time.Hour)) {
		t.Errorf("after a break: %+v", next)
	}

	for repeats, want := range map[string]time.Duration{Daily: 0, Weekly: -24 * time.Hour, Monthly: -24 * time.Hour} {
		if got := AnnouncedFrom(models.MaintenanceWindow{Repeats: repeats, ScheduledStart: now}); !got.Equal(now.Add(want)) {
			t.Errorf("%s: announced from %s", repeats, got)
		}
	}
}
