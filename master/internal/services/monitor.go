package services

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// MonitorService handles business logic for check results and service status
type MonitorService struct {
	db     *gorm.DB
	alerts *OutageAlerts
	// updating keeps two updates of a service from opening an incident each,
	// and two services that fail at the same moment from starting an outage
	// each
	updating sync.Mutex

	clocks      sync.Mutex
	clockWarned map[uuid.UUID]time.Time // by agent
}

// NewMonitorService creates a new MonitorService. alerts tells people about
// the incidents it opens and resolves.
func NewMonitorService(db *gorm.DB, alerts *OutageAlerts) *MonitorService {
	return &MonitorService{db: db, alerts: alerts, clockWarned: map[uuid.UUID]time.Time{}}
}

// ProcessCheckResults stores a batch of check results from an agent and
// updates the affected services. Results for services that the reporting agent
// doesn't check are dropped, so one cluster's agent cannot fake
// outages (or recoveries) for services owned by another. It returns how many
// results were accepted and how many were rejected.
func (s *MonitorService) ProcessCheckResults(agentID uuid.UUID, results []models.CheckResult) (accepted, rejected int, err error) {
	if len(results) == 0 {
		return 0, 0, nil
	}

	var svcs []models.Service
	if err := checkedBy(s.db, agentID).Where("id IN ?", uniqueServiceIDs(results)).
		Select("id", "agent_id", "also_from", "check_interval", "timeout").Find(&svcs).Error; err != nil {
		return 0, 0, fmt.Errorf("failed to look up agent services: %w", err)
	}
	owned := make([]uuid.UUID, 0, len(svcs))
	shared := map[uuid.UUID]models.Service{} // that other agents check too
	for _, svc := range svcs {
		owned = append(owned, svc.ID)
		if len(svc.AlsoFrom) > 0 {
			shared[svc.ID] = svc
		}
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
	if ahead := fromTheFuture(valid, time.Now()); ahead > 0 {
		s.warnAboutClock(agentID)
	}

	counted, err := s.store(shared, agentID, valid)
	if err != nil {
		return 0, rejected, fmt.Errorf("failed to insert check results: %w", err)
	}

	// Update each affected service's status once
	serviceIDs := uniqueServiceIDs(counted)
	go func() {
		s.trackCertificates(ownCertificates(shared, agentID, valid))
		for _, id := range serviceIDs {
			s.updateServiceStatus(id)
		}
	}()

	return len(valid), rejected, nil
}

// store saves new checks and returns those that say how their service is: all
// of them, except for services that other agents check too
func (s *MonitorService) store(shared map[uuid.UUID]models.Service, agentID uuid.UUID, checks []models.CheckResult) ([]models.CheckResult, error) {
	if len(shared) == 0 {
		return checks, s.db.Create(&checks).Error
	}
	// One agent after the other, because each has to see what the last one saw
	s.updating.Lock()
	defer s.updating.Unlock()
	var counted, toWeigh []models.CheckResult
	for _, check := range checks {
		if _, ok := shared[check.ServiceID]; ok {
			toWeigh = append(toWeigh, check)
		} else {
			counted = append(counted, check)
		}
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		more, err := weigh(tx, shared, agentID, toWeigh, time.Now())
		if err != nil {
			return err
		}
		if counted = append(counted, more...); len(counted) == 0 {
			return nil
		}
		return tx.Create(&counted).Error
	})
	return counted, err
}

// ownCertificates leaves out checks from further places. Servers around the
// world often have certificates of their own, and would look like new ones.
func ownCertificates(shared map[uuid.UUID]models.Service, agentID uuid.UUID, checks []models.CheckResult) []models.CheckResult {
	if len(shared) == 0 {
		return checks
	}
	var out []models.CheckResult
	for _, check := range checks {
		if svc, ok := shared[check.ServiceID]; !ok || (svc.AgentID != nil && *svc.AgentID == agentID) {
			out = append(out, check)
		}
	}
	return out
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

// clockTolerance is how far ahead an agent's clock may be
const clockTolerance = time.Minute

// fromTheFuture moves results back when the clock of their agent is ahead, so
// that the newest is from now, and returns by how much. They would otherwise
// count as the newest ones until that time has come, and hide what the
// service does until then.
func fromTheFuture(results []models.CheckResult, now time.Time) time.Duration {
	newest := now
	for _, r := range results {
		if r.CheckedAt.After(newest) {
			newest = r.CheckedAt
		}
	}
	ahead := newest.Sub(now)
	if ahead <= clockTolerance {
		return 0
	}
	for i := range results {
		results[i].CheckedAt = results[i].CheckedAt.Add(-ahead)
	}
	return ahead
}

// warnAboutClock says once an hour that an agent's clock is ahead
func (s *MonitorService) warnAboutClock(agentID uuid.UUID) {
	s.clocks.Lock()
	defer s.clocks.Unlock()
	if now := time.Now(); now.Sub(s.clockWarned[agentID]) >= time.Hour {
		s.clockWarned[agentID] = now
		log.Printf("⚠️  The clock of agent %s is ahead, see Admin → Agents. Its results are stored with the time they arrived.", agentID)
	}
}

// updateServiceStatus recalculates a service's status based on recent checks
func (s *MonitorService) updateServiceStatus(serviceID uuid.UUID) {
	if err := s.update(serviceID, time.Now()); err != nil {
		// Nothing of it is stored, so the next check does it again
		log.Printf("⚠️  Updating the status of service %s failed, trying again with its next check: %v", serviceID, err)
	}
}

func (s *MonitorService) update(serviceID uuid.UUID, now time.Time) error {
	s.updating.Lock()
	defer s.updating.Unlock()

	var service models.Service
	if err := s.db.First(&service, "id = ?", serviceID).Error; err != nil {
		return err
	}

	// Get the last N checks based on failure_threshold
	threshold := service.FailureThreshold
	if threshold < 1 {
		threshold = 3
	}
	var recentChecks []models.CheckResult
	if err := s.db.Where("service_id = ?", serviceID).
		Order("checked_at DESC").
		Limit(threshold).
		Find(&recentChecks).Error; err != nil {
		return err
	}
	if len(recentChecks) == 0 {
		return nil
	}

	found := finding{status: computeStatus(recentChecks, threshold)}
	found.answers = found.status == "up"
	found.slow = isSlow(service, recentChecks, threshold)
	if found.answers && found.slow {
		found.status = "degraded"
	}
	if found.status == service.Status && found.slow == (service.SlowSince != nil) && found.status != "down" {
		return nil
	}

	// A new status and its incident are stored together. Otherwise a database
	// that is away for a moment could leave a service down with no incident,
	// and nobody would be told.
	tell := false
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var err error
		tell, err = s.storeStatus(tx, &service, found, now)
		return err
	})
	if err == nil && tell {
		s.alerts.Wake()
	}
	return err
}

// finding is what the newest checks say about a service
type finding struct {
	status  string // up, degraded or down
	answers bool   // the newest check passed, even when it took long
	slow    bool
}

// storeStatus stores a service's status with what follows from it, and
// reports whether there is something to tell people.
//
// A service can also come back from "unknown" (its agent was offline), so open
// incidents are resolved on any change to "up", and an outage never gets a
// second one. During a maintenance window, outages open no incident and send
// no alert.
func (s *MonitorService) storeStatus(tx *gorm.DB, service *models.Service, found finding, now time.Time) (tell bool, err error) {
	changed := found.status != service.Status
	updates := map[string]interface{}{}
	if changed {
		updates["status"] = found.status
	}
	if wasSlow := service.SlowSince != nil; found.slow && !wasSlow {
		updates["slow_since"] = now
	} else if !found.slow && wasSlow {
		updates["slow_since"] = nil
	}
	if len(updates) > 0 {
		if err := tx.Model(&models.Service{}).Where("id = ?", service.ID).Updates(updates).Error; err != nil {
			return false, err
		}
	}
	switch {
	case found.answers:
		return s.resolveAutoIncidents(tx, service, now)
	case found.status == "down":
		quiet, err := InMaintenance(tx, service.ID, now)
		if err != nil {
			return false, err
		}
		if quiet {
			if changed {
				log.Printf("🔧 %s is down during maintenance; no incident or alert", service.Name)
			}
			return false, nil
		}
		if changed {
			return s.createAutoIncident(tx, service, now)
		}
		// Still down after a maintenance window ended: open the incident
		// that was held back during the window.
		return s.openHeldBackIncident(tx, service, now)
	}
	return false, nil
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

// isSlow reports whether a service is slow: from as many slow checks in a row
// as make it down when they fail, until as many are fast again. A check that
// failed says nothing about that.
func isSlow(service models.Service, recentChecks []models.CheckResult, threshold int) bool {
	if service.SlowMs <= 0 {
		return false
	}
	slow, fast := 0, 0
	for _, check := range recentChecks {
		switch {
		case !check.IsUp:
		case check.ResponseTime > service.SlowMs:
			slow++
		default:
			fast++
		}
	}
	if service.SlowSince != nil {
		return fast < threshold
	}
	return slow >= threshold
}

// Unclear marks services as unknown whose checks say nothing, because this
// server has no internet connection or may not send pings. One that is down
// already stays down, and one that other agents check too is as they see it.
func (s *MonitorService) Unclear(agentID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	s.updating.Lock()
	defer s.updating.Unlock()
	// What this place saw before says nothing any more
	if err := s.db.Model(&models.ServicePlace{}).Where("agent_id = ? AND service_id IN ?", agentID, ids).
		UpdateColumn("seen_at", time.Unix(0, 0)).Error; err != nil {
		return err
	}
	alone, err := onlyFrom(s.db, agentID, ids)
	if err != nil {
		return err
	}
	return s.db.Model(&models.Service{}).
		Where("id IN ? AND status IN ?", alone, []string{"up", "degraded"}).
		Update("status", "unknown").Error
}

// createAutoIncident automatically creates an incident when a service goes down
func (s *MonitorService) createAutoIncident(tx *gorm.DB, service *models.Service, now time.Time) (tell bool, err error) {
	var open int64
	if err := tx.Model(&models.Incident{}).
		Where("service_id = ? AND is_manual = false AND resolved_at IS NULL", service.ID).
		Count(&open).Error; err != nil || open > 0 {
		return false, err
	}

	outage, err := s.alerts.outageFor(tx, service, now)
	if err != nil {
		return false, err
	}
	check, err := lastCheck(tx, service.ID)
	if err != nil {
		return false, err
	}
	cause, err := causeFrom(tx, *service, FailureReason(check), now)
	if err != nil {
		return false, err
	}
	taken, err := takenOutage(tx, outage)
	if err != nil {
		return false, err
	}
	since, err := failingSince(tx, service, now)
	if err != nil {
		return false, err
	}
	incident := models.Incident{
		ServiceID:   &service.ID,
		OutageID:    &outage,
		Title:       autoIncidentTitle(service),
		Description: AutoIncidentDescription(service, check),
		Status:      "investigating",
		Severity:    "major",
		Cause:       cause,
		StartedAt:   now,
		IsManual:    false,
		TakenBy:     taken.TakenBy,
		TakenAt:     taken.TakenAt,

		FailingSince: &since,
	}
	if err := tx.Create(&incident).Error; err != nil {
		return false, err
	}
	if err := tx.Create(&models.IncidentUpdate{
		IncidentID: incident.ID,
		Status:     "investigating",
		Message:    autoIncidentUpdate(service, "investigating"),
	}).Error; err != nil {
		return false, err
	}
	log.Printf("🔴 Auto-incident created for service %s: %s (%s)", service.Name, incident.ID, incident.Cause)
	return true, nil
}

// autoIncidentTitle is the title of automatically created incidents
func autoIncidentTitle(service *models.Service) string {
	if service.Type == Heartbeat {
		return service.Name + " did not run as planned"
	}
	return service.Name + " is experiencing issues"
}

// incidentDescriptions are what automatic incidents say about a service. They
// are also on the public page, so they only tell the kind of trouble. What was
// found exactly is the incident's cause, and only the team gets to see that.
var incidentDescriptions = map[trouble]string{
	checkFailed:    "Automated incident: the check of %s failed",
	noAnswer:       "Automated incident: %s is not responding",
	errorAnswer:    "Automated incident: %s is responding with an error",
	otherContent:   "Automated incident: %s is responding, but does not show the expected content",
	oddAnswer:      "Automated incident: %s is responding, but not as expected",
	badCertificate: "Automated incident: %s has a problem with its security certificate",
	badDNS:         "Automated incident: %s has a DNS problem",
	badContainer:   "Automated incident: %s is not running as it should",
}

// AutoIncidentDescription is the description used for incidents that are
// created automatically because of a failed check. It intentionally leaves out
// the service URL, which is often a cluster-internal address, because incidents
// are shown on the public page.
func AutoIncidentDescription(service *models.Service, check models.CheckResult) string {
	if service.Type == Heartbeat {
		return fmt.Sprintf("Automated incident: %s is late or has failed", service.Name)
	}
	_, what := explain(check)
	return fmt.Sprintf(incidentDescriptions[what], service.Name)
}

// PublicDescription is what visitors read about an automatic incident: its
// description with the service's name of today and nothing else. The oldest ones
// have the service's URL next to the name.
func PublicDescription(service *models.Service, description string) string {
	key, _, ok := languages.Auto(description)
	if !ok {
		return AutoIncidentDescription(service, models.CheckResult{})
	}
	return languages.For(languages.English).Fill(key, "name", service.Name)
}

// autoIncidentUpdate is what the timeline of such an incident says
func autoIncidentUpdate(service *models.Service, status string) string {
	switch {
	case status == "resolved" && service.Type == Heartbeat:
		return service.Name + " has run again."
	case status == "resolved":
		return fmt.Sprintf("Service %s has recovered and is operational.", service.Name)
	case service.Type == Heartbeat:
		return service.Name + " is late or has failed. Investigating the issue."
	default:
		return fmt.Sprintf("Service %s was detected as down. Investigating the issue.", service.Name)
	}
}

// resolveAutoIncidents resolves any open auto-incidents for a recovered service
func (s *MonitorService) resolveAutoIncidents(tx *gorm.DB, service *models.Service, now time.Time) (tell bool, err error) {
	var incidents []models.Incident
	if err := tx.Where("service_id = ? AND is_manual = false AND resolved_at IS NULL", service.ID).
		Find(&incidents).Error; err != nil {
		return false, err
	}
	for i := range incidents {
		incident := &incidents[i]
		changes := map[string]interface{}{"status": "resolved", "resolved_at": now}
		if incident.OutageID == nil {
			// From a version before 0.5, which has sent its alert
			changes["outage_id"], changes["alerted_at"] = incident.ID, incident.StartedAt
		}
		if err := tx.Model(incident).Updates(changes).Error; err != nil {
			return false, err
		}
		if err := tx.Create(&models.IncidentUpdate{
			IncidentID: incident.ID,
			Status:     "resolved",
			Message:    autoIncidentUpdate(service, "resolved"),
		}).Error; err != nil {
			return false, err
		}
		log.Printf("🟢 Auto-incident resolved for service %s: %s", service.Name, incident.ID)
	}
	return len(incidents) > 0, nil
}

// recheckPause is how soon a failing service is checked again, see
// scheduler.Options
const recheckPause = 10 * time.Second

// NoticedAfter returns how long it takes until an outage of a service opens
// an incident, at best and at worst. A check that has to time out first adds
// that to every step.
func NoticedAfter(service models.Service) (from, to time.Duration) {
	if service.Type == Heartbeat {
		// A job that says that it failed is noticed at once, one that doesn't
		// run when its next report is overdue
		return 0, time.Duration(service.JobEvery+service.JobGrace)*time.Second + jobsLook
	}
	interval := time.Duration(service.CheckInterval) * time.Second
	recheck := min(recheckPause, interval)
	from = time.Duration(max(service.FailureThreshold, 1)-1) * recheck
	return from, from + interval
}
