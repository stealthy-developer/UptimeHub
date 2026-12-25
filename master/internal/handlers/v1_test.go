package handlers_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// What docs/stability.md promises about changing things: what a request leaves
// out stays. A script would otherwise undo settings that are newer than it.
func TestPutKeepsWhatIsLeftOut(t *testing.T) {
	a := newAPI(t, "uptimehub_api_put")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	type body = map[string]interface{}
	put := func(path string, change body, out interface{}) {
		t.Helper()
		if code := a.do("PUT", path, tok, change, out); code != http.StatusOK {
			t.Fatalf("PUT %s %v: %d", path, change, code)
		}
	}

	var site dto.SiteResponse
	put("/api/admin/site", body{"title": "Acme", "color": "#FF6600", "response_times": true, "language": "DE"}, &site)
	put("/api/admin/site", body{"description": "All about Acme"}, &site)
	if site.Title != "Acme" || site.Color != "#ff6600" || !site.ResponseTimes || site.Language != "de" || site.Description != "All about Acme" {
		t.Errorf("site: %+v", site)
	}
	put("/api/admin/site", body{"title": "", "response_times": false}, &site)
	if site.Title != "" || site.ResponseTimes || site.Color != "#ff6600" {
		t.Errorf("site with things emptied: %+v", site)
	}

	var channel models.NotificationChannel
	if code := a.do("POST", "/api/admin/alerts/channels", tok, body{"name": "Ops", "type": "ntfy", "config": body{"topic": "secret-topic", "server": "https://ntfy.example.com"}}, &channel); code != http.StatusCreated {
		t.Fatal(code)
	}
	path := "/api/admin/alerts/channels/" + channel.ID.String()
	saved := func() (ch models.NotificationChannel) {
		if err := a.db.First(&ch, "id = ?", channel.ID).Error; err != nil {
			t.Fatal(err)
		}
		return ch
	}
	put(path, body{"name": "Operations"}, nil)
	if ch := saved(); ch.Name != "Operations" || !ch.Enabled || ch.Config["topic"] != "secret-topic" {
		t.Errorf("renamed: %+v", ch)
	}
	put(path, body{"enabled": false}, nil)
	put(path, body{"config": body{"topic": channel.Config["topic"]}}, nil) // as it was shown, masked
	if ch := saved(); ch.Enabled || ch.Name != "Operations" || !reflect.DeepEqual(ch.Config, models.JSON{"topic": "secret-topic"}) {
		t.Errorf("another config: %+v", ch)
	}
	for what, wrong := range map[string]body{"another type with the old settings": {"type": "discord"}, "no name": {"name": ""},
		"no topic": {"config": body{"server": "https://ntfy.sh"}}, "an unknown type": {"type": "pigeon"}} {
		if code := a.do("PUT", path, tok, wrong, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", what, code)
		}
	}
	// Versions before 1.0 stored settings that don't exist, and pages send them back
	if err := a.db.Model(&models.NotificationChannel{}).Where("id = ?", channel.ID).Update("config", models.JSON{"topic": "secret-topic", "color": "red"}).Error; err != nil {
		t.Fatal(err)
	}
	put(path, body{"config": body{"topic": "another", "color": "red"}}, nil)
	if ch := saved(); !reflect.DeepEqual(ch.Config, models.JSON{"topic": "another"}) {
		t.Errorf("a leftover setting: %+v", ch.Config)
	}

	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	service := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", IsPublic: true}
	if err := a.db.Create(&service).Error; err != nil {
		t.Fatal(err)
	}
	var window models.MaintenanceWindow
	if code := a.do("POST", "/api/admin/maintenance", tok, body{"title": "Backup", "description": "Every night", "service_ids": []uuid.UUID{service.ID}, "repeats": "daily", "time_zone": "Asia/Karachi",
		"scheduled_start": start, "scheduled_end": start.Add(time.Hour)}, &window); code != http.StatusCreated {
		t.Fatal(code)
	}
	path = "/api/admin/maintenance/" + window.ID.String()
	put(path, body{"scheduled_end": start.Add(2 * time.Hour)}, &window)
	if window.Title != "Backup" || window.Description != "Every night" || window.Repeats != "daily" || window.TimeZone != "Asia/Karachi" ||
		!window.ScheduledStart.Equal(start) || !window.ScheduledEnd.Equal(start.Add(2*time.Hour)) || !reflect.DeepEqual(window.ServiceIDs, models.UUIDArray{service.ID}) {
		t.Errorf("longer maintenance: %+v", window)
	}
	put(path, body{"service_ids": []uuid.UUID{}, "repeats": ""}, &window)
	if len(window.ServiceIDs) != 0 || window.Repeats != "" || window.Title != "Backup" {
		t.Errorf("maintenance of everything: %+v", window)
	}
	if code := a.do("PUT", path, tok, body{"scheduled_end": start}, nil); code != http.StatusBadRequest {
		t.Errorf("an end that isn't after the start: %d, want 400", code)
	}
}

func TestDeletingWhatIsNotThere(t *testing.T) {
	a := newAPI(t, "uptimehub_api_gone")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	for _, kind := range []string{"services", "agents", "agent-groups", "incidents", "maintenance", "alerts/channels", "users", "api-keys"} {
		if code := a.do("DELETE", "/api/admin/"+kind+"/"+uuid.NewString(), tok, nil, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", kind, code)
		}
		if code := a.do("DELETE", "/api/admin/"+kind+"/x", tok, nil, nil); code != http.StatusBadRequest {
			t.Errorf("%s with an ID that is none: %d, want 400", kind, code)
		}
	}
}

// Visitors don't hear about work on services that they can't see
func TestMaintenanceOfPrivateServices(t *testing.T) {
	a := newAPI(t, "uptimehub_api_private_work")
	public, private := models.Service{Name: "Shop", Type: "http", IsPublic: true}, models.Service{Name: "Payroll", Type: "http"}
	for _, svc := range []*models.Service{&public, &private} {
		if err := a.db.Create(svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().UTC().Add(time.Hour)
	for i, w := range []models.MaintenanceWindow{
		{Title: "Everything"},
		{Title: "Both", ServiceIDs: models.UUIDArray{private.ID, public.ID}},
		{Title: "Payroll moves", ServiceIDs: models.UUIDArray{private.ID}},
	} {
		w.ScheduledStart, w.ScheduledEnd = start.Add(time.Duration(i)*time.Minute), start.Add(time.Hour)
		if err := a.db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	var seen []models.MaintenanceWindow
	if code := a.do("GET", "/api/maintenance", "", nil, &seen); code != http.StatusOK || len(seen) != 2 {
		t.Fatalf("%d, %+v", code, seen)
	}
	if seen[0].Title != "Everything" || seen[1].Title != "Both" || !reflect.DeepEqual(seen[1].ServiceIDs, models.UUIDArray{public.ID}) {
		t.Errorf("visitors see %+v", seen)
	}

	var history struct {
		Service dto.PublicServiceStatus
		History []dto.UptimeDayStatus
	}
	if code := a.do("GET", "/api/status/"+public.ID.String()+"/history", "", nil, &history); code != http.StatusOK || history.Service.Name != "Shop" || history.History == nil {
		t.Errorf("history: %d, %+v", code, history)
	}
}
