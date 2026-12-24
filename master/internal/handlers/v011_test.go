package handlers_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

func TestDNSService(t *testing.T) {
	a := newAPI(t, "uptimehub_api_dns")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := models.Agent{Name: "eu", Token: security.HashToken("agent-token"), Status: services.AgentStatusActive}
	if err := a.db.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	type body = map[string]interface{}
	for name, b := range map[string]body{
		"no record":         {"name": "Mail", "type": "dns", "url": "example.com", "agent_id": agent.ID},
		"a web address":     {"name": "Mail", "type": "dns", "url": "https://example.com", "dns_record": "MX", "agent_id": agent.ID},
		"not an address":    {"name": "Shop", "type": "dns", "url": "example.com", "dns_record": "A", "expect_text": "mail", "agent_id": agent.ID},
		"slow":              {"name": "Shop", "type": "dns", "url": "example.com", "dns_record": "A", "slow_ms": 100, "agent_id": agent.ID},
		"a record on a web": {"name": "Shop", "type": "http", "url": "https://example.com", "dns_record": "A", "agent_id": agent.ID},
	} {
		if code := a.do("POST", "/api/admin/services", tok, b, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	var svc dto.ServiceResponse
	if code := a.do("POST", "/api/admin/services", tok, body{"name": "Mail", "type": "dns", "url": "example.com", "dns_record": "MX", "expect_text": "mail.example.com", "agent_id": agent.ID}, &svc); code != http.StatusCreated || svc.DNSRecord != "MX" {
		t.Fatalf("create: %d, %+v", code, svc)
	}

	// An old agent would take the name for a web address
	var config dto.AgentConfigResponse
	if a.do("GET", "/api/agent/config", "agent-token", nil, &config); len(config.Services) != 0 {
		t.Errorf("an old agent gets %+v", config)
	}
	if a.do("GET", "/api/agent/config?types=http,tcp,dns", "agent-token", nil, &config); len(config.Services) != 1 || config.Services[0].Record != "MX" || config.Services[0].Text != "mail.example.com" {
		t.Errorf("a new one gets %+v", config)
	}

	path := "/api/admin/services/" + svc.ID.String()
	if code := a.do("PUT", path, tok, body{"dns_record": "TXT"}, nil); code != http.StatusOK {
		t.Errorf("another record: %d", code)
	}
	if code := a.do("PUT", path, tok, body{"type": "http", "url": "https://example.com"}, nil); code != http.StatusOK {
		t.Errorf("another type: %d", code)
	}
	var saved models.Service
	if a.db.First(&saved, "id = ?", svc.ID); saved.DNSRecord != "" || saved.ExpectText != "" || saved.Type != "http" {
		t.Errorf("stored %+v", saved)
	}

	// When its domain runs out, once the registry was asked
	var detail dto.ServiceDetail
	if a.do("GET", path, tok, nil, &detail); detail.Domain != nil {
		t.Errorf("domain: %+v", detail.Domain)
	}
	now := time.Now().UTC().Truncate(time.Second)
	expires := now.AddDate(0, 1, 0)
	if err := a.db.Create(&models.Domain{Name: "example.com", ExpiresAt: &expires, LookedAt: &now, NextLook: now}).Error; err != nil {
		t.Fatal(err)
	}
	if a.do("GET", path, tok, nil, &detail); detail.Domain == nil || !detail.Domain.ExpiresAt.Equal(expires) {
		t.Errorf("domain: %+v", detail.Domain)
	}
}

func TestChangeServicesAtOnce(t *testing.T) {
	a := newAPI(t, "uptimehub_api_bulk")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	eu := models.Agent{Name: "eu", Token: "eu", Status: services.AgentStatusActive}
	us := models.Agent{Name: "us", Token: "us", Status: services.AgentStatusActive}
	self := models.Agent{Name: services.BuiltinAgentName, Token: "self", BuiltIn: true, Status: services.AgentStatusActive}
	for _, agent := range []*models.Agent{&eu, &us, &self} {
		if err := a.db.Create(agent).Error; err != nil {
			t.Fatal(err)
		}
	}
	add := func(svc models.Service) uuid.UUID {
		t.Helper()
		svc.CheckInterval, svc.Timeout, svc.FailureThreshold, svc.Retries, svc.Status = 30, 10, 3, 3, "up"
		if err := a.db.Create(&svc).Error; err != nil {
			t.Fatal(err)
		}
		return svc.ID
	}
	shop := add(models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", AgentID: &eu.ID, SlowMs: 5000})
	db := add(models.Service{Name: "Database", Type: "tcp", URL: "db:5432", AgentID: &eu.ID, GroupName: "Data"})
	job := add(models.Service{Name: "Backup", Type: services.Heartbeat, JobEvery: 3600, JobGrace: 60, AgentID: &self.ID})
	found := add(models.Service{Name: "Found", Type: "tcp", URL: "x:1", AgentID: &eu.ID, Source: models.SourceDiscovered, DiscoveryKey: "svc/a/b"})
	file := add(models.Service{Name: "In the file", Type: "tcp", URL: "y:1", AgentID: &eu.ID, Source: models.SourceFile, DiscoveryKey: "file/y"})

	stored := func(id uuid.UUID) models.Service {
		var svc models.Service
		a.db.Limit(1).Find(&svc, "id = ?", id)
		return svc
	}
	var answer dto.ChangeServicesResponse
	change := func(step string, body map[string]interface{}, want int, ids ...uuid.UUID) {
		t.Helper()
		body["ids"] = ids
		answer = dto.ChangeServicesResponse{}
		if code := a.do("POST", "/api/admin/services/bulk", tok, body, &answer); code != want {
			t.Errorf("%s: %d, want %d", step, code, want)
		}
	}
	type body = map[string]interface{}

	change("a group, public, more often", body{"group_name": "Store", "is_public": true, "check_interval": 60}, http.StatusOK, shop, db, job)
	if answer.Changed != 3 {
		t.Errorf("changed %d", answer.Changed)
	}
	for _, id := range []uuid.UUID{shop, db, job} {
		if svc := stored(id); svc.GroupName != "Store" || !svc.IsPublic || (svc.CheckInterval != 60) != (id == job) || svc.Status != "up" {
			t.Errorf("%s: %+v", svc.Name, svc)
		}
	}
	change("another agent", body{"agent_id": us.ID}, http.StatusOK, shop, db)
	if svc := stored(db); *svc.AgentID != us.ID || svc.Status != "unknown" {
		t.Errorf("moved: %+v", svc)
	}

	// All or nothing
	change("one can't move", body{"agent_id": self.ID, "group_name": "Half"}, http.StatusBadRequest, shop, db, found)
	change("one would never be slow", body{"timeout": 5, "group_name": "Half"}, http.StatusBadRequest, db, shop)
	change("one is in the file", body{"group_name": "Half"}, http.StatusConflict, db, file)
	change("one is gone", body{"group_name": "Half"}, http.StatusNotFound, db, uuid.New())
	change("nothing to do", body{}, http.StatusBadRequest, db)
	change("both", body{"delete": true, "group_name": "Half"}, http.StatusBadRequest, db)
	change("nobody", body{"group_name": "Half"}, http.StatusBadRequest)
	change("too often", body{"check_interval": 0}, http.StatusBadRequest, db)
	change("deleting one in the file", body{"delete": true}, http.StatusConflict, db, file)
	if svc := stored(db); svc.GroupName != "Store" || *svc.AgentID != us.ID {
		t.Errorf("half of it was done: %+v", svc)
	}

	change("delete", body{"delete": true}, http.StatusOK, shop, job)
	if answer.Deleted != 2 || stored(shop).ID != uuid.Nil || stored(job).ID != uuid.Nil || stored(db).ID == uuid.Nil {
		t.Errorf("deleted %d", answer.Deleted)
	}
}

func TestResponseTimesForVisitors(t *testing.T) {
	a := newAPI(t, "uptimehub_api_speed")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	shop := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", IsPublic: true}
	quiet := models.Service{Name: "Backup", Type: services.Heartbeat, IsPublic: true}
	for _, svc := range []*models.Service{&shop, &quiet} {
		if err := a.db.Create(svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	hour := time.Now().UTC().Truncate(time.Hour)
	row := func(svc models.Service, ago, ms, good int) {
		t.Helper()
		start := hour.Add(-time.Duration(ago) * time.Hour)
		if err := a.db.Create(&models.UptimeAggregation{ServiceID: svc.ID, PeriodStart: start, PeriodEnd: start.Add(time.Hour), PeriodType: "hourly", TotalChecks: 100, Successful: good, UptimePct: float64(good), AvgResponseMs: ms}).Error; err != nil {
			t.Fatal(err)
		}
	}
	row(shop, 25, 9000, 100) // too long ago
	row(shop, 24, 100, 100)
	row(shop, 2, 0, 0) // was down
	row(shop, 1, 400, 50)
	row(quiet, 1, 0, 100)

	speeds := func() (shop, job dto.PublicServiceStatus) {
		var list []dto.PublicServiceStatus
		a.do("GET", "/api/status", "", nil, &list)
		for _, svc := range list {
			if svc.Name == "Shop" {
				shop = svc
			} else {
				job = svc
			}
		}
		return shop, job
	}
	if s, _ := speeds(); s.ResponseMs != nil || s.ResponseTimes != nil {
		t.Errorf("shown without asking: %+v", s)
	}
	var site dto.SiteResponse
	if code := a.do("PUT", "/api/admin/site", tok, map[string]interface{}{"title": "Acme", "response_times": true}, &site); code != http.StatusOK || !site.ResponseTimes {
		t.Fatalf("save: %d, %+v", code, site)
	}
	s, job := speeds()
	if s.ResponseMs == nil || *s.ResponseMs != 200 || len(s.ResponseTimes) != 24 || *s.ResponseTimes[0] != 100 || s.ResponseTimes[22] != nil || *s.ResponseTimes[23] != 400 {
		t.Errorf("shop: %+v", s)
	}
	if job.ResponseMs != nil || job.ResponseTimes != nil {
		t.Errorf("job: %+v", job)
	}
	page, err := handlers.StatusPage(a.db)(t.Context())
	if err != nil || len(page.Services) != 2 || page.Services[0].ResponseMs != nil || *page.Services[1].ResponseMs != 200 {
		t.Errorf("the copy: %v, %+v", err, page.Services)
	}
}
