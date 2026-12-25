package handlers

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// refusal is why a service can't be changed
type refusal struct {
	status int
	body   dto.ErrorResponse
}

func badRequest(what, why string) *refusal {
	return &refusal{http.StatusBadRequest, dto.ErrorResponse{Error: what, Message: why}}
}

// ChangeServices handles POST /api/admin/services/bulk: it changes or deletes
// several services at once, all of them or none
func (h *AdminHandler) ChangeServices(c *gin.Context) {
	var req dto.ChangeServicesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	change := dto.UpdateServiceRequest{
		AgentID: req.AgentID, AlsoFrom: req.AlsoFrom, CheckInterval: req.CheckInterval, Timeout: req.Timeout, Retries: req.Retries,
		FailureThreshold: req.FailureThreshold, IsPublic: req.IsPublic, GroupName: req.GroupName,
	}
	if empty := change == (dto.UpdateServiceRequest{}); empty != req.Delete {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "Say either what to change, or delete"})
		return
	}

	var svcs []models.Service
	if !h.load(c, "the services", h.db.Where("id IN ?", req.IDs).Order("name").Find(&svcs)) {
		return
	}
	found, inFile := map[string]bool{}, []string{}
	for _, svc := range svcs {
		found[svc.ID.String()] = true
		if svc.Source == models.SourceFile {
			inFile = append(inFile, svc.Name)
		}
	}
	for _, id := range req.IDs {
		if !found[id.String()] {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "One of the services is gone", Message: "Nothing was changed. Load the page again."})
			return
		}
	}
	if len(inFile) > 0 {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Set up in a file: " + strings.Join(inFile, ", "), Message: errInFile.Message})
		return
	}

	if req.Delete {
		if err := h.db.Transaction(func(tx *gorm.DB) error { return services.RemoveServices(tx, req.IDs) }); err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete the services"})
			return
		}
		log.Printf("🗑️  %d services were deleted at once", len(svcs))
		c.JSON(http.StatusOK, dto.ChangeServicesResponse{Deleted: len(svcs)})
		return
	}

	updates := make([]map[string]interface{}, len(svcs))
	for i, svc := range svcs {
		var refused *refusal
		if updates[i], refused = h.serviceUpdates(svc, fitting(svc, change)); refused != nil {
			refused.body.Error = svc.Name + ": " + refused.body.Error
			c.JSON(refused.status, refused.body)
			return
		}
	}
	changed := 0
	err := h.db.Transaction(func(tx *gorm.DB) error {
		for i, svc := range svcs {
			if len(updates[i]) == 0 {
				continue
			}
			changed++
			if err := services.ChangeService(tx, svc, updates[i], time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to change the services"})
		return
	}
	c.JSON(http.StatusOK, dto.ChangeServicesResponse{Changed: changed})
}

// fitting leaves out what a service doesn't have. A scheduled job isn't
// checked by anyone, and a container only by this server.
func fitting(svc models.Service, change dto.UpdateServiceRequest) dto.UpdateServiceRequest {
	if svc.Type == services.Heartbeat {
		return dto.UpdateServiceRequest{IsPublic: change.IsPublic, GroupName: change.GroupName}
	}
	if svc.Type == services.ContainerCheck {
		change.AlsoFrom = nil
	}
	return change
}
