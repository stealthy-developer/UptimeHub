package handlers

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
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
	recentChanges     = 10
)

// checkPointsSQL groups a service's checks into equal steps of time. Older
// checks are only there as 15-minute summaries. The response time only
// counts successful checks: a failed one measures how long it took to give up.
const checkPointsSQL = `
SELECT start, CAST(SUM(total_ms) AS bigint) AS total_ms, MAX(max_ms) AS max_ms,
       SUM(checks) AS checks, SUM(failures) AS failures
FROM (
    SELECT BUCKET(checked_at, @step) AS start, 1 AS checks,
           CASE WHEN is_up THEN 0 ELSE 1 END AS failures,
           CASE WHEN is_up THEN response_time ELSE 0 END AS total_ms,
           CASE WHEN is_up THEN response_time END AS max_ms
    FROM check_results
    WHERE service_id = @service AND checked_at >= @from
    UNION ALL
    SELECT BUCKET(period_start, @step), checks, failures, total_ms, max_ms
    FROM check_summaries
    WHERE service_id = @service AND period_start >= @from
) recorded
GROUP BY start ORDER BY start`

// checkPointRow is one row of checkPointsSQL
type checkPointRow struct {
	Start    int64 // Unix time
	TotalMs  int64
	MaxMs    *int
	Checks   int
	Failures int
}

func (r checkPointRow) point() dto.CheckPoint {
	p := dto.CheckPoint{Start: time.Unix(r.Start, 0).UTC(), MaxMs: r.MaxMs, Checks: r.Checks, Failures: r.Failures}
	if ok := r.Checks - r.Failures; ok > 0 {
		avg := int(math.Round(float64(r.TotalMs) / float64(ok)))
		p.AvgMs = &avg
	}
	return p
}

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
	if c.GetString("admin_role") == middleware.RoleAdmin {
		detail.PingPath = services.PingPath(service)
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
		Changes:   []models.Change{},
		Places:    []dto.PlaceDetail{},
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

	var points []checkPointRow
	if err := h.db.Raw(dialect.SQL(h.db, checkPointsSQL), map[string]interface{}{
		"service": service.ID,
		"step":    int64(step.Seconds()),
		"from":    now.Add(-time.Duration(hours) * time.Hour),
	}).Scan(&points).Error; err != nil {
		return nil, err
	}
	for _, p := range points {
		out.Points = append(out.Points, p.point())
	}

	var err error
	if out.Uptime.Day, err = services.UptimeSince(h.db, service, now.Add(-24*time.Hour)); err != nil {
		return nil, err
	}
	if err := h.db.Raw(`
		SELECT `+averageUptimeSQL+`
		FROM uptime_aggregations
		WHERE service_id = @service AND period_type = 'daily' AND period_start > @quarter`, uptimeWindows(now, service.ID)).
		Row().Scan(&out.Uptime.Week, &out.Uptime.Month, &out.Uptime.Quarter); err != nil {
		return nil, err
	}

	if err := h.db.Where("service_id = ?", service.ID).
		Order("started_at DESC").Limit(recentIncidents).Find(&out.Incidents).Error; err != nil {
		return nil, err
	}
	if err := services.AttachChanges(h.db, out.Incidents); err != nil {
		return nil, err
	}
	if err := h.db.Where("service_id = ?", service.ID).
		Order("happened_at DESC").Limit(recentChanges).Find(&out.Changes).Error; err != nil {
		return nil, err
	}
	places, err := services.PlacesOf(h.db, service, now)
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		detail := dto.PlaceDetail{AgentID: place.Agent.ID, Name: place.Agent.Name, BuiltIn: place.Agent.BuiltIn, FailingSince: place.FailingSince}
		if place.Check != nil {
			check := checkDetail(*place.Check)
			detail.Check = &check
		}
		out.Places = append(out.Places, detail)
	}
	if name := services.DomainOf(service); name != "" {
		var known []models.Domain
		if err := h.db.Where("name = ? AND looked_at IS NOT NULL", name).Limit(1).Find(&known).Error; err != nil {
			return nil, err
		}
		if len(known) > 0 {
			out.Domain = &known[0]
		}
	}
	return out, nil
}

// averageUptimeSQL selects the average daily uptime of the last 7, 30 and 90
// days, from rows since @quarter
const averageUptimeSQL = `CAST(AVG(uptime_pct) FILTER (WHERE period_start > @week) AS double precision) AS week,
       CAST(AVG(uptime_pct) FILTER (WHERE period_start > @month) AS double precision) AS month,
       CAST(AVG(uptime_pct) AS double precision) AS quarter`

// uptimeWindows returns the parameters of averageUptimeSQL
func uptimeWindows(now time.Time, service uuid.UUID) map[string]interface{} {
	return map[string]interface{}{
		"service": service,
		"now":     now,
		"week":    now.AddDate(0, 0, -7),
		"month":   now.AddDate(0, 0, -30),
		"quarter": now.AddDate(0, 0, -90),
	}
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
