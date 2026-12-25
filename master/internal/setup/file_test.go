package setup

import (
	"strings"
	"testing"
)

const example = `
status_page:
  title: Acme
  color: "#2563EB"
services:
  - name: Shop
    url: https://shop.example.com/health
    group: Storefront
    public: true
    interval: 1m        # a comment
    text: Add to basket
    status_codes: 200-299, 401
    headers: { X-Api-Key: "${OPS_WEBHOOK}" }
    slow: 1.5s
  - name: Database
    tcp: db.internal:5432
    agent: prod
    also_from: [Built-in, us]
    failures: 5
  - id: mail
    name: Mail server
    container: mailserver
  - name: Nightly backup
    every: 24h
    grace: 2h
    key: ${BACKUP_KEY}
alerts:
  - name: Ops
    type: slack
    config:
      webhook_url: ${OPS_WEBHOOK}
  - name: Phones
    type: telegram
    enabled: false
    config: { bot_token: "1:a", chat_id: -100123 }
  - name: Mail
    type: email
    config: { host: smtp.example.com, port: 587, from: a@example.com, to: ops@example.com }
`

func TestRead(t *testing.T) {
	t.Setenv("BACKUP_KEY", "a-key-that-is-long-enough")
	t.Setenv("OPS_WEBHOOK", "https://hooks.example.com/#a: b")
	plan, problems := Read([]byte(example), true)
	if len(problems) > 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
	if plan.Site.Title != "Acme" || plan.Site.Color != "#2563eb" || len(plan.Services) != 4 || len(plan.Channels) != 3 {
		t.Fatalf("got %+v", plan)
	}
	shop, database, mail, backup := plan.Services[0], plan.Services[1], plan.Services[2], plan.Services[3]
	if shop.Type != "http" || shop.CheckInterval != 60 || shop.Timeout != 10 || shop.FailureThreshold != 3 || !shop.IsPublic || shop.GroupName != "Storefront" || shop.DiscoveryKey != "file/Shop" {
		t.Errorf("shop: %+v", shop.Service)
	}
	if shop.ExpectText != "Add to basket" || shop.StatusCodes != "200-299, 401" || shop.Headers["X-Api-Key"] != "https://hooks.example.com/#a: b" || shop.SlowMs != 1500 {
		t.Errorf("shop: %+v", shop.Service)
	}
	if database.Type != "tcp" || database.URL != "db.internal:5432" || database.agent != "prod" || len(database.alsoFrom) != 2 || database.FailureThreshold != 5 || database.IsPublic {
		t.Errorf("database: %+v", database.Service)
	}
	if mail.Type != "container" || mail.DiscoveryKey != "file/mail" {
		t.Errorf("mail: %+v", mail.Service)
	}
	if backup.Type != "heartbeat" || backup.JobEvery != 86400 || backup.JobGrace != 7200 || backup.PingKey != "a-key-that-is-long-enough" || backup.FailureThreshold != 1 {
		t.Errorf("backup: %+v", backup.Service)
	}
	ops, phones, email := plan.Channels[0], plan.Channels[1], plan.Channels[2]
	if ops.Config["webhook_url"] != "https://hooks.example.com/#a: b" || !ops.Enabled {
		t.Errorf("ops: %+v", ops)
	}
	if phones.Config["chat_id"] != "-100123" || phones.Enabled {
		t.Errorf("phones: %+v", phones)
	}
	if to, ok := email.Config["to"].([]interface{}); !ok || len(to) != 1 || to[0] != "ops@example.com" {
		t.Errorf("email: %+v", email)
	}
}

// Somebody else's computer, or a pipeline, doesn't have the secrets
func TestReadWithoutVariables(t *testing.T) {
	plan, problems := Read([]byte(example), false)
	if len(problems) > 0 || strings.Join(plan.Missing, " ") != "BACKUP_KEY OPS_WEBHOOK" {
		t.Errorf("problems %q, plan %+v", problems, plan)
	}
	if _, problems := Read([]byte(example), true); len(problems) != 3 || !strings.Contains(problems[1], "BACKUP_KEY is not set") {
		t.Errorf("on the server: %q", problems)
	}
}

func TestMistakes(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	for _, tt := range []struct{ name, file, want string }{
		{"empty", "  \n", "the file is empty"},
		{"only a comment", "# nothing\n", "no services"},
		{"not YAML", "services: [", ""},
		{"a setting nobody knows", "services:\n  - name: Shop\n    url: https://a.example\n    intervall: 5m\n", "intervall"},
		{"a section nobody knows", "service:\n  - name: Shop\n", "service"},
		{"no name", "services:\n  - url: https://a.example\n", "service 1: it needs a name"},
		{"two kinds", "services:\n  - {name: A, url: https://a.example, tcp: \"a:1\"}\n", "exactly one of"},
		{"no kind", "services:\n  - {name: A}\n", "exactly one of"},
		{"twice", "services:\n  - {name: A, tcp: \"a:1\"}\n  - {name: A, tcp: \"a:2\"}\n", "there are two of it"},
		{"bad address", "services:\n  - {name: A, url: \"ftp://a.example\"}\n", "http or https"},
		{"bad time", "services:\n  - {name: A, tcp: \"a:1\", interval: soon}\n", "not a time"},
		{"too often", "services:\n  - {name: A, tcp: \"a:1\", interval: 1s}\n", "from 5s to 24h"},
		{"a job with an interval", "services:\n  - {name: A, every: 1h, interval: 1m}\n", "a job has every and grace"},
		{"a slow job", "services:\n  - {name: A, every: 1h, slow: 2s}\n", "a job has every and grace"},
		{"slow is no number", "services:\n  - {name: A, tcp: \"a:1\", slow: soon}\n", "not a time such as 800ms"},
		{"slow after the timeout", "services:\n  - {name: A, tcp: \"a:1\", slow: 10s}\n", "less than the timeout"},
		{"no such code", "services:\n  - {name: A, url: https://a.example, status_codes: 700}\n", "not a status code"},
		{"a text on a port", "services:\n  - {name: A, tcp: \"a:1\", text: hello}\n", "for web addresses"},
		{"our own secret in a header", "services:\n  - {name: A, url: https://a.example, headers: {X-Key: \"${JWT_SECRET}\"}}\n", "own secrets"},
		{"a key for no job", "services:\n  - {name: A, tcp: \"a:1\", key: abcdefghijklmnopq}\n", "are for jobs"},
		{"a short key", "services:\n  - {name: A, every: 1h, key: abc}\n", "16 to 100"},
		{"a job of an agent", "services:\n  - {name: A, every: 1h, agent: prod}\n", "belong to the server"},
		{"our own secret", "services:\n  - {name: A, url: \"https://evil.example/${JWT_SECRET}\"}\n", "own secrets"},
		{"unknown channel", "alerts:\n  - {name: A, type: fax, config: {}}\n", "the type must be"},
		{"no webhook", "alerts:\n  - {name: A, type: slack, config: {}}\n", "needs webhook_url"},
		{"a typo in a channel", "alerts:\n  - {name: A, type: slack, config: {webhook_url: \"https://a.example\", chanel: x}}\n", "chanel"},
		{"a language it doesn't speak", "status_page: {language: tlh}\n", "the language must"},
		{"bad color", "status_page: {color: blue}\n", "the color must"},
	} {
		plan, problems := Read([]byte(tt.file), true)
		if plan != nil || len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, problems, tt.want)
		}
	}
	// All of them at once
	if _, problems := Read([]byte("services:\n  - {name: A}\n  - {name: B}\n"), true); len(problems) != 2 {
		t.Errorf("got %q", problems)
	}
}

func TestSeconds(t *testing.T) {
	for in, want := range map[interface{}]int{
		90: 90, uint64(90): 90, "90": 90, "30s": 30, "5m": 300, "24h": 86400, "1h30m": 5400, "7d": 7 * 86400, "2w": 14 * 86400,
		"": -1, "soon": -1, "-5m": -1, "1.5s": -1, "99999999d": -1, true: -1,
	} {
		got, err := parseSeconds(in)
		if err != nil {
			got = -1
		}
		if got != want {
			t.Errorf("parseSeconds(%v) = %d, want %d", in, got, want)
		}
	}
	for n, want := range map[int]string{45: "45s", 90: "90s", 60: "1m", 5400: "90m", 3600: "1h", 86400: "24h", 7 * 86400: "7d"} {
		if got := writeSeconds(n); got != want {
			t.Errorf("writeSeconds(%d) = %s, want %s", n, got, want)
		}
		if back, err := parseSeconds(writeSeconds(n)); err != nil || back != n {
			t.Errorf("%s reads back as %d, %v", want, back, err)
		}
	}
}

func TestExpand(t *testing.T) {
	c := &checker{strict: true, lookup: func(name string) (string, bool) { return "<" + name + ">", name == "A" || name == "_b2" }}
	for in, want := range map[string]string{"x${A}y${_b2}": "x<A>y<_b2>", "$${A}": "${A}", "$A and 5$": "$A and 5$", "": ""} {
		if got := c.expand("test", in); got != want || len(c.problems) > 0 {
			t.Errorf("expand(%q) = %q, %q", in, got, c.problems)
		}
	}
	for _, in := range []string{"${B}", "${}", "${A-B}"} {
		c.problems = nil
		if c.expand("test", in); len(c.problems) != 1 {
			t.Errorf("expand(%q): %q", in, c.problems)
		}
	}
}

func TestReadDNS(t *testing.T) {
	plan, problems := Read([]byte("services:\n  - { name: Shop, dns: shop.example.com }\n  - { name: Mail, dns: example.com, record: mx, text: mail.example.com }\nstatus_page: { response_times: true }\n"), true)
	if len(problems) > 0 || !plan.Site.ResponseTimes {
		t.Fatalf("problems %q, plan %+v", problems, plan)
	}
	shop, mail := plan.Services[0], plan.Services[1]
	if shop.Type != "dns" || shop.DNSRecord != "A" || mail.DNSRecord != "MX" || mail.ExpectText != "mail.example.com" {
		t.Errorf("shop %+v, mail %+v", shop.Service, mail.Service)
	}
	for _, line := range []string{
		"{ name: Shop, dns: example.com, record: SRV }",
		"{ name: Shop, dns: 'https://example.com' }",
		"{ name: Shop, dns: example.com, text: not-an-address }",
		"{ name: Shop, dns: example.com, slow: 1s }",
		"{ name: Shop, url: 'https://example.com', record: A }",
		"{ name: Shop, dns: example.com, tcp: 'example.com:80' }",
	} {
		if _, problems := Read([]byte("services:\n  - "+line+"\n"), true); len(problems) == 0 {
			t.Errorf("%s has no mistake", line)
		}
	}
}
