package handlers

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// After too many wrong passwords an account takes no more of them for a
// while. Without an exception, anybody who knows an email address could keep
// its owner out that way. So a browser that somebody has signed in with is
// known: its attempts are counted by themselves.

const (
	knownBrowserLasts    = 180 * 24 * time.Hour
	knownBrowserAudience = "known-browser" // keeps these apart from sessions
)

type knownBrowserClaims struct {
	User    uuid.UUID `json:"user"`
	Version int       `json:"ver"` // signing out everywhere forgets browsers too
	jwt.RegisteredClaims
}

// knownBrowser returns the ID of the browser when this user has signed in
// with it before, and "" otherwise
func (h *AdminHandler) knownBrowser(c *gin.Context, user *models.AdminUser) string {
	kept, err := c.Cookie(middleware.CookieName("known", h.jwtSecret))
	if err != nil || user.ID == uuid.Nil {
		return ""
	}
	var claims knownBrowserClaims
	_, err = jwt.ParseWithClaims(kept, &claims, func(*jwt.Token) (interface{}, error) { return []byte(h.jwtSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience(knownBrowserAudience), jwt.WithExpirationRequired())
	if err != nil || claims.User != user.ID || claims.Version != user.TokenVersion {
		return ""
	}
	return claims.ID
}

// rememberBrowser makes the browser known. id is its ID when it already is.
func (h *AdminHandler) rememberBrowser(c *gin.Context, user *models.AdminUser, id string) error {
	if id == "" {
		id = uuid.NewString()
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, knownBrowserClaims{user.ID, user.TokenVersion, jwt.RegisteredClaims{
		ID:        id,
		Audience:  jwt.ClaimStrings{knownBrowserAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(knownBrowserLasts)),
	}}).SignedString([]byte(h.jwtSecret))
	if err != nil {
		return err
	}
	middleware.SetCookie(c, middleware.CookieName("known", h.jwtSecret), token, knownBrowserLasts, middleware.IsHTTPS(c))
	return nil
}

// signIn starts a session for the page that sent the request and makes its
// browser known
func (h *AdminHandler) signIn(c *gin.Context, user *models.AdminUser, browser string) error {
	token, err := middleware.GenerateJWT(user, h.jwtSecret)
	if err != nil {
		return err
	}
	if err := h.rememberBrowser(c, user, browser); err != nil {
		return err
	}
	middleware.SetSession(c, h.jwtSecret, token, middleware.IsHTTPS(c))
	return nil
}
