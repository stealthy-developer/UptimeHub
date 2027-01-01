// Package languages has the texts that the server writes for the visitors of
// the status page: the emails and the copy of the page. The page itself brings
// its own, in frontend/src/lib/translations.ts. Texts that both have are the
// same, and frontend/tests/languages.test.mjs makes sure of that.
package languages

import (
	"embed"
	"encoding/json"
	"path"
	"strings"
	"sync"
)

// English is what everybody gets whose language isn't there
const English = "en"

// Texts are the texts of one language, by their name. What is in {braces} is
// filled in, see Fill.
type Texts map[string]string

//go:embed texts/*.json
var files embed.FS

var all = sync.OnceValue(func() map[string]Texts {
	names, err := files.ReadDir("texts")
	if err != nil {
		panic(err) // they are part of this program
	}
	out := map[string]Texts{}
	for _, name := range names {
		data, err := files.ReadFile(path.Join("texts", name.Name()))
		if err != nil {
			panic(err)
		}
		var texts Texts
		if err := json.Unmarshal(data, &texts); err != nil {
			panic(name.Name() + ": " + err.Error())
		}
		out[strings.TrimSuffix(name.Name(), ".json")] = texts
	}
	return out
})

// All returns every language by its code, such as de
func All() map[string]Texts { return all() }

// Known reports whether there is a language with this code
func Known(code string) bool {
	_, ok := all()[code]
	return ok
}

// For returns the texts of a language, or the English ones without it
func For(code string) Texts {
	if texts, ok := all()[code]; ok {
		return texts
	}
	return all()[English]
}

// RightToLeft reports whether a language is written that way
func RightToLeft(code string) bool { return code == "ar" || code == "ur" }

// Tag is what HTML and mail programs call a language
func Tag(code string) string {
	switch {
	case code == "zh":
		return "zh-Hans"
	case Known(code):
		return code
	}
	return English
}

// Fill returns a text with its values in it: a name such as "title" and the
// value, again and again
func (t Texts) Fill(key string, values ...string) string {
	pairs := make([]string, len(values))
	for i, value := range values {
		if i%2 == 0 {
			value = "{" + value + "}"
		}
		pairs[i] = value
	}
	return strings.NewReplacer(pairs...).Replace(t[key])
}

// AutoKeys are what UptimeHub writes about an incident by itself, in the words
// of services/monitor.go: its title, its description and its updates
var AutoKeys = []string{
	"autoDown", "autoLate",
	"autoDownText", "autoErrorText", "autoContentText", "autoOddText", "autoCertText", "autoDNSText", "autoRunText", "autoCheckText", "autoLateText",
	"autoDownUpdate", "autoLateUpdate", "autoBackUpdate", "autoRanUpdate",
}

// Auto recognizes a text that UptimeHub wrote about an incident, and returns
// which one it is and the service in it. What people wrote is none.
func Auto(text string) (key, service string, ok bool) {
	for _, key := range AutoKeys {
		before, after, _ := strings.Cut(all()[English][key], "{name}")
		if len(text) > len(before)+len(after) && strings.HasPrefix(text, before) && strings.HasSuffix(text, after) {
			return key, text[len(before) : len(text)-len(after)], true
		}
	}
	return "", "", false
}
