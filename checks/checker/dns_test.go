package checker

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// zone is a name server with a few records
type zone struct{ fail error }

func (z zone) missing(name string) error {
	if z.fail != nil {
		return z.fail
	}
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (z zone) LookupNetIP(_ context.Context, network, host string) ([]netip.Addr, error) {
	switch network + " " + host {
	case "ip4 shop.example.com.":
		return []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("203.0.113.8")}, nil
	case "ip6 shop.example.com.":
		return []netip.Addr{netip.MustParseAddr("2001:db8::7")}, nil
	case "ip both.example.com":
		return []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("127.0.0.1")}, nil
	}
	return nil, z.missing(host)
}

func (z zone) LookupCNAME(_ context.Context, host string) (string, error) {
	switch host {
	case "www.example.com.":
		return "Shop.Example.com.", nil
	case "shop.example.com.":
		return host, nil // leads nowhere else
	}
	return "", z.missing(host)
}

func (z zone) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if name == "example.com." {
		return []*net.MX{{Host: "mail.example.com.", Pref: 10}, {Host: "backup.example.net.", Pref: 20}}, nil
	}
	return nil, z.missing(name)
}

func (z zone) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	if name == "example.com." {
		return []*net.NS{{Host: "ns1.example.net."}}, errors.New("one more that can't be read")
	}
	return nil, z.missing(name)
}

func (z zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	if name == "_dmarc.example.com." {
		return []string{"v=DMARC1; p=reject"}, nil
	}
	return nil, z.missing(name)
}

func TestCheckDNS(t *testing.T) {
	c := NewChecker(time.Second)
	c.dns = zone{}
	for _, tt := range []struct{ name, record, want, problem string }{
		{"shop.example.com", "A", "", ""},
		{"shop.example.com.", "A", "203.0.113.8", ""},
		{"shop.example.com", "A", "203.0.113.9", RecordOther + `: "203.0.113.7, 203.0.113.8" instead of "203.0.113.9"`},
		{"shop.example.com", "AAAA", "2001:DB8:0::7", ""},
		{"gone.example.com", "A", "", RecordMissing + ": gone.example.com has no A record"},
		{"www.example.com", "CNAME", "shop.example.com.", ""},
		{"shop.example.com", "CNAME", "", RecordMissing},
		{"example.com", "MX", "mail.example.com", ""},
		{"example.com", "MX", "10 mail.example.com", ""},
		{"example.com", "MX", "20 mail.example.com", RecordOther},
		{"example.com", "NS", "NS1.example.net", ""},
		{"_dmarc.example.com", "TXT", "p=reject", ""},
		{"_dmarc.example.com", "TXT", "p=none", RecordOther},
		{"example.com", "TXT", "", RecordMissing},
		{"example.com", "SRV", "", "DNS lookup failed: unknown record type"},
	} {
		r := c.Check(t.Context(), Target{Type: DNS, URL: tt.name, Record: tt.record, Text: tt.want, Retries: 1})
		if r.IsUp != (tt.problem == "") || !strings.HasPrefix(r.ErrorMessage, tt.problem) {
			t.Errorf("%s %s %q: up %v, %q", tt.record, tt.name, tt.want, r.IsUp, r.ErrorMessage)
		}
	}

	c.dns = zone{fail: &net.DNSError{Err: "server misbehaving", Name: "gone.example.com", IsTemporary: true}}
	if r := c.Check(t.Context(), Target{Type: DNS, URL: "gone.example.com", Record: "A", Retries: 1}); r.IsUp || !strings.HasPrefix(r.ErrorMessage, "DNS lookup failed") {
		t.Errorf("a broken name server: %+v", r)
	}
}

func TestValidateDNS(t *testing.T) {
	for _, tt := range []struct {
		name, record, want string
		ok                 bool
	}{
		{"example.com", "A", "", true},
		{"_dmarc.example.com.", "TXT", "p=reject", true},
		{"localhost", "A", "127.0.0.1", true},
		{"https://example.com", "A", "", false},
		{"example.com/", "A", "", false},
		{"", "A", "", false},
		{"-a.example.com", "A", "", false},
		{"203.0.113.7", "A", "", false},
		{strings.Repeat("a.", 127) + "com", "A", "", false},
		{"example.com", "", "", false},
		{"example.com", "a", "", false},
		{"example.com", "A", "mail", false},
		{"example.com", "A", "2001:db8::7", false},
		{"example.com", "AAAA", "2001:db8::7", true},
	} {
		if err := ValidateDNS(tt.name, tt.record, tt.want); (err == nil) != tt.ok {
			t.Errorf("%q %q %q: %v", tt.name, tt.record, tt.want, err)
		}
	}
}
