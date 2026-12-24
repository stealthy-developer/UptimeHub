package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

func TestWhatAnAnswerMustLookLike(t *testing.T) {
	a := newAPI(t, "uptimehub_api_expect")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := models.Agent{Name: "eu", Token: security.HashToken("agent-token"), Status: services.AgentStatusActive}
	if err := a.db.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}

	body := func(more map[string]interface{}) map[string]interface{} {
		out := map[string]interface{}{"name": "Shop", "type": "http", "url": "https://shop.example.com/", "agent_id": agent.ID}
		for name, value := range more {
			out[name] = value
		}
		return out
	}
	for name, more := range map[string]map[string]interface{}{
		"a code nobody knows":          {"status_codes": "2xx"},
		"a header with a line break":   {"headers": map[string]string{"X-Key": "a\nb"}},
		"slower than the timeout":      {"slow_ms": 10000},
		"a text on a port":             {"type": "tcp", "url": "shop:80", "expect_text": "hello"},
		"a negative time":              {"slow_ms": -1},
		"a name that can't be of one":  {"headers": map[string]string{"X Key": "a"}},
		"a text that is much too long": {"expect_text": strings.Repeat("x", 501)},
	} {
		if code := a.do("POST", "/api/admin/services", tok, body(more), nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}

	var svc dto.ServiceResponse
	if code := a.do("POST", "/api/admin/services", tok, body(map[string]interface{}{
		"expect_text": "Add to basket", "status_codes": " 200-299, 401 ", "slow_ms": 2000, "headers": map[string]string{"X-Api-Key": "secret-1", "Accept": "text/html"},
	}), &svc); code != http.StatusCreated || svc.ExpectText != "Add to basket" || svc.StatusCodes != "200-299, 401" || svc.SlowMs != 2000 || !reflect.DeepEqual(svc.HeaderNames, []string{"Accept", "X-Api-Key"}) {
		t.Fatalf("create: %d, %+v", code, svc)
	}
	path := "/api/admin/services/" + svc.ID.String()

	// The names of headers are told, their values never
	for _, where := range []string{"/api/admin/services", path} {
		req := httptest.NewRequest("GET", where, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		if a.router.ServeHTTP(w, req); !strings.Contains(w.Body.String(), "X-Api-Key") || strings.Contains(w.Body.String(), "secret-1") {
			t.Errorf("%s: %s", where, w.Body.String())
		}
	}
	// But the agent that checks it needs them
	var config dto.AgentConfigResponse
	if a.do("GET", "/api/agent/config", "agent-token", nil, &config); len(config.Services) != 1 || config.Services[0].Headers["X-Api-Key"] != "secret-1" ||
		config.Services[0].Text != "Add to basket" || config.Services[0].StatusCodes != "200-299, 401" {
		t.Errorf("the agent gets %+v", config)
	}

	stored := func() models.Service {
		var saved models.Service
		a.db.First(&saved, "id = ?", svc.ID)
		return saved
	}
	put := func(step string, change map[string]interface{}, want int) {
		t.Helper()
		if code := a.do("PUT", path, tok, change, nil); code != want {
			t.Errorf("%s: %d, want %d", step, code, want)
		}
	}
	put("something else", map[string]interface{}{"name": "Web shop"}, http.StatusOK)
	put("one kept, one new, one gone", map[string]interface{}{"headers": map[string]interface{}{"X-Api-Key": nil, "X-New": "n"}}, http.StatusOK)
	if got := stored(); !reflect.DeepEqual(got.Headers, models.StringMap{"X-Api-Key": "secret-1", "X-New": "n"}) || got.ExpectText != "Add to basket" {
		t.Errorf("stored: %+v", got)
	}
	put("keep one that isn't there", map[string]interface{}{"headers": map[string]interface{}{"X-Other": nil}}, http.StatusBadRequest)
	put("another path", map[string]interface{}{"url": "https://shop.example.com/health"}, http.StatusOK)
	put("another server with the old keys", map[string]interface{}{"url": "https://evil.example/"}, http.StatusBadRequest)
	put("another server, not encrypted", map[string]interface{}{"url": "http://shop.example.com/"}, http.StatusBadRequest)
	put("another server with keys of its own", map[string]interface{}{"url": "https://other.example/", "headers": map[string]string{"X-Api-Key": "k"}}, http.StatusOK)
	put("a timeout below slow", map[string]interface{}{"timeout": 2}, http.StatusBadRequest)
	put("no longer a website", map[string]interface{}{"type": "tcp", "url": "shop:443"}, http.StatusOK)
	if got := stored(); got.ExpectText != "" || got.StatusCodes != "" || len(got.Headers) != 0 || got.SlowMs != 2000 {
		t.Errorf("a port with leftovers: %+v", got)
	}
}

func TestMaintenanceThatRepeats(t *testing.T) {
	a := newAPI(t, "uptimehub_api_repeats")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	now := time.Now().UTC().Truncate(time.Second)
	window := func(title, repeats string, start time.Time) map[string]interface{} {
		return map[string]interface{}{"title": title, "repeats": repeats, "time_zone": "Asia/Karachi", "scheduled_start": start, "scheduled_end": start.Add(time.Hour)}
	}
	if code := a.do("POST", "/api/admin/maintenance", tok, window("x", "hourly", now), nil); code != http.StatusBadRequest {
		t.Errorf("hourly: %d, want 400", code)
	}
	var backup models.MaintenanceWindow
	for title, w := range map[string]map[string]interface{}{
		"Backup tonight":    window("Backup tonight", "daily", now.Add(2*time.Hour)),
		"Backup now":        window("Backup now", "daily", now.Add(-time.Minute)),
		"Updates tomorrow":  window("Updates tomorrow", "weekly", now.Add(20*time.Hour)),
		"Updates on Sunday": window("Updates on Sunday", "weekly", now.Add(72*time.Hour)),
		"Move next month":   window("Move next month", "", now.Add(30*24*time.Hour)),
	} {
		if code := a.do("POST", "/api/admin/maintenance", tok, w, &backup); code != http.StatusCreated || backup.Title != title {
			t.Fatalf("%s: %d", title, code)
		}
	}
	// A time that is over is only there for the uptime
	id := uuid.New()
	if err := a.db.Create(&models.MaintenanceWindow{Title: "Backup yesterday", RepeatOf: &id, ScheduledStart: now.Add(-25 * time.Hour), ScheduledEnd: now.Add(-24 * time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	titles := func(path, token string) (out []string) {
		var windows []models.MaintenanceWindow
		if code := a.do("GET", path, token, nil, &windows); code != http.StatusOK {
			t.Fatalf("%s: %d", path, code)
		}
		for _, w := range windows {
			out = append(out, w.Title)
		}
		return out
	}
	if got := titles("/api/admin/maintenance", tok); len(got) != 5 {
		t.Errorf("admins see %q", got)
	}
	if got := titles("/api/maintenance", ""); !reflect.DeepEqual(got, []string{"Backup now", "Updates tomorrow", "Move next month"}) {
		t.Errorf("visitors see %q", got)
	}
}
