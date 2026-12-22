package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// chartRanges are the time ranges the service page offers, in hours, with
// how much time one point of its chart covers
var chartRanges = map[int]time.Duration{
	3:    2 * time.Minute,
	24:   15 * time.Minute,
	168:  2 * time.Hour,
	720:  8 * time.Hour,
	2160: 24 * time.Hour,
}

const (
	defaultChartRange = 24
	recentFailures    = 20 // at most this many...
	failureDays       = 7  // ...from the last week
	recentIncidents   = 10
)

// checkPointsSQL groups a service's checks into equal steps of time. Older
// checks are only there as 15-minute summaries. The response time only
// counts successful checks: a failed one measures how long it took to give up.
const checkPointsSQL = `
SELECT to_timestamp(floor(EXTRACT(EPOCH FROM at) / @step) * @step) AS start,
       ROUND(SUM(total_ms)::numeric / NULLIF(SUM(checks - failures), 0))::int AS avg_ms,
       MAX(max_ms) AS max_ms,
       SUM(checks) AS checks,
       SUM(failures) AS failures
FROM (
    SELECT checked_at AS at, 1 AS checks,
           CASE WHEN is_up THEN 0 ELSE 1 END AS failures,
           CASE WHEN is_up THEN response_time ELSE 0 END AS total_ms,
           CASE WHEN is_up THEN response_time END AS max_ms
    FROM check_results
    WHERE service_id = @service AND checked_at >= @from
    UNION ALL
    SELECT period_start, checks, failures, total_ms, max_ms
    FROM check_summaries
    WHERE service_id = @service AND period_start >= @from
) recorded
GROUP BY 1 ORDER BY 1`

// GetService handles GET /api/admin/services/:id: one service with why it
// last failed, its response times and its recent incidents. ?hours= picks the
// chart's time range (3, 24, 168, 720 or 2160).
func (h *AdminHandler) GetService(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service ID"})
		return
	}
	hours := defaultChartRange
	if q := c.Query("hours"); q != "" {
		hours, _ = strconv.Atoi(q)
	}
	step, ok := chartRanges[hours]
	if !ok {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: "hours must be 3, 24, 168, 720 or 2160"})
		return
	}

	var service models.Service
	if err := h.db.Preload("Agent").First(&service, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Service not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load service"})
		return
	}

	detail, err := h.serviceDetail(service, hours, step)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the service's checks"})
		return
	}
	c.JSON(http.StatusOK, detail)
}

func (h *AdminHandler) serviceDetail(service models.Service, hours int, step time.Duration) (*dto.ServiceDetail, error) {
	now := time.Now().UTC()
	out := &dto.ServiceDetail{
		Service:   service,
		Hours:     hours,
		StepSecs:  int(step.Seconds()),
		Points:    []dto.CheckPoint{},
		Failures:  []dto.CheckDetail{},
		Incidents: []models.Incident{},
	}

	var last []models.CheckResult
	if err := h.db.Where("service_id = ?", service.ID).Order("checked_at DESC").Limit(1).Find(&last).Error; err != nil {
		return nil, err
	}
	if len(last) > 0 {
		check := checkDetail(last[0])
		out.LastCheck = &check
	}

	var failures []models.CheckResult
	if err := h.db.Where("service_id = ? AND is_up = false AND checked_at >= ?", service.ID, now.AddDate(0, 0, -failureDays)).
		Order("checked_at DESC").Limit(recentFailures).Find(&failures).Error; err != nil {
		return nil, err
	}
	for _, f := range failures {
		out.Failures = append(out.Failures, checkDetail(f))
	}

	if err := h.db.Raw(checkPointsSQL, map[string]interface{}{
		"service": service.ID,
		"step":    step.Seconds(),
		"from":    now.Add(-time.Duration(hours) * time.Hour),
	}).Scan(&out.Points).Error; err != nil {
		return nil, err
	}

	var err error
	if out.Uptime.Day, err = services.UptimeSince(h.db, service, now.Add(-24*time.Hour)); err != nil {
		return nil, err
	}
	if err := h.db.Raw(`
		SELECT (AVG(uptime_pct) FILTER (WHERE period_start > now() - interval '7 days'))::float8 AS week,
		       (AVG(uptime_pct) FILTER (WHERE period_start > now() - interval '30 days'))::float8 AS month,
		       AVG(uptime_pct)::float8 AS quarter
		FROM uptime_aggregations
		WHERE service_id = ? AND period_type = 'daily' AND period_start > now() - interval '90 days'`, service.ID).
		Row().Scan(&out.Uptime.Week, &out.Uptime.Month, &out.Uptime.Quarter); err != nil {
		return nil, err
	}

	if err := h.db.Where("service_id = ?", service.ID).
		Order("started_at DESC").Limit(recentIncidents).Find(&out.Incidents).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func checkDetail(r models.CheckResult) dto.CheckDetail {
	return dto.CheckDetail{
		CheckedAt:    r.CheckedAt,
		IsUp:         r.IsUp,
		StatusCode:   r.StatusCode,
		ResponseTime: r.ResponseTime,
		Reason:       services.FailureReason(r),
		Error:        r.ErrorMessage,
	}
}
