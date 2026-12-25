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
	}{
		{"server error", 503, "unhealthy status code: 503", "HTTP 503 Service Unavailable"},
		{"text missing", 200, checker.TextMissing + `: "Welcome, 10.0.0.1"`, "The expected text is not on the page"},
		{"record gone", 0, checker.RecordMissing + ": www.internal.example.com has no A record", "The DNS record is gone"},
		{"record changed", 0, checker.RecordOther + `: "10.0.0.1" instead of "10.0.0.2"`, "The DNS record says something else"},
		{"name server broken", 0, "DNS lookup failed: lookup example.com.: server misbehaving", "DNS lookup failed"},
		{"code not accepted", 200, checker.NotAccepted + ": 200", "HTTP 200 OK, which is not accepted"},
		{"half a page", 0, "reading the page failed: context deadline exceeded (Client.Timeout or context cancellation while reading body)", "Timed out"},
		{"code without a name", 599, "unhealthy status code: 599", "HTTP 599"},
		{"refused", 0, `request failed: Get "http://` + host + `:8080/": dial tcp 10.96.0.12:8080: connect: connection refused`, "Connection refused"},
		{"tcp refused", 0, "TCP connection failed: dial tcp 10.96.0.12:5432: connect: connection refused", "Connection refused"},
		{"http timeout", 0, `request failed: Get "http://` + host + `/": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`, "Timed out"},
		{"tcp timeout", 0, "TCP connection failed: dial tcp 10.96.0.12:5432: i/o timeout", "Timed out"},
		{"unknown name", 0, "TCP connection failed: dial tcp: lookup " + host + " on 10.96.0.10:53: no such host", "DNS lookup failed"},
		{"slow DNS is DNS", 0, "TCP connection failed: dial tcp: lookup " + host + ": i/o timeout", "DNS lookup failed"},
		{"expired certificate", 0, `request failed: Get "https://` + host + `/": tls: failed to verify certificate: x509: certificate has expired or is not yet valid`, "TLS certificate expired"},
		{"unknown issuer", 0, `request failed: Get "https://` + host + `/": tls: failed to verify certificate: x509: certificate signed by unknown authority`, "TLS certificate not trusted"},
		{"plain http on https", 0, `request failed: Get "https://` + host + `/": http: server gave HTTP response to HTTPS client`, "Expected HTTPS, got plain HTTP"},
		{"unreachable", 0, "TCP connection failed: dial tcp 10.0.0.9:80: connect: no route to host", "Host unreachable"},
		{"closed", 0, `request failed: Get "http://` + host + `/": EOF`, "Connection closed without an answer"},
		{"host name is not the reason", 0, `request failed: Get "http://geofence-timeout.shop/": something new`, "Check failed"},
		{"container", 0, "Container stopped (exit code 137)", "Container stopped (exit code 137)"},
		{"docker away", 0, `Docker did not answer: docker is not reachable: Get "http://docker/containers/x/json": dial unix /var/run/docker.sock: connect: permission denied`, "Docker did not answer"},
		{"no ping came back", 0, "ping timed out: no answer from " + host + " in 10s", "Timed out"},
		{"pings not allowed", 0, checker.PingNotAllowed + ": socket: permission denied", "No pings can be sent from here"},
		{"no text", 0, "", "Check failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FailureReason(models.CheckResult{StatusCode: tt.status, ErrorMessage: tt.err})
			if got != tt.want {
				t.Errorf("FailureReason = %q, want %q", got, tt.want)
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
