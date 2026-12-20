package notifier

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Service manages notification channels and sends alerts
type Service struct {
	db *gorm.DB
}

// NewService creates a new notification service
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// Notify sends alerts for a given incident to all enabled channels and
// records each attempt in the alert log
func (s *Service) Notify(incident *models.Incident) {
	channels := s.enabledChannels()
	if len(channels) == 0 {
		return
	}

	log.Printf("📢 Sending alerts for incident %s (%s) to %d channels", incident.Title, incident.Status, len(channels))

	for _, channel := range channels {
		go s.sendToChannel(channel, incident)
	}
}

func (s *Service) enabledChannels() []models.NotificationChannel {
	var channels []models.NotificationChannel
	if err := s.db.Where("enabled = ?", true).Find(&channels).Error; err != nil {
		log.Printf("Failed to fetch notification channels: %v", err)
		return nil
	}
	return channels
}

// sendToChannel delivers an incident alert and records the attempt
func (s *Service) sendToChannel(channel models.NotificationChannel, incident *models.Incident) {
	err := s.deliver(channel, incident)

	status := "sent"
	errorMsg := ""
	if err != nil {
		status = "failed"
		errorMsg = err.Error()
		log.Printf("❌ Failed to alert channel %s: %v", channel.Name, err)
	} else {
		log.Printf("✅ Alert sent to %s", channel.Name)
	}

	alertLog := models.AlertLog{
		ChannelID:  channel.ID,
		IncidentID: incident.ID,
		Status:     status,
		Error:      errorMsg,
		CreatedAt:  time.Now(),
	}
	if err := s.db.Create(&alertLog).Error; err != nil {
		log.Printf("Failed to record alert log: %v", err)
	}
}

// deliver sends one alert to one channel
func (s *Service) deliver(channel models.NotificationChannel, incident *models.Incident) error {
	switch channel.Type {
	case "email":
		return s.sendEmail(channel, incident)
	case "slack":
		return s.sendSlack(channel, incident)
	case "webhook":
		return s.sendWebhook(channel, incident)
	default:
		return fmt.Errorf("unknown channel type: %s", channel.Type)
	}
}

// TestChannel sends one test alert to a channel and returns the result. Test
// alerts are not written to the alert log.
func (s *Service) TestChannel(channel models.NotificationChannel, incident *models.Incident) error {
	return s.deliver(channel, incident)
}

// parseConfig decodes a channel's JSON config into target
func parseConfig(config models.JSON, target interface{}) error {
	bytes, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, target)
}
