package handlers

import (
	"strings"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
)

func TestServiceGauges(t *testing.T) {
	at := time.UnixMilli(1_797_900_000_500)
	ms, pct := 120, 99.5
	reg := metrics.NewRegistry()
	reg.NewCollector(func() []metrics.Gauge {
		return append(serviceGauges([]serviceMetricsRow{
			{ID: "1", Name: "Checkout", Group: "Shop", Status: "degraded", Agent: "eu", AgentGroup: "production", CheckedAt: &at, CertExpiresAt: &at, ResponseTime: &ms, Month: &pct},
			{ID: "2", Name: "Search", Status: "down", Agent: "eu", CheckedAt: &at, ResponseTime: &ms, InMaintenance: true},
			{ID: "3", Name: "Staging", Status: "unknown", Agent: "old", CheckedAt: &at, ResponseTime: &ms},
			{ID: "4", Name: "New", Status: "unknown"},
		}), agentGauges([]agentMetricsRow{
			{Name: "eu", Group: "production", Status: "active", LastHeartbeat: &at},
			{Name: "old", Status: "offline"},
		})...)
	})
	var b strings.Builder
	reg.Render(&b)
	got := b.String()

	checkout := `service_id="1",service_name="Checkout",service_group="Shop",agent="eu",agent_group="production"`
	search := `service_id="2",service_name="Search",service_group="",agent="eu",agent_group=""`
	for _, line := range []string{
		"# TYPE uptimehub_service_up gauge\n",
		"uptimehub_service_up{" + checkout + "} 1\n",
		"uptimehub_service_up{" + search + "} 0\n",
		"uptimehub_service_status{" + checkout + `,status="degraded"} 1` + "\n",
		"uptimehub_service_status{" + checkout + `,status="up"} 0` + "\n",
		"uptimehub_service_response_time_seconds{" + checkout + "} 0.12\n",
		// Timestamps keep every digit
		"uptimehub_service_last_check_timestamp_seconds{" + checkout + "} 1.7979000005e+09\n",
		"uptimehub_service_certificate_expiry_timestamp_seconds{" + checkout + "} 1.7979000005e+09\n",
		"uptimehub_service_in_maintenance{" + search + "} 1\n",
		"uptimehub_service_uptime_ratio{" + checkout + `,window="30d"} 0.995` + "\n",
		`uptimehub_agent_up{agent="eu",agent_group="production"} 1` + "\n",
		`uptimehub_agent_up{agent="old",agent_group=""} 0` + "\n",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in:\n%s", line, got)
		}
	}
	for _, line := range []string{
		`uptimehub_service_up{service_id="3"`,                    // unknown is neither up nor down
		`uptimehub_service_response_time_seconds{service_id="3"`, // and its last answer is old
		`uptimehub_service_last_check_timestamp_seconds{service_id="4"`,
		`uptimehub_service_certificate_expiry_timestamp_seconds{service_id="2"`,
		`window="7d"`,
	} {
		if strings.Contains(got, line) {
			t.Errorf("unexpected %q in:\n%s", line, got)
		}
	}
}
