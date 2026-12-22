package config

import (
	"os"
	"strconv"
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
	DefaultInterval  time.Duration
	DefaultTimeout   time.Duration
	DefaultRetries   int
	FailureThreshold int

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

// Load reads agent config from environment variables
func Load() *Config {
	return &Config{
		MasterURL:          getEnv("MASTER_URL", "http://localhost:8080"),
		AgentName:          getEnv("AGENT_NAME", "default-agent"),
		EnrollmentToken:    getEnv("ENROLLMENT_TOKEN", ""),
		AgentToken:         getEnv("AGENT_TOKEN", ""),
		DefaultInterval:    getDurationEnv("DEFAULT_INTERVAL", 30*time.Second),
		DefaultTimeout:     getDurationEnv("DEFAULT_TIMEOUT", 10*time.Second),
		DefaultRetries:     getEnvInt("DEFAULT_RETRIES", 3),
		FailureThreshold:   getEnvInt("FAILURE_THRESHOLD", 3),
		RecheckInterval:    getDurationEnv("RECHECK_INTERVAL", 10*time.Second),
		HeartbeatInterval:  getDurationEnv("HEARTBEAT_INTERVAL", 60*time.Second),
		ConfigSyncInterval: getDurationEnv("CONFIG_SYNC_INTERVAL", 60*time.Second),
		ReportInterval:     getDurationEnv("REPORT_INTERVAL", 5*time.Second),
		ResultBufferSize:   getEnvInt("RESULT_BUFFER_SIZE", 10000),
		KubeNamespace:      getEnv("KUBE_NAMESPACE", ""),
		InCluster:          getEnvBool("IN_CLUSTER", true),
		WatchChanges:       getEnvBool("WATCH_CHANGES", false),
		AllowPublic:        getEnvBool("ALLOW_PUBLIC", false),
		HealthAddr:         getEnv("HEALTH_ADDR", ":8081"),
	}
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

func getEnvBool(key string, fallback bool) bool {
	if value, ok := os.LookupEnv(key); ok {
		b, err := strconv.ParseBool(value)
		if err == nil {
			return b
		}
	}
	return fallback
}

func getDurationEnv(key string, fallback time.Duration) time.Duration {
	if value, ok := os.LookupEnv(key); ok {
		if secs, err := strconv.Atoi(value); err == nil {
			return time.Duration(secs) * time.Second
		}
	}
	return fallback
}
