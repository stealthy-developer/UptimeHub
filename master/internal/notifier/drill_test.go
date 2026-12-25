package notifier

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// inbox takes requests and refuses the first few
type inbox struct {
	mu     sync.Mutex
	refuse int
	bodies []string
}

func newInbox(t *testing.T, refuse int) (*inbox, string) {
	in := &inbox{refuse: refuse}
	srv := httptest.NewServer(in)
	t.Cleanup(srv.Close)
	return in, srv.URL
}

func (in *inbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.refuse > 0 {
		in.refuse--
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	body, _ := io.ReadAll(r.Body)
	in.bodies = append(in.bodies, string(body))
}

func (in *inbox) got() []string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return append([]string{}, in.bodies...)
}

func addChannel(t *testing.T, db *gorm.DB, name, kind, url string, enabled bool) {
	t.Helper()
	key := "webhook_url"
	if kind == "webhook" {
		key = "url"
	}
	if err := db.Create(&models.NotificationChannel{Name: name, Type: kind, Config: models.JSON{key: url}, Enabled: enabled}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDrill(t *testing.T) {
	db := dbtest.New(t, "uptimehub_notifier_drill")
	slack, slackURL := newInbox(t, 0)
	hook, hookURL := newInbox(t, 0)
	_, brokenURL := newInbox(t, 1000)
	off, offURL := newInbox(t, 0)
	addChannel(t, db, "team", "slack", slackURL, true)
	addChannel(t, db, "tickets", "webhook", hookURL, true)
	addChannel(t, db, "broken", "slack", brokenURL, true)
	addChannel(t, db, "off", "slack", offURL, false)

	results := map[string]DrillResult{}
	for _, r := range NewService(db).Drill(models.Service{ID: uuid.New(), Name: "Shop", Status: "up"}) {
		results[r.Channel] = r
	}
	if len(results) != 3 || !results["team"].Sent || !results["tickets"].Sent || results["team"].Error != "" {
		t.Fatalf("results = %+v", results)
	}
	if r := results["broken"]; r.Sent || r.Error == "" || strings.Contains(r.Error, brokenURL) {
		t.Errorf("broken channel: %+v", r)
	}
	if got := slack.got(); len(got) != 2 || !strings.Contains(got[0], "Fire drill") || !strings.Contains(got[1], "Fire drill") {
		t.Errorf("slack got %q, want a drill's down and back alerts", got)
	}
	if got := hook.got(); len(got) != 2 || !strings.Contains(got[0], `"drill":true`) {
		t.Errorf("webhook got %q", got)
	}
	if got := off.got(); len(got) != 0 {
		t.Errorf("a channel that is off got %q", got)
	}

	var logged, incidents int64
	db.Model(&models.AlertLog{}).Count(&logged)
	db.Model(&models.Incident{}).Count(&incidents)
	if logged != 0 || incidents != 0 {
		t.Errorf("a drill left %d log entries and %d incidents", logged, incidents)
	}
}

func TestNotifyTriesAgainAndSplitsForWebhooks(t *testing.T) {
	db := dbtest.New(t, "uptimehub_notifier_retry")
	slack, slackURL := newInbox(t, 2)
	hook, hookURL := newInbox(t, 0)
	addChannel(t, db, "team", "slack", slackURL, true)
	addChannel(t, db, "tickets", "webhook", hookURL, true)

	s := NewService(db)
	s.retries = []time.Duration{time.Millisecond, time.Millisecond}
	one, two := testIncident(), testIncident()
	for _, i := range []*models.Incident{one, two} {
		if err := db.Create(&models.Incident{ID: i.ID, Title: i.Title, StartedAt: i.StartedAt}).Error; err != nil {
			t.Fatal(err)
		}
	}
	alert := *one
	alert.Title, alert.Service = "2 services are down", nil
	svcs := []models.Service{{ID: uuid.New(), Name: "Shop"}}
	s.Notify(svcs, func([]models.Service) (*models.Incident, []*models.Incident) {
		return &alert, []*models.Incident{one, two}
	})

	var logs []models.AlertLog
	for i := 0; i < 200 && len(logs) < 3; i++ {
		time.Sleep(20 * time.Millisecond)
		db.Where("status = 'sent'").Find(&logs)
	}
	if len(logs) != 3 {
		t.Fatalf("alert log = %+v, want one line for each message", logs)
	}
	grouped := 0
	for _, l := range logs {
		if strings.Contains(l.Title, "2 services are down") {
			grouped++
		}
	}
	if grouped != 1 {
		t.Errorf("alert log = %+v, want what the chat message said", logs)
	}
	if got := slack.got(); len(got) != 1 || !strings.Contains(got[0], "2 services are down") {
		t.Errorf("slack got %q, want one message for both", got)
	}
	if got := hook.got(); len(got) != 2 {
		t.Errorf("webhook got %d messages, want one for each incident", len(got))
	}
}
