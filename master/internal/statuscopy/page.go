package statuscopy

import (
	"bytes"
	"crypto/sha256"
	_ "embed" // for the parts of the page
	"encoding/base64"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"
)

// Page is what the copy shows. It has only what the public status page shows,
// and nothing that names the server behind it.
type Page struct {
	Title       string // empty: UptimeHub
	Description string
	Homepage    string
	Color       string // such as #2563eb; empty: UptimeHub's own
	Logo        []byte
	LogoType    string // its MIME type

	Services    []Service // in the order they are shown
	Open        []Incident
	Past        []Incident
	Maintenance []Maintenance

	// Set by the Copier
	copiedAt time.Time
	interval time.Duration
	oldAfter time.Duration // the age at which the page calls itself out of date
}

// Service is one public service
type Service struct {
	Group  string
	Name   string
	Status string   // up, down, degraded or unknown
	Uptime *float64 // of the last 90 days; nil without data
	Days   []float64
	// ResponseMs is the average response time of the last 24 hours; nil when
	// visitors don't get to see it
	ResponseMs *int
}

// Incident is one public incident
type Incident struct {
	Title       string
	Description string
	Severity    string
	StartedAt   time.Time
	ResolvedAt  *time.Time
	Updates     []Update
}

// Update is one message about an incident
type Update struct {
	Message string
	At      time.Time
}

// Maintenance is planned work
type Maintenance struct {
	Title       string
	Description string
	Start, End  time.Time
}

var (
	//go:embed page.html
	pageHTML string
	//go:embed page.css
	pageCSS string
	//go:embed page.js
	pageJS string

	pageTemplate = template.Must(template.New("page").Funcs(template.FuncMap{
		"when":     when,
		"bars":     bars,
		"every":    every,
		"percent":  func(pct *float64) string { return fmt.Sprintf("%.2f%%", *pct) },
		"severity": severityClass,
		"speed":    speed,
	}).Parse(pageHTML))

	// policy lets the page run its own script and load nothing from anywhere
	policy = "default-src 'none'; style-src 'unsafe-inline'; script-src '" + scriptHash(pageJS) +
		"'; img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'"
)

func scriptHash(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

// group is the services under one heading
type group struct {
	Name     string
	Services []Service
}

func (p Page) groups() []group {
	var out []group
	at := map[string]int{}
	for _, svc := range p.Services {
		name := svc.Group
		if name == "" {
			name = "Services"
		}
		i, ok := at[name]
		if !ok {
			i = len(out)
			at[name] = i
			out = append(out, group{Name: name})
		}
		out[i].Services = append(out[i].Services, svc)
	}
	return out
}

// summary is the headline, the same as on the status page (see overall in
// frontend/src/lib/site.ts)
func (p Page) summary() (class, text string) {
	seen := map[string]bool{}
	for _, svc := range p.Services {
		seen[svc.Status] = true
	}
	switch {
	case seen["down"]:
		return "down", "Service Outage Detected"
	case seen["degraded"]:
		return "degraded", "Partial Service Degradation"
	case len(p.Open) > 0:
		return "degraded", "There Is an Open Incident"
	case len(p.Services) == 0:
		return "unknown", "No services here yet"
	case seen["up"]:
		return "up", "All Systems Operational"
	}
	return "unknown", "Status Unknown"
}

// render writes the page
func (p Page) render() ([]byte, error) {
	if p.Title == "" {
		p.Title = "UptimeHub"
	}
	class, text := p.summary()
	data := struct {
		Page
		Policy, Class, Headline string
		Style                   template.CSS
		Script                  template.JS
		LogoURL                 template.URL
		OnColor                 string
		Groups                  []group
		CopiedAt                time.Time
		OldAfter                int
		Every                   time.Duration
		OldAfterText            string
	}{
		Page: p, Policy: policy, Class: class, Headline: text,
		Style: template.CSS(pageCSS), Script: template.JS(pageJS), //nolint:gosec // G203: parts of this program
		OnColor: textOn(p.Color), Groups: p.groups(),
		CopiedAt: p.copiedAt, OldAfter: int(p.oldAfter / time.Second),
		Every: p.interval, OldAfterText: duration(p.oldAfter),
	}
	if len(p.Logo) > 0 && strings.HasPrefix(p.LogoType, "image/") {
		data.LogoURL = template.URL("data:" + p.LogoType + ";base64," + base64.StdEncoding.EncodeToString(p.Logo)) //nolint:gosec // G203: base64 of a picture, whose type the server found out itself
	}
	var out bytes.Buffer
	err := pageTemplate.Execute(&out, data)
	return out.Bytes(), err
}

// when writes a time that the page's script turns into the reader's own time
// zone. Without scripts it is UTC.
func when(t time.Time) template.HTML {
	t = t.UTC()
	//nolint:gosec // G203: only a formatted time
	return template.HTML(`<time datetime="` + t.Format(time.RFC3339) + `">` + t.Format("Jan 2, 2006, 15:04 UTC") + `</time>`)
}

// bars draws the uptime of up to 90 days, one bar for each. Neighbors of one
// color are one dashed line, which keeps the page small.
func bars(days []float64) template.HTML {
	const count, step = 90, 5
	if len(days) > count {
		days = days[len(days)-count:]
	}
	class := func(pct float64) int {
		switch {
		case pct >= 99:
			return 0
		case pct >= 95:
			return 1
		}
		return 2
	}
	var lines [3]strings.Builder
	good := 0
	for i := 0; i < len(days); {
		c, end := class(days[i]), i+1
		for end < len(days) && class(days[end]) == c {
			end++
		}
		if c == 0 {
			good += end - i
		}
		first := (count - len(days) + i) * step
		fmt.Fprintf(&lines[c], "M%d 16h%d", first, (end-i)*step-1)
		i = end
	}
	if len(days) == 0 {
		return ""
	}
	label := fmt.Sprintf("Uptime of the last %d days: %d of them at 99%% or more", len(days), good)
	if len(days) == 1 {
		label = "Uptime of the last day: " + strconv.FormatFloat(days[0], 'f', -1, 64) + "%"
	}
	var out strings.Builder
	fmt.Fprintf(&out, `<svg class="bars" viewBox="0 0 %d 32" preserveAspectRatio="none" role="img" aria-label="%s">`, count*step-1, label)
	for i, name := range []string{"up", "degraded", "down"} {
		if lines[i].Len() > 0 {
			fmt.Fprintf(&out, `<path class="%s" d="%s"/>`, name, lines[i].String())
		}
	}
	out.WriteString("</svg>")
	return template.HTML(out.String()) //nolint:gosec // G203: only numbers
}

// speed writes a response time as on the status page
func speed(ms *int) string {
	if *ms < 1000 {
		return fmt.Sprintf("%d ms", *ms)
	}
	return fmt.Sprintf("%.1f s", float64(*ms)/1000)
}

// severityClass colors an incident as on the status page
func severityClass(severity string) string {
	switch severity {
	case "critical":
		return "down"
	case "major":
		return "degraded"
	}
	return "partial"
}

// every says how often the page is copied: "every minute"
func every(d time.Duration) string {
	if d == time.Minute {
		return "every minute"
	}
	return "every " + duration(d)
}

func duration(d time.Duration) string {
	if d < 2*time.Minute {
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	}
	return fmt.Sprintf("%d minutes", int(math.Round(d.Minutes())))
}

// textOn returns the text color that is easier to read on a background, see
// textOn in frontend/src/lib/site.ts
func textOn(color string) string {
	if len(color) != 7 {
		return "#ffffff"
	}
	luminance := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		part, err := strconv.ParseUint(color[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return "#ffffff"
		}
		c := float64(part) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		luminance += weight * c
	}
	if 1.05/(luminance+0.05) >= (luminance+0.05)/0.05 {
		return "#ffffff"
	}
	return "#000000"
}
