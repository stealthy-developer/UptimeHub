package scheduler

import (
	"testing"

	"github.com/stealthy-developer/UptimeHub/agent/internal/checker"
)

func res(id string) checker.CheckResult { return checker.CheckResult{ServiceID: id} }

func ids(rs []checker.CheckResult) string {
	out := ""
	for _, r := range rs {
		out += r.ServiceID
	}
	return out
}

func TestBufferDropsOldestWhenFull(t *testing.T) {
	b := NewBuffer(3)
	b.Add(res("a"), res("b"), res("c"), res("d"))
	if got := ids(b.Take(10)); got != "bcd" {
		t.Errorf("buffer = %q, want bcd", got)
	}
	if d := b.Dropped(); d != 1 {
		t.Errorf("Dropped = %d, want 1", d)
	}
	if d := b.Dropped(); d != 0 {
		t.Errorf("Dropped after reset = %d, want 0", d)
	}
}

func TestBufferTakeAndRequeue(t *testing.T) {
	b := NewBuffer(10)
	b.Add(res("a"), res("b"), res("c"))

	batch := b.Take(2)
	if ids(batch) != "ab" || b.Len() != 1 {
		t.Fatalf("Take(2) = %q, left %d", ids(batch), b.Len())
	}

	b.Add(res("d"))
	b.Requeue(batch) // send failed: keep order, oldest first
	if got := ids(b.Take(10)); got != "abcd" {
		t.Errorf("after requeue = %q, want abcd", got)
	}
}

func TestBufferRequeueRespectsCapacity(t *testing.T) {
	b := NewBuffer(3)
	b.Add(res("c"), res("d"))
	b.Requeue([]checker.CheckResult{res("a"), res("b")})
	if got := ids(b.Take(10)); got != "bcd" {
		t.Errorf("buffer = %q, want bcd (oldest dropped)", got)
	}
}
