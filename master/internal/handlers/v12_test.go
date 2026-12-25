package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

func TestPlaceMetrics(t *testing.T) {
	a := newAPI(t, "uptimehub_api_place_metrics")
	create := func(row interface{}) {
		t.Helper()
		if err := a.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	europe := models.AgentGroup{Name: "europe", Token: "group"}
	create(&europe)
	agent := func(name string, group *models.AgentGroup, status string) models.Agent {
		agent := models.Agent{Name: name, Token: security.HashToken(name), Status: status}
		if group != nil {
			agent.AgentGroupID = &group.ID
		}
		create(&agent)
		return agent
	}
	eu, us := agent("eu", &europe, services.AgentStatusActive), agent("us", nil, services.AgentStatusActive)
	quiet, off := agent("quiet", nil, services.AgentStatusActive), agent("off", nil, "offline")
	shop := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", GroupName: "Customers", AgentID: &eu.ID,
		AlsoFrom: models.UUIDArray{us.ID, quiet.ID, off.ID}, Status: "up", CheckInterval: 30, Timeout: 10}
	alone := models.Service{Name: "Blog", Type: "http", URL: "https://blog.example.com", AgentID: &eu.ID, Status: "up", CheckInterval: 30, Timeout: 10}
	create(&shop)
	create(&alone)
	now := time.Now()
	for _, place := range []models.ServicePlace{
		{AgentID: eu.ID, IsUp: true, ResponseTime: 120, SeenAt: now},
		{AgentID: us.ID, ErrorMessage: "i/o timeout", ResponseTime: 10000, SeenAt: now},
		{AgentID: quiet.ID, IsUp: true, SeenAt: now.Add(-time.Hour)},
		{AgentID: off.ID, IsUp: true, SeenAt: now},
	} {
		place.ServiceID, place.CheckedAt = shop.ID, place.SeenAt
		create(&place)
	}

	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	got := w.Body.String()
	of := `{service_id="` + shop.ID.String() + `",service_name="Shop",service_group="Customers",agent=`
	for _, line := range []string{
		"# TYPE uptimehub_service_place_up gauge\n",
		"uptimehub_service_place_up" + of + `"eu",agent_group="europe"} 1` + "\n",
		"uptimehub_service_place_up" + of + `"us",agent_group=""} 0` + "\n",
		"uptimehub_service_place_response_time_seconds" + of + `"eu",agent_group="europe"} 0.12` + "\n",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in:\n%s", line, got)
		}
	}
	// Not those that don't report, and not a service with one place
	if n := strings.Count(got, "\nuptimehub_service_place_up{"); n != 2 {
		t.Errorf("%d places, want 2:\n%s", n, got)
	}
}
