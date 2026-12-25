package notifier

import (
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// DrillPrefix starts every alert of a fire drill, so nobody takes it for real
const DrillPrefix = "Fire drill: "

// DrillResult is how one channel did in a fire drill
type DrillResult struct {
	Channel string `json:"channel"`
	Type    string `json:"type"`
	Sent    bool   `json:"sent"`
	Millis  int64  `json:"ms"` // until the receiving side had accepted the alert
	Error   string `json:"error,omitempty"`
}

// Drill plays an outage of service: every enabled channel that hears about it
// gets the alert that it is down and, where that worked, the one that it is back. Nothing is
// stored, and the status page doesn't show it.
func (s *Service) Drill(service models.Service) []DrillResult {
	channels := slices.DeleteFunc(s.enabledChannels(), func(c models.NotificationChannel) bool { return !c.Hears(service) })
	results := make([]DrillResult, len(channels))
	down := drillAlert(service, time.Now())

	var wg sync.WaitGroup
	for i, channel := range channels {
		wg.Add(1)
		go func(i int, channel models.NotificationChannel) {
			defer wg.Done()
			start := time.Now()
			err := s.deliver(channel, down)
			results[i] = DrillResult{Channel: channel.Name, Type: channel.Type, Sent: err == nil, Millis: time.Since(start).Milliseconds()}
			if err == nil {
				up, now := *down, time.Now()
				up.Status, up.ResolvedAt = "resolved", &now
				err = s.deliver(channel, &up)
			}
			if err != nil {
				results[i].Error = err.Error()
			}
		}(i, channel)
	}
	wg.Wait()
	return results
}

func drillAlert(service models.Service, now time.Time) *models.Incident {
	service.Status = "down"
	return &models.Incident{
		ID:          uuid.New(),
		Title:       DrillPrefix + service.Name + " is experiencing issues",
		Description: "This is a fire drill, nothing is wrong. UptimeHub plays an outage to see which alerts arrive.",
		Status:      "investigating",
		Severity:    "major",
		StartedAt:   now,
		Service:     &service,
		Drill:       true,
	}
}
