package checker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
)

// DNS is the type of target that is up while a name has a DNS record, and,
// with Target.Text, while that record says what it should
const DNS = "dns"

const (
	// RecordMissing begins the error of a name without the record
	RecordMissing = "no DNS record"
	// RecordOther begins the error of a record that says something else
	RecordOther = "the DNS record is another one"
)

// Records are the types of DNS record that can be checked
var Records = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT"}

// dnsName is a name as DNS has it. Names such as _dmarc.example.com exist too.
var dnsName = regexp.MustCompile(`^([a-zA-Z0-9_]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?\.)*[a-zA-Z0-9_]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?\.?$`)

// ValidateDNS tells whether a name can be checked for a type of record, and
// whether that record could ever be the wanted one
func ValidateDNS(name, record, want string) error {
	if len(name) > 253 || !dnsName.MatchString(name) {
		return errors.New("enter a name such as example.com, without https:// or a path")
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return errors.New("enter a name such as example.com, not an IP address")
	}
	if !slices.Contains(Records, record) {
		return fmt.Errorf("the record must be one of %s", strings.Join(Records, ", "))
	}
	if want != "" && (record == "A" || record == "AAAA") {
		if ip, err := netip.ParseAddr(strings.TrimSpace(want)); err != nil || ip.Is4() != (record == "A") {
			return fmt.Errorf("an %s record is an address such as %s", record, map[string]string{"A": "203.0.113.7", "AAAA": "2001:db8::7"}[record])
		}
	}
	return nil
}

// resolver is what the check needs of a net.Resolver
type resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// checkDNS looks a record up at the name server that this computer uses
func (c *Checker) checkDNS(ctx context.Context, target Target) CheckResult {
	result := CheckResult{ServiceID: target.ServiceID, URL: target.URL, CheckedAt: time.Now().UTC()}
	timeout := target.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	answers, err := lookUp(ctx, c.dns, target.URL, target.Record)
	result.ResponseTime = int(time.Since(start).Milliseconds())

	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		result.ErrorMessage = fmt.Sprintf("%s: %s has no %s record", RecordMissing, target.URL, target.Record)
	case err != nil:
		result.ErrorMessage = fmt.Sprintf("DNS lookup failed: %v", err)
		result.timedOut = isTimeout(err)
	case len(answers) == 0:
		result.ErrorMessage = fmt.Sprintf("%s: %s has no %s record", RecordMissing, target.URL, target.Record)
	case target.Text != "" && !slices.ContainsFunc(answers, func(got string) bool { return sameRecord(target.Record, got, target.Text) }):
		result.ErrorMessage = fmt.Sprintf("%s: %q instead of %q", RecordOther, shorten(strings.Join(answers, ", ")), target.Text)
	default:
		result.IsUp = true
	}
	return result
}

// lookUp returns what the records of a name say, sorted
func lookUp(ctx context.Context, dns resolver, name, record string) ([]string, error) {
	// With a dot at the end, a search domain of this computer is never added
	name = strings.TrimSuffix(name, ".") + "."
	var out []string
	var err error
	switch record {
	case "A", "AAAA":
		network := map[string]string{"A": "ip4", "AAAA": "ip6"}[record]
		var ips []netip.Addr
		ips, err = dns.LookupNetIP(ctx, network, name)
		for _, ip := range ips {
			out = append(out, ip.Unmap().String())
		}
	case "CNAME":
		var to string
		to, err = dns.LookupCNAME(ctx, name)
		if to != "" && !strings.EqualFold(strings.TrimSuffix(to, "."), strings.TrimSuffix(name, ".")) {
			out = append(out, strings.TrimSuffix(to, "."))
		}
	case "MX":
		var servers []*net.MX
		servers, err = dns.LookupMX(ctx, name)
		for _, mx := range servers {
			out = append(out, fmt.Sprintf("%d %s", mx.Pref, strings.TrimSuffix(mx.Host, ".")))
		}
	case "NS":
		var servers []*net.NS
		servers, err = dns.LookupNS(ctx, name)
		for _, ns := range servers {
			out = append(out, strings.TrimSuffix(ns.Host, "."))
		}
	case "TXT":
		out, err = dns.LookupTXT(ctx, name)
	default:
		return nil, fmt.Errorf("unknown record type %q", record)
	}
	if len(out) > 0 {
		err = nil // one record that can't be read doesn't spoil the others
	}
	slices.Sort(out)
	return out, err
}

// sameRecord reports whether a record says what it should. A text only has to
// have the wanted part, and a mail server can be given without its priority.
func sameRecord(record, got, want string) bool {
	want = strings.TrimSpace(want)
	switch record {
	case "A", "AAAA":
		a, errA := netip.ParseAddr(got)
		b, errB := netip.ParseAddr(want)
		return errA == nil && errB == nil && a == b
	case "TXT":
		return strings.Contains(got, want)
	case "MX":
		if _, host, ok := strings.Cut(got, " "); ok && !strings.Contains(want, " ") {
			got = host
		}
	}
	return strings.EqualFold(got, strings.TrimSuffix(want, "."))
}

func shorten(text string) string {
	const longest = 300
	if runes := []rune(text); len(runes) > longest {
		return string(runes[:longest]) + "…"
	}
	return text
}
