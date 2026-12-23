package notifier

import (
	"fmt"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

type EmailConfig struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
}

func (s *Service) sendEmail(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg EmailConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid email config: %w", err)
	}

	if cfg.Host == "" || cfg.Port == 0 || cfg.From == "" || len(cfg.To) == 0 {
		return fmt.Errorf("missing required email config fields")
	}

	subject := fmt.Sprintf("[%s] %s: %s", incident.Severity, incident.Status, incident.Title)
	if incident.Service != nil {
		subject = fmt.Sprintf("[%s] %s: %s (%s)", incident.Severity, incident.Status, incident.Service.Name, incident.Title)
	}

	body := fmt.Sprintf("Incident: %s\nStatus: %s\nSeverity: %s\nStarted At: %s\n\n%s",
		incident.Title, incident.Status, incident.Severity, incident.StartedAt.Format(time.RFC1123), s.alertText(incident))

	return mail.Server{Host: cfg.Host, Port: cfg.Port, User: cfg.User, Password: cfg.Password}.
		Send(mail.Message{From: cfg.From, To: cfg.To, Subject: subject, Text: body})
}
