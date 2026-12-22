package handlers

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

type containersResponse struct {
	Connected bool                          `json:"connected"` // DOCKER_HOST is set
	Unwatched []services.UnwatchedContainer `json:"unwatched"`
}

// UnwatchedContainers handles GET /api/admin/containers: the running Docker
// containers that no service checks. docker is nil without DOCKER_HOST.
func UnwatchedContainers(docker *services.Docker) gin.HandlerFunc {
	return func(c *gin.Context) {
		answer := containersResponse{Connected: docker != nil, Unwatched: []services.UnwatchedContainer{}}
		if docker != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
			defer cancel()
			list, err := docker.Unwatched(ctx)
			if err != nil {
				log.Printf("⚠️  Listing Docker containers failed: %v", err)
				c.JSON(http.StatusBadGateway, dto.ErrorResponse{Error: "Docker did not answer", Message: err.Error()})
				return
			}
			answer.Unwatched = list
		}
		c.JSON(http.StatusOK, answer)
	}
}
