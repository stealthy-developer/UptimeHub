package notifier

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func testIncident() *models.Incident {
	agentID := uuid.New()
	return &models.Incident{
		ID:          uuid.New(),
		Title:       "Test Alert",
		Description: "test",
		Status:      "investigating",
		Severity:    "minor",
		StartedAt:   time.Now(),
		Service: &models.Service{
			ID:           uuid.New(),
			Name:         "api",
			URL:          "http://api.default.svc.cluster.local",
			AgentID:      &agentID,
			DiscoveryKey: "svc/default/api",
		},
	}
}

func TestTestChannelSendsOnce(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer srv.Close()

	s := NewService(nil)
	for _, ch := range []models.NotificationChannel{
		{Name: "slack", Type: "slack", Config: models.JSON{"webhook_url": srv.URL}},
		{Name: "hook", Type: "webhook", Config: models.JSON{"url": srv.URL}},
	} {
		atomic.StoreInt32(&hits, 0)
		if err := s.TestChannel(ch, testIncident()); err != nil {
			t.Fatalf("%s: TestChannel error: %v", ch.Type, err)
		}
		if got := atomic.LoadInt32(&hits); got != 1 {
			t.Errorf("%s: test alert sent %d times, want 1", ch.Type, got)
		}
	}
}

func TestTestChannelReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	ch := models.NotificationChannel{Type: "webhook", Config: models.JSON{"url": srv.URL}}
	if err := NewService(nil).TestChannel(ch, testIncident()); err == nil {
		t.Fatal("expected an error when the webhook returns 500")
	}
}

func TestWebhookPayloadHasNoInternalDetails(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
	}))
	defer srv.Close()

	ch := models.NotificationChannel{Type: "webhook", Config: models.JSON{"url": srv.URL}}
	if err := NewService(nil).TestChannel(ch, testIncident()); err != nil {
		t.Fatalf("TestChannel error: %v", err)
	}

	for _, leak := range []string{"cluster.local", "agent_id", "discovery_key"} {
		if strings.Contains(string(body), leak) {
			t.Errorf("webhook payload contains %q: %s", leak, body)
		}
	}
	var p WebhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if p.Service == nil || p.Service.Name != "api" {
		t.Errorf("payload service = %+v, want name api", p.Service)
	}
}
