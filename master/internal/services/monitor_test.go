package services

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func checks(ups ...bool) []models.CheckResult {
	results := make([]models.CheckResult, len(ups))
	for i, up := range ups {
		results[i] = models.CheckResult{IsUp: up}
	}
	return results
}

func TestComputeStatus(t *testing.T) {
	tests := []struct {
		name      string
		checks    []models.CheckResult // newest first
		threshold int
		want      string
	}{
		{"all passing", checks(true, true, true), 3, "up"},
		{"single check passing", checks(true), 3, "up"},
		{"one recent failure", checks(false, true, true), 3, "degraded"},
		{"two consecutive failures below threshold", checks(false, false, true), 3, "degraded"},
		{"threshold consecutive failures", checks(false, false, false), 3, "down"},
		{"recovered after failures", checks(true, false, false), 3, "up"},
		{"old failures do not count", checks(true, false, false, false), 3, "up"},
		{"threshold one goes straight down", checks(false), 1, "down"},
		{"more failures than threshold", checks(false, false, false, false), 3, "down"},
		{"non-consecutive failures stay degraded", checks(false, true, false, false), 3, "degraded"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := computeStatus(tt.checks, tt.threshold); got != tt.want {
				t.Errorf("computeStatus(%v, %d) = %q, want %q", tt.checks, tt.threshold, got, tt.want)
			}
		})
	}
}

func TestFilterOwnedResults(t *testing.T) {
	own1, own2, other := uuid.New(), uuid.New(), uuid.New()
	results := []models.CheckResult{
		{ServiceID: own1, IsUp: true},
		{ServiceID: other, IsUp: false},
		{ServiceID: own2, IsUp: true},
		{ServiceID: own1, IsUp: false},
	}

	kept := filterOwnedResults(results, []uuid.UUID{own1, own2})
	if len(kept) != 3 {
		t.Fatalf("kept %d results, want 3", len(kept))
	}
	for _, r := range kept {
		if r.ServiceID == other {
			t.Errorf("result for a service the agent does not own was kept")
		}
	}

	if got := filterOwnedResults(results, nil); len(got) != 0 {
		t.Errorf("with no owned services kept %d results, want 0", len(got))
	}
}

func TestUniqueServiceIDs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	ids := uniqueServiceIDs([]models.CheckResult{{ServiceID: a}, {ServiceID: b}, {ServiceID: a}})
	if len(ids) != 2 || ids[0] != a || ids[1] != b {
		t.Errorf("uniqueServiceIDs = %v, want [%v %v]", ids, a, b)
	}
}

func TestAutoIncidentDescriptionHasNoURL(t *testing.T) {
	got := AutoIncidentDescription(&models.Service{Name: "payments"})
	if got != "Automated incident: payments is not responding" {
		t.Errorf("AutoIncidentDescription = %q", got)
	}
}

func TestResultsFromTheFuture(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	results := func(offsets ...time.Duration) []models.CheckResult {
		var out []models.CheckResult
		for _, o := range offsets {
			out = append(out, models.CheckResult{CheckedAt: now.Add(o)})
		}
		return out
	}
	// A few seconds ahead, or results that waited: left alone
	fine := results(-time.Hour, 20*time.Second)
	if ahead := fromTheFuture(fine, now); ahead != 0 || !fine[1].CheckedAt.Equal(now.Add(20*time.Second)) {
		t.Errorf("small difference: ahead %s, %v", ahead, fine)
	}
	// Two hours ahead: moved back together
	wrong := results(2*time.Hour-time.Minute, 2*time.Hour)
	if ahead := fromTheFuture(wrong, now); ahead != 2*time.Hour || !wrong[1].CheckedAt.Equal(now) || !wrong[0].CheckedAt.Equal(now.Add(-time.Minute)) {
		t.Errorf("two hours ahead: ahead %s, %v", ahead, wrong)
	}
}
