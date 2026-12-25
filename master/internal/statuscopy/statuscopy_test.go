package statuscopy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
)

// The example "PUT Object" of the documentation of Signature Version 4
func TestSignature(t *testing.T) {
	req, err := http.NewRequest("PUT", "https://examplebucket.s3.amazonaws.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Path = "/test$file.text"
	req.URL.RawPath = escapePath(req.URL.Path)
	req.Header.Set("Date", "Fri, 24 May 2013 00:00:00 GMT")
	req.Header.Set("X-Amz-Storage-Class", "REDUCED_REDUNDANCY")
	s := signer{keyID: "AKIAIOSFODNN7EXAMPLE", secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", region: "us-east-1"}
	s.sign(req, []byte("Welcome to Amazon S3."), time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request," +
		"SignedHeaders=date;host;x-amz-content-sha256;x-amz-date;x-amz-storage-class," +
		"Signature=98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestConfig(t *testing.T) {
	for _, tt := range []struct {
		name, want string // want is where the page goes, or a part of the error
		cfg        Config
	}{
		{"Amazon", "s3://status/index.html at s3.eu-central-1.amazonaws.com", Config{To: "s3://status", Region: "eu-central-1", KeyID: "k", SecretKey: "s"}},
		{"another service", "s3://status/index.html at account.example.com", Config{To: "s3://status/", Endpoint: "https://account.example.com/", KeyID: "k", SecretKey: "s"}},
		{"a folder in a bucket", "s3://web/shop/status/index.html at s3.us-east-1.amazonaws.com", Config{To: "s3://web/shop/status", KeyID: "k", SecretKey: "s"}},
		{"a page in a bucket", "s3://web/status.html at s3.us-east-1.amazonaws.com", Config{To: "s3://web/status.html", KeyID: "k", SecretKey: "s"}},
		{"a folder", "/srv/status/index.html", Config{To: "/srv/status"}},
		{"a page in a folder", "/srv/status.html", Config{To: "/srv/status.html"}},
		{"no keys", "needs STATUS_COPY_ACCESS_KEY_ID", Config{To: "s3://status"}},
		{"no bucket", "no valid bucket name", Config{To: "s3:///x", KeyID: "k", SecretKey: "s"}},
		{"keys in the address", "no valid bucket name", Config{To: "s3://key:secret@status", KeyID: "k", SecretKey: "s"}},
		{"no address", "STATUS_COPY_ENDPOINT must start", Config{To: "s3://status", Endpoint: "account.example.com", KeyID: "k", SecretKey: "s"}},
		{"a relative folder", "STATUS_COPY_TO must be", Config{To: "status"}},
		{"too often", "STATUS_COPY_INTERVAL", Config{To: "/srv", Interval: time.Second}},
		{"no web address", "STATUS_COPY_URL", Config{To: "/srv", URL: "status.example.com"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.cfg.Interval == 0 {
				tt.cfg.Interval = time.Minute
			}
			got := ""
			if err := tt.cfg.Validate(); err != nil {
				got = err.Error()
			} else {
				_, got, _ = tt.cfg.target()
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if err := (Config{}).Validate(); err != nil {
		t.Errorf("without settings: %v", err)
	}
}

func TestPutInBucket(t *testing.T) {
	var got *http.Request
	var body []byte
	answer := func(w http.ResponseWriter) {}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		answer(w)
	}))
	defer server.Close()
	to, _, err := Config{To: "s3://my-bucket/our status", Endpoint: server.URL + "/storage", Region: "auto", KeyID: "KEYID", SecretKey: "very-secret"}.target()
	if err != nil {
		t.Fatal(err)
	}
	if err := to.put(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got.Method != "PUT" || got.RequestURI != "/storage/my-bucket/our%20status/index.html" || string(body) != "hello" {
		t.Errorf("%s %s %q", got.Method, got.RequestURI, body)
	}
	if kind, cache := got.Header.Get("Content-Type"), got.Header.Get("Cache-Control"); kind != "text/html; charset=utf-8" || cache != "public, max-age=30" {
		t.Errorf("sent as %q, %q", kind, cache)
	}

	for _, tt := range []struct{ status, answer, want string }{
		{"403", `<?xml version="1.0"?><Error><Code>SignatureDoesNotMatch</Code><Message>x</Message><AWSAccessKeyId>KEYID</AWSAccessKeyId></Error>`,
			"the storage service answered 403 SignatureDoesNotMatch. Check the secret access key."},
		{"507", `<Error><Code>Full</Code><Message>No space left</Message></Error>`, "the storage service answered 507 Full: No space left"},
		{"502", `<html>Bad gateway`, "the storage service answered 502"},
		{"301", ``, "the storage service answered 301"},
	} {
		answer = func(w http.ResponseWriter) {
			w.Header().Set("Location", server.URL+"/elsewhere")
			code := 0
			fmt.Sscan(tt.status, &code)
			w.WriteHeader(code)
			io.WriteString(w, tt.answer)
		}
		if err := to.put(t.Context(), nil); err == nil || err.Error() != tt.want {
			t.Errorf("%s: got %v, want %s", tt.status, err, tt.want)
		}
	}
	server.Close()
	if err := to.put(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "can't be reached") {
		t.Errorf("without a server: %v", err)
	}
}

func TestPutInFolder(t *testing.T) {
	dir := t.TempDir()
	to, _, err := Config{To: dir}.target()
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"first", "second"} {
		if err := to.put(t.Context(), []byte(page)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(got) != page {
			t.Errorf("the page is %q", got)
		}
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("there are %d files", len(files))
	}
	gone, _, _ := Config{To: filepath.Join(dir, "gone")}.target()
	if err := gone.put(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "is not there") {
		t.Errorf("a missing folder: %v", err)
	}
}

func example() Page {
	uptime, ms := 99.948, 1240
	at := time.Date(2026, 12, 22, 13, 45, 0, 0, time.UTC)
	return Page{
		Title: "Shop & <Co>", Description: "How we are doing.", Homepage: "https://shop.example.com", Color: "#14b8a6",
		Services: []Service{
			{Name: "Checkout", Status: "up", Uptime: &uptime, Days: []float64{100, 100, 97, 100, 20}, ResponseMs: &ms},
			{Group: "Data", Name: "<script>alert(1)</script>", Status: "down"},
			{Group: "Services", Name: "Search", Status: "unknown"},
		},
		Open:        []Incident{{Title: "Data is slow", Severity: "major", StartedAt: at, Updates: []Update{{Message: "We are looking", At: at}}}},
		Past:        []Incident{{Title: "It was slow", StartedAt: at, ResolvedAt: &at}, {Title: "Search & more is experiencing issues", StartedAt: at, ResolvedAt: &at}},
		Maintenance: []Maintenance{{Title: "New disks", Start: at, End: at.Add(time.Hour)}},
		copiedAt:    at, interval: time.Minute, oldAfter: 5 * time.Minute,
	}
}

func TestPage(t *testing.T) {
	body, err := example().render()
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	for _, want := range []string{
		"<title>Shop &amp; &lt;Co&gt; — Status</title>",
		`<html lang="en" dir="ltr">`,
		"<span data-t=outage>Service Outage Detected</span>",
		`data-copied="2026-12-22T13:45:00Z" data-old-after="300"`,
		"&lt;script&gt;alert(1)&lt;/script&gt;",
		"<span data-t=uptime><bdi data-v=percent>99.95%</bdi> uptime</span>",
		">1.2 s<",
		"<span data-t=noData>No data yet</span>",
		`background:#14b8a6;color:#000000`,
		`href="https://shop.example.com"`,
		"We are looking", "It was slow", "New disks",
		`<time datetime="2026-12-22T14:45:00Z">Dec 22, 2026, 14:45 UTC</time>`,
		"<span data-t=autoDown><bdi data-v=name>Search &amp; more</bdi> is experiencing issues</span>",
		`"ur":{`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, "ZgotmplZ") {
		t.Error("the template refused a value")
	}
	if n := strings.Count(page, "<h3><span data-t=services>Services</span></h3>"); n != 1 {
		t.Errorf("%d headings for services without a group", n)
	}
	// It works wherever it is, and tells nobody else who reads it
	if found := regexp.MustCompile(`(?:src|href)="[^d][^"]*"`).FindAllString(page, -1); len(found) != 1 {
		t.Errorf("the page refers to %v", found)
	}
	// Browsers run the script only when it is exactly the one in the policy
	script := page[strings.LastIndex(page, "<script>")+len("<script>") : strings.LastIndex(page, "</script>")]
	policy := strings.NewReplacer("&#43;", "+", "&#39;", "'").Replace(page[:strings.Index(page, "<title>")])
	if !strings.Contains(policy, "script-src '"+scriptHash(script)+"'") {
		t.Error("the policy forbids the page's own script")
	}
	if !marker.Match(body[:8<<10]) {
		t.Error("the copy's mark isn't at its start")
	}
}

// With one language for everybody, the page needs no script to be in it
func TestPageInOneLanguage(t *testing.T) {
	p := example()
	p.Language = "ur"
	body, err := p.render()
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	urdu := languages.For("ur")
	for _, want := range []string{
		`<html lang="ur" dir="rtl">`, urdu["outage"], urdu["copyAbout"], "<title>Shop &amp; &lt;Co&gt; — " + urdu["status"] + "</title>",
		urdu.Fill("autoDown", "name", "<bdi>Search &amp; more</bdi>"), "<bdi>We are looking</bdi>", "2026-12-22 14:45 UTC",
		urdu.Fill("uptimeDays", "days", "5", "good", "3"),
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, english := range []string{"Outage", "Incident", "uptime</", "Powered by", "data-t=", "data-label", `"de"`} {
		if strings.Contains(page[strings.Index(page, "<body>"):strings.LastIndex(page, "<script>")], english) {
			t.Errorf("the page still has %q", english)
		}
	}
	var texts map[string]map[string]string
	if err := json.Unmarshal([]byte(scriptTexts("ur")), &texts); err != nil || len(texts) != 1 || texts["ur"]["copyJustNow"] == "" {
		t.Errorf("for the script: %v, %v", texts, err)
	}
}

// The script finds every text that the page has, in every language
func TestTextsForTheScript(t *testing.T) {
	p := example()
	p.Services = append(p.Services, Service{Name: "Slow", Status: "degraded", Days: []float64{97}})
	for _, status := range []string{"minor", "critical", "major"} {
		p.Open = append(p.Open, Incident{Title: "Backup did not run as planned", Description: "Automated incident: Backup is late or has failed", Severity: status})
	}
	body, err := p.render()
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]map[string]string
	if err := json.Unmarshal([]byte(scriptTexts("")), &texts); err != nil || len(texts) != len(languages.All()) {
		t.Fatalf("%d languages, %v", len(texts), err)
	}
	used := regexp.MustCompile(`data-(?:t|label)=(\w+)`).FindAllStringSubmatch(string(body), -1)
	if len(used) < 30 {
		t.Errorf("the page has %d texts", len(used))
	}
	for code, own := range texts {
		for _, key := range used {
			if own[key[1]] == "" {
				t.Errorf("%s has no %s", code, key[1])
			}
		}
		for _, key := range pageTexts {
			if own[key] == "" {
				t.Errorf("%s has no %s", code, key)
			}
		}
	}
}

func TestLogo(t *testing.T) {
	p := example()
	p.Logo, p.LogoType = []byte("<svg/>"), "image/svg+xml"
	body, err := p.render()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte(`<img src="data:image/svg&#43;xml;base64,PHN2Zy8&#43;"`)) {
		t.Error("the logo isn't in the page")
	}
}

func TestSummary(t *testing.T) {
	for _, tt := range []struct{ statuses, want string }{
		// The same as in frontend/tests/site.test.mjs
		{"", "empty"},
		{"up", "operational"},
		{"up unknown", "operational"},
		{"unknown", "unknown"},
		{"up degraded", "degraded"},
		{"degraded down up", "outage"},
	} {
		var p Page
		for _, status := range strings.Fields(tt.statuses) {
			p.Services = append(p.Services, Service{Status: status})
		}
		if _, got := p.summary(); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.statuses, got, tt.want)
		}
		// An open incident is news unless the services already look bad
		p.Open = []Incident{{Title: "Slow"}}
		want := "incident"
		if strings.Contains(tt.statuses, "d") { // degraded, down
			want = tt.want
		}
		if _, got := p.summary(); got != want {
			t.Errorf("%q with an open incident: %q, want %q", tt.statuses, got, want)
		}
	}
}

func TestBars(t *testing.T) {
	got := string(newWords("en").Bars([]float64{100, 99, 97, 100, 20}))
	want := `<svg class="bars" viewBox="0 0 449 32" preserveAspectRatio="none" role="img" aria-label="Uptime of the last 5 days: 3 of them at 99% or more">` +
		`<path class="up" d="M425 16h9M440 16h4"/><path class="degraded" d="M435 16h4"/><path class="down" d="M445 16h4"/></svg>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if open := string(newWords("").Bars([]float64{100, 97})); !strings.Contains(open, `at 99% or more" data-label=uptimeDays data-days=2 data-good=1>`) {
		t.Errorf("for every language: %s", open)
	}
	if newWords("en").Bars(nil) != "" {
		t.Error("bars without data")
	}
	if got := newWords("en").Bars(make([]float64, 200)); !strings.Contains(string(got), `d="M0 16h449"`) {
		t.Errorf("more than 90 days: %s", got)
	}
}

// 100 services with 90 days each, in every language, are still a small page
func TestSize(t *testing.T) {
	p, uptime := example(), 99.9
	p.Services = nil
	for i := range 100 {
		days := make([]float64, 90)
		for d := range days {
			days[d] = 100
		}
		days[i%90] = 98
		p.Services = append(p.Services, Service{Name: fmt.Sprintf("Service %d", i), Status: "up", Uptime: &uptime, Days: days})
	}
	body, err := p.render()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes", len(body))
	if len(body) > 90_000 {
		t.Errorf("the page has %d bytes", len(body))
	}
}

type fakeTarget struct {
	err  error
	page []byte
}

func (f *fakeTarget) put(_ context.Context, page []byte) error {
	if f.err == nil {
		f.page = page
	}
	return f.err
}

func TestCopier(t *testing.T) {
	to, loadErr := &fakeTarget{}, error(nil)
	c, err := New(Config{To: t.TempDir(), Interval: time.Minute},
		func(context.Context) (Page, error) { return example(), loadErr }, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.target = to
	if s := c.Copy(t.Context()); s.CopiedAt == nil || s.Problem != "" || s.Bytes != len(to.page) || s.Bytes == 0 {
		t.Fatalf("after a copy: %+v", s)
	}
	// A page that can't be made leaves the last one alone
	last, copied := to.page, *c.State().CopiedAt
	loadErr = errors.New("the database is away")
	s := c.Copy(t.Context())
	if !bytes.Equal(to.page, last) || !strings.Contains(s.Problem, "the database is away") || s.ProblemSince == nil || !s.CopiedAt.Equal(copied) {
		t.Errorf("without a database: %+v", s)
	}
	// Stopping is not a problem
	loadErr = nil
	c.Copy(t.Context())
	stopped, stop := context.WithCancel(t.Context())
	stop()
	to.err = stopped.Err()
	if s := c.Copy(stopped); s.Problem != "" {
		t.Errorf("while UptimeHub stops: %+v", s)
	}
}

func TestTellsAboutTrouble(t *testing.T) {
	var told []string
	c := &Copier{target: &fakeTarget{}, tell: func(problem string, since time.Time) {
		told = append(told, problem+since.Format(" 15:04"))
	}}
	start := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	broken := errors.New("broken")
	for _, step := range []struct {
		minute int
		err    error
		want   int // messages so far
	}{{0, nil, 0}, {1, broken, 0}, {5, nil, 0}, {6, broken, 0}, {20, broken, 0}, {21, broken, 1}, {22, broken, 1}, {23, nil, 2}, {24, nil, 2}} {
		c.note(start.Add(time.Duration(step.minute)*time.Minute), 1, step.err)
		if len(told) != step.want {
			t.Errorf("minute %d: told %v", step.minute, told)
		}
	}
	if len(told) == 2 && (told[0] != "broken 10:06" || told[1] != " 10:06") {
		t.Errorf("told %q", told)
	}
}

func TestLooksAtTheAddress(t *testing.T) {
	status, page := http.StatusOK, ""
	looks := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		looks++
		w.WriteHeader(status)
		io.WriteString(w, page)
	}))
	defer server.Close()
	c, err := New(Config{To: t.TempDir(), URL: server.URL, Interval: time.Minute},
		func(context.Context) (Page, error) { return example(), nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	copyMade := func(ago time.Duration) string {
		return `<meta name="uptimehub-copy" content="` + time.Now().Add(-ago).UTC().Format(time.RFC3339) + `">`
	}
	for _, tt := range []struct {
		status     int
		page, want string
	}{
		{403, "", "open to everybody"},
		{404, "", "/index.html"},
		{500, "", "answers 500"},
		{200, "Welcome to nginx", "another page"},
		{200, copyMade(3 * time.Hour), "180 minutes old"},
		{200, copyMade(time.Minute), ""},
	} {
		status, page = tt.status, tt.page
		got := c.Copy(t.Context()).AddressProblem
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%d %q: %q, want %q", tt.status, tt.page, got, tt.want)
		}
	}
	// While it works, looking now and then is enough
	before := looks
	c.Copy(t.Context())
	if looks != before {
		t.Error("looked again right away")
	}
	c.CopyNow(t.Context())
	if looks != before+1 {
		t.Error("didn't look when asked to")
	}
	server.Close()
	if s := c.CopyNow(t.Context()); !strings.Contains(s.AddressProblem, "can't be opened") || s.Problem != "" {
		t.Errorf("a dead address: %+v", s)
	}
}
