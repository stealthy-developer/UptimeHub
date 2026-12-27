package handlers

import (
	"context"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/statuscopy"
)

// pastIncidents is how many resolved incidents the status page shows
const pastIncidents = 10

// StatusPage reads what the public status page shows right now, for the copy
// of it. It uses the public API's own functions, so that the copy never knows
// more. An error means that something is missing: the last copy is then
// better than a new one.
func StatusPage(db *gorm.DB) func(context.Context) (statuscopy.Page, error) {
	return func(ctx context.Context) (statuscopy.Page, error) {
		db := db.WithContext(ctx)
		var page statuscopy.Page
		site, err := loadSite(db)
		if err != nil {
			return page, err
		}
		page.Title, page.Description, page.Homepage = site.Title, site.Description, site.Homepage
		page.Color, page.Logo, page.LogoType, page.Language = site.Color, site.Logo, site.LogoType, site.Language

		svcs, err := publicStatus(db)
		if err != nil {
			return page, err
		}
		for _, svc := range svcs {
			days := make([]float64, 0, len(svc.History))
			for _, day := range svc.History {
				days = append(days, day.UptimePct)
			}
			page.Services = append(page.Services, statuscopy.Service{
				Group: svc.GroupName, Name: svc.Name, Status: svc.Status, Uptime: svc.UptimePct, Days: days,
				ResponseMs: svc.ResponseMs,
			})
		}

		incidents, err := publicIncidents(db)
		if err != nil {
			return page, err
		}
		for _, inc := range incidents {
			shown := statuscopy.Incident{
				Title: inc.Title, Severity: inc.Severity, StartedAt: inc.StartedAt, ResolvedAt: inc.ResolvedAt,
			}
			if inc.FailingSince != nil {
				shown.StartedAt = *inc.FailingSince
			}
			if inc.Status == "resolved" {
				if len(page.Past) < pastIncidents {
					page.Past = append(page.Past, shown)
				}
				continue
			}
			shown.Description = inc.Description
			for _, u := range inc.Updates {
				shown.Updates = append(shown.Updates, statuscopy.Update{Message: u.Message, At: u.CreatedAt})
			}
			page.Open = append(page.Open, shown)
		}

		windows, err := publicMaintenance(db)
		if err != nil {
			return page, err
		}
		for _, w := range windows {
			page.Maintenance = append(page.Maintenance, statuscopy.Maintenance{
				Title: w.Title, Description: w.Description, Start: w.ScheduledStart, End: w.ScheduledEnd,
			})
		}
		return page, nil
	}
}

// StatusCopyHandler tells how copying the status page goes
type StatusCopyHandler struct {
	copier *statuscopy.Copier // nil when there is no copy
}

// NewStatusCopyHandler creates a new StatusCopyHandler
func NewStatusCopyHandler(copier *statuscopy.Copier) *StatusCopyHandler {
	return &StatusCopyHandler{copier: copier}
}

// Get handles GET /api/admin/status-copy
func (h *StatusCopyHandler) Get(c *gin.Context) {
	if h.copier == nil {
		c.JSON(http.StatusOK, dto.StatusCopyResponse{})
		return
	}
	state := h.copier.State()
	c.JSON(http.StatusOK, dto.StatusCopyResponse{Enabled: true, State: &state})
}

// Now handles POST /api/admin/status-copy: copy right away, and tell how that
// went
func (h *StatusCopyHandler) Now(c *gin.Context) {
	if h.copier == nil {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "The status page has no copy", Message: "Set STATUS_COPY_TO first."})
		return
	}
	state := h.copier.CopyNow(c.Request.Context())
	log.Printf("📄 The status page was copied by hand (problem: %q)", state.Problem)
	c.JSON(http.StatusOK, dto.StatusCopyResponse{Enabled: true, State: &state})
}

// RegisterStatusCopyMetrics adds the time of the last copy, so that
// Prometheus can tell when it gets old
func RegisterStatusCopyMetrics(reg *metrics.Registry, copier *statuscopy.Copier) {
	reg.NewGaugeFunc("uptimehub_status_copy_timestamp_seconds", "When the status page was last copied; 0 before the first copy.", func() []metrics.Sample {
		var at float64
		if copied := copier.State().CopiedAt; copied != nil {
			at = float64(copied.Unix())
		}
		return []metrics.Sample{{Value: at}}
	})
}
