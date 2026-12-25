package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// AgentHandler handles agent-related API endpoints
type AgentHandler struct {
	db      *gorm.DB
	monitor *services.MonitorService
	health  *services.AgentHealthService
}

// NewAgentHandler creates a new AgentHandler
func NewAgentHandler(db *gorm.DB, monitor *services.MonitorService, health *services.AgentHealthService) *AgentHandler {
	return &AgentHandler{db: db, monitor: monitor, health: health}
}

// Register handles POST /api/agent/register
func (h *AgentHandler) Register(c *gin.Context) {
	var req dto.AgentRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	authHeader := c.GetHeader("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Missing or invalid enrollment token"})
		return
	}
	enrollmentToken := authHeader[7:]

	var group models.AgentGroup
	if err := h.db.Where("token = ?", security.HashToken(enrollmentToken)).First(&group).Error; err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Invalid enrollment token"})
		return
	}

	// Generate a random session token for the agent
	token, err := generateToken(64)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to generate token"})
		return
	}

	var agent models.Agent
	wasOffline := false
	err = h.db.Transaction(func(tx *gorm.DB) error {
		// Lock the group, so agents registering at the same time are
		// handled one after the other
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&models.AgentGroup{}, "id = ?", group.ID).Error; err != nil {
			return err
		}

		var sameName []models.Agent
		if err := tx.Where("agent_group_id = ? AND name IN ?", group.ID, agentNames(req.Name, req.ClusterID)).
			Order("created_at").Find(&sameName).Error; err != nil {
			return err
		}

		existing, name := matchAgent(sameName, req.Name, req.ClusterID)
		if existing == nil {
			agent = models.Agent{Name: name, AgentGroupID: &group.ID, ClusterID: req.ClusterID}
		} else {
			agent = *existing
			wasOffline = agent.Status == services.AgentStatusOffline
			if req.ClusterID != "" {
				agent.ClusterID = req.ClusterID
			}
		}
		agent.Token = security.HashToken(token)
		agent.Metadata = models.JSON(req.Metadata)
		agent.Status = services.AgentStatusActive
		return tx.Save(&agent).Error
	})
	if err != nil {
		log.Printf("Error registering agent: %v", err)
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to register agent"})
		return
	}

	// An agent that was restarted says hello here, not with a heartbeat
	if wasOffline && h.health != nil {
		go h.health.AgentBackOnline(&agent)
	}

	c.JSON(http.StatusCreated, dto.AgentRegisterResponse{
		AgentID: agent.ID,
		Token:   token,
	})
}

// agentNames returns the names an agent may be stored under: the one it asked
// for, or that name with a cluster suffix when another cluster had it first.
func agentNames(name, clusterID string) []string {
	if clusterID == "" {
		return []string{name}
	}
	return []string{name, clusterAgentName(name, clusterID)}
}

func clusterAgentName(name, clusterID string) string {
	short := clusterID
	if len(short) > 8 {
		short = short[:8]
	}
	return name + "-" + short
}

// matchAgent finds the stored agent a registration belongs to, among the
// group's agents with a matching name (oldest first). Agents in different
// clusters often share a name, because it defaults to the Helm release name,
// so the cluster decides. It returns nil and a free name when this is a new
// agent.
func matchAgent(candidates []models.Agent, name, clusterID string) (*models.Agent, string) {
	var byName, unknownCluster *models.Agent
	for i := range candidates {
		a := &candidates[i]
		if clusterID != "" && a.ClusterID == clusterID {
			return a, a.Name
		}
		if a.Name != name {
			continue
		}
		if byName == nil {
			byName = a
		}
		if a.ClusterID == "" && unknownCluster == nil {
			unknownCluster = a
		}
	}

	switch {
	case unknownCluster != nil:
		// Registered before agents sent their cluster
		return unknownCluster, unknownCluster.Name
	case byName == nil:
		return nil, name
	case clusterID == "":
		// An older agent, or one that can't read its cluster's ID: match on
		// the name alone
		return byName, name
	default:
		return nil, clusterAgentName(name, clusterID)
	}
}

// Status handles POST /api/agent/status
func (h *AgentHandler) Status(c *gin.Context) {
	agentID := c.MustGet("agent_id").(uuid.UUID)

	var req dto.AgentStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	// Convert DTOs to models
	checkResults := make([]models.CheckResult, 0, len(req.Results))
	for _, r := range req.Results {
		checkResults = append(checkResults, models.CheckResult{
			ServiceID:    r.ServiceID,
			StatusCode:   r.StatusCode,
			ResponseTime: r.ResponseTime,
			IsUp:         r.IsUp,
			ErrorMessage: r.ErrorMessage,
			CheckedAt:    r.CheckedAt,

			CertExpiresAt: r.CertExpiresAt,
		})
	}

	received, rejected, err := h.monitor.ProcessCheckResults(agentID, checkResults)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to process results"})
		return
	}

	c.JSON(http.StatusOK, dto.AgentStatusResponse{Received: received, Rejected: rejected})
}

// Config handles GET /api/agent/config
func (h *AgentHandler) Config(c *gin.Context) {
	agentID := c.MustGet("agent_id").(uuid.UUID)

	svcs, err := services.ServicesOf(h.db, agentID)
	if err != nil {
		// An empty list would make the agent stop checking
		log.Printf("Error loading the services of agent %s: %v", agentID, err)
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the services"})
		return
	}

	// Agents tell what they can check from 0.11 on. An older one would take a
	// name for a web address, and report it as down.
	knows := strings.Split(c.DefaultQuery("types", "http,tcp"), ",")
	serviceConfigs := make([]dto.ServiceConfig, 0, len(svcs))
	var held []uuid.UUID
	for _, svc := range svcs {
		if (svc.Type == checker.DNS || svc.Type == checker.Ping) && !slices.Contains(knows, svc.Type) {
			held = append(held, svc.ID)
			continue
		}
		serviceConfigs = append(serviceConfigs, dto.ServiceConfig{
			ID:               svc.ID,
			Type:             svc.Type,
			URL:              svc.URL,
			CheckInterval:    svc.CheckInterval,
			Timeout:          svc.Timeout,
			Retries:          svc.Retries,
			FailureThreshold: svc.FailureThreshold,
			Text:             svc.ExpectText,
			StatusCodes:      svc.StatusCodes,
			Headers:          svc.Headers,
			Record:           svc.DNSRecord,
		})
	}

	// Such as after going back to an older agent: without checks, a service
	// must not look as if it was up
	if err := h.monitor.Unclear(agentID, held); err != nil {
		log.Printf("⚠️  Marking what agent %s can't check failed: %v", agentID, err)
	}

	c.JSON(http.StatusOK, dto.AgentConfigResponse{
		Services: serviceConfigs,
		GlobalConfig: dto.GlobalConfig{
			DefaultInterval: 30,
			DefaultTimeout:  10,
		},
	})
}

// Discovery handles POST /api/agent/discovery — agents report K8s services
// found via label-based discovery. The master upserts them as services owned
// by the reporting agent so they flow back through GET /api/agent/config.
func (h *AgentHandler) Discovery(c *gin.Context) {
	agentID := c.MustGet("agent_id").(uuid.UUID)

	var req dto.AgentDiscoveryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	created, updated := 0, 0
	keys := make([]string, 0, len(req.Services))

	for _, item := range req.Services {
		keys = append(keys, item.Key)
		checkType := item.Type
		if checkType == "" {
			checkType = "http" // agents before 0.1.1 don't send a type
		}

		asked := services.Annotations{Name: item.Title, Group: item.Group, Interval: item.Interval, Public: item.Public}

		var svc models.Service
		err := h.db.Where("agent_id = ? AND discovery_key = ?", agentID, item.Key).First(&svc).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			name := item.Name
			if item.Namespace != "" {
				name = item.Namespace + "/" + item.Name
			}
			svc = models.Service{
				AgentID:      &agentID,
				Name:         name,
				Type:         checkType,
				URL:          item.URL,
				Source:       "discovered",
				DiscoveryKey: item.Key,
				GroupName:    item.Namespace,
				IsPublic:     false, // an admin or an annotation puts it on the status page
			}
			services.ApplyAnnotations(&svc, asked)
			if err := h.db.Create(&svc).Error; err != nil {
				log.Printf("Error creating discovered service %s: %v", item.Key, err)
				continue
			}
			created++
		case err == nil:
			changed, err := services.UpdateAnnotated(h.db, &svc, asked)
			if err != nil {
				log.Printf("Error updating discovered service %s: %v", svc.ID, err)
				continue
			}
			if svc.URL != item.URL || svc.Type != checkType {
				if err := h.db.Model(&svc).Updates(map[string]interface{}{"url": item.URL, "type": checkType}).Error; err != nil {
					log.Printf("Error updating discovered service %s: %v", svc.ID, err)
					continue
				}
				changed = true
			}
			if changed {
				updated++
			}
		default:
			log.Printf("Error looking up discovered service %s: %v", item.Key, err)
			continue
		}
		if r := item.Release; r != nil {
			release := services.Release{Version: r.Version, Setup: r.Setup, Started: r.Started}
			if err := services.TrackRelease(h.db, svc, release, time.Now()); err != nil {
				log.Printf("Error tracking what runs behind %q: %v", item.Key, err)
			}
		}
	}

	// Prune discovered services that disappeared from the cluster — only when
	// the agent confirms the list is complete, so a partial discovery (e.g.
	// missing ingress RBAC) never wipes valid services.
	pruned := 0
	if req.Complete {
		q := h.db.Where("agent_id = ? AND source = 'discovered'", agentID)
		if len(keys) > 0 {
			q = q.Where("discovery_key NOT IN ?", keys)
		}
		var gone []uuid.UUID
		if err := q.Model(&models.Service{}).Pluck("id", &gone).Error; err != nil {
			log.Printf("Error looking up discovered services to remove: %v", err)
		} else if len(gone) > 0 {
			// Their open incidents end with them
			if err := h.db.Transaction(func(tx *gorm.DB) error { return services.RemoveServices(tx, gone) }); err != nil {
				log.Printf("Error removing discovered services: %v", err)
			} else {
				pruned = len(gone)
			}
		}
		if pruned > 0 {
			log.Printf("🧹 Pruned %d discovered services no longer present for agent %s", pruned, agentID)
		}
	}

	c.JSON(http.StatusOK, dto.AgentDiscoveryResponse{Created: created, Updated: updated, Pruned: pruned})
}

// Heartbeat handles POST /api/agent/heartbeat
func (h *AgentHandler) Heartbeat(c *gin.Context) {
	agentID := c.MustGet("agent_id").(uuid.UUID)

	// The body is optional: a heartbeat without valid metadata still counts
	var req dto.AgentHeartbeatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		req = dto.AgentHeartbeatRequest{}
	}

	// The auth middleware loaded the agent before this update, so it still
	// carries the previous status
	agent, _ := c.MustGet("agent").(*models.Agent)

	now := time.Now()
	updates := map[string]interface{}{
		"last_heartbeat": now,
		"status":         services.AgentStatusActive,
	}
	if req.Metadata != nil && agent != nil {
		updates["metadata"] = mergeMetadata(agent.Metadata, req.Metadata, now)
	}

	res := h.db.Model(&models.Agent{}).Where("id = ?", agentID).Updates(updates)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to record heartbeat"})
		return
	}

	if agent != nil && agent.Status == services.AgentStatusOffline && h.health != nil {
		go h.health.AgentBackOnline(agent)
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "heartbeat received"})
}

// clockTolerance is how far an agent's clock may be off before anybody is told
const clockTolerance = time.Minute

// mergeMetadata adds what a heartbeat says to what is known about an agent,
// such as its version, which it only sends when it registers. It also notes
// how far the agent's clock is off: results carry its times.
func mergeMetadata(known models.JSON, news map[string]interface{}, now time.Time) models.JSON {
	out := make(models.JSON, len(known)+len(news))
	for k, v := range known {
		out[k] = v
	}
	for k, v := range news {
		out[k] = v
	}
	delete(out, "clock_off_seconds")
	if sent, ok := news["timestamp"].(string); ok {
		if at, err := time.Parse(time.RFC3339, sent); err == nil {
			if off := at.Sub(now); off.Abs() > clockTolerance {
				out["clock_off_seconds"] = int(off.Seconds()) // above 0: ahead
			}
		}
	}
	return out
}

func generateToken(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
