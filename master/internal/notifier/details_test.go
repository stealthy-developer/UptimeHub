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

func TestAlertText(t *testing.T) {
	id := uuid.MustParse("6f1c1f0e-0000-4000-8000-000000000001")
	start := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	end := start.Add(72*time.Minute + 20*time.Second)
	svc := &models.Service{ID: id, Name: "Checkout API"}
	down := models.Incident{Description: "Checkout API is not responding", Status: "investigating",
		Cause: "HTTP 503 Service Unavailable", StartedAt: start, Service: svc}
	up := down
	up.Status, up.ResolvedAt = "resolved", &end

	s := NewService(nil)
	if got, want := s.alertText(&down), "Checkout API is not responding\nReason: HTTP 503 Service Unavailable"; got != want {
		t.Errorf("without PUBLIC_URL: %q, want %q", got, want)
	}

	s.SetPublicURL("https://status.example.com")
	link := "\nDetails: https://status.example.com/admin/services/detail?id=" + id.String()
	if got, want := s.alertText(&down), "Checkout API is not responding\nReason: HTTP 503 Service Unavailable"+link; got != want {
		t.Errorf("down: %q, want %q", got, want)
	}
	if got, want := s.alertText(&up), "Checkout API is not responding\nWas down for: 1h12m\nReason it was down: HTTP 503 Service Unavailable"+link; got != want {
		t.Errorf("up: %q, want %q", got, want)
	}

	// It was down before the incident was opened
	began := start.Add(-90 * time.Second)
	up.FailingSince = &began
	if got := s.alertText(&up); !strings.Contains(got, "Was down for: 1h14m\n") {
		t.Errorf("with its first failed check: %q", got)
	}

	// Alerts about an agent have no service, cause or page
	agent := agentStatusAlert("eu", false, 3, time.Minute, start)
	if got := s.alertText(agent); got != agent.Description {
		t.Errorf("agent alert: %q, want %q", got, agent.Description)
	}
}

func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		45 * time.Second:                "45s",
		12 * time.Minute:                "12m",
		20 * time.Minute:                "20m",
		time.Hour:                       "1h",
		10 * time.Hour:                  "10h",
		3*time.Hour + 5*time.Minute:     "3h5m",
		59*time.Minute + 50*time.Second: "1h",
	} {
		if got := HumanDuration(d); got != want {
			t.Errorf("HumanDuration(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestWebhookSaysWhy(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
	}))
	defer srv.Close()

	incident := testIncident()
	incident.Cause = "Connection refused"
	s := NewService(nil)
	s.SetPublicURL("https://status.example.com")
	ch := models.NotificationChannel{Type: "webhook", Config: models.JSON{"url": srv.URL}}
	if err := s.TestChannel(ch, incident); err != nil {
		t.Fatal(err)
	}
	var p WebhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if want := "https://status.example.com/admin/services/detail?id=" + incident.Service.ID.String(); p.URL != want || p.Cause != "Connection refused" {
		t.Errorf("payload cause %q url %q, want Connection refused and %q", p.Cause, p.URL, want)
	}
}
