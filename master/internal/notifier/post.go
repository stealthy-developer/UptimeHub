package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// postJSON sends payload to address. service names the receiver in errors,
// which never contain the address: it often holds a secret, and errors end
// up in the log and the admin UI.
func postJSON(service, address string, payload interface{}, headers map[string]string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("the %s address is not valid", service)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "UptimeHub-Notifier")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		var withAddress *url.Error
		if errors.As(err, &withAddress) {
			err = withAddress.Err
		}
		return fmt.Errorf("%s could not be reached: %w", service, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 {
		return nil
	}
	if reason := answerReason(resp.Body); reason != "" {
		return fmt.Errorf("%s answered %d: %s", service, resp.StatusCode, reason)
	}
	return fmt.Errorf("%s answered %d %s", service, resp.StatusCode, http.StatusText(resp.StatusCode))
}

// answerReason finds the explanation in an error answer. Telegram calls it
// "description", Discord "message" and ntfy "error"; Slack sends plain text.
func answerReason(body io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 4096))
	var answer map[string]interface{}
	if err := json.Unmarshal(raw, &answer); err == nil {
		for _, key := range []string{"description", "message", "error"} {
			if s, ok := answer[key].(string); ok && s != "" {
				return shorten(s, 200)
			}
		}
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, "<") { // a web page
		return ""
	}
	return shorten(text, 200)
}

// shorten cuts s to at most limit characters
func shorten(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// headline says what happened in one line, for channels that show little
// else on a locked phone
func headline(incident *models.Incident) string {
	if incident.Drill {
		played := *incident
		played.Drill = false
		return DrillPrefix + headline(&played)
	}
	resolved := incident.Status == "resolved"
	if incident.Service != nil && incident.Service.Name != "" && !incident.IsManual {
		if resolved {
			return incident.Service.Name + " is back up"
		}
		return incident.Service.Name + " is down"
	}
	if resolved && incident.Link == "" && !strings.Contains(incident.Title, "again") {
		return "Resolved: " + incident.Title
	}
	return incident.Title
}

// alertColor returns the color of an alert: red while something is wrong,
// yellow once somebody is on it, green when it is over
func alertColor(incident *models.Incident) int {
	switch incident.Status {
	case "resolved":
		return 0x2EB67D
	case "identified", "monitoring":
		return 0xECB22E
	default:
		return 0xD00000
	}
}
