package statuscopy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sync"
	"time"
)

const (
	// timeout is the time one copy may take
	timeout = 30 * time.Second
	// minOldAfter is the age at which a copy calls itself out of date, or
	// three intervals when that is longer. One lost copy is no news.
	minOldAfter = 5 * time.Minute
	// tellAfter is how long copying must fail before people are told
	tellAfter = 15 * time.Minute
	// lookEvery is how often the copy's public address is looked at while it
	// works
	lookEvery = time.Hour
)

// State is how copying goes, for people who can sign in
type State struct {
	Target          string     `json:"target"`
	URL             string     `json:"url"`
	IntervalSeconds int        `json:"interval_seconds"`
	CopiedAt        *time.Time `json:"copied_at"` // null until the first copy
	Bytes           int        `json:"bytes"`
	// Problem is why the last try failed, and since when they do. Empty when
	// it worked.
	Problem      string     `json:"problem"`
	ProblemSince *time.Time `json:"problem_since"`
	// AddressProblem is why people can't read the copy at URL
	AddressProblem string `json:"address_problem"`
}

// Copier makes a new copy again and again
type Copier struct {
	target   target
	place    string // what the target is called
	url      string
	interval time.Duration
	load     func(context.Context) (Page, error)
	tell     func(problem string, since time.Time)

	copying  sync.Mutex // one copy at a time
	told     bool
	lookedAt time.Time

	mu    sync.Mutex
	state State
}

// New returns a Copier. load reads what the status page shows right now. tell
// is called when copying has failed for a while, and with an empty problem
// when it works again.
func New(cfg Config, load func(context.Context) (Page, error), tell func(problem string, since time.Time)) (*Copier, error) {
	to, place, err := cfg.target()
	if err != nil {
		return nil, err
	}
	return &Copier{
		target: to, place: place, url: cfg.URL, interval: cfg.Interval, load: load, tell: tell,
		state: State{Target: place, URL: cfg.URL, IntervalSeconds: int(cfg.Interval / time.Second)},
	}, nil
}

// Start copies now and then at every interval, until ctx is cancelled
func (c *Copier) Start(ctx context.Context) {
	log.Printf("📄 Copying the status page to %s %s", c.place, every(c.interval))
	go func() {
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()
		for {
			c.Copy(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// State returns how copying goes
func (c *Copier) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// CopyNow makes a copy and looks at its public address, whenever that was
// done last
func (c *Copier) CopyNow(ctx context.Context) State {
	c.copying.Lock()
	c.lookedAt = time.Time{}
	c.copying.Unlock()
	return c.Copy(ctx)
}

// Copy makes a copy
func (c *Copier) Copy(ctx context.Context) State {
	c.copying.Lock()
	defer c.copying.Unlock()

	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	now := time.Now()
	size, err := c.copy(limited, now)
	if ctx.Err() != nil {
		return c.State() // UptimeHub stops, or nobody waits for it any more
	}
	c.note(now, size, err)
	if err == nil && c.url != "" && (now.Sub(c.lookedAt) >= lookEvery || c.State().AddressProblem != "") {
		c.lookedAt = now
		problem := ""
		if err := c.look(limited, now); err != nil {
			problem = err.Error()
		}
		c.noteAddress(problem)
	}
	return c.State()
}

func (c *Copier) oldAfter() time.Duration { return max(minOldAfter, 3*c.interval) }

func (c *Copier) copy(ctx context.Context, now time.Time) (int, error) {
	page, err := c.load(ctx)
	if err != nil {
		// Better an old page than one that is wrong
		return 0, fmt.Errorf("reading the status failed: %w", err)
	}
	page.copiedAt, page.interval, page.oldAfter = now, c.interval, c.oldAfter()
	body, err := page.render()
	if err != nil {
		return 0, err
	}
	return len(body), c.target.put(ctx, body)
}

// note keeps the result, logs what is new about it and tells people when it
// has failed for long
func (c *Copier) note(now time.Time, size int, err error) {
	c.mu.Lock()
	before := c.state
	if err == nil {
		c.state.CopiedAt, c.state.Bytes = &now, size
		c.state.Problem, c.state.ProblemSince = "", nil
	} else {
		c.state.Problem = err.Error()
		if c.state.ProblemSince == nil {
			c.state.ProblemSince = &now
		}
	}
	after := c.state
	c.mu.Unlock()

	switch {
	case err != nil && after.Problem != before.Problem:
		log.Printf("⚠️  Copying the status page failed: %v", err)
	case err == nil && (before.Problem != "" || before.CopiedAt == nil):
		log.Printf("📄 The status page is copied to %s (%d KB)", c.place, (size+1023)/1024)
	}
	switch {
	case err != nil && !c.told && now.Sub(*after.ProblemSince) >= tellAfter:
		c.told = true
		c.tell(after.Problem, *after.ProblemSince)
	case err == nil && c.told:
		c.told = false
		c.tell("", *before.ProblemSince)
	}
}

func (c *Copier) noteAddress(problem string) {
	c.mu.Lock()
	news := problem != c.state.AddressProblem
	c.state.AddressProblem = problem
	c.mu.Unlock()
	if news && problem != "" {
		log.Printf("⚠️  People can't read the copy of the status page: %s", problem)
	} else if news {
		log.Printf("📄 People can read the copy of the status page at %s", c.url)
	}
}

// marker is in every copy, with the time it was made
var marker = regexp.MustCompile(`<meta name="uptimehub-copy" content="([^"]+)">`)

// look opens the copy the way its readers do
func (c *Copier) look(ctx context.Context, now time.Time) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("the address can't be opened: %w", errors.Unwrap(err))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return fmt.Errorf("the address answers %d. Is the bucket open to everybody?", res.StatusCode)
	case res.StatusCode == http.StatusNotFound:
		return errors.New("the address answers 404. Does it need /index.html at the end?")
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("the address answers %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<10)) // it is in the head
	if err != nil {
		return err
	}
	found := marker.FindSubmatch(body)
	if found == nil {
		return errors.New("the address shows another page, not the copy")
	}
	made, err := time.Parse(time.RFC3339, string(found[1]))
	if err != nil {
		return err
	}
	if age := now.Sub(made); age > c.oldAfter() {
		return fmt.Errorf("the address shows a copy that is %s old. Does a cache in front of it keep pages for long?", duration(age))
	}
	return nil
}
