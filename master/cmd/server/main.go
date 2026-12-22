package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/logging"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
	"github.com/stealthy-developer/UptimeHub/master/internal/web"
)

// version is set at build time: -ldflags "-X main.version=v0.1.0"
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		if err := runCommand(os.Args[1], os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// Load configuration
	cfg := config.Load()
	logging.Setup(cfg.LogFormat, cfg.LogLevel)
	if err := cfg.Validate(); err != nil {
		log.Fatalf("❌ Invalid configuration: %v", err)
	}

	// Set Gin mode
	if !cfg.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode)
	}

	// Connect to database
	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatalf("❌ Database connection failed: %v", err)
	}

	if cfg.JWTSecret == "" {
		// Only with a database file: kept there, so sessions outlive a restart
		if cfg.JWTSecret, err = database.StoredSecret(db, "jwt_secret"); err != nil {
			log.Fatalf("❌ Reading the session secret failed: %v", err)
		}
	}

	// Seed default admin user
	services.SeedDefaultAdmin(db, cfg)

	// Initialize services
	notifierSvc := notifier.NewService(db)
	notifierSvc.SetPublicURL(cfg.PublicURL)
	alerts := services.NewOutageAlerts(db, notifierSvc, cfg.AlertGrouping)
	monitorSvc := services.NewMonitorService(db, alerts)
	aggregatorSvc := services.NewAggregatorService(db, cfg.CheckRetentionDays, cfg.RawCheckDays)
	agentHealthSvc := services.NewAgentHealthService(db, notifierSvc, cfg.AgentOfflineAfter)

	// Stop on SIGINT/SIGTERM; background workers stop with this context
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Start background workers
	aggregatorSvc.Start(ctx)
	agentHealthSvc.Start(ctx)
	services.NewCertificateWarnings(db, notifierSvc, cfg.CertWarnDays).Start(ctx)
	var dockerSvc *services.Docker
	if cfg.BuiltinChecks && cfg.DockerHost != "" {
		if dockerSvc, err = services.NewDocker(db, cfg.DockerHost); err != nil {
			log.Fatalf("❌ Invalid configuration: %v", err)
		}
		alerts.LookFirst(dockerSvc.LookForChanges)
	}
	alerts.Start(ctx)
	builtinChecks := services.NewBuiltinChecks(db, monitorSvc, agentHealthSvc, dockerSvc)
	if cfg.BuiltinChecks {
		builtinChecks.Start(ctx)
	} else if err := builtinChecks.Disable(); err != nil {
		log.Printf("⚠️  Turning the built-in checks off failed: %v", err)
	}

	// Initialize handlers
	agentHandler := handlers.NewAgentHandler(db, monitorSvc, agentHealthSvc)
	adminHandler := handlers.NewAdminHandler(db, cfg.JWTSecret)
	publicHandler := handlers.NewPublicHandler(db)

	// Metrics
	registry := metrics.NewRegistry()
	httpMetrics := middleware.NewHTTPMetrics(registry)
	handlers.RegisterAppMetrics(registry, db, version)
	if cfg.MetricsServices {
		handlers.RegisterServiceMetrics(registry, db)
	}
	healthHandler := handlers.NewHealthHandler(db, registry, cfg.MetricsToken)

	// Setup router: request IDs, structured access logs, panic recovery
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(httpMetrics), gin.Recovery())
	if len(cfg.TrustedProxies) > 0 {
		// Only these proxies may set X-Forwarded-For (used for login rate limits)
		if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
			log.Fatalf("❌ Invalid TRUSTED_PROXIES: %v", err)
		}
	}

	// Global middleware
	r.Use(middleware.CORS(cfg.CORSOrigins))

	// Health and metrics. /health is kept as an alias of /livez.
	r.GET("/health", healthHandler.Livez)
	r.GET("/livez", healthHandler.Livez)
	r.GET("/readyz", healthHandler.Readyz)
	r.GET("/metrics", healthHandler.Metrics)

	// ─── Public API (no auth) ───────────────────────────────────────
	public := r.Group("/api")
	{
		public.GET("/status", publicHandler.Status)
		public.GET("/status/:id/history", publicHandler.ServiceHistory)
		public.GET("/incidents", publicHandler.Incidents)
		public.GET("/maintenance", publicHandler.Maintenance)
	}

	// ─── Agent API (agent token auth) ───────────────────────────────
	// Registration endpoint (no auth — agents register to get a token)
	r.POST("/api/agent/register", agentHandler.Register)

	agent := r.Group("/api/agent")
	agent.Use(middleware.AgentAuth(db))
	{
		agent.POST("/status", agentHandler.Status)
		agent.GET("/config", agentHandler.Config)
		agent.POST("/heartbeat", agentHandler.Heartbeat)
		agent.POST("/discovery", agentHandler.Discovery)
	}

	// ─── Admin API (JWT auth) ───────────────────────────────────────
	r.POST("/api/admin/login", adminHandler.Login)

	admin := r.Group("/api/admin")
	admin.Use(middleware.JWTAuth(db, cfg.JWTSecret), middleware.AdminOnlyWrites())
	{
		// Signed-in user (any role)
		admin.GET("/me", adminHandler.Me)
		admin.PUT("/me/password", adminHandler.ChangePassword)

		// Users (admin role for changes)
		admin.GET("/users", adminHandler.ListUsers)
		admin.POST("/users", adminHandler.CreateUser)
		admin.PUT("/users/:id", adminHandler.UpdateUser)
		admin.DELETE("/users/:id", adminHandler.DeleteUser)

		// Agents
		admin.GET("/agents", adminHandler.ListAgents)

		// Agent Groups
		admin.GET("/agent-groups", adminHandler.ListAgentGroups)
		admin.POST("/agent-groups", adminHandler.CreateAgentGroup)
		admin.DELETE("/agent-groups/:id", adminHandler.DeleteAgentGroup)

		// Services
		admin.GET("/services", adminHandler.ListServices)
		admin.POST("/services", adminHandler.CreateService)
		admin.GET("/services/:id", adminHandler.GetService)
		admin.PUT("/services/:id", adminHandler.UpdateService)
		admin.DELETE("/services/:id", adminHandler.DeleteService)

		// Docker containers
		admin.GET("/containers", handlers.UnwatchedContainers(dockerSvc))

		// Incidents
		admin.GET("/incidents", adminHandler.ListIncidents)
		admin.POST("/incidents", adminHandler.CreateIncident)
		admin.PUT("/incidents/:id", adminHandler.UpdateIncident)

		// Maintenance
		admin.GET("/maintenance", adminHandler.ListMaintenance)
		admin.POST("/maintenance", adminHandler.CreateMaintenance)
		admin.PUT("/maintenance/:id", adminHandler.UpdateMaintenance)
		admin.DELETE("/maintenance/:id", adminHandler.DeleteMaintenance)

		// ─── Alerts ─────────────────────────────────────────────────────
		alertHandler := handlers.NewAlertHandler(db, notifierSvc)
		alerting := admin.Group("/alerts")
		{
			alerting.GET("/channels", alertHandler.ListChannels)
			alerting.POST("/channels", alertHandler.CreateChannel)
			alerting.PUT("/channels/:id", alertHandler.UpdateChannel)
			alerting.DELETE("/channels/:id", alertHandler.DeleteChannel)
			alerting.POST("/channels/:id/test", alertHandler.TestChannel)
			alerting.POST("/drill", alertHandler.Drill)
		}
	}

	// ─── Web pages (status page and admin) ──────────────────────────
	pages, err := web.New()
	if err != nil {
		log.Fatalf("❌ Loading the web pages failed: %v", err)
	}
	if !pages.HasPages() {
		log.Println("ℹ️  This build has no web pages, only the API (see `make web`)")
	}
	r.NoRoute(handlers.WebPages(pages))

	// ─── Serve with graceful shutdown ───────────────────────────────
	srv := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("🚀 UptimeHub Master starting on :%s", cfg.AppPort)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	failed := false
	select {
	case <-ctx.Done():
		log.Println("🛑 Shutting down server...")
	case err := <-serverErr:
		log.Printf("❌ Server failed: %v", err)
		failed = true
		stop()
	}

	// Let in-flight requests finish, then stop the workers and close the DB
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("⚠️  HTTP shutdown did not finish cleanly: %v", err)
	}

	aggregatorSvc.Wait()
	builtinChecks.Wait()

	if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
		sqlDB.Close()
	}

	if failed {
		os.Exit(1)
	}
	log.Println("✅ Server stopped gracefully")
}
