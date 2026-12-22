package notifier

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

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

	// Message
	subject := fmt.Sprintf("[%s] %s: %s", incident.Severity, incident.Status, incident.Title)
	if incident.Service != nil {
		subject = fmt.Sprintf("[%s] %s: %s (%s)", incident.Severity, incident.Status, incident.Service.Name, incident.Title)
	}

	body := fmt.Sprintf("Incident: %s\nStatus: %s\nSeverity: %s\nStarted At: %s\n\n%s",
		incident.Title, incident.Status, incident.Severity, incident.StartedAt.Format(time.RFC1123), s.alertText(incident))

	msg := []byte("From: " + cfg.From + "\r\n" +
		"To: " + strings.Join(cfg.To, ", ") + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"\r\n" +
		body + "\r\n")

	// Auth
	var auth smtp.Auth
	if cfg.User != "" && cfg.Password != "" {
		auth = smtp.PlainAuth("", cfg.User, cfg.Password, cfg.Host)
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	return sendMail(addr, cfg.Host, auth, cfg.From, cfg.To, msg, smtpTimeout)
}

// smtpTimeout bounds the whole SMTP conversation so a stuck mail server can't
// hang alert delivery forever
const smtpTimeout = 30 * time.Second

// sendMail works like smtp.SendMail (STARTTLS when the server offers it, then
// optional auth) but with a dial timeout and a deadline on the connection.
func sendMail(addr, host string, auth smtp.Auth, from string, to []string, msg []byte, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("connect to SMTP server: %w", err)
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		conn.Close()
		return err
	}

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("start SMTP session: %w", err)
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if auth != nil {
		if ok, _ := c.Extension("AUTH"); !ok {
			return fmt.Errorf("SMTP server does not support AUTH")
		}
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("SMTP auth: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
