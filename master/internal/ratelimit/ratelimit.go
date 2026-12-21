// Package ratelimit blocks a key (an IP address or an account) after too
// many failed attempts within a time window. It is in-memory, so limits
// reset when the master restarts and are per replica.
package ratelimit

import (
	"sync"
	"time"
)

// maxEntries bounds memory use; expired entries are pruned past this size.
const maxEntries = 10000

type entry struct {
	failures     int
	windowStart  time.Time
	blockedUntil time.Time
}

// Limiter counts failures per key. After Max failures within Window, the key
// is blocked for Window.
type Limiter struct {
	Max    int
	Window time.Duration

	mu      sync.Mutex
	entries map[string]*entry
	now     func() time.Time
}

// New returns a limiter that blocks a key for window after max failures
// within window.
func New(max int, window time.Duration) *Limiter {
	return &Limiter{Max: max, Window: window, entries: map[string]*entry{}, now: time.Now}
}

// Blocked reports whether key is blocked and, if so, for how much longer.
func (l *Limiter) Blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return false, 0
	}
	now := l.now()
	if now.Before(e.blockedUntil) {
		return true, e.blockedUntil.Sub(now)
	}
	return false, 0
}

// Fail records a failed attempt for key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) >= maxEntries {
		l.prune(now)
	}
	e, ok := l.entries[key]
	if !ok || now.Sub(e.windowStart) > l.Window {
		e = &entry{windowStart: now}
		l.entries[key] = e
	}
	e.failures++
	if e.failures >= l.Max {
		e.blockedUntil = now.Add(l.Window)
		// Start counting afresh once the block ends.
		e.failures = 0
		e.windowStart = e.blockedUntil
	}
}

// Reset forgets key, for example after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *Limiter) prune(now time.Time) {
	for k, e := range l.entries {
		if now.After(e.blockedUntil) && now.Sub(e.windowStart) > l.Window {
			delete(l.entries, k)
		}
	}
}
