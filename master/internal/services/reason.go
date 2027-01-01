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

// trouble is the kind of thing that is wrong with a service. It decides what
// the description of an incident says, see incidentDescriptions.
type trouble int

const (
	checkFailed  trouble = iota // nobody knows more
	noAnswer                    // nothing came back
	errorAnswer                 // it answers, with a status code for an error
	otherContent                // it answers, without the text that has to be there
	oddAnswer                   // it answers, and it isn't what a working service says
	badCertificate
	badDNS
	badContainer
)

// failureReasons turns the agent's error text into a short reason. The first
// entry with a matching text wins, so the more specific ones come first.
var failureReasons = []struct {
	texts  []string
	reason string
	what   trouble
}{
	{[]string{"no such host", "server misbehaving", "dial tcp: lookup", "dns lookup failed"}, "DNS lookup failed", badDNS},
	{[]string{"certificate has expired"}, "TLS certificate expired", badCertificate},
	{[]string{"x509:", "tls: failed to verify certificate"}, "TLS certificate not trusted", badCertificate},
	{[]string{"server gave http response to https client"}, "Expected HTTPS, got plain HTTP", oddAnswer},
	{[]string{"connection refused"}, "Connection refused", noAnswer},
	{[]string{"connection reset"}, "Connection reset", noAnswer},
	{[]string{"no route to host", "network is unreachable", "host is down"}, "Host unreachable", noAnswer},
	{[]string{"timeout", "deadline exceeded", "timed out"}, "Timed out", noAnswer},
	{[]string{"too many redirects"}, "Too many redirects", oddAnswer},
	{[]string{"malformed http"}, "Not an HTTP answer", oddAnswer},
	{[]string{"tls:"}, "TLS connection failed", oddAnswer},
	{[]string{"eof"}, "Connection closed without an answer", noAnswer},
}

var quoted = regexp.MustCompile(`"[^"]*"`)

// FailureReason describes a failed check in a few words. It never contains
// the address that was checked, which is often internal to the cluster, so
// it can be used in alerts. The full error text stays in the admin UI.
func FailureReason(check models.CheckResult) string {
	reason, _ := explain(check)
	return reason
}

// explain returns why a check failed, and what kind of trouble that is
func explain(check models.CheckResult) (reason string, what trouble) {
	if check.IsUp {
		return "", checkFailed
	}
	begins := func(text string) bool { return strings.HasPrefix(check.ErrorMessage, text) }
	code := strings.TrimSpace(fmt.Sprintf("HTTP %d %s", check.StatusCode, http.StatusText(check.StatusCode)))
	switch {
	case begins(checker.TextMissing):
		return "The expected text is not on the page", otherContent
	case begins(checker.RecordMissing):
		return "The DNS record is gone", badDNS
	case begins(checker.RecordOther):
		return "The DNS record says something else", badDNS
	case begins(checker.PingNotAllowed):
		return "No pings can be sent from here", checkFailed
	case begins(checker.NotAccepted):
		return code + ", which is not accepted", oddAnswer
	case check.StatusCode >= 400:
		return code, errorAnswer
	case check.StatusCode >= 100:
		return code, oddAnswer
	// Container checks already say it in a few words
	case begins("Container "):
		return check.ErrorMessage, badContainer
	// So do scheduled jobs, in the first line
	case begins(jobLate), begins(jobFailed):
		reason, _, _ := strings.Cut(check.ErrorMessage, "\n")
		return reason, checkFailed // their incidents have words of their own
	}
	if reason, _, ok := strings.Cut(check.ErrorMessage, ":"); ok && strings.HasPrefix(reason, "Docker ") {
		return reason, checkFailed
	}
	reason, what = "Check failed", checkFailed
	// Leave out the quoted URL: a host name could look like one of the texts
	msg := strings.ToLower(quoted.ReplaceAllString(check.ErrorMessage, ""))
search:
	for _, r := range failureReasons {
		for _, text := range r.texts {
			if strings.Contains(msg, text) {
				reason, what = r.reason, r.what
				break search
			}
		}
	}
	if begins(checker.BrokenOff) {
		// It did answer, only not to the end
		if what = oddAnswer; reason != "Timed out" {
			reason = "The answer broke off"
		}
	}
	return reason, what
}

// lastCheck returns the service's newest check, an empty one when there is none
func lastCheck(db *gorm.DB, serviceID uuid.UUID) (models.CheckResult, error) {
	var check models.CheckResult
	err := db.Where("service_id = ?", serviceID).Order("checked_at DESC").Limit(1).Find(&check).Error
	return check, err
}
