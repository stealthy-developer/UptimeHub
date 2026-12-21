package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/agent/internal/checker"
	"github.com/stealthy-developer/UptimeHub/agent/internal/config"
	"github.com/stealthy-developer/UptimeHub/agent/internal/reporter"
	"github.com/stealthy-developer/UptimeHub/agent/internal/scheduler"
)

func TestNextBackoff(t *testing.T) {
	base, max := 5*time.Second, time.Minute
	if got := nextBackoff(5*time.Second, base, max); got != 10*time.Second {
		t.Errorf("got %s, want 10s", got)
	}
	if got := nextBackoff(45*time.Second, base, max); got != time.Minute {
		t.Errorf("got %s, want the 1m cap", got)
	}
	if got := nextBackoff(0, base, max); got != 10*time.Second {
		t.Errorf("got %s, want 10s from the base", got)
	}
}

func TestTargetsFromUsesServiceInterval(t *testing.T) {
	cfg := &reporter.ConfigResponse{Services: []reporter.ServiceConfig{
		{ID: "a", Type: "http", URL: "http://a", CheckInterval: 15, Timeout: 3, Retries: 2},
	}}
	targets := targetsFrom(cfg)
	if len(targets) != 1 {
		t.Fatalf("got %d targets", len(targets))
	}
	if targets[0].Interval != 15*time.Second || targets[0].Timeout != 3*time.Second || targets[0].Retries != 2 {
		t.Errorf("target = %+v", targets[0])
	}
}

// fakeMaster accepts results only with the token issued by its register
// endpoint, and can be switched to failing mode
type fakeMaster struct {
	token     atomic.Value
	down      atomic.Bool
	received  atomic.Int32
	registers atomic.Int32
	cluster   atomic.Value
}

func (m *fakeMaster) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/agent/register", func(w http.ResponseWriter, r *http.Request) {
		n := m.registers.Add(1)
		var body reporter.RegisterRequest
		json.NewDecoder(r.Body).Decode(&body)
		m.cluster.Store(body.ClusterID)
		tok := "token-" + strconv.Itoa(int(n))
		m.token.Store(tok)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"agent_id": "agent-1", "token": tok})
	})
	mux.HandleFunc("/api/agent/status", func(w http.ResponseWriter, r *http.Request) {
		if m.down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+m.token.Load().(string) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body reporter.StatusRequest
		json.NewDecoder(r.Body).Decode(&body)
		m.received.Add(int32(len(body.Results)))
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func TestFlushKeepsResultsWhileMasterIsDown(t *testing.T) {
	m := &fakeMaster{}
	m.token.Store("good")
	srv := httptest.NewServer(m.handler())
	defer srv.Close()

	rep := reporter.NewReporter(srv.URL, "good")
	buf := scheduler.NewBuffer(100)
	buf.Add(checker.CheckResult{ServiceID: "a"}, checker.CheckResult{ServiceID: "b"})

	m.down.Store(true)
	if err := flush(context.Background(), rep, buf); err == nil {
		t.Fatal("expected an error while the master is down")
	}
	if buf.Len() != 2 {
		t.Fatalf("buffer has %d results after a failed send, want 2", buf.Len())
	}

	m.down.Store(false)
	if err := flush(context.Background(), rep, buf); err != nil {
		t.Fatalf("flush error: %v", err)
	}
	if buf.Len() != 0 || m.received.Load() != 2 {
		t.Errorf("buffer %d, master received %d; want 0 and 2", buf.Len(), m.received.Load())
	}
}

func TestReRegistersAfter401(t *testing.T) {
	m := &fakeMaster{}
	m.token.Store("issued-by-master")
	srv := httptest.NewServer(m.handler())
	defer srv.Close()

	rep := reporter.NewReporter(srv.URL, "stale-token")
	auth := &authenticator{rep: rep, cfg: &config.Config{AgentName: "a", EnrollmentToken: "enroll"}}
	buf := scheduler.NewBuffer(100)
	buf.Add(checker.CheckResult{ServiceID: "a"})

	err := flush(context.Background(), rep, buf)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected a 401 error, got %v", err)
	}
	auth.handle(context.Background(), err)

	if m.registers.Load() != 1 {
		t.Fatalf("registered %d times, want 1", m.registers.Load())
	}
	if err := flush(context.Background(), rep, buf); err != nil {
		t.Fatalf("flush after re-registering: %v", err)
	}
	if m.received.Load() != 1 {
		t.Errorf("master received %d results, want the 1 buffered result", m.received.Load())
	}

	// A second 401 right away does not register again
	auth.handle(context.Background(), reporter.ErrUnauthorized)
	if m.registers.Load() != 1 {
		t.Errorf("registered again within the minimum gap")
	}
}

func TestRegisterSendsClusterID(t *testing.T) {
	m := &fakeMaster{}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()

	for _, tc := range []struct {
		name   string
		lookup func(context.Context) (string, error)
		want   string
	}{
		{"known", func(context.Context) (string, error) { return "cluster-uid", nil }, "cluster-uid"},
		{"no permission", func(context.Context) (string, error) { return "", errors.New("forbidden") }, ""},
		{"outside kubernetes", nil, ""},
	} {
		auth := &authenticator{rep: reporter.NewReporter(srv.URL, ""), cfg: &config.Config{AgentName: "a", EnrollmentToken: "enroll"}, clusterID: tc.lookup}
		if err := auth.registerOnce(context.Background()); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := m.cluster.Load(); got != tc.want {
			t.Errorf("%s: cluster_id = %q, want %q", tc.name, got, tc.want)
		}
	}
}
