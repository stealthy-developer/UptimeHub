package services

import (
	"strings"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestCheckIntervalFor(t *testing.T) {
	tests := []struct {
		offlineAfter time.Duration
		want         time.Duration
	}{
		{time.Minute, 15 * time.Second},
		{20 * time.Second, 10 * time.Second},
		{3 * time.Minute, 30 * time.Second},
		{time.Hour, 30 * time.Second},
	}
	for _, tt := range tests {
		if got := checkIntervalFor(tt.offlineAfter); got != tt.want {
			t.Errorf("checkIntervalFor(%s) = %s, want %s", tt.offlineAfter, got, tt.want)
		}
	}
}

func TestNewAgentHealthServiceMinimumThreshold(t *testing.T) {
	s := NewAgentHealthService(nil, nil, 5*time.Second)
	if s.offlineAfter != time.Minute {
		t.Errorf("offlineAfter = %s, want the 1m minimum", s.offlineAfter)
	}
}

func TestLastSeen(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hb := created.Add(time.Hour)

	if got := lastSeen(models.Agent{CreatedAt: created}); !got.Equal(created) {
		t.Errorf("without heartbeat lastSeen = %s, want created_at", got)
	}
	if got := lastSeen(models.Agent{CreatedAt: created, LastHeartbeat: &hb}); !got.Equal(hb) {
		t.Errorf("with heartbeat lastSeen = %s, want last heartbeat", got)
	}
}

func TestAutoIncidentDescriptionMentionsService(t *testing.T) {
	if !strings.Contains(AutoIncidentDescription(&models.Service{Name: "web"}, models.CheckResult{}), "web") {
		t.Error("description should name the service")
	}
}
