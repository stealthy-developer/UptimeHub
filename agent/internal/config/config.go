package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds agent configuration
type Config struct {
	// Master server connection
	MasterURL       string
	AgentName       string
	EnrollmentToken string

	// Agent token (obtained after registration, stored in memory)
	AgentToken string

	// Check defaults
	DefaultInterval time.Duration
	DefaultTimeout  time.Duration

	// RecheckInterval is how soon a failing service is checked again
	RecheckInterval time.Duration

	// Heartbeat
	HeartbeatInterval  time.Duration
	ConfigSyncInterval time.Duration

	// Reporting: results are sent to the master every ReportInterval and up
	// to ResultBufferSize results are kept while the master is unreachable
	ReportInterval   time.Duration
	ResultBufferSize int

	// Kubernetes
	KubeNamespace string // empty = all namespaces
	InCluster     bool
	// WatchChanges reads which images run behind discovered services, so that
	// alerts can name a new version. It needs permission to list workloads.
	WatchChanges bool
	// AllowPublic lets the monitoring.public annotation put a service on the
	// status page. Off, because then anyone who can annotate a Service can.
	AllowPublic bool

	// HealthAddr is where /livez, /readyz and /metrics are served
	// (empty turns them off)
	HealthAddr string
}

// Load reads agent config from environment variables, and fails when one makes
// no sense: going on with another value than somebody asked for would hide it
func Load() (*Config, error) {
	env := &reader{}
	cfg := &Config{
		MasterURL:          env.text("MASTER_URL", "http://localhost:8080"),
		AgentName:          env.text("AGENT_NAME", "default-agent"),
		EnrollmentToken:    env.text("ENROLLMENT_TOKEN", ""),
		AgentToken:         env.text("AGENT_TOKEN", ""),
		DefaultInterval:    env.seconds("DEFAULT_INTERVAL", 30*time.Second),
		DefaultTimeout:     env.seconds("DEFAULT_TIMEOUT", 10*time.Second),
		RecheckInterval:    env.seconds("RECHECK_INTERVAL", 10*time.Second),
		HeartbeatInterval:  env.seconds("HEARTBEAT_INTERVAL", 60*time.Second),
		ConfigSyncInterval: env.seconds("CONFIG_SYNC_INTERVAL", 60*time.Second),
		ReportInterval:     env.seconds("REPORT_INTERVAL", 5*time.Second),
		ResultBufferSize:   env.number("RESULT_BUFFER_SIZE", 10000),
		KubeNamespace:      env.text("KUBE_NAMESPACE", ""),
		InCluster:          env.yes("IN_CLUSTER", true),
		WatchChanges:       env.yes("WATCH_CHANGES", false),
		AllowPublic:        env.yes("ALLOW_PUBLIC", false),
		HealthAddr:         ":8081",
	}
	// Here, empty has a meaning of its own: off
	if addr, ok := os.LookupEnv("HEALTH_ADDR"); ok {
		cfg.HealthAddr = addr
	}
	if len(env.mistakes) > 0 {
		return nil, errors.New(strings.Join(env.mistakes, "; "))
	}
	return cfg, nil
}

// reader reads environment variables. An empty one counts as not set.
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

func (r *reader) number(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		r.mistake(key, value, "a whole number above 0")
		return fallback
	}
	return n
}

// seconds reads a number of seconds, or a time such as 90s or 5m
func (r *reader) seconds(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	d, err := time.ParseDuration(value)
	if n, errNumber := strconv.Atoi(value); errNumber == nil {
		d, err = time.Duration(n)*time.Second, nil
	}
	if err != nil || d <= 0 {
		r.mistake(key, value, "a number of seconds above 0, or a time such as 90s or 5m")
		return fallback
	}
	return d
}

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
