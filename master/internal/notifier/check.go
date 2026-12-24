package notifier

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// setting is one key of a channel's config
type setting struct {
	name     string
	kind     string // text, number, list or map
	required bool
}

// channelSettings are the keys that each type of channel knows
var channelSettings = map[string][]setting{
	"email": {{"host", "text", true}, {"port", "number", true}, {"from", "text", true}, {"to", "list", true},
		{"user", "text", false}, {"password", "text", false}},
	"slack":    {{"webhook_url", "text", true}, {"channel", "text", false}},
	"discord":  {{"webhook_url", "text", true}},
	"telegram": {{"bot_token", "text", true}, {"chat_id", "text", true}, {"thread_id", "text", false}},
	"teams":    {{"webhook_url", "text", true}},
	"ntfy":     {{"topic", "text", true}, {"server", "text", false}, {"token", "text", false}},
	"webhook":  {{"url", "text", true}, {"headers", "map", false}},
}

// CheckConfig finds mistakes in a channel's config that would otherwise only
// show when an alert fails. It also turns values into the type they need: in a
// file, a chat ID may be a number and a single recipient a text.
func CheckConfig(channelType string, config models.JSON) error {
	settings, ok := channelSettings[channelType]
	if !ok {
		return errors.New("the type must be email, slack, discord, telegram, teams, ntfy or webhook")
	}
	var known []string
	for _, s := range settings {
		known = append(known, s.name)
		value, there := config[s.name]
		if !there || value == nil || value == "" {
			if s.required {
				return fmt.Errorf("a channel of type %s needs %s in its config", channelType, s.name)
			}
			delete(config, s.name)
			continue
		}
		fixed, ok := convert(value, s.kind)
		if !ok {
			return fmt.Errorf("%s must be a %s", s.name, s.kind)
		}
		config[s.name] = fixed
	}
	for name := range config {
		if !slices.Contains(known, name) {
			return fmt.Errorf("a channel of type %s has no setting %q, only %s", channelType, name, strings.Join(known, ", "))
		}
	}
	return nil
}

// DropUnknown takes the settings out of a new config that its type doesn't
// have, if they were stored before. They never did anything.
func DropUnknown(channelType string, config, stored models.JSON) {
	for name := range config {
		_, before := stored[name]
		if before && !slices.ContainsFunc(channelSettings[channelType], func(s setting) bool { return s.name == name }) {
			delete(config, name)
		}
	}
}

func convert(value interface{}, kind string) (interface{}, bool) {
	switch v := value.(type) {
	case string:
		switch kind {
		case "text":
			return v, true
		case "list":
			return []interface{}{v}, true
		case "number":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && fmt.Sprint(n) == v {
				return n, true
			}
			return v, strings.Contains(v, "${") // not filled in yet
		}
	case int, int64, uint64, float64:
		if kind == "text" {
			if f, ok := v.(float64); ok {
				return fmt.Sprintf("%.0f", f), true
			}
			return fmt.Sprint(v), true
		}
		return v, kind == "number"
	case []interface{}:
		for _, item := range v {
			if _, ok := item.(string); !ok {
				return nil, false
			}
		}
		return v, kind == "list" && len(v) > 0
	case map[string]interface{}:
		for _, item := range v {
			if _, ok := item.(string); !ok {
				return nil, false
			}
		}
		return v, kind == "map"
	}
	return nil, false
}

// SecretFields lists, per channel type, config keys whose values are
// secrets. Webhook addresses carry their credentials in the path, and whoever
// knows an ntfy topic can read and write it.
var SecretFields = map[string][]string{
	"email":    {"password"},
	"slack":    {"webhook_url"},
	"discord":  {"webhook_url"},
	"telegram": {"bot_token"},
	"teams":    {"webhook_url"},
	"ntfy":     {"topic", "token"},
	"webhook":  {"url"},
}

// SecretMaps lists config keys holding maps whose values are all secret
// (for example webhook headers such as Authorization).
var SecretMaps = map[string][]string{
	"webhook": {"headers"},
}
