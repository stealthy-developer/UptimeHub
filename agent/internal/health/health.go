// Package health serves the agent's liveness, readiness and metrics
// endpoints for Kubernetes probes and Prometheus.
package health

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

// State is what the agent reports about itself. It is safe for concurrent use.
type State struct {
	mu            sync.Mutex
	registered    bool
	configSynced  bool
	services      int
	reportsOK     uint64
	reportsFailed uint64
	lastReportOK  time.Time
	dropped       uint64
	buffered      func() int
}

// NewState returns an empty state.
func NewState() *State {
	return &State{}
}

// SetBufferLen sets the function that reports how many results are waiting
// to be sent.
func (s *State) SetBufferLen(fn func() int) {
	s.mu.Lock()
	s.buffered = fn
	s.mu.Unlock()
}

// AddDropped counts results dropped because the buffer was full.
func (s *State) AddDropped(n uint64) {
	s.mu.Lock()
	s.dropped += n
	s.mu.Unlock()
}

// SetRegistered marks that the agent has a token for the master.
func (s *State) SetRegistered() {
	s.mu.Lock()
	s.registered = true
	s.mu.Unlock()
}

// ConfigSynced records a successful config sync with n services.
func (s *State) ConfigSynced(n int) {
	s.mu.Lock()
	s.configSynced = true
	s.services = n
	s.mu.Unlock()
}

// ReportResult records the outcome of sending results to the master.
func (s *State) ReportResult(err error, at time.Time) {
	s.mu.Lock()
	if err == nil {
		s.reportsOK++
		s.lastReportOK = at
	} else {
		s.reportsFailed++
	}
	s.mu.Unlock()
}

// Ready reports whether the agent is registered and has its config, with a
// reason when it isn't.
func (s *State) Ready() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.registered:
		return false, "not registered with the master yet"
	case !s.configSynced:
		return false, "no config from the master yet"
	}
	return true, ""
}

// Handler returns the HTTP handler for /livez, /readyz and /metrics.
func Handler(s *State) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/livez", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if ok, reason := s.Ready(); !ok {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready", "reason": reason})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		s.writeMetrics(w)
	})
	return mux
}

func (s *State) writeMetrics(w http.ResponseWriter) {
	s.mu.Lock()
	ready := 0
	if s.registered && s.configSynced {
		ready = 1
	}
	services, ok, failed, last := s.services, s.reportsOK, s.reportsFailed, s.lastReportOK
	dropped, bufferLen := s.dropped, s.buffered
	s.mu.Unlock()

	buffered := 0
	if bufferLen != nil {
		buffered = bufferLen()
	}
	lastTS := 0.0
	if !last.IsZero() {
		lastTS = float64(last.UnixNano()) / 1e9
	}

	fmt.Fprintf(w, "# HELP uptimehub_agent_ready Whether the agent is registered and has its config.\n# TYPE uptimehub_agent_ready gauge\nuptimehub_agent_ready %d\n", ready)
	fmt.Fprintf(w, "# HELP uptimehub_agent_services Services this agent checks.\n# TYPE uptimehub_agent_services gauge\nuptimehub_agent_services %d\n", services)
	fmt.Fprintf(w, "# HELP uptimehub_agent_buffered_results Check results waiting to be sent to the master.\n# TYPE uptimehub_agent_buffered_results gauge\nuptimehub_agent_buffered_results %d\n", buffered)
	fmt.Fprintf(w, "# HELP uptimehub_agent_dropped_results_total Check results dropped because the buffer was full.\n# TYPE uptimehub_agent_dropped_results_total counter\nuptimehub_agent_dropped_results_total %d\n", dropped)
	fmt.Fprintf(w, "# HELP uptimehub_agent_reports_total Attempts to send results to the master, by result.\n# TYPE uptimehub_agent_reports_total counter\nuptimehub_agent_reports_total{result=\"ok\"} %d\nuptimehub_agent_reports_total{result=\"error\"} %d\n", ok, failed)
	fmt.Fprintf(w, "# HELP uptimehub_agent_last_report_timestamp_seconds When results were last sent successfully (Unix time).\n# TYPE uptimehub_agent_last_report_timestamp_seconds gauge\nuptimehub_agent_last_report_timestamp_seconds %g\n", lastTS)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Serve runs the health server on addr until ctx is done. An empty addr
// turns it off.
func Serve(ctx context.Context, addr string, s *State) {
	if addr == "" {
		return
	}
	srv := &http.Server{Addr: addr, Handler: Handler(s), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		// ctx is already done here, so keep its values but not its cancellation.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go func() {
		log.Printf("🩺 Health endpoints on %s (/livez, /readyz, /metrics)", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("⚠️  Health server stopped: %v", err)
		}
	}()
}
