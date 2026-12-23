package handlers

import (
	"net/url"
	"strings"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// secretMask replaces secret values in API responses. When a client sends a
// value that still contains the mask back (an edit form that left the field
// alone), the stored secret is kept.
const secretMask = "********"

// maskChannelConfig returns a copy of cfg that is safe to return from the API.
func maskChannelConfig(channelType string, cfg models.JSON) models.JSON {
	out := make(models.JSON, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	for _, key := range notifier.SecretFields[channelType] {
		if s, ok := out[key].(string); ok && s != "" {
			out[key] = maskValue(s)
		}
	}
	for _, key := range notifier.SecretMaps[channelType] {
		if m, ok := out[key].(map[string]interface{}); ok {
			masked := make(map[string]interface{}, len(m))
			for hk, hv := range m {
				if s, ok := hv.(string); ok && s != "" {
					masked[hk] = secretMask
				} else {
					masked[hk] = hv
				}
			}
			out[key] = masked
		}
	}
	return out
}

// maskValue hides a secret. URLs keep their scheme and host so admins can
// still tell channels apart; everything else becomes the mask.
func maskValue(s string) string {
	if u, err := url.Parse(s); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host + "/" + secretMask
	}
	return secretMask
}

// isMasked reports whether a submitted value is (or contains) the mask, which
// means the client did not change the secret.
func isMasked(v interface{}) bool {
	s, ok := v.(string)
	return ok && strings.Contains(s, secretMask)
}

// mergeChannelSecrets returns the config to store when a channel is updated:
// secret values sent back masked are replaced by the stored ones. A secret is
// only kept if the channel type did not change.
func mergeChannelSecrets(channelType string, incoming, stored models.JSON, storedType string) models.JSON {
	if incoming == nil {
		incoming = models.JSON{}
	}
	sameType := channelType == storedType
	for _, key := range notifier.SecretFields[channelType] {
		if isMasked(incoming[key]) {
			if old, ok := stored[key]; ok && sameType {
				incoming[key] = old
			} else {
				delete(incoming, key)
			}
		}
	}
	for _, key := range notifier.SecretMaps[channelType] {
		m, ok := incoming[key].(map[string]interface{})
		if !ok {
			continue
		}
		oldMap, _ := stored[key].(map[string]interface{})
		for hk, hv := range m {
			if !isMasked(hv) {
				continue
			}
			if old, ok := oldMap[hk]; ok && sameType {
				m[hk] = old
			} else {
				delete(m, hk)
			}
		}
	}
	return incoming
}

// maskedChannel returns a copy of the channel with secrets hidden.
func maskedChannel(ch models.NotificationChannel) models.NotificationChannel {
	ch.Config = maskChannelConfig(ch.Type, ch.Config)
	return ch
}
