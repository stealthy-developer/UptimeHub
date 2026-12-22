package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
	URL        string          `json:"url,omitempty"`
	StartedAt  time.Time       `json:"started_at"`
	ResolvedAt *time.Time      `json:"resolved_at"`
	Service    *WebhookService `json:"service,omitempty"`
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
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "UptimeHub-Notifier")
	req.Header.Set("X-UptimeHub-Event", incident.Status)

	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("webhook failed with status: %d", resp.StatusCode)
	}

	return nil
}
