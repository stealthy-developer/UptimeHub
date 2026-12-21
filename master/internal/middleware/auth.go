package middleware

import (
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

// JWTAuth validates JWT tokens for admin endpoints. It loads the user on
// every request, so deleting a user, changing their role or changing their
// password takes effect immediately (tokens carry the user's token version).
func JWTAuth(db *gorm.DB, jwtSecret string) gin.HandlerFunc {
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

		token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrSignatureInvalid
			}
			return []byte(jwtSecret), nil
		}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))

		if err != nil || !token.Valid {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token claims"})
			c.Abort()
			return
		}

		sub, _ := claims["sub"].(string)
		userID, err := uuid.Parse(sub)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token claims"})
			c.Abort()
			return
		}

		var user models.AdminUser
		if err := db.First(&user, "id = ?", userID).Error; err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "User no longer exists"})
			c.Abort()
			return
		}

		// Tokens issued before token versions existed carry no "ver" and
		// count as version 0, which is every user's starting version.
		ver, _ := claims["ver"].(float64)
		if int(ver) != user.TokenVersion {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Session expired, please sign in again"})
			c.Abort()
			return
		}

		c.Set("admin_id", user.ID)
		c.Set("admin_email", user.Email)
		c.Set("admin_role", user.Role)
		c.Set("admin_user", &user)
		c.Next()
	}
}

// AdminOnlyWrites lets viewers read but blocks every other method unless the
// user is an admin. Routes under /api/admin/me (own profile and password)
// are open to every signed-in user.
func AdminOnlyWrites() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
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
		"exp":   time.Now().Add(24 * time.Hour).Unix(),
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
