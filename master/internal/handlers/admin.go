package handlers

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/ratelimit"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// AdminHandler handles admin-related API endpoints
type AdminHandler struct {
	db        *gorm.DB
	jwtSecret string

	// version of this server, shown in the admin pages
	version string

	// tellTeam sends a message to people, not to webhooks; it may be nil
	tellTeam func([]models.Service, func([]models.Service) *models.Incident)

	// noPasswords leaves single sign-on as the only way in
	noPasswords bool

	// Failed logins are limited per client IP and per account, or per browser
	// for one that the user has signed in with before
	loginByIP      *ratelimit.Limiter
	loginByAccount *ratelimit.Limiter
	loginByBrowser *ratelimit.Limiter
	// passwordChange limits guessing the current password in a session
	passwordChange *ratelimit.Limiter
}

// NewAdminHandler creates a new AdminHandler
func NewAdminHandler(db *gorm.DB, jwtSecret string) *AdminHandler {
	return &AdminHandler{
		db:             db,
		jwtSecret:      jwtSecret,
		loginByIP:      ratelimit.New(20, 15*time.Minute),
		loginByAccount: ratelimit.New(10, 15*time.Minute),
		loginByBrowser: ratelimit.New(10, 15*time.Minute),
		passwordChange: ratelimit.New(10, 15*time.Minute),
	}
}

// SetVersion sets the version that the admin pages show
func (h *AdminHandler) SetVersion(version string) { h.version = version }

// TellTeam sets what tells the team that somebody looks after an incident
func (h *AdminHandler) TellTeam(tell func([]models.Service, func([]models.Service) *models.Incident)) {
	h.tellTeam = tell
}

// TurnPasswordsOff leaves single sign-on as the only way to sign in
func (h *AdminHandler) TurnPasswordsOff() { h.noPasswords = true }

// dummyHash is compared against when the email is unknown, so a login for a
// missing account takes as long as one with a wrong password.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("uptimehub-dummy-password"), bcrypt.DefaultCost)

// Login handles POST /api/admin/login
func (h *AdminHandler) Login(c *gin.Context) {
	if h.noPasswords {
		c.JSON(http.StatusForbidden, dto.ErrorResponse{Error: "Signing in with a password is turned off"})
		return
	}
	var req dto.AdminLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	// Otherwise another site could sign somebody in, as somebody else
	if req.Cookie && !middleware.FromPage(c) {
		c.JSON(http.StatusForbidden, errNotOurPage)
		return
	}

	email := normalizeEmail(req.Email)
	var user models.AdminUser
	if err := h.db.Where("LOWER(email) = ?", email).Limit(1).Find(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Signing in failed", Message: "The database doesn't answer."})
		return
	}

	// The version is part of the account's key, so that a new password set by
	// an admin or by `server reset-password` works at once
	limits := []loginLimit{{h.loginByIP, c.ClientIP()}, {h.loginByAccount, fmt.Sprintf("%s#%d", email, user.TokenVersion)}}
	browser := h.knownBrowser(c, &user)
	if browser != "" {
		limits = []loginLimit{{h.loginByBrowser, browser}}
	}
	for _, l := range limits {
		if blocked, wait := l.limiter.Blocked(l.key); blocked {
			retry := int(wait.Seconds()) + 1
			c.Header("Retry-After", strconv.Itoa(retry))
			c.JSON(http.StatusTooManyRequests, dto.ErrorResponse{
				Error:   "Too many failed sign-in attempts",
				Message: fmt.Sprintf("Try again in %d minute(s).", (retry+59)/60),
			})
			return
		}
	}

	// Without such an account, or one with single sign-on only, the answer is
	// the same as for a wrong password and takes as long
	hash := []byte(user.PasswordHash)
	if len(hash) == 0 {
		hash = dummyHash
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(req.Password)); err != nil || user.PasswordHash == "" {
		for _, l := range limits {
			l.limiter.Fail(l.key)
		}
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Invalid credentials"})
		return
	}
	for _, l := range limits {
		if l.limiter != h.loginByIP { // somebody else may be guessing from there
			l.limiter.Reset(l.key)
		}
	}

	out := dto.AdminLoginResponse{Name: user.Name, Email: user.Email, Role: user.Role}
	var err error
	if req.Cookie {
		err = h.signIn(c, &user, browser)
	} else {
		out.Token, err = middleware.GenerateJWT(&user, h.jwtSecret)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to generate token"})
		return
	}
	c.JSON(http.StatusOK, out)
}

var errNotOurPage = dto.ErrorResponse{Error: "This request didn't come from UptimeHub's own pages", Message: "Send the header " + middleware.PageHeader + ", or use a token."}

// loginLimit is what a failed sign-in counts for
type loginLimit struct {
	limiter *ratelimit.Limiter
	key     string
}

// Logout handles POST /api/admin/logout. It needs no session, so that one that
// has ended can be put away too.
func (h *AdminHandler) Logout(c *gin.Context) {
	if !middleware.FromPage(c) {
		c.JSON(http.StatusForbidden, errNotOurPage)
		return
	}
	middleware.ClearSession(c, h.jwtSecret)
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Signed out"})
}

// ─── Agent Groups ───────────────────────────────────────────────────

// ListAgentGroups handles GET /api/admin/agent-groups
func (h *AdminHandler) ListAgentGroups(c *gin.Context) {
	var groups []models.AgentGroup
	if !h.load(c, "agent groups", h.db.Order("created_at DESC").Find(&groups)) {
		return
	}

	responses := make([]dto.AgentGroupResponse, 0, len(groups))
	for _, g := range groups {
		responses = append(responses, dto.AgentGroupResponse{
			ID:        g.ID,
			Name:      g.Name,
			CreatedAt: g.CreatedAt,
			// Intentionally omitting Token for list view
		})
	}

	c.JSON(http.StatusOK, responses)
}

// CreateAgentGroup handles POST /api/admin/agent-groups
func (h *AdminHandler) CreateAgentGroup(c *gin.Context) {
	var req dto.CreateAgentGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	token, err := generateToken(64) // generateToken is defined in agent.go
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to generate token"})
		return
	}

	var existing int64
	if err := h.db.Model(&models.AgentGroup{}).Where("name = ?", req.Name).Count(&existing).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create agent group"})
		return
	}
	if existing > 0 {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "An agent group with this name already exists"})
		return
	}

	group := models.AgentGroup{
		Name:  req.Name,
		Token: security.HashToken(token), // only the digest is stored
	}

	if err := h.db.Create(&group).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create agent group"})
		return
	}

	c.JSON(http.StatusCreated, dto.AgentGroupResponse{
		ID:        group.ID,
		Name:      group.Name,
		Token:     token, // plaintext is returned ONLY on creation
		CreatedAt: group.CreatedAt,
	})
}

// DeleteAgentGroup handles DELETE /api/admin/agent-groups/:id. It deletes the
// group's agents too. Their discovered services go with them; services added
// by hand are kept without an agent, as "unknown", until an admin moves them
// to another one.
func (h *AdminHandler) DeleteAgentGroup(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid group ID"})
		return
	}

	err = h.db.Transaction(func(tx *gorm.DB) error {
		var agentIDs []uuid.UUID
		if err := tx.Model(&models.Agent{}).Where("agent_group_id = ?", id).Pluck("id", &agentIDs).Error; err != nil {
			return err
		}
		if len(agentIDs) > 0 {
			if err := services.ReleaseAgentServices(tx, agentIDs); err != nil {
				return err
			}
			if err := tx.Where("id IN ?", agentIDs).Delete(&models.Agent{}).Error; err != nil {
				return err
			}
		}
		res := tx.Delete(&models.AgentGroup{}, "id = ?", id)
		if res.Error == nil && res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return res.Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Agent group not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete agent group"})
		return
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Agent group deleted"})
}

// ─── Agents ─────────────────────────────────────────────────────────

// ListAgents handles GET /api/admin/agents
func (h *AdminHandler) ListAgents(c *gin.Context) {
	var agents []models.Agent
	if !h.load(c, "agents", h.db.Preload("AgentGroup").Order("created_at DESC").Find(&agents)) {
		return
	}
	c.JSON(http.StatusOK, agents)
}

// DeleteAgent handles DELETE /api/admin/agents/:id, for agents that are gone.
// Their services are treated as in DeleteAgentGroup. One that still runs
// registers again by itself, unless its group is deleted.
func (h *AdminHandler) DeleteAgent(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid agent ID"})
		return
	}
	var agent models.Agent
	if !h.load(c, "the agent", h.db.Limit(1).Find(&agent, "id = ?", id)) {
		return
	}
	switch {
	case agent.ID == uuid.Nil:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Agent not found"})
		return
	case agent.BuiltIn:
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "The built-in checks can't be removed", Message: "Set BUILTIN_CHECKS=false to turn them off."})
		return
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if err := services.ReleaseAgentServices(tx, []uuid.UUID{id}); err != nil {
			return err
		}
		return tx.Delete(&models.Agent{}, "id = ?", id).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove the agent"})
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Agent removed"})
}

// load reports whether a query worked, and answers the request when it
// didn't. An empty list would say that there is nothing.
func (h *AdminHandler) load(c *gin.Context, what string, result *gorm.DB) bool {
	if result.Error == nil {
		return true
	}
	log.Printf("⚠️  Loading %s failed: %v", what, result.Error)
	c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load " + what})
	return false
}

// ─── Services ───────────────────────────────────────────────────────

// ListServices handles GET /api/admin/services
func (h *AdminHandler) ListServices(c *gin.Context) {
	var svcs []models.Service
	if !h.load(c, "services", h.db.Preload("Agent").Order("group_name, name").Find(&svcs)) {
		return
	}
	if err := services.AttachPlaces(h.db, svcs, time.Now()); err != nil {
		log.Printf("⚠️  Loading from where services fail didn't work: %v", err)
	}
	c.JSON(http.StatusOK, svcs)
}

// CreateService handles POST /api/admin/services
func (h *AdminHandler) CreateService(c *gin.Context) {
	var req dto.CreateServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if err := services.ValidateAddress(req.Type, req.URL); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid URL/Address format for select type", Message: err.Error()})
		return
	}
	if req.Type == services.ContainerCheck && !h.isBuiltinAgent(req.AgentID) {
		c.JSON(http.StatusBadRequest, errContainerAgent)
		return
	}
	if req.Type == services.Heartbeat {
		// Jobs call this server, whoever checks the other services
		var self models.Agent
		if !h.load(c, "the agents", h.db.Where("built_in").Limit(1).Find(&self)) {
			return
		}
		if self.ID == uuid.Nil || self.Status == services.AgentStatusInactive {
			c.JSON(http.StatusConflict, errNoBuiltinAgent)
			return
		}
		req.AgentID = &self.ID
	}
	places, err := services.CheckPlaces(h.db, req.Type, req.AgentID, req.AlsoFrom)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	service := models.Service{
		Name:             req.Name,
		Type:             req.Type,
		URL:              req.URL,
		AgentID:          req.AgentID,
		CheckInterval:    defaultInt(req.CheckInterval, 30),
		Timeout:          defaultInt(req.Timeout, 10),
		Retries:          defaultInt(req.Retries, 3),
		FailureThreshold: defaultInt(req.FailureThreshold, 3),
		IsPublic:         req.IsPublic,
		GroupName:        req.GroupName,
		Status:           "unknown",
		ExpectText:       req.ExpectText,
		StatusCodes:      strings.TrimSpace(req.StatusCodes),
		Headers:          req.Headers,
		SlowMs:           req.SlowMs,
		DNSRecord:        req.DNSRecord,
		AlsoFrom:         places,
	}
	if err := services.ValidateChecks(service); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	if req.Type == services.Heartbeat {
		if err := services.SetUpJob(&service, req.JobEvery, req.JobGrace); err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
			return
		}
	}

	if err := h.db.Create(&service).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create service"})
		return
	}

	service.HeaderNames = service.Headers.Names()
	c.JSON(http.StatusCreated, dto.ServiceResponse{Service: service, PingPath: services.PingPath(service)})
}

// UpdateService handles PUT /api/admin/services/:id
func (h *AdminHandler) UpdateService(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service ID"})
		return
	}

	var service models.Service
	if err := h.db.First(&service, id).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Service not found"})
		return
	}
	if service.Source == models.SourceFile {
		c.JSON(http.StatusConflict, errInFile)
		return
	}

	var req dto.UpdateServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	updates, refused := h.serviceUpdates(service, req)
	if refused != nil {
		c.JSON(refused.status, refused.body)
		return
	}
	h.saveService(c, service, updates)
}

// serviceUpdates returns the columns that a request changes, or why it can't
func (h *AdminHandler) serviceUpdates(service models.Service, req dto.UpdateServiceRequest) (map[string]interface{}, *refusal) {
	kind, agentID := service.Type, service.AgentID
	if req.Type != nil {
		kind = *req.Type
	}
	if req.URL != nil {
		if err := services.ValidateAddress(kind, *req.URL); err != nil {
			return nil, badRequest("Invalid URL for selected type", err.Error())
		}
	}
	if kind != service.Type && (kind == services.Heartbeat || service.Type == services.Heartbeat) {
		return nil, badRequest("A scheduled job and a service that is checked can't become one another", "Add a new one instead.")
	}
	if service.Type == services.Heartbeat {
		return jobUpdates(service, req)
	}

	if req.AgentID != nil {
		agentID = req.AgentID
	}
	if kind == services.ContainerCheck && !h.isBuiltinAgent(agentID) {
		return nil, &refusal{http.StatusBadRequest, errContainerAgent}
	}

	updates := make(map[string]interface{})
	if req.AgentID != nil && (service.AgentID == nil || *service.AgentID != *req.AgentID) {
		if service.Source == "discovered" {
			return nil, badRequest("Discovered services belong to the agent that found them", "")
		}
		if err := h.db.First(&models.Agent{}, "id = ?", *req.AgentID).Error; err != nil {
			return nil, badRequest("Agent not found", "")
		}
		updates["agent_id"] = *req.AgentID
		updates["status"] = "unknown" // until the new agent has checked it
	}
	if req.Name != nil {
		updates["name"] = *req.Name
	}
	if req.Type != nil {
		updates["type"] = *req.Type
	}
	if req.URL != nil {
		updates["url"] = *req.URL
	}
	if req.CheckInterval != nil {
		updates["check_interval"] = *req.CheckInterval
	}
	if req.Timeout != nil {
		updates["timeout"] = *req.Timeout
	}
	if req.Retries != nil {
		updates["retries"] = *req.Retries
	}
	if req.FailureThreshold != nil {
		updates["failure_threshold"] = *req.FailureThreshold
	}
	if req.IsPublic != nil {
		updates["is_public"] = *req.IsPublic
	}
	if req.GroupName != nil {
		updates["group_name"] = *req.GroupName
	}
	if err := changeChecks(service, req, updates); err != nil {
		return nil, badRequest("Invalid request", err.Error())
	}
	if err := h.changePlaces(service, req, kind, agentID, updates); err != nil {
		return nil, badRequest("Invalid request", err.Error())
	}
	return updates, nil
}

// changePlaces adds the other agents that check a service to updates. They
// also change when one of them becomes its own agent.
func (h *AdminHandler) changePlaces(service models.Service, req dto.UpdateServiceRequest, kind string, agentID *uuid.UUID, updates map[string]interface{}) error {
	_, moves := updates["agent_id"]
	if req.AlsoFrom == nil && !moves && kind == service.Type {
		return nil
	}
	want := []uuid.UUID(service.AlsoFrom)
	if kind == services.ContainerCheck {
		want = nil // it had them as another type
	}
	if req.AlsoFrom != nil {
		want = *req.AlsoFrom
	}
	places, err := services.CheckPlaces(h.db, kind, agentID, want)
	if err != nil {
		return err
	}
	if !slices.Equal(places, service.AlsoFrom) {
		updates["also_from"] = places
	}
	return nil
}

// changeChecks adds what the answer must look like, and from when on it is
// slow, to updates. It is given the service as it is, and what else changes.
func changeChecks(service models.Service, req dto.UpdateServiceRequest, updates map[string]interface{}) error {
	want := service
	if kind, ok := updates["type"].(string); ok {
		want.Type = kind
	}
	if address, ok := updates["url"].(string); ok {
		want.URL = address
	}
	if want.Type != service.Type {
		// These went with the old address
		want.ExpectText, want.StatusCodes, want.Headers, want.DNSRecord = "", "", nil, ""
		if !services.HasResponseTime(want.Type) {
			want.SlowMs = 0
		}
	}
	if req.DNSRecord != nil {
		want.DNSRecord = *req.DNSRecord
	}
	if req.Timeout != nil {
		want.Timeout = *req.Timeout
	}
	if req.ExpectText != nil {
		want.ExpectText = *req.ExpectText
	}
	if req.StatusCodes != nil {
		want.StatusCodes = strings.TrimSpace(*req.StatusCodes)
	}
	if req.SlowMs != nil {
		want.SlowMs = *req.SlowMs
	}
	kept := len(want.Headers) > 0
	if req.Headers != nil {
		want.Headers, kept = models.StringMap{}, false
		for name, value := range *req.Headers {
			if value != nil {
				want.Headers[name] = *value
				continue
			}
			stored, ok := service.Headers[name]
			if !ok {
				return fmt.Errorf("the header %s has no value yet", name)
			}
			want.Headers[name], kept = stored, true
		}
	}
	if address, ok := updates["url"].(string); ok && kept && !sameServer(address, service.URL) {
		// Whoever may change a service can't have its keys sent to themselves
		return errors.New("this address leads to another server, so enter the values of the headers again")
	}
	if err := services.ValidateChecks(want); err != nil {
		return err
	}
	if want.ExpectText != service.ExpectText {
		updates["expect_text"] = want.ExpectText
	}
	if want.StatusCodes != service.StatusCodes {
		updates["status_codes"] = want.StatusCodes
	}
	if !maps.Equal(want.Headers, service.Headers) {
		updates["headers"] = want.Headers
	}
	if want.DNSRecord != service.DNSRecord {
		updates["dns_record"] = want.DNSRecord
	}
	if want.SlowMs != service.SlowMs {
		updates["slow_ms"] = want.SlowMs
	}
	return nil
}

// sameServer reports whether two addresses lead to the same host, port and
// protocol
func sameServer(a, b string) bool {
	left, errA := url.Parse(a)
	right, errB := url.Parse(b)
	return errA == nil && errB == nil && left.Scheme == right.Scheme && strings.EqualFold(left.Host, right.Host)
}

// jobUpdates is serviceUpdates for a scheduled job, which has fewer settings
func jobUpdates(job models.Service, req dto.UpdateServiceRequest) (map[string]interface{}, *refusal) {
	updates := map[string]interface{}{}
	if req.JobEvery != nil || req.JobGrace != nil {
		every, grace := job.JobEvery, job.JobGrace
		if req.JobEvery != nil {
			every = *req.JobEvery
		}
		if req.JobGrace != nil {
			grace = *req.JobGrace
		}
		if err := services.SetUpJob(&job, every, grace); err != nil {
			return nil, badRequest("Invalid request", err.Error())
		}
		updates["job_every"], updates["job_grace"] = job.JobEvery, job.JobGrace
	}
	if req.Name != nil {
		updates["name"] = *req.Name
	}
	if req.IsPublic != nil {
		updates["is_public"] = *req.IsPublic
	}
	if req.GroupName != nil {
		updates["group_name"] = *req.GroupName
	}
	return updates, nil
}

// saveService stores what is new about a service and answers with all of it
func (h *AdminHandler) saveService(c *gin.Context, service models.Service, updates map[string]interface{}) {
	if len(updates) > 0 {
		if err := services.ChangeService(h.db, service, updates, time.Now()); err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update service"})
			return
		}
	}
	var saved models.Service
	if !h.load(c, "the service", h.db.First(&saved, "id = ?", service.ID)) {
		return
	}
	c.JSON(http.StatusOK, dto.ServiceResponse{Service: saved, PingPath: services.PingPath(saved)})
}

// DeleteService handles DELETE /api/admin/services/:id
func (h *AdminHandler) DeleteService(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service ID"})
		return
	}

	var service models.Service
	if !h.load(c, "the service", h.db.Limit(1).Find(&service, "id = ?", id)) {
		return
	}
	switch {
	case service.ID == uuid.Nil:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Service not found"})
		return
	case service.Source == models.SourceFile:
		c.JSON(http.StatusConflict, errInFile)
		return
	}

	// Its open incidents end with it
	if err := h.db.Transaction(func(tx *gorm.DB) error { return services.RemoveServices(tx, []uuid.UUID{id}) }); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete service"})
		return
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Service deleted"})
}

// ─── Maintenance ────────────────────────────────────────────────────

// ListMaintenance handles GET /api/admin/maintenance
func (h *AdminHandler) ListMaintenance(c *gin.Context) {
	var windows []models.MaintenanceWindow
	// Times that are over of one that repeats are only kept for the uptime
	if !h.load(c, "maintenance", h.db.Where("repeat_of IS NULL").Order("scheduled_start DESC").Find(&windows)) {
		return
	}
	c.JSON(http.StatusOK, windows)
}

// CreateMaintenance handles POST /api/admin/maintenance
func (h *AdminHandler) CreateMaintenance(c *gin.Context) {
	var req dto.CreateMaintenanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	window := models.MaintenanceWindow{
		Title:          req.Title,
		Description:    req.Description,
		ServiceIDs:     models.UUIDArray(req.ServiceIDs),
		ScheduledStart: req.ScheduledStart,
		ScheduledEnd:   req.ScheduledEnd,
		Repeats:        req.Repeats,
		TimeZone:       req.TimeZone,
	}
	if err := services.SetUpMaintenance(&window); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if err := h.db.Create(&window).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create maintenance window"})
		return
	}

	c.JSON(http.StatusCreated, window)
}

// UpdateMaintenance handles PUT /api/admin/maintenance/:id. What is left out
// stays as it is.
func (h *AdminHandler) UpdateMaintenance(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid maintenance ID"})
		return
	}

	var window models.MaintenanceWindow
	if err := h.db.First(&window, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Maintenance window not found"})
		return
	}

	var req dto.UpdateMaintenanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	start, end := window.ScheduledStart, window.ScheduledEnd
	change(&window.Title, req.Title)
	change(&window.Description, req.Description)
	change(&window.ScheduledStart, req.ScheduledStart)
	change(&window.ScheduledEnd, req.ScheduledEnd)
	change(&window.Repeats, req.Repeats)
	change(&window.TimeZone, req.TimeZone)
	if req.ServiceIDs != nil {
		window.ServiceIDs = models.UUIDArray(*req.ServiceIDs)
	}
	if !window.ScheduledStart.Equal(start) || !window.ScheduledEnd.Equal(end) {
		window.MailedAt = nil // visitors have the old time in their inbox
	}
	if err := services.SetUpMaintenance(&window); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if err := h.db.Save(&window).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update maintenance window"})
		return
	}

	c.JSON(http.StatusOK, window)
}

// DeleteMaintenance handles DELETE /api/admin/maintenance/:id
func (h *AdminHandler) DeleteMaintenance(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid maintenance ID"})
		return
	}

	res := h.db.Delete(&models.MaintenanceWindow{}, "id = ?", id)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete maintenance window"})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Maintenance window not found"})
		return
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Maintenance window deleted"})
}

// change sets a field to what a request says about it, if it does
func change[T any](field *T, sent *T) {
	if sent != nil {
		*field = *sent
	}
}

func defaultInt(val, def int) int {
	if val == 0 {
		return def
	}
	return val
}

// errInFile is the answer to changing something that CONFIG_FILE has
var errInFile = dto.ErrorResponse{Error: "This is set up in a file", Message: "Change it in the file that CONFIG_FILE names. UptimeHub reads it again by itself."}

var errNoBuiltinAgent = dto.ErrorResponse{Error: "This server watches nothing itself", Message: "Scheduled jobs need its built-in checks: remove BUILTIN_CHECKS=false."}

var errContainerAgent = dto.ErrorResponse{Error: "Only this server can check containers", Message: "Agents check over the network. Choose the built-in agent for a container."}

// isBuiltinAgent reports whether id is the master's own agent
func (h *AdminHandler) isBuiltinAgent(id *uuid.UUID) bool {
	if id == nil {
		return false
	}
	var n int64
	err := h.db.Model(&models.Agent{}).Where("id = ? AND built_in", *id).Count(&n).Error
	return err == nil && n > 0
}
