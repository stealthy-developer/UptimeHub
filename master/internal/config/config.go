package config

import (
	"errors"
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

	// RemindAfter is how long nobody may look after an outage before the team is
	// reminded; 0 never does
	RemindAfter time.Duration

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

	// mistakes are settings that Load couldn't read
	mistakes []string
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

// Load reads configuration from environment variables. An empty one counts as
// not set, because Compose files and Helm charts can't always leave one out.
// Validate tells about values that can't be read.
func Load() *Config {
	env := &reader{}
	cfg := &Config{
		AppEnv:     env.text("APP_ENV", "production"),
		DBDriver:   databaseDriver(),
		SQLitePath: env.text("SQLITE_PATH", "uptimehub.db"),
		AppPort:    env.text("APP_PORT", "8080"),
		DBHost:     env.text("DB_HOST", "localhost"),
		DBPort:     env.text("DB_PORT", "5432"),
		DBUser:     env.text("DB_USER", "uptimehub"),
		DBPassword: env.text("DB_PASSWORD", "uptimehub_secret"),
		DBName:     env.text("DB_NAME", "uptimehub"),
		DBSSLMode:  env.text("DB_SSLMODE", "disable"),
		// Without one, a secret is made and kept in the database, see
		// database.StoredSecret
		JWTSecret:     env.text("JWT_SECRET", ""),
		AdminEmail:    env.text("ADMIN_EMAIL", "admin@uptimehub.local"),
		AdminPassword: env.text("ADMIN_PASSWORD", ""),

		CheckRetentionDays: env.number("CHECK_RETENTION_DAYS", 90),
		RawCheckDays:       env.number("RAW_CHECK_DAYS", 7),
		BuiltinChecks:      env.yes("BUILTIN_CHECKS", true),
		DockerHost:         strings.TrimSpace(env.text("DOCKER_HOST", "")),
		AgentOfflineAfter:  env.seconds("AGENT_OFFLINE_AFTER", 180),
		AlertGrouping:      env.yes("ALERT_GROUPING", true),
		RemindAfter:        env.seconds("REMIND_AFTER", 0),
		CertWarnDays:       env.number("CERT_WARN_DAYS", 14),
		DomainWarnDays:     env.number("DOMAIN_WARN_DAYS", 30),
		TrustedProxies:     trustedProxies(env.text("TRUSTED_PROXIES", "")),
		LogLevel:           env.text("LOG_LEVEL", "info"),
		MetricsToken:       env.text("METRICS_TOKEN", ""),
		PublicURL:          strings.TrimRight(strings.TrimSpace(env.text("PUBLIC_URL", "")), "/"),
	}
	// The pages come from the master itself. Only `npm run dev` has them elsewhere.
	defaultOrigins, defaultFormat := "", "json"
	if cfg.IsDevelopment() {
		defaultOrigins, defaultFormat = "http://localhost:3000", "text"
	}
	cfg.CORSOrigins = env.text("CORS_ORIGINS", defaultOrigins)
	cfg.LogFormat = env.text("LOG_FORMAT", defaultFormat)
	cfg.InternetCheck = internetCheck(env.text("INTERNET_CHECK", ""))
	cfg.NoPasswords = !env.yes("PASSWORD_LOGIN", true)
	cfg.OIDC = OIDC{
		Issuer:       strings.TrimSpace(env.text("OIDC_ISSUER", "")),
		ClientID:     strings.TrimSpace(env.text("OIDC_CLIENT_ID", "")),
		ClientSecret: strings.TrimSpace(env.text("OIDC_CLIENT_SECRET", "")),
		Name:         env.text("OIDC_NAME", "single sign-on"),
		Scopes:       strings.Fields(env.text("OIDC_SCOPES", "openid email profile")),
		GroupsClaim:  env.text("OIDC_GROUPS_CLAIM", "groups"),
		AdminGroups:  splitList(env.text("OIDC_ADMIN_GROUPS", "")),
		ViewerGroups: splitList(env.text("OIDC_VIEWER_GROUPS", "")),
		DefaultRole:  strings.ToLower(strings.TrimSpace(env.text("OIDC_DEFAULT_ROLE", ""))),
		TrustEmail:   env.yes("OIDC_TRUST_EMAIL", false),
	}
	cfg.StatusCopy = statuscopy.Config{
		To:        strings.TrimSpace(env.text("STATUS_COPY_TO", "")),
		Endpoint:  strings.TrimSpace(env.text("STATUS_COPY_ENDPOINT", "")),
		Region:    strings.TrimSpace(env.text("STATUS_COPY_REGION", "")),
		KeyID:     strings.TrimSpace(env.text("STATUS_COPY_ACCESS_KEY_ID", "")),
		SecretKey: strings.TrimSpace(env.text("STATUS_COPY_SECRET_ACCESS_KEY", "")),
		URL:       strings.TrimSpace(env.text("STATUS_COPY_URL", "")),
		Interval:  env.seconds("STATUS_COPY_INTERVAL", 60),
	}
	cfg.Mail = mail.Account{
		Server: mail.Server{
			Host:     strings.TrimSpace(env.text("SMTP_HOST", "")),
			Port:     env.number("SMTP_PORT", 587),
			User:     strings.TrimSpace(env.text("SMTP_USER", "")),
			Password: env.text("SMTP_PASSWORD", ""),
		},
		From: strings.TrimSpace(env.text("SMTP_FROM", "")),
	}
	cfg.File = strings.TrimSpace(env.text("CONFIG_FILE", ""))
	cfg.MetricsServices = env.yes("METRICS_SERVICES", cfg.MetricsToken != "")
	cfg.mistakes = env.mistakes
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
	"change-me-in-production":             true,
	"dev-jwt-secret-change-in-production": true,
}

// Validate rejects insecure settings when not running in development
func (c *Config) Validate() error {
	if len(c.mistakes) > 0 {
		return errors.New(strings.Join(c.mistakes, "; "))
	}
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
	if c.RemindAfter > 0 && c.RemindAfter < time.Minute {
		return fmt.Errorf("REMIND_AFTER must be 1m or more, such as 30m, not %s: a number alone is in seconds", c.RemindAfter)
	}
	if err := c.StatusCopy.Validate(); err != nil {
		return err
	}
	if err := c.validateMail(); err != nil {
		return err
	}
	if c.JWTSecret == "" || c.IsDevelopment() {
		return nil // without one, it is made and kept in the database
	}
	if insecureJWTSecrets[c.JWTSecret] {
		return fmt.Errorf("JWT_SECRET must be a random value that nobody else knows, or empty: UptimeHub then makes one and keeps it")
	}
	if len(c.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET must have at least 32 characters, or be empty: UptimeHub then makes one and keeps it")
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
	return "host=" + quoted(c.DBHost) +
		" user=" + quoted(c.DBUser) +
		" password=" + quoted(c.DBPassword) +
		" dbname=" + quoted(c.DBName) +
		" port=" + quoted(c.DBPort) +
		" sslmode=" + quoted(c.DBSSLMode) +
		" TimeZone=UTC"
}

// quoted lets a value in a connection string have spaces and quotes
func quoted(value string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

// IsDevelopment returns true if running in dev mode
func (c *Config) IsDevelopment() bool {
	return c.AppEnv == "development"
}

// reader reads environment variables, and collects the ones that make no sense.
// Going on with another value than somebody asked for would hide the mistake.
type reader struct{ mistakes []string }

func (r *reader) text(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func (r *reader) mistake(key, value, want string) {
	r.mistakes = append(r.mistakes, fmt.Sprintf("%s must be %s, not %q", key, want, value))
}

// number reads a whole number, 0 or more
func (r *reader) number(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		r.mistake(key, value, "a whole number")
		return fallback
	}
	return n
}

// seconds reads a number of seconds, or a time such as 90s or 5m
func (r *reader) seconds(key string, fallback int) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if n, err := strconv.Atoi(value); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if value == "" {
		return time.Duration(fallback) * time.Second
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		r.mistake(key, value, "a number of seconds, or a time such as 90s or 5m")
		return time.Duration(fallback) * time.Second
	}
	return d
}

// yes reads true or false (or 1 or 0)
func (r *reader) yes(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		r.mistake(key, value, "true or false")
		return fallback
	}
	return b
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
