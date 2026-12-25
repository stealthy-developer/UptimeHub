package main

import (
	"context"
	"errors"
	"log"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/stealthy-developer/UptimeHub/agent/internal/config"
	"github.com/stealthy-developer/UptimeHub/agent/internal/discovery"
	"github.com/stealthy-developer/UptimeHub/agent/internal/health"
	"github.com/stealthy-developer/UptimeHub/agent/internal/heartbeat"
	"github.com/stealthy-developer/UptimeHub/agent/internal/reporter"
	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/checks/scheduler"
)

// maxBatch is the most check results sent to the master in one request
const maxBatch = 500

// version is set at build time: -ldflags "-X main.version=0.1.0"
var version = "dev"

func main() {
	log.Printf("🚀 UptimeHub Agent %s starting...", version)

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("❌ Invalid configuration: %v", err)
	}

	// Enforce strict enrollment token policy
	if cfg.EnrollmentToken == "" {
		log.Fatalf("❌ FATAL: ENROLLMENT_TOKEN environment variable is missing. The agent cannot register without an authorized group token.")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Probes and metrics start first, so liveness works while registering
	state := health.NewState()
	health.Serve(ctx, cfg.HealthAddr, state)

	rep := reporter.NewReporter(cfg.MasterURL, cfg.AgentToken)
	auth := &authenticator{rep: rep, cfg: cfg}

	// Initialize Kubernetes discovery (optional — may fail outside K8s)
	disc, err := discovery.NewDiscovery(cfg.InCluster, cfg.KubeNamespace, discovery.Options{
		WatchChanges: cfg.WatchChanges,
		AllowPublic:  cfg.AllowPublic,
	})
	if err != nil {
		log.Printf("⚠️  Kubernetes discovery unavailable: %v", err)
		log.Println("   Agent will only monitor services configured in Master")
		disc = nil
	} else {
		auth.clusterID = disc.ClusterID
	}

	// Register with Master if no token provided. Keep trying while the master
	// is unreachable instead of crashing.
	if cfg.AgentToken == "" {
		log.Println("📝 No agent token found, registering with Master...")
		if err := auth.registerUntilDone(ctx); err != nil {
			log.Printf("🛑 Stopped before registering: %v", err)
			return
		}
	}
	state.SetRegistered()

	chk := checker.NewChecker(cfg.DefaultTimeout)
	results := scheduler.NewBuffer(cfg.ResultBufferSize)
	state.SetBufferLen(results.Len)
	sched := scheduler.New(chk.Check, results, scheduler.Options{
		DefaultInterval: cfg.DefaultInterval,
		RecheckInterval: cfg.RecheckInterval,
	})

	hb := heartbeat.NewHeartbeat(cfg.MasterURL, rep.Token, cfg.HeartbeatInterval, func() {
		auth.reregister(ctx)
	})
	hb.Start()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); sched.Run(ctx) }()
	go func() { defer wg.Done(); runConfigSync(ctx, cfg, disc, rep, sched, auth, state) }()
	go func() { defer wg.Done(); runReporter(ctx, cfg, rep, results, auth, state) }()

	<-ctx.Done()
	log.Println("🛑 Shutting down agent...")

	hb.Stop()
	wg.Wait()

	// Send what is left in the buffer before exiting
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := flush(flushCtx, rep, results); err != nil {
		log.Printf("⚠️  Could not send %d remaining results: %v", results.Len(), err)
	}

	log.Println("✅ Agent stopped")
}

// runConfigSync keeps the scheduler's targets in line with the master's
// config, and reports discovered Kubernetes services first so they are part
// of that config
func runConfigSync(ctx context.Context, cfg *config.Config, disc *discovery.Discovery, rep *reporter.Reporter, sched *scheduler.Scheduler, auth *authenticator, state *health.State) {
	synced := false
	for {
		syncDiscovery(ctx, disc, rep, auth)

		masterConfig, err := rep.FetchConfig(ctx)
		switch {
		case err == nil:
			sched.SetTargets(targetsFrom(masterConfig))
			state.ConfigSynced(len(masterConfig.Services))
			synced = true
			log.Printf("🔄 Config synced: %d services", len(masterConfig.Services))
		case ctx.Err() != nil:
			return
		default:
			log.Printf("⚠️  Config sync failed: %v", err)
			auth.handle(ctx, err)
		}

		// Until the first config arrives, retry quickly so checks start soon
		wait := cfg.ConfigSyncInterval
		if !synced && wait > 5*time.Second {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// targetsFrom converts the master's service config into check targets
func targetsFrom(cfg *reporter.ConfigResponse) []checker.Target {
	targets := make([]checker.Target, 0, len(cfg.Services))
	for _, svc := range cfg.Services {
		targets = append(targets, checker.Target{
			ServiceID:        svc.ID,
			Type:             svc.Type,
			URL:              svc.URL,
			Interval:         time.Duration(svc.CheckInterval) * time.Second,
			Timeout:          time.Duration(svc.Timeout) * time.Second,
			Retries:          svc.Retries,
			FailureThreshold: svc.FailureThreshold,
			Text:             svc.Text,
			StatusCodes:      svc.StatusCodes,
			Headers:          svc.Headers,
			Record:           svc.Record,
		})
	}
	return targets
}

// runReporter sends buffered results to the master every report interval.
// When the master is unreachable the results stay in the buffer and the
// agent waits longer between attempts, up to one minute.
func runReporter(ctx context.Context, cfg *config.Config, rep *reporter.Reporter, results *scheduler.Buffer, auth *authenticator, state *health.State) {
	wait := cfg.ReportInterval
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		pending := results.Len()
		err := flush(ctx, rep, results)
		if pending > 0 && ctx.Err() == nil {
			state.ReportResult(err, time.Now())
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("⚠️  Failed to report results (%d buffered): %v", results.Len(), err)
			auth.handle(ctx, err)
			wait = nextBackoff(wait, cfg.ReportInterval, time.Minute)
		} else {
			wait = cfg.ReportInterval
		}

		if dropped := results.Dropped(); dropped > 0 {
			state.AddDropped(uint64(dropped))
			log.Printf("⚠️  Result buffer full: dropped %d oldest results", dropped)
		}
	}
}

// nextBackoff doubles the wait after a failure, capped at max
func nextBackoff(current, base, max time.Duration) time.Duration {
	if current < base {
		current = base
	}
	next := current * 2
	if next > max {
		next = max
	}
	return next
}

// flush sends all buffered results in batches. On failure the unsent batch
// goes back to the front of the buffer.
func flush(ctx context.Context, rep *reporter.Reporter, results *scheduler.Buffer) error {
	for results.Len() > 0 {
		batch := results.Take(maxBatch)
		payloads := toPayloads(batch)
		if len(payloads) == 0 {
			continue
		}
		if err := rep.ReportResults(ctx, payloads); err != nil {
			results.Requeue(batch)
			return err
		}
	}
	return nil
}

func toPayloads(results []checker.CheckResult) []reporter.CheckResultPayload {
	payloads := make([]reporter.CheckResultPayload, 0, len(results))
	for _, r := range results {
		if r.Unclear { // it says nothing about the service
			continue
		}
		payloads = append(payloads, reporter.CheckResultPayload{
			ServiceID:    r.ServiceID,
			URL:          r.URL,
			StatusCode:   r.StatusCode,
			ResponseTime: r.ResponseTime,
			IsUp:         r.IsUp,
			ErrorMessage: r.ErrorMessage,
			CheckedAt:    r.CheckedAt,

			CertExpiresAt: r.CertExpiresAt,
		})
	}
	return payloads
}

// syncDiscovery discovers K8s services and reports them to the Master so they
// become monitored services assigned to this agent.
func syncDiscovery(ctx context.Context, disc *discovery.Discovery, rep *reporter.Reporter, auth *authenticator) {
	if disc == nil {
		return
	}

	discovered, complete, err := disc.Discover(ctx)
	if err != nil {
		log.Printf("⚠️  K8s discovery failed: %v", err)
		return
	}

	payloads := make([]reporter.DiscoveredServicePayload, 0, len(discovered))
	for _, d := range discovered {
		payload := reporter.DiscoveredServicePayload{
			Key:       d.Key,
			Name:      d.Name,
			Namespace: d.Namespace,
			Type:      d.Type,
			URL:       d.URL,
			Title:     d.Settings.Title,
			Group:     d.Settings.Group,
			Interval:  d.Settings.Interval,
			Public:    d.Settings.Public,
		}
		if d.Release != nil {
			release := reporter.ReleasePayload(*d.Release)
			payload.Release = &release
		}
		payloads = append(payloads, payload)
	}

	if err := rep.ReportDiscovered(ctx, payloads, complete); err != nil {
		log.Printf("⚠️  Failed to report discovered services: %v", err)
		auth.handle(ctx, err)
	}
}

// authenticator (re-)registers the agent with the master using the
// enrollment token, for example after the master rejected the agent token
type authenticator struct {
	rep *reporter.Reporter
	cfg *config.Config
	// clusterID looks up the cluster's ID; nil outside Kubernetes
	clusterID func(context.Context) (string, error)

	mu          sync.Mutex
	lastAttempt time.Time
}

// minReregisterGap stops several failing calls from registering at once
const minReregisterGap = 10 * time.Second

// handle re-registers when err says the agent token was rejected
func (a *authenticator) handle(ctx context.Context, err error) {
	if errors.Is(err, reporter.ErrUnauthorized) {
		a.reregister(ctx)
	}
}

// reregister registers again, at most once every minReregisterGap
func (a *authenticator) reregister(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if time.Since(a.lastAttempt) < minReregisterGap {
		return
	}
	a.lastAttempt = time.Now()

	log.Println("🔑 Agent token rejected by master, registering again...")
	if err := a.registerOnce(ctx); err != nil {
		log.Printf("⚠️  Re-registration failed: %v", err)
	}
}

func (a *authenticator) registerOnce(ctx context.Context) error {
	result, err := a.rep.Register(ctx, a.cfg.AgentName, a.lookUpCluster(ctx), a.cfg.EnrollmentToken, map[string]interface{}{
		"version": version,
		"ping":    checker.CanPing(),
	})
	if err != nil {
		return err
	}
	a.rep.SetToken(result.Token)
	log.Printf("✅ Registered as agent %s", result.AgentID)
	return nil
}

// lookUpCluster returns the cluster's ID, or "" when it can't be read. The
// master then recognizes the agent by its name alone.
func (a *authenticator) lookUpCluster(ctx context.Context) string {
	if a.clusterID == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	id, err := a.clusterID(ctx)
	if err != nil {
		log.Printf("⚠️  %v; give each cluster's agent its own name (AGENT_NAME)", err)
		return ""
	}
	return id
}

// registerUntilDone retries registration with backoff (up to one minute
// between attempts) until it succeeds or ctx is cancelled
func (a *authenticator) registerUntilDone(ctx context.Context) error {
	wait := time.Second
	for {
		err := a.registerOnce(ctx)
		if err == nil {
			return nil
		}
		log.Printf("⚠️  Registration failed, retrying in %s: %v", wait, err)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = nextBackoff(wait, time.Second, time.Minute)
	}
}
