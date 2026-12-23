package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS("http://localhost:3000, https://status.example.com"))
	r.POST("/api/admin/login", func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(method, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://10.0.0.5:8080/api/admin/login", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if method == http.MethodOptions {
			req.Header.Set("Access-Control-Request-Method", "POST")
			req.Header.Set("Access-Control-Request-Headers", "authorization")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := do(http.MethodPost, "https://status.example.com"); w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "https://status.example.com" {
		t.Errorf("listed origin: %d %v", w.Code, w.Header())
	}
	if w := do(http.MethodOptions, "https://status.example.com"); w.Code != http.StatusNoContent {
		t.Errorf("listed origin's preflight: %d, want 204", w.Code)
	}
	// The master's own pages, opened at an address nobody listed
	if w := do(http.MethodPost, "https://uptime.internal"); w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("unlisted origin: %d %v, want 200 without CORS headers", w.Code, w.Header())
	}
	// A foreign page gets no permission to send the session
	if w := do(http.MethodOptions, "https://evil.example"); w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Headers") != "" {
		t.Errorf("foreign preflight was allowed: %v", w.Header())
	}
}

// Nothing is allowed unless somebody asks for it
func TestNoCORSByDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS(" , "))
	r.POST("/api/admin/login", func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodPost, "/api/admin/login", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("without CORS_ORIGINS: %d %v", w.Code, w.Header())
	}
}
