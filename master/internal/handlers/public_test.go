package handlers

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestToPublicIncidentHidesInternalDetails(t *testing.T) {
	agentID := uuid.New()
	svc := &models.Service{
		ID:           uuid.New(),
		AgentID:      &agentID,
		Name:         "payments",
		URL:          "http://payments.prod.svc.cluster.local:8080/healthz",
		DiscoveryKey: "svc/prod/payments",
		Status:       "down",
	}
	inc := models.Incident{
		ID:          uuid.New(),
		ServiceID:   &svc.ID,
		Title:       "payments is experiencing issues",
		Description: "Automated incident: payments (" + svc.URL + ") is not responding",
		Status:      "investigating",
		Severity:    "major",
		StartedAt:   time.Now(),
		Service:     svc,
		Updates:     []models.IncidentUpdate{{ID: uuid.New(), Status: "investigating", Message: "looking"}},
	}

	out := toPublicIncident(inc)

	if out.Description != "Automated incident: payments is not responding" {
		t.Errorf("public description = %q, want it without the service URL", out.Description)
	}
	if out.Service == nil || out.Service.Name != "payments" || out.Service.Status != "down" {
		t.Errorf("public service ref = %+v, want name and status of the service", out.Service)
	}
	if len(out.Updates) != 1 || out.Updates[0].Message != "looking" {
		t.Errorf("updates = %+v, want the incident's one update", out.Updates)
	}
}

func TestToPublicIncidentKeepsManualDescription(t *testing.T) {
	inc := models.Incident{
		ID:          uuid.New(),
		Title:       "Planned database upgrade",
		Description: "We are upgrading the database.",
		IsManual:    true,
		Service:     &models.Service{ID: uuid.New(), Name: "api"},
	}

	if got := toPublicIncident(inc).Description; got != inc.Description {
		t.Errorf("manual incident description changed to %q", got)
	}
}
