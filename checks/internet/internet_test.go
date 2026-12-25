package internet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
)

// world is a server with an internet connection that can be cut
type world struct {
	*Guard
	clock  time.Time
	online bool // the real thing
	probes bool // nothing blocks the probes
	up     map[string]bool
	asked  int
}

func newWorld(seen bool) *world {
	w := &world{clock: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), online: true, probes: true, up: map[string]bool{}}
	w.Guard = New(nil, seen)
	w.now = func() time.Time { return w.clock }
	w.probe = func(context.Context) bool { w.asked++; return w.online && w.probes }
	w.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch {
		case host == "nas.example.com":
			return []netip.Addr{netip.MustParseAddr("192.168.1.5")}, nil
		case !w.online:
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr("203.0.113.7")}, nil
	}
	return w
}

// check checks a website, a second after the last thing that happened
func (w *world) check(url string) string {
	w.clock = w.clock.Add(10 * time.Second)
	r := w.Check(func(_ context.Context, t checker.Target) checker.CheckResult {
		w.clock = w.clock.Add(time.Second)
		if w.up[t.URL] && (w.online || t.URL == "https://nas.example.com") {
			return checker.CheckResult{IsUp: true, StatusCode: 200}
		}
		return checker.CheckResult{ErrorMessage: "connection timed out"}
	})(context.Background(), checker.Target{Type: "http", URL: url})
	switch {
	case r.Unclear:
		return "unclear"
	case r.IsUp:
		return "up"
	}
	return "down"
}

func (w *world) expect(t *testing.T, step, url, want string) {
	t.Helper()
	if got := w.check(url); got != want {
		t.Errorf("%s: %s is %s, want %s", step, url, got, want)
	}
}

const shop, blog, nas, printer = "https://shop.example.com", "https://blog.example.com", "https://nas.example.com", "http://192.168.1.9"

func TestConnectionLost(t *testing.T) {
	w := newWorld(false)
	w.up[shop], w.up[nas], w.up[printer] = true, true, true
	w.expect(t, "all is well", shop, "up")
	w.expect(t, "a site that is down", blog, "down")
	if s := w.State(); !s.Seen || s.Lost() {
		t.Fatalf("state %+v", s)
	}

	w.online = false
	w.expect(t, "no internet", shop, "unclear")
	w.expect(t, "no internet", blog, "unclear")
	w.expect(t, "at home, by name", nas, "up")
	w.up[nas], w.up[printer] = false, false
	w.expect(t, "at home, and really down", nas, "down")
	w.expect(t, "at home, and really down", printer, "down")
	if s := w.State(); !s.Lost() {
		t.Fatalf("state %+v", s)
	}

	w.online = true
	w.expect(t, "back", shop, "up")
	w.expect(t, "back, and still down", blog, "down")
	if s := w.State(); s.Lost() {
		t.Errorf("state %+v", s)
	}
}

// A server without internet from the start watches what is around it. Its
// "public" names are ones of its own network, so nothing is held back.
func TestNeverHadInternet(t *testing.T) {
	w := newWorld(false)
	w.online = false
	w.expect(t, "a closed network", shop, "down")

	// But one that had it before it was restarted knows better
	w = newWorld(true)
	w.online = false
	w.expect(t, "started before the router", shop, "unclear")
}

// Somebody blocks the probes: a site that answers proves that there is
// internet, and outages must not be hidden from then on
func TestProbesBlocked(t *testing.T) {
	w := newWorld(true)
	w.probes = false
	w.up[shop] = true
	w.expect(t, "nothing else to go by", blog, "unclear")
	w.expect(t, "a site that answers", shop, "up")
	for range 3 {
		w.expect(t, "the probes mean nothing now", blog, "down")
	}
	w.probes = true
	w.expect(t, "one gets through", blog, "down")
	w.online = false
	w.expect(t, "so they count again", blog, "unclear")

	// The next room proves nothing
	w = newWorld(true)
	w.online, w.up[nas] = false, true
	w.expect(t, "no internet", blog, "unclear")
	w.expect(t, "at home", nas, "up")
	w.expect(t, "still no internet", blog, "unclear")
}

// A check that began without internet says nothing, even when it ends with it
func TestBackDuringACheck(t *testing.T) {
	w := newWorld(true)
	w.online = false
	w.expect(t, "no internet", shop, "unclear")
	r := w.Check(func(context.Context, checker.Target) checker.CheckResult {
		w.clock = w.clock.Add(10 * time.Second)
		w.online = true
		return checker.CheckResult{ErrorMessage: "connection timed out"}
	})(context.Background(), checker.Target{Type: "tcp", URL: "db.example.com:5432"})
	if !r.Unclear {
		t.Errorf("got %+v", r)
	}
}

// A hundred checks that fail together ask once
func TestOneProbeForAll(t *testing.T) {
	var asked atomic.Int32
	g := New(nil, true)
	g.probe = func(context.Context) bool { asked.Add(1); time.Sleep(20 * time.Millisecond); return false }
	g.lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	check := g.Check(func(context.Context, checker.Target) checker.CheckResult { return checker.CheckResult{} })
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if r := check(context.Background(), checker.Target{URL: shop}); !r.Unclear {
				t.Error("not held back")
			}
		})
	}
	wg.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

func TestWhatIsLocal(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "postgres": true, "nas.local": true, "api.shop.svc.cluster.local": true, "10.1.2.3": true, "fd00::1": true,
		"::ffff:192.168.1.1": true, "db.internal.": true, "example.com": false, "8.8.8.8": false, "local.example.com": false, "2606:4700::1": false,
	} {
		if got := local(host); got != want {
			t.Errorf("local(%s) = %v", host, got)
		}
	}
	for want, target := range map[string]checker.Target{
		"a.example": {Type: "http", URL: "https://a.example:8443/x"}, "::1": {Type: "tcp", URL: "[::1]:80"}, "": {Type: "container", URL: "postgres"},
	} {
		if got := hostOf(target); got != want {
			t.Errorf("hostOf(%+v) = %q, want %q", target, got, want)
		}
	}
}

func TestAnyAnswers(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := l.Addr().String()
	if !anyAnswers(context.Background(), []string{"127.0.0.1:1", open}) {
		t.Error("one answers")
	}
	l.Close()
	if anyAnswers(context.Background(), []string{"127.0.0.1:1", open}) || anyAnswers(context.Background(), nil) {
		t.Error("none answers")
	}
}

func TestWatch(t *testing.T) {
	g := New(nil, false)
	g.probe = func(context.Context) bool { return true }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { g.Watch(ctx); close(done) }()
	for i := 0; i < 100 && !g.State().Seen; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !g.State().Seen {
		t.Error("it doesn't look by itself")
	}
	cancel()
	<-done
}

// Names are looked up at a name server that may be next door
func TestNames(t *testing.T) {
	w := newWorld(true)
	answer := checker.CheckResult{IsUp: true}
	check := func(name string) checker.CheckResult {
		w.clock = w.clock.Add(10 * time.Second)
		return w.Check(func(context.Context, checker.Target) checker.CheckResult { return answer })(t.Context(), checker.Target{Type: checker.DNS, URL: name})
	}
	w.online = false
	w.expect(t, "no internet", shop, "unclear")
	if r := check("example.com"); !r.IsUp || !w.State().Lost() {
		t.Errorf("an answer from next door ended the outage: %+v, %+v", r, w.State())
	}
	answer = checker.CheckResult{ErrorMessage: "DNS lookup failed"}
	if r := check("nas.example.com"); !r.Unclear {
		t.Errorf("without internet: %+v", r)
	}
	if r := check("printer.lan"); r.Unclear {
		t.Errorf("a name at home: %+v", r)
	}
	w.online = true
	if r := check("example.com"); r.Unclear {
		t.Errorf("with internet: %+v", r)
	}
}

// A host that is pinged is out there like any other
func TestPing(t *testing.T) {
	w := newWorld(true)
	w.online = false
	check := func(result checker.CheckResult, host string) checker.CheckResult {
		w.clock = w.clock.Add(10 * time.Second)
		return w.Check(func(context.Context, checker.Target) checker.CheckResult { return result })(context.Background(), checker.Target{Type: checker.Ping, URL: host})
	}
	silent := checker.CheckResult{ErrorMessage: "ping timed out"}
	if r := check(silent, "shop.example.com"); !r.Unclear {
		t.Errorf("without internet: %+v", r)
	}
	if r := check(silent, "192.168.1.1"); r.Unclear {
		t.Errorf("the router: %+v", r)
	}
	refused := checker.CheckResult{Unclear: true, ErrorMessage: checker.PingNotAllowed}
	if r := check(refused, "shop.example.com"); r.ErrorMessage != checker.PingNotAllowed {
		t.Errorf("not allowed to ping: %+v", r)
	}
}
