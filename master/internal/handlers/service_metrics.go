package handlers

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// serviceStatuses are the values uptimehub_service_status reports, one
// series each, so that alerts can match any of them
var serviceStatuses = []string{"up", "degraded", "down", "unknown"}

// Labels on every per-service metric. "service", "namespace", "pod",
// "instance" and "job" are left alone on purpose: Prometheus puts its own
// there when it scrapes the master, and would rename ours to "exported_...".
var serviceLabels = []string{"service_id", "service_name", "service_group", "agent", "agent_group"}

const serviceMetricsSQL = `
SELECT CAST(s.id AS text) AS id, s.name, s.group_name AS "group", s.status, s.cert_expires_at, COALESCE(a.name, '') AS agent, COALESCE(g.name, '') AS agent_group,
       (SELECT checked_at FROM check_results WHERE service_id = s.id ORDER BY checked_at DESC LIMIT 1) AS checked_at,
       (SELECT response_time FROM check_results WHERE service_id = s.id ORDER BY checked_at DESC LIMIT 1) AS response_time,
       EXISTS (
           SELECT 1 FROM maintenance_windows m
           WHERE m.scheduled_start <= @now AND m.scheduled_end > @now AND COVERS(m.service_ids, s.id)
       ) AS in_maintenance,
       u.week, u.month, u.quarter
FROM services s
LEFT JOIN agents a ON a.id = s.agent_id AND a.deleted_at IS NULL
LEFT JOIN agent_groups g ON g.id = a.agent_group_id AND g.deleted_at IS NULL
LEFT JOIN (
    SELECT service_id, ` + averageUptimeSQL + `
    FROM uptime_aggregations
    WHERE period_type = 'daily' AND period_start > @quarter
    GROUP BY service_id
) u ON u.service_id = s.id
WHERE s.deleted_at IS NULL`

const agentMetricsSQL = `
SELECT a.name, COALESCE(g.name, '') AS "group", a.status, a.last_heartbeat
FROM agents a LEFT JOIN agent_groups g ON g.id = a.agent_group_id AND g.deleted_at IS NULL
WHERE a.deleted_at IS NULL AND a.status IS DISTINCT FROM 'inactive'`

type serviceMetricsRow struct {
	ID, Name, Group, Status string
	Agent, AgentGroup       string
	CheckedAt               *time.Time
	CertExpiresAt           *time.Time
	ResponseTime            *int
	InMaintenance           bool
	Week, Month, Quarter    *float64
}

type agentMetricsRow struct {
	Name, Group, Status string
	LastHeartbeat       *time.Time
}

// RegisterServiceMetrics adds gauges for every service and agent, by name.
// Anyone who can read /metrics can then see the names of private services,
// so the master only calls this when METRICS_SERVICES or METRICS_TOKEN says so.
func RegisterServiceMetrics(reg *metrics.Registry, db *gorm.DB) {
	reg.NewCollector(func() []metrics.Gauge {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var svcs []serviceMetricsRow
		if err := db.WithContext(ctx).Raw(dialect.SQL(db, serviceMetricsSQL), uptimeWindows(time.Now().UTC(), uuid.Nil)).Scan(&svcs).Error; err != nil {
			log.Printf("⚠️  Reading service metrics failed: %v", err)
			return nil
		}
		var agents []agentMetricsRow
		if err := db.WithContext(ctx).Raw(agentMetricsSQL).Scan(&agents).Error; err != nil {
			log.Printf("⚠️  Reading agent metrics failed: %v", err)
			return nil
		}
		places, err := placeRows(db.WithContext(ctx), time.Now())
		if err != nil {
			log.Printf("⚠️  Reading the metrics of places failed: %v", err)
			return nil
		}
		return slices.Concat(serviceGauges(svcs), placeGauges(places), agentGauges(agents))
	})
}

// placeRow is a service as one of several places sees it
type placeRow struct {
	models.Service
	services.Place
}

func placeRows(db *gorm.DB, now time.Time) ([]placeRow, error) {
	var svcs []models.Service
	if err := db.Where("also_from <> '{}'").Find(&svcs).Error; err != nil {
		return nil, err
	}
	places, err := services.PlacesOfEach(db, svcs, now)
	if err != nil {
		return nil, err
	}
	var rows []placeRow
	for _, svc := range svcs {
		for _, place := range places[svc.ID] {
			rows = append(rows, placeRow{svc, place})
		}
	}
	return rows, nil
}

func placeGauges(rows []placeRow) []metrics.Gauge {
	up := metrics.Gauge{Name: "uptimehub_service_place_up", Labels: serviceLabels,
		Help: "1 if this agent can reach the service, 0 if it can't. Only for services that are checked from several places, and missing while the agent doesn't report."}
	response := metrics.Gauge{Name: "uptimehub_service_place_response_time_seconds", Labels: serviceLabels,
		Help: "How long the latest check of this agent took. Only for services that are checked from several places."}
	for _, r := range rows {
		if r.Check == nil {
			continue
		}
		group := ""
		if r.Place.Agent.AgentGroup != nil {
			group = r.Place.Agent.AgentGroup.Name
		}
		labels := []string{r.Service.ID.String(), r.Service.Name, r.GroupName, r.Place.Agent.Name, group}
		up.Samples = append(up.Samples, metrics.Sample{LabelValues: labels, Value: boolValue(r.Check.IsUp)})
		response.Samples = append(response.Samples, metrics.Sample{LabelValues: labels, Value: float64(r.Check.ResponseTime) / 1000})
	}
	return []metrics.Gauge{up, response}
}

func serviceGauges(rows []serviceMetricsRow) []metrics.Gauge {
	up := metrics.Gauge{Name: "uptimehub_service_up", Labels: serviceLabels,
		Help: "1 if the service is up or degraded, 0 if it is down. Missing while its status is unknown."}
	status := metrics.Gauge{Name: "uptimehub_service_status", Labels: with(serviceLabels, "status"),
		Help: "1 for the service's current status, 0 for the others."}
	response := metrics.Gauge{Name: "uptimehub_service_response_time_seconds", Labels: serviceLabels,
		Help: "How long the service's latest check took."}
	checked := metrics.Gauge{Name: "uptimehub_service_last_check_timestamp_seconds", Labels: serviceLabels,
		Help: "When the service was last checked (Unix time)."}
	maintenance := metrics.Gauge{Name: "uptimehub_service_in_maintenance", Labels: serviceLabels,
		Help: "1 while the service is in a maintenance window."}
	certificate := metrics.Gauge{Name: "uptimehub_service_certificate_expiry_timestamp_seconds", Labels: serviceLabels,
		Help: "When the service's TLS certificate runs out (Unix time). Only for https addresses."}
	uptime := metrics.Gauge{Name: "uptimehub_service_uptime_ratio", Labels: with(serviceLabels, "window"),
		Help: "Average daily uptime from 0 to 1, as on the status page. Updated every hour."}

	for _, r := range rows {
		labels := []string{r.ID, r.Name, r.Group, r.Agent, r.AgentGroup}
		for _, s := range serviceStatuses {
			status.Samples = append(status.Samples, metrics.Sample{LabelValues: with(labels, s), Value: boolValue(r.Status == s)})
		}
		maintenance.Samples = append(maintenance.Samples, metrics.Sample{LabelValues: labels, Value: boolValue(r.InMaintenance)})

		if r.CheckedAt != nil {
			checked.Samples = append(checked.Samples, metrics.Sample{LabelValues: labels, Value: unixSeconds(*r.CheckedAt)})
		}
		if r.CertExpiresAt != nil {
			certificate.Samples = append(certificate.Samples, metrics.Sample{LabelValues: labels, Value: unixSeconds(*r.CertExpiresAt)})
		}
		// An old answer says nothing about a service nobody checks now
		if r.Status != "unknown" {
			up.Samples = append(up.Samples, metrics.Sample{LabelValues: labels, Value: boolValue(r.Status != "down")})
			if r.ResponseTime != nil {
				response.Samples = append(response.Samples, metrics.Sample{LabelValues: labels, Value: float64(*r.ResponseTime) / 1000})
			}
		}

		for _, w := range []struct {
			window string
			pct    *float64
		}{{"7d", r.Week}, {"30d", r.Month}, {"90d", r.Quarter}} {
			if w.pct != nil {
				uptime.Samples = append(uptime.Samples, metrics.Sample{LabelValues: with(labels, w.window), Value: *w.pct / 100})
			}
		}
	}
	return []metrics.Gauge{up, status, response, checked, certificate, maintenance, uptime}
}

func agentGauges(rows []agentMetricsRow) []metrics.Gauge {
	labels := []string{"agent", "agent_group"}
	up := metrics.Gauge{Name: "uptimehub_agent_up", Labels: labels, Help: "1 while the agent reports, 0 when it is offline."}
	seen := metrics.Gauge{Name: "uptimehub_agent_last_heartbeat_timestamp_seconds", Labels: labels,
		Help: "When the agent last sent a heartbeat (Unix time)."}
	for _, r := range rows {
		values := []string{r.Name, r.Group}
		up.Samples = append(up.Samples, metrics.Sample{LabelValues: values, Value: boolValue(r.Status == services.AgentStatusActive)})
		if r.LastHeartbeat != nil {
			seen.Samples = append(seen.Samples, metrics.Sample{LabelValues: values, Value: unixSeconds(*r.LastHeartbeat)})
		}
	}
	return []metrics.Gauge{up, seen}
}

// with returns a copy of list with one more item
func with(list []string, item string) []string {
	return append(append(make([]string, 0, len(list)+1), list...), item)
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func unixSeconds(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }
