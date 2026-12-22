package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
)

func apiKeyResponse(k *models.APIKey) dto.APIKeyResponse {
	out := dto.APIKeyResponse{APIKey: *k}
	if k.User != nil {
		out.CreatedBy = k.User.Email
	}
	return out
}

// ListAPIKeys handles GET /api/admin/api-keys
func (h *AdminHandler) ListAPIKeys(c *gin.Context) {
	var keys []models.APIKey
	if err := h.db.Preload("User").Order("created_at DESC").Find(&keys).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load API keys"})
		return
	}
	out := make([]dto.APIKeyResponse, 0, len(keys))
	for i := range keys {
		out = append(out, apiKeyResponse(&keys[i]))
	}
	c.JSON(http.StatusOK, out)
}

// CreateAPIKey handles POST /api/admin/api-keys. The key itself is only part
// of this response.
func (h *AdminHandler) CreateAPIKey(c *gin.Context) {
	user := currentUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Not signed in"})
		return
	}
	var req dto.CreateAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Give the key a name"})
		return
	}

	random, err := generateToken(32)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create the key"})
		return
	}
	token := middleware.APIKeyPrefix + random
	key := models.APIKey{
		Name:   name,
		Token:  security.HashToken(token),
		Hint:   token[:len(middleware.APIKeyPrefix)+6],
		Role:   req.Role,
		UserID: user.ID,
	}
	if req.ExpiresInDays > 0 {
		at := time.Now().AddDate(0, 0, req.ExpiresInDays)
		key.ExpiresAt = &at
	}
	if err := h.db.Create(&key).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create the key"})
		return
	}
	key.User = user
	out := apiKeyResponse(&key)
	out.Token = token
	c.JSON(http.StatusCreated, out)
}

// DeleteAPIKey handles DELETE /api/admin/api-keys/:id. The key stops working
// at once.
func (h *AdminHandler) DeleteAPIKey(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid key ID"})
		return
	}
	res := h.db.Delete(&models.APIKey{}, "id = ?", id)
	switch {
	case res.Error != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete the key"})
	case res.RowsAffected == 0:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "API key not found"})
	default:
		c.JSON(http.StatusOK, dto.SuccessResponse{Message: "API key deleted"})
	}
}
