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

func TestStatusCopyAlert(t *testing.T) {
	now := time.Now()
	bad := statusCopyAlert("the storage service answered 403", now.Add(-20*time.Minute), now)
	if bad.Status != "investigating" || !strings.Contains(bad.Description, "20m: the storage service answered 403") || bad.Link == "" {
		t.Errorf("alert = %+v", bad)
	}
	good := statusCopyAlert("", now.Add(-time.Hour), now)
	if good.Status != "resolved" || good.ResolvedAt == nil || headline(good) != good.Title {
		t.Errorf("alert when it works again = %+v", good)
	}
}
