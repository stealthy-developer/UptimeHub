// Package setup reads services, alert channels and the look of the status page
// from one YAML file (CONFIG_FILE), so that a team can keep them in Git.
//
// The file wins: what is in it can't be changed in the admin, and what is
// taken out of it goes away. Everything else stays in the admin as before. A
// file with a mistake changes nothing at all.
package setup

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	yaml "github.com/goccy/go-yaml"

	checks "github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// File is what the YAML file holds. An empty section is left to the admin.
type File struct {
	StatusPage *StatusPage `yaml:"status_page,omitempty"`
	Services   []Service   `yaml:"services,omitempty"`
	Alerts     []Alert     `yaml:"alerts,omitempty"`
}

// StatusPage is how the status page looks. The logo is uploaded in the admin.
type StatusPage struct {
	Title       string `yaml:"title,omitempty"`
	Description string `yaml:"description,omitempty"`
	Homepage    string `yaml:"homepage,omitempty"`
	Color       string `yaml:"color,omitempty"`

	ResponseTimes bool   `yaml:"response_times,omitempty"` // show visitors how fast services answer
	Language      string `yaml:"language,omitempty"`       // empty: the one of each visitor
}

// Service is one thing to watch. Exactly one of URL, TCP, DNS, Ping, Container and
// Every says what it is. Times are such as 30s, 5m, 24h or 7d, or a number of
// seconds.
type Service struct {
	// ID recognizes the service when its name changes; the name does without
	ID   string `yaml:"id,omitempty"`
	Name string `yaml:"name"`

	URL       string      `yaml:"url,omitempty"`
	TCP       string      `yaml:"tcp,omitempty"`       // host:port
	DNS       string      `yaml:"dns,omitempty"`       // a name whose record is looked up
	Ping      string      `yaml:"ping,omitempty"`      // a host that must answer pings
	Container string      `yaml:"container,omitempty"` // name of a Docker container
	Every     interface{} `yaml:"every,omitempty"`     // a job that reports itself this often

	Group  string `yaml:"group,omitempty"`
	Public bool   `yaml:"public,omitempty"`
	Agent  string `yaml:"agent,omitempty"` // name or ID; the server itself without one
	// AlsoFrom are more agents that check it; Built-in is the server itself
	AlsoFrom []string `yaml:"also_from,omitempty"`

	Interval interface{} `yaml:"interval,omitempty"`
	Timeout  interface{} `yaml:"timeout,omitempty"`
	Retries  *int        `yaml:"retries,omitempty"`
	Failures *int        `yaml:"failures,omitempty"` // in a row, until it is down

	Record      string            `yaml:"record,omitempty"`       // for dns: A, AAAA, CNAME, MX, NS or TXT
	Text        string            `yaml:"text,omitempty"`         // the page must have, or the record must say
	StatusCodes interface{}       `yaml:"status_codes,omitempty"` // that count as up, such as 200-299, 401
	Headers     map[string]string `yaml:"headers,omitempty"`      // to send
	Slow        string            `yaml:"slow,omitempty"`         // answers that take longer, such as 800ms or 2s

	Grace interface{} `yaml:"grace,omitempty"` // how late a job may be
	Key   string      `yaml:"key,omitempty"`   // the secret part of a job's address
}

// Alert is one alert channel. Config is the same as in the API.
type Alert struct {
	Name    string                 `yaml:"name"`
	Type    string                 `yaml:"type"`
	Enabled *bool                  `yaml:"enabled,omitempty"`
	Config  map[string]interface{} `yaml:"config"`

	// What it hears about: services in these groups, and these services by
	// their name or ID. Everything without any.
	OnlyGroups   []string `yaml:"only_groups,omitempty"`
	OnlyServices []string `yaml:"only_services,omitempty"`
}

// Plan is a file that has been checked, ready to be applied
type Plan struct {
	Site     *models.Site
	Services []plannedService
	Channels []plannedChannel
	// Missing are environment variables that the file asks for and that are
	// not set
	Missing []string
}

type plannedChannel struct {
	models.NotificationChannel
	services []string // names or IDs of the only ones it hears about
}

type plannedService struct {
	models.Service
	agent    string // name or ID, empty for the built-in one
	alsoFrom []string
}

// Read reads and checks a file. All mistakes come back at once. Without
// strict, variables that are not set are no mistake: that is for checking a
// file somewhere else than on the server.
func Read(data []byte, strict bool) (*Plan, []string) {
	if strings.TrimSpace(string(data)) == "" {
		// An empty file is more likely an accident than a wish
		return nil, []string{"the file is empty"}
	}
	var file File
	if err := yaml.UnmarshalWithOptions(data, &file, yaml.Strict()); err != nil {
		return nil, []string{strings.TrimSpace(yaml.FormatError(err, false, true))}
	}
	c := &checker{lookup: os.LookupEnv, strict: strict}
	plan := c.check(file)
	if len(c.problems) > 0 {
		return nil, c.problems
	}
	return plan, nil
}

// checker turns a File into a Plan and collects what is wrong with it
type checker struct {
	lookup   func(string) (string, bool)
	strict   bool
	missing  []string
	problems []string
}

func (c *checker) problem(where, format string, args ...interface{}) {
	c.problems = append(c.problems, where+": "+fmt.Sprintf(format, args...))
}

func (c *checker) check(file File) *Plan {
	plan := &Plan{}
	if p := file.StatusPage; p != nil {
		site := models.Site{ID: models.SiteID,
			Title:       strings.TrimSpace(c.expand("status_page", p.Title)),
			Description: strings.TrimSpace(c.expand("status_page", p.Description)),
			Homepage:    strings.TrimSpace(c.expand("status_page", p.Homepage)),
			Color:       strings.ToLower(strings.TrimSpace(p.Color)),

			ResponseTimes: p.ResponseTimes,
			Language:      strings.ToLower(strings.TrimSpace(p.Language)),
		}
		if err := services.ValidateSite(site); err != nil && !open(site.Homepage) {
			c.problem("status_page", "%v", err)
		}
		plan.Site = &site
	}

	seen := map[string]bool{}
	keys := map[string]bool{}
	for i, s := range file.Services {
		where := fmt.Sprintf("service %d", i+1)
		if s.Name != "" {
			where = fmt.Sprintf("service %q", s.Name)
		}
		svc := c.service(where, s)
		if seen[svc.DiscoveryKey] {
			c.problem(where, "there are two of it; give one another name, or an id")
		}
		seen[svc.DiscoveryKey] = true
		if svc.PingKey != "" && keys[svc.PingKey] {
			c.problem(where, "another job has the same key")
		}
		keys[svc.PingKey] = true
		plan.Services = append(plan.Services, plannedService{Service: svc, agent: strings.TrimSpace(s.Agent), alsoFrom: s.AlsoFrom})
	}

	names := map[string]bool{}
	for i, a := range file.Alerts {
		where := fmt.Sprintf("alert %d", i+1)
		if a.Name != "" {
			where = fmt.Sprintf("alert %q", a.Name)
		}
		if names[a.Name] {
			c.problem(where, "there are two of it")
		}
		names[a.Name] = true
		plan.Channels = append(plan.Channels, c.alert(where, a))
	}
	if plan.Site == nil && len(plan.Services) == 0 && len(plan.Channels) == 0 {
		c.problems = append(c.problems, "the file has no services, no alerts and no status_page")
	}
	slices.Sort(c.missing)
	plan.Missing = slices.Compact(c.missing)
	return plan
}

const keyPrefix = "file/"

func (c *checker) service(where string, s Service) models.Service {
	svc := models.Service{
		Name: strings.TrimSpace(s.Name), GroupName: strings.TrimSpace(s.Group), IsPublic: s.Public,
		Source: models.SourceFile, Status: "unknown",
		CheckInterval:    c.seconds(where, "interval", s.Interval, 30, 5, 86400),
		Timeout:          c.seconds(where, "timeout", s.Timeout, 10, 1, 300),
		Retries:          c.number(where, "retries", s.Retries, 3, 0, 10),
		FailureThreshold: c.number(where, "failures", s.Failures, 3, 1, 100),
	}
	id := strings.TrimSpace(s.ID)
	if id == "" {
		id = svc.Name
	}
	svc.DiscoveryKey = keyPrefix + id
	if svc.Name == "" {
		c.problem(where, "it needs a name")
	}
	if utf8.RuneCountInString(svc.Name) > 255 || utf8.RuneCountInString(svc.GroupName) > 255 || utf8.RuneCountInString(id) > 255 {
		c.problem(where, "names can be 255 characters long")
	}

	kinds := 0
	for _, kind := range []struct{ name, value string }{{"http", s.URL}, {"tcp", s.TCP}, {checks.DNS, s.DNS}, {checks.Ping, s.Ping}, {services.ContainerCheck, s.Container}} {
		if kind.value == "" {
			continue
		}
		kinds++
		svc.Type, svc.URL = kind.name, strings.TrimSpace(c.expand(where, kind.value))
		if open(svc.URL) {
			continue
		}
		if err := services.ValidateAddress(svc.Type, svc.URL); err != nil {
			c.problem(where, "%v", err)
		}
	}
	if s.Every != nil {
		kinds++
		if s.Interval != nil || s.Timeout != nil || s.Retries != nil || s.Failures != nil || s.Slow != "" {
			c.problem(where, "a job has every and grace; interval, timeout, retries, failures and slow are for services that are checked")
		}
		every, grace := c.seconds(where, "every", s.Every, 0, 0, 1<<31-1), c.seconds(where, "grace", s.Grace, 0, 0, 1<<31-1)
		svc.PingKey = c.expand(where, s.Key)
		if svc.PingKey != "" && !open(svc.PingKey) {
			if err := services.ValidPingKey(svc.PingKey); err != nil {
				c.problem(where, "%v", err)
			}
		}
		chosen := svc.PingKey
		if err := services.SetUpJob(&svc, every, grace); err != nil {
			c.problem(where, "%v", err)
		}
		// Without one in the file, the job keeps the key that it has
		svc.PingKey = chosen
	} else if s.Grace != nil || s.Key != "" {
		c.problem(where, "grace and key are for jobs, which have every")
	}
	if kinds != 1 {
		c.problem(where, "it needs exactly one of url, tcp, dns, ping, container and every")
	}
	c.expectations(where, s, &svc)
	if s.Agent != "" && (svc.Type == services.ContainerCheck || svc.Type == services.Heartbeat) {
		c.problem(where, "containers and jobs belong to the server itself, so leave out agent")
	}
	if len(s.AlsoFrom) > 0 && (svc.Type == services.ContainerCheck || svc.Type == services.Heartbeat) {
		c.problem(where, "containers and jobs belong to the server itself, so leave out also_from")
	}
	if len(s.AlsoFrom) >= services.MaxPlaces {
		c.problem(where, "a service can be checked from %d places", services.MaxPlaces)
	}
	for _, name := range s.AlsoFrom {
		if strings.TrimSpace(name) == "" {
			c.problem(where, "also_from has an empty name; the server itself is called %s", services.BuiltinAgentName)
		}
	}
	return svc
}

// expectations sets what the answer must look like, and from when on it is
// slow
func (c *checker) expectations(where string, s Service, svc *models.Service) {
	svc.ExpectText = c.expand(where, s.Text)
	svc.DNSRecord = strings.ToUpper(strings.TrimSpace(s.Record))
	if svc.Type == checks.DNS && svc.DNSRecord == "" {
		svc.DNSRecord = "A"
	}
	if s.StatusCodes != nil {
		svc.StatusCodes = strings.TrimSpace(fmt.Sprint(s.StatusCodes))
	}
	svc.Headers = models.StringMap{}
	for name, value := range s.Headers {
		svc.Headers[name] = c.expand(where, value)
	}
	if s.Slow != "" {
		d, err := time.ParseDuration(strings.TrimSpace(s.Slow))
		if err != nil || d < time.Millisecond {
			c.problem(where, "slow: %q is not a time such as 800ms or 2s", s.Slow)
			return
		}
		svc.SlowMs = int(min(d, time.Hour) / time.Millisecond)
	}
	if svc.Type == checks.DNS && (open(svc.URL) || open(svc.ExpectText)) {
		return // a variable that is only set on the server
	}
	if err := services.ValidateChecks(*svc); err != nil {
		c.problem(where, "%v", err)
	}
}

func (c *checker) alert(where string, a Alert) plannedChannel {
	channel := models.NotificationChannel{
		Name: strings.TrimSpace(a.Name), Type: strings.ToLower(strings.TrimSpace(a.Type)),
		Enabled: a.Enabled == nil || *a.Enabled, Source: models.SourceFile, Config: models.JSON{},
	}
	if channel.Name == "" {
		c.problem(where, "it needs a name")
	}
	for name, value := range a.Config {
		channel.Config[name] = c.expandAll(where, value)
	}
	if err := notifier.CheckConfig(channel.Type, channel.Config); err != nil {
		c.problem(where, "%v", err)
	}
	var err error
	if channel.OnlyGroups, err = services.CheckGroups(a.OnlyGroups); err != nil {
		c.problem(where, "only_groups: %v", err)
	}
	only := make([]string, 0, len(a.OnlyServices))
	for _, name := range a.OnlyServices {
		if name = strings.TrimSpace(name); name == "" {
			c.problem(where, "only_services has an empty name")
		}
		only = append(only, name)
	}
	return plannedChannel{NotificationChannel: channel, services: only}
}

// ─── Values ─────────────────────────────────────────────────────────

var variable = regexp.MustCompile(`\$?\$\{([^}]*)\}`)
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ownSecrets can't be used in the file. Whoever may change the file could
// otherwise have them sent somewhere, as part of an address.
var ownSecrets = []string{
	"JWT_SECRET", "DB_PASSWORD", "ADMIN_PASSWORD", "METRICS_TOKEN", "OIDC_CLIENT_SECRET",
	"SMTP_PASSWORD", "STATUS_COPY_SECRET_ACCESS_KEY",
}

// expand puts in environment variables for ${NAME}. $${NAME} stays ${NAME}.
func (c *checker) expand(where, text string) string {
	return variable.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(match, "$$") {
			return match[1:]
		}
		name := match[2 : len(match)-1]
		switch value, ok := c.lookup(name); {
		case !variableName.MatchString(name):
			c.problem(where, "%s is not the name of an environment variable", match)
		case slices.Contains(ownSecrets, name):
			c.problem(where, "%s is one of UptimeHub's own secrets; use another variable", name)
		case ok:
			return value
		case c.strict:
			c.problem(where, "the environment variable %s is not set", name)
		default:
			c.missing = append(c.missing, name)
		}
		return match
	})
}

// expandAll does that for every text in a value from the file
func (c *checker) expandAll(where string, value interface{}) interface{} {
	switch v := value.(type) {
	case string:
		return c.expand(where, v)
	case []interface{}:
		out := make([]interface{}, 0, len(v))
		for _, item := range v {
			out = append(out, c.expandAll(where, item))
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for name, item := range v {
			out[name] = c.expandAll(where, item)
		}
		return out
	default:
		return value
	}
}

// open reports whether a value still has a variable that wasn't set
func open(value string) bool { return strings.Contains(value, "${") }

func (c *checker) number(where, name string, value *int, normal, least, most int) int {
	if value == nil {
		return normal
	}
	if *value < least || *value > most {
		c.problem(where, "%s must be from %d to %d", name, least, most)
	}
	return *value
}

func (c *checker) seconds(where, name string, value interface{}, normal, least, most int) int {
	if value == nil {
		return normal
	}
	n, err := parseSeconds(value)
	if err != nil {
		c.problem(where, "%s: %v", name, err)
		return normal
	}
	if n < least || n > most {
		c.problem(where, "%s must be from %s to %s", name, writeSeconds(least), writeSeconds(most))
		return normal
	}
	return n
}

var days = regexp.MustCompile(`^(\d+)([dw])$`)

// parseSeconds reads a time such as 90, 90s, 5m, 1h30m, 7d or 2w
func parseSeconds(value interface{}) (int, error) {
	text := strings.TrimSpace(fmt.Sprint(value))
	bad := fmt.Errorf("%q is not a time such as 30s, 5m, 24h or 7d", text)
	if n, err := strconv.Atoi(text); err == nil {
		return n, nil
	}
	if m := days.FindStringSubmatch(text); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 10000 {
			return 0, bad
		}
		if m[2] == "w" {
			n *= 7
		}
		return n * 86400, nil
	}
	d, err := time.ParseDuration(text)
	if err != nil || d%time.Second != 0 || d < 0 || d > 1<<31*time.Second {
		return 0, bad
	}
	return int(d / time.Second), nil
}

// writeSeconds is the other way round
func writeSeconds(n int) string {
	for _, unit := range []struct {
		size int
		name string
	}{{86400, "d"}, {3600, "h"}, {60, "m"}} {
		if n >= unit.size && n%unit.size == 0 {
			// 24h says more about a job than 1d
			if unit.name == "d" && n == unit.size {
				return "24h"
			}
			return strconv.Itoa(n/unit.size) + unit.name
		}
	}
	return strconv.Itoa(n) + "s"
}
