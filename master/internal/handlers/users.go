package handlers

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

const (
	minPasswordLength = 10
	maxPasswordBytes  = 72 // bcrypt ignores anything longer
)

var errLastAdmin = errors.New("at least one admin must remain")

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validatePassword applies the password policy.
func validatePassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPasswordLength {
		return errors.New("password must be at least 10 characters")
	}
	if len(pw) > maxPasswordBytes {
		return errors.New("password must be at most 72 bytes")
	}
	return nil
}

func userResponse(u *models.AdminUser) dto.AdminUserResponse {
	return dto.AdminUserResponse{
		ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt,
		SSO: u.SSOSubject != "", Password: u.PasswordHash != "",
	}
}

func currentUser(c *gin.Context) *models.AdminUser {
	if v, ok := c.Get("admin_user"); ok {
		if u, ok := v.(*models.AdminUser); ok {
			return u
		}
	}
	return nil
}

// Me handles GET /api/admin/me
func (h *AdminHandler) Me(c *gin.Context) {
	user := currentUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Not signed in"})
		return
	}
	c.JSON(http.StatusOK, dto.MeResponse{AdminUserResponse: userResponse(user), Version: h.version})
}

// renew gives the caller a new session after all of the user's sessions were
// ended: the page a cookie, a script a token. ok is false after an error.
func (h *AdminHandler) renew(c *gin.Context, user *models.AdminUser) (token string, ok bool) {
	var err error
	if middleware.UsesCookie(c) {
		err = h.signIn(c, user, "")
	} else {
		token, err = middleware.GenerateJWT(user, h.jwtSecret)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to generate token"})
		return "", false
	}
	return token, true
}

// SignOutOthers handles POST /api/admin/me/sign-out-others: every other
// session of this user ends at once
func (h *AdminHandler) SignOutOthers(c *gin.Context) {
	user := currentUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Not signed in"})
		return
	}
	user.TokenVersion++
	if err := h.db.Model(user).Update("token_version", user.TokenVersion).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to sign out the other sessions"})
		return
	}
	if token, ok := h.renew(c, user); ok {
		c.JSON(http.StatusOK, dto.ChangePasswordResponse{Message: "Your other sessions were signed out", Token: token})
	}
}

// ChangePassword handles PUT /api/admin/me/password. It signs out the user's
// other sessions and renews this one.
func (h *AdminHandler) ChangePassword(c *gin.Context) {
	user := currentUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "Not signed in"})
		return
	}

	var req dto.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	// Whoever finds a browser signed in may not guess the password either
	if blocked, _ := h.passwordChange.Blocked(user.ID.String()); blocked {
		c.JSON(http.StatusTooManyRequests, dto.ErrorResponse{Error: "Too many failed attempts, try again later"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.CurrentPassword)); err != nil {
		h.passwordChange.Fail(user.ID.String())
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Current password is wrong"})
		return
	}
	if err := validatePassword(req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid new password", Message: err.Error()})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to hash password"})
		return
	}
	user.PasswordHash = string(hash)
	user.TokenVersion++
	if err := h.db.Model(user).Updates(map[string]interface{}{
		"password_hash": user.PasswordHash,
		"token_version": user.TokenVersion,
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update password"})
		return
	}

	h.passwordChange.Reset(user.ID.String())
	if token, ok := h.renew(c, user); ok {
		c.JSON(http.StatusOK, dto.ChangePasswordResponse{Message: "Password changed", Token: token})
	}
}

// ListUsers handles GET /api/admin/users
func (h *AdminHandler) ListUsers(c *gin.Context) {
	var users []models.AdminUser
	if err := h.db.Order("created_at ASC").Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to fetch users"})
		return
	}
	out := make([]dto.AdminUserResponse, 0, len(users))
	for i := range users {
		out = append(out, userResponse(&users[i]))
	}
	c.JSON(http.StatusOK, out)
}

// CreateUser handles POST /api/admin/users
func (h *AdminHandler) CreateUser(c *gin.Context) {
	var req dto.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	if err := validatePassword(req.Password); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid password", Message: err.Error()})
		return
	}

	email := normalizeEmail(req.Email)
	var existing int64
	h.db.Model(&models.AdminUser{}).Where("LOWER(email) = ?", email).Count(&existing)
	if existing > 0 {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "A user with this email already exists"})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to hash password"})
		return
	}
	user := models.AdminUser{
		Email:        email,
		Name:         strings.TrimSpace(req.Name),
		Role:         req.Role,
		PasswordHash: string(hash),
	}
	if err := h.db.Create(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create user"})
		return
	}
	c.JSON(http.StatusCreated, userResponse(&user))
}

// UpdateUser handles PUT /api/admin/users/:id (name, role, password reset)
func (h *AdminHandler) UpdateUser(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid user ID"})
		return
	}
	var req dto.UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}

	var user models.AdminUser
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&user, "id = ?", id).Error; err != nil {
			return err
		}
		updates := map[string]interface{}{}
		if req.Name != nil {
			updates["name"] = strings.TrimSpace(*req.Name)
		}
		if req.Role != nil && *req.Role != user.Role {
			if user.Role == middleware.RoleAdmin {
				if err := ensureAnotherAdmin(tx, user.ID); err != nil {
					return err
				}
			}
			updates["role"] = *req.Role
			updates["token_version"] = user.TokenVersion + 1
		}
		if req.Password != nil {
			if err := validatePassword(*req.Password); err != nil {
				return badRequestError{err}
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			updates["password_hash"] = string(hash)
			updates["token_version"] = user.TokenVersion + 1
		}
		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&user).Updates(updates).Error; err != nil {
			return err
		}
		return tx.First(&user, "id = ?", id).Error
	})
	if !h.writeUserError(c, err) {
		return
	}
	c.JSON(http.StatusOK, userResponse(&user))
}

// DeleteUser handles DELETE /api/admin/users/:id
func (h *AdminHandler) DeleteUser(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid user ID"})
		return
	}
	if me := currentUser(c); me != nil && me.ID == id {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "You can't delete your own account"})
		return
	}

	err = h.db.Transaction(func(tx *gorm.DB) error {
		var user models.AdminUser
		if err := tx.First(&user, "id = ?", id).Error; err != nil {
			return err
		}
		if user.Role == middleware.RoleAdmin {
			if err := ensureAnotherAdmin(tx, user.ID); err != nil {
				return err
			}
		}
		// Hard delete, so the email can be used again
		return tx.Unscoped().Delete(&user).Error
	})
	if !h.writeUserError(c, err) {
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "User deleted"})
}

type badRequestError struct{ err error }

func (e badRequestError) Error() string { return e.err.Error() }

// ensureAnotherAdmin fails when userID is the only admin left.
func ensureAnotherAdmin(tx *gorm.DB, userID uuid.UUID) error {
	var others int64
	if err := tx.Model(&models.AdminUser{}).
		Where("role = ? AND id <> ?", middleware.RoleAdmin, userID).
		Count(&others).Error; err != nil {
		return err
	}
	if others == 0 {
		return errLastAdmin
	}
	return nil
}

// writeUserError writes the response for err and reports whether the caller
// should continue (err was nil).
func (h *AdminHandler) writeUserError(c *gin.Context, err error) bool {
	var bad badRequestError
	switch {
	case err == nil:
		return true
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "User not found"})
	case errors.Is(err, errLastAdmin):
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "At least one admin must remain"})
	case errors.As(err, &bad):
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: bad.Error()})
	default:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update user"})
	}
	return false
}
