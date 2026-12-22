package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// eventually waits until cond holds
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting: %s", what)
}

func TestBuiltinChecks(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_builtin")
	n := notifier.NewService(db)
	b := NewBuiltinChecks(db, NewMonitorService(db, NewOutageAlerts(db, n, true)), NewAgentHealthService(db, n, 3*time.Minute), nil)
	b.sync = 100 * time.Millisecond

	var broken atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer site.Close()

	status := func(id uuid.UUID) string {
		var svc models.Service
		db.First(&svc, "id = ?", id)
		return svc.Status
	}
	// A service nobody was asked to check, as an upgraded install may have
	unassigned := models.Service{Name: "unassigned", Type: "http", URL: site.URL, CheckInterval: 5}
	if err := db.Create(&unassigned).Error; err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	b.Start(ctx)

	var agent models.Agent
	eventually(t, "the built-in agent", func() bool {
		return db.Where("built_in").Limit(1).Find(&agent).RowsAffected == 1
	})
	if agent.Name != BuiltinAgentName || agent.Status != AgentStatusActive || agent.AgentGroupID != nil {
		t.Errorf("agent = %+v", agent)
	}

	svc := models.Service{Name: "site", Type: "http", URL: site.URL, AgentID: &agent.ID, CheckInterval: 5, Timeout: 2, Retries: 1, FailureThreshold: 1}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new service to be up", func() bool { return status(svc.ID) == "up" })

	broken.Store(true)
	eventually(t, "the failure to be noticed", func() bool { return status(svc.ID) == "down" })
	eventually(t, "an incident with its cause", func() bool {
		return count(t, db, &models.Incident{}, "service_id = ? AND cause = 'HTTP 503 Service Unavailable'", svc.ID) == 1
	})

	if n := count(t, db, &models.CheckResult{}, "service_id = ?", unassigned.ID); n != 0 {
		t.Errorf("%d checks of a service without an agent, want none", n)
	}

	cancel()
	b.Wait()

	// A restart uses the same agent; turning the checks off keeps it
	b2 := NewBuiltinChecks(db, NewMonitorService(db, NewOutageAlerts(db, n, true)), nil, nil)
	if again, err := b2.ensureAgent(); err != nil || again.ID != agent.ID {
		t.Errorf("after a restart: agent %v, %v; want %v", again.ID, err, agent.ID)
	}
	if err := b2.Disable(); err != nil {
		t.Fatal(err)
	}
	if s := status(svc.ID); s != "unknown" {
		t.Errorf("service is %q with the checks off, want unknown", s)
	}
	db.First(&agent, "id = ?", agent.ID)
	if agent.Status != AgentStatusInactive {
		t.Errorf("agent is %q with the checks off, want inactive", agent.Status)
	}
	if found, err := b2.heartbeat(agent.ID); err != nil || !found {
		t.Errorf("turning on again: %v, %v", found, err)
	}
	db.First(&agent, "id = ?", agent.ID)
	if agent.Status != AgentStatusActive {
		t.Errorf("agent is %q after turning on again, want active", agent.Status)
	}
}
