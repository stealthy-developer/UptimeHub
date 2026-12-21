package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
)

func TestRequestIDAndAccessLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := metrics.NewRegistry()
	r := gin.New()
	r.Use(RequestID(), AccessLog(NewHTTPMetrics(reg)))
	r.GET("/api/status/:id", func(c *gin.Context) { c.String(http.StatusOK, c.GetString("request_id")) })

	// A valid incoming ID is kept
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/status/123", nil)
	req.Header.Set(RequestIDHeader, "abc-123")
	r.ServeHTTP(w, req)
	if got := w.Header().Get(RequestIDHeader); got != "abc-123" || w.Body.String() != "abc-123" {
		t.Fatalf("request id not kept: header %q body %q", got, w.Body.String())
	}

	// An invalid one is replaced
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/status/456", nil)
	req.Header.Set(RequestIDHeader, "bad id with spaces")
	r.ServeHTTP(w, req)
	if got := w.Header().Get(RequestIDHeader); got == "" || strings.Contains(got, " ") {
		t.Fatalf("invalid request id not replaced: %q", got)
	}

	// Unknown routes are grouped, so metrics don't grow per path
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nope", nil))

	var b strings.Builder
	reg.Render(&b)
	out := b.String()
	for _, want := range []string{
		`uptimehub_http_requests_total{method="GET",route="/api/status/:id",status="200"} 2`,
		`uptimehub_http_requests_total{method="GET",route="unmatched",status="404"} 1`,
		`uptimehub_http_request_duration_seconds_count{method="GET",route="/api/status/:id"} 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q:\n%s", want, out)
		}
	}
}

func TestLogSafeAndKnownMethod(t *testing.T) {
	if got := logSafe("/api\n/fake\r line"); got != "/api/fake line" {
		t.Errorf("logSafe removed line breaks wrong: %q", got)
	}
	long := strings.Repeat("a", maxLoggedPathLen+10)
	if got := logSafe(long); len(got) != maxLoggedPathLen+3 {
		t.Errorf("logSafe length = %d, want %d", len(got), maxLoggedPathLen+3)
	}
	if got := knownMethod(http.MethodPatch); got != http.MethodPatch {
		t.Errorf("knownMethod(PATCH) = %q", got)
	}
	if got := knownMethod("FOO123"); got != "OTHER" {
		t.Errorf("knownMethod(FOO123) = %q, want OTHER", got)
	}
}
