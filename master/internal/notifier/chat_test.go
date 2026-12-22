package notifier

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// receiver records the last request and answers with a status and a body
type receiver struct {
	*httptest.Server
	path, auth, body string
	status           int
	answer           string
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{status: http.StatusOK}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		r.path, r.auth, r.body = req.URL.Path, req.Header.Get("Authorization"), string(raw)
		w.WriteHeader(r.status)
		io.WriteString(w, r.answer)
	}))
	t.Cleanup(r.Close)
	return r
}

// get reads a value from the JSON body, such as get("embeds", 0, "title")
func (r *receiver) get(t *testing.T, path ...interface{}) interface{} {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(r.body), &v); err != nil {
		t.Fatalf("not JSON: %v: %s", err, r.body)
	}
	for _, p := range path {
		switch key := p.(type) {
		case string:
			m, _ := v.(map[string]interface{})
			v = m[key]
		case int:
			l, _ := v.([]interface{})
			if key >= len(l) {
				t.Fatalf("no %v in %s", path, r.body)
			}
			v = l[key]
		}
	}
	return v
}

func outage() (down, up *models.Incident) {
	start := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	end := start.Add(12 * time.Minute)
	down = &models.Incident{ID: uuid.New(), Title: "Shop <b>_1_ is experiencing issues", Description: "Automated incident", Status: "investigating",
		Severity: "major", Cause: "Connection refused", StartedAt: start, Service: &models.Service{ID: uuid.New(), Name: "Shop <b>_1_", URL: "http://shop.internal"}}
	recovered := *down
	recovered.Status, recovered.ResolvedAt = "resolved", &end
	return down, &recovered
}

func TestChatChannels(t *testing.T) {
	r := newReceiver(t)
	defer func(old string) { telegramAPI = old }(telegramAPI)
	telegramAPI = r.URL
	s := NewService(nil)
	s.SetPublicURL("https://status.example.com")
	down, up := outage()
	link := "https://status.example.com/admin/services/detail?id=" + down.Service.ID.String()

	channels := map[string]struct {
		config             models.JSON
		path               string
		title, text, click []interface{} // where they are in the body
		downTitle, upTitle string
	}{
		"discord": {models.JSON{"webhook_url": r.URL + "/api/webhooks/1/secret"}, "/api/webhooks/1/secret",
			[]interface{}{"embeds", 0, "title"}, []interface{}{"embeds", 0, "description"}, []interface{}{"embeds", 0, "url"},
			"Shop <b>_1_ is down", "Shop <b>_1_ is back up"},
		"telegram": {models.JSON{"bot_token": "123:secret", "chat_id": "-100200"}, "/bot123:secret/sendMessage",
			[]interface{}{"text"}, []interface{}{"text"}, nil,
			"🔴 <b>Shop &lt;b&gt;_1_ is down</b>\n", "✅ <b>Shop &lt;b&gt;_1_ is back up</b>\n"},
		"teams": {models.JSON{"webhook_url": r.URL + "/workflows/secret"}, "/workflows/secret",
			[]interface{}{"attachments", 0, "content", "body", 0, "text"}, []interface{}{"attachments", 0, "content", "body", 1, "text"},
			[]interface{}{"attachments", 0, "content", "actions", 0, "url"},
			`Shop <b>\_1\_ is down`, `Shop <b>\_1\_ is back up`},
		"ntfy": {models.JSON{"server": r.URL + "/", "topic": "secret", "token": "tk_1"}, "/",
			[]interface{}{"title"}, []interface{}{"message"}, []interface{}{"click"},
			"Shop <b>_1_ is down", "Shop <b>_1_ is back up"},
	}
	for kind, tt := range channels {
		t.Run(kind, func(t *testing.T) {
			ch := models.NotificationChannel{Type: kind, Config: tt.config}
			r.status, r.answer = http.StatusOK, ""
			for _, alert := range []struct {
				incident      *models.Incident
				title, detail string
			}{{down, tt.downTitle, "Reason: Connection refused"}, {up, tt.upTitle, "Was down for: 12m"}} {
				if err := s.TestChannel(ch, alert.incident); err != nil {
					t.Fatal(err)
				}
				if r.path != tt.path {
					t.Errorf("sent to %s, want %s", r.path, tt.path)
				}
				if got, _ := r.get(t, tt.title...).(string); !strings.HasPrefix(got, alert.title) {
					t.Errorf("title %q, want %q", got, alert.title)
				}
				if got, _ := r.get(t, tt.text...).(string); !strings.Contains(got, alert.detail) {
					t.Errorf("text %q, want %q in it", got, alert.detail)
				}
				if tt.click != nil && r.get(t, tt.click...) != link {
					t.Errorf("link %v, want %s", r.get(t, tt.click...), link)
				}
				if strings.Contains(r.body, "shop.internal") {
					t.Errorf("the service's address is in %s", r.body)
				}
			}
			if kind == "ntfy" && (r.auth != "Bearer tk_1" || r.get(t, "topic") != "secret") {
				t.Errorf("ntfy got %q, %s", r.auth, r.body)
			}

			// A refusal says why, without the secret
			r.status, r.answer = http.StatusBadRequest, `{"ok":false,"description":"Bad Request: chat not found"}`
			err := s.TestChannel(ch, down)
			if err == nil || !strings.Contains(err.Error(), "chat not found") || strings.Contains(err.Error(), "secret") {
				t.Errorf("refused: %v", err)
			}
			if err := s.TestChannel(models.NotificationChannel{Type: kind, Config: models.JSON{}}, down); err == nil || !strings.Contains(err.Error(), "missing") {
				t.Errorf("empty config: %v", err)
			}
		})
	}
}

func TestErrorsLeaveOutTheAddress(t *testing.T) {
	r := newReceiver(t)
	address := r.URL + "/services/secret"
	r.Close() // nobody answers now
	for _, ch := range []models.NotificationChannel{
		{Type: "slack", Config: models.JSON{"webhook_url": address}},
		{Type: "discord", Config: models.JSON{"webhook_url": address}},
		{Type: "webhook", Config: models.JSON{"url": address}},
		{Type: "webhook", Config: models.JSON{"url": "http://bad host/secret"}},
	} {
		if err := NewService(nil).TestChannel(ch, testIncident()); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", ch.Type, err)
		}
	}
}

func TestHeadline(t *testing.T) {
	now := time.Now()
	manual := &models.Incident{Title: "Slow search", Status: "identified", IsManual: true, Service: &models.Service{Name: "Search"}}
	for want, inc := range map[string]*models.Incident{
		"Slow search":                   manual,
		"Agent eu stopped reporting":    agentStatusAlert("eu", false, 1, time.Minute, now),
		"Agent eu is reporting again":   agentStatusAlert("eu", true, 1, 0, now),
		"Resolved: Slow search results": {Title: "Slow search results", Status: "resolved", IsManual: true},
	} {
		if got := headline(inc); got != want {
			t.Errorf("headline %q, want %q", got, want)
		}
	}
}
