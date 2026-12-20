package scheduler

import (
	"sync"

	"github.com/stealthy-developer/UptimeHub/agent/internal/checker"
)

// Buffer holds check results until they are sent to the master. When the
// master is unreachable it keeps up to max results and drops the oldest ones
// beyond that.
type Buffer struct {
	mu      sync.Mutex
	items   []checker.CheckResult
	max     int
	dropped int
}

// NewBuffer creates a Buffer that holds at most max results
func NewBuffer(max int) *Buffer {
	if max < 1 {
		max = 1
	}
	return &Buffer{max: max}
}

// Add appends results, dropping the oldest when the buffer is full
func (b *Buffer) Add(results ...checker.CheckResult) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = append(b.items, results...)
	if over := len(b.items) - b.max; over > 0 {
		b.items = append([]checker.CheckResult(nil), b.items[over:]...)
		b.dropped += over
	}
}

// Take removes and returns up to n of the oldest results
func (b *Buffer) Take(n int) []checker.CheckResult {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n > len(b.items) {
		n = len(b.items)
	}
	out := append([]checker.CheckResult(nil), b.items[:n]...)
	b.items = b.items[n:]
	return out
}

// Requeue puts results that could not be sent back at the front, so they
// are sent first next time. Results beyond the capacity are dropped, oldest
// first.
func (b *Buffer) Requeue(results []checker.CheckResult) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = append(append([]checker.CheckResult(nil), results...), b.items...)
	if over := len(b.items) - b.max; over > 0 {
		b.items = b.items[over:]
		b.dropped += over
	}
}

// Len returns the number of buffered results
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.items)
}

// Dropped returns and resets the number of results dropped because the
// buffer was full
func (b *Buffer) Dropped() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.dropped
	b.dropped = 0
	return d
}
