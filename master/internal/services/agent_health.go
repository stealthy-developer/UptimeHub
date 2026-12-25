package services

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// Agent statuses
const (
	AgentStatusActive  = "active"
	AgentStatusOffline = "offline"
	// AgentStatusInactive is the built-in checks turned off on purpose, so no
	// alert goes out
	AgentStatusInactive = "inactive"
)

// AgentHealthService marks agents offline when their heartbeats stop, so the
// services they check don't keep showing a stale "up" forever
type AgentHealthService struct {
	db           *gorm.DB
	notifier     *notifier.Service
	offlineAfter time.Duration
	interval     time.Duration
}

// NewAgentHealthService creates an AgentHealthService. An agent is marked
// offline when no heartbeat arrived for offlineAfter.
func NewAgentHealthService(db *gorm.DB, n *notifier.Service, offlineAfter time.Duration) *AgentHealthService {
	if offlineAfter < time.Minute {
		offlineAfter = time.Minute
	}
	return &AgentHealthService{
		db:           db,
		notifier:     n,
		offlineAfter: offlineAfter,
		interval:     checkIntervalFor(offlineAfter),
	}
}

// checkIntervalFor returns how often to look for silent agents: a quarter of
// the offline threshold, between 10 and 30 seconds
func checkIntervalFor(offlineAfter time.Duration) time.Duration {
	interval := offlineAfter / 4
	if interval < 10*time.Second {
		interval = 10 * time.Second
	}
	if interval > 30*time.Second {
		interval = 30 * time.Second
	}
	return interval
}

// Start runs the offline check until ctx is cancelled
func (s *AgentHealthService) Start(ctx context.Context) {
	startedAt := time.Now()
	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				// After the master itself was down, every agent's last
				// heartbeat looks old. Give them one full offline window
				// to check in before marking anyone offline.
				if now.Sub(startedAt) < s.offlineAfter {
					continue
				}
				s.markSilentAgentsOffline(now)
			}
		}
	}()
	log.Printf("🩺 Agent health check started (offline after %s without a heartbeat)", s.offlineAfter)
}

// markSilentAgentsOffline sets agents without a recent heartbeat to offline,
// sets their services to "unknown" and sends an alert
func (s *AgentHealthService) markSilentAgentsOffline(now time.Time) {
	cutoff := now.Add(-s.offlineAfter)

	var silent []models.Agent
	if err := s.db.Where("status = ? AND COALESCE(last_heartbeat, created_at) < ?", AgentStatusActive, cutoff).
		Find(&silent).Error; err != nil {
		log.Printf("⚠️  Agent health check failed: %v", err)
		return
	}

	for _, agent := range silent {
		// Re-check the status in the update so a heartbeat that arrived in
		// the meantime wins
		res := s.db.Model(&models.Agent{}).
			Where("id = ? AND status = ?", agent.ID, AgentStatusActive).
			Update("status", AgentStatusOffline)
		if res.Error != nil || res.RowsAffected == 0 {
			continue
		}

		// The others are checked from another place too
		alone, err := onlyFrom(s.db, agent.ID, nil)
		if err != nil {
			log.Printf("⚠️  Looking up the services of agent %s failed: %v", agent.Name, err)
		}
		services := s.db.Model(&models.Service{}).Where("id IN ?", alone).Update("status", "unknown").RowsAffected

		log.Printf("📴 Agent %s marked offline (no heartbeat since %s); %d services set to unknown",
			agent.Name, lastSeen(agent).Format(time.RFC3339), services)

		if s.notifier != nil {
			unknown := func(svcs []models.Service) (n int) {
				for _, svc := range svcs {
					if slices.Contains(alone, svc.ID) {
						n++
					}
				}
				return n
			}
			s.notifier.NotifyAgentStatus(agent.Name, false, s.services(agent), unknown, now.Sub(lastSeen(agent)))
		}
	}
}

// AgentBackOnline sends a recovery alert for an agent that was offline
func (s *AgentHealthService) AgentBackOnline(agent *models.Agent) {
	log.Printf("📶 Agent %s is reporting again", agent.Name)
	if s.notifier != nil {
		s.notifier.NotifyAgentStatus(agent.Name, true, s.services(*agent), func(svcs []models.Service) int { return len(svcs) }, 0)
	}
}

// services returns everything that an agent checks, alone or with others
func (s *AgentHealthService) services(agent models.Agent) []models.Service {
	var svcs []models.Service
	if err := checkedBy(s.db, agent.ID).Find(&svcs).Error; err != nil {
		log.Printf("⚠️  Looking up the services of agent %q failed: %v", agent.Name, err)
	}
	return svcs
}

func lastSeen(agent models.Agent) time.Time {
	if agent.LastHeartbeat != nil {
		return *agent.LastHeartbeat
	}
	return agent.CreatedAt
}

// ReleaseAgentServices detaches services from agents that are about to be
// deleted, so none of them keeps showing its last status forever. Discovered
// services are deleted with their agent and their open automatic incidents
// are closed; services added by hand are kept as "unknown" without an agent,
// or with the next one that checks them.
func ReleaseAgentServices(tx *gorm.DB, agentIDs []uuid.UUID) error {
	if err := releasePlaces(tx, agentIDs); err != nil {
		return err
	}
	var discovered []uuid.UUID
	if err := tx.Model(&models.Service{}).
		Where("agent_id IN ? AND source = 'discovered'", agentIDs).
		Pluck("id", &discovered).Error; err != nil {
		return err
	}
	if len(discovered) > 0 {
		if err := RemoveServices(tx, discovered); err != nil {
			return err
		}
	}
	return tx.Model(&models.Service{}).
		Where("agent_id IN ?", agentIDs).
		Updates(map[string]interface{}{"agent_id": nil, "status": "unknown"}).Error
}

// RemoveServices deletes services and closes their open automatic incidents,
// which nothing would close any more
func RemoveServices(tx *gorm.DB, ids []uuid.UUID) error {
	if err := tx.Model(&models.Incident{}).
		Where("service_id IN ? AND is_manual = false AND resolved_at IS NULL", ids).
		Updates(map[string]interface{}{"status": "resolved", "resolved_at": time.Now(), "recovery_alerted_at": time.Now()}).Error; err != nil {
		return err
	}
	if err := tx.Where("service_id IN ?", ids).Delete(&models.ServicePlace{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", ids).Delete(&models.Service{}).Error
}
