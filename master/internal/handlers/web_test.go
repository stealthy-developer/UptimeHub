package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/web"
)

func webRouter(t *testing.T, metricsToken string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	pages, err := web.NewFromFS(fstest.MapFS{
		"index.html":       {Data: []byte("status page")},
		"404.html":         {Data: []byte("no such page")},
		"admin/login.html": {Data: []byte("login")},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/api/status", func(c *gin.Context) { c.String(http.StatusOK, "api") })
	r.GET("/metrics", NewHealthHandler(nil, metrics.NewRegistry(), metricsToken).Metrics)
	r.NoRoute(WebPages(pages))
	return r
}

func TestWebPagesNextToTheAPI(t *testing.T) {
	r := webRouter(t, "")
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/", "status page", 200},
		{"/admin/login", "login", 200},
		{"/nope", "no such page", 404},
		{"/api/status", "api", 200},
		{"/api/nope", `{"error":"Not found"}`, 404},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body {
			t.Errorf("%s = %d %q, want %d %q", tc.path, w.Code, w.Body, tc.status, tc.body)
		}
	}
}

func TestMetricsStayBehindTheProxy(t *testing.T) {
	get := func(r *gin.Engine, headers map[string]string) int {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	open := webRouter(t, "")
	if code := get(open, nil); code != http.StatusOK {
		t.Errorf("straight from Prometheus: %d, want 200", code)
	}
	if code := get(open, map[string]string{"X-Forwarded-For": "203.0.113.9"}); code != http.StatusForbidden {
		t.Errorf("through a proxy without a token: %d, want 403", code)
	}

	protected := webRouter(t, "s3cret")
	if code := get(protected, map[string]string{"X-Forwarded-For": "203.0.113.9"}); code != http.StatusUnauthorized {
		t.Errorf("through a proxy with the wrong token: %d, want 401", code)
	}
	if code := get(protected, map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer s3cret"}); code != http.StatusOK {
		t.Errorf("through a proxy with the token: %d, want 200", code)
	}
}
