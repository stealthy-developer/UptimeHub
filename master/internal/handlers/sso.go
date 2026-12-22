package handlers

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/sso"
)

const (
	ssoPath          = "/api/admin/sso"
	ssoAttemptCookie = "uptimehub_sso_attempt"
	ssoSessionCookie = "uptimehub_sso_session"
	ssoAttemptLasts  = 10 * time.Minute
	ssoSessionLasts  = time.Minute
)

// SSOSettings says who may come in with single sign-on, and as what
type SSOSettings struct {
	Name         string // on the button, such as "Google"
	AdminGroups  []string
	ViewerGroups []string
	// DefaultRole is for people who are in none of the groups. Empty lets
	// only those in who already have an account.
	DefaultRole string
	// TrustEmail believes an address that the provider doesn't call verified
	TrustEmail bool
	// NoPasswords turns signing in with a password off
	NoPasswords bool
	Secure      bool // UptimeHub is opened over https
}

// SSOHandler signs people in with a company login
type SSOHandler struct {
	db        *gorm.DB
	jwtSecret string
	provider  *sso.Provider // nil when it is not set up
	settings  SSOSettings
}

// NewSSOHandler creates a new SSOHandler. Without a provider it only tells
// the sign-in page that there is none.
func NewSSOHandler(db *gorm.DB, jwtSecret string, provider *sso.Provider, settings SSOSettings) *SSOHandler {
	return &SSOHandler{db: db, jwtSecret: jwtSecret, provider: provider, settings: settings}
}

// Options handles GET /api/admin/sso: the ways to sign in, for the sign-in page
func (h *SSOHandler) Options(c *gin.Context) {
	out := dto.SignInOptions{Password: true}
	if h.provider != nil {
		out.SSO, out.Password = h.settings.Name, !h.settings.NoPasswords
	}
	c.JSON(http.StatusOK, out)
}

// Start handles GET /api/admin/sso/start. The browser goes on to the provider.
func (h *SSOHandler) Start(c *gin.Context) {
	if h.provider == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Single sign-on is not set up"})
		return
	}
	attempt, err := sso.NewAttempt()
	if err != nil {
		h.fail(c, "failed", err)
		return
	}
	address, err := h.provider.SignInURL(c.Request.Context(), attempt)
	if err != nil {
		h.fail(c, "failed", err)
		return
	}
	kept, err := h.seal(attempt)
	if err != nil {
		h.fail(c, "failed", err)
		return
	}
	h.setCookie(c, ssoAttemptCookie, kept, ssoAttemptLasts)
	c.Redirect(http.StatusFound, address)
}

// Callback handles GET /api/admin/sso/callback, where the provider sends the
// browser back to
func (h *SSOHandler) Callback(c *gin.Context) {
	if h.provider == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Single sign-on is not set up"})
		return
	}
	kept, _ := c.Cookie(ssoAttemptCookie)
	h.setCookie(c, ssoAttemptCookie, "", -1) // for one use only
	attempt, err := h.open(kept)
	if err != nil || !attempt.SameState(c.Query("state")) {
		h.fail(c, "expired", errors.New("no sign-in was started in this browser, or too long ago"))
		return
	}
	if problem := c.Query("error"); problem != "" {
		h.fail(c, "refused", errors.New(problem+" "+c.Query("error_description")))
		return
	}
	who, err := h.provider.Finish(c.Request.Context(), attempt, c.Query("code"))
	if err != nil {
		h.fail(c, "failed", err)
		return
	}
	user, err := h.account(who)
	switch {
	case errors.Is(err, errNoAccount):
		h.fail(c, "no_account", err)
		return
	case errors.Is(err, errEmailNotVerified):
		h.fail(c, "unverified", err)
		return
	case err != nil:
		h.fail(c, "failed", err)
		return
	}
	token, err := middleware.GenerateJWT(user, h.jwtSecret)
	if err != nil {
		h.fail(c, "failed", err)
		return
	}
	// The page picks the session up from the cookie, which keeps it out of
	// the address, and so out of the browser's history and of logs
	h.setCookie(c, ssoSessionCookie, token, ssoSessionLasts)
	c.Redirect(http.StatusFound, "/admin/login?sso=done")
}

// Finish handles POST /api/admin/sso/finish: the sign-in page gets the session
func (h *SSOHandler) Finish(c *gin.Context) {
	token, _ := c.Cookie(ssoSessionCookie)
	h.setCookie(c, ssoSessionCookie, "", -1)
	user, err := middleware.SessionUser(h.db, h.jwtSecret, token)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Please sign in again"})
		return
	}
	c.JSON(http.StatusOK, dto.AdminLoginResponse{Token: token, Name: user.Name, Email: user.Email, Role: user.Role})
}

// fail sends the browser to the sign-in page, which has a sentence for each
// code. The details are for whoever set it up, in the log.
func (h *SSOHandler) fail(c *gin.Context, code string, err error) {
	log.Printf("⚠️  Single sign-on failed (%s): %q", code, err.Error())
	c.Redirect(http.StatusFound, "/admin/login?sso="+url.QueryEscape(code))
}

func (h *SSOHandler) setCookie(c *gin.Context, name, value string, lasts time.Duration) {
	age := int(lasts.Seconds())
	if lasts < 0 {
		age = -1
	}
	//nolint:gosec // Secure is set whenever PUBLIC_URL is https; with http the browser would drop the cookie
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: ssoPath, MaxAge: age,
		HttpOnly: true, Secure: h.settings.Secure, SameSite: http.SameSiteLaxMode,
	})
}

type attemptClaims struct {
	sso.Attempt
	jwt.RegisteredClaims
}

// attemptAudience keeps these apart from sessions, which have no audience
const attemptAudience = "sso-attempt"

// seal signs an attempt, so that the browser can keep it but not make one up
func (h *SSOHandler) seal(a sso.Attempt) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, attemptClaims{a, jwt.RegisteredClaims{
		Audience:  jwt.ClaimStrings{attemptAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(ssoAttemptLasts)),
	}}).SignedString([]byte(h.jwtSecret))
}

func (h *SSOHandler) open(kept string) (sso.Attempt, error) {
	var claims attemptClaims
	_, err := jwt.ParseWithClaims(kept, &claims, func(*jwt.Token) (interface{}, error) { return []byte(h.jwtSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience(attemptAudience), jwt.WithExpirationRequired())
	return claims.Attempt, err
}

var (
	errNoAccount        = errors.New("this person has no account here")
	errEmailNotVerified = errors.New("the provider doesn't say that the email address is verified")
)

// role returns what the person's groups make them. known is false when the
// groups say nothing about them.
func (h *SSOHandler) role(who *sso.Identity) (role string, known bool) {
	in := func(groups []string) bool {
		return slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(who.Groups, g) })
	}
	switch {
	case in(h.settings.AdminGroups):
		return middleware.RoleAdmin, true
	case in(h.settings.ViewerGroups):
		return middleware.RoleViewer, true
	}
	return h.settings.DefaultRole, false
}

// account finds or makes the account of who signed in
func (h *SSOHandler) account(who *sso.Identity) (*models.AdminUser, error) {
	role, known := h.role(who)
	usesGroups := len(h.settings.AdminGroups)+len(h.settings.ViewerGroups) > 0
	var user models.AdminUser
	err := h.db.Transaction(func(tx *gorm.DB) error {
		err := tx.Where("sso_subject = ?", who.Subject).First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return h.link(tx, who, role, &user)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if !usesGroups {
		return &user, nil // roles are given in the admin UI
	}
	// With groups the provider has the last word, except on accounts that
	// were made here and that its groups say nothing about
	follow := known || user.PasswordHash == ""
	if follow && role == "" {
		return nil, errNoAccount // left all the groups
	}
	if follow && role != user.Role {
		if err := h.changeRole(&user, role); err != nil {
			return nil, err
		}
	}
	return &user, nil
}

// link connects somebody who signs in this way for the first time to the
// account with their email address, or makes one
func (h *SSOHandler) link(tx *gorm.DB, who *sso.Identity, role string, user *models.AdminUser) error {
	// Whoever can claim an address can take over its account
	if who.Email == "" || (!who.EmailVerified && !h.settings.TrustEmail) {
		return errEmailNotVerified
	}
	err := tx.Where("LOWER(email) = ?", who.Email).First(user).Error
	switch {
	case err == nil && user.SSOSubject != "":
		return errNoAccount // it belongs to somebody else at the provider
	case err == nil:
		user.SSOSubject = who.Subject
		return tx.Model(user).Update("sso_subject", who.Subject).Error
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return err
	case role == "":
		return errNoAccount
	}
	name := strings.TrimSpace(who.Name)
	if name == "" {
		name = who.Email
	}
	*user = models.AdminUser{Email: who.Email, Name: name, Role: role, SSOSubject: who.Subject}
	return tx.Create(user).Error
}

// changeRole follows a change of groups. The last admin stays one.
func (h *SSOHandler) changeRole(user *models.AdminUser, role string) error {
	return h.db.Transaction(func(tx *gorm.DB) error {
		if user.Role == middleware.RoleAdmin {
			if err := ensureAnotherAdmin(tx, user.ID); errors.Is(err, errLastAdmin) {
				log.Printf("⚠️  %q stays an admin, because there is no other", user.Email)
				return nil
			} else if err != nil {
				return err
			}
		}
		user.Role = role
		user.TokenVersion++
		return tx.Model(user).Updates(map[string]interface{}{"role": role, "token_version": user.TokenVersion}).Error
	})
}
