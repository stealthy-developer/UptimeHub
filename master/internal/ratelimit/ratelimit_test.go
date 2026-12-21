package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterBlocksAfterMax(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(3, time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		l.Fail("a")
		if blocked, _ := l.Blocked("a"); blocked {
			t.Fatalf("blocked after %d failures", i+1)
		}
	}
	l.Fail("a")
	blocked, wait := l.Blocked("a")
	if !blocked || wait != time.Minute {
		t.Fatalf("want blocked for 1m, got %v %v", blocked, wait)
	}
	if blocked, _ := l.Blocked("b"); blocked {
		t.Fatal("other keys must not be blocked")
	}

	now = now.Add(time.Minute + time.Second)
	if blocked, _ := l.Blocked("a"); blocked {
		t.Fatal("block should expire")
	}
	// After the block, it takes Max new failures to block again.
	l.Fail("a")
	if blocked, _ := l.Blocked("a"); blocked {
		t.Fatal("one failure after a block must not block again")
	}
}

func TestLimiterWindowExpires(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(2, time.Minute)
	l.now = func() time.Time { return now }
	l.Fail("a")
	now = now.Add(2 * time.Minute)
	l.Fail("a")
	if blocked, _ := l.Blocked("a"); blocked {
		t.Fatal("failures in different windows must not add up")
	}
}

func TestLimiterReset(t *testing.T) {
	l := New(2, time.Minute)
	l.Fail("a")
	l.Reset("a")
	l.Fail("a")
	if blocked, _ := l.Blocked("a"); blocked {
		t.Fatal("reset should clear failures")
	}
}

func TestLimiterPrunes(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(5, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < maxEntries; i++ {
		l.Fail(string(rune(i)))
	}
	now = now.Add(2 * time.Minute)
	l.Fail("new")
	if len(l.entries) != 1 {
		t.Fatalf("expired entries not pruned: %d left", len(l.entries))
	}
}
