// Package scheduler runs each service's health check on its own interval and
// collects the results for the reporter.
package scheduler

import (
	"context"
	"sync"
	"time"

	"github.com/stealthy-developer/UptimeHub/agent/internal/checker"
)

// CheckFunc runs one health check for a target
type CheckFunc func(ctx context.Context, t checker.Target) checker.CheckResult

// Options configure a Scheduler
type Options struct {
	// DefaultInterval is used for targets without their own interval
	DefaultInterval time.Duration
	// MinInterval is the shortest interval allowed for any target
	MinInterval time.Duration
	// RecheckInterval is how soon a failing service is checked again, so the
	// master's failure threshold is reached quickly. It never exceeds the
	// service's own interval.
	RecheckInterval time.Duration
	// MaxConcurrent limits how many checks run at the same time
	MaxConcurrent int
	// Tick is how often the scheduler looks for due checks
	Tick time.Duration
}

func (o *Options) setDefaults() {
	if o.DefaultInterval <= 0 {
		o.DefaultInterval = 30 * time.Second
	}
	if o.MinInterval <= 0 {
		o.MinInterval = 5 * time.Second
	}
	if o.RecheckInterval <= 0 {
		o.RecheckInterval = 10 * time.Second
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 50
	}
	if o.Tick <= 0 {
		o.Tick = time.Second
	}
}

type entry struct {
	target   checker.Target
	interval time.Duration
	next     time.Time
	running  bool
}

// Scheduler checks every target on its own interval and appends the results
// to a Buffer
type Scheduler struct {
	opts    Options
	check   CheckFunc
	results *Buffer
	sem     chan struct{}

	mu      sync.Mutex
	entries map[string]*entry
	now     func() time.Time
}

// New creates a Scheduler that runs check and stores results in results
func New(check CheckFunc, results *Buffer, opts Options) *Scheduler {
	opts.setDefaults()
	return &Scheduler{
		opts:    opts,
		check:   check,
		results: results,
		sem:     make(chan struct{}, opts.MaxConcurrent),
		entries: make(map[string]*entry),
		now:     time.Now,
	}
}

// SetTargets replaces the set of monitored targets. New targets are checked
// right away; existing targets keep their schedule, and removed targets stop
// being checked.
func (s *Scheduler) SetTargets(targets []checker.Target) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	seen := make(map[string]bool, len(targets))
	for _, t := range targets {
		seen[t.ServiceID] = true
		interval := s.intervalFor(t)

		e, ok := s.entries[t.ServiceID]
		if !ok {
			s.entries[t.ServiceID] = &entry{target: t, interval: interval, next: now}
			continue
		}
		e.target = t
		if interval < e.interval && e.next.After(now.Add(interval)) {
			e.next = now.Add(interval)
		}
		e.interval = interval
	}

	for id := range s.entries {
		if !seen[id] {
			delete(s.entries, id)
		}
	}
}

// Len returns the number of scheduled targets
func (s *Scheduler) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func (s *Scheduler) intervalFor(t checker.Target) time.Duration {
	interval := t.Interval
	if interval <= 0 {
		interval = s.opts.DefaultInterval
	}
	if interval < s.opts.MinInterval {
		interval = s.opts.MinInterval
	}
	return interval
}

// Run starts due checks every tick until ctx is cancelled, then waits for
// running checks to finish
func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()

	ticker := time.NewTicker(s.opts.Tick)
	defer ticker.Stop()

	for {
		s.startDue(ctx, &wg)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// startDue launches every check whose time has come
func (s *Scheduler) startDue(ctx context.Context, wg *sync.WaitGroup) {
	s.mu.Lock()
	now := s.now()
	var due []*entry
	for _, e := range s.entries {
		if !e.running && !e.next.After(now) {
			e.running = true
			due = append(due, e)
		}
	}
	s.mu.Unlock()

	for _, e := range due {
		select {
		case s.sem <- struct{}{}:
		case <-ctx.Done():
			s.mu.Lock()
			e.running = false
			s.mu.Unlock()
			continue
		}

		s.mu.Lock()
		target := e.target
		s.mu.Unlock()

		wg.Add(1)
		go func(e *entry, target checker.Target) {
			defer wg.Done()
			defer func() { <-s.sem }()

			result := s.check(ctx, target)
			if ctx.Err() != nil {
				return // shutting down; don't record a cancelled check
			}
			s.finish(e, target.ServiceID, result)
		}(e, target)
	}
}

// finish records a result and schedules the target's next check
func (s *Scheduler) finish(e *entry, serviceID string, result checker.CheckResult) {
	s.mu.Lock()
	current, ok := s.entries[serviceID]
	stillScheduled := ok && current == e
	if stillScheduled {
		e.running = false
		e.next = s.now().Add(s.nextDelay(e.interval, result.IsUp))
	}
	s.mu.Unlock()

	// Results for targets removed while their check ran are dropped
	if stillScheduled {
		s.results.Add(result)
	}
}

// nextDelay returns how long to wait before the next check: the service's
// interval, or the shorter recheck interval while it is failing
func (s *Scheduler) nextDelay(interval time.Duration, up bool) time.Duration {
	if up || s.opts.RecheckInterval >= interval {
		return interval
	}
	return s.opts.RecheckInterval
}
