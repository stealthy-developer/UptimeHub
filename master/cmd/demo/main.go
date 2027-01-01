// Command demo fills a development database with realistic sample data, so
// you can try UptimeHub (or take screenshots of it) without a Kubernetes
// cluster: two clusters with agents, a dozen services, 90 days of uptime
// history, an open incident, past incidents, scheduled maintenance and alert
// channels.
//
//	go run ./cmd/demo           # seed an empty database
//	go run ./cmd/demo -reset    # delete existing data first, then seed
//	go run ./cmd/demo -live     # seed, then keep writing fresh check results
//
// It reads the same database settings as the master and refuses to
// run unless APP_ENV is "development". Every name, URL and address it writes
// is made up.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"math"
	mrand "math/rand/v2"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/security"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// checkEvery is how often seeded and live check results are written
const checkEvery = 5 * time.Minute

// liveEvery is how often -live writes a new round of check results
const liveEvery = 30 * time.Second

// slowFor is since when the slow service is slow, with answers that take
// slowLatency milliseconds
const (
	slowFor     = 47 * time.Minute
	slowLatency = 2600
)

func main() {
	reset := flag.Bool("reset", false, "delete all existing data before seeding")
	live := flag.Bool("live", false, "after seeding, keep writing check results and heartbeats until stopped")
	flag.Parse()

	cfg := config.Load()
	if !cfg.IsDevelopment() {
		log.Fatal("❌ The demo seed only runs with APP_ENV=development, so it can't touch a real database")
	}

	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatalf("❌ %v", err)
	}

	if *reset {
		if err := resetData(db); err != nil {
			log.Fatalf("❌ Reset failed: %v", err)
		}
		log.Println("🧹 Existing data deleted")
	}

	var count int64
	db.Model(&models.Service{}).Count(&count)
	if count > 0 {
		log.Printf("ℹ️  The database already has %d services, so nothing was seeded. Run with -reset to replace them with demo data.", count)
	} else {
		services.SeedDefaultAdmin(db, cfg)
		d := newDemo(db, time.Now().UTC())
		if err := db.Transaction(func(tx *gorm.DB) error {
			d.db = tx
			return d.seed()
		}); err != nil {
			log.Fatalf("❌ Seeding failed: %v", err)
		}
		d.db = db
		log.Printf("✅ Demo data seeded: %d services on %d agents. Sign in at /admin/login as %s (password admin123 unless ADMIN_PASSWORD is set).",
			len(d.services), len(d.agents), cfg.AdminEmail)
	}

	if !*live {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runLive(ctx, db); err != nil {
		log.Printf("❌ %v", err)
		os.Exit(1)
	}
}

// resetData deletes every row the demo writes (and anything else in those
// tables), keeping the schema
func resetData(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, table := range []string{"alert_logs", "notification_channels", "incident_updates", "incidents", "changes",
			"maintenance_windows", "uptime_aggregations", "check_summaries", "check_results", "service_places", "services", "agents", "agent_groups",
			"visitor_mails", "subscribers"} {
			if err := tx.Exec("DELETE FROM " + table).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// demoService describes one sample service and how it behaves
type demoService struct {
	Name     string
	Group    string
	Agent    string // key into demo.agents; "self" is the master itself
	FailsIn  string // another agent that checks it, and can't reach it right now
	Type     string // http, tcp or heartbeat
	URL      string
	Public   bool
	Source   string // manual or discovered
	Key      string // discovery key for discovered services
	Status   string // current status
	Latency  int    // typical response time in ms
	Interval int    // check interval in seconds
	Version  string // what runs behind it
	CertDays int    // days until its TLS certificate runs out, 0 without one
	JobEvery int    // for a scheduled job, in seconds
	SlowMs   int    // slow from this many milliseconds, 0 for never
	Text     string // must be in the answer
	Record   string // for dns
	Headers  models.StringMap
	// BadDays maps "days ago" to that day's uptime percentage, for days that
	// were not a clean 100%
	BadDays map[int]float64
}

var demoServices = []demoService{
	// Storefront: what customers see
	{Name: "Web App", Group: "Storefront", Agent: "eu", Type: "http", URL: "http://storefront.shop.svc.cluster.local:3000/health",
		Public: true, Source: "discovered", Key: "svc/shop/storefront", Status: "up", Latency: 84, Interval: 30,
		Version: "demo-shop/storefront:5.12.0",
		BadDays: map[int]float64{41: 99.62, 17: 99.89}},
	{Name: "Checkout API", Group: "Storefront", Agent: "eu", Type: "http", URL: "http://checkout.shop.svc.cluster.local:8080/healthz",
		Public: true, Source: "discovered", Key: "svc/shop/checkout", Status: "up", Latency: 121, Interval: 30,
		Version: "demo-shop/checkout:2.8.1",
		BadDays: map[int]float64{63: 98.40, 6: 97.92}},
	{Name: "Product Search", Group: "Storefront", Agent: "eu", Type: "http", URL: "http://search.shop.svc.cluster.local:9200/_cluster/health",
		Public: true, Source: "discovered", Key: "svc/shop/search", Status: "degraded", Latency: 420, Interval: 30, SlowMs: 1000,
		Version: "demo-shop/search:4.2.0",
		BadDays: map[int]float64{52: 99.31, 23: 96.70, 1: 98.95, 0: 94.80}},
	{Name: "Image CDN", Group: "Storefront", Agent: "us", Type: "http", URL: "https://images.demo-shop.example/health",
		Public: true, Source: "discovered", Key: "ing/media/images/images.demo-shop.example", Status: "up", Latency: 38, Interval: 60,
		CertDays: 9},

	// Platform: shared backend services
	{Name: "Auth Service", Group: "Platform", Agent: "eu", Type: "http", URL: "http://auth.platform.svc.cluster.local:8080/health",
		Public: true, Source: "discovered", Key: "svc/platform/auth", Status: "up", Latency: 46, Interval: 30,
		BadDays: map[int]float64{35: 99.79}},
	{Name: "Payments Webhooks", Group: "Platform", Agent: "us", Type: "http", URL: "http://payments-webhooks.platform.svc.cluster.local:8080/health",
		Public: true, Source: "discovered", Key: "svc/platform/payments-webhooks", Status: "up", Latency: 97, Interval: 30,
		BadDays: map[int]float64{28: 99.44}},
	{Name: "Notifications", Group: "Platform", Agent: "us", Type: "http", URL: "http://notifications.platform.svc.cluster.local:8080/health",
		Public: true, Source: "discovered", Key: "svc/platform/notifications", Status: "up", Latency: 72, Interval: 60},
	{Name: "Public API", Group: "Platform", Agent: "us", FailsIn: "eu", Type: "http", URL: "https://api.demo-shop.example/v1/health",
		Public: true, Source: "manual", Status: "up", Latency: 133, Interval: 30, CertDays: 71,
		Text: `"status":"ok"`, Headers: models.StringMap{"Authorization": "Bearer demo"},
		BadDays: map[int]float64{70: 99.10, 12: 99.72}},

	// Data: databases and caches, checked over TCP
	{Name: "Orders Database", Group: "Data", Agent: "eu", Type: "tcp", URL: "orders-db.data.svc.cluster.local:5432",
		Public: true, Source: "discovered", Key: "svc/data/orders-db", Status: "up", Latency: 3, Interval: 30},
	{Name: "Session Cache", Group: "Data", Agent: "eu", Type: "tcp", URL: "redis.data.svc.cluster.local:6379",
		Public: true, Source: "discovered", Key: "svc/data/redis", Status: "up", Latency: 1, Interval: 30,
		BadDays: map[int]float64{6: 99.65}},

	// Internal tools: monitored, but hidden from the public status page
	{Name: "Mail record", Group: "Internal", Agent: "us", Type: "dns", URL: "demo-shop.example", Record: "MX", Text: "mail.demo-shop.example",
		Public: false, Source: "manual", Status: "up", Latency: 12, Interval: 300},
	{Name: "Grafana", Group: "Internal", Agent: "eu", Type: "http", URL: "http://grafana.monitoring.svc.cluster.local:3000/api/health",
		Public: false, Source: "discovered", Key: "svc/monitoring/grafana", Status: "up", Latency: 58, Interval: 60},
	{Name: "Argo CD", Group: "Internal", Agent: "us", Type: "http", URL: "http://argocd-server.argocd.svc.cluster.local:8080/healthz",
		Public: false, Source: "discovered", Key: "svc/argocd/argocd-server", Status: "up", Latency: 64, Interval: 60},
	{Name: "Staging Storefront", Group: "Internal", Agent: "staging", Type: "http", URL: "http://storefront.shop.svc.cluster.local:3000/health",
		Public: false, Source: "discovered", Key: "svc/shop/storefront", Status: "unknown", Latency: 95, Interval: 60},
	{Name: "Nightly database backup", Group: "Internal", Agent: "self", Type: services.Heartbeat,
		Public: false, Source: "manual", Status: "up", Interval: 60, JobEvery: 86400,
		BadDays: map[int]float64{33: 91.67}},
}

// demoAgent describes one sample agent
type demoAgent struct {
	Key     string
	Name    string
	Group   string
	Cluster string
	Online  bool
}

var demoAgents = []demoAgent{
	{Key: "eu", Name: "prod-eu-west-1", Group: "production", Cluster: "prod-eu-west-1", Online: true},
	{Key: "us", Name: "prod-us-east-1", Group: "production", Cluster: "prod-us-east-1", Online: true},
	// An agent that stopped reporting: shows how UptimeHub flags a dead agent
	{Key: "staging", Name: "staging-eu", Group: "staging", Cluster: "staging-eu", Online: false},
}

type demo struct {
	db       *gorm.DB
	now      time.Time
	rnd      *mrand.Rand
	groups   map[string]uuid.UUID
	agents   map[string]uuid.UUID
	services map[string]uuid.UUID
}

func newDemo(db *gorm.DB, now time.Time) *demo {
	return &demo{
		db:       db,
		now:      now,
		rnd:      mrand.New(mrand.NewPCG(42, 2026)), //nolint:gosec // G404: sample data, not security; fixed seed gives the same data every run
		groups:   map[string]uuid.UUID{},
		agents:   map[string]uuid.UUID{},
		services: map[string]uuid.UUID{},
	}
}

func (d *demo) seed() error {
	steps := []func() error{d.seedAgents, d.seedServices, d.seedHistory, d.seedIncidents, d.seedChanges, d.seedMaintenance, d.seedChannels, d.seedSubscribers}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// randomTokenHash returns the stored form of a fresh random token. Demo
// tokens are never shown, so nothing can enroll with them.
func randomTokenHash() string { return security.HashToken(randomToken()) }

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (d *demo) seedAgents() error {
	for _, a := range demoAgents {
		groupID, ok := d.groups[a.Group]
		if !ok {
			groupID = uuid.New()
			group := models.AgentGroup{ID: groupID, Name: a.Group, Token: randomTokenHash(),
				CreatedAt: d.now.AddDate(0, -4, 0)}
			if err := d.db.Create(&group).Error; err != nil {
				return fmt.Errorf("agent group %s: %w", a.Group, err)
			}
			d.groups[a.Group] = groupID
		}

		status := services.AgentStatusActive
		heartbeat := d.now.Add(-12 * time.Second)
		if !a.Online {
			status = services.AgentStatusOffline
			heartbeat = d.now.Add(-3*time.Hour - 17*time.Minute)
		}
		id := uuid.New()
		agent := models.Agent{
			ID:            id,
			AgentGroupID:  &groupID,
			Name:          a.Name,
			Token:         randomTokenHash(),
			Status:        status,
			LastHeartbeat: &heartbeat,
			Metadata:      models.JSON{"version": "v1.3.0", "cluster": a.Cluster, "ping": true},
			CreatedAt:     d.now.AddDate(0, -4, 2),
		}
		if err := d.db.Create(&agent).Error; err != nil {
			return fmt.Errorf("agent %s: %w", a.Name, err)
		}
		d.agents[a.Key] = id
	}

	// The master makes its own agent when it starts, so it may be there already
	self := services.BuiltinAgentID(d.db)
	if self == uuid.Nil {
		agent := models.Agent{ID: uuid.New(), Name: services.BuiltinAgentName, Token: randomTokenHash(), Status: services.AgentStatusActive,
			LastHeartbeat: &d.now, BuiltIn: true}
		if err := d.db.Create(&agent).Error; err != nil {
			return fmt.Errorf("built-in agent: %w", err)
		}
		self = agent.ID
	}
	d.agents["self"] = self
	return nil
}

func (d *demo) seedServices() error {
	for _, s := range demoServices {
		agentID := d.agents[s.Agent]
		id := uuid.New()
		svc := models.Service{
			ID:               id,
			AgentID:          &agentID,
			Name:             s.Name,
			Type:             s.Type,
			URL:              s.URL,
			CheckInterval:    s.Interval,
			Timeout:          10,
			Retries:          1,
			FailureThreshold: 3,
			Status:           s.Status,
			IsPublic:         s.Public,
			GroupName:        s.Group,
			Source:           s.Source,
			DiscoveryKey:     s.Key,
			Version:          s.Version,
			SlowMs:           s.SlowMs,
			ExpectText:       s.Text,
			DNSRecord:        s.Record,
			Headers:          s.Headers,
			CreatedAt:        d.now.AddDate(0, -3, 0),
		}
		if s.Status == "degraded" {
			since := d.now.Add(-slowFor)
			svc.SlowSince, svc.SlowWarnedAt = &since, &d.now
		}
		if s.FailsIn != "" {
			svc.AlsoFrom = models.UUIDArray{d.agents[s.FailsIn]}
		}
		if s.CertDays > 0 {
			expires := d.now.AddDate(0, 0, s.CertDays).Add(5 * time.Hour)
			svc.CertExpiresAt = &expires
			svc.CertWarned = 14 // the first warning went out already
		}
		if s.JobEvery > 0 {
			if err := services.SetUpJob(&svc, s.JobEvery, 0); err != nil {
				return fmt.Errorf("job %s: %w", s.Name, err)
			}
			last := time.Date(d.now.Year(), d.now.Month(), d.now.Day(), 2, 4, 0, 0, time.UTC)
			if last.After(d.now) {
				last = last.AddDate(0, 0, -1)
			}
			svc.LastPingAt = &last
		}
		if err := d.db.Create(&svc).Error; err != nil {
			return fmt.Errorf("service %s: %w", s.Name, err)
		}
		if err := d.seedPlaces(s, svc); err != nil {
			return fmt.Errorf("places of %s: %w", s.Name, err)
		}
		d.services[s.Name] = id
	}
	return nil
}

// seedPlaces writes what each agent sees of a service that two of them check.
// People were told already that one can't reach it, so no alert goes out.
func (d *demo) seedPlaces(s demoService, svc models.Service) error {
	if s.FailsIn == "" {
		return nil
	}
	since, told := d.now.Add(-26*time.Minute), d.now.Add(-21*time.Minute)
	return d.db.Create(&[]models.ServicePlace{
		{ServiceID: svc.ID, AgentID: *svc.AgentID, IsUp: true, StatusCode: 200, ResponseTime: s.Latency, CheckedAt: d.now, SeenAt: d.now},
		{ServiceID: svc.ID, AgentID: svc.AlsoFrom[0], ErrorMessage: "dial tcp 203.0.113.20:443: i/o timeout", CheckedAt: d.now, SeenAt: d.now,
			Failures: 52, FailingSince: &since, WarnedAt: &told},
	}).Error
}

// seedHistory writes 89 days of daily uptime aggregations, hourly
// aggregations for the last day, and raw check results since the start of
// yesterday, so the service pages have a full day of response times. The
// master's aggregator recomputes both days from those check results, so they
// stay consistent while the demo runs.
func (d *demo) seedHistory() error {
	today := time.Date(d.now.Year(), d.now.Month(), d.now.Day(), 0, 0, 0, 0, time.UTC)

	for _, s := range demoServices {
		id := d.services[s.Name]
		agentID := d.agents[s.Agent]
		checksPerDay := int((24 * time.Hour) / (time.Duration(s.Interval) * time.Second))

		var aggs []models.UptimeAggregation
		for daysAgo := 89; daysAgo >= 1; daysAgo-- {
			start := today.AddDate(0, 0, -daysAgo)
			pct := 100.0
			if bad, ok := s.BadDays[daysAgo]; ok {
				pct = bad
			}
			good := int(math.Round(float64(checksPerDay) * pct / 100))
			aggs = append(aggs, models.UptimeAggregation{
				ID: uuid.New(), ServiceID: id, PeriodStart: start, PeriodEnd: start.AddDate(0, 0, 1),
				PeriodType: "daily", TotalChecks: checksPerDay, Successful: good,
				UptimePct: math.Round(float64(good)/float64(checksPerDay)*10000) / 100, AvgResponseMs: d.jitter(s.Latency),
			})
		}
		for hoursAgo := 24; hoursAgo >= 1; hoursAgo-- {
			start := d.now.Truncate(time.Hour).Add(-time.Duration(hoursAgo) * time.Hour)
			total := int(time.Hour / (time.Duration(s.Interval) * time.Second))
			aggs = append(aggs, models.UptimeAggregation{
				ID: uuid.New(), ServiceID: id, PeriodStart: start, PeriodEnd: start.Add(time.Hour),
				PeriodType: "hourly", TotalChecks: total, Successful: total, UptimePct: 100,
				AvgResponseMs: d.jitter(s.Latency),
			})
		}
		if err := d.db.CreateInBatches(aggs, 200).Error; err != nil {
			return fmt.Errorf("history for %s: %w", s.Name, err)
		}

		// The staging agent went silent hours ago, so it has no recent checks
		if s.Agent == "staging" {
			continue
		}
		var results []models.CheckResult
		for t := today.AddDate(0, 0, -1); t.Before(d.now); t = t.Add(checkEvery) {
			daysAgo := 0
			if t.Before(today) {
				daysAgo = 1
			}
			pct := 100.0
			if bad, ok := s.BadDays[daysAgo]; ok {
				pct = bad
			}
			results = append(results, d.checkResult(s, id, agentID, t, pct))
		}
		if s.Status == "degraded" {
			slow := s
			slow.Latency = slowLatency
			for i := range results {
				if results[i].CheckedAt.After(d.now.Add(-slowFor)) {
					results[i] = d.checkResult(slow, id, agentID, results[i].CheckedAt, 100)
				}
			}
		}
		if err := d.db.CreateInBatches(results, 500).Error; err != nil {
			return fmt.Errorf("check results for %s: %w", s.Name, err)
		}
	}

	// Today's daily row, matching the check results just written, so the
	// status page is complete before the aggregator's first run
	var days []models.UptimeAggregation
	if err := d.db.Raw(`
		SELECT service_id, COUNT(*) AS total_checks, COUNT(*) FILTER (WHERE is_up) AS successful,
		       CAST(AVG(response_time) AS integer) AS avg_response_ms
		FROM check_results WHERE checked_at >= ? GROUP BY service_id`, today).Scan(&days).Error; err != nil {
		return err
	}
	for i := range days {
		day := &days[i]
		day.PeriodType, day.PeriodStart, day.PeriodEnd = "daily", today, today.AddDate(0, 0, 1)
		day.UptimePct = math.Round(float64(day.Successful)/float64(day.TotalChecks)*10000) / 100
	}
	if len(days) == 0 { // just after midnight
		return nil
	}
	return d.db.Create(&days).Error
}

// checkResult makes one check result for a service whose day has the given
// uptime percentage
func (d *demo) checkResult(s demoService, id, agentID uuid.UUID, at time.Time, dayPct float64) models.CheckResult {
	up := d.rnd.Float64()*100 < dayPct
	r := models.CheckResult{ID: uuid.New(), ServiceID: id, AgentID: agentID, IsUp: up, CheckedAt: at, CreatedAt: at}
	switch {
	case up && s.Type == "http":
		r.StatusCode = 200
		r.ResponseTime = d.jitter(s.Latency)
	case s.Type == services.Heartbeat:
		if !up {
			r.ErrorMessage = "Job is late: last report 26h ago, expected every 24h"
		}
	case up:
		r.ResponseTime = d.jitter(s.Latency)
	case s.Type == "http":
		r.StatusCode = 503
		r.ResponseTime = d.jitter(s.Latency * 3)
		r.ErrorMessage = "unhealthy status code: 503"
	default:
		r.ErrorMessage = "TCP connection failed: dial tcp: i/o timeout"
		r.ResponseTime = 10000
	}
	return r
}

// jitter returns ms ±20%
func (d *demo) jitter(ms int) int {
	if ms <= 1 {
		return 1
	}
	return int(float64(ms) * (0.8 + 0.4*d.rnd.Float64()))
}

func (d *demo) seedIncidents() error {
	type update struct {
		ago     time.Duration
		status  string
		message string
	}
	refused := models.CheckResult{ErrorMessage: "TCP connection failed: connect: connection refused"}
	incidents := []struct {
		service  string
		title    string
		desc     string
		severity string
		check    models.CheckResult // the one that failed
		manual   bool
		started  time.Duration // ago
		duration time.Duration // 0 = still open
		status   string
		updates  []update
		outage   int    // the same for services that failed together
		takenBy  string // who looks after it
	}{
		{
			service: "Product Search", title: "Slow search results",
			desc:     "Search requests are taking several seconds for some customers.",
			severity: "minor", manual: true, started: 47 * time.Minute, status: "identified", takenBy: "Sam Rivera",
			updates: []update{
				{47 * time.Minute, "investigating", "We are looking into slow search responses."},
				{22 * time.Minute, "identified", "A search index rebuild is using most of the cluster's capacity. Results are correct but slower. We are throttling the rebuild."},
			},
		},
		{
			service: "Checkout API", title: "Checkout API is experiencing issues", check: refused, outage: 1,
			severity: "major", started: 6*24*time.Hour + 3*time.Hour, duration: 31 * time.Minute, status: "resolved",
			updates: []update{
				{6*24*time.Hour + 3*time.Hour, "investigating", "Service Checkout API was detected as down. Investigating the issue."},
				{6*24*time.Hour + 2*time.Hour + 29*time.Minute, "resolved", "Service Checkout API has recovered and is operational."},
			},
		},
		{
			service: "Session Cache", title: "Session Cache is experiencing issues", check: refused, outage: 1,
			severity: "major", started: 6*24*time.Hour + 3*time.Hour - 20*time.Second, duration: 5 * time.Minute, status: "resolved",
			updates: []update{
				{6*24*time.Hour + 3*time.Hour - 20*time.Second, "investigating", "Service Session Cache was detected as down. Investigating the issue."},
				{6*24*time.Hour + 2*time.Hour + 55*time.Minute - 20*time.Second, "resolved", "Service Session Cache has recovered and is operational."},
			},
		},
		{
			service: "Product Search", title: "Product Search is experiencing issues", check: models.CheckResult{StatusCode: 503},
			severity: "major", started: 23*24*time.Hour + 9*time.Hour, duration: 48 * time.Minute, status: "resolved",
			updates: []update{
				{23*24*time.Hour + 9*time.Hour, "investigating", "Service Product Search was detected as down. Investigating the issue."},
				{23*24*time.Hour + 8*time.Hour + 12*time.Minute, "resolved", "Service Product Search has recovered and is operational."},
			},
		},
		{
			service: "Payments Webhooks", title: "Delayed payment confirmations",
			desc:     "Payment confirmations were delayed by up to 10 minutes after a provider outage.",
			severity: "minor", manual: true, started: 28*24*time.Hour + 14*time.Hour, duration: 2 * time.Hour, status: "resolved",
			updates: []update{
				{28*24*time.Hour + 14*time.Hour, "investigating", "Payment confirmations are arriving late."},
				{28*24*time.Hour + 13*time.Hour, "monitoring", "Our payment provider has fixed the issue on their side. Queued confirmations are being processed."},
				{28*24*time.Hour + 12*time.Hour, "resolved", "All delayed confirmations have been delivered."},
			},
		},
	}

	outages := map[int]uuid.UUID{}
	for _, inc := range incidents {
		serviceID := d.services[inc.service]
		started := d.now.Add(-inc.started)
		desc, cause := inc.desc, ""
		if !inc.manual {
			cause = services.FailureReason(inc.check)
			desc = services.AutoIncidentDescription(&models.Service{Name: inc.service}, inc.check)
		}
		row := models.Incident{
			ID: uuid.New(), ServiceID: &serviceID, Title: inc.title, Description: desc,
			Status: inc.status, Severity: inc.severity, Cause: cause, StartedAt: started, IsManual: inc.manual,
			CreatedAt: started,
		}
		if inc.takenBy != "" {
			taken := started.Add(3 * time.Minute)
			row.TakenBy, row.TakenAt = inc.takenBy, &taken
		}
		if inc.duration > 0 {
			resolved := started.Add(inc.duration)
			row.ResolvedAt = &resolved
		}
		if !inc.manual {
			outage, ok := outages[inc.outage]
			if !ok || inc.outage == 0 {
				outage = uuid.New()
				outages[inc.outage] = outage
			}
			// Nobody has to be told about these any more
			row.OutageID, row.AlertedAt, row.RecoveryAlertedAt = &outage, &row.StartedAt, row.ResolvedAt
		}
		if err := d.db.Create(&row).Error; err != nil {
			return fmt.Errorf("incident %q: %w", inc.title, err)
		}
		for _, u := range inc.updates {
			upd := models.IncidentUpdate{ID: uuid.New(), IncidentID: row.ID, Status: u.status, Message: u.message,
				CreatedAt: d.now.Add(-u.ago), MailedAt: &d.now}
			if err := d.db.Create(&upd).Error; err != nil {
				return fmt.Errorf("incident update: %w", err)
			}
		}
	}
	return nil
}

// seedChanges writes what happened to services before their incidents
func (d *demo) seedChanges() error {
	const day = 24 * time.Hour
	for _, c := range []struct {
		service, kind, summary string
		times                  int
		ago                    time.Duration
	}{
		{"Checkout API", services.ChangeVersion, "New version: demo-shop/checkout:2.7.4 → demo-shop/checkout:2.8.0", 1, 6*day + 3*time.Hour + 4*time.Minute},
		{"Checkout API", services.ChangeVersion, "New version: demo-shop/checkout:2.8.0 → demo-shop/checkout:2.8.1", 1, 6*day + 2*time.Hour + 30*time.Minute},
		{"Product Search", services.ChangeVersion, "New version: demo-shop/search:4.1.3 → demo-shop/search:4.2.0", 1, 23*day + 9*time.Hour + 6*time.Minute},
		{"Product Search", services.ChangeRestart, "Restarted", 3, 23*day + 8*time.Hour + 20*time.Minute},
		{"Product Search", services.ChangeRestart, "Started again with new settings", 1, 26 * time.Hour},
		{"Public API", services.ChangeCertificate, "New TLS certificate, valid until " + d.now.AddDate(0, 0, 71).Format("Jan 2, 2006"), 1, 19 * day},
	} {
		at := d.now.Add(-c.ago)
		change := models.Change{ID: uuid.New(), ServiceID: d.services[c.service], Kind: c.kind, Summary: c.summary, Times: c.times, HappenedAt: at, CreatedAt: at}
		if err := d.db.Create(&change).Error; err != nil {
			return fmt.Errorf("change of %s: %w", c.service, err)
		}
	}
	return nil
}

func (d *demo) seedMaintenance() error {
	start := time.Date(d.now.Year(), d.now.Month(), d.now.Day(), 2, 0, 0, 0, time.UTC).AddDate(0, 0, 3)
	window := models.MaintenanceWindow{
		ID:             uuid.New(),
		Title:          "Orders database upgrade",
		Description:    "We are upgrading the orders database to a new major version. Checkout may be read-only for up to 15 minutes.",
		ServiceIDs:     models.UUIDArray{d.services["Orders Database"], d.services["Checkout API"]},
		ScheduledStart: start,
		ScheduledEnd:   start.Add(time.Hour),
		CreatedAt:      d.now.AddDate(0, 0, -2),
		MailedAt:       &d.now,
	}
	if err := d.db.Create(&window).Error; err != nil {
		return err
	}
	repeats := models.MaintenanceWindow{
		ID:             uuid.New(),
		Title:          "Cache restart",
		ServiceIDs:     models.UUIDArray{d.services["Session Cache"]},
		ScheduledStart: start.AddDate(0, 0, 2),
		ScheduledEnd:   start.AddDate(0, 0, 2).Add(30 * time.Minute),
		Repeats:        services.Weekly,
		TimeZone:       "UTC",
		CreatedAt:      d.now.AddDate(0, -2, 0),
		MailedAt:       &d.now,
	}
	return d.db.Create(&repeats).Error
}

func (d *demo) seedChannels() error {
	channels := []models.NotificationChannel{
		{ID: uuid.New(), Name: "#ops-alerts", Type: "slack", Enabled: true,
			Config: models.JSON{"webhook_url": "https://hooks.slack.example/services/T0000000/B0000000/demo"}},
		{ID: uuid.New(), Name: "On-call email", Type: "email", Enabled: true,
			Config: models.JSON{"host": "smtp.example.com", "port": 587, "user": "alerts@example.com",
				"password": "demo-password", "from": "alerts@example.com", "to": []string{"oncall@example.com"}}},
		{ID: uuid.New(), Name: "Incident bot", Type: "webhook", Enabled: true,
			Config: models.JSON{"url": "https://bots.example.com/uptimehub"}},
		{ID: uuid.New(), Name: "Shop team", Type: "teams", Enabled: true,
			Config:     models.JSON{"webhook_url": "https://teams.example.com/workflows/demo"},
			OnlyGroups: models.StringList{"Storefront"}, OnlyServices: models.UUIDArray{d.services["Payments Webhooks"]}},
	}
	for i := range channels {
		if err := d.db.Create(&channels[i]).Error; err != nil {
			return fmt.Errorf("channel %s: %w", channels[i].Name, err)
		}
	}

	// What went out last. The mail server had a bad moment.
	for _, alert := range []struct {
		ago            time.Duration
		channel        int
		title, problem string
	}{
		{47 * time.Minute, 0, "Product Search is slow", ""},
		{47 * time.Minute, 1, "Product Search is slow", ""},
		{26 * time.Hour, 0, "Both services are back", ""},
		{26 * time.Hour, 1, "Both services are back", "dial tcp: connection refused"},
		{27 * time.Hour, 0, "2 services are down", ""},
	} {
		row := models.AlertLog{
			ID: uuid.New(), ChannelID: channels[alert.channel].ID, IncidentID: uuid.New(), Title: alert.title,
			Status: "sent", Error: alert.problem, CreatedAt: d.now.Add(-alert.ago),
		}
		if alert.problem != "" {
			row.Status = "failed"
		}
		if err := d.db.Create(&row).Error; err != nil {
			return fmt.Errorf("alert %q: %w", alert.title, err)
		}
	}
	return nil
}

// seedSubscribers adds visitors who get news by email. They have had all of it,
// and example.com takes no mail anyway.
func (d *demo) seedSubscribers() error {
	languages := []string{"en", "de", "fr"}
	for i, email := range []string{"dana@example.com", "it-desk@example.com", "robin@example.com"} {
		at := d.now.AddDate(0, 0, -9*(i+1))
		row := models.Subscriber{ID: uuid.New(), Email: email, Language: languages[i], Token: randomToken(), ConfirmedAt: &at, AskedAt: at, MailedAt: &d.now, CreatedAt: at}
		if err := d.db.Create(&row).Error; err != nil {
			return fmt.Errorf("subscriber %s: %w", email, err)
		}
	}
	return nil
}

// runLive writes a round of check results and agent heartbeats every 30s,
// so a demo left running keeps looking alive (agents stay online, today's
// uptime keeps moving)
func runLive(ctx context.Context, db *gorm.DB) error {
	d := newDemo(db, time.Now().UTC())
	d.rnd = mrand.New(mrand.NewPCG(uint64(time.Now().UnixNano()), 7)) //nolint:gosec // G404: sample data, not security

	var svcs []models.Service
	if err := db.Preload("Agent").Find(&svcs).Error; err != nil {
		return fmt.Errorf("load services: %w", err)
	}
	byName := map[string]demoService{}
	for _, s := range demoServices {
		byName[s.Name] = s
	}

	log.Printf("🔁 Writing check results every %s (Ctrl+C to stop)", liveEvery)
	ticker := time.NewTicker(liveEvery)
	defer ticker.Stop()
	for {
		now := time.Now().UTC()
		var results []models.CheckResult
		for _, svc := range svcs {
			if svc.AgentID == nil || svc.Agent == nil || svc.Agent.Status != services.AgentStatusActive {
				continue
			}
			if svc.Type == services.Heartbeat {
				// The master judges it, by when it last reported
				due := now.Add(-time.Duration(svc.JobEvery) * time.Second)
				if err := db.Model(&models.Service{}).Where("id = ? AND last_ping_at < ?", svc.ID, due).UpdateColumn("last_ping_at", now).Error; err != nil {
					log.Printf("⚠️  Reporting a job failed: %v", err)
				}
				continue
			}
			s, ok := byName[svc.Name]
			if !ok {
				s = demoService{Type: svc.Type, Latency: 80}
			}
			pct := 100.0
			if svc.Status == "degraded" {
				s.Latency = slowLatency
			}
			results = append(results, d.checkResult(s, svc.ID, *svc.AgentID, now, pct))
		}
		if len(results) > 0 {
			if err := db.Create(&results).Error; err != nil {
				log.Printf("⚠️  Writing check results failed: %v", err)
			}
		}
		if err := db.Model(&models.ServicePlace{}).Where("1 = 1").Updates(map[string]interface{}{"checked_at": now, "seen_at": now}).Error; err != nil {
			log.Printf("⚠️  Updating the places failed: %v", err)
		}
		if err := db.Model(&models.Agent{}).Where("status = ?", services.AgentStatusActive).
			Update("last_heartbeat", now).Error; err != nil {
			log.Printf("⚠️  Updating heartbeats failed: %v", err)
		}

		select {
		case <-ctx.Done():
			log.Println("👋 Stopped")
			return nil
		case <-ticker.C:
		}
	}
}
