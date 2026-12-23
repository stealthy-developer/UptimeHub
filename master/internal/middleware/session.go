package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// The admin pages keep their session in a cookie that no script can read, so
// a script that gets into a page can't take the session away. Scripts and
// pipelines send an API key (or a token from the sign-in) in the
// Authorization header instead.

const (
	// SessionLasts is how long somebody stays signed in
	SessionLasts = 24 * time.Hour

	// PageHeader has to come with every request that changes something and is
	// signed in by the cookie. A browser adds the cookie by itself, but only
	// lets UptimeHub's own pages, and those listed in CORS_ORIGINS, add a
	// header like this one. So no other page can act in somebody's name.
	PageHeader = "X-UptimeHub-Page"

	// adminPath is the only part of the address that gets the cookies
	adminPath = "/api/admin"
)

// CookieName returns the name of one of UptimeHub's cookies. Browsers share
// cookies between the ports of a host, so each installation has names of its
// own: two of them on one server, or behind kubectl port-forward, don't sign
// each other out.
func CookieName(kind, jwtSecret string) string {
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte("name of the cookies"))
	return "uptimehub_" + kind + "_" + hex.EncodeToString(mac.Sum(nil)[:4])
}

// SetCookie leaves a cookie that only the admin API gets, and only from
// UptimeHub's own pages. lasts below 0 removes it.
func SetCookie(c *gin.Context, name, value string, lasts time.Duration, https bool) {
	age := int(lasts.Seconds())
	if lasts < 0 {
		age = -1
	}
	//nolint:gosec // G124: Secure is set whenever the page came over https; with http the browser would drop the cookie
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: adminPath, MaxAge: age,
		HttpOnly: true, Secure: https, SameSite: http.SameSiteStrictMode,
	})
}

// SetSession signs the browser in
func SetSession(c *gin.Context, jwtSecret, token string, https bool) {
	SetCookie(c, CookieName("session", jwtSecret), token, SessionLasts, https)
}

// ClearSession signs the browser out
func ClearSession(c *gin.Context, jwtSecret string) {
	SetCookie(c, CookieName("session", jwtSecret), "", -1, IsHTTPS(c))
}

// IsHTTPS reports whether the browser opened UptimeHub over https, also
// behind a proxy. Browsers say so themselves in the Origin of a POST.
func IsHTTPS(c *gin.Context) bool {
	return c.Request.TLS != nil ||
		strings.HasPrefix(strings.ToLower(c.GetHeader("X-Forwarded-Proto")), "https") ||
		strings.HasPrefix(c.GetHeader("Origin"), "https://")
}

// FromPage reports whether the request is one that only a page of UptimeHub
// can send, see PageHeader
func FromPage(c *gin.Context) bool {
	return c.GetHeader(PageHeader) != ""
}

// UsesCookie reports whether the request was signed in by the cookie
func UsesCookie(c *gin.Context) bool {
	return c.GetBool("session_cookie")
}

// changesSomething is false for the methods that only read
func changesSomething(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}
