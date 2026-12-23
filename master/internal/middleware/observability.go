package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
)

// RequestIDHeader carries a request's ID in and out.
const RequestIDHeader = "X-Request-ID"

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RequestID reuses a well-formed incoming X-Request-ID or creates one, puts
// it in the context ("request_id") and returns it in the response.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(RequestIDHeader)
		if !validRequestID.MatchString(id) {
			id = newRequestID()
		}
		c.Set("request_id", id)
		c.Header(RequestIDHeader, id)
		c.Next()
	}
}

func newRequestID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

// HTTPMetrics are the request metrics AccessLog records.
type HTTPMetrics struct {
	Requests *metrics.CounterVec
	Duration *metrics.HistogramVec
}

// NewHTTPMetrics registers the HTTP request metrics.
func NewHTTPMetrics(reg *metrics.Registry) *HTTPMetrics {
	return &HTTPMetrics{
		Requests: reg.NewCounterVec("uptimehub_http_requests_total",
			"HTTP requests handled, by method, route and status code.", "method", "route", "status"),
		Duration: reg.NewHistogramVec("uptimehub_http_request_duration_seconds",
			"HTTP request duration in seconds, by method and route.", metrics.DefaultLatencyBuckets, "method", "route"),
	}
}

// quietRoutes are probed often; they are logged at debug level unless they fail.
var quietRoutes = map[string]bool{"/health": true, "/livez": true, "/readyz": true, "/metrics": true, WebRoute: true, PingRoute: true, PingRoute + "/:result": true}

// WebRoute is the route recorded for the web pages and their files, which
// have no route pattern of their own. Handlers that serve them set it as
// "route" in the context.
const WebRoute = "web"

// PingRoute is where scheduled jobs report. The key in the address is a secret,
// so the log has the route instead.
const PingRoute = "/ping/:key"

// AccessLog writes one structured log line per request and records request
// metrics. Routes are the matched patterns (/api/status/:id), so metrics
// don't grow with every ID.
func AccessLog(m *HTTPMetrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		elapsed := time.Since(start)

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
			if c.GetString("route") == WebRoute {
				route = WebRoute
			}
		}
		status := c.Writer.Status()
		method := knownMethod(c.Request.Method)
		if m != nil {
			m.Requests.Inc(method, route, strconv.Itoa(status))
			m.Duration.Observe(elapsed.Seconds(), method, route)
		}

		path := c.Request.URL.Path
		if strings.HasPrefix(route, PingRoute) {
			path = route
		}
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case quietRoutes[route]:
			level = slog.LevelDebug
		}
		slog.Log(c.Request.Context(), level, "request",
			"request_id", logSafe(c.GetString("request_id")),
			"method", method,
			"route", logSafe(route),
			"path", logSafe(path),
			"status", status,
			"duration_ms", float64(elapsed.Microseconds())/1000,
			"bytes", c.Writer.Size(),
			"client_ip", logSafe(c.ClientIP()),
		)
	}
}

// knownMethod maps the request method to a fixed set, so a client sending
// made-up methods can't create new metric series or log values.
func knownMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return m
	}
	return "OTHER"
}

// maxLoggedPathLen caps how much of a client-supplied path goes in a log line.
const maxLoggedPathLen = 512

// logSafe removes line breaks from text that came from a request and caps its
// length, so it can't fake extra log lines with a plain-text log handler. The
// request ID and client IP are already validated, and the route is the matched
// pattern, but they go through it too so every request-derived field is treated
// the same way.
func logSafe(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	if len(s) > maxLoggedPathLen {
		s = s[:maxLoggedPathLen] + "..."
	}
	return s
}
