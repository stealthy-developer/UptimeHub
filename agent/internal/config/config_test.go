package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	cfg, err := Load()
	if err != nil || cfg.HeartbeatInterval != time.Minute || !cfg.InCluster || cfg.HealthAddr != ":8081" {
		t.Fatalf("without settings: %+v, %v", cfg, err)
	}
	for key, value := range map[string]string{"HEARTBEAT_INTERVAL": "90", "REPORT_INTERVAL": "1m", "IN_CLUSTER": "false", "DEFAULT_TIMEOUT": "", "HEALTH_ADDR": ""} {
		t.Setenv(key, value)
	}
	cfg, err = Load()
	if err != nil || cfg.HeartbeatInterval != 90*time.Second || cfg.ReportInterval != time.Minute || cfg.InCluster || cfg.DefaultTimeout != 10*time.Second || cfg.HealthAddr != "" {
		t.Errorf("%+v, %v", cfg, err)
	}
}

func TestLoadFindsMistakes(t *testing.T) {
	for key, value := range map[string]string{"REPORT_INTERVAL": "often", "CONFIG_SYNC_INTERVAL": "0", "RESULT_BUFFER_SIZE": "10k", "WATCH_CHANGES": "yes"} {
		t.Setenv(key, value)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: %v", key, value, err)
		}
		t.Setenv(key, "")
	}
}
