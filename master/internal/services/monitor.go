package services

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// MonitorService handles business logic for check results and service status
type MonitorService struct {
	db     *gorm.DB
	alerts *OutageAlerts
	// opening keeps two services that fail at the same moment from starting
	// an outage each
	opening sync.Mutex
}

// NewMonitorService creates a new MonitorService. alerts tells people about
// the incidents it opens and resolves.
func NewMonitorService(db *gorm.DB, alerts *OutageAlerts) *MonitorService {
	return &MonitorService{db: db, alerts: alerts}
}

// ProcessCheckResults stores a batch of check results from an agent and
// updates the affected services. Results for services that are not assigned
// to the reporting agent are dropped, so one cluster's agent cannot fake
// outages (or recoveries) for services owned by another. It returns how many
// results were accepted and how many were rejected.
func (s *MonitorService) ProcessCheckResults(agentID uuid.UUID, results []models.CheckResult) (accepted, rejected int, err error) {
	if len(results) == 0 {
		return 0, 0, nil
	}

	var owned []uuid.UUID
	if err := s.db.Model(&models.Service{}).
		Where("agent_id = ? AND id IN ?", agentID, uniqueServiceIDs(results)).
		Pluck("id", &owned).Error; err != nil {
		return 0, 0, fmt.Errorf("failed to look up agent services: %w", err)
	}

	valid := filterOwnedResults(results, owned)
	rejected = len(results) - len(valid)
	if rejected > 0 {
		log.Printf("⚠️  Dropped %d check results from agent %s for services it does not own", rejected, agentID)
	}
	if len(valid) == 0 {
		return 0, rejected, nil
	}

	for i := range valid {
		valid[i].AgentID = agentID
	}

	if err := s.db.Create(&valid).Error; err != nil {
		return 0, rejected, fmt.Errorf("failed to insert check results: %w", err)
	}

	// Update each affected service's status once, sequentially in a single
	// goroutine — concurrent updates for the same service can race and
	// double-create incidents
	serviceIDs := uniqueServiceIDs(valid)
	go func() {
		s.trackCertificates(valid)
		for _, id := range serviceIDs {
			s.updateServiceStatus(id)
		}
	}()

	return len(valid), rejected, nil
}

// uniqueServiceIDs returns the distinct service IDs in results, in order of
// first appearance
func uniqueServiceIDs(results []models.CheckResult) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(results))
	ids := make([]uuid.UUID, 0, len(results))
	for _, r := range results {
		if !seen[r.ServiceID] {
			seen[r.ServiceID] = true
			ids = append(ids, r.ServiceID)
		}
	}
	return ids
}

// filterOwnedResults keeps only the results whose service is in owned
func filterOwnedResults(results []models.CheckResult, owned []uuid.UUID) []models.CheckResult {
	allowed := make(map[uuid.UUID]bool, len(owned))
	for _, id := range owned {
		allowed[id] = true
	}
	kept := make([]models.CheckResult, 0, len(results))
	for _, r := range results {
		if allowed[r.ServiceID] {
			kept = append(kept, r)
		}
	}
	return kept
}

// updateServiceStatus recalculates a service's status based on recent checks
func (s *MonitorService) updateServiceStatus(serviceID uuid.UUID) {
	var service models.Service
	if err := s.db.First(&service, serviceID).Error; err != nil {
		log.Printf("Error finding service %s: %v", serviceID, err)
		return
	}

	// Get the last N checks based on failure_threshold
	threshold := service.FailureThreshold
	if threshold < 1 {
		threshold = 3
	}

	var recentChecks []models.CheckResult
	s.db.Where("service_id = ?", serviceID).
		Order("checked_at DESC").
		Limit(threshold).
		Find(&recentChecks)

	if len(recentChecks) == 0 {
		return
	}

	oldStatus := service.Status
	newStatus := computeStatus(recentChecks, threshold)

	now := time.Now()
	if oldStatus != newStatus {
		s.db.Model(&service).Update("status", newStatus)

		// Auto-incident management. A service can also come back from
		// "unknown" (its agent was offline), so resolve open incidents on
		// any change to "up" and never open a second one for the same outage.
		// During a maintenance window, outages open no incident and send no
		// alert.
		if newStatus == "down" && oldStatus != "down" {
			if InMaintenance(s.db, service.ID, now) {
				log.Printf("🔧 %s is down during maintenance; no incident or alert", service.Name)
			} else {
				s.createAutoIncident(&service)
			}
		} else if newStatus == "up" {
			s.resolveAutoIncidents(&service)
		}
	} else if newStatus == "down" && !InMaintenance(s.db, service.ID, now) {
		// Still down after a maintenance window ended: open the incident
		// that was held back during the window.
		s.openHeldBackIncident(&service, now)
	}
}

// computeStatus derives a service status from its most recent checks
// (ordered newest first): "down" after threshold consecutive failures,
// "degraded" while failures accumulate, otherwise "up"
func computeStatus(recentChecks []models.CheckResult, threshold int) string {
	failCount := 0
	for _, check := range recentChecks {
		if !check.IsUp {
			failCount++
		} else {
			break
		}
	}

	switch {
	case failCount >= threshold:
		return "down"
	case failCount > 0:
		return "degraded"
	default:
		return "up"
	}
}

// createAutoIncident automatically creates an incident when a service goes down
func (s *MonitorService) createAutoIncident(service *models.Service) {
	s.opening.Lock()
	defer s.opening.Unlock()

	var open int64
	s.db.Model(&models.Incident{}).
		Where("service_id = ? AND is_manual = false AND resolved_at IS NULL", service.ID).
		Count(&open)
	if open > 0 {
		return
	}

	now := time.Now()
	outage := s.alerts.outageFor(service, now)
	incident := models.Incident{
		ServiceID:   &service.ID,
		OutageID:    &outage,
		Title:       fmt.Sprintf("%s is experiencing issues", service.Name),
		Description: AutoIncidentDescription(service.Name),
		Status:      "investigating",
		Severity:    "major",
		Cause:       s.lastFailureReason(service.ID),
		StartedAt:   now,
		IsManual:    false,
	}

	if err := s.db.Create(&incident).Error; err != nil {
		log.Printf("Error creating auto-incident for service %s: %v", service.ID, err)
		return
	}

	// Create initial update
	update := models.IncidentUpdate{
		IncidentID: incident.ID,
		Status:     "investigating",
		Message:    fmt.Sprintf("Service %s was detected as down. Investigating the issue.", service.Name),
	}
	s.db.Create(&update)

	log.Printf("🔴 Auto-incident created for service %s: %s (%s)", service.Name, incident.ID, incident.Cause)

	s.alerts.Wake()
}

// AutoIncidentDescription is the description used for automatically created
// incidents. It intentionally leaves out the service URL, which is often a
// cluster-internal address, because incidents are shown on the public page.
func AutoIncidentDescription(serviceName string) string {
	return fmt.Sprintf("Automated incident: %s is not responding", serviceName)
}

// resolveAutoIncidents resolves any open auto-incidents for a recovered service
func (s *MonitorService) resolveAutoIncidents(service *models.Service) {
	now := time.Now()

	var incidents []models.Incident
	s.db.Where("service_id = ? AND is_manual = false AND resolved_at IS NULL", service.ID).Find(&incidents)

	for _, incident := range incidents {
		changes := map[string]interface{}{"status": "resolved", "resolved_at": now}
		if incident.OutageID == nil {
			// From a version before 0.5, which has sent its alert
			changes["outage_id"], changes["alerted_at"] = incident.ID, incident.StartedAt
		}
		s.db.Model(&incident).Updates(changes)

		update := models.IncidentUpdate{
			IncidentID: incident.ID,
			Status:     "resolved",
			Message:    fmt.Sprintf("Service %s has recovered and is operational.", service.Name),
		}
		s.db.Create(&update)

		log.Printf("🟢 Auto-incident resolved for service %s: %s", service.Name, incident.ID)
	}
	if len(incidents) > 0 {
		s.alerts.Wake()
	}
}

// recheckPause is how soon a failing service is checked again, see
// scheduler.Options
const recheckPause = 10 * time.Second

// NoticedAfter returns how long it takes until an outage of a service opens
// an incident, at best and at worst. A check that has to time out first adds
// that to every step.
func NoticedAfter(service models.Service) (from, to time.Duration) {
	interval := time.Duration(service.CheckInterval) * time.Second
	recheck := min(recheckPause, interval)
	from = time.Duration(max(service.FailureThreshold, 1)-1) * recheck
	return from, from + interval
}
