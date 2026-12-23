package middleware

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
)

// Admin roles. Admins can change anything; viewers can only read (and
// change their own password).
const (
	RoleAdmin  = "admin"
	RoleViewer = "viewer"
)

// ValidRole reports whether role is a known admin role.
func ValidRole(role string) bool {
	return role == RoleAdmin || role == RoleViewer
}

// JWTAuth lets signed-in people and API keys use the admin API. The admin
// pages are signed in by a cookie, everything else by the Authorization
// header. It loads the user on every request, so deleting a user, changing
// their role or changing their password takes effect immediately (tokens
// carry the user's token version).
func JWTAuth(db *gorm.DB, jwtSecret string) gin.HandlerFunc {
	cookie := CookieName("session", jwtSecret)
	return func(c *gin.Context) {
		var tokenString string
		if authHeader := c.GetHeader("Authorization"); authHeader != "" {
			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
			if tokenString == authHeader {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "Bearer token required"})
				c.Abort()
				return
			}
		} else {
			tokenString, _ = c.Cookie(cookie)
			if tokenString == "" {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "Please sign in", "message": "Scripts send an API key as Authorization: Bearer <key>."})
				c.Abort()
				return
			}
			if changesSomething(c.Request.Method) && !FromPage(c) {
				c.JSON(http.StatusForbidden, gin.H{"error": "This request didn't come from UptimeHub's own pages"})
				c.Abort()
				return
			}
			c.Set("session_cookie", true)
		}

		if strings.HasPrefix(tokenString, KeyPrefix) {
			apiKeyAuth(c, db, tokenString)
			return
		}

		user, err := SessionUser(db, jwtSecret, tokenString)
		if errors.Is(err, errNoDatabase) {
			unavailable(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			c.Abort()
			return
		}

		c.Set("admin_id", user.ID)
		c.Set("admin_email", user.Email)
		c.Set("admin_role", user.Role)
		c.Set("admin_user", user)
		c.Next()
	}
}

// sessionError is why a session is refused, as people see it
type sessionError string

func (e sessionError) Error() string { return string(e) }

const (
	errBadSession    sessionError = "Invalid or expired token"
	errInvalidClaims sessionError = "Invalid token claims"
	errUserGone      sessionError = "User no longer exists"
	errSignedOut     sessionError = "Session expired, please sign in again"
	errNoDatabase    sessionError = "The database doesn't answer"
)

// unavailable answers when nobody can say whether a session is good. A 401
// would send people to the sign-in page, where they can't sign in either.
func unavailable(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": errNoDatabase.Error(), "message": "Try again in a moment."})
}

// SessionUser returns the user a session token belongs to
func SessionUser(db *gorm.DB, jwtSecret, tokenString string) (*models.AdminUser, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(jwtSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !token.Valid {
		return nil, errBadSession
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errInvalidClaims
	}
	if aud, err := claims.GetAudience(); err != nil || len(aud) > 0 {
		return nil, errInvalidClaims // signed by this server, but for something else
	}
	sub, _ := claims["sub"].(string)
	userID, err := uuid.Parse(sub)
	if err != nil {
		return nil, errInvalidClaims
	}

	var user models.AdminUser
	if err := db.First(&user, "id = ?", userID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errUserGone
	} else if err != nil {
		return nil, errNoDatabase
	}
	// Tokens issued before token versions existed carry no "ver" and count
	// as version 0, which is every user's starting version.
	ver, _ := claims["ver"].(float64)
	if int(ver) != user.TokenVersion {
		return nil, errSignedOut
	}
	return &user, nil
}

// KeyPrefix starts every API key, which tells them from sessions and lets
// secret scanners find leaked ones
const KeyPrefix = "uhk_"

// apiKeyUsedEvery is how precisely an API key's last use is kept
const apiKeyUsedEvery = time.Minute

// apiKeyAuth signs a request in with an API key. The person who made the key
// is loaded every time too: the key can't do more than they can.
func apiKeyAuth(c *gin.Context, db *gorm.DB, presented string) {
	now := time.Now()
	var key models.APIKey
	err := db.Preload("User").Where("token = ?", security.HashToken(presented)).First(&key).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		unavailable(c)
		return
	}
	if err != nil || key.User == nil || (key.ExpiresAt != nil && !now.Before(*key.ExpiresAt)) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired API key"})
		c.Abort()
		return
	}
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= apiKeyUsedEvery {
		// Not worth failing the request for
		_ = db.Model(&models.APIKey{}).Where("id = ?", key.ID).Update("last_used_at", now).Error
	}

	role := RoleViewer
	if key.Role == RoleAdmin && key.User.Role == RoleAdmin {
		role = RoleAdmin
	}
	c.Set("admin_id", key.User.ID)
	c.Set("admin_email", key.User.Email)
	c.Set("admin_role", role)
	c.Set("admin_user", key.User)
	c.Set("api_key", key.ID)
	c.Next()
}

// PeopleOnly refuses API keys. It guards accounts, passwords and the keys
// themselves, so that a leaked key can't be turned into lasting access.
func PeopleOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, isKey := c.Get("api_key"); isKey {
			c.JSON(http.StatusForbidden, gin.H{"error": "API keys can't do this, sign in instead"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// AdminOnlyWrites lets viewers read but blocks every other method unless the
// user is an admin. Routes under /api/admin/me (own profile and password)
// are open to every signed-in user.
func AdminOnlyWrites() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !changesSomething(c.Request.Method) {
			c.Next()
			return
		}
		path := c.FullPath()
		if path == "/api/admin/me" || strings.HasPrefix(path, "/api/admin/me/") {
			c.Next()
			return
		}
		if role, _ := c.Get("admin_role"); role != RoleAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "This action needs the admin role"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// GenerateJWT creates a new JWT token for an admin user
func GenerateJWT(user *models.AdminUser, jwtSecret string) (string, error) {
	claims := jwt.MapClaims{
		"sub":   user.ID.String(),
		"email": user.Email,
		"name":  user.Name,
		"role":  user.Role,
		"ver":   user.TokenVersion,
		"exp":   time.Now().Add(SessionLasts).Unix(),
		"iat":   time.Now().Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(jwtSecret))
}

// AgentAuth validates agent bearer tokens
func AgentAuth(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authorization header required"})
			c.Abort()
			return
		}

		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		if tokenString == authHeader {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Bearer token required"})
			c.Abort()
			return
		}

		var agent models.Agent
		if err := db.Where("token = ? AND status != ?", security.HashToken(tokenString), "inactive").First(&agent).Error; err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or inactive agent token"})
			c.Abort()
			return
		}

		c.Set("agent_id", agent.ID)
		c.Set("agent", &agent)
		c.Next()
	}
}
