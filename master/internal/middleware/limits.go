package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// LimitBody refuses requests whose body has more than most bytes, so that
// nobody can fill the memory
func LimitBody(most int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > most {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "The request is too big"})
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, most)
		}
		c.Next()
	}
}

// SafeHeaders tells browsers to take answers for what they are and to keep
// the addresses of admin pages to themselves. Answers of the admin API stay
// out of every cache: now that the session is in a cookie, a proxy can't see
// from the request that they are for one person.
func SafeHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "same-origin")
		if strings.HasPrefix(c.Request.URL.Path, adminPath+"/") {
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
	}
}
