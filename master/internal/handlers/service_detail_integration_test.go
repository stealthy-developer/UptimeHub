//go:build integration

package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// report sends check results as the agent, oldest first
func (a *api) report(agent testAgent, serviceID string, results ...map[string]interface{}) {
	a.t.Helper()
	now := time.Now().UTC()
	for i := range results {
		results[i]["service_id"] = serviceID
		results[i]["checked_at"] = now.Add(-time.Duration(len(results)-i) * 10 * time.Second)
	}
	if code := a.do("POST", "/api/agent/status", agent.Token, map[string]interface{}{"results": results}, nil); code != http.StatusOK {
		a.t.Fatalf("report: %d", code)
	}
}

// waitForStatus waits for the background status update after a report
func (a *api) waitForStatus(serviceID, want string) {
	a.t.Helper()
	var svc models.Service
	for i := 0; i < 100; i++ {
		a.db.First(&svc, "id = ?", serviceID)
		if svc.Status == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	a.t.Fatalf("service is %q, want %q", svc.Status, want)
}

func (a *api) metrics() string {
	a.t.Helper()
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != http.StatusOK {
		a.t.Fatalf("metrics: %d", w.Code)
	}
	return w.Body.String()
}

func TestWhyAServiceIsDown(t *testing.T) {
	a := newAPI(t, "uptimehub_api_why")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := a.register(a.createGroup(tok, "production"), "eu", "cluster-1")
	a.discover(agent, discovered("checkout"))
	id := a.services(tok)["shop/checkout"].ID
	path := "/api/admin/services/" + id

	// Before the first check there is nothing to show, and nothing breaks
	var detail dto.ServiceDetail
	if code := a.do("GET", path, tok, nil, &detail); code != http.StatusOK {
		t.Fatalf("detail without checks: %d", code)
	}
	if detail.LastCheck != nil || detail.Uptime.Day != nil || detail.Uptime.Month != nil || detail.Points == nil || len(detail.Points) != 0 {
		t.Fatalf("detail without checks: %+v", detail)
	}
	if strings.Contains(a.metrics(), "uptimehub_service_up{") {
		t.Fatal("a service that was never checked is neither up nor down")
	}

	const internal = "checkout.shop.svc.cluster.local"
	fail := func() map[string]interface{} {
		return map[string]interface{}{"is_up": false, "response_time_ms": 3,
			"error_message": `request failed: Get "http://` + internal + `/health": dial tcp 10.96.0.12:80: connect: connection refused`}
	}
	ok := map[string]interface{}{"is_up": true, "status_code": 200, "response_time_ms": 40}
	a.report(agent, id, ok, fail(), fail(), fail())
	a.waitForStatus(id, "down")

	// The incident opens right after the status changes
	var incident models.Incident
	for i := 0; i < 100 && incident.ID == uuid.Nil; i++ {
		a.db.Where("service_id = ?", id).Limit(1).Find(&incident)
		time.Sleep(20 * time.Millisecond)
	}
	if incident.Cause != "Connection refused" {
		t.Fatalf("incident cause = %q, want Connection refused", incident.Cause)
	}

	detail = dto.ServiceDetail{}
	if code := a.do("GET", path+"?hours=3", tok, nil, &detail); code != http.StatusOK {
		t.Fatalf("detail: %d", code)
	}
	if detail.LastCheck == nil || detail.LastCheck.Reason != "Connection refused" || !strings.Contains(detail.LastCheck.Error, internal) {
		t.Errorf("last check = %+v, want the reason and the full error", detail.LastCheck)
	}
	if len(detail.Failures) != 3 || len(detail.Incidents) != 1 || detail.Hours != 3 {
		t.Errorf("failures %d, incidents %d, hours %d; want 3, 1, 3", len(detail.Failures), len(detail.Incidents), detail.Hours)
	}
	checks, failures := 0, 0
	for _, p := range detail.Points {
		checks, failures = checks+p.Checks, failures+p.Failures
		if p.AvgMs != nil && *p.AvgMs != 40 {
			t.Errorf("average response %d ms, want 40 (failed checks don't count)", *p.AvgMs)
		}
	}
	if checks != 4 || failures != 3 {
		t.Errorf("chart has %d checks and %d failures, want 4 and 3", checks, failures)
	}
	if detail.Uptime.Day == nil || *detail.Uptime.Day <= 0 || *detail.Uptime.Day >= 100 {
		t.Errorf("uptime of the last day = %v, want between 0 and 100", detail.Uptime.Day)
	}

	m := a.metrics()
	for _, want := range []string{
		`service_name="shop/checkout",service_group="shop",agent="eu",agent_group="production"} 0` + "\n",
		`status="down"} 1`,
		`uptimehub_agent_up{agent="eu",agent_group="production"} 1`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("metrics miss %q:\n%s", want, m)
		}
	}

	// The status page says nothing about the cause or the address
	a.db.Model(&models.Service{}).Where("id = ?", id).Update("is_public", true)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, httptest.NewRequest("GET", "/api/incidents", nil))
	if body := w.Body.String(); !strings.Contains(body, "shop/checkout") || strings.Contains(body, "refused") || strings.Contains(body, internal) {
		t.Errorf("public incidents: %s", body)
	}
}

func TestServiceDetailRequests(t *testing.T) {
	a := newAPI(t, "uptimehub_api_detail")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	missing := "/api/admin/services/" + uuid.NewString()

	for path, want := range map[string]int{
		"/api/admin/services/nope": http.StatusBadRequest,
		missing:                    http.StatusNotFound,
		missing + "?hours=5":       http.StatusBadRequest,
		missing + "?hours=x":       http.StatusBadRequest,
	} {
		if code := a.do("GET", path, tok, nil, nil); code != want {
			t.Errorf("GET %s: %d, want %d", path, code, want)
		}
	}
	if code := a.do("GET", missing, "", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("without signing in: %d, want 401", code)
	}
}

// The longer charts reach back to when only summaries are left
func TestServiceChartIncludesSummaries(t *testing.T) {
	a := newAPI(t, "uptimehub_api_summaries")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := a.register(a.createGroup(tok, "production"), "eu", "cluster-1")
	a.discover(agent, discovered("checkout"))
	id := a.services(tok)["shop/checkout"].ID
	a.report(agent, id, map[string]interface{}{"is_up": true, "status_code": 200, "response_time_ms": 40})

	slowest := 300
	old := time.Now().UTC().AddDate(0, 0, -60).Truncate(24 * time.Hour)
	if err := a.db.Create(&[]models.CheckSummary{
		{ServiceID: uuid.MustParse(id), PeriodStart: old, Checks: 30, Failures: 10, TotalMs: 2000, MaxMs: &slowest},
		{ServiceID: uuid.MustParse(id), PeriodStart: old.Add(15 * time.Minute), Checks: 30, Failures: 30},
	}).Error; err != nil {
		t.Fatal(err)
	}

	points := func(hours string) []dto.CheckPoint {
		var detail dto.ServiceDetail
		if code := a.do("GET", "/api/admin/services/"+id+"?hours="+hours, tok, nil, &detail); code != http.StatusOK {
			t.Fatalf("detail: %d", code)
		}
		return detail.Points
	}
	if p := points("720"); len(p) != 1 {
		t.Errorf("30 days: %d points, want only today's", len(p))
	}
	p := points("2160")
	if len(p) != 2 {
		t.Fatalf("90 days: %d points, want 2", len(p))
	}
	if first := p[0]; first.Checks != 60 || first.Failures != 40 || first.AvgMs == nil || *first.AvgMs != 100 || first.MaxMs == nil || *first.MaxMs != 300 {
		t.Errorf("summed-up day = %+v, want 60 checks, 40 failures, 100 ms on average and 300 ms at most", first)
	}
}
