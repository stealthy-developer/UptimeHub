//go:build integration

// End-to-end tests of the HTTP API against a real PostgreSQL. Run with:
//
//	DATABASE_URL='host=localhost user=postgres password=postgres sslmode=disable' \
//	  go test -tags=integration ./internal/handlers/
package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

const testSecret = "integration-test-secret-integration-test"

type api struct {
	t      *testing.T
	db     *gorm.DB
	router *gin.Engine
}

func newAPI(t *testing.T, dbName string) *api {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	quiet := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, err := gorm.Open(postgres.Open(dsn), quiet)
	if err != nil {
		t.Fatal(err)
	}
	admin.Exec("DROP DATABASE IF EXISTS " + dbName)
	if err := admin.Exec("CREATE DATABASE " + dbName).Error; err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+dbName), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
		admin.Exec("DROP DATABASE IF EXISTS " + dbName)
	})
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	n := notifier.NewService(db)
	monitor := services.NewMonitorService(db, n)
	health := services.NewAgentHealthService(db, n, 3*time.Minute)
	adminH := handlers.NewAdminHandler(db, testSecret)
	agentH := handlers.NewAgentHandler(db, monitor, health)
	alertH := handlers.NewAlertHandler(db, n)
	healthH := handlers.NewHealthHandler(db, metrics.NewRegistry(), "")

	r := gin.New()
	r.Use(middleware.RequestID())
	r.GET("/readyz", healthH.Readyz)
	r.POST("/api/agent/register", agentH.Register)
	agent := r.Group("/api/agent", middleware.AgentAuth(db))
	agent.GET("/config", agentH.Config)
	r.POST("/api/admin/login", adminH.Login)
	a := r.Group("/api/admin", middleware.JWTAuth(db, testSecret), middleware.AdminOnlyWrites())
	a.GET("/me", adminH.Me)
	a.PUT("/me/password", adminH.ChangePassword)
	a.GET("/users", adminH.ListUsers)
	a.POST("/users", adminH.CreateUser)
	a.PUT("/users/:id", adminH.UpdateUser)
	a.DELETE("/users/:id", adminH.DeleteUser)
	a.POST("/agent-groups", adminH.CreateAgentGroup)
	a.GET("/services", adminH.ListServices)
	a.POST("/services", adminH.CreateService)
	a.PUT("/services/:id", adminH.UpdateService)
	a.POST("/maintenance", adminH.CreateMaintenance)
	a.PUT("/maintenance/:id", adminH.UpdateMaintenance)
	a.DELETE("/maintenance/:id", adminH.DeleteMaintenance)
	a.GET("/alerts/channels", alertH.ListChannels)
	a.POST("/alerts/channels", alertH.CreateChannel)
	a.PUT("/alerts/channels/:id", alertH.UpdateChannel)

	return &api{t: t, db: db, router: r}
}

// do sends a JSON request and decodes a JSON object response into out (if not nil).
func (a *api) do(method, path, token string, body interface{}, out interface{}) int {
	a.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	if out != nil && w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			a.t.Fatalf("%s %s: decode %q: %v", method, path, w.Body.String(), err)
		}
	}
	return w.Code
}

func (a *api) createUser(email, password, role string) {
	a.t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err := a.db.Create(&models.AdminUser{Email: email, PasswordHash: string(hash), Role: role}).Error; err != nil {
		a.t.Fatal(err)
	}
}

func (a *api) login(email, password string) string {
	a.t.Helper()
	var res struct{ Token, Role string }
	if code := a.do("POST", "/api/admin/login", "", map[string]string{"email": email, "password": password}, &res); code != http.StatusOK {
		a.t.Fatalf("login %s: status %d", email, code)
	}
	return res.Token
}

func TestLoginRateLimit(t *testing.T) {
	a := newAPI(t, "uptimehub_api_login")
	a.createUser("admin@example.com", "correct-horse-1", "admin")

	// Email matching ignores case
	a.login("Admin@Example.com", "correct-horse-1")

	for i := 0; i < 10; i++ {
		if code := a.do("POST", "/api/admin/login", "", map[string]string{"email": "admin@example.com", "password": "wrong-password"}, nil); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d, want 401", i+1, code)
		}
	}
	// The account is now blocked, even with the right password
	if code := a.do("POST", "/api/admin/login", "", map[string]string{"email": "admin@example.com", "password": "correct-horse-1"}, nil); code != http.StatusTooManyRequests {
		t.Fatalf("after 10 failures: status %d, want 429", code)
	}
}

func TestRolesAndSessions(t *testing.T) {
	a := newAPI(t, "uptimehub_api_roles")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	adminToken := a.login("admin@example.com", "correct-horse-1")

	// Weak passwords and unknown roles are refused
	if code := a.do("POST", "/api/admin/users", adminToken, map[string]string{"email": "v@example.com", "role": "viewer", "password": "short"}, nil); code != http.StatusBadRequest {
		t.Fatalf("weak password: %d", code)
	}
	if code := a.do("POST", "/api/admin/users", adminToken, map[string]string{"email": "v@example.com", "role": "owner", "password": "long-enough-1"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown role: %d", code)
	}
	var viewer struct{ ID string }
	if code := a.do("POST", "/api/admin/users", adminToken, map[string]string{"email": "v@example.com", "role": "viewer", "password": "long-enough-1"}, &viewer); code != http.StatusCreated {
		t.Fatalf("create viewer: %d", code)
	}
	if code := a.do("POST", "/api/admin/users", adminToken, map[string]string{"email": "V@example.com", "role": "viewer", "password": "long-enough-1"}, nil); code != http.StatusConflict {
		t.Fatalf("duplicate email: %d", code)
	}

	viewerToken := a.login("v@example.com", "long-enough-1")
	if code := a.do("GET", "/api/admin/services", viewerToken, nil, nil); code != http.StatusOK {
		t.Fatalf("viewer read: %d", code)
	}
	if code := a.do("POST", "/api/admin/services", viewerToken, map[string]string{"name": "x", "type": "http", "url": "https://x.example"}, nil); code != http.StatusForbidden {
		t.Fatalf("viewer write: %d", code)
	}

	// Changing the password returns a new token and ends the old session
	var changed struct{ Token string }
	if code := a.do("PUT", "/api/admin/me/password", viewerToken, map[string]string{"current_password": "long-enough-1", "new_password": "even-longer-2"}, &changed); code != http.StatusOK || changed.Token == "" {
		t.Fatalf("change password: %d", code)
	}
	if code := a.do("GET", "/api/admin/me", viewerToken, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("old token after password change: %d", code)
	}
	if code := a.do("GET", "/api/admin/me", changed.Token, nil, nil); code != http.StatusOK {
		t.Fatalf("new token: %d", code)
	}

	// The last admin can't be demoted or deleted, and nobody deletes themselves
	var me struct{ ID string }
	a.do("GET", "/api/admin/me", adminToken, nil, &me)
	if code := a.do("PUT", "/api/admin/users/"+me.ID, adminToken, map[string]string{"role": "viewer"}, nil); code != http.StatusConflict {
		t.Fatalf("demote last admin: %d", code)
	}
	if code := a.do("DELETE", "/api/admin/users/"+me.ID, adminToken, nil, nil); code != http.StatusBadRequest {
		t.Fatalf("delete self: %d", code)
	}

	// Deleting a user ends their session at once
	if code := a.do("DELETE", "/api/admin/users/"+viewer.ID, adminToken, nil, nil); code != http.StatusOK {
		t.Fatalf("delete viewer: %d", code)
	}
	if code := a.do("GET", "/api/admin/me", changed.Token, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("deleted user's token: %d", code)
	}
}

func TestMaintenanceAndServiceEdit(t *testing.T) {
	a := newAPI(t, "uptimehub_api_maint")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")

	var svc models.Service
	if code := a.do("POST", "/api/admin/services", tok, map[string]interface{}{"name": "api", "type": "http", "url": "https://api.example.com/health", "is_public": true}, &svc); code != http.StatusCreated {
		t.Fatalf("create service: %d", code)
	}
	if code := a.do("PUT", "/api/admin/services/"+svc.ID.String(), tok, map[string]interface{}{"is_public": false, "group_name": "prod"}, &svc); code != http.StatusOK || svc.IsPublic || svc.GroupName != "prod" {
		t.Fatalf("update service: %d %+v", code, svc)
	}

	now := time.Now().UTC()
	bad := map[string]interface{}{"title": "t", "scheduled_start": now, "scheduled_end": now.Add(-time.Hour)}
	if code := a.do("POST", "/api/admin/maintenance", tok, bad, nil); code != http.StatusBadRequest {
		t.Fatalf("end before start: %d", code)
	}
	var w models.MaintenanceWindow
	good := map[string]interface{}{"title": "upgrade", "service_ids": []string{svc.ID.String()}, "scheduled_start": now.Add(-time.Minute), "scheduled_end": now.Add(time.Hour)}
	if code := a.do("POST", "/api/admin/maintenance", tok, good, &w); code != http.StatusCreated {
		t.Fatalf("create maintenance: %d", code)
	}
	if !services.InMaintenance(a.db, svc.ID, now) {
		t.Fatal("service should be in maintenance")
	}

	good["title"] = "longer upgrade"
	good["service_ids"] = []string{}
	if code := a.do("PUT", "/api/admin/maintenance/"+w.ID.String(), tok, good, &w); code != http.StatusOK || w.Title != "longer upgrade" {
		t.Fatalf("update maintenance: %d %+v", code, w)
	}
	// An empty service list covers every service
	var other models.Service
	a.do("POST", "/api/admin/services", tok, map[string]interface{}{"name": "web", "type": "http", "url": "https://web.example.com"}, &other)
	if !services.InMaintenance(a.db, other.ID, now) {
		t.Fatal("empty service list should cover every service")
	}
	if code := a.do("DELETE", "/api/admin/maintenance/"+w.ID.String(), tok, nil, nil); code != http.StatusOK {
		t.Fatalf("delete maintenance: %d", code)
	}
	if code := a.do("DELETE", "/api/admin/maintenance/"+w.ID.String(), tok, nil, nil); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
	if services.InMaintenance(a.db, svc.ID, now) {
		t.Fatal("deleted window still applies")
	}
}

func TestSecretsAndTokens(t *testing.T) {
	a := newAPI(t, "uptimehub_api_secrets")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")

	// Alert channel secrets are masked and kept on update
	var ch models.NotificationChannel
	body := map[string]interface{}{"name": "mail", "type": "email", "enabled": true,
		"config": map[string]interface{}{"host": "smtp.example.com", "password": "hunter2"}}
	if code := a.do("POST", "/api/admin/alerts/channels", tok, body, &ch); code != http.StatusCreated {
		t.Fatalf("create channel: %d", code)
	}
	if ch.Config["password"] == "hunter2" {
		t.Fatal("password returned in plain text")
	}
	body["config"] = map[string]interface{}{"host": "smtp2.example.com", "password": ch.Config["password"]}
	if code := a.do("PUT", "/api/admin/alerts/channels/"+ch.ID.String(), tok, body, nil); code != http.StatusOK {
		t.Fatalf("update channel: %d", code)
	}
	var stored models.NotificationChannel
	a.db.First(&stored, "id = ?", ch.ID)
	if stored.Config["password"] != "hunter2" || stored.Config["host"] != "smtp2.example.com" {
		t.Fatalf("stored config wrong: %v", stored.Config)
	}

	// Enrollment and agent tokens are stored hashed and still work
	var group struct{ Token string }
	if code := a.do("POST", "/api/admin/agent-groups", tok, map[string]string{"name": "prod"}, &group); code != http.StatusCreated || group.Token == "" {
		t.Fatalf("create group: %d", code)
	}
	var storedGroup models.AgentGroup
	a.db.First(&storedGroup, "name = ?", "prod")
	if !strings.HasPrefix(storedGroup.Token, "sha256:") || strings.Contains(storedGroup.Token, group.Token) {
		t.Fatalf("enrollment token not hashed: %q", storedGroup.Token)
	}
	var reg struct{ Token string }
	if code := a.do("POST", "/api/agent/register", group.Token, map[string]string{"name": "agent-1"}, &reg); code != http.StatusCreated {
		t.Fatalf("register: %d", code)
	}
	if code := a.do("GET", "/api/agent/config", reg.Token, nil, nil); code != http.StatusOK {
		t.Fatalf("agent config with new token: %d", code)
	}
	if code := a.do("GET", "/api/agent/config", "wrong", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("agent config with wrong token: %d", code)
	}

	if code := a.do("GET", "/readyz", "", nil, nil); code != http.StatusOK {
		t.Fatalf("readyz: %d", code)
	}
}
