package handlers

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestMaskChannelConfig(t *testing.T) {
	email := models.JSON{"host": "smtp.example.com", "password": "hunter2", "to": []interface{}{"a@example.com"}}
	got := maskChannelConfig("email", email)
	if got["password"] != secretMask {
		t.Fatalf("password not masked: %v", got["password"])
	}
	if got["host"] != "smtp.example.com" {
		t.Fatalf("host changed: %v", got["host"])
	}
	if email["password"] != "hunter2" {
		t.Fatal("masking must not modify the stored config")
	}

	slack := maskChannelConfig("slack", models.JSON{"webhook_url": "https://hooks.slack.com/services/T0/B0/xyz", "channel": "#alerts"})
	if slack["webhook_url"] != "https://hooks.slack.com/"+secretMask {
		t.Fatalf("slack url mask = %v", slack["webhook_url"])
	}
	if slack["channel"] != "#alerts" {
		t.Fatalf("channel changed: %v", slack["channel"])
	}

	hook := maskChannelConfig("webhook", models.JSON{
		"url":     "https://example.com/hook?token=abc",
		"headers": map[string]interface{}{"Authorization": "Bearer abc"},
	})
	if hook["url"] != "https://example.com/"+secretMask {
		t.Fatalf("webhook url mask = %v", hook["url"])
	}
	if hook["headers"].(map[string]interface{})["Authorization"] != secretMask {
		t.Fatalf("header not masked: %v", hook["headers"])
	}

	if got := maskChannelConfig("email", models.JSON{"password": ""}); got["password"] != "" {
		t.Fatalf("empty password should stay empty, got %v", got["password"])
	}
}

func TestMergeChannelSecrets(t *testing.T) {
	stored := models.JSON{"host": "smtp.example.com", "password": "hunter2"}

	// Unchanged (masked) password keeps the stored one.
	merged := mergeChannelSecrets("email", models.JSON{"host": "smtp2.example.com", "password": secretMask}, stored, "email")
	if merged["password"] != "hunter2" || merged["host"] != "smtp2.example.com" {
		t.Fatalf("unexpected merge: %v", merged)
	}

	// A new password replaces it; an empty one clears it.
	merged = mergeChannelSecrets("email", models.JSON{"password": "new"}, stored, "email")
	if merged["password"] != "new" {
		t.Fatalf("new password lost: %v", merged)
	}
	merged = mergeChannelSecrets("email", models.JSON{"password": ""}, stored, "email")
	if merged["password"] != "" {
		t.Fatalf("cleared password restored: %v", merged)
	}

	// A masked URL keeps the stored URL.
	merged = mergeChannelSecrets("slack",
		models.JSON{"webhook_url": "https://hooks.slack.com/" + secretMask},
		models.JSON{"webhook_url": "https://hooks.slack.com/services/T0/B0/xyz"}, "slack")
	if merged["webhook_url"] != "https://hooks.slack.com/services/T0/B0/xyz" {
		t.Fatalf("slack url not restored: %v", merged)
	}

	// Headers: masked values restored, new ones kept, unknown masked dropped.
	merged = mergeChannelSecrets("webhook",
		models.JSON{"headers": map[string]interface{}{"Authorization": secretMask, "X-New": "v", "X-Gone": secretMask}},
		models.JSON{"headers": map[string]interface{}{"Authorization": "Bearer abc"}}, "webhook")
	h := merged["headers"].(map[string]interface{})
	if h["Authorization"] != "Bearer abc" || h["X-New"] != "v" {
		t.Fatalf("headers merge wrong: %v", h)
	}
	if _, ok := h["X-Gone"]; ok {
		t.Fatalf("masked header without stored value should be dropped: %v", h)
	}

	// Changing the channel type never carries a secret over.
	merged = mergeChannelSecrets("webhook", models.JSON{"url": "https://x/" + secretMask}, models.JSON{"url": "https://x/secret"}, "slack")
	if _, ok := merged["url"]; ok {
		t.Fatalf("secret carried across types: %v", merged)
	}
}

func TestNewChannelsHideTheirSecrets(t *testing.T) {
	for kind, cfg := range map[string]models.JSON{
		"discord":  {"webhook_url": "https://discord.com/api/webhooks/1/secret"},
		"telegram": {"bot_token": "123:secret", "chat_id": "42"},
		"teams":    {"webhook_url": "https://example.logic.azure.com/workflows/secret"},
		"ntfy":     {"topic": "secret", "token": "secret", "server": "https://ntfy.sh"},
	} {
		masked := maskChannelConfig(kind, cfg)
		for key, value := range masked {
			if s, _ := value.(string); strings.Contains(s, "secret") {
				t.Errorf("%s: %s = %q", kind, key, s)
			}
		}
		// Saving the form without touching them keeps them
		if back := mergeChannelSecrets(kind, masked, cfg, kind); !reflect.DeepEqual(back, cfg) {
			t.Errorf("%s: saved %v, want %v", kind, back, cfg)
		}
	}
}
