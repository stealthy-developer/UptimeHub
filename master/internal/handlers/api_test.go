// End-to-end tests of the HTTP API against a real database, see package dbtest
package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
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
	told   []string // messages to the team
}

func newAPI(t *testing.T, dbName string) *api {
	t.Helper()
	db := dbtest.New(t, dbName)

	gin.SetMode(gin.TestMode)
	n := notifier.NewService(db)
	monitor := services.NewMonitorService(db, services.NewOutageAlerts(db, n, true))
	health := services.NewAgentHealthService(db, n, 3*time.Minute)
	adminH := handlers.NewAdminHandler(db, testSecret)
	agentH := handlers.NewAgentHandler(db, monitor, health)
	alertH := handlers.NewAlertHandler(db, n)
	registry := metrics.NewRegistry()
	handlers.RegisterServiceMetrics(registry, db)
	healthH := handlers.NewHealthHandler(db, registry, "")

	r := gin.New()
	r.Use(middleware.RequestID())
	r.GET("/readyz", healthH.Readyz)
	r.GET("/metrics", healthH.Metrics)
	r.POST("/api/agent/register", agentH.Register)
	agent := r.Group("/api/agent", middleware.AgentAuth(db))
	agent.GET("/config", agentH.Config)
	agent.POST("/discovery", agentH.Discovery)
	agent.POST("/status", agentH.Status)
	publicH := handlers.NewPublicHandler(db, "")
	r.GET("/api/status", publicH.Status)
	r.GET("/api/status/:id/history", publicH.ServiceHistory)
	r.GET("/api/incidents", publicH.Incidents)
	r.GET("/api/badges/:id/:kind", publicH.Badge)
	r.GET("/feed.atom", publicH.Feed)
	siteH := handlers.NewSiteHandler(db, "")
	r.GET("/api/site", siteH.Get)
	r.GET("/api/site/logo", siteH.Logo)
	r.POST("/api/admin/login", adminH.Login)
	r.POST("/api/admin/logout", adminH.Logout)
	a := r.Group("/api/admin", middleware.JWTAuth(db, testSecret), middleware.AdminOnlyWrites())
	people := middleware.PeopleOnly()
	a.GET("/me", adminH.Me)
	a.PUT("/me/password", people, adminH.ChangePassword)
	a.POST("/me/sign-out-others", people, adminH.SignOutOthers)
	a.GET("/users", people, adminH.ListUsers)
	a.POST("/users", people, adminH.CreateUser)
	a.PUT("/users/:id", people, adminH.UpdateUser)
	a.DELETE("/users/:id", people, adminH.DeleteUser)
	a.GET("/api-keys", people, adminH.ListAPIKeys)
	a.POST("/api-keys", people, adminH.CreateAPIKey)
	a.DELETE("/api-keys/:id", people, adminH.DeleteAPIKey)
	a.PUT("/site", siteH.Update)
	a.PUT("/site/logo", siteH.SetLogo)
	a.DELETE("/site/logo", siteH.DeleteLogo)
	copyH := handlers.NewStatusCopyHandler(nil)
	a.GET("/status-copy", copyH.Get)
	a.POST("/status-copy", copyH.Now)
	a.GET("/agents", adminH.ListAgents)
	a.DELETE("/agents/:id", adminH.DeleteAgent)
	a.POST("/agent-groups", adminH.CreateAgentGroup)
	a.DELETE("/agent-groups/:id", adminH.DeleteAgentGroup)
	jobs := services.NewJobs(db, monitor, func() uuid.UUID { return services.BuiltinAgentID(db) })
	r.Match([]string{"GET", "POST"}, "/ping/:key", handlers.Ping(jobs))
	r.Match([]string{"GET", "POST"}, "/ping/:key/:result", handlers.Ping(jobs))
	a.DELETE("/alerts/channels/:id", alertH.DeleteChannel)
	fileH := handlers.NewConfigFileHandler(db, nil)
	a.GET("/config-file", fileH.Get)
	a.GET("/config-file/export", fileH.Export)
	a.GET("/services", adminH.ListServices)
	a.POST("/services", adminH.CreateService)
	a.GET("/services/:id", adminH.GetService)
	a.PUT("/services/:id", adminH.UpdateService)
	a.POST("/services/bulk", adminH.ChangeServices)
	a.GET("/containers", handlers.UnwatchedContainers(nil))
	r.GET("/api/maintenance", publicH.Maintenance)
	a.GET("/maintenance", adminH.ListMaintenance)
	a.POST("/maintenance", adminH.CreateMaintenance)
	a.PUT("/maintenance/:id", adminH.UpdateMaintenance)
	a.DELETE("/maintenance/:id", adminH.DeleteMaintenance)
	a.GET("/alerts/channels", alertH.ListChannels)
	a.POST("/alerts/channels", alertH.CreateChannel)
	a.PUT("/alerts/channels/:id", alertH.UpdateChannel)
	a.GET("/alerts/log", alertH.Log)
	a.POST("/alerts/drill", alertH.Drill)
	a.GET("/incidents", adminH.ListIncidents)
	a.POST("/incidents", adminH.CreateIncident)
	a.PUT("/incidents/:id", adminH.UpdateIncident)
	a.DELETE("/incidents/:id", adminH.DeleteIncident)
	a.POST("/incidents/:id/taken", adminH.TakeIncident)
	a.DELETE("/incidents/:id/taken", adminH.ReleaseIncident)
	a.DELETE("/services/:id", adminH.DeleteService)

	out := &api{t: t, db: db, router: r}
	adminH.TellTeam(func(svcs []models.Service, write func([]models.Service) *models.Incident) {
		out.told = append(out.told, write(svcs).Title)
	})
	return out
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
	if quiet, err := services.InMaintenance(a.db, svc.ID, now); err != nil || !quiet {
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
	if quiet, err := services.InMaintenance(a.db, other.ID, now); err != nil || !quiet {
		t.Fatal("empty service list should cover every service")
	}
	if code := a.do("DELETE", "/api/admin/maintenance/"+w.ID.String(), tok, nil, nil); code != http.StatusOK {
		t.Fatalf("delete maintenance: %d", code)
	}
	if code := a.do("DELETE", "/api/admin/maintenance/"+w.ID.String(), tok, nil, nil); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
	if quiet, err := services.InMaintenance(a.db, svc.ID, now); err != nil || quiet {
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
		"config": map[string]interface{}{"host": "smtp.example.com", "port": 587, "user": "me", "password": "hunter2", "from": "a@example.com", "to": []string{"b@example.com"}}}
	if code := a.do("POST", "/api/admin/alerts/channels", tok, body, &ch); code != http.StatusCreated {
		t.Fatalf("create channel: %d", code)
	}
	if ch.Config["password"] == "hunter2" {
		t.Fatal("password returned in plain text")
	}
	body["config"] = map[string]interface{}{"host": "smtp2.example.com", "port": 587, "user": "me", "password": ch.Config["password"], "from": "a@example.com", "to": []string{"b@example.com"}}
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

type testService struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	URL      string  `json:"url"`
	Status   string  `json:"status"`
	IsPublic bool    `json:"is_public"`
	AgentID  *string `json:"agent_id"`
}

// services lists all services by name
func (a *api) services(token string) map[string]testService {
	a.t.Helper()
	var list []testService
	if code := a.do("GET", "/api/admin/services", token, nil, &list); code != http.StatusOK {
		a.t.Fatalf("list services: %d", code)
	}
	out := map[string]testService{}
	for _, s := range list {
		out[s.Name] = s
	}
	return out
}

// publicNames returns the names on the public status page
func (a *api) publicNames() []string {
	a.t.Helper()
	var list []struct {
		Name string `json:"name"`
	}
	if code := a.do("GET", "/api/status", "", nil, &list); code != http.StatusOK {
		a.t.Fatalf("public status: %d", code)
	}
	names := []string{}
	for _, s := range list {
		names = append(names, s.Name)
	}
	return names
}

type testGroup struct{ ID, Token string }

func (a *api) createGroup(token, name string) testGroup {
	a.t.Helper()
	var g testGroup
	if code := a.do("POST", "/api/admin/agent-groups", token, map[string]string{"name": name}, &g); code != http.StatusCreated {
		a.t.Fatalf("create group %s: %d", name, code)
	}
	return g
}

type testAgent struct {
	AgentID string `json:"agent_id"`
	Token   string `json:"token"`
}

func (a *api) register(g testGroup, name, cluster string) testAgent {
	a.t.Helper()
	body := map[string]string{"name": name}
	if cluster != "" {
		body["cluster_id"] = cluster
	}
	var reg testAgent
	if code := a.do("POST", "/api/agent/register", g.Token, body, &reg); code != http.StatusCreated {
		a.t.Fatalf("register %s in %q: %d", name, cluster, code)
	}
	return reg
}

func (a *api) discover(agent testAgent, items ...map[string]string) {
	a.t.Helper()
	body := map[string]interface{}{"complete": true, "services": items}
	if code := a.do("POST", "/api/agent/discovery", agent.Token, body, nil); code != http.StatusOK {
		a.t.Fatalf("discovery: %d", code)
	}
}

func discovered(name string) map[string]string {
	return map[string]string{"key": "svc/shop/" + name, "name": name, "namespace": "shop",
		"url": "http://" + name + ".shop.svc.cluster.local:80/health"}
}

func TestServicesStayPrivate(t *testing.T) {
	a := newAPI(t, "uptimehub_api_private")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")

	agent := a.register(a.createGroup(tok, "prod"), "agent", "cluster-1")
	a.discover(agent, discovered("internal"))

	for name, public := range map[string]interface{}{"private": false, "public": true, "unset": nil} {
		body := map[string]interface{}{"name": name, "type": "http", "url": "https://x.example.com"}
		if public != nil {
			body["is_public"] = public
		}
		var svc testService
		if code := a.do("POST", "/api/admin/services", tok, body, &svc); code != http.StatusCreated {
			t.Fatalf("create %s: %d", name, code)
		}
		if svc.IsPublic != (name == "public") {
			t.Errorf("create %s returned is_public=%v", name, svc.IsPublic)
		}
	}

	for name, svc := range a.services(tok) {
		if svc.IsPublic != (name == "public") {
			t.Errorf("%s stored with is_public=%v", name, svc.IsPublic)
		}
	}
	if names := a.publicNames(); len(names) != 1 || names[0] != "public" {
		t.Errorf("public status page shows %v, want only [public]", names)
	}
}

func TestChannelEnabledFlag(t *testing.T) {
	a := newAPI(t, "uptimehub_api_channel")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")

	for _, tc := range []struct {
		name    string
		enabled interface{}
		want    bool
	}{{"off", false, false}, {"on", true, true}, {"unset", nil, true}} {
		body := map[string]interface{}{"name": tc.name, "type": "webhook", "config": map[string]string{"url": "https://x.example.com/hook"}}
		if tc.enabled != nil {
			body["enabled"] = tc.enabled
		}
		if code := a.do("POST", "/api/admin/alerts/channels", tok, body, nil); code != http.StatusCreated {
			t.Fatalf("create %s: %d", tc.name, code)
		}
		var stored models.NotificationChannel
		if err := a.db.First(&stored, "name = ?", tc.name).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Enabled != tc.want || stored.Config["url"] != "https://x.example.com/hook" {
			t.Errorf("%s: stored enabled=%v config=%v, want enabled=%v", tc.name, stored.Enabled, stored.Config, tc.want)
		}
	}
}

// Agents are named after their Helm release by default, so two clusters
// enrolled with one group token usually send the same name.
func TestSameAgentNameInTwoClusters(t *testing.T) {
	a := newAPI(t, "uptimehub_api_clusters")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	group := a.createGroup(tok, "prod")

	// An agent from before 0.1.1 keeps its identity when it is upgraded
	old := a.register(group, "uptimehub-agent", "")
	first := a.register(group, "uptimehub-agent", "11111111-aaaa")
	if first.AgentID != old.AgentID {
		t.Fatal("an upgraded agent became a new agent")
	}
	second := a.register(group, "uptimehub-agent", "22222222-bbbb")
	if second.AgentID == first.AgentID {
		t.Fatal("two clusters share one agent")
	}

	a.discover(first, discovered("one"))
	a.discover(second, discovered("two"))
	a.discover(first, discovered("one"))
	svcs := a.services(tok)
	if len(svcs) != 2 {
		t.Fatalf("services = %v, want one from each cluster", svcs)
	}
	if code := a.do("GET", "/api/agent/config", first.Token, nil, nil); code != http.StatusOK {
		t.Fatalf("the first cluster's token stopped working: %d", code)
	}

	// Restarted agents get their own identity back
	if again := a.register(group, "uptimehub-agent", "11111111-aaaa"); again.AgentID != first.AgentID {
		t.Error("first cluster not recognized after a restart")
	}
	if again := a.register(group, "uptimehub-agent", "22222222-bbbb"); again.AgentID != second.AgentID {
		t.Error("second cluster not recognized after a restart")
	}

	var agents []struct{ Name string }
	a.do("GET", "/api/admin/agents", tok, nil, &agents)
	names := map[string]bool{}
	for _, ag := range agents {
		names[ag.Name] = true
	}
	if len(agents) != 2 || !names["uptimehub-agent"] || !names["uptimehub-agent-22222222"] {
		t.Errorf("agents = %v", names)
	}
}

func TestDeleteAgentGroupReleasesServices(t *testing.T) {
	a := newAPI(t, "uptimehub_api_group")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	group := a.createGroup(tok, "prod")
	agent := a.register(group, "agent", "cluster-1")
	other := a.register(a.createGroup(tok, "other"), "agent", "cluster-2")
	a.discover(agent, discovered("found"))
	a.discover(other, discovered("elsewhere"))

	var manual testService
	if code := a.do("POST", "/api/admin/services", tok, map[string]interface{}{
		"name": "manual", "type": "http", "url": "https://x.example.com", "is_public": true, "agent_id": agent.AgentID}, &manual); code != http.StatusCreated {
		t.Fatalf("create service: %d", code)
	}
	a.db.Model(&models.Service{}).Where("1 = 1").Update("status", "up")

	if code := a.do("POST", "/api/admin/agent-groups", tok, map[string]string{"name": "prod"}, nil); code != http.StatusConflict {
		t.Errorf("duplicate group name: %d, want 409", code)
	}
	if code := a.do("DELETE", "/api/admin/agent-groups/"+group.ID, tok, nil, nil); code != http.StatusOK {
		t.Fatalf("delete group: %d", code)
	}

	svcs := a.services(tok)
	if _, ok := svcs["shop/found"]; ok {
		t.Error("discovered service outlived its agent")
	}
	if s := svcs["shop/elsewhere"]; s.Status != "up" || s.AgentID == nil {
		t.Errorf("another group's service changed: %+v", s)
	}
	if s := svcs["manual"]; s.Status != "unknown" || s.AgentID != nil {
		t.Errorf("manual service not released: %+v", s)
	}

	// The manual service can move to another agent, a discovered one can't
	var moved testService
	if code := a.do("PUT", "/api/admin/services/"+manual.ID, tok, map[string]string{"agent_id": other.AgentID}, &moved); code != http.StatusOK || moved.AgentID == nil || *moved.AgentID != other.AgentID {
		t.Errorf("move service: %d %+v", code, moved)
	}
	if code := a.do("PUT", "/api/admin/services/"+manual.ID, tok, map[string]string{"agent_id": agent.AgentID}, nil); code != http.StatusBadRequest {
		t.Errorf("move to a deleted agent: %d, want 400", code)
	}
	again := a.register(a.createGroup(tok, "prod"), "agent", "cluster-1") // the name is free again
	if code := a.do("PUT", "/api/admin/services/"+svcs["shop/elsewhere"].ID, tok, map[string]string{"agent_id": again.AgentID}, nil); code != http.StatusBadRequest {
		t.Errorf("move a discovered service: %d, want 400", code)
	}
}

func TestDiscoveredCheckType(t *testing.T) {
	a := newAPI(t, "uptimehub_api_type")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := a.register(a.createGroup(tok, "prod"), "agent", "cluster-1")

	// Agents before 0.1.1 send no type and check databases over HTTP
	a.discover(agent, discovered("db"))
	before := a.services(tok)["shop/db"]
	if before.Type != "http" {
		t.Fatalf("type = %q, want http", before.Type)
	}
	item := discovered("db")
	item["type"], item["url"] = "tcp", "db.shop.svc.cluster.local:5432"
	a.discover(agent, item)
	after := a.services(tok)["shop/db"]
	if after.ID != before.ID || after.Type != "tcp" || after.URL != item["url"] {
		t.Errorf("after the agent's upgrade: %+v", after)
	}

	item["type"] = "icmp"
	if code := a.do("POST", "/api/agent/discovery", agent.Token, map[string]interface{}{"services": []interface{}{item}}, nil); code != http.StatusBadRequest {
		t.Errorf("unknown type: %d, want 400", code)
	}
}

func TestUptimeIsEmptyWithoutData(t *testing.T) {
	a := newAPI(t, "uptimehub_api_nodata")
	if err := a.db.Create(&models.Service{Name: "new", Type: "http", URL: "https://x.example.com", IsPublic: true}).Error; err != nil {
		t.Fatal(err)
	}
	var list []map[string]interface{}
	a.do("GET", "/api/status", "", nil, &list)
	if len(list) != 1 {
		t.Fatalf("status = %v", list)
	}
	if v, ok := list[0]["uptime_pct"]; !ok || v != nil {
		t.Errorf("uptime_pct = %v, want null before the first check", v)
	}
}

func TestContainerServicesNeedThisServer(t *testing.T) {
	a := newAPI(t, "uptimehub_api_containers")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	remote := a.register(a.createGroup(tok, "production"), "eu", "cluster-1")
	builtin := models.Agent{Name: "Built-in", Token: "x", BuiltIn: true, Status: "active"}
	if err := a.db.Create(&builtin).Error; err != nil {
		t.Fatal(err)
	}

	var svc models.Service
	create := func(kind, url string, agent interface{}) int {
		return a.do("POST", "/api/admin/services", tok, map[string]interface{}{"name": "db", "type": kind, "url": url, "agent_id": agent}, &svc)
	}
	for _, tt := range []struct {
		url   string
		agent interface{}
		want  int
	}{
		{"shop-db-1", nil, http.StatusBadRequest},
		{"shop-db-1", remote.AgentID, http.StatusBadRequest},
		{"http://shop-db-1", builtin.ID, http.StatusBadRequest},
		{"../other", builtin.ID, http.StatusBadRequest},
		{"shop-db-1", builtin.ID, http.StatusCreated},
	} {
		if code := create("container", tt.url, tt.agent); code != tt.want {
			t.Errorf("container %q on agent %v: %d, want %d", tt.url, tt.agent, code, tt.want)
		}
	}

	path := "/api/admin/services/" + svc.ID.String()
	if code := a.do("PUT", path, tok, map[string]interface{}{"agent_id": remote.AgentID}, nil); code != http.StatusBadRequest {
		t.Errorf("moving a container check to an agent elsewhere: %d", code)
	}
	if code := a.do("PUT", path, tok, map[string]interface{}{"name": "Database"}, nil); code != http.StatusOK {
		t.Errorf("renaming a container check: %d", code)
	}

	var list struct {
		Connected bool
		Unwatched []interface{}
	}
	if code := a.do("GET", "/api/admin/containers", tok, nil, &list); code != http.StatusOK || list.Connected || list.Unwatched == nil {
		t.Errorf("without Docker: %d %+v", code, list)
	}
}

func TestChannelTypes(t *testing.T) {
	a := newAPI(t, "uptimehub_api_channel_types")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	type config = map[string]interface{}
	hook := config{"webhook_url": "https://hooks.example.com/x"}
	for kind, needs := range map[string]config{"discord": hook, "teams": hook, "slack": hook, "telegram": {"bot_token": "t", "chat_id": -100123}, "ntfy": {"topic": "t"},
		"email": {"host": "smtp.example.com", "port": 587, "from": "a@example.com", "to": []string{"b@example.com"}}, "webhook": {"url": "https://hooks.example.com/x"}} {
		create := func(what string, settings config, want int) {
			t.Helper()
			if code := a.do("POST", "/api/admin/alerts/channels", tok, map[string]interface{}{"name": kind, "type": kind, "config": settings}, nil); code != want {
				t.Errorf("%s %s: %d, want %d", kind, what, code, want)
			}
		}
		create("with what it needs", needs, http.StatusCreated)
		create("without settings", nil, http.StatusBadRequest)
		withMore := config{"hosst": "x"}
		for name, value := range needs {
			withMore[name] = value
		}
		create("with a setting that doesn't exist", withMore, http.StatusBadRequest)
	}
	for _, kind := range []string{"pigeon", ""} {
		if code := a.do("POST", "/api/admin/alerts/channels", tok, map[string]interface{}{"name": "x", "type": kind, "config": hook}, nil); code != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", kind, code)
		}
	}
}

func TestChangesAndCertificatesOfServices(t *testing.T) {
	a := newAPI(t, "uptimehub_api_changes")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := a.register(a.createGroup(tok, "production"), "eu", "cluster-1")

	item := func(version string) map[string]interface{} {
		return map[string]interface{}{"key": "svc/shop/web", "name": "web", "namespace": "shop", "type": "http", "url": "https://web.example.com",
			"release": map[string]string{"version": version, "setup": "hash", "started": ""}}
	}
	discover := func(items ...interface{}) {
		t.Helper()
		body := map[string]interface{}{"complete": true, "services": append([]interface{}{}, items...)}
		if code := a.do("POST", "/api/agent/discovery", agent.Token, body, nil); code != http.StatusOK {
			t.Fatalf("discovery: %d", code)
		}
	}
	discover(item("shop/web:1.4"))
	id := a.services(tok)["shop/web"].ID
	path := "/api/admin/services/" + id

	expires := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	a.report(agent, id, map[string]interface{}{"is_up": true, "status_code": 200, "cert_expires_at": expires})
	a.waitForStatus(id, "up")
	discover(item("shop/web:1.5"))
	failed := map[string]interface{}{"is_up": false, "error_message": "unhealthy status code: 502", "status_code": 502}
	a.db.Model(&models.Service{}).Where("id = ?", id).Update("failure_threshold", 1)
	time.Sleep(20 * time.Millisecond)
	a.report(agent, id, failed)

	var detail dto.ServiceDetail
	for i := 0; i < 100 && len(detail.Incidents) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
		if code := a.do("GET", path, tok, nil, &detail); code != http.StatusOK {
			t.Fatalf("detail: %d", code)
		}
	}
	if len(detail.Incidents) != 1 || len(detail.Incidents[0].Changes) != 1 || detail.Incidents[0].Changes[0].Summary != "New version: shop/web:1.4 → shop/web:1.5" {
		t.Fatalf("incidents = %+v", detail.Incidents)
	}
	if detail.Service.Version != "shop/web:1.5" || detail.Service.CertExpiresAt == nil || !detail.Service.CertExpiresAt.Equal(expires) {
		t.Errorf("service = %+v", detail.Service)
	}
	if got := a.metrics(); !strings.Contains(got, "uptimehub_service_certificate_expiry_timestamp_seconds{") {
		t.Error("the certificate is missing from the metrics")
	}
	var list []models.Incident
	if code := a.do("GET", "/api/admin/incidents", tok, nil, &list); code != http.StatusOK || len(list) != 1 || len(list[0].Changes) != 1 || list[0].OutageID == nil {
		t.Errorf("incidents: %d, %+v", code, list)
	}

	// The public pages say nothing about versions
	a.db.Model(&models.Service{}).Where("id = ?", id).Update("is_public", true)
	for _, public := range []string{"/api/status", "/api/incidents"} {
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, httptest.NewRequest("GET", public, nil))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "shop/web:1") || strings.Contains(w.Body.String(), "cert") {
			t.Errorf("%s: %d %s", public, w.Code, w.Body)
		}
	}

	// Another address forgets what was behind the old one
	if code := a.do("PUT", path, tok, map[string]string{"url": "https://other.example.com"}, nil); code != http.StatusOK {
		t.Fatalf("update: %d", code)
	}
	if a.do("GET", path, tok, nil, &detail); len(detail.Changes) != 2 || detail.Changes[0].Kind != "settings" {
		t.Errorf("changes = %+v", detail.Changes)
	}
	var svc models.Service
	a.db.First(&svc, "id = ?", id)
	if svc.Version != "" || svc.CertExpiresAt != nil {
		t.Errorf("service still has version %q and certificate %v", svc.Version, svc.CertExpiresAt)
	}

	// Gone from the cluster: nothing would close its incident any more
	discover()
	var open int64
	a.db.Model(&models.Incident{}).Where("resolved_at IS NULL").Count(&open)
	if open != 0 {
		t.Errorf("%d incidents of the removed service are still open", open)
	}
}

func TestFireDrill(t *testing.T) {
	a := newAPI(t, "uptimehub_api_drill")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	a.createUser("viewer@example.com", "correct-horse-2", "viewer")
	tok := a.login("admin@example.com", "correct-horse-1")

	var got atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got.Add(1) }))
	defer receiver.Close()
	if err := a.db.Create(&models.NotificationChannel{Name: "team", Type: "slack", Config: models.JSON{"webhook_url": receiver.URL}, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	svc := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", CheckInterval: 30, FailureThreshold: 3}
	if err := a.db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}

	body := map[string]string{"service_id": svc.ID.String()}
	if code := a.do("POST", "/api/admin/alerts/drill", a.login("viewer@example.com", "correct-horse-2"), body, nil); code != http.StatusForbidden {
		t.Errorf("a viewer's drill: %d, want 403", code)
	}
	var res dto.DrillResponse
	if code := a.do("POST", "/api/admin/alerts/drill", tok, body, &res); code != http.StatusOK {
		t.Fatalf("drill: %d", code)
	}
	if got.Load() != 2 || res.Service != "Shop" || len(res.Channels) != 1 || !res.Channels[0].Sent || res.NoticedFrom != 20 || res.NoticedTo != 50 {
		t.Errorf("%d alerts, %+v", got.Load(), res)
	}
	if code := a.do("POST", "/api/admin/alerts/drill", tok, map[string]string{}, nil); code != http.StatusBadRequest {
		t.Errorf("no service: %d, want 400", code)
	}
	if code := a.do("POST", "/api/admin/alerts/drill", tok, map[string]string{"service_id": "5f0c1a52-6f0e-4b7c-9f35-0d9b1f1f0a11"}, nil); code != http.StatusNotFound {
		t.Errorf("unknown service: %d, want 404", code)
	}
}
