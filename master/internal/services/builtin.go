package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/checks/scheduler"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
)

const (
	// BuiltinAgentName is what the master's own checks are called in the
	// agent list
	BuiltinAgentName = "Built-in"

	builtinSync      = 5 * time.Second  // picks up changed services and stores results
	builtinHeartbeat = 30 * time.Second // tells AgentHealthService it is alive
	builtinBatch     = 500              // most results stored at once
	builtinBuffer    = 10000            // most results kept while the database is away
)

// BuiltinChecks checks services from the master itself, so a small install
// needs no separate agent. It is an agent like any other (a row in agents,
// marked built_in) except that it talks to the database directly. It checks
// only the services assigned to it.
type BuiltinChecks struct {
	db      *gorm.DB
	monitor *MonitorService
	health  *AgentHealthService
	check   scheduler.CheckFunc
	sync    time.Duration
	docker  *Docker // nil without DOCKER_HOST
	wg      sync.WaitGroup

	connection *Connection // nil without INTERNET_CHECK
}

// NewBuiltinChecks creates the built-in checks; Start runs them. docker may
// be nil.
func NewBuiltinChecks(db *gorm.DB, monitor *MonitorService, health *AgentHealthService, docker *Docker) *BuiltinChecks {
	return &BuiltinChecks{
		db:      db,
		monitor: monitor,
		health:  health,
		check:   docker.Check(checker.NewChecker(10 * time.Second).Check),
		sync:    builtinSync,
		docker:  docker,
	}
}

// WatchConnection holds back failures of public addresses while this server
// has no internet connection. Call it before Start.
func (b *BuiltinChecks) WatchConnection(c *Connection) { b.connection = c }

// Start checks services until ctx is cancelled; Wait blocks until the last
// results are stored
func (b *BuiltinChecks) Start(ctx context.Context) {
	results := scheduler.NewBuffer(builtinBuffer)
	check := b.check
	if b.connection != nil {
		guard := b.connection.guard()
		check = guard.Check(check)
		go guard.Watch(ctx)
	}
	sched := scheduler.New(check, results, scheduler.Options{})

	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		var checks sync.WaitGroup
		checks.Add(1)
		go func() { defer checks.Done(); sched.Run(ctx) }()

		b.run(ctx, sched, results)
		checks.Wait()
		b.store(b.agentID(), results)
	}()
	log.Println("🔎 Built-in checks started")
	if b.docker != nil {
		b.docker.Start(ctx, b.agentID)
	}
}

// Wait blocks until the checks have stopped
func (b *BuiltinChecks) Wait() {
	b.wg.Wait()
	if b.docker != nil {
		b.docker.Wait()
	}
}

func (b *BuiltinChecks) run(ctx context.Context, sched *scheduler.Scheduler, results *scheduler.Buffer) {
	ticker := time.NewTicker(b.sync)
	defer ticker.Stop()

	var agentID uuid.UUID
	var lastBeat time.Time
	for {
		if agentID == uuid.Nil {
			agent, err := b.ensureAgent()
			if err != nil {
				log.Printf("⚠️  Built-in checks could not start yet: %v", err)
			} else {
				agentID, lastBeat = agent.ID, time.Time{}
			}
		}
		if agentID != uuid.Nil && time.Since(lastBeat) >= builtinHeartbeat {
			switch found, err := b.heartbeat(agentID); {
			case err != nil:
				log.Printf("⚠️  Built-in checks: heartbeat failed: %v", err)
			case !found: // the data was deleted, as `make demo-reset` does
				agentID = uuid.Nil
			default:
				lastBeat = time.Now()
			}
		}
		if agentID != uuid.Nil {
			b.store(agentID, results)
			if b.connection != nil {
				b.connection.look(agentID, time.Now())
			}
			if targets, err := b.targets(agentID); err != nil {
				log.Printf("⚠️  Built-in checks: loading services failed: %v", err)
			} else {
				sched.SetTargets(targets)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ensureAgent returns the built-in agent, creating it on the first start
func (b *BuiltinChecks) ensureAgent() (*models.Agent, error) {
	var agent models.Agent
	err := b.db.Where("built_in").First(&agent).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return &agent, err
	}
	// Every agent has a token. Nobody gets to know this one, so nothing can
	// report results in its name.
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	now := time.Now()
	agent = models.Agent{
		Name:          BuiltinAgentName,
		Token:         security.HashToken(hex.EncodeToString(secret)),
		Status:        AgentStatusActive,
		LastHeartbeat: &now,
		BuiltIn:       true,
	}
	return &agent, b.db.Create(&agent).Error
}

// agentID returns the built-in agent's ID, or uuid.Nil when there is none
func (b *BuiltinChecks) agentID() uuid.UUID { return BuiltinAgentID(b.db) }

// BuiltinAgentID returns the ID of the master's own agent, or uuid.Nil when
// there is none, as in the first moments of a new install
func BuiltinAgentID(db *gorm.DB) uuid.UUID {
	var agent models.Agent
	if err := db.Where("built_in").Limit(1).Find(&agent).Error; err != nil {
		return uuid.Nil
	}
	return agent.ID
}

// heartbeat marks the agent as alive and reports whether it still exists
func (b *BuiltinChecks) heartbeat(agentID uuid.UUID) (bool, error) {
	var agent models.Agent
	if err := b.db.Limit(1).Find(&agent, "id = ?", agentID).Error; err != nil {
		return false, err
	}
	if agent.ID == uuid.Nil {
		return false, nil
	}
	err := b.db.Model(&models.Agent{}).Where("id = ?", agentID).
		Updates(map[string]interface{}{"last_heartbeat": time.Now(), "status": AgentStatusActive}).Error
	if err == nil && agent.Status == AgentStatusOffline && b.health != nil {
		b.health.AgentBackOnline(&agent)
	}
	return true, err
}

// targets returns what to check. Jobs report themselves, see Jobs.
func (b *BuiltinChecks) targets(agentID uuid.UUID) ([]checker.Target, error) {
	svcs, err := ServicesOf(b.db, agentID)
	if err != nil {
		return nil, err
	}
	targets := make([]checker.Target, 0, len(svcs))
	for _, svc := range svcs {
		targets = append(targets, checker.Target{
			ServiceID:        svc.ID.String(),
			Type:             svc.Type,
			URL:              svc.URL,
			Interval:         time.Duration(svc.CheckInterval) * time.Second,
			Timeout:          time.Duration(svc.Timeout) * time.Second,
			Retries:          svc.Retries,
			FailureThreshold: svc.FailureThreshold,

			Text:        svc.ExpectText,
			StatusCodes: svc.StatusCodes,
			Headers:     svc.Headers,
			Record:      svc.DNSRecord,
		})
	}
	return targets, nil
}

// store saves the waiting results the way an agent's report is saved. When
// the database is away they stay in the buffer.
func (b *BuiltinChecks) store(agentID uuid.UUID, results *scheduler.Buffer) {
	for agentID != uuid.Nil && results.Len() > 0 {
		batch := results.Take(builtinBatch)
		rows := make([]models.CheckResult, 0, len(batch))
		var unclear []uuid.UUID
		for _, r := range batch {
			id, err := uuid.Parse(r.ServiceID)
			if err != nil {
				continue
			}
			if r.Unclear {
				unclear = append(unclear, id)
				continue
			}
			rows = append(rows, models.CheckResult{
				ServiceID:    id,
				StatusCode:   r.StatusCode,
				ResponseTime: r.ResponseTime,
				IsUp:         r.IsUp,
				ErrorMessage: r.ErrorMessage,
				CheckedAt:    r.CheckedAt,

				CertExpiresAt: r.CertExpiresAt,
			})
		}
		_, _, err := b.monitor.ProcessCheckResults(agentID, rows)
		if err == nil {
			err = b.monitor.Unclear(agentID, unclear)
		}
		if err != nil {
			log.Printf("⚠️  Built-in checks: storing %d results failed: %v", len(rows), err)
			results.Requeue(batch)
			return
		}
	}
	if dropped := results.Dropped(); dropped > 0 {
		log.Printf("⚠️  Built-in checks: dropped the %d oldest results while the database was away", dropped)
	}
}

// Disable marks the built-in checks as turned off (BUILTIN_CHECKS=false).
// Services that no agent checks show as "unknown", because nobody does now, and keep
// their place for when the checks are turned on again.
func (b *BuiltinChecks) Disable() error {
	id := b.agentID()
	if id == uuid.Nil {
		return nil
	}
	return b.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Agent{}).Where("id = ?", id).Update("status", AgentStatusInactive).Error; err != nil {
			return err
		}
		alone, err := onlyFrom(tx, id, nil)
		if err != nil {
			return err
		}
		return tx.Model(&models.Service{}).Where("id IN ?", alone).Update("status", "unknown").Error
	})
}
