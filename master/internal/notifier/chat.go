package notifier

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Chat apps and phones that only need an address or a token

// DiscordConfig is a webhook of a Discord channel
type DiscordConfig struct {
	WebhookURL string `json:"webhook_url"`
}

func (s *Service) sendDiscord(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg DiscordConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid discord config: %w", err)
	}
	if cfg.WebhookURL == "" {
		return errors.New("missing webhook_url")
	}
	embed := map[string]interface{}{
		"title":       shorten(headline(incident), 256),
		"description": shorten(alertBody(incident), 4000),
		"color":       alertColor(incident),
		"timestamp":   incidentTime(incident).UTC().Format("2006-01-02T15:04:05Z"),
	}
	if link := s.serviceLink(incident); link != "" {
		embed["url"] = link
	}
	return postJSON("Discord", cfg.WebhookURL, map[string]interface{}{
		"username": "UptimeHub",
		"embeds":   []interface{}{embed},
		// A service called @everyone must not ping everyone
		"allowed_mentions": map[string]interface{}{"parse": []string{}},
	}, nil)
}

// TelegramConfig is a bot and the chat it writes to
type TelegramConfig struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
	// ThreadID is a topic in a group with topics; optional
	ThreadID string `json:"thread_id"`
}

// telegramAPI is replaced in tests
var telegramAPI = "https://api.telegram.org"

func (s *Service) sendTelegram(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg TelegramConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid telegram config: %w", err)
	}
	if cfg.BotToken == "" || cfg.ChatID == "" {
		return errors.New("missing bot_token or chat_id")
	}
	icon := "🔴"
	if incident.Status == "resolved" {
		icon = "✅"
	}
	text := icon + " <b>" + html.EscapeString(shorten(headline(incident), 300)) + "</b>\n" + html.EscapeString(shorten(alertBody(incident), 3000))
	if link := s.serviceLink(incident); link != "" {
		text += "\n<a href=\"" + html.EscapeString(link) + "\">Details</a>"
	}
	message := map[string]interface{}{
		"chat_id":              cfg.ChatID,
		"text":                 text,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if cfg.ThreadID != "" {
		id, err := strconv.Atoi(cfg.ThreadID)
		if err != nil {
			return errors.New("the topic ID must be a number")
		}
		message["message_thread_id"] = id
	}
	return postJSON("Telegram", telegramAPI+"/bot"+url.PathEscape(cfg.BotToken)+"/sendMessage", message, nil)
}

// TeamsConfig is the address of a Microsoft Teams workflow that posts what it
// gets to a channel
type TeamsConfig struct {
	WebhookURL string `json:"webhook_url"`
}

func (s *Service) sendTeams(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg TeamsConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid teams config: %w", err)
	}
	if cfg.WebhookURL == "" {
		return errors.New("missing webhook_url")
	}
	color := "attention"
	switch alertColor(incident) {
	case 0x2EB67D:
		color = "good"
	case 0xECB22E:
		color = "warning"
	}
	card := map[string]interface{}{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.4",
		"body": []interface{}{
			map[string]interface{}{"type": "TextBlock", "size": "large", "weight": "bolder", "wrap": true, "color": color, "text": plainMarkdown(headline(incident))},
			// Two line breaks, because one alone is a space there
			map[string]interface{}{"type": "TextBlock", "wrap": true, "text": strings.ReplaceAll(plainMarkdown(alertBody(incident)), "\n", "\n\n")},
		},
	}
	if link := s.serviceLink(incident); link != "" {
		card["actions"] = []interface{}{map[string]interface{}{"type": "Action.OpenUrl", "title": "Details", "url": link}}
	}
	return postJSON("Microsoft Teams", cfg.WebhookURL, map[string]interface{}{
		"type": "message",
		"attachments": []interface{}{map[string]interface{}{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"contentUrl":  nil,
			"content":     card,
		}},
	}, nil)
}

// plainMarkdown keeps names such as my_shop*2 as they are in Teams
func plainMarkdown(s string) string {
	return strings.NewReplacer("*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "`", "\\`").Replace(s)
}

// NtfyConfig is a topic on ntfy.sh or an own ntfy server, for push messages
// on a phone
type NtfyConfig struct {
	Server string `json:"server"` // empty is https://ntfy.sh
	Topic  string `json:"topic"`
	Token  string `json:"token"` // only for protected topics
}

func (s *Service) sendNtfy(channel models.NotificationChannel, incident *models.Incident) error {
	var cfg NtfyConfig
	if err := parseConfig(channel.Config, &cfg); err != nil {
		return fmt.Errorf("invalid ntfy config: %w", err)
	}
	if cfg.Topic == "" {
		return errors.New("missing topic")
	}
	if cfg.Server == "" {
		cfg.Server = "https://ntfy.sh"
	}
	priority, tag := 5, "red_circle"
	switch {
	case incident.Status == "resolved":
		priority, tag = 3, "white_check_mark"
	case incident.Severity == "minor":
		priority = 4
	}
	message := map[string]interface{}{
		"topic":    cfg.Topic,
		"title":    headline(incident),
		"message":  alertBody(incident),
		"priority": priority,
		"tags":     []string{tag},
	}
	if link := s.serviceLink(incident); link != "" {
		message["click"] = link
	}
	headers := map[string]string{}
	if cfg.Token != "" {
		headers["Authorization"] = "Bearer " + cfg.Token
	}
	return postJSON("ntfy", strings.TrimRight(cfg.Server, "/")+"/", message, headers)
}
