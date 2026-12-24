package config

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/internet"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/statuscopy"
)

// The databases UptimeHub can keep its data in
const (
	Postgres = "postgres"
	SQLite   = "sqlite"
)

// Config holds all application configuration
type Config struct {
	AppEnv  string
	AppPort string

	// DBDriver is Postgres or SQLite
	DBDriver string
	// SQLitePath is the database file for SQLite
	SQLitePath string

	DBHost        string
	DBPort        string
	DBUser        string
	DBPassword    string
	DBName        string
	DBSSLMode     string
	JWTSecret     string
	CORSOrigins   string
	AdminEmail    string
	AdminPassword string

	// CheckRetentionDays is how long check results are kept in all: every
	// single one for RawCheckDays, then summed up
	CheckRetentionDays int
	// RawCheckDays is how many full days every single check result is kept
	// before it is summed up. CheckRetentionDays or more never sums up.
	RawCheckDays int

	// DockerHost is the Docker server whose containers are watched, such as
	// unix:///var/run/docker.sock. Empty leaves Docker alone.
	DockerHost string

	// BuiltinChecks lets the master check services itself, for the ones
	// assigned to the "Built-in" agent
	BuiltinChecks bool

	// AgentOfflineAfter is how long an agent may go without a heartbeat
	// before it is marked offline and its services are set to "unknown"
	AgentOfflineAfter time.Duration

	// InternetCheck are the addresses (host:port) that are asked whether this
	// server has internet at all when a check of a public address fails; none
	// turns that off
	InternetCheck []string

	// AlertGrouping sends one alert when several services of an agent fail
	// together, instead of one for each
	AlertGrouping bool

	// CertWarnDays is how many days before a TLS certificate runs out the
	// first warning goes out; 0 sends none
	CertWarnDays int

	// DomainWarnDays is the same for domain names; 0 asks no registry
	DomainWarnDays int

	// TrustedProxies are the addresses/CIDRs of proxies whose
	// X-Forwarded-For is believed. Empty believes nobody.
	TrustedProxies []string

	// LogFormat is "json" (default outside development) or "text"
	LogFormat string
	// LogLevel is debug, info, warn or error
	LogLevel string
	// MetricsToken, when set, is required as a bearer token on /metrics
	MetricsToken string
	// MetricsServices adds figures for every service and agent, with their
	// names, to /metrics. Off unless asked for or protected by MetricsToken,
	// because the names of private services would be readable there.
	MetricsServices bool

	// PublicURL is where people open UptimeHub, such as
	// https://status.example.com. Alerts link to it; empty sends no links.
	PublicURL string

	// StatusCopy is where a copy of the status page is kept, for when this
	// server is down; off without a place
	StatusCopy statuscopy.Config

	// Mail is for news to people who sign up for it on the status page; off
	// without a server
	Mail mail.Account

	// File is a YAML file with services, alert channels and the look of the
	// status page, see package setup; empty when all of that is in the admin
	File string

	// OIDC is single sign-on with a company login; off without an issuer
	OIDC OIDC
	// NoPasswords leaves single sign-on as the only way to sign in
	NoPasswords bool
}

// OIDC is how to reach an OpenID Connect provider, and who may come in
type OIDC struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Name         string // on the sign-in button
	Scopes       []string
	GroupsClaim  string
	AdminGroups  []string
	ViewerGroups []string
	// DefaultRole is admin or viewer for people in none of the groups; empty
	// lets only those in who already have an account
	DefaultRole string
	// TrustEmail believes addresses the provider doesn't call verified
	TrustEmail bool
}

// Load reads configuration from environment variables
func Load() *Config {
	driver := databaseDriver()
	// With a database file nothing has to be set up, so nobody would think
	// of these two: safe settings, and a secret that is made and kept in the
	// file (see database.StoredSecret)
	defaultEnv, defaultSecret := "development", "change-me-in-production"
	if driver == SQLite {
		defaultEnv, defaultSecret = "production", ""
	}
	cfg := &Config{
		AppEnv:        getEnv("APP_ENV", defaultEnv),
		DBDriver:      driver,
		SQLitePath:    getEnv("SQLITE_PATH", "uptimehub.db"),
		AppPort:       getEnv("APP_PORT", "8080"),
		DBHost:        getEnv("DB_HOST", "localhost"),
		DBPort:        getEnv("DB_PORT", "5432"),
		DBUser:        getEnv("DB_USER", "uptimehub"),
		DBPassword:    getEnv("DB_PASSWORD", "uptimehub_secret"),
		DBName:        getEnv("DB_NAME", "uptimehub"),
		DBSSLMode:     getEnv("DB_SSLMODE", "disable"),
		JWTSecret:     getEnv("JWT_SECRET", defaultSecret),
		AdminEmail:    getEnv("ADMIN_EMAIL", "admin@uptimehub.local"),
		AdminPassword: getEnv("ADMIN_PASSWORD", ""),

		CheckRetentionDays: getEnvInt("CHECK_RETENTION_DAYS", 90),
		RawCheckDays:       getEnvInt("RAW_CHECK_DAYS", 7),
		BuiltinChecks:      getEnvBool("BUILTIN_CHECKS", true),
		DockerHost:         strings.TrimSpace(getEnv("DOCKER_HOST", "")),
		AgentOfflineAfter:  time.Duration(getEnvInt("AGENT_OFFLINE_AFTER", 180)) * time.Second,
		AlertGrouping:      getEnvBool("ALERT_GROUPING", true),
		CertWarnDays:       getEnvInt("CERT_WARN_DAYS", 14),
		DomainWarnDays:     getEnvInt("DOMAIN_WARN_DAYS", 30),
		TrustedProxies:     trustedProxies(getEnv("TRUSTED_PROXIES", "")),
		LogLevel:           getEnv("LOG_LEVEL", "info"),
		MetricsToken:       getEnv("METRICS_TOKEN", ""),
		PublicURL:          strings.TrimRight(strings.TrimSpace(getEnv("PUBLIC_URL", "")), "/"),
	}
	// The pages come from the master itself. Only `npm run dev` has them elsewhere.
	defaultOrigins := ""
	if cfg.IsDevelopment() {
		defaultOrigins = "http://localhost:3000"
	}
	cfg.CORSOrigins = getEnv("CORS_ORIGINS", defaultOrigins)
	cfg.InternetCheck = internetCheck(getEnv("INTERNET_CHECK", ""))
	cfg.NoPasswords = !getEnvBool("PASSWORD_LOGIN", true)
	cfg.OIDC = OIDC{
		Issuer:       strings.TrimSpace(getEnv("OIDC_ISSUER", "")),
		ClientID:     strings.TrimSpace(getEnv("OIDC_CLIENT_ID", "")),
		ClientSecret: strings.TrimSpace(getEnv("OIDC_CLIENT_SECRET", "")),
		Name:         getEnv("OIDC_NAME", "single sign-on"),
		Scopes:       strings.Fields(getEnv("OIDC_SCOPES", "openid email profile")),
		GroupsClaim:  getEnv("OIDC_GROUPS_CLAIM", "groups"),
		AdminGroups:  splitList(getEnv("OIDC_ADMIN_GROUPS", "")),
		ViewerGroups: splitList(getEnv("OIDC_VIEWER_GROUPS", "")),
		DefaultRole:  strings.ToLower(strings.TrimSpace(getEnv("OIDC_DEFAULT_ROLE", ""))),
		TrustEmail:   getEnvBool("OIDC_TRUST_EMAIL", false),
	}
	cfg.StatusCopy = statuscopy.Config{
		To:        strings.TrimSpace(getEnv("STATUS_COPY_TO", "")),
		Endpoint:  strings.TrimSpace(getEnv("STATUS_COPY_ENDPOINT", "")),
		Region:    strings.TrimSpace(getEnv("STATUS_COPY_REGION", "")),
		KeyID:     strings.TrimSpace(getEnv("STATUS_COPY_ACCESS_KEY_ID", "")),
		SecretKey: strings.TrimSpace(getEnv("STATUS_COPY_SECRET_ACCESS_KEY", "")),
		URL:       strings.TrimSpace(getEnv("STATUS_COPY_URL", "")),
		Interval:  time.Duration(getEnvInt("STATUS_COPY_INTERVAL", 60)) * time.Second,
	}
	cfg.Mail = mail.Account{
		Server: mail.Server{
			Host:     strings.TrimSpace(getEnv("SMTP_HOST", "")),
			Port:     getEnvInt("SMTP_PORT", 587),
			User:     strings.TrimSpace(getEnv("SMTP_USER", "")),
			Password: getEnv("SMTP_PASSWORD", ""),
		},
		From: strings.TrimSpace(getEnv("SMTP_FROM", "")),
	}
	cfg.File = strings.TrimSpace(getEnv("CONFIG_FILE", ""))
	cfg.MetricsServices = getEnvBool("METRICS_SERVICES", cfg.MetricsToken != "")
	defaultFormat := "json"
	if cfg.IsDevelopment() {
		defaultFormat = "text"
	}
	if cfg.LogFormat = getEnv("LOG_FORMAT", ""); cfg.LogFormat == "" {
		cfg.LogFormat = defaultFormat
	}
	return cfg
}

// privateNetworks are where a proxy in front of UptimeHub usually is: on the
// same server, in the same cluster or in the same private network
var privateNetworks = []string{
	"127.0.0.0/8", "::1/128", // this machine
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", // private
	"100.64.0.0/10",               // carrier-grade NAT, which some clusters use
	"169.254.0.0/16", "fe80::/10", // link-local
}

// trustedProxies reads TRUSTED_PROXIES. Empty trusts proxies in private
// networks, "none" trusts nobody.
func trustedProxies(value string) []string {
	switch list := splitList(value); {
	case len(list) == 0:
		return privateNetworks
	case len(list) == 1 && strings.EqualFold(list[0], "none"):
		return nil
	default:
		return list
	}
}

// internetCheck reads INTERNET_CHECK: addresses to ask, nothing for the usual
// ones, or false to leave it
func internetCheck(value string) []string {
	if on, err := strconv.ParseBool(strings.TrimSpace(value)); err == nil && !on {
		return nil
	} else if err == nil {
		value = ""
	}
	if list := splitList(value); len(list) > 0 {
		return list
	}
	return internet.Addresses
}

// databaseDriver works out which database to use from DB_DRIVER. Without it,
// that is PostgreSQL. The container image sets "auto": PostgreSQL when any of
// its settings is there, and otherwise a file.
func databaseDriver() string {
	switch driver := strings.ToLower(strings.TrimSpace(os.Getenv("DB_DRIVER"))); driver {
	case "":
		return Postgres
	case "auto":
		for _, key := range []string{"DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_NAME", "DB_SSLMODE"} {
			if os.Getenv(key) != "" {
				return Postgres
			}
		}
		return SQLite
	default:
		return driver
	}
}

// insecureJWTSecrets are placeholder values that must never reach production
var insecureJWTSecrets = map[string]bool{
	"":                                    true,
	"change-me-in-production":             true,
	"dev-jwt-secret-change-in-production": true,
}

// Validate rejects insecure settings when not running in development
func (c *Config) Validate() error {
	if c.DBDriver != Postgres && c.DBDriver != SQLite {
		return fmt.Errorf("DB_DRIVER must be postgres, sqlite or auto, not %q", c.DBDriver)
	}
	if err := c.validateSSO(); err != nil {
		return err
	}
	for _, address := range c.InternetCheck {
		if _, port, err := net.SplitHostPort(address); err != nil || port == "" {
			return fmt.Errorf("INTERNET_CHECK must be false or addresses with a port, such as 1.1.1.1:443, not %q", address)
		}
	}
	if err := c.StatusCopy.Validate(); err != nil {
		return err
	}
	if err := c.validateMail(); err != nil {
		return err
	}
	if c.DBDriver == SQLite && c.JWTSecret == "" {
		return nil // one is made and kept in the database file
	}
	if c.IsDevelopment() {
		return nil
	}
	if insecureJWTSecrets[c.JWTSecret] {
		return fmt.Errorf("JWT_SECRET must be set to a strong random value when APP_ENV is not development")
	}
	if len(c.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters when APP_ENV is not development")
	}
	return nil
}

// validateMail finds settings that would only fail with the first visitor
func (c *Config) validateMail() error {
	if c.Mail.Server.Host == "" {
		return nil
	}
	if c.PublicURL == "" {
		return fmt.Errorf("SMTP_HOST needs PUBLIC_URL, because emails to visitors link to the status page")
	}
	if err := c.Mail.Validate(); err != nil {
		return fmt.Errorf("SMTP_HOST needs SMTP_FROM, SMTP_PORT and, for a server with a login, SMTP_USER and SMTP_PASSWORD: %w", err)
	}
	return nil
}

// validateSSO finds settings that would only fail at the first sign-in
func (c *Config) validateSSO() error {
	if c.OIDC.Issuer == "" {
		if c.NoPasswords {
			return fmt.Errorf("PASSWORD_LOGIN=false needs single sign-on (OIDC_ISSUER), or nobody could sign in")
		}
		return nil
	}
	if c.OIDC.ClientID == "" {
		return fmt.Errorf("OIDC_ISSUER needs OIDC_CLIENT_ID")
	}
	if c.PublicURL == "" {
		return fmt.Errorf("OIDC_ISSUER needs PUBLIC_URL, the address that people open UptimeHub at")
	}
	if !slices.Contains([]string{"", "admin", "viewer"}, c.OIDC.DefaultRole) {
		return fmt.Errorf("OIDC_DEFAULT_ROLE must be admin, viewer or empty, not %q", c.OIDC.DefaultRole)
	}
	return nil
}

// DSN returns the PostgreSQL connection string
func (c *Config) DSN() string {
	return "host=" + c.DBHost +
		" user=" + c.DBUser +
		" password=" + c.DBPassword +
		" dbname=" + c.DBName +
		" port=" + c.DBPort +
		" sslmode=" + c.DBSSLMode +
		" TimeZone=UTC"
}

// IsDevelopment returns true if running in dev mode
func (c *Config) IsDevelopment() bool {
	return c.AppEnv == "development"
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if value, ok := os.LookupEnv(key); ok {
		if i, err := strconv.Atoi(value); err == nil {
			return i
		}
	}
	return fallback
}

// getEnvBool reads true/false (or 1/0); anything else gives the fallback
func getEnvBool(key string, fallback bool) bool {
	if b, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key))); err == nil {
		return b
	}
	return fallback
}

// splitList parses a comma-separated list, dropping empty items
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
