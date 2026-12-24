package domains

import (
	"net/netip"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Registered returns the part of a host name that somebody registered and has
// to renew: example.co.uk for shop.example.co.uk. It is empty for names that
// the internet doesn't have, for IP addresses, and for names under one that
// belongs to a provider, such as shop.github.io, which is theirs to renew.
func Registered(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return ""
	}
	if i := strings.LastIndex(host, "_"); i >= 0 {
		_, host, _ = strings.Cut(host[i:], ".") // _dmarc.example.com
	}
	host, err := idna.Lookup.ToASCII(host)
	if err != nil || strings.HasSuffix(host, ".arpa") {
		return ""
	}
	suffix, icann := publicsuffix.PublicSuffix(host)
	if !icann || host == suffix {
		return ""
	}
	rest := strings.TrimSuffix(host, "."+suffix)
	return rest[strings.LastIndex(rest, ".")+1:] + "." + suffix
}
