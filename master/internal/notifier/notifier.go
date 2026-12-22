package notifier

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Service manages notification channels and sends alerts
type Service struct {
	db *gorm.DB
	// publicURL is where people open UptimeHub; empty sends no links
	publicURL string
}

// NewService creates a new notification service
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// SetPublicURL makes alerts link to the service's page in the admin UI at
// url. Call it before the first alert is sent.
func (s *Service) SetPublicURL(url string) { s.publicURL = url }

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

// NotifyAgentStatus alerts all enabled channels that an agent stopped
// reporting (online=false) or came back (online=true). services is the number
// of services that agent checks. These alerts are not stored as incidents, so
// they never appear on the public status page.
func (s *Service) NotifyAgentStatus(agentName string, online bool, services int64, silence time.Duration) {
	channels := s.enabledChannels()
	if len(channels) == 0 {
		return
	}

	alert := agentStatusAlert(agentName, online, services, silence, time.Now())
	for _, channel := range channels {
		go func(ch models.NotificationChannel) {
			if err := s.deliver(ch, alert); err != nil {
				log.Printf("❌ Failed to send agent alert to channel %s: %v", ch.Name, err)
			}
		}(channel)
	}
}

// agentStatusAlert builds the alert sent when an agent goes offline or
// comes back online
func agentStatusAlert(agentName string, online bool, services int64, silence time.Duration, now time.Time) *models.Incident {
	if online {
		return &models.Incident{
			ID:          uuid.New(),
			Title:       fmt.Sprintf("Agent %s is reporting again", agentName),
			Description: fmt.Sprintf("Agent %s sent a heartbeat again. Its %d services will show their real status after their next checks.", agentName, services),
			Status:      "resolved",
			Severity:    "minor",
			StartedAt:   now,
			ResolvedAt:  &now,
		}
	}
	return &models.Incident{
		ID:          uuid.New(),
		Title:       fmt.Sprintf("Agent %s stopped reporting", agentName),
		Description: fmt.Sprintf("No heartbeat from agent %s for %s. Its %d services are shown as unknown until it reports again.", agentName, silence.Round(time.Second), services),
		Status:      "investigating",
		Severity:    "major",
		StartedAt:   now,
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
	send, ok := senders[channel.Type]
	if !ok {
		return fmt.Errorf("unknown channel type: %s", channel.Type)
	}
	return send(s, channel, incident)
}

// senders holds every type of channel
var senders = map[string]func(*Service, models.NotificationChannel, *models.Incident) error{
	"email":    (*Service).sendEmail,
	"slack":    (*Service).sendSlack,
	"discord":  (*Service).sendDiscord,
	"telegram": (*Service).sendTelegram,
	"teams":    (*Service).sendTeams,
	"ntfy":     (*Service).sendNtfy,
	"webhook":  (*Service).sendWebhook,
}

// KnownType reports whether there is such a type of channel
func KnownType(channelType string) bool {
	_, ok := senders[channelType]
	return ok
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
