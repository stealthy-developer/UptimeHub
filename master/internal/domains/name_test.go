package domains

import "testing"

func TestRegistered(t *testing.T) {
	for host, want := range map[string]string{
		"example.com":          "example.com",
		"Shop.Example.com.":    "example.com",
		"a.b.example.co.uk":    "example.co.uk",
		"bücher.example.de":    "example.de",
		"www.bücher.de":        "xn--bcher-kva.de",
		"_dmarc.example.com":   "example.com",
		"co.uk":                "",
		"localhost":            "",
		"nas.local":            "",
		"db.default.svc":       "",
		"web.example.internal": "",
		"nas.home.arpa":        "",
		"shop.github.io":       "",
		"203.0.113.7":          "",
		"2001:db8::7":          "",
		"":                     "",
	} {
		if got := Registered(host); got != want {
			t.Errorf("%q: %q, want %q", host, got, want)
		}
	}
}
