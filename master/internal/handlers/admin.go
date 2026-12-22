package handlers

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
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

	// noPasswords leaves single sign-on as the only way in
	noPasswords bool

	// Failed logins are limited per client IP and per account
	loginByIP      *ratelimit.Limiter
	loginByAccount *ratelimit.Limiter
}

// NewAdminHandler creates a new AdminHandler
func NewAdminHandler(db *gorm.DB, jwtSecret string) *AdminHandler {
	return &AdminHandler{
		db:             db,
		jwtSecret:      jwtSecret,
		loginByIP:      ratelimit.New(20, 15*time.Minute),
		loginByAccount: ratelimit.New(10, 15*time.Minute),
	}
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

	ipKey := c.ClientIP()
	accountKey := normalizeEmail(req.Email)
	for _, l := range []struct {
		limiter *ratelimit.Limiter
		key     string
	}{{h.loginByIP, ipKey}, {h.loginByAccount, accountKey}} {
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

	fail := func() {
		h.loginByIP.Fail(ipKey)
		h.loginByAccount.Fail(accountKey)
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Invalid credentials"})
	}

	var user models.AdminUser
	if err := h.db.Where("LOWER(email) = ?", accountKey).First(&user).Error; err != nil {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password))
		fail()
		return
	}

	hash := []byte(user.PasswordHash)
	if len(hash) == 0 {
		hash = dummyHash // single sign-on only; answers like a wrong password
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(req.Password)); err != nil || user.PasswordHash == "" {
		fail()
		return
	}

	h.loginByAccount.Reset(accountKey)

	token, err := middleware.GenerateJWT(&user, h.jwtSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to generate token"})
		return
	}

	c.JSON(http.StatusOK, dto.AdminLoginResponse{
		Token: token,
		Name:  user.Name,
		Email: user.Email,
		Role:  user.Role,
	})
}

// ─── Agent Groups ───────────────────────────────────────────────────

// ListAgentGroups handles GET /api/admin/agent-groups
func (h *AdminHandler) ListAgentGroups(c *gin.Context) {
	var groups []models.AgentGroup
	h.db.Order("created_at DESC").Find(&groups)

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
		return tx.Delete(&models.AgentGroup{}, id).Error
	})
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
	h.db.Preload("AgentGroup").Order("created_at DESC").Find(&agents)
	c.JSON(http.StatusOK, agents)
}

// ─── Services ───────────────────────────────────────────────────────

// ListServices handles GET /api/admin/services
func (h *AdminHandler) ListServices(c *gin.Context) {
	var svcs []models.Service
	h.db.Preload("Agent").Order("group_name, name").Find(&svcs)
	c.JSON(http.StatusOK, svcs)
}

// CreateService handles POST /api/admin/services
func (h *AdminHandler) CreateService(c *gin.Context) {
	var req dto.CreateServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if err := validateServiceURL(req.Type, req.URL); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid URL/Address format for select type", Message: err.Error()})
		return
	}
	if req.Type == services.ContainerCheck && !h.isBuiltinAgent(req.AgentID) {
		c.JSON(http.StatusBadRequest, errContainerAgent)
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
	}

	if err := h.db.Create(&service).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create service"})
		return
	}

	c.JSON(http.StatusCreated, service)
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

	var req dto.UpdateServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if req.URL != nil && req.Type != nil {
		if err := validateServiceURL(*req.Type, *req.URL); err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid URL for selected type", Message: err.Error()})
			return
		}
	} else if req.URL != nil {
		// Verify against existing type
		if err := validateServiceURL(service.Type, *req.URL); err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid URL for selected type", Message: err.Error()})
			return
		}
	}

	kind, agentID := service.Type, service.AgentID
	if req.Type != nil {
		kind = *req.Type
	}
	if req.AgentID != nil {
		agentID = req.AgentID
	}
	if kind == services.ContainerCheck && !h.isBuiltinAgent(agentID) {
		c.JSON(http.StatusBadRequest, errContainerAgent)
		return
	}

	updates := make(map[string]interface{})
	if req.AgentID != nil && (service.AgentID == nil || *service.AgentID != *req.AgentID) {
		if service.Source == "discovered" {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Discovered services belong to the agent that found them"})
			return
		}
		if err := h.db.First(&models.Agent{}, "id = ?", *req.AgentID).Error; err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Agent not found"})
			return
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

	moved := (req.URL != nil && *req.URL != service.URL) || (req.Type != nil && *req.Type != service.Type)
	if moved {
		// What was known about the old address says nothing about the new one
		updates["version"], updates["release_state"], updates["cert_expires_at"], updates["cert_warned"] = "", "", nil, 0
	}

	h.db.Model(&service).Updates(updates)
	h.db.First(&service, id)
	if moved {
		if err := services.RecordChange(h.db, service.ID, services.ChangeSettings, "Checked at another address", time.Now()); err != nil {
			log.Printf("⚠️  Recording a change of %s failed: %v", service.Name, err)
		}
	}

	c.JSON(http.StatusOK, service)
}

// DeleteService handles DELETE /api/admin/services/:id
func (h *AdminHandler) DeleteService(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service ID"})
		return
	}

	// Its open incidents end with it
	if err := h.db.Transaction(func(tx *gorm.DB) error { return services.RemoveServices(tx, []uuid.UUID{id}) }); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete service"})
		return
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Service deleted"})
}

// ─── Incidents ──────────────────────────────────────────────────────

// ListIncidents handles GET /api/admin/incidents
func (h *AdminHandler) ListIncidents(c *gin.Context) {
	var incidents []models.Incident
	h.db.Preload("Updates").Preload("Service").Order("created_at DESC").Find(&incidents)
	if err := services.AttachChanges(h.db, incidents); err != nil {
		log.Printf("⚠️  Loading what changed before incidents failed: %v", err)
	}
	c.JSON(http.StatusOK, incidents)
}

// CreateIncident handles POST /api/admin/incidents
func (h *AdminHandler) CreateIncident(c *gin.Context) {
	var req dto.CreateIncidentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	incident := models.Incident{
		ServiceID:   req.ServiceID,
		Title:       req.Title,
		Description: req.Description,
		Status:      req.Status,
		Severity:    req.Severity,
		StartedAt:   time.Now(),
		IsManual:    true,
	}

	if err := h.db.Create(&incident).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create incident"})
		return
	}

	// Create initial update
	update := models.IncidentUpdate{
		IncidentID: incident.ID,
		Status:     req.Status,
		Message:    req.Description,
	}
	h.db.Create(&update)

	c.JSON(http.StatusCreated, incident)
}

// UpdateIncident handles PUT /api/admin/incidents/:id
func (h *AdminHandler) UpdateIncident(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid incident ID"})
		return
	}

	var incident models.Incident
	if err := h.db.First(&incident, id).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Incident not found"})
		return
	}

	var req dto.UpdateIncidentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	updates := map[string]interface{}{"status": req.Status}
	if req.Status == "resolved" {
		now := time.Now()
		updates["resolved_at"] = now
		// Whoever resolves it by hand knows, so no alert says so
		updates["recovery_alerted_at"] = now
	}

	h.db.Model(&incident).Updates(updates)

	// Add incident update
	update := models.IncidentUpdate{
		IncidentID: incident.ID,
		Status:     req.Status,
		Message:    req.Message,
	}
	h.db.Create(&update)

	h.db.Preload("Updates").First(&incident, id)
	c.JSON(http.StatusOK, incident)
}

// ─── Maintenance ────────────────────────────────────────────────────

// ListMaintenance handles GET /api/admin/maintenance
func (h *AdminHandler) ListMaintenance(c *gin.Context) {
	var windows []models.MaintenanceWindow
	h.db.Order("scheduled_start DESC").Find(&windows)
	c.JSON(http.StatusOK, windows)
}

// CreateMaintenance handles POST /api/admin/maintenance
func (h *AdminHandler) CreateMaintenance(c *gin.Context) {
	var req dto.CreateMaintenanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	if !req.ScheduledEnd.After(req.ScheduledStart) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "scheduled_end must be after scheduled_start"})
		return
	}

	window := models.MaintenanceWindow{
		Title:          req.Title,
		Description:    req.Description,
		ServiceIDs:     models.UUIDArray(req.ServiceIDs),
		ScheduledStart: req.ScheduledStart,
		ScheduledEnd:   req.ScheduledEnd,
	}

	if err := h.db.Create(&window).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create maintenance window"})
		return
	}

	c.JSON(http.StatusCreated, window)
}

// UpdateMaintenance handles PUT /api/admin/maintenance/:id (replaces all fields)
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

	var req dto.CreateMaintenanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	if !req.ScheduledEnd.After(req.ScheduledStart) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "scheduled_end must be after scheduled_start"})
		return
	}

	window.Title = req.Title
	window.Description = req.Description
	window.ServiceIDs = models.UUIDArray(req.ServiceIDs)
	window.ScheduledStart = req.ScheduledStart
	window.ScheduledEnd = req.ScheduledEnd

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

func defaultInt(val, def int) int {
	if val == 0 {
		return def
	}
	return val
}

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

// containerName is what Docker allows as a name
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)

func validateServiceURL(serviceType, u string) error {
	if serviceType == services.ContainerCheck {
		if !containerName.MatchString(u) {
			return errors.New("enter the container's name, such as postgres")
		}
		return nil
	}
	if serviceType == "tcp" {
		host, port, err := net.SplitHostPort(u)
		if err != nil {
			return errors.New("TCP address must be in format host:port")
		}
		if port == "" {
			return errors.New("TCP address must specify a port")
		}
		if host == "" {
			return errors.New("TCP address must specify a host")
		}
		return nil
	}

	// Default to HTTP validation
	parsedURL, err := url.ParseRequestURI(u)
	if err != nil {
		return errors.New("invalid HTTP URL format")
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return errors.New("URL scheme must be http or https")
	}
	return nil
}
