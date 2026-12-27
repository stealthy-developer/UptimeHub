package handlers

import (
	"database/sql"
	"log"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// historyDays is how many days of uptime the status page shows
const historyDays = 90

// PublicHandler handles public status page API endpoints (no auth required)
type PublicHandler struct {
	db *gorm.DB
	// publicURL is where people open UptimeHub; empty when it is not set
	publicURL string
}

// NewPublicHandler creates a new PublicHandler
func NewPublicHandler(db *gorm.DB, publicURL string) *PublicHandler {
	return &PublicHandler{db: db, publicURL: publicURL}
}

// Status handles GET /api/status — returns current status of all public services
func (h *PublicHandler) Status(c *gin.Context) {
	result, err := publicStatus(h.db)
	if err != nil {
		log.Printf("Error reading the status of the public services: %v", err)
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the status"})
		return
	}
	c.JSON(http.StatusOK, result)
}

// publicStatus returns the public services with their last 90 days
func publicStatus(db *gorm.DB) ([]dto.PublicServiceStatus, error) {
	var svcs []models.Service
	if err := db.Where("is_public = true").Order("group_name, name").Find(&svcs).Error; err != nil {
		return nil, err
	}
	// The days of all services at once: this is read often, and most of all
	// during an outage
	public := db.Model(&models.Service{}).Select("id").Where("is_public = true")
	var days []models.UptimeAggregation
	if err := db.Where("service_id IN (?) AND period_type = 'daily' AND period_start > ?", public, time.Now().AddDate(0, 0, -historyDays)).
		Order("period_start ASC").
		Find(&days).Error; err != nil {
		return nil, err
	}
	history := make(map[uuid.UUID][]dto.UptimeDayStatus, len(svcs))
	sums := make(map[uuid.UUID]float64, len(svcs))
	for _, day := range days {
		history[day.ServiceID] = append(history[day.ServiceID], dayStatus(day))
		sums[day.ServiceID] += day.UptimePct
	}

	site, err := loadSite(db)
	if err != nil {
		return nil, err
	}
	var speeds map[uuid.UUID]*speed
	if site.ResponseTimes {
		if speeds, err = lastDay(db, public, time.Now()); err != nil {
			return nil, err
		}
	}

	result := make([]dto.PublicServiceStatus, 0, len(svcs))
	for _, svc := range svcs {
		status := dto.PublicServiceStatus{
			ID:        svc.ID,
			Name:      svc.Name,
			Status:    svc.Status,
			GroupName: svc.GroupName,
			History:   history[svc.ID],
		}
		if n := len(status.History); n > 0 {
			average := sums[svc.ID] / float64(n)
			status.UptimePct = &average
		}
		if s := speeds[svc.ID]; s != nil {
			status.ResponseMs, status.ResponseTimes = s.average(), s.hours[:]
		}
		result = append(result, status)
	}
	return result, nil
}

// speed is how fast a service answered in each of the last 24 hours
type speed struct {
	hours [24]*int
	total int // of all good checks, in ms
	good  int
}

func (s *speed) average() *int {
	average := int(math.Round(float64(s.total) / float64(s.good)))
	return &average
}

// lastDay returns the response times of the services in public, the oldest
// hour first. Hours without a good check stay empty, and so do scheduled jobs
// and containers, which have no response time.
func lastDay(db, public *gorm.DB, now time.Time) (map[uuid.UUID]*speed, error) {
	first := now.UTC().Truncate(time.Hour).Add(-24 * time.Hour)
	var rows []models.UptimeAggregation
	if err := db.Where("service_id IN (?) AND period_type = 'hourly' AND period_start >= ?", public, first).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*speed{}
	for _, row := range rows {
		hour := int(row.PeriodStart.Sub(first) / time.Hour)
		if row.Successful == 0 || row.AvgResponseMs <= 0 || hour < 0 || hour >= 24 {
			continue
		}
		s := out[row.ServiceID]
		if s == nil {
			s = &speed{}
			out[row.ServiceID] = s
		}
		ms := row.AvgResponseMs
		s.hours[hour] = &ms
		s.total, s.good = s.total+ms*row.Successful, s.good+row.Successful
	}
	return out, nil
}

// ServiceHistory handles GET /api/status/:id/history
func (h *PublicHandler) ServiceHistory(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service ID"})
		return
	}

	var service models.Service
	if err := h.db.Where("id = ? AND is_public = true", id).First(&service).Error; err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Service not found"})
		return
	}

	history, err := h.getDailyHistory(id, historyDays)
	if err != nil {
		log.Printf("Error reading the history of service %s: %v", id, err)
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the history"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"service": dto.PublicServiceStatus{
			ID:        service.ID,
			Name:      service.Name,
			Status:    service.Status,
			GroupName: service.GroupName,
			UptimePct: h.averageUptime(service.ID),
		},
		"history": history,
	})
}

// Incidents handles GET /api/incidents — returns recent incidents for public
// services, plus incidents not tied to any service. Incidents of private
// services are left out, and internal details (URLs, agent IDs, discovery
// keys) are never returned.
func (h *PublicHandler) Incidents(c *gin.Context) {
	result, err := publicIncidents(h.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load incidents"})
		return
	}
	c.JSON(http.StatusOK, result)
}

func publicIncidents(db *gorm.DB) ([]dto.PublicIncident, error) {
	publicServices := db.Model(&models.Service{}).Select("id").Where("is_public = true")

	var incidents []models.Incident
	if err := db.Preload("Updates", func(updates *gorm.DB) *gorm.DB {
		return updates.Order("created_at ASC")
	}).Preload("Service").
		Where("started_at > ?", time.Now().AddDate(0, 0, -90)).
		Where("service_id IS NULL OR service_id IN (?)", publicServices).
		Order("started_at DESC").
		Limit(50).
		Find(&incidents).Error; err != nil {
		return nil, err
	}

	result := make([]dto.PublicIncident, 0, len(incidents))
	for _, inc := range incidents {
		result = append(result, toPublicIncident(inc))
	}
	return result, nil
}

// toPublicIncident converts an incident to its public representation
func toPublicIncident(inc models.Incident) dto.PublicIncident {
	out := dto.PublicIncident{
		ID:          inc.ID,
		ServiceID:   inc.ServiceID,
		Title:       inc.Title,
		Description: inc.Description,
		Status:      inc.Status,
		Severity:    inc.Severity,
		StartedAt:   inc.StartedAt,
		ResolvedAt:  inc.ResolvedAt,
		Updates:     make([]dto.PublicIncidentUpdate, 0, len(inc.Updates)),

		FailingSince: inc.FailingSince,
	}

	if inc.Service != nil {
		out.Service = &dto.PublicServiceRef{
			ID:     inc.Service.ID,
			Name:   inc.Service.Name,
			Status: inc.Service.Status,
		}
		// Older automatic incidents embedded the service URL in their
		// description; always show the URL-free wording publicly
		if !inc.IsManual {
			out.Description = services.AutoIncidentDescription(inc.Service)
		}
	}

	for _, u := range inc.Updates {
		out.Updates = append(out.Updates, dto.PublicIncidentUpdate{
			ID:        u.ID,
			Status:    u.Status,
			Message:   u.Message,
			CreatedAt: u.CreatedAt,
		})
	}

	return out
}

// Maintenance handles GET /api/maintenance — returns upcoming and active maintenance
func (h *PublicHandler) Maintenance(c *gin.Context) {
	windows, err := publicMaintenance(h.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load maintenance"})
		return
	}
	c.JSON(http.StatusOK, windows)
}

// publicMaintenance leaves out maintenance that is only about private
// services, and doesn't tell the IDs of private ones
func publicMaintenance(db *gorm.DB) ([]models.MaintenanceWindow, error) {
	now := time.Now()
	var windows []models.MaintenanceWindow
	if err := db.Where("scheduled_end > ?", now).Order("scheduled_start ASC").Find(&windows).Error; err != nil {
		return nil, err
	}
	var public []uuid.UUID
	if err := db.Model(&models.Service{}).Where("is_public = true").Pluck("id", &public).Error; err != nil {
		return nil, err
	}
	shown := make([]models.MaintenanceWindow, 0, len(windows))
	for _, w := range windows {
		if services.AnnouncedFrom(w).After(now) {
			continue
		}
		if len(w.ServiceIDs) > 0 { // none stands for every service
			w.ServiceIDs = slices.DeleteFunc(w.ServiceIDs, func(id uuid.UUID) bool { return !slices.Contains(public, id) })
			if len(w.ServiceIDs) == 0 {
				continue
			}
		}
		shown = append(shown, w)
	}
	return shown, nil
}

// averageUptime returns the average daily uptime of one or more services over
// the last 90 days, or nil when there is no data yet
func (h *PublicHandler) averageUptime(serviceIDs ...uuid.UUID) *float64 {
	var avg sql.NullFloat64
	if err := h.db.Model(&models.UptimeAggregation{}).
		Where("service_id IN ? AND period_type = 'daily' AND period_start > ?", serviceIDs, time.Now().AddDate(0, 0, -90)).
		Select("AVG(uptime_pct)").
		Row().Scan(&avg); err != nil {
		log.Printf("Error reading uptime of services %v: %v", serviceIDs, err)
		return nil
	}
	if !avg.Valid {
		return nil
	}
	return &avg.Float64
}

// getDailyHistory returns daily uptime data for a service
func (h *PublicHandler) getDailyHistory(serviceID uuid.UUID, days int) ([]dto.UptimeDayStatus, error) {
	since := time.Now().AddDate(0, 0, -days)

	var aggregations []models.UptimeAggregation
	if err := h.db.Where("service_id = ? AND period_type = 'daily' AND period_start > ?", serviceID, since).
		Order("period_start ASC").
		Find(&aggregations).Error; err != nil {
		return nil, err
	}

	history := make([]dto.UptimeDayStatus, 0, len(aggregations))
	for _, agg := range aggregations {
		history = append(history, dayStatus(agg))
	}
	return history, nil
}

func dayStatus(day models.UptimeAggregation) dto.UptimeDayStatus {
	status := "up"
	if day.UptimePct < 99.0 {
		status = "partial"
	}
	if day.UptimePct < 95.0 {
		status = "degraded"
	}
	if day.UptimePct < 50.0 {
		status = "down"
	}
	return dto.UptimeDayStatus{
		Date:      day.PeriodStart.Format("2006-01-02"),
		UptimePct: day.UptimePct,
		Status:    status,
	}
}
