package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

type AlertHandler struct {
	db       *gorm.DB
	notifier *notifier.Service
}

func NewAlertHandler(db *gorm.DB, notifier *notifier.Service) *AlertHandler {
	return &AlertHandler{db: db, notifier: notifier}
}

var errChannelType = dto.ErrorResponse{Error: "Unknown type of channel", Message: "Use email, slack, discord, telegram, teams, ntfy or webhook."}

// ListChannels returns all notification channels
func (h *AlertHandler) ListChannels(c *gin.Context) {
	var channels []models.NotificationChannel
	if err := h.db.Find(&channels).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to fetch channels"})
		return
	}
	for i := range channels {
		channels[i] = maskedChannel(channels[i])
	}
	c.JSON(http.StatusOK, channels)
}

// CreateChannel creates a new notification channel
func (h *AlertHandler) CreateChannel(c *gin.Context) {
	var req dto.CreateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	if !notifier.KnownType(req.Type) {
		c.JSON(http.StatusBadRequest, errChannelType)
		return
	}

	config := models.JSON(req.Config)
	if config == nil {
		config = models.JSON{}
	}
	if err := notifier.CheckConfig(req.Type, config); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid settings", Message: err.Error()})
		return
	}

	channel := models.NotificationChannel{
		ID:      uuid.New(),
		Name:    req.Name,
		Type:    req.Type,
		Config:  config,
		Enabled: req.Enabled == nil || *req.Enabled, // on unless turned off
	}
	if !h.limit(c, &channel, &req.OnlyGroups, &req.OnlyServices) {
		return
	}

	if err := h.db.Create(&channel).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create channel"})
		return
	}

	c.JSON(http.StatusCreated, maskedChannel(channel))
}

// limit sets what a channel hears about, as far as a request says so. It
// answers when that isn't possible, and reports whether it was.
func (h *AlertHandler) limit(c *gin.Context, channel *models.NotificationChannel, groups *[]string, only *[]uuid.UUID) bool {
	var err error
	if groups != nil {
		channel.OnlyGroups, err = services.CheckGroups(*groups)
	}
	if err == nil && only != nil {
		channel.OnlyServices, err = services.CheckOnlyServices(h.db, *only, channel.OnlyServices)
	}
	var wrong services.ErrScope
	switch {
	case errors.As(err, &wrong):
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid settings", Message: err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to save the channel"})
	}
	return err == nil
}

// UpdateChannel updates an existing channel. What is left out stays as it is.
func (h *AlertHandler) UpdateChannel(c *gin.Context) {
	id := c.Param("id")
	var channel models.NotificationChannel
	if err := h.db.First(&channel, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Channel not found"})
		return
	}

	if channel.Source == models.SourceFile {
		c.JSON(http.StatusConflict, errInFile)
		return
	}

	var req dto.UpdateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	storedType, storedConfig := channel.Type, channel.Config
	change(&channel.Name, req.Name)
	change(&channel.Type, req.Type)
	change(&channel.Enabled, req.Enabled)
	if !h.limit(c, &channel, req.OnlyGroups, req.OnlyServices) {
		return
	}
	if !notifier.KnownType(channel.Type) {
		c.JSON(http.StatusBadRequest, errChannelType)
		return
	}
	if req.Config != nil || channel.Type != storedType {
		// Secrets sent back masked (unchanged in the form) keep their stored value
		channel.Config = mergeChannelSecrets(channel.Type, req.Config, storedConfig, storedType)
		if channel.Type == storedType {
			// Before 1.0, settings were stored without a look at their names
			notifier.DropUnknown(channel.Type, channel.Config, storedConfig)
		}
		if err := notifier.CheckConfig(channel.Type, channel.Config); err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid settings", Message: err.Error()})
			return
		}
	}
	channel.UpdatedAt = time.Now()

	if err := h.db.Save(&channel).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update channel"})
		return
	}

	c.JSON(http.StatusOK, maskedChannel(channel))
}

// DeleteChannel deletes a channel
func (h *AlertHandler) DeleteChannel(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid channel ID"})
		return
	}
	var channel models.NotificationChannel
	if err := h.db.Limit(1).Find(&channel, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete channel"})
		return
	}
	switch {
	case channel.ID == uuid.Nil:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Channel not found"})
		return
	case channel.Source == models.SourceFile:
		c.JSON(http.StatusConflict, errInFile)
		return
	}
	if err := h.db.Delete(&models.NotificationChannel{}, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete channel"})
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Channel deleted"})
}

// TestChannel sends a test alert to the channel
func (h *AlertHandler) TestChannel(c *gin.Context) {
	id := c.Param("id")
	var channel models.NotificationChannel
	if err := h.db.First(&channel, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Channel not found"})
		return
	}

	// Create a dummy incident for testing
	dummyIncident := models.Incident{
		ID:          uuid.New(),
		Title:       "Test Alert",
		Description: "This is a test alert from UptimeHub to verify the notification channel.",
		Status:      "investigating",
		Severity:    "minor",
		StartedAt:   time.Now(),
	}

	err := h.notifier.TestChannel(channel, &dummyIncident)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Test failed", Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Test alert sent successfully"})
}

// Drill handles POST /api/admin/alerts/drill: it plays an outage of a service
// and returns which of the channels that hear about it took the alert, and how
// fast
func (h *AlertHandler) Drill(c *gin.Context) {
	var req dto.DrillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Pick a service for the fire drill"})
		return
	}
	var service models.Service
	if err := h.db.First(&service, "id = ?", req.ServiceID).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Service not found"})
		return
	}
	from, to := services.NoticedAfter(service)
	c.JSON(http.StatusOK, dto.DrillResponse{
		Service:     service.Name,
		Channels:    h.notifier.Drill(service),
		NoticedFrom: int(from.Seconds()),
		NoticedTo:   int(to.Seconds()),
	})
}

// alertsLogged is how many alerts the log shows
const alertsLogged = 50

// Log handles GET /api/admin/alerts/log: the last alerts, newest first, and
// whether they arrived
func (h *AlertHandler) Log(c *gin.Context) {
	var logs []models.AlertLog
	if err := h.db.Preload("Channel", func(db *gorm.DB) *gorm.DB { return db.Unscoped() }).
		Order("created_at DESC").Limit(alertsLogged).Find(&logs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the last alerts"})
		return
	}
	out := make([]dto.AlertLogEntry, 0, len(logs))
	for _, l := range logs {
		entry := dto.AlertLogEntry{ID: l.ID, Title: l.Title, Sent: l.Status == "sent", Error: l.Error, CreatedAt: l.CreatedAt}
		if l.Channel != nil {
			entry.Channel, entry.Type = l.Channel.Name, l.Channel.Type
		}
		out = append(out, entry)
	}
	c.JSON(http.StatusOK, out)
}
