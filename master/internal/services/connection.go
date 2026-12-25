package services

import (
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/internet"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// connectionPatience is how long the internet has to be gone before people
// hear about it. A router that restarts is no news.
const connectionPatience = time.Minute

// What the built-in agent's metadata tells about the internet connection
const (
	metadataInternet     = "internet"            // true once there was a connection
	metadataInternetLost = "internet_lost_since" // while it is gone
)

// connectionAlerts is a notifier.Service
type connectionAlerts interface {
	alertSender
	NotifyNow(svcs []models.Service, write func([]models.Service) *models.Incident)
}

// Connection keeps track of this server's own internet connection. While it is
// gone, services out there are unknown and not down, and people get one alert
// about that instead of one for everything.
type Connection struct {
	db        *gorm.DB
	alerts    connectionAlerts
	addresses []string
	state     func() internet.State

	stored bool // what the metadata says is up to date
	seen   bool
	lost   time.Time // since when it was gone at the last look
	told   bool
}

// NewConnection creates it; the addresses (host:port) are asked whether there
// is internet
func NewConnection(db *gorm.DB, alerts connectionAlerts, addresses []string) *Connection {
	return &Connection{db: db, alerts: alerts, addresses: addresses}
}

// guard returns what looks at the connection. It remembers over a restart
// that there is one, because after a power cut the server is often back
// before the router.
func (c *Connection) guard() *internet.Guard {
	var self models.Agent
	if err := c.db.Where("built_in").Limit(1).Find(&self).Error; err != nil {
		log.Printf("⚠️  Reading what is known about the internet connection failed: %v", err)
	}
	seen, _ := self.Metadata[metadataInternet].(bool)
	guard := internet.New(c.addresses, seen)
	c.state = guard.State
	return guard
}

// look tells people when the connection went away and when it is back, and
// notes it for the admin pages
func (c *Connection) look(agentID uuid.UUID, now time.Time) {
	state := c.state()
	if !c.stored || state.Seen != c.seen || !state.LostSince.Equal(c.lost) {
		if err := c.store(agentID, state); err != nil {
			log.Printf("⚠️  Storing how the internet connection is failed: %v", err)
			return
		}
		switch {
		case state.Lost() && !state.LostSince.Equal(c.lost):
			log.Println("📵 No internet connection here. Services on the internet are unknown until it is back.")
		case !state.Lost() && !c.lost.IsZero():
			log.Printf("📶 The internet connection is back after %s", notifier.HumanDuration(now.Sub(c.lost)))
			if c.told {
				lost := c.lost
				c.alerts.NotifyAbout(c.services(agentID), func([]models.Service) *models.Incident { return connectionBack(lost, now) })
			}
			c.told = false
		}
		c.stored, c.seen, c.lost = true, state.Seen, state.LostSince
	}
	if state.Lost() && !c.told && now.Sub(state.LostSince) >= connectionPatience {
		c.told = true
		// It can only reach channels in the same network. The others hear
		// about it when the connection is back; trying again until then would
		// deliver this one after that.
		c.alerts.NotifyNow(c.services(agentID), func([]models.Service) *models.Incident { return connectionLost(state.LostSince) })
	}
}

// services returns what the server checks. Whoever hears about one of these
// has to know that nobody watches it right now.
func (c *Connection) services(agentID uuid.UUID) []models.Service {
	svcs, err := ServicesOf(c.db, agentID)
	if err != nil {
		log.Printf("⚠️  Reading what this server checks failed: %v", err)
	}
	return svcs
}

func (c *Connection) store(agentID uuid.UUID, state internet.State) error {
	metadata := models.JSON{metadataInternet: state.Seen}
	if state.Lost() {
		metadata[metadataInternetLost] = state.LostSince.UTC().Format(time.RFC3339)
	}
	return c.db.Model(&models.Agent{}).Where("id = ?", agentID).UpdateColumn("metadata", metadata).Error
}

func connectionLost(since time.Time) *models.Incident {
	return &models.Incident{
		ID:    uuid.New(),
		Title: "This server has no internet connection",
		Description: "UptimeHub can't check services on the internet, so they are shown as unknown and not as down. " +
			"What is in the same network is watched as usual.",
		Status:    "investigating",
		Severity:  "major",
		StartedAt: since,
		Link:      "/admin/agents",
	}
}

func connectionBack(since, now time.Time) *models.Incident {
	return &models.Incident{
		ID:    uuid.New(),
		Title: "This server's internet connection is back",
		Description: fmt.Sprintf("It was gone for %s. Services on the internet weren't checked in that time, which counts neither as up nor as down.",
			notifier.HumanDuration(now.Sub(since))),
		Status:     "resolved",
		Severity:   "minor",
		StartedAt:  since,
		ResolvedAt: &now,
		Link:       "/admin/agents",
	}
}
