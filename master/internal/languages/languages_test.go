package languages_test

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

var place = regexp.MustCompile(`\{\w+\}`)

func places(text string) []string {
	found := place.FindAllString(text, -1)
	slices.Sort(found)
	return found
}

func TestEveryLanguageHasEveryText(t *testing.T) {
	all := languages.All()
	if got, want := slices.Sorted(maps.Keys(all)), slices.Sorted(slices.Values(services.Languages)); !slices.Equal(got, want) {
		t.Errorf("there are texts for %v, and the status page speaks %v", got, want)
	}
	english := languages.For(languages.English)
	for code, texts := range all {
		for key := range english {
			if strings.TrimSpace(texts[key]) == "" {
				t.Errorf("%s has no %s", code, key)
			}
			if !slices.Equal(places(texts[key]), places(english[key])) {
				t.Errorf("%s in %s: %v, want %v", key, code, places(texts[key]), places(english[key]))
			}
		}
		for key := range texts {
			if english[key] == "" {
				t.Errorf("%s has a text that nobody uses: %s", code, key)
			}
		}
	}
}

func TestUnknownLanguage(t *testing.T) {
	for _, code := range []string{"", "nl", "en"} {
		if languages.For(code)["resolved"] != "Resolved" || languages.Tag(code) != "en" || languages.RightToLeft(code) {
			t.Errorf("%q isn't English", code)
		}
	}
	if languages.Tag("zh") != "zh-Hans" || languages.Tag("ur") != "ur" || !languages.RightToLeft("ur") {
		t.Error("the tags are wrong")
	}
}

func TestFill(t *testing.T) {
	texts := languages.Texts{"both": "{open} and {over}"}
	if got := texts.Fill("both", "open", "{over}", "over", "2"); got != "{over} and 2" {
		t.Errorf("got %q", got)
	}
}

// The words of the monitor are the ones that are recognized
func TestAuto(t *testing.T) {
	shop, job := &models.Service{Name: "Shop & co", Type: "http"}, &models.Service{Name: "Backup", Type: services.Heartbeat}
	failed := func(code int, problem string) string {
		return services.AutoIncidentDescription(shop, models.CheckResult{StatusCode: code, ErrorMessage: problem})
	}
	for text, want := range map[string][2]string{
		failed(0, "connection refused"):                                    {"autoDownText", "Shop & co"},
		failed(503, "unhealthy status code: 503"):                          {"autoErrorText", "Shop & co"},
		failed(200, checker.TextMissing+`: "Welcome"`):                     {"autoContentText", "Shop & co"},
		failed(200, checker.NotAccepted+": 200"):                           {"autoOddText", "Shop & co"},
		failed(0, "x509: certificate has expired"):                         {"autoCertText", "Shop & co"},
		failed(0, checker.RecordMissing+": no A record"):                   {"autoDNSText", "Shop & co"},
		failed(0, "Container stopped (exit code 1)"):                       {"autoRunText", "Shop & co"},
		failed(0, "something new"):                                         {"autoCheckText", "Shop & co"},
		services.AutoIncidentDescription(job, models.CheckResult{}):        {"autoLateText", "Backup"},
		"Shop & co is experiencing issues":                                 {"autoDown", "Shop & co"},
		"Service Shop & co was detected as down. Investigating the issue.": {"autoDownUpdate", "Shop & co"},
		"Service Shop & co has recovered and is operational.":              {"autoBackUpdate", "Shop & co"},
		"We are looking into slow answers.":                                {},
		" is experiencing issues":                                          {},
		"":                                                                 {},
	} {
		key, name, ok := languages.Auto(text)
		if key != want[0] || name != want[1] || ok != (want[0] != "") {
			t.Errorf("%q: %s, %q", text, key, name)
		}
	}
}
