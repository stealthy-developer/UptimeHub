# Prometheus and Grafana

UptimeHub keeps its data in its own database (a file or PostgreSQL) and works
fully on its own; nothing on this page is needed. If you already run Prometheus,
Alertmanager or Grafana, it can feed them too: every service's status, response
time and uptime as metrics, a ready-made dashboard, and alert rules.

![The UptimeHub dashboard in Grafana](images/grafana-dashboard.png)

**Try it:** `make demo-grafana` starts the demo with Prometheus and Grafana.
The dashboard is on http://localhost:3001.

## Set it up in Kubernetes

With [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack)
(or the Prometheus Operator and Grafana's dashboard sidecar), turn on the three
parts in UptimeHub's chart:

```yaml
# values.yaml
metrics:
  serviceMonitor:
    enabled: true
    labels: { release: kube-prometheus-stack }
  prometheusRule:
    enabled: true
    labels: { release: kube-prometheus-stack }
  grafanaDashboard:
    enabled: true
```

`release` is the name you gave kube-prometheus-stack; its Prometheus only looks
at objects with that label unless you configured it otherwise. If the dashboard
doesn't show up, check which namespaces Grafana's sidecar searches
(`grafana.sidecar.dashboards.searchNamespace`).

When upgrading from 0.1 with `--reuse-values`, pass these with `--set` or a
values file as usual.

## Set it up without the Operator

1. Start the master with `METRICS_SERVICES=true`, or set `METRICS_TOKEN`.
2. Add a scrape job:

   ```yaml
   scrape_configs:
     - job_name: uptimehub
       authorization:              # only with METRICS_TOKEN
         credentials: <METRICS_TOKEN>
       static_configs:
         - targets: ["uptimehub-master:8080"]
   ```

3. List [`prometheus-rules.yaml`](../deploy/helm/uptimehub/files/prometheus-rules.yaml) under `rule_files`.
4. In Grafana, import [`grafana-dashboard.json`](../deploy/helm/uptimehub/files/grafana-dashboard.json)
   (**Dashboards → New → Import**).

## Who can see the names

Per-service metrics contain the names of all services, private ones too.
`/metrics` is open to everyone who can reach the master unless `METRICS_TOKEN`
is set, so they are off until you ask for them:

| `METRICS_SERVICES` | `METRICS_TOKEN` | Per-service metrics |
|---|---|---|
| not set | not set | off |
| not set | set | on, with the token |
| `true` | not set | on, for everyone who can reach the master |
| `false` | any | off |

The chart sets `METRICS_SERVICES=true` when you turn on any of the three parts
above. To limit access inside the cluster as well, set `master.metricsToken`;
the ServiceMonitor then uses it.

The web pages are on the same port. So that the Ingress or proxy in front of
them doesn't make the metrics public, the master refuses `/metrics` to
requests that came through a proxy (they carry a header such as
`X-Forwarded-For`), unless a token is set and sent.

## Metrics

Every per-service metric has the labels `service_id`, `service_name`,
`service_group`, `agent` and `agent_group`. For a service with [several places](places.md),
`agent` is its first one, and in the two `..._place_...` metrics the place itself.

| Metric | Meaning |
|--------|---------|
| `uptimehub_service_up` | 1 when up or degraded, 0 when down. Missing while the status is unknown |
| `uptimehub_service_status{status}` | 1 for the current status (`up`, `degraded`, `down`, `unknown`), 0 for the others |
| `uptimehub_service_response_time_seconds` | How long the latest check took |
| `uptimehub_service_last_check_timestamp_seconds` | When the latest check ran |
| `uptimehub_service_certificate_expiry_timestamp_seconds` | When the TLS certificate runs out. Only for https addresses |
| `uptimehub_service_in_maintenance` | 1 during a maintenance window |
| `uptimehub_service_uptime_ratio{window}` | Average daily uptime over `7d`, `30d` or `90d`, from 0 to 1, as on the status page |
| `uptimehub_service_place_up` | For each [place](places.md) that checks the service: 1 when it reaches it, 0 when not. Missing while the place doesn't report. Only there for services with several places |
| `uptimehub_service_place_response_time_seconds` | How long the latest check from there took |
| `uptimehub_agent_up{agent, agent_group}` | 0 when an agent stopped reporting |
| `uptimehub_agent_last_heartbeat_timestamp_seconds{agent, agent_group}` | When it last reported |
| `uptimehub_status_copy_timestamp_seconds` | When the status page was last [copied](status-page-copy.md). Only there when it is |
| `uptimehub_subscribers` | Visitors who get [news by email](visitor-emails.md). Only there with a mail server |
| `uptimehub_visitor_mail_failing` | 1 while emails to them can't be sent. Only there with a mail server |
| `uptimehub_config_file_ok` | 0 while [`CONFIG_FILE`](config-file.md) has mistakes. Only there with one |

Always there, without names: `uptimehub_services{status}`,
`uptimehub_agents{status}`, `uptimehub_open_incidents`,
`uptimehub_build_info{version}` and HTTP request counts and latencies.

## Alerts through Alertmanager

UptimeHub sends email, Slack and webhook alerts itself. With the alert rules,
Alertmanager can send them too, to everything it supports: PagerDuty, Opsgenie,
Microsoft Teams, Telegram, Discord and more, with your own routing, grouping
and silences.

| Alert | When |
|-------|------|
| `UptimeHubServiceDown` | A service is down and not in maintenance |
| `UptimeHubPlaceFailing` | One of [several places](places.md) can't reach a service for 5 minutes, and it is up all the same |
| `UptimeHubAgentOffline` | An agent stopped reporting for a minute after UptimeHub marked it offline |
| `UptimeHubServiceNotChecked` | Nobody has checked a service for 15 minutes, for example because it has no agent |
| `UptimeHubCertificateExpiring` | A TLS certificate runs out in less than 14 days |
| `UptimeHubStatusCopyOld` | The [copy of the status page](status-page-copy.md) hasn't been renewed for 20 minutes |
| `UptimeHubVisitorMailFailing` | [Emails to visitors](visitor-emails.md) couldn't be sent for 30 minutes |
| `UptimeHubConfigFileMistake` | [`CONFIG_FILE`](config-file.md) has had mistakes for 5 minutes |
| `UptimeHubDown` | UptimeHub itself doesn't answer |

`UptimeHubDown` is worth having even if you use UptimeHub's own alerts: it is
the one thing UptimeHub can't tell you.

To avoid hearing about each outage twice, use either Alertmanager or
UptimeHub's own channels for service alerts, not both.

## Why the database stays the main store

- The status page needs users, incidents, maintenance windows and settings.
  Those are records, not metrics, so a database would be needed anyway.
- Uptime history should be exact and last for years. Prometheus keeps 15 days
  by default, and its documentation advises against it where every value has to
  count.
- Agents that lose their connection send the missed results later. A database
  takes them; Prometheus is built for samples that arrive as they happen.
- One database keeps the install small for people who don't run Prometheus.

With PostgreSQL, you can also point Grafana's data source at it, with a
read-only user, for reports of your own. The tables may change between
releases, so prefer the metrics for anything you rely on: [those stay](stability.md).
