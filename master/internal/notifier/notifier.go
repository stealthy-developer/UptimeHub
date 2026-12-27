package notifier

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sync"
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

	telling sync.Mutex
	told    uint64 // how many outage alerts there were
	turned  map[topic]turn
}

// topic is what one channel hears about one service
type topic struct{ channel, service uuid.UUID }

// turn is the last time the news about a topic changed from down to back, or
// the other way
type turn struct {
	at   uint64 // the number of the alert that said so
	back bool
}

// NewService creates a new notification service
func NewService(db *gorm.DB) *Service {
	return &Service{db: db, retries: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}, turned: map[topic]turn{}}
}

// SetPublicURL makes alerts link to the service's page in the admin UI at
// url. Call it before the first alert is sent.
func (s *Service) SetPublicURL(url string) { s.publicURL = url }

// An alert is about services, and each channel only hears about its own. So
// what sends one gives the services it is about, and a function that writes the
// alert for some of them. It is called for every channel, with the ones that
// the channel hears about.

// Notify sends an alert to the enabled channels that hear about one of these
// services, and records in the alert log how that went. write also returns the
// incidents that the alert tells people about: often only the alert itself, or
// several that are one outage. Webhooks get each of those in a message of its
// own, because programs read them. A nil alert is news for programs only.
func (s *Service) Notify(svcs []models.Service, write func([]models.Service) (*models.Incident, []*models.Incident)) {
	channels := s.enabledChannels()
	for _, channel := range channels {
		heard, ok := Heard(channel, channels, svcs)
		if !ok {
			continue
		}
		alert, about := write(heard)
		if channel.Type != "webhook" {
			if alert != nil {
				log.Printf("📢 Alerting %s: %s (%s)", channel.Name, alert.Title, alert.Status)
				outdated := s.outdated(channel, alert, heard)
				go s.send(channel, alert, s.retries, outdated)
			}
			continue
		}
		go func() {
			for _, incident := range about {
				s.sendToChannel(channel, incident)
			}
		}()
	}
	logUnheard(channels, svcs)
}

// NotifyAbout sends an alert that no incident is stored for, such as a warning
// about a certificate, to the enabled channels that hear about one of these
// services. Without any services, it is about UptimeHub itself.
func (s *Service) NotifyAbout(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.each(svcs, write, func(channel models.NotificationChannel, alert *models.Incident) { go s.sendToChannel(channel, alert) })
}

// NotifyTeam is NotifyAbout for a message between people: who looks after an
// outage. Webhooks don't get it, because it is no news about the outage.
func (s *Service) NotifyTeam(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.each(svcs, write, func(channel models.NotificationChannel, message *models.Incident) {
		if channel.Type != "webhook" {
			go s.sendToChannel(channel, message)
		}
	})
}

// NotifyNow is NotifyAbout for an alert that is wrong a few minutes later: it is
// sent once, and not again when that fails
func (s *Service) NotifyNow(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.each(svcs, write, func(channel models.NotificationChannel, alert *models.Incident) { go s.send(channel, alert, nil, nil) })
}

func (s *Service) each(svcs []models.Service, write func([]models.Service) *models.Incident, send func(models.NotificationChannel, *models.Incident)) {
	channels := s.enabledChannels()
	for _, channel := range channels {
		if heard, ok := Heard(channel, channels, svcs); ok {
			if alert := write(heard); alert != nil {
				send(channel, alert)
			}
		}
	}
}

// Heard returns those of the services that a channel hears about, and whether
// the channel gets an alert about them at all. An alert about no service is
// about UptimeHub itself. It goes to the channels that hear about everything,
// and to all when there are none, so that somebody hears it.
func Heard(channel models.NotificationChannel, all []models.NotificationChannel, svcs []models.Service) ([]models.Service, bool) {
	if len(svcs) == 0 {
		return nil, channel.HearsEverything() || !slices.ContainsFunc(all, models.NotificationChannel.HearsEverything)
	}
	var heard []models.Service
	for _, svc := range svcs {
		if channel.Hears(svc) {
			heard = append(heard, svc)
		}
	}
	return heard, len(heard) > 0
}

// logUnheard notes services that no channel hears about. The admin shows them
// before there is an outage; this is for whoever looks afterwards.
func logUnheard(channels []models.NotificationChannel, svcs []models.Service) {
	if len(channels) == 0 {
		return
	}
	for _, svc := range svcs {
		if !slices.ContainsFunc(channels, func(c models.NotificationChannel) bool { return c.Hears(svc) }) {
			log.Printf("⚠️  No alert channel hears about %q", svc.Name)
		}
	}
}

// NotifyAgentStatus alerts people that an agent stopped reporting
// (online=false) or came back (online=true). svcs are the services it checks,
// and count says how many of some of them the alert is about. These alerts are
// not stored as incidents, so they never appear on the public status page.
func (s *Service) NotifyAgentStatus(agentName string, online bool, svcs []models.Service, count func([]models.Service) int, silence time.Duration) {
	now := time.Now()
	s.NotifyAbout(svcs, func(svcs []models.Service) *models.Incident {
		return agentStatusAlert(agentName, online, count(svcs), silence, now)
	})
}

// agentStatusAlert builds the alert sent when an agent goes offline or
// comes back online
func agentStatusAlert(agentName string, online bool, services int, silence time.Duration, now time.Time) *models.Incident {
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
	now := time.Now()
	s.NotifyAbout(nil, func([]models.Service) *models.Incident { return statusCopyAlert(problem, since, now) })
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
	s.send(channel, alert, s.retries, nil)
}

// outdated notes what an alert tells a channel about these services, and
// returns a function that says whether the channel was meant to hear the
// opposite about all of them since then. Such an alert must not be sent again:
// "Shop is down" would arrive after "Shop is back up".
func (s *Service) outdated(channel models.NotificationChannel, alert *models.Incident, svcs []models.Service) func() bool {
	s.telling.Lock()
	defer s.telling.Unlock()
	s.told++
	number, back := s.told, alert.Status == "resolved"
	topics := make([]topic, 0, len(svcs))
	for _, svc := range svcs {
		t := topic{channel.ID, svc.ID}
		if last, ok := s.turned[t]; !ok || last.back != back {
			s.turned[t] = turn{at: number, back: back}
		}
		topics = append(topics, t)
	}
	return func() bool {
		s.telling.Lock()
		defer s.telling.Unlock()
		return len(topics) > 0 && !slices.ContainsFunc(topics, func(t topic) bool { return s.turned[t].at <= number })
	}
}

// send delivers an alert, and again after each of the pauses while that fails
// and the alert isn't outdated. outdated may be nil.
func (s *Service) send(channel models.NotificationChannel, alert *models.Incident, retries []time.Duration, outdated func() bool) {
	err := s.deliver(channel, alert)
	for _, pause := range retries {
		if err == nil {
			break
		}
		log.Printf("⚠️  Alert to channel %s failed, trying again in %s: %v", channel.Name, pause, err)
		time.Sleep(pause)
		if outdated != nil && outdated() {
			err = fmt.Errorf("not sent again, because there is newer news: %w", err)
			break
		}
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
