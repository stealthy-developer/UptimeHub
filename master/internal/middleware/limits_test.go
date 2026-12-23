package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLimitBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(LimitBody(10))
	r.POST("/", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.String(http.StatusBadRequest, "%d bytes", len(body))
			return
		}
		c.Status(http.StatusOK)
	})
	do := func(body io.Reader) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", body))
		return w.Code
	}
	if code := do(strings.NewReader("0123456789")); code != http.StatusOK {
		t.Errorf("10 bytes: %d, want 200", code)
	}
	if code := do(strings.NewReader("0123456789+")); code != http.StatusRequestEntityTooLarge {
		t.Errorf("11 bytes: %d, want 413", code)
	}
	// Without a length up front
	if code := do(io.MultiReader(strings.NewReader("0123456789"), strings.NewReader("+"))); code != http.StatusBadRequest {
		t.Errorf("11 bytes in parts: %d, want them cut off", code)
	}
}

func TestSafeHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SafeHeaders())
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.GET("/api/admin/services", ok)
	r.GET("/api/status", ok)
	for path, cache := range map[string]string{"/api/admin/services": "no-store", "/api/status": ""} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if h := w.Header(); h.Get("Cache-Control") != cache || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: %v", path, h)
		}
	}
}

func TestCookieNamesDiffer(t *testing.T) {
	one, two := CookieName("session", "secret one"), CookieName("session", "secret two")
	if one == two {
		t.Error("two installations on one host share a cookie")
	}
	if CookieName("known", "secret one") == one {
		t.Error("two kinds of cookies share a name")
	}
	if strings.Contains(one, "secret") {
		t.Errorf("the name %s tells the secret", one)
	}
}
