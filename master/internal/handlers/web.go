package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
)

// WebPages answers every path that is not an API route with the web pages.
// Unknown API paths keep getting JSON.
func WebPages(pages http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		if path := c.Request.URL.Path; path == "/api" || strings.HasPrefix(path, "/api/") {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Not found"})
			return
		}
		c.Set("route", middleware.WebRoute)
		c.Status(http.StatusOK) // Gin presets 404 for paths without a route
		pages.ServeHTTP(c.Writer, c.Request)
	}
}
