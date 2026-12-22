# Architecture

UptimeHub has three parts:

| Part | Runs where | Tech | Job |
|------|-----------|------|-----|
| **Agent** | Inside each Kubernetes cluster you want to monitor | Go, client-go | Finds labelled Services and Ingresses, checks them over HTTP or TCP, reports results |
| **Master** | Once, anywhere the agents can reach | Go, Gin, GORM, PostgreSQL | Stores results, works out each service's status, opens and resolves incidents, sends alerts, serves the API |
| **Frontend** | Next to the master | Next.js, Tailwind, React Query | Public status page and admin dashboard |

Agents only make outgoing HTTPS calls to the master, so clusters need no
inbound access, and one master can watch many clusters.

## Components

```mermaid
flowchart LR
    subgraph clusterA["Kubernetes cluster A"]
        direction TB
        svcA["Services and Ingresses<br/>labelled monitoring.enabled=true"]
        agentA["UptimeHub agent"]
        agentA -- "watch (K8s API)" --> svcA
        agentA -- "HTTP / TCP checks" --> svcA
    end

    subgraph clusterB["Kubernetes cluster B"]
        direction TB
        svcB["Services and Ingresses"]
        agentB["UptimeHub agent"]
        agentB -- "watch + check" --> svcB
    end

    subgraph central["UptimeHub (one install)"]
        direction TB
        master["Master API<br/>(Go)"]
        db[("PostgreSQL")]
        frontend["Frontend<br/>status page + admin"]
        master --> db
        frontend -- "/api" --> master
    end

    agentA -- "register, discovery,<br/>results, heartbeat (HTTPS)" --> master
    agentB -- "HTTPS" --> master
    master -- "alerts" --> channels["Email · Slack · Webhooks"]
    prometheus["Prometheus · Grafana<br/>(optional)"] -- "/metrics" --> master
    visitors(["Your users"]) --> frontend
    admins(["Your team"]) --> frontend
```

## From a label to an alert

What happens after you label a Service, and when it stops answering:

```mermaid
sequenceDiagram
    autonumber
    participant K as Kubernetes API
    participant A as Agent
    participant M as Master
    participant DB as PostgreSQL
    participant N as Email / Slack / Webhook

    A->>M: POST /api/agent/register (group enrollment token)
    M-->>A: agent token (stored hashed)

    loop every config sync (60s)
        A->>K: list Services and Ingresses with monitoring.enabled=true
        A->>M: POST /api/agent/discovery
        M->>DB: add new services, remove ones that are gone
        A->>M: GET /api/agent/config
        M-->>A: services to check, with interval, timeout and retries
    end

    loop each service on its own interval
        A->>A: HTTP or TCP check
    end
    A->>M: POST /api/agent/status (batched results)
    M->>DB: store results (only for services this agent owns)
    M->>M: N failures in a row → down

    alt service went down, no maintenance window
        M->>DB: open incident, with the reason
        M->>N: alert
    else service is up again
        M->>DB: resolve incident
        M->>N: recovery alert
    end

    A->>M: POST /api/agent/heartbeat (every 60s)
    Note over M: No heartbeat for AGENT_OFFLINE_AFTER →<br/>agent offline, its services "unknown", alert
```

## Service status

The master works out a status from each service's most recent checks
(`failure_threshold` is 3 by default):

```mermaid
stateDiagram-v2
    [*] --> unknown: added
    unknown --> up: check passes
    up --> degraded: a check fails
    degraded --> up: check passes
    degraded --> down: failure_threshold failures in a row
    down --> up: check passes (incident resolved)
    up --> unknown: agent stops reporting
    degraded --> unknown: agent stops reporting
    down --> unknown: agent stops reporting
```

While a service is inside a maintenance window, going down opens no incident
and sends no alert. If it is still down when the window ends, the incident is
opened then.

## Data

| Table | Holds | Kept for |
|-------|-------|---------|
| `check_results` | Every check: up or down, status code, response time | `CHECK_RETENTION_DAYS` (90) |
| `uptime_aggregations` | Hourly and daily uptime % (share of the checked time a service was up) and average response time | Forever |
| `incidents`, `incident_updates` | Automatic and manual incidents with their timeline, and why the check failed (admins only) | Forever |
| `services`, `agents`, `agent_groups` | What is monitored, and by whom | Until deleted |
| `maintenance_windows`, `notification_channels`, `alert_logs`, `admin_users` | Admin data | Until deleted |

Prometheus can read the current figures from `/metrics`; PostgreSQL stays the
only store. [Prometheus and Grafana](prometheus-grafana.md) explains how to
connect them, and why it is this way round.

The schema is managed by numbered SQL migrations in
[`master/internal/database/migrations`](../master/internal/database/migrations),
applied in order at startup.

## Where to look in the code

| Area | Path |
|------|------|
| API routes | [`master/cmd/server/main.go`](../master/cmd/server/main.go) |
| Status, incidents | [`master/internal/services/monitor.go`](../master/internal/services/monitor.go) |
| Offline agents | [`master/internal/services/agent_health.go`](../master/internal/services/agent_health.go) |
| Uptime history | [`master/internal/services/aggregator.go`](../master/internal/services/aggregator.go) |
| Alerts | [`master/internal/notifier`](../master/internal/notifier) |
| Kubernetes discovery | [`agent/internal/discovery`](../agent/internal/discovery) |
| Checks and scheduling | [`agent/internal/checker`](../agent/internal/checker), [`agent/internal/scheduler`](../agent/internal/scheduler) |
| Status page | [`frontend/src/app/page.tsx`](../frontend/src/app/page.tsx) |
| API reference | [`docs/openapi.yaml`](openapi.yaml) |
