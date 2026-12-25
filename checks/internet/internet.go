// Package internet tells apart "their website is down" and "we have no
// internet". When a check of a public address fails, it looks whether the
// internet is there at all. If it isn't, nobody can say how the service is,
// so the check is neither good nor bad.
package internet

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
)

// Addresses are asked by default: three public name servers of different
// companies, which are all gone at once only when the internet is. They only
// see a connection that opens and closes.
var Addresses = []string{"1.1.1.1:443", "8.8.8.8:443", "9.9.9.9:443", "[2606:4700:4700::1111]:443"}

const (
	probeTimeout  = 3 * time.Second
	lookupTimeout = 2 * time.Second
	// probeAge is how long an answer to "is there internet" is good for
	probeAge = 5 * time.Second
	// watchLost and watchNew are how often it looks by itself, until the
	// internet is back and until it was seen for the first time
	watchLost = 10 * time.Second
	watchNew  = 10 * time.Minute
)

// State is how the connection to the internet is
type State struct {
	// Seen is set once the internet was there. A server that never had any
	// only watches what is around it, and nothing is held back there.
	Seen bool
	// LostSince is when it went away; zero while it is there
	LostSince time.Time
}

// Lost reports whether the internet is gone
func (s State) Lost() bool { return !s.LostSince.IsZero() }

// Guard watches this server's own connection
type Guard struct {
	probe  func(context.Context) bool
	lookup func(context.Context, string) ([]netip.Addr, error)
	now    func() time.Time

	probing sync.Mutex // one probe at a time; the others wait for its answer

	mu       sync.Mutex
	state    State
	probedAt time.Time
	backAt   time.Time
	// blind is set when a public address answered although no probe did:
	// something blocks the probes, so they mean nothing until one works again
	blind bool
}

// New creates a Guard that asks these addresses (host:port). seen tells that
// this server had internet before it was started, so that one that starts
// before its router does isn't fooled.
func New(addresses []string, seen bool) *Guard {
	return &Guard{
		probe: func(ctx context.Context) bool { return anyAnswers(ctx, addresses) },
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		now:   time.Now,
		state: State{Seen: seen},
	}
}

// State returns how the connection is
func (g *Guard) State() State {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state
}

// Watch looks by itself until ctx is cancelled: whether there is internet at
// all, and when it is back
func (g *Guard) Watch(ctx context.Context) {
	for {
		wait := watchLost
		if state := g.State(); !state.Seen || state.Lost() {
			g.look(ctx)
			if state = g.State(); !state.Seen {
				wait = watchNew
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Check wraps a check: a failure that our own connection explains becomes
// unclear
func (g *Guard) Check(check func(context.Context, checker.Target) checker.CheckResult) func(context.Context, checker.Target) checker.CheckResult {
	return func(ctx context.Context, t checker.Target) checker.CheckResult {
		began := g.now()
		result := check(ctx, t)
		host := hostOf(t)
		if host == "" || local(host) {
			return result
		}
		// A name server next door may know the answer without the internet, so
		// one that comes proves nothing
		dns := t.Type == checker.DNS
		if result.IsUp || result.StatusCode != 0 {
			if !dns {
				g.answered(ctx, host, began)
			}
			return result
		}
		if !result.Unclear && g.goneSince(ctx, began) && (dns || g.public(ctx, host)) {
			result.Unclear = true
			result.ErrorMessage = "no internet connection here: " + result.ErrorMessage
		}
		return result
	}
}

// goneSince reports whether the internet is gone, or was when a check began
func (g *Guard) goneSince(ctx context.Context, began time.Time) bool {
	g.look(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state.Lost() || began.Before(g.backAt)
}

// look finds out whether there is internet, unless it was done a moment ago
func (g *Guard) look(ctx context.Context) {
	g.probing.Lock()
	defer g.probing.Unlock()
	g.mu.Lock()
	fresh := !g.probedAt.IsZero() && g.now().Sub(g.probedAt) < probeAge
	g.mu.Unlock()
	if fresh {
		return
	}
	began := g.now()
	there := g.probe(ctx)
	if ctx.Err() != nil {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.probedAt = g.now()
	switch {
	case there:
		g.state.Seen, g.blind = true, false
		g.back()
	case g.state.Seen && !g.blind && !g.state.Lost():
		g.state.LostSince = began
	}
}

// answered notes that a public address answered a check that began then
func (g *Guard) answered(ctx context.Context, host string, began time.Time) {
	g.mu.Lock()
	proof := g.state.Lost() && began.After(g.state.LostSince)
	g.mu.Unlock()
	// A name such as nas.example.com may well lead to the next room
	if !proof || !g.public(ctx, host) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state.Lost() {
		g.blind = true
		g.back()
	}
}

// back ends an outage of the internet; the caller holds mu
func (g *Guard) back() {
	if g.state.Lost() {
		g.state.LostSince, g.backAt = time.Time{}, g.now()
	}
}

// public reports whether a host is out there on the internet. One that can't
// be looked up may be, and most of them are.
func (g *Guard) public(ctx context.Context, host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return !private(ip)
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	ips, err := g.lookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return true
	}
	for _, ip := range ips {
		if !private(ip) {
			return true
		}
	}
	return false
}

func private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// localEndings are names that the internet doesn't have
var localEndings = []string{
	".local", ".localhost", ".internal", ".lan", ".home", ".corp", ".intranet", ".home.arpa", ".svc", ".test",
}

// local reports whether a host is certainly not on the internet, going by
// its name alone
func local(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return private(ip)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !strings.Contains(host, ".") {
		return true // localhost, or a container
	}
	for _, ending := range localEndings {
		if strings.HasSuffix(host, ending) {
			return true
		}
	}
	return false
}

// hostOf returns the host that a target is checked at, or "" when it isn't
// checked over the network
func hostOf(t checker.Target) string {
	switch t.Type {
	case "tcp":
		host, _, err := net.SplitHostPort(t.URL)
		if err != nil {
			return ""
		}
		return host
	case checker.DNS, checker.Ping:
		return t.URL
	case "http", "":
		u, err := url.Parse(t.URL)
		if err != nil {
			return ""
		}
		return u.Hostname()
	default:
		return ""
	}
}

// anyAnswers reports whether one of the addresses takes a connection
func anyAnswers(ctx context.Context, addresses []string) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel() // ends the others as soon as one has answered
	answers := make(chan bool, len(addresses))
	for _, address := range addresses {
		go func() {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			if err == nil {
				_ = conn.Close()
			}
			answers <- err == nil
		}()
	}
	for range addresses {
		if <-answers {
			return true
		}
	}
	return false
}
