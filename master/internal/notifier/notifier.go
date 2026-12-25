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
	// retries are the pauses before an alert that failed is sent again
	retries []time.Duration
}

// NewService creates a new notification service
func NewService(db *gorm.DB) *Service {
	return &Service{db: db, retries: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}}
}

// SetPublicURL makes alerts link to the service's page in the admin UI at
// url. Call it before the first alert is sent.
func (s *Service) SetPublicURL(url string) { s.publicURL = url }

// Notify sends an alert to all enabled channels and records in the alert log
// how that went. about are the incidents the alert tells people about: often
// only the alert itself, or several that are one outage. Webhooks get each of
// those in a message of its own, because programs read them. A nil alert is
// news for programs only.
func (s *Service) Notify(alert *models.Incident, about []*models.Incident) {
	channels := s.enabledChannels()
	if len(channels) == 0 {
		return
	}

	if alert != nil {
		log.Printf("📢 Sending alerts for %q (%s) to %d channels", alert.Title, alert.Status, len(channels))
	}

	for _, channel := range channels {
		if channel.Type != "webhook" {
			if alert == nil {
				continue
			}
			go s.sendToChannel(channel, alert)
			continue
		}
		go func(channel models.NotificationChannel) {
			for _, incident := range about {
				s.sendToChannel(channel, incident)
			}
		}(channel)
	}
}

// NotifyOnce sends an alert that no incident is stored for, such as a warning
// about a certificate, to all enabled channels
func (s *Service) NotifyOnce(alert *models.Incident) {
	for _, channel := range s.enabledChannels() {
		go s.sendToChannel(channel, alert)
	}
}

// NotifyTeam is NotifyOnce for a message between people: who looks after an
// outage. Webhooks don't get it, because it is no news about the outage.
func (s *Service) NotifyTeam(message *models.Incident) {
	for _, channel := range s.enabledChannels() {
		if channel.Type != "webhook" {
			go s.sendToChannel(channel, message)
		}
	}
}

// NotifyNow is NotifyOnce for an alert that is wrong a few minutes later: it is
// sent once, and not again when that fails
func (s *Service) NotifyNow(alert *models.Incident) {
	for _, channel := range s.enabledChannels() {
		go s.send(channel, alert, nil)
	}
}

// NotifyAgentStatus alerts all enabled channels that an agent stopped
// reporting (online=false) or came back (online=true). services is the number
// of services that agent checks. These alerts are not stored as incidents, so
// they never appear on the public status page.
func (s *Service) NotifyAgentStatus(agentName string, online bool, services int64, silence time.Duration) {
	s.NotifyOnce(agentStatusAlert(agentName, online, services, silence, time.Now()))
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

// NotifyStatusCopy tells people that the status page can't be copied any more,
// and with an empty problem that it can again. They would otherwise find out
// when the server is down and the copy is old.
func (s *Service) NotifyStatusCopy(problem string, since time.Time) {
	s.NotifyOnce(statusCopyAlert(problem, since, time.Now()))
}

func statusCopyAlert(problem string, since, now time.Time) *models.Incident {
	alert := &models.Incident{
		ID:          uuid.New(),
		Title:       "The copy of the status page is out of date",
		Description: "Copying it has failed for " + HumanDuration(now.Sub(since)) + ": " + problem + "\nPeople who open the copy read that it is old. Your services are watched as usual.",
		Status:      "investigating",
		Severity:    "minor",
		StartedAt:   since,
		Link:        "/admin/settings/status-page",
	}
	if problem == "" {
		alert.Title = "The copy of the status page is up to date again"
		alert.Description = "Copying it works again after " + HumanDuration(now.Sub(since)) + "."
		alert.Status = "resolved"
		alert.ResolvedAt = &now
	}
	return alert
}

func (s *Service) enabledChannels() []models.NotificationChannel {
	var channels []models.NotificationChannel
	if err := s.db.Where("enabled = ?", true).Find(&channels).Error; err != nil {
		log.Printf("Failed to fetch notification channels: %v", err)
		return nil
	}
	return channels
}

// sendToChannel delivers an alert, again after a pause when that fails, and
// records how that went
func (s *Service) sendToChannel(channel models.NotificationChannel, alert *models.Incident) {
	s.send(channel, alert, s.retries)
}

func (s *Service) send(channel models.NotificationChannel, alert *models.Incident, retries []time.Duration) {
	err := s.deliver(channel, alert)
	for _, pause := range retries {
		if err == nil {
			break
		}
		log.Printf("⚠️  Alert to channel %s failed, trying again in %s: %v", channel.Name, pause, err)
		time.Sleep(pause)
		err = s.deliver(channel, alert)
	}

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
		IncidentID: alert.ID,
		Title:      headline(alert),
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
