package handlers_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail/mailtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
	"github.com/stealthy-developer/UptimeHub/master/internal/visitors"
)

func TestScheduledJobs(t *testing.T) {
	a := newAPI(t, "uptimehub_api_jobs")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	a.createUser("viewer@example.com", "correct-horse-1", "viewer")
	tok := a.login("admin@example.com", "correct-horse-1")

	body := map[string]interface{}{"name": "Backup", "type": "heartbeat", "job_every": 86400}
	if code := a.do("POST", "/api/admin/services", tok, body, nil); code != http.StatusConflict {
		t.Errorf("without built-in checks: %d, want 409", code)
	}
	self := models.Agent{Name: "Built-in", Token: "self", BuiltIn: true, Status: services.AgentStatusActive}
	if err := a.db.Create(&self).Error; err != nil {
		t.Fatal(err)
	}
	if code := a.do("POST", "/api/admin/services", tok, map[string]interface{}{"name": "Backup", "type": "heartbeat", "job_every": 5}, nil); code != http.StatusBadRequest {
		t.Errorf("every 5 seconds: %d, want 400", code)
	}
	if code := a.do("POST", "/api/admin/services", tok, map[string]interface{}{"name": "x", "type": "http"}, nil); code != http.StatusBadRequest {
		t.Errorf("a website without an address: %d, want 400", code)
	}
	var job dto.ServiceResponse
	if code := a.do("POST", "/api/admin/services", tok, body, &job); code != http.StatusCreated || !strings.HasPrefix(job.PingPath, "/ping/") || job.JobGrace != 3600 || job.AgentID == nil || *job.AgentID != self.ID {
		t.Fatalf("create: %d, %+v", code, job)
	}

	// Only admins see the address, because it is a secret
	var detail dto.ServiceDetail
	if a.do("GET", "/api/admin/services/"+job.ID.String(), tok, nil, &detail); detail.PingPath != job.PingPath {
		t.Errorf("an admin sees %q", detail.PingPath)
	}
	detail = dto.ServiceDetail{}
	if a.do("GET", "/api/admin/services/"+job.ID.String(), a.login("viewer@example.com", "correct-horse-1"), nil, &detail); detail.PingPath != "" || detail.Service.Name != "Backup" {
		t.Errorf("a viewer sees %+v", detail)
	}

	call := func(method, path, text string) (int, string) {
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewBufferString(text)))
		return w.Code, w.Body.String()
	}
	for _, tt := range []struct {
		method, path, text string
		code               int
		problem            string
	}{
		{"GET", job.PingPath, "", 200, ""},
		{"POST", job.PingPath + "/1", "disk full\n", 200, "Job failed: exit code 1\ndisk full"},
		{"GET", job.PingPath + "/0", "", 200, ""},
		{"POST", job.PingPath + "/fail", strings.Repeat("x", 100000) + " the end", 200, "the end"},
		{"GET", job.PingPath + "/oops", "", 400, "the end"},
		{"GET", job.PingPath + "/256", "", 400, "the end"},
		{"GET", job.PingPath + "x", "", 404, "the end"},
		{"GET", "/ping/x", "", 404, "the end"},
	} {
		code, answer := call(tt.method, tt.path, tt.text)
		var now models.Service
		a.db.First(&now, "id = ?", job.ID)
		if code != tt.code || !strings.HasSuffix(now.LastPingProblem, tt.problem) || (tt.problem == "" && now.LastPingProblem != "") || now.LastPingAt == nil {
			t.Errorf("%s %s: %d %q, problem %q", tt.method, tt.path, code, answer, now.LastPingProblem)
		}
	}

	var changed dto.ServiceResponse
	if code := a.do("PUT", "/api/admin/services/"+job.ID.String(), tok, map[string]interface{}{"name": "Weekly backup", "job_every": 7 * 86400, "job_grace": 0, "type": "heartbeat", "url": ""}, &changed); code != http.StatusOK ||
		changed.Name != "Weekly backup" || changed.JobEvery != 7*86400 || changed.PingPath != job.PingPath || changed.LastPingAt == nil {
		t.Errorf("update: %d, %+v", code, changed)
	}
	if code := a.do("PUT", "/api/admin/services/"+job.ID.String(), tok, map[string]interface{}{"type": "http", "url": "https://a.example"}, nil); code != http.StatusBadRequest {
		t.Errorf("a job that becomes a website: %d, want 400", code)
	}
}

func TestWhatIsInTheFile(t *testing.T) {
	a := newAPI(t, "uptimehub_api_file")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	svc := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", Source: models.SourceFile, DiscoveryKey: "file/Shop"}
	channel := models.NotificationChannel{Name: "Ops", Type: "discord", Enabled: true, Source: models.SourceFile, Config: models.JSON{"webhook_url": "https://discord.example/secret"}}
	for _, row := range []interface{}{&svc, &channel} {
		if err := a.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		method, path string
		body         interface{}
	}{
		{"PUT", "/api/admin/services/" + svc.ID.String(), map[string]string{"name": "x"}},
		{"DELETE", "/api/admin/services/" + svc.ID.String(), nil},
		{"PUT", "/api/admin/alerts/channels/" + channel.ID.String(), map[string]interface{}{"name": "x", "type": "discord"}},
		{"DELETE", "/api/admin/alerts/channels/" + channel.ID.String(), nil},
	} {
		if code := a.do(tt.method, tt.path, tok, tt.body, nil); code != http.StatusConflict {
			t.Errorf("%s %s: %d, want 409", tt.method, tt.path, code)
		}
	}
	req := httptest.NewRequest("GET", "/api/admin/config-file/export", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	if text := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(text, "name: Shop") || strings.Contains(text, "discord.example") {
		t.Errorf("export: %d\n%s", w.Code, text)
	}
}

func TestSubscribers(t *testing.T) {
	a := newAPI(t, "uptimehub_api_subscribers")
	inbox := mailtest.New(t)
	service := visitors.New(a.db, mail.Account{Server: mail.Server{Host: inbox.Host, Port: inbox.Port}, From: "status@example.com"}, "https://status.example.com")
	service.Start(t.Context())
	h, off := handlers.NewSubscriberHandler(a.db, service), handlers.NewSubscriberHandler(a.db, nil)
	r := gin.New()
	r.POST("/api/subscribers", h.Subscribe)
	r.POST("/api/subscribers/confirm", h.Confirm)
	r.POST("/api/subscribers/unsubscribe", h.Unsubscribe)
	r.POST("/off", off.Subscribe)
	role := "admin"
	r.GET("/list", func(c *gin.Context) { c.Set("admin_role", role) }, h.List)
	r.POST("/test", func(c *gin.Context) { c.Set("admin_email", "admin@example.com") }, h.Test)
	send := func(method, path, page, kind, body string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		if page != "" {
			req.Header.Set(middleware.PageHeader, page)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	const asJSON, asForm = "application/json", "application/x-www-form-urlencoded"

	if code, _ := send("POST", "/off", "1", asJSON, `{"email":"ana@example.org"}`); code != http.StatusNotFound {
		t.Errorf("without a mail server: %d, want 404", code)
	}
	if code, _ := send("POST", "/api/subscribers", "", asJSON, `{"email":"ana@example.org"}`); code != http.StatusForbidden {
		t.Errorf("from another site: %d, want 403", code)
	}
	if code, _ := send("POST", "/api/subscribers", "1", asJSON, `{"email":"ana@example.org, ben@example.org"}`); code != http.StatusBadRequest {
		t.Errorf("two addresses: %d, want 400", code)
	}
	code, first := send("POST", "/api/subscribers", "1", asJSON, `{"email":"Ana@Example.org","language":"de"}`)
	if code != http.StatusAccepted {
		t.Fatalf("subscribe: %d %s", code, first)
	}
	link := regexp.MustCompile(`confirm=([0-9a-f]+)`).FindStringSubmatch(inbox.Wait(t).Text)
	if link == nil {
		t.Fatal("no link in the email")
	}
	if code, again := send("POST", "/api/subscribers", "1", asJSON, `{"email":"ana@example.org"}`); code != http.StatusAccepted || again != first {
		t.Errorf("the answer tells who has signed up: %d %s", code, again)
	}
	if code, text := send("POST", "/api/subscribers/confirm", "1", asJSON, `{"token":"`+link[1]+`"}`); code != http.StatusOK {
		t.Errorf("confirm: %d %s", code, text)
	}

	if _, text := send("GET", "/list", "", "", ""); !strings.Contains(text, `"confirmed":1`) || !strings.Contains(text, "ana@example.org") || !strings.Contains(text, `"language":"de"`) || strings.Contains(text, link[1]) {
		t.Errorf("for an admin: %s", text)
	}
	role = "viewer"
	if _, text := send("GET", "/list", "", "", ""); !strings.Contains(text, `"confirmed":1`) || strings.Contains(text, "ana@example.org") {
		t.Errorf("for a viewer: %s", text)
	}
	if code, text := send("POST", "/test", "", "", ""); code != http.StatusOK || inbox.Wait(t).To != "admin@example.com" {
		t.Errorf("test: %d %s", code, text)
	}

	// What a mail program sends when its own unsubscribe button is pressed
	if code, _ := send("POST", "/api/subscribers/unsubscribe?token="+link[1], "", asForm, "List-Unsubscribe=One-Click"); code != http.StatusOK {
		t.Errorf("one click: %d", code)
	}
	var left int64
	if a.db.Model(&models.Subscriber{}).Count(&left); left != 0 {
		t.Error("still subscribed")
	}

	limited := false
	for i := 0; i < 12 && !limited; i++ {
		code, _ := send("POST", "/api/subscribers", "1", asJSON, `{"email":"ana@example.org"}`)
		limited = code == http.StatusTooManyRequests
	}
	if !limited {
		t.Error("one visitor can sign up without end")
	}
}

// Visitors who got the old time of a maintenance get the new one too
func TestMovedMaintenanceIsNews(t *testing.T) {
	a := newAPI(t, "uptimehub_api_moved")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	now := time.Now().UTC().Truncate(time.Second)
	w := models.MaintenanceWindow{Title: "Move", ScheduledStart: now.Add(time.Hour), ScheduledEnd: now.Add(2 * time.Hour), MailedAt: &now}
	if err := a.db.Create(&w).Error; err != nil {
		t.Fatal(err)
	}
	mailed := func(title string, start time.Time) bool {
		t.Helper()
		if code := a.do("PUT", "/api/admin/maintenance/"+w.ID.String(), tok, map[string]interface{}{"title": title, "scheduled_start": start, "scheduled_end": now.Add(2 * time.Hour)}, nil); code != http.StatusOK {
			t.Fatalf("update: %d", code)
		}
		var saved models.MaintenanceWindow
		a.db.First(&saved, "id = ?", w.ID)
		return saved.MailedAt != nil
	}
	if !mailed("Big move", w.ScheduledStart) {
		t.Error("another title is no news")
	}
	if mailed("Big move", w.ScheduledStart.Add(time.Minute)) {
		t.Error("another time is news")
	}
}
