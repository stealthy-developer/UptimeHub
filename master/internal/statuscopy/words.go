package statuscopy

import (
	"encoding/json"
	"html/template"
	"strings"
	"sync"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
)

// words writes the texts of the page. When the page has no language for
// everybody, they are English and say which text they are, and page.js puts
// the reader's own language there. Without scripts, English stays.
type words struct {
	code  string
	texts languages.Texts
	open  bool
}

func newWords(language string) words {
	return words{code: language, texts: languages.For(language), open: !languages.Known(language)}
}

// Lang and Dir are for the <html> tag
func (w words) Lang() string { return languages.Tag(w.code) }

func (w words) Dir() string {
	if languages.RightToLeft(w.code) {
		return "rtl"
	}
	return "ltr"
}

// Plain is a text without tags, for the title
func (w words) Plain(key string) string { return w.texts[key] }

// T writes a text and the values in it: a name such as "time" and the value,
// again and again. A value that is no HTML is escaped.
func (w words) T(key string, values ...interface{}) template.HTML {
	pairs := make([]string, 0, len(values))
	for i := 0; i+1 < len(values); i += 2 {
		name, _ := values[i].(string)
		value, isHTML := values[i+1].(template.HTML)
		if !isHTML {
			text, _ := values[i+1].(string)
			value = template.HTML(template.HTMLEscapeString(text)) //nolint:gosec // G203: escaped
		}
		tag := "<bdi>"
		if w.open {
			tag = "<bdi data-v=" + name + ">"
		}
		pairs = append(pairs, name, tag+string(value)+"</bdi>")
	}
	text := w.texts.Fill(key, pairs...) // our own texts have no <, > or &
	if w.open {
		text = "<span data-t=" + key + ">" + text + "</span>"
	}
	return template.HTML(text) //nolint:gosec // G203: our own text, with values that are escaped
}

// label is the attribute that says in words what a picture shows. The values
// are numbers.
func (w words) label(key string, values ...string) string {
	out := ` aria-label="` + w.texts.Fill(key, values...) + `"`
	if w.open {
		out += " data-label=" + key
		for i := 0; i+1 < len(values); i += 2 {
			out += " data-" + values[i] + "=" + values[i+1]
		}
	}
	return out
}

// Own writes a text about an incident. What UptimeHub wrote by itself is in
// the reader's language, and what people wrote stays as it is.
func (w words) Own(text string) template.HTML {
	if key, service, ok := languages.Auto(text); ok {
		return w.T(key, "name", service)
	}
	return template.HTML("<bdi>" + template.HTMLEscapeString(text) + "</bdi>") //nolint:gosec // G203: escaped
}

// Group writes the heading of a group
func (w words) Group(name string) template.HTML {
	if name == withoutGroup {
		return w.T("services")
	}
	return w.Own(name)
}

// Status writes how a service is
func (w words) Status(status string) template.HTML {
	return w.known(status, map[string]string{"up": "serviceUp", "degraded": "serviceDegraded", "down": "serviceDown", "unknown": "serviceUnknown"})
}

// Severity writes how bad an incident is
func (w words) Severity(severity string) template.HTML {
	return w.known(severity, map[string]string{"minor": "severityMinor", "major": "severityMajor", "critical": "severityCritical"})
}

func (w words) known(word string, keys map[string]string) template.HTML {
	if key, ok := keys[word]; ok {
		return w.T(key)
	}
	return template.HTML(template.HTMLEscapeString(word)) //nolint:gosec // G203: escaped
}

// When writes a time that the page's script turns into the reader's own time
// zone. Without scripts it is UTC.
func (w words) When(t time.Time) template.HTML {
	t = t.UTC()
	shown := t.Format("Jan 2, 2006, 15:04 UTC")
	if w.Lang() != languages.English {
		shown = t.Format("2006-01-02 15:04 UTC") // the same in every language
	}
	return template.HTML(`<time datetime="` + t.Format(time.RFC3339) + `">` + shown + `</time>`) //nolint:gosec // G203: only a formatted time
}

// pageTexts are the texts that the page can have. The script gets them in
// every language when readers see their own.
var pageTexts = []string{
	"status", "operational", "outage", "degraded", "incident", "unknown", "empty", "updated",
	"activeIncidents", "pastIncidents", "resolved", "severityMinor", "severityMajor", "severityCritical", "maintenance",
	"serviceUp", "serviceDegraded", "serviceDown", "serviceUnknown", "uptime", "noData", "services", "uptimeDays", "poweredBy",
	"autoDown", "autoLate", "autoDownText", "autoLateText", "autoDownUpdate", "autoLateUpdate", "autoBackUpdate", "autoRanUpdate",
	"copyOld", "copySince", "copyAge", "copyJustNow", "copyAbout",
}

// scriptTexts returns what page.js has to know, as JSON
func scriptTexts(language string) template.JS {
	if !languages.Known(language) {
		return everyLanguage()
	}
	return asScript(map[string]map[string]string{language: {"copyJustNow": languages.For(language)["copyJustNow"]}})
}

var everyLanguage = sync.OnceValue(func() template.JS {
	out := map[string]map[string]string{}
	for code, texts := range languages.All() {
		out[code] = map[string]string{}
		for _, key := range pageTexts {
			out[code][key] = texts[key]
		}
	}
	return asScript(out)
})

func asScript(texts map[string]map[string]string) template.JS {
	var out strings.Builder
	_ = json.NewEncoder(&out).Encode(texts)             // it escapes <, > and &; texts can always be written
	return template.JS(strings.TrimSpace(out.String())) //nolint:gosec // G203: our own texts as JSON
}
