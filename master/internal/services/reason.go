package services

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// failureReasons turns the agent's error text into a short reason. The first
// entry with a matching text wins, so the more specific ones come first.
var failureReasons = []struct {
	texts  []string
	reason string
}{
	{[]string{"no such host", "server misbehaving", "dial tcp: lookup", "dns lookup failed"}, "DNS lookup failed"},
	{[]string{"certificate has expired"}, "TLS certificate expired"},
	{[]string{"x509:", "tls: failed to verify certificate"}, "TLS certificate not trusted"},
	{[]string{"server gave http response to https client"}, "Expected HTTPS, got plain HTTP"},
	{[]string{"connection refused"}, "Connection refused"},
	{[]string{"connection reset"}, "Connection reset"},
	{[]string{"no route to host", "network is unreachable", "host is down"}, "Host unreachable"},
	{[]string{"timeout", "deadline exceeded", "timed out"}, "Timed out"},
	{[]string{"too many redirects"}, "Too many redirects"},
	{[]string{"malformed http"}, "Not an HTTP answer"},
	{[]string{"tls:"}, "TLS connection failed"},
	{[]string{"eof"}, "Connection closed without an answer"},
}

var quoted = regexp.MustCompile(`"[^"]*"`)

// FailureReason describes a failed check in a few words. It never contains
// the address that was checked, which is often internal to the cluster, so
// it can be used in alerts. The full error text stays in the admin UI.
func FailureReason(check models.CheckResult) string {
	if check.IsUp {
		return ""
	}
	if strings.HasPrefix(check.ErrorMessage, checker.TextMissing) {
		return "The expected text is not on the page"
	}
	if strings.HasPrefix(check.ErrorMessage, checker.RecordMissing) {
		return "The DNS record is gone"
	}
	if strings.HasPrefix(check.ErrorMessage, checker.RecordOther) {
		return "The DNS record says something else"
	}
	if strings.HasPrefix(check.ErrorMessage, checker.PingNotAllowed) {
		return "No pings can be sent from here"
	}
	if strings.HasPrefix(check.ErrorMessage, checker.NotAccepted) {
		return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", check.StatusCode, http.StatusText(check.StatusCode))) + ", which is not accepted"
	}
	if check.StatusCode >= 100 {
		return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", check.StatusCode, http.StatusText(check.StatusCode)))
	}
	// Container checks already say it in a few words
	if strings.HasPrefix(check.ErrorMessage, "Container ") {
		return check.ErrorMessage
	}
	// So do scheduled jobs, in the first line
	if strings.HasPrefix(check.ErrorMessage, jobLate) || strings.HasPrefix(check.ErrorMessage, jobFailed) {
		reason, _, _ := strings.Cut(check.ErrorMessage, "\n")
		return reason
	}
	if reason, _, ok := strings.Cut(check.ErrorMessage, ":"); ok && strings.HasPrefix(reason, "Docker ") {
		return reason
	}
	// Leave out the quoted URL: a host name could look like one of the texts
	msg := strings.ToLower(quoted.ReplaceAllString(check.ErrorMessage, ""))
	for _, r := range failureReasons {
		for _, text := range r.texts {
			if strings.Contains(msg, text) {
				return r.reason
			}
		}
	}
	return "Check failed"
}

// lastFailureReason returns why the service's newest check failed, or "" when
// it passed or there is none
func lastFailureReason(db *gorm.DB, serviceID uuid.UUID) (string, error) {
	var check models.CheckResult
	if err := db.Where("service_id = ?", serviceID).
		Order("checked_at DESC").Limit(1).Find(&check).Error; err != nil || check.ID == uuid.Nil {
		return "", err
	}
	return FailureReason(check), nil
}
