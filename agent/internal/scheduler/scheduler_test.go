package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/agent/internal/checker"
)

type counter struct {
	mu   sync.Mutex
	hits map[string]int
	up   map[string]bool
}

func newCounter() *counter { return &counter{hits: map[string]int{}, up: map[string]bool{}} }

func (c *counter) check(ctx context.Context, t checker.Target) checker.CheckResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hits[t.ServiceID]++
	up, ok := c.up[t.ServiceID]
	if !ok {
		up = true
	}
	return checker.CheckResult{ServiceID: t.ServiceID, IsUp: up, CheckedAt: time.Now()}
}

func (c *counter) count(id string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits[id]
}

func fastOpts() Options {
	return Options{
		DefaultInterval: 100 * time.Millisecond,
		MinInterval:     10 * time.Millisecond,
		RecheckInterval: 20 * time.Millisecond,
		Tick:            5 * time.Millisecond,
	}
}

func runFor(s *Scheduler, d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	s.Run(ctx)
}

func TestEachServiceUsesItsOwnInterval(t *testing.T) {
	c := newCounter()
	buf := NewBuffer(1000)
	s := New(c.check, buf, fastOpts())
	s.SetTargets([]checker.Target{
		{ServiceID: "fast", Interval: 20 * time.Millisecond},
		{ServiceID: "slow", Interval: 200 * time.Millisecond},
	})

	runFor(s, 300*time.Millisecond)

	fast, slow := c.count("fast"), c.count("slow")
	if slow < 1 || slow > 3 {
		t.Errorf("slow service checked %d times in 300ms with a 200ms interval", slow)
	}
	if fast < 3*slow {
		t.Errorf("fast service checked %d times, slow %d: intervals are not respected", fast, slow)
	}
	// Checks still running at shutdown are not recorded
	if n := buf.Len(); n > fast+slow || n < fast+slow-2 {
		t.Errorf("buffer holds %d results, want about %d", n, fast+slow)
	}
}

func TestFailingServiceIsRecheckedSooner(t *testing.T) {
	c := newCounter()
	c.up["down"] = false
	s := New(c.check, NewBuffer(100), fastOpts())
	s.SetTargets([]checker.Target{
		{ServiceID: "down", Interval: time.Second},
		{ServiceID: "ok", Interval: time.Second},
	})

	runFor(s, 150*time.Millisecond)

	if got := c.count("down"); got < 4 {
		t.Errorf("failing service checked %d times in 150ms, want rechecks every 20ms", got)
	}
	if got := c.count("ok"); got != 1 {
		t.Errorf("healthy service checked %d times, want 1 with a 1s interval", got)
	}
}

func TestSetTargetsRemovesAndAdds(t *testing.T) {
	c := newCounter()
	s := New(c.check, NewBuffer(100), fastOpts())
	s.SetTargets([]checker.Target{{ServiceID: "a"}, {ServiceID: "b"}})
	if s.Len() != 2 {
		t.Fatalf("Len = %d, want 2", s.Len())
	}

	s.SetTargets([]checker.Target{{ServiceID: "b"}, {ServiceID: "c"}})
	if s.Len() != 2 {
		t.Fatalf("Len = %d, want 2", s.Len())
	}

	runFor(s, 30*time.Millisecond)
	if c.count("a") != 0 {
		t.Error("removed service was still checked")
	}
	if c.count("c") == 0 {
		t.Error("new service was not checked")
	}
}

func TestMinInterval(t *testing.T) {
	s := New(nil, NewBuffer(1), Options{MinInterval: 5 * time.Second})
	if got := s.intervalFor(checker.Target{Interval: time.Second}); got != 5*time.Second {
		t.Errorf("intervalFor(1s) = %s, want the 5s minimum", got)
	}
	if got := s.intervalFor(checker.Target{}); got != 30*time.Second {
		t.Errorf("intervalFor(0) = %s, want the 30s default", got)
	}
}

func TestNextDelay(t *testing.T) {
	s := New(nil, NewBuffer(1), Options{RecheckInterval: 10 * time.Second})
	if got := s.nextDelay(30*time.Second, true); got != 30*time.Second {
		t.Errorf("up: %s, want 30s", got)
	}
	if got := s.nextDelay(30*time.Second, false); got != 10*time.Second {
		t.Errorf("down: %s, want 10s", got)
	}
	if got := s.nextDelay(5*time.Second, false); got != 5*time.Second {
		t.Errorf("down with short interval: %s, want 5s", got)
	}
}
