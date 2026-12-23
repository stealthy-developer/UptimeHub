package checker

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckHTTPUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	result := c.check(context.Background(), Target{ServiceID: "svc-1", Type: "http", URL: srv.URL})

	if !result.IsUp {
		t.Fatalf("expected service up, got down: %s", result.ErrorMessage)
	}
	if result.StatusCode != http.StatusOK {
		t.Errorf("StatusCode = %d, want %d", result.StatusCode, http.StatusOK)
	}
}

func TestCheckHTTPDownOnServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	result := c.check(context.Background(), Target{ServiceID: "svc-1", Type: "http", URL: srv.URL})

	if result.IsUp {
		t.Fatal("expected service down on 500, got up")
	}
	if result.ErrorMessage == "" {
		t.Error("expected error message for unhealthy status code")
	}
}

func TestCheckHTTPDownOnTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	result := c.check(context.Background(), Target{
		ServiceID: "svc-1",
		Type:      "http",
		URL:       srv.URL,
		Timeout:   50 * time.Millisecond,
	})

	if result.IsUp {
		t.Fatal("expected service down on timeout, got up")
	}
}

func TestCheckHTTPDownOnConnectionRefused(t *testing.T) {
	// Grab a port that nothing is listening on
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close()

	c := NewChecker(2 * time.Second)
	result := c.check(context.Background(), Target{ServiceID: "svc-1", Type: "http", URL: url})

	if result.IsUp {
		t.Fatal("expected service down on connection refused, got up")
	}
}

func TestCheckTCP(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	c := NewChecker(2 * time.Second)

	result := c.check(context.Background(), Target{ServiceID: "svc-1", Type: "tcp", URL: l.Addr().String()})
	if !result.IsUp {
		t.Fatalf("expected TCP service up, got down: %s", result.ErrorMessage)
	}

	// Closed port
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	closed.Close()

	result = c.check(context.Background(), Target{ServiceID: "svc-1", Type: "tcp", URL: addr, Timeout: time.Second})
	if result.IsUp {
		t.Fatal("expected TCP service down on closed port, got up")
	}
}

func TestCheckWithRetriesRecovers(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	result := c.checkWithRetries(context.Background(), Target{
		ServiceID: "svc-1",
		Type:      "http",
		URL:       srv.URL,
		Retries:   2,
	})

	if !result.IsUp {
		t.Fatalf("expected up after retry, got down: %s", result.ErrorMessage)
	}
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2", attempts)
	}
}

func TestCheckAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	targets := []Target{
		{ServiceID: "a", Type: "http", URL: srv.URL, Retries: 1},
		{ServiceID: "b", Type: "http", URL: srv.URL, Retries: 1},
		{ServiceID: "c", Type: "http", URL: srv.URL, Retries: 1},
	}

	results := c.CheckAll(context.Background(), targets)

	if len(results) != len(targets) {
		t.Fatalf("got %d results, want %d", len(results), len(targets))
	}
	for _, r := range results {
		if !r.IsUp {
			t.Errorf("service %s expected up: %s", r.ServiceID, r.ErrorMessage)
		}
	}
}

func TestCheckDoesNotRetryAfterTimeout(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	start := time.Now()
	result := c.Check(context.Background(), Target{
		ServiceID: "svc-1",
		Type:      "http",
		URL:       srv.URL,
		Timeout:   50 * time.Millisecond,
		Retries:   3,
	})

	if result.IsUp {
		t.Fatal("expected down on timeout")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Errorf("attempts = %d, want 1 (no retry after a timeout)", got)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("check took %s, want well under a second", elapsed)
	}
}

func TestCheckRetriesFastFailures(t *testing.T) {
	old := retryPause
	retryPause = 10 * time.Millisecond
	defer func() { retryPause = old }()

	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	result := c.Check(context.Background(), Target{ServiceID: "svc-1", Type: "http", URL: srv.URL, Retries: 3})

	if result.IsUp {
		t.Fatal("expected down")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Errorf("attempts = %d, want 3", got)
	}
}

func TestCheckHTTPReportsCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	if result := c.check(context.Background(), Target{Type: "http", URL: srv.URL}); result.IsUp || result.CertExpiresAt != nil {
		t.Fatalf("an unknown certificate was accepted: %+v", result)
	}

	c.client = srv.Client() // trusts the test server
	result := c.check(context.Background(), Target{Type: "http", URL: srv.URL})
	if !result.IsUp || result.CertExpiresAt == nil || !result.CertExpiresAt.Equal(srv.Certificate().NotAfter) {
		t.Fatalf("got %+v, want the certificate's end %v", result, srv.Certificate().NotAfter)
	}
}

// A certificate is only seen when a connection begins, so connections must
// not be kept forever
func TestCheckerReconnects(t *testing.T) {
	var connections atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	c := NewChecker(5 * time.Second)
	target := Target{Type: "http", URL: srv.URL}
	for range 3 {
		c.check(context.Background(), target)
	}
	if n := connections.Load(); n != 1 {
		t.Fatalf("3 checks in a row used %d connections, want 1", n)
	}
	c.reconnect = time.Now().Add(-time.Second)
	c.check(context.Background(), target)
	if n := connections.Load(); n != 2 {
		t.Fatalf("%d connections after the pause, want a new one", n)
	}
}
