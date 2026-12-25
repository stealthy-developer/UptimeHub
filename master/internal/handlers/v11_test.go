package handlers_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

func TestServiceFromSeveralPlaces(t *testing.T) {
	a := newAPI(t, "uptimehub_api_places")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := func(name string, metadata models.JSON) models.Agent {
		agent := models.Agent{Name: name, Token: security.HashToken(name + "-token"), Status: services.AgentStatusActive, Metadata: metadata}
		if err := a.db.Create(&agent).Error; err != nil {
			t.Fatal(err)
		}
		return agent
	}
	eu, us, old := agent("eu", models.JSON{"ping": true}), agent("us", models.JSON{"ping": true}), agent("old", nil)
	type body = map[string]interface{}

	var shop dto.ServiceResponse
	if code := a.do("POST", "/api/admin/services", tok, body{"name": "Shop", "type": "http", "url": "https://shop.example.com", "agent_id": eu.ID, "also_from": []uuid.UUID{us.ID, eu.ID}}, &shop); code != http.StatusCreated || !slices.Equal(shop.AlsoFrom, models.UUIDArray{us.ID}) {
		t.Fatalf("create: %d, %+v", code, shop)
	}
	path := "/api/admin/services/" + shop.ID.String()
	for name, token := range map[string]string{"eu": "eu-token", "us": "us-token"} {
		var config dto.AgentConfigResponse
		if a.do("GET", "/api/agent/config", token, nil, &config); len(config.Services) != 1 || config.Services[0].URL != "https://shop.example.com" {
			t.Errorf("%s gets %+v", name, config)
		}
		var answer dto.AgentStatusResponse
		result := body{"service_id": shop.ID, "is_up": name == "eu", "error_message": "i/o timeout", "checked_at": "2026-12-25T01:00:00Z"}
		if code := a.do("POST", "/api/agent/status", token, body{"results": []body{result}}, &answer); code != http.StatusOK || answer.Received != 1 {
			t.Errorf("%s reports: %d, %+v", name, code, answer)
		}
	}
	var detail dto.ServiceDetail
	if a.do("GET", path, tok, nil, &detail); len(detail.Places) != 2 || detail.Places[0].Name != "eu" || !detail.Places[0].Check.IsUp || detail.Places[1].Check.Reason != "Timed out" || detail.Places[1].FailingSince == nil {
		t.Errorf("places: %+v", detail.Places)
	}
	var list []models.Service
	if a.do("GET", "/api/admin/services", tok, nil, &list); len(list) != 1 || !slices.Equal(list[0].FailingFrom, []string{"us"}) {
		t.Errorf("list: %+v", list)
	}

	put := func(step string, change body, want int, places ...uuid.UUID) {
		t.Helper()
		if code := a.do("PUT", path, tok, change, nil); code != want {
			t.Errorf("%s: %d, want %d", step, code, want)
		}
		var saved models.Service
		if a.db.First(&saved, "id = ?", shop.ID); !slices.Equal(saved.AlsoFrom, models.UUIDArray(places)) {
			t.Errorf("%s: also from %v, want %v", step, saved.AlsoFrom, places)
		}
	}
	put("what is left out stays", body{"name": "The shop"}, http.StatusOK, us.ID)
	put("one more", body{"also_from": []uuid.UUID{us.ID, old.ID}}, http.StatusOK, us.ID, old.ID)
	put("one of them becomes its own agent", body{"agent_id": us.ID}, http.StatusOK, old.ID)
	put("not one that is gone", body{"also_from": []uuid.UUID{uuid.New()}}, http.StatusBadRequest, old.ID)
	put("an old agent can't ping", body{"type": "ping", "url": "shop.example.com"}, http.StatusBadRequest, old.ID)
	put("a ping", body{"type": "ping", "url": "shop.example.com", "also_from": []uuid.UUID{eu.ID}, "slow_ms": 100}, http.StatusOK, eu.ID)
	put("not a web address", body{"url": "https://shop.example.com"}, http.StatusBadRequest, eu.ID)
	put("only one place", body{"also_from": []uuid.UUID{}}, http.StatusOK)

	// Agents that don't know pings aren't asked for any
	var config dto.AgentConfigResponse
	a.db.Model(&models.Service{}).Where("id = ?", shop.ID).Update("status", "up")
	if a.do("GET", "/api/agent/config?types=http,tcp,dns", "us-token", nil, &config); len(config.Services) != 0 {
		t.Errorf("without pings: %+v", config)
	}
	var unchecked models.Service
	if a.db.First(&unchecked, "id = ?", shop.ID); unchecked.Status != "unknown" {
		t.Errorf("a service that the agent can't check any more is %s", unchecked.Status)
	}
	if a.do("GET", "/api/agent/config?types=http,tcp,dns,ping", "us-token", nil, &config); len(config.Services) != 1 || config.Services[0].Type != "ping" {
		t.Errorf("with pings: %+v", config)
	}

	self := models.Agent{Name: services.BuiltinAgentName, Token: "self", BuiltIn: true, Status: services.AgentStatusActive}
	if err := a.db.Create(&self).Error; err != nil {
		t.Fatal(err)
	}
	var job dto.ServiceResponse
	if code := a.do("POST", "/api/admin/services", tok, body{"name": "Backup", "type": "heartbeat", "job_every": 3600}, &job); code != http.StatusCreated {
		t.Fatal(code)
	}
	var changed dto.ChangeServicesResponse
	if code := a.do("POST", "/api/admin/services/bulk", tok, body{"ids": []uuid.UUID{shop.ID, job.ID}, "also_from": []uuid.UUID{eu.ID}}, &changed); code != http.StatusOK || changed.Changed != 1 {
		t.Errorf("several at once: %d, %+v", code, changed)
	}
}

func TestTakeIncident(t *testing.T) {
	a := newAPI(t, "uptimehub_api_taken")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	a.createUser("viewer@example.com", "correct-horse-1", "viewer")
	tok := a.login("admin@example.com", "correct-horse-1")
	var incident models.Incident
	if code := a.do("POST", "/api/admin/incidents", tok, map[string]interface{}{"title": "Slow search", "severity": "minor", "status": "investigating"}, &incident); code != http.StatusCreated {
		t.Fatal(code)
	}
	path := "/api/admin/incidents/" + incident.ID.String()
	if code := a.do("POST", path+"/taken", a.login("viewer@example.com", "correct-horse-1"), nil, nil); code != http.StatusForbidden {
		t.Errorf("a viewer: %d", code)
	}
	if code := a.do("POST", path+"/taken", tok, nil, &incident); code != http.StatusOK || incident.TakenBy != "admin@example.com" || incident.TakenAt == nil {
		t.Errorf("take: %d, %+v", code, incident)
	}
	a.do("POST", path+"/taken", tok, nil, nil) // nothing new
	// Visitors don't get to see who
	var public []map[string]interface{}
	if a.do("GET", "/api/incidents", "", nil, &public); len(public) != 1 || public[0]["taken_by"] != nil {
		t.Errorf("public: %+v", public)
	}
	incident = models.Incident{}
	if code := a.do("DELETE", path+"/taken", tok, nil, &incident); code != http.StatusOK || incident.TakenBy != "" || incident.TakenAt != nil {
		t.Errorf("give back: %d, %+v", code, incident)
	}
	if want := []string{"admin@example.com is on it: Slow search", "admin@example.com is not on it any more: Slow search"}; !slices.Equal(a.told, want) {
		t.Errorf("the team hears %q", a.told)
	}

	a.do("PUT", path, tok, map[string]interface{}{"status": "resolved", "message": "Fast again"}, nil)
	for want, id := range map[int]string{http.StatusConflict: incident.ID.String(), http.StatusNotFound: uuid.NewString(), http.StatusBadRequest: "x"} {
		if code := a.do("POST", "/api/admin/incidents/"+id+"/taken", tok, nil, nil); code != want {
			t.Errorf("incident %s: %d, want %d", id, code, want)
		}
	}
}
