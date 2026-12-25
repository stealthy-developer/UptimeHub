package checker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// CheckResult holds the result of a single health check
type CheckResult struct {
	ServiceID    string
	URL          string
	StatusCode   int
	ResponseTime int // milliseconds
	IsUp         bool
	ErrorMessage string
	CheckedAt    time.Time

	// CertExpiresAt is when the TLS certificate of an https address runs out
	CertExpiresAt *time.Time

	// Unclear is set when nobody can tell whether the service is up, because
	// the checking server has lost its own connection, see package internet,
	// or may not send pings
	Unclear bool

	// timedOut is set when the attempt failed because the timeout ran out
	timedOut bool
}

// Target represents an endpoint to be health-checked
type Target struct {
	ServiceID        string
	Type             string
	URL              string
	Interval         time.Duration
	Timeout          time.Duration
	Retries          int
	FailureThreshold int

	// For http: a text the page must have, the status codes that count as up
	// ("200-299, 401"; empty for 200 to 399) and headers to send
	Text        string
	StatusCodes string
	Headers     map[string]string

	// Record is the type of DNS record, for DNS. Text is then what the record
	// must say.
	Record string
}

// retryPause is the pause between attempts of one check. It is short on
// purpose: retries only filter out brief blips, while the master's failure
// threshold decides when a service is down.
var retryPause = time.Second

// reconnectAfter is how often kept connections are closed. A server shows its
// certificate only when a connection begins, so a new one, or one that ran
// out, would never be noticed on a connection that stays open.
const reconnectAfter = 10 * time.Minute

// Checker performs HTTP health checks
type Checker struct {
	client *http.Client
	dns    resolver

	mu        sync.Mutex
	reconnect time.Time // when kept connections are closed next
}

// NewChecker creates a new Checker
func NewChecker(defaultTimeout time.Duration) *Checker {
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: false,
		},
	}

	return &Checker{
		reconnect: time.Now().Add(reconnectAfter),
		dns:       net.DefaultResolver,
		client: &http.Client{
			Timeout:   defaultTimeout,
			Transport: transport,
		},
	}
}

// CheckAll runs health checks for all targets concurrently
func (c *Checker) CheckAll(ctx context.Context, targets []Target) []CheckResult {
	var wg sync.WaitGroup
	results := make([]CheckResult, len(targets))

	for i, target := range targets {
		wg.Add(1)
		go func(idx int, t Target) {
			defer wg.Done()
			results[idx] = c.checkWithRetries(ctx, t)
		}(i, target)
	}

	wg.Wait()
	return results
}

// Check runs one health check for a target, with retries
func (c *Checker) Check(ctx context.Context, target Target) CheckResult {
	return c.checkWithRetries(ctx, target)
}

// checkWithRetries performs a health check with up to target.Retries
// attempts. A failed attempt is retried after a short pause, except when it
// timed out: waiting the full timeout again would only delay the result.
func (c *Checker) checkWithRetries(ctx context.Context, target Target) CheckResult {
	attempts := target.Retries
	if attempts < 1 {
		attempts = 1
	}

	var lastResult CheckResult

	for attempt := 0; attempt < attempts; attempt++ {
		lastResult = c.check(ctx, target)

		if lastResult.IsUp || lastResult.timedOut || lastResult.Unclear {
			break
		}

		if attempt < attempts-1 {
			select {
			case <-ctx.Done():
				lastResult.ErrorMessage = "context cancelled"
				return lastResult
			case <-time.After(retryPause):
			}
		}
	}

	if !lastResult.IsUp {
		log.Printf("❌ Health check failed: %s — %s", target.URL, lastResult.ErrorMessage)
	}
	return lastResult
}

// check performs a single health check
func (c *Checker) check(ctx context.Context, target Target) CheckResult {
	switch target.Type {
	case "tcp":
		return c.checkTCP(ctx, target)
	case DNS:
		return c.checkDNS(ctx, target)
	case Ping:
		return c.checkPing(ctx, target)
	}
	return c.checkHTTP(ctx, target)
}

// checkTCP performs a raw TCP port check
func (c *Checker) checkTCP(ctx context.Context, target Target) CheckResult {
	result := CheckResult{
		ServiceID: target.ServiceID,
		URL:       target.URL,
		CheckedAt: time.Now().UTC(),
	}

	timeout := target.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	start := time.Now()

	// Create a dialer with timeout
	dialer := net.Dialer{Timeout: timeout}

	// DialContext allows the connection attempt to be cancelled via context
	conn, err := dialer.DialContext(ctx, "tcp", target.URL)
	elapsed := time.Since(start)

	result.ResponseTime = int(elapsed.Milliseconds())

	if err != nil {
		result.IsUp = false
		result.ErrorMessage = fmt.Sprintf("TCP connection failed: %v", err)
		result.timedOut = isTimeout(err)
		return result
	}

	defer conn.Close()
	result.IsUp = true
	result.StatusCode = 200 // Mock status code for TCP success

	return result
}

// closeOldConnections closes kept connections every reconnectAfter
func (c *Checker) closeOldConnections(now time.Time) {
	c.mu.Lock()
	due := now.After(c.reconnect)
	if due {
		c.reconnect = now.Add(reconnectAfter)
	}
	c.mu.Unlock()
	if due {
		c.client.CloseIdleConnections()
	}
}

// checkHTTP performs a single HTTP health check
func (c *Checker) checkHTTP(ctx context.Context, target Target) CheckResult {
	result := CheckResult{
		ServiceID: target.ServiceID,
		URL:       target.URL,
		CheckedAt: time.Now().UTC(),
	}

	c.closeOldConnections(result.CheckedAt)

	codes, err := parseCodes(target.StatusCodes)
	if err != nil {
		result.ErrorMessage = err.Error()
		return result
	}

	client := &http.Client{
		Timeout:       c.client.Timeout,
		Transport:     c.client.Transport,
		CheckRedirect: followRedirects(target, codes),
	}
	if target.Timeout > 0 {
		client.Timeout = target.Timeout
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		result.IsUp = false
		result.ErrorMessage = fmt.Sprintf("failed to create request: %v", err)
		return result
	}

	req.Header.Set("User-Agent", "UptimeHub-Agent/1.0")
	setHeaders(req, target.Headers)

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)

	result.ResponseTime = int(elapsed.Milliseconds())

	if err != nil {
		result.IsUp = false
		result.ErrorMessage = fmt.Sprintf("request failed: %v", err)
		result.timedOut = isTimeout(err)
		return result
	}
	defer resp.Body.Close()

	result.StatusCode = resp.StatusCode
	result.IsUp = accepts(codes, resp.StatusCode)
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		expires := resp.TLS.PeerCertificates[0].NotAfter.UTC()
		result.CertExpiresAt = &expires
	}

	switch {
	case !result.IsUp && resp.StatusCode < 400:
		result.ErrorMessage = fmt.Sprintf("%s: %d", NotAccepted, resp.StatusCode)
	case !result.IsUp:
		result.ErrorMessage = fmt.Sprintf("unhealthy status code: %d", resp.StatusCode)
	case target.Text != "":
		problem, err := findText(resp.Body, target.Text)
		if err != nil {
			problem = fmt.Sprintf("reading the page failed: %v", err)
			result.StatusCode = 0 // the answer didn't arrive whole
			result.timedOut = isTimeout(err)
		}
		result.IsUp, result.ErrorMessage = problem == "", problem
	}

	return result
}

// isTimeout reports whether err is a network timeout
func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
