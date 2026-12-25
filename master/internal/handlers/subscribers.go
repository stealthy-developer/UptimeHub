package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/ratelimit"
	"github.com/stealthy-developer/UptimeHub/master/internal/visitors"
)

// subscribersShown is how many addresses the admin lists
const subscribersShown = 1000

// SubscriberHandler handles news by email for the status page's visitors
type SubscriberHandler struct {
	db       *gorm.DB
	visitors *visitors.Service // nil without a mail server

	// Signing up sends an email to an address that anybody may type, so
	// there is a limit for each visitor, and one for all of them together
	byIP *ratelimit.Limiter
	all  *ratelimit.Limiter
}

// NewSubscriberHandler creates a new SubscriberHandler. service is nil when
// there is no mail server.
func NewSubscriberHandler(db *gorm.DB, service *visitors.Service) *SubscriberHandler {
	return &SubscriberHandler{db: db, visitors: service, byIP: ratelimit.New(10, time.Hour), all: ratelimit.New(300, time.Hour)}
}

// off answers when there is no mail server, and reports whether it did
func (h *SubscriberHandler) off(c *gin.Context) bool {
	if h.visitors != nil {
		return false
	}
	c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "This status page doesn't send emails"})
	return true
}

// Subscribe handles POST /api/subscribers. The answer is the same for every
// address, whether it has signed up before or not.
func (h *SubscriberHandler) Subscribe(c *gin.Context) {
	if h.off(c) {
		return
	}
	if !middleware.FromPage(c) {
		c.JSON(http.StatusForbidden, errNotOurPage)
		return
	}
	var req dto.SubscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Please enter your email address"})
		return
	}
	email, err := mail.Address(req.Email)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Please check the address", Message: err.Error()})
		return
	}
	for _, l := range []loginLimit{{h.byIP, c.ClientIP()}, {h.all, "all"}} {
		if blocked, wait := l.limiter.Blocked(l.key); blocked {
			c.Header("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			c.JSON(http.StatusTooManyRequests, dto.ErrorResponse{Error: "Too many people are signing up right now", Message: "Please try again later."})
			return
		}
	}
	h.byIP.Fail(c.ClientIP())
	h.all.Fail("all")

	if err := h.visitors.Subscribe(email, req.Language, time.Now()); errors.Is(err, visitors.ErrBusy) {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "Too many people are signing up right now", Message: "Please try again later."})
		return
	} else if err != nil {
		log.Printf("⚠️  Signing a visitor up for emails failed: %v", err)
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Signing up failed", Message: "Please try again later."})
		return
	}
	c.JSON(http.StatusAccepted, dto.SuccessResponse{Message: "Please open the link that we sent you"})
}

// Confirm handles POST /api/subscribers/confirm
func (h *SubscriberHandler) Confirm(c *gin.Context) {
	if h.off(c) {
		return
	}
	var req dto.SubscriberToken
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "The link is not complete"})
		return
	}
	switch ok, err := h.visitors.Confirm(req.Token, time.Now()); {
	case err != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Confirming failed", Message: "Please try again later."})
	case !ok:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "This link doesn't work any more", Message: "Please sign up again on the status page."})
	default:
		c.JSON(http.StatusOK, dto.SuccessResponse{Message: "You will get news by email"})
	}
}

// Unsubscribe handles POST /api/subscribers/unsubscribe. The page sends the
// token as JSON. Mail programs with an unsubscribe button of their own send a
// form to the address in the List-Unsubscribe header, which ends in ?token=.
func (h *SubscriberHandler) Unsubscribe(c *gin.Context) {
	if h.off(c) {
		return
	}
	req := dto.SubscriberToken{Token: c.Query("token")}
	if req.Token == "" {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "The link is not complete"})
			return
		}
	}
	if err := h.visitors.Unsubscribe(req.Token); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Unsubscribing failed", Message: "Please try again later."})
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "You won't get any more emails, and your address is deleted"})
}

// ─── For the team ───────────────────────────────────────────────────

// List handles GET /api/admin/subscribers: how sending goes and, for admins,
// who has signed up
func (h *SubscriberHandler) List(c *gin.Context) {
	out := dto.SubscribersResponse{Subscribers: []models.Subscriber{}}
	if h.visitors == nil {
		c.JSON(http.StatusOK, out)
		return
	}
	state, err := h.visitors.State()
	if err == nil && c.GetString("admin_role") == middleware.RoleAdmin {
		err = h.db.Where("confirmed_at IS NOT NULL").Order("created_at DESC").Limit(subscribersShown).Find(&out.Subscribers).Error
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the subscribers"})
		return
	}
	out.Enabled, out.State = true, &state
	c.JSON(http.StatusOK, out)
}

// Delete handles DELETE /api/admin/subscribers/:id, for people who ask the
// team instead of pressing the link
func (h *SubscriberHandler) Delete(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid subscriber ID"})
		return
	}
	res := h.db.Delete(&models.Subscriber{}, "id = ?", id)
	switch {
	case res.Error != nil:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove the address"})
	case res.RowsAffected == 0:
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "This address is not there any more"})
	default:
		c.JSON(http.StatusOK, dto.SuccessResponse{Message: "The address is removed"})
	}
}

// Test handles POST /api/admin/subscribers/test: an email to whoever asks
func (h *SubscriberHandler) Test(c *gin.Context) {
	if h.visitors == nil {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "There is no mail server", Message: "Set SMTP_HOST first."})
		return
	}
	to := c.GetString("admin_email")
	if err := h.visitors.SendTest(to); err != nil {
		c.JSON(http.StatusBadGateway, dto.ErrorResponse{Error: "The email could not be sent", Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, dto.SuccessResponse{Message: "Sent to " + to})
}

// RegisterVisitorMetrics adds whether emails to visitors can be sent
func RegisterVisitorMetrics(reg *metrics.Registry, service *visitors.Service) {
	gauge := func(name, help string, value func(visitors.State) float64) {
		reg.NewGaugeFunc(name, help, func() []metrics.Sample {
			state, err := service.State()
			if err != nil {
				return nil
			}
			return []metrics.Sample{{Value: value(state)}}
		})
	}
	gauge("uptimehub_subscribers", "Visitors who get news by email.", func(s visitors.State) float64 { return float64(s.Confirmed) })
	gauge("uptimehub_visitor_mail_failing", "1 while emails to visitors can't be sent.", func(s visitors.State) float64 {
		if s.Problem != "" {
			return 1
		}
		return 0
	})
}
