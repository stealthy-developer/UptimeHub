package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

const (
	incidentsShown = 200 // when the request doesn't say how many
	incidentsMost  = 1000
)

const statusResolved = "resolved"

// ListIncidents handles GET /api/admin/incidents: the newest ones, newest
// first. ?limit= asks for another number of them and ?before= for older ones
// than that time. Open incidents are in the first part, however old they are.
func (h *AdminHandler) ListIncidents(c *gin.Context) {
	limit := incidentsShown
	if q := c.Query("limit"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 1 || n > incidentsMost {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "limit must be from 1 to 1000"})
			return
		}
		limit = n
	}
	query := func() *gorm.DB {
		return h.db.Preload("Updates", func(updates *gorm.DB) *gorm.DB {
			return updates.Order("created_at ASC")
		}).Preload("Service").Order("created_at DESC")
	}
	newest := query()
	before := c.Query("before")
	if before != "" {
		at, err := time.Parse(time.RFC3339Nano, before)
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "before must be a time such as 2026-12-24T18:00:00Z"})
			return
		}
		newest = newest.Where("created_at < ?", at)
	}

	incidents := []models.Incident{}
	if !h.load(c, "incidents", newest.Limit(limit).Find(&incidents)) {
		return
	}
	if before == "" && len(incidents) == limit {
		var open []models.Incident
		if !h.load(c, "incidents", query().Where("resolved_at IS NULL AND created_at < ?", incidents[limit-1].CreatedAt).
			Limit(incidentsMost).Find(&open)) {
			return
		}
		incidents = append(incidents, open...)
	}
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
	if req.ServiceID != nil {
		var found int64
		if !h.load(c, "the service", h.db.Model(&models.Service{}).Where("id = ?", *req.ServiceID).Count(&found)) {
			return
		}
		if found == 0 {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Service not found"})
			return
		}
	}

	now := time.Now()
	incident := models.Incident{
		ServiceID:   req.ServiceID,
		Title:       req.Title,
		Description: req.Description,
		Status:      req.Status,
		Severity:    req.Severity,
		StartedAt:   now,
		IsManual:    true,
	}
	if req.Status == statusResolved {
		incident.ResolvedAt = &now
	}
	first := models.IncidentUpdate{Status: req.Status, Message: req.Description}
	if strings.TrimSpace(first.Message) == "" {
		first.Message = req.Title
	}
	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&incident).Error; err != nil {
			return err
		}
		first.IncidentID = incident.ID
		return tx.Create(&first).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create incident"})
		return
	}
	c.JSON(http.StatusCreated, incident)
}

// UpdateIncident handles PUT /api/admin/incidents/:id. status and message
// together are news about the incident; the other fields correct it.
func (h *AdminHandler) UpdateIncident(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid incident ID"})
		return
	}
	var req dto.UpdateIncidentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	corrects := req.Title != nil || req.Description != nil || req.Severity != nil
	if (req.Status == "") != (req.Message == "") || (req.Status == "" && !corrects) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "send a status together with a message, or what to correct"})
		return
	}

	var incident models.Incident
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&incident, "id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Model(&incident).Updates(incidentChanges(incident, req, time.Now())).Error; err != nil {
			return err
		}
		if req.Status != "" {
			if err := tx.Create(&models.IncidentUpdate{IncidentID: id, Status: req.Status, Message: req.Message}).Error; err != nil {
				return err
			}
		}
		incident = models.Incident{}
		return tx.Preload("Updates").First(&incident, "id = ?", id).Error
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Incident not found"})
	case err != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update incident"})
	default:
		c.JSON(http.StatusOK, incident)
	}
}

// TakeIncident handles POST /api/admin/incidents/:id/taken: whoever asks looks
// after the incident, and the team hears about it
func (h *AdminHandler) TakeIncident(c *gin.Context) {
	user, _ := c.MustGet("admin_user").(*models.AdminUser)
	name := strings.TrimSpace(user.Name)
	if name == "" {
		name = user.Email
	}
	h.setTaken(c, name)
}

// ReleaseIncident handles DELETE /api/admin/incidents/:id/taken
func (h *AdminHandler) ReleaseIncident(c *gin.Context) { h.setTaken(c, "") }

func (h *AdminHandler) setTaken(c *gin.Context, name string) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid incident ID"})
		return
	}
	news, err := services.TakeIncident(h.db, id, name, time.Now())
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Incident not found"})
		return
	case errors.Is(err, services.ErrIncidentOver):
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "This incident is over", Message: "Nobody has to look after it any more."})
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update incident"})
		return
	}
	if news != nil && h.tellTeam != nil {
		h.tellTeam(news.Services, news.Write)
	}
	var incident models.Incident
	if !h.load(c, "the incident", h.db.Preload("Updates").First(&incident, "id = ?", id)) {
		return
	}
	c.JSON(http.StatusOK, incident)
}

// incidentChanges returns the columns that a request changes
func incidentChanges(incident models.Incident, req dto.UpdateIncidentRequest, now time.Time) map[string]interface{} {
	changes := map[string]interface{}{}
	if req.Title != nil {
		changes["title"] = *req.Title
	}
	if req.Description != nil {
		changes["description"] = *req.Description
	}
	if req.Severity != nil {
		changes["severity"] = *req.Severity
	}
	if req.Status == "" {
		return changes
	}
	changes["status"] = req.Status
	switch {
	case req.Status != statusResolved:
		changes["resolved_at"] = nil // it may have been too early
	case incident.ResolvedAt == nil:
		changes["resolved_at"] = now
		// Whoever resolves it by hand knows, so no alert says so
		changes["recovery_alerted_at"] = now
	}
	return changes
}

// DeleteIncident handles DELETE /api/admin/incidents/:id, for ones that were
// a mistake. One that UptimeHub opened has to be over first, because it would
// not notice otherwise that the service is back.
func (h *AdminHandler) DeleteIncident(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid incident ID"})
		return
	}
	var incident models.Incident
	if !h.load(c, "the incident", h.db.Limit(1).Find(&incident, "id = ?", id)) {
		return
	}
	switch {
	case incident.ID == uuid.Nil:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Incident not found"})
		return
	case !incident.IsManual && incident.ResolvedAt == nil:
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "This outage isn't over", Message: "Resolve the incident first."})
		return
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.IncidentUpdate{}, "incident_id = ?", id).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Incident{}, "id = ?", id).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete incident"})
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Incident deleted"})
}
