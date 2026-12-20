package notifier

import (
	"strings"
	"testing"
	"time"
)

func TestAgentStatusAlert(t *testing.T) {
	now := time.Now()

	down := agentStatusAlert("eu-prod", false, 12, 3*time.Minute, now)
	if down.Status != "investigating" || !strings.Contains(down.Title, "eu-prod") || !strings.Contains(down.Description, "12 services") {
		t.Errorf("offline alert = %+v", down)
	}
	if down.ResolvedAt != nil {
		t.Error("offline alert should not be resolved")
	}

	up := agentStatusAlert("eu-prod", true, 12, 0, now)
	if up.Status != "resolved" || up.ResolvedAt == nil {
		t.Errorf("online alert = %+v, want a resolved alert", up)
	}
}
