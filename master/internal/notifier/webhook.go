package notifier

import (
	"fmt"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// WebhookPayload is the JSON body sent to webhook channels. It carries the
// incident and the service's name and status, without internal details such
// as agent IDs or discovery keys.
type WebhookPayload struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Severity    string `json:"severity"`
	// Cause says why the service was seen as down; empty if unknown
	Cause string `json:"cause,omitempty"`
	// URL is the service's page in the admin UI, when PUBLIC_URL is set
	URL        string     `json:"url,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
	// FailingSince is when the checks began to fail, before StartedAt
	FailingSince *time.Time      `json:"failing_since,omitempty"`
	Service      *WebhookService `json:"service,omitempty"`
	// OutageID is the same for incidents that belong to one outage
	OutageID string `json:"outage_id,omitempty"`
	// Changes are what happened to the service just before, newest first
	Changes []WebhookChange `json:"changes,omitempty"`
	// Drill is true for a fire drill: nothing is wrong
	Drill bool `json:"drill,omitempty"`
}

type WebhookChange struct {
	Kind       string    `json:"kind"`
	Summary    string    `json:"summary"`
	HappenedAt time.Time `json:"happened_at"`
}

type WebhookService struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Group  string `json:"group,omitempty"`
}

func newWebhookPayload(incident *models.Incident) WebhookPayload {
	p := WebhookPayload{
		ID:          incident.ID.String(),
		Title:       incident.Title,
		Description: incident.Description,
		Status:      incident.Status,
		Severity:    incident.Severity,
		Cause:       incident.Cause,
		StartedAt:   incident.StartedAt,
		ResolvedAt:  incident.ResolvedAt,
		Drill:       incident.Drill,

		FailingSince: incident.FailingSince,
	}
	if incident.OutageID != nil {
		p.OutageID = incident.OutageID.String()
	}
	for _, change := range incident.Changes {
		p.Changes = append(p.Changes, WebhookChange{Kind: change.Kind, Summary: change.Text(), HappenedAt: change.HappenedAt})
	}
	if incident.Service != nil {
		p.Service = &WebhookService{
			ID:     incident.Service.ID.String(),
			Name:   incident.Service.Name,
			Status: incident.Service.Status,
			Group:  incident.Service.GroupName,
		}
	}
	return p
}

type WebhookConfig struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func (s *Service) sendWebhook(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg WebhookConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid webhook config: %w", err)
	}

	if cfg.URL == "" {
		return fmt.Errorf("missing webhook url")
	}

	// Send the incident as JSON payload
	payload := newWebhookPayload(incident)
	payload.URL = s.serviceLink(incident)

	headers := map[string]string{"X-UptimeHub-Event": incident.Status}
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	return postJSON("the webhook", cfg.URL, payload, headers)
}
