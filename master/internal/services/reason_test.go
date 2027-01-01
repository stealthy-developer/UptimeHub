package services

import (
	"strings"
	"testing"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestFailureReason(t *testing.T) {
	const host = "orders-db.data.svc.cluster.local"
	tests := []struct {
		name   string
		status int
		err    string
		want   string
		what   trouble
	}{
		{"server error", 503, "unhealthy status code: 503", "HTTP 503 Service Unavailable", errorAnswer},
		{"text missing", 200, checker.TextMissing + `: "Welcome, 10.0.0.1"`, "The expected text is not on the page", otherContent},
		{"record gone", 0, checker.RecordMissing + ": www.internal.example.com has no A record", "The DNS record is gone", badDNS},
		{"record changed", 0, checker.RecordOther + `: "10.0.0.1" instead of "10.0.0.2"`, "The DNS record says something else", badDNS},
		{"name server broken", 0, "DNS lookup failed: lookup example.com.: server misbehaving", "DNS lookup failed", badDNS},
		{"code not accepted", 200, checker.NotAccepted + ": 200", "HTTP 200 OK, which is not accepted", oddAnswer},
		{"half a page", 0, "reading the page failed: context deadline exceeded (Client.Timeout or context cancellation while reading body)", "Timed out", oddAnswer},
		{"a page that breaks off", 0, checker.BrokenOff + ": unexpected EOF", "The answer broke off", oddAnswer},
		{"a redirect from an older agent", 302, "unhealthy status code: 302", "HTTP 302 Found", oddAnswer},
		{"too many redirects", 0, `request failed: Get "https://` + host + `/": too many redirects`, "Too many redirects", oddAnswer},
		{"handshake", 0, `request failed: Get "https://` + host + `/": remote error: tls: handshake failure`, "TLS connection failed", oddAnswer},
		{"code without a name", 599, "unhealthy status code: 599", "HTTP 599", errorAnswer},
		{"refused", 0, `request failed: Get "http://` + host + `:8080/": dial tcp 10.96.0.12:8080: connect: connection refused`, "Connection refused", noAnswer},
		{"tcp refused", 0, "TCP connection failed: dial tcp 10.96.0.12:5432: connect: connection refused", "Connection refused", noAnswer},
		{"http timeout", 0, `request failed: Get "http://` + host + `/": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`, "Timed out", noAnswer},
		{"tcp timeout", 0, "TCP connection failed: dial tcp 10.96.0.12:5432: i/o timeout", "Timed out", noAnswer},
		{"unknown name", 0, "TCP connection failed: dial tcp: lookup " + host + " on 10.96.0.10:53: no such host", "DNS lookup failed", badDNS},
		{"slow DNS is DNS", 0, "TCP connection failed: dial tcp: lookup " + host + ": i/o timeout", "DNS lookup failed", badDNS},
		{"expired certificate", 0, `request failed: Get "https://` + host + `/": tls: failed to verify certificate: x509: certificate has expired or is not yet valid`, "TLS certificate expired", badCertificate},
		{"unknown issuer", 0, `request failed: Get "https://` + host + `/": tls: failed to verify certificate: x509: certificate signed by unknown authority`, "TLS certificate not trusted", badCertificate},
		{"plain http on https", 0, `request failed: Get "https://` + host + `/": http: server gave HTTP response to HTTPS client`, "Expected HTTPS, got plain HTTP", oddAnswer},
		{"unreachable", 0, "TCP connection failed: dial tcp 10.0.0.9:80: connect: no route to host", "Host unreachable", noAnswer},
		{"closed", 0, `request failed: Get "http://` + host + `/": EOF`, "Connection closed without an answer", noAnswer},
		{"host name is not the reason", 0, `request failed: Get "http://geofence-timeout.shop/": something new`, "Check failed", checkFailed},
		{"container", 0, "Container stopped (exit code 137)", "Container stopped (exit code 137)", badContainer},
		{"docker away", 0, `Docker did not answer: docker is not reachable: Get "http://docker/containers/x/json": dial unix /var/run/docker.sock: connect: permission denied`, "Docker did not answer", checkFailed},
		{"no ping came back", 0, "ping timed out: no answer from " + host + " in 10s", "Timed out", noAnswer},
		{"pings not allowed", 0, checker.PingNotAllowed + ": socket: permission denied", "No pings can be sent from here", checkFailed},
		{"no text", 0, "", "Check failed", checkFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := models.CheckResult{StatusCode: tt.status, ErrorMessage: tt.err}
			got, what := explain(check)
			if got != tt.want || what != tt.what || FailureReason(check) != got {
				t.Errorf("explain = %q, %d, want %q, %d", got, what, tt.want, tt.what)
			}
			if strings.Contains(got, "10.") || strings.Contains(got, host) {
				t.Errorf("reason %q contains an address", got)
			}
		})
	}
	if got := FailureReason(models.CheckResult{IsUp: true, StatusCode: 200}); got != "" {
		t.Errorf("a passed check has reason %q", got)
	}
}
