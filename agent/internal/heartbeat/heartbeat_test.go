package heartbeat

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHeartbeatUsesCurrentTokenAndReports401(t *testing.T) {
	var lastAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth.Store(r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var token atomic.Value
	token.Store("stale")
	var unauthorized int32

	h := NewHeartbeat(srv.URL, func() string { return token.Load().(string) }, time.Hour, func() {
		atomic.AddInt32(&unauthorized, 1)
		token.Store("good")
	})

	h.send()
	if atomic.LoadInt32(&unauthorized) != 1 {
		t.Fatalf("onUnauthorized called %d times, want 1", unauthorized)
	}

	h.send()
	if got := lastAuth.Load(); got != "Bearer good" {
		t.Errorf("second heartbeat used %q, want the refreshed token", got)
	}
	if atomic.LoadInt32(&unauthorized) != 1 {
		t.Errorf("onUnauthorized called again after the token was refreshed")
	}
}

func TestStopWaitsForLoop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	h := NewHeartbeat(srv.URL, func() string { return "t" }, 10*time.Millisecond, nil)
	h.Start()
	time.Sleep(30 * time.Millisecond)

	done := make(chan struct{})
	go func() { h.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return")
	}
}
