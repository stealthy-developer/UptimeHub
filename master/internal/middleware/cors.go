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
// header. That is safe: a request that changes something needs an
// Authorization header or PageHeader, and a foreign page can't send either
// without those headers.
func CORS(origins string) gin.HandlerFunc {
	var allowedOrigins []string
	for _, origin := range strings.Split(origins, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			allowedOrigins = append(allowedOrigins, origin)
		}
	}
	if len(allowedOrigins) == 0 {
		return func(c *gin.Context) { c.Next() }
	}

	handler := cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "Accept", PageHeader},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	})
	return func(c *gin.Context) {
		if slices.Contains(allowedOrigins, "*") || slices.Contains(allowedOrigins, c.GetHeader("Origin")) {
			handler(c)
		}
	}
}
