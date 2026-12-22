package middleware

import (
	"slices"
	"strings"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORS lets pages on the given origins (comma-separated) call the API.
//
// Requests from any other origin get no CORS headers, so browsers keep the
// answer from that page. They are not refused, because a request from the
// master's own pages looks the same behind a proxy that changes the Host
// header. That is safe: the API reads the session from the Authorization
// header, which a foreign page can't send without those headers.
func CORS(origins string) gin.HandlerFunc {
	allowedOrigins := strings.Split(origins, ",")
	for i := range allowedOrigins {
		allowedOrigins[i] = strings.TrimSpace(allowedOrigins[i])
	}

	handler := cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "Accept"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	})
	return func(c *gin.Context) {
		if slices.Contains(allowedOrigins, "*") || slices.Contains(allowedOrigins, c.GetHeader("Origin")) {
			handler(c)
		}
	}
}
