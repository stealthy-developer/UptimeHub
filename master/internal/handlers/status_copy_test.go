package handlers_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/statuscopy"
)

// The copy is open to everybody and stays where it is, so it may only have
// what the public status page shows
func TestStatusCopy(t *testing.T) {
	a := newAPI(t, "uptimehub_api_status_copy")
	now := time.Now().UTC().Truncate(time.Second)
	create := func(what interface{}) {
		t.Helper()
		if err := a.db.Create(what).Error; err != nil {
			t.Fatal(err)
		}
	}
	shop := models.Service{Name: "Shop", Type: "http", URL: "https://shop.internal.example/health", Status: "down", IsPublic: true, GroupName: "Sales"}
	payroll := models.Service{Name: "Payroll", Type: "http", URL: "https://payroll.internal.example", Status: "down", GroupName: "Finance"}
	create(&shop)
	create(&payroll)
	for i, pct := range []float64{100, 90} {
		day := now.Truncate(24*time.Hour).AddDate(0, 0, i-2)
		create(&models.UptimeAggregation{ServiceID: shop.ID, PeriodType: "daily", PeriodStart: day, PeriodEnd: day.AddDate(0, 0, 1), UptimePct: pct})
		create(&models.UptimeAggregation{ServiceID: payroll.ID, PeriodType: "daily", PeriodStart: day, PeriodEnd: day.AddDate(0, 0, 1), UptimePct: 12.34})
	}
	create(&models.Incident{ServiceID: &shop.ID, Title: "Shop is experiencing issues", Status: "investigating", Severity: "major", StartedAt: now,
		Description: "Automated incident: Shop (https://shop.internal.example/health) is not responding", Cause: "HTTP 503",
		Updates: []models.IncidentUpdate{{Status: "investigating", Message: "We are on it"}}})
	create(&models.Incident{ServiceID: &payroll.ID, Title: "Payroll is experiencing issues", Status: "investigating", StartedAt: now})
	create(&models.Incident{Title: "Our provider had an outage", Status: "resolved", StartedAt: now.Add(-time.Hour), ResolvedAt: &now, IsManual: true})
	create(&models.MaintenanceWindow{Title: "New disks", ScheduledStart: now.Add(time.Hour), ScheduledEnd: now.Add(2 * time.Hour)})

	dir := t.TempDir()
	copier, err := statuscopy.New(statuscopy.Config{To: dir, Interval: time.Minute}, handlers.StatusPage(a.db), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := handlers.NewStatusCopyHandler(copier)
	a.router.GET("/on", h.Get)
	a.router.POST("/on", h.Now)
	registry := metrics.NewRegistry()
	handlers.RegisterStatusCopyMetrics(registry, copier)
	a.router.GET("/on/metrics", func(c *gin.Context) { registry.Render(c.Writer) })

	if w := a.send("GET", "/on/metrics", "", nil); !strings.Contains(w.Body.String(), "uptimehub_status_copy_timestamp_seconds 0") {
		t.Errorf("metrics before the first copy: %s", w.Body)
	}
	var state dto.StatusCopyResponse
	if code := a.do("GET", "/on", "", nil, &state); code != http.StatusOK || !state.Enabled || state.CopiedAt != nil {
		t.Errorf("before the first copy: %d %+v", code, state)
	}
	if code := a.do("POST", "/on", "", nil, &state); code != http.StatusOK || state.CopiedAt == nil || state.Problem != "" {
		t.Fatalf("copy: %d %+v", code, state.State)
	}
	file := filepath.Join(dir, "index.html")
	read := func() string {
		page, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(page)
	}
	page := read()
	for _, want := range []string{"Shop", "Sales", ">95.00%</bdi> uptime", "<h2 class=\"now down\"><span data-t=outage>", "We are on it", "Our provider had an outage", "New disks"} {
		if !strings.Contains(page, want) {
			t.Errorf("the copy lacks %q", want)
		}
	}
	for _, secret := range []string{"Payroll", "Finance", "12.34", "internal.example", "HTTP 503", shop.ID.String()} {
		if strings.Contains(page, secret) {
			t.Errorf("the copy tells %q", secret)
		}
	}

	// Made private: gone with the next copy
	a.db.Model(&models.Service{}).Where("id = ?", shop.ID).Update("is_public", false)
	a.do("POST", "/on", "", nil, nil)
	if page := read(); strings.Contains(page, "Shop") || !strings.Contains(page, "<span data-t=empty>") {
		t.Error("the copy still shows a service that is private now")
	}

	// Without a database the last copy stays
	last := read()
	pool, _ := a.db.DB()
	pool.Close()
	state = dto.StatusCopyResponse{}
	if code := a.do("POST", "/on", "", nil, &state); code != http.StatusOK || state.Problem == "" {
		t.Errorf("without a database: %d %+v", code, state.State)
	}
	if read() != last {
		t.Error("the copy was replaced without a database")
	}
}

func TestStatusCopyOff(t *testing.T) {
	a := newAPI(t, "uptimehub_api_status_copy_off")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	a.createUser("viewer@example.com", "correct-horse-1", "viewer")
	tok, viewer := a.login("admin@example.com", "correct-horse-1"), a.login("viewer@example.com", "correct-horse-1")
	var state map[string]interface{}
	if code := a.do("GET", "/api/admin/status-copy", viewer, nil, &state); code != http.StatusOK || len(state) != 1 || state["enabled"] != false {
		t.Errorf("get: %d %v", code, state)
	}
	if code := a.do("POST", "/api/admin/status-copy", tok, nil, nil); code != http.StatusConflict {
		t.Errorf("copy: %d, want 409", code)
	}
	if code := a.do("POST", "/api/admin/status-copy", viewer, nil, nil); code != http.StatusForbidden {
		t.Errorf("a viewer's copy: %d, want 403", code)
	}
	if code := a.do("GET", "/api/admin/status-copy", "", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("a stranger: %d, want 401", code)
	}
}
