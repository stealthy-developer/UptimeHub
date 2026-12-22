package notifier

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// alertDetails returns what an alert says beyond the incident's description:
// why the service is down and how long it was down
func alertDetails(incident *models.Incident) []string {
	var lines []string
	if incident.Cause != "" && incident.Status != "resolved" {
		lines = append(lines, "Reason: "+incident.Cause)
	}
	if incident.Status != "resolved" {
		for i, change := range incident.Changes {
			if i == maxChanges {
				break
			}
			lines = append(lines, ChangeLine(change, incident.StartedAt))
		}
	}
	if incident.Status == "resolved" && incident.ResolvedAt != nil && incident.Service != nil {
		if d := incident.ResolvedAt.Sub(incident.StartedAt); d > 0 {
			lines = append(lines, "Was down for: "+HumanDuration(d))
			if incident.Cause != "" {
				lines = append(lines, "Reason it was down: "+incident.Cause)
			}
		}
	}
	return lines
}

// maxChanges is how many changes one alert mentions
const maxChanges = 3

// ChangeLine describes a change next to an outage that began at start
func ChangeLine(change models.Change, start time.Time) string {
	before := start.Sub(change.HappenedAt)
	if before < time.Minute {
		return "Changed at the same time: " + change.Text()
	}
	return "Changed " + HumanDuration(before) + " before: " + change.Text()
}

// alertBody is the incident's description followed by its details
func alertBody(incident *models.Incident) string {
	lines := alertDetails(incident)
	if incident.Description != "" {
		lines = append([]string{incident.Description}, lines...)
	}
	return strings.Join(lines, "\n")
}

// alertText is alertBody with a link, for channels without a place for one
func (s *Service) alertText(incident *models.Incident) string {
	text := alertBody(incident)
	if link := s.serviceLink(incident); link != "" {
		text = strings.TrimPrefix(text+"\nDetails: "+link, "\n")
	}
	return text
}

// incidentTime is when what the alert is about happened
func incidentTime(incident *models.Incident) time.Time {
	if incident.Status == "resolved" && incident.ResolvedAt != nil {
		return *incident.ResolvedAt
	}
	if incident.StartedAt.IsZero() {
		return time.Now()
	}
	return incident.StartedAt
}

// serviceLink returns the address of the page in the admin UI that shows more:
// the service's, or the alert's own. It is "" when there is none or
// PUBLIC_URL isn't set.
func (s *Service) serviceLink(incident *models.Incident) string {
	if s.publicURL != "" && incident.Link != "" {
		return s.publicURL + incident.Link
	}
	if s.publicURL == "" || incident.Service == nil || incident.Service.ID == uuid.Nil {
		return ""
	}
	return s.publicURL + "/admin/services/detail?id=" + incident.Service.ID.String()
}

// HumanDuration writes a duration without needless parts: 45s, 12m, 2h, 3h5m
func HumanDuration(d time.Duration) string {
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	d = d.Round(time.Minute)
	hours, minutes := int(d.Hours()), int(d.Minutes())%60
	switch {
	case hours == 0:
		return fmt.Sprintf("%dm", minutes)
	case minutes == 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dh%dm", hours, minutes)
	}
}
