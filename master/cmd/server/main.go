package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/logging"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
	"github.com/stealthy-developer/UptimeHub/master/internal/setup"
	"github.com/stealthy-developer/UptimeHub/master/internal/sso"
	"github.com/stealthy-developer/UptimeHub/master/internal/statuscopy"
	"github.com/stealthy-developer/UptimeHub/master/internal/visitors"
	"github.com/stealthy-developer/UptimeHub/master/internal/web"
)

// version is set at build time: -ldflags "-X main.version=v0.1.0"
var version = "dev"

// The biggest requests that are read. Agents of large clusters report
// thousands of services at once; people who aren't signed in only send an email
// address and a password, or a name and a token.
const (
	maxBody         = 32 << 20
	maxAdminBody    = 1 << 20
	maxStrangerBody = 64 << 10
)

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
		// One of our own, kept in the database so that sessions outlive a restart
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
	services.NewDomainWarnings(db, notifierSvc, cfg.DomainWarnDays).Start(ctx)
	var dockerSvc *services.Docker
	if cfg.BuiltinChecks && cfg.DockerHost != "" {
		if dockerSvc, err = services.NewDocker(db, cfg.DockerHost); err != nil {
			log.Fatalf("❌ Invalid configuration: %v", err)
		}
		alerts.LookFirst(dockerSvc.LookForChanges)
	}
	alerts.Start(ctx)
	services.NewSlowWarnings(db, notifierSvc).Start(ctx)
	services.NewPlaceWarnings(db, notifierSvc).Start(ctx)
	services.NewReminders(db, notifierSvc, cfg.RemindAfter).Start(ctx)
	services.NewRepeatMaintenance(db, cfg.CheckRetentionDays).Start(ctx)
	builtinChecks := services.NewBuiltinChecks(db, monitorSvc, agentHealthSvc, dockerSvc)
	jobs := services.NewJobs(db, monitorSvc, func() uuid.UUID { return services.BuiltinAgentID(db) })
	if len(cfg.InternetCheck) > 0 {
		builtinChecks.WatchConnection(services.NewConnection(db, notifierSvc, cfg.InternetCheck))
	}
	if cfg.BuiltinChecks {
		builtinChecks.Start(ctx)
		jobs.Start(ctx)
	} else if err := builtinChecks.Disable(); err != nil {
		log.Printf("⚠️  Turning the built-in checks off failed: %v", err)
	}

	// What the team keeps in a file instead of in the admin
	var configFile *setup.Loader
	if cfg.File != "" {
		configFile = setup.NewLoader(db, cfg.File, cfg.BuiltinChecks)
		configFile.Start(ctx)
	} else if err := setup.Release(db); err != nil {
		log.Printf("⚠️  Giving what came from a file back to the admin failed: %v", err)
	}

	// Initialize handlers
	agentHandler := handlers.NewAgentHandler(db, monitorSvc, agentHealthSvc)
	adminHandler := handlers.NewAdminHandler(db, cfg.JWTSecret)
	publicHandler := handlers.NewPublicHandler(db, cfg.PublicURL)
	siteHandler := handlers.NewSiteHandler(db, cfg.StatusCopy.URL)
	ssoHandler := newSSOHandler(db, cfg)
	adminHandler.SetVersion(version)
	adminHandler.TellTeam(notifierSvc.NotifyTeam)
	if cfg.NoPasswords {
		adminHandler.TurnPasswordsOff()
	}

	// Metrics
	registry := metrics.NewRegistry()
	httpMetrics := middleware.NewHTTPMetrics(registry)
	handlers.RegisterAppMetrics(registry, db, version)
	if cfg.MetricsServices {
		handlers.RegisterServiceMetrics(registry, db)
	}

	// A copy of the status page, for when this server is down
	var statusCopier *statuscopy.Copier
	if cfg.StatusCopy.On() {
		if statusCopier, err = statuscopy.New(cfg.StatusCopy, handlers.StatusPage(db), notifierSvc.NotifyStatusCopy); err != nil {
			log.Fatalf("❌ Invalid configuration: %v", err)
		}
		statusCopier.Start(ctx)
		handlers.RegisterStatusCopyMetrics(registry, statusCopier)
	}
	statusCopyHandler := handlers.NewStatusCopyHandler(statusCopier)

	// News by email for the status page's visitors
	var visitorMails *visitors.Service
	if cfg.Mail.Server.Host != "" {
		visitorMails = visitors.New(db, cfg.Mail, cfg.PublicURL)
		visitorMails.Start(ctx)
		siteHandler.OfferEmails()
		handlers.RegisterVisitorMetrics(registry, visitorMails)
	}
	subscriberHandler := handlers.NewSubscriberHandler(db, visitorMails)

	if configFile != nil {
		siteHandler.FollowFile(func() bool { return configFile.State().StatusPage })
		handlers.RegisterConfigFileMetrics(registry, configFile)
	}
	configFileHandler := handlers.NewConfigFileHandler(db, configFile)

	healthHandler := handlers.NewHealthHandler(db, registry, cfg.MetricsToken)

	// Setup router: request IDs, structured access logs, panic recovery
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.AccessLog(httpMetrics), gin.Recovery())
	// Only these proxies may set X-Forwarded-For (used for login rate limits)
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("❌ Invalid TRUSTED_PROXIES: %v", err)
	}

	// Global middleware
	r.Use(middleware.SafeHeaders(), middleware.LimitBody(maxBody), middleware.CORS(cfg.CORSOrigins))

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
		public.GET("/badges/:id/:kind", publicHandler.Badge)
		public.GET("/site", siteHandler.Get)
		public.GET("/site/logo", siteHandler.Logo)
	}
	r.GET("/feed.atom", publicHandler.Feed)

	// News by email
	r.POST("/api/subscribers", middleware.LimitBody(maxStrangerBody), subscriberHandler.Subscribe)
	r.POST("/api/subscribers/confirm", middleware.LimitBody(maxStrangerBody), subscriberHandler.Confirm)
	r.POST("/api/subscribers/unsubscribe", middleware.LimitBody(maxStrangerBody), subscriberHandler.Unsubscribe)

	// Scheduled jobs report here. The key in the address is all they need.
	ping := handlers.Ping(jobs)
	r.GET("/ping/:key", ping)
	r.HEAD("/ping/:key", ping)
	r.POST("/ping/:key", ping)
	r.GET("/ping/:key/:result", ping)
	r.HEAD("/ping/:key/:result", ping)
	r.POST("/ping/:key/:result", ping)

	// ─── Agent API (agent token auth) ───────────────────────────────
	// Registration endpoint (no auth — agents register to get a token)
	r.POST("/api/agent/register", middleware.LimitBody(maxStrangerBody), agentHandler.Register)

	agent := r.Group("/api/agent")
	agent.Use(middleware.AgentAuth(db))
	{
		agent.POST("/status", agentHandler.Status)
		agent.GET("/config", agentHandler.Config)
		agent.POST("/heartbeat", agentHandler.Heartbeat)
		agent.POST("/discovery", agentHandler.Discovery)
	}

	// ─── Admin API (JWT auth) ───────────────────────────────────────
	r.POST("/api/admin/login", middleware.LimitBody(maxStrangerBody), adminHandler.Login)
	r.POST("/api/admin/logout", adminHandler.Logout)

	// Single sign-on. The browser goes through these before it has a session.
	r.GET("/api/admin/sso", ssoHandler.Options)
	r.GET("/api/admin/sso/start", ssoHandler.Start)
	r.GET("/api/admin/sso/callback", ssoHandler.Callback)

	admin := r.Group("/api/admin")
	admin.Use(middleware.LimitBody(maxAdminBody), middleware.JWTAuth(db, cfg.JWTSecret), middleware.AdminOnlyWrites())
	people := middleware.PeopleOnly() // not for API keys
	{
		// Signed-in user (any role)
		admin.GET("/me", adminHandler.Me)
		admin.PUT("/me/password", people, adminHandler.ChangePassword)
		admin.POST("/me/sign-out-others", people, adminHandler.SignOutOthers)

		// Users (admin role for changes)
		admin.GET("/users", people, adminHandler.ListUsers)
		admin.POST("/users", people, adminHandler.CreateUser)
		admin.PUT("/users/:id", people, adminHandler.UpdateUser)
		admin.DELETE("/users/:id", people, adminHandler.DeleteUser)

		// API keys
		admin.GET("/api-keys", people, adminHandler.ListAPIKeys)
		admin.POST("/api-keys", people, adminHandler.CreateAPIKey)
		admin.DELETE("/api-keys/:id", people, adminHandler.DeleteAPIKey)

		// How the status page looks
		admin.PUT("/site", siteHandler.Update)
		admin.PUT("/site/logo", siteHandler.SetLogo)
		admin.DELETE("/site/logo", siteHandler.DeleteLogo)
		admin.GET("/status-copy", statusCopyHandler.Get)
		admin.POST("/status-copy", statusCopyHandler.Now)

		// Visitors who get news by email
		admin.GET("/subscribers", subscriberHandler.List)
		admin.POST("/subscribers/test", people, subscriberHandler.Test)
		admin.DELETE("/subscribers/:id", subscriberHandler.Delete)

		// Services, alerts and the page's look from a file
		admin.GET("/config-file", configFileHandler.Get)
		admin.GET("/config-file/export", configFileHandler.Export)

		// Agents
		admin.GET("/agents", adminHandler.ListAgents)
		admin.DELETE("/agents/:id", adminHandler.DeleteAgent)

		// Agent Groups
		admin.GET("/agent-groups", adminHandler.ListAgentGroups)
		admin.POST("/agent-groups", adminHandler.CreateAgentGroup)
		admin.DELETE("/agent-groups/:id", adminHandler.DeleteAgentGroup)

		// Services
		admin.GET("/services", adminHandler.ListServices)
		admin.POST("/services", adminHandler.CreateService)
		admin.GET("/services/:id", adminHandler.GetService)
		admin.POST("/services/bulk", adminHandler.ChangeServices)
		admin.PUT("/services/:id", adminHandler.UpdateService)
		admin.DELETE("/services/:id", adminHandler.DeleteService)

		// Docker containers
		admin.GET("/containers", handlers.UnwatchedContainers(dockerSvc))

		// Incidents
		admin.GET("/incidents", adminHandler.ListIncidents)
		admin.POST("/incidents", adminHandler.CreateIncident)
		admin.PUT("/incidents/:id", adminHandler.UpdateIncident)
		admin.DELETE("/incidents/:id", adminHandler.DeleteIncident)
		admin.POST("/incidents/:id/taken", adminHandler.TakeIncident)
		admin.DELETE("/incidents/:id/taken", adminHandler.ReleaseIncident)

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
			alerting.GET("/log", alertHandler.Log)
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
		// Slow or idle visitors don't hold on to connections forever
		ReadTimeout:    time.Minute,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 64 << 10,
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

// newSSOHandler sets up signing in with a company login, if there is one
func newSSOHandler(db *gorm.DB, cfg *config.Config) *handlers.SSOHandler {
	var provider *sso.Provider
	if cfg.OIDC.Issuer != "" {
		provider = sso.NewProvider(sso.Config{
			Issuer:       cfg.OIDC.Issuer,
			ClientID:     cfg.OIDC.ClientID,
			ClientSecret: cfg.OIDC.ClientSecret,
			RedirectURL:  cfg.PublicURL + "/api/admin/sso/callback",
			Scopes:       cfg.OIDC.Scopes,
			GroupsClaim:  cfg.OIDC.GroupsClaim,
		})
		if strings.HasPrefix(cfg.OIDC.Issuer, "http://") {
			log.Println("⚠️  OIDC_ISSUER is not an https address: only do this on a network you trust")
		}
	}
	return handlers.NewSSOHandler(db, cfg.JWTSecret, provider, handlers.SSOSettings{
		Name:         cfg.OIDC.Name,
		AdminGroups:  cfg.OIDC.AdminGroups,
		ViewerGroups: cfg.OIDC.ViewerGroups,
		DefaultRole:  cfg.OIDC.DefaultRole,
		TrustEmail:   cfg.OIDC.TrustEmail,
		NoPasswords:  cfg.NoPasswords,
		Secure:       strings.HasPrefix(cfg.PublicURL, "https://"),
	})
}
