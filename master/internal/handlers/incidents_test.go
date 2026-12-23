package handlers_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestIncidentsByHand(t *testing.T) {
	a := newAPI(t, "uptimehub_api_incidents")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	const path = "/api/admin/incidents"

	for name, body := range map[string]map[string]interface{}{
		"no title":             {"status": "investigating", "severity": "minor"},
		"a service that isn't": {"title": "Slow", "status": "investigating", "severity": "minor", "service_id": uuid.New()},
	} {
		if code := a.do("POST", path, tok, body, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}

	var i models.Incident
	if code := a.do("POST", path, tok, map[string]interface{}{"title": "Slow", "status": "investigating", "severity": "minor"}, &i); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	at := path + "/" + i.ID.String()
	update := func(want int, body map[string]string) models.Incident {
		t.Helper()
		var out models.Incident
		if code := a.do("PUT", at, tok, body, &out); code != want {
			t.Errorf("%v: %d, want %d", body, code, want)
		}
		return out
	}
	update(http.StatusBadRequest, map[string]string{"status": "resolved"})
	update(http.StatusBadRequest, map[string]string{})
	update(http.StatusBadRequest, map[string]string{"title": ""})
	if got := update(http.StatusOK, map[string]string{"title": "Slow answers", "severity": "major"}); got.Title != "Slow answers" || got.Severity != "major" || got.Status != "investigating" || len(got.Updates) != 1 {
		t.Errorf("a correction: %+v", got)
	}

	first := update(http.StatusOK, map[string]string{"status": "resolved", "message": "Fixed"})
	if first.ResolvedAt == nil || len(first.Updates) != 2 {
		t.Fatalf("resolved: %+v", first)
	}
	time.Sleep(5 * time.Millisecond)
	if again := update(http.StatusOK, map[string]string{"status": "resolved", "message": "Still fixed"}); again.ResolvedAt == nil || !again.ResolvedAt.Equal(*first.ResolvedAt) {
		t.Errorf("resolved twice: at %v and %v, want the first time", first.ResolvedAt, again.ResolvedAt)
	}
	if open := update(http.StatusOK, map[string]string{"status": "monitoring", "message": "It is back"}); open.ResolvedAt != nil {
		t.Errorf("opened again, still resolved at %v", open.ResolvedAt)
	}

	if code := a.do("DELETE", at, tok, nil, nil); code != http.StatusOK {
		t.Errorf("delete: %d", code)
	}
	if code := a.do("DELETE", at, tok, nil, nil); code != http.StatusNotFound {
		t.Errorf("delete again: %d", code)
	}
	automatic := models.Incident{Title: "Down", Status: "investigating", Severity: "major", StartedAt: time.Now()}
	if err := a.db.Create(&automatic).Error; err != nil {
		t.Fatal(err)
	}
	if code := a.do("DELETE", path+"/"+automatic.ID.String(), tok, nil, nil); code != http.StatusConflict {
		t.Errorf("delete an outage that isn't over: %d, want 409", code)
	}
}

func TestIncidentsInParts(t *testing.T) {
	a := newAPI(t, "uptimehub_api_incident_parts")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	start := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
	for n := 0; n < 6; n++ {
		at := start.Add(time.Duration(n) * time.Hour)
		i := models.Incident{Title: fmt.Sprint(n), Status: "resolved", Severity: "minor", StartedAt: at, CreatedAt: at, ResolvedAt: &at, IsManual: true}
		if n == 1 { // open since long ago
			i.Status, i.ResolvedAt = "investigating", nil
		}
		if err := a.db.Create(&i).Error; err != nil {
			t.Fatal(err)
		}
	}
	list := func(query string) (titles string, last time.Time) {
		t.Helper()
		var out []models.Incident
		if code := a.do("GET", "/api/admin/incidents"+query, tok, nil, &out); code != http.StatusOK {
			t.Fatalf("%s: %d", query, code)
		}
		for _, i := range out {
			titles += i.Title
			last = i.CreatedAt
		}
		return titles, last
	}
	if got, _ := list(""); got != "543210" {
		t.Errorf("all = %s", got)
	}
	if got, _ := list("?limit=2"); got != "541" {
		t.Errorf("newest two = %s, want them and the open one", got)
	}
	before := start.Add(4 * time.Hour).Format(time.RFC3339Nano)
	if got, _ := list("?limit=2&before=" + url.QueryEscape(before)); got != "32" {
		t.Errorf("the next two = %s", got)
	}
	for _, query := range []string{"?limit=0", "?limit=x", "?limit=9999", "?before=yesterday"} {
		if code := a.do("GET", "/api/admin/incidents"+query, tok, nil, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", query, code)
		}
	}
}

func TestAlertLog(t *testing.T) {
	a := newAPI(t, "uptimehub_api_alert_log")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	ch := models.NotificationChannel{Name: "team", Type: "slack"}
	if err := a.db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	for n, l := range []models.AlertLog{{Title: "Shop is down", Status: "sent"}, {Title: "Shop is back", Status: "failed", Error: "timed out"}} {
		l.ChannelID, l.IncidentID, l.CreatedAt = ch.ID, uuid.New(), time.Now().Add(time.Duration(n)*time.Second)
		if err := a.db.Create(&l).Error; err != nil {
			t.Fatal(err)
		}
	}
	a.db.Delete(&ch) // what it sent stays readable
	var log []dto.AlertLogEntry
	if code := a.do("GET", "/api/admin/alerts/log", tok, nil, &log); code != http.StatusOK || len(log) != 2 {
		t.Fatalf("log: %d %+v", code, log)
	}
	if l := log[0]; l.Title != "Shop is back" || l.Sent || l.Error != "timed out" || l.Channel != "team" || l.Type != "slack" {
		t.Errorf("newest = %+v", l)
	}
	if !log[1].Sent {
		t.Errorf("oldest = %+v", log[1])
	}
}
