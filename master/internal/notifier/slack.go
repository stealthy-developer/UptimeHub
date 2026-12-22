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

type SlackConfig struct {
	WebhookURL string `json:"webhook_url"`
	Channel    string `json:"channel"`
}

type SlackPayload struct {
	Text        string       `json:"text"`
	Attachments []Attachment `json:"attachments"`
	Channel     string       `json:"channel,omitempty"`
}

type Attachment struct {
	Color  string `json:"color"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Footer string `json:"footer"`
	Ts     int64  `json:"ts"`
}

func (s *Service) sendSlack(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg SlackConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid slack config: %w", err)
	}

	if cfg.WebhookURL == "" {
		return fmt.Errorf("missing webhook_url")
	}

	color := "#36a64f" // green
	switch incident.Status {
	case "investigating":
		color = "#d00000" // red
	case "identified":
		color = "#ffcc00" // yellow
	}

	payload := SlackPayload{
		Text:    fmt.Sprintf("*%s Incident Update*", incident.Status),
		Channel: cfg.Channel,
		Attachments: []Attachment{
			{
				Color:  color,
				Title:  incident.Title,
				Text:   s.alertText(incident),
				Footer: "UptimeHub",
				Ts:     time.Now().Unix(),
			},
		},
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.WebhookURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("slack webhook failed with status: %d", resp.StatusCode)
	}

	return nil
}
