# Changelog

All notable changes to UptimeHub are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Until 1.0, minor
versions may include breaking changes; they are called out under **Changed**.

## [Unreleased]

## [0.2.0] - 2026-12-22

UptimeHub now says why a service is down, and works with Prometheus and
Grafana.

### Upgrade notes

- One small database change runs by itself at startup.
- Nothing new is switched on for you: `/metrics` only lists services by name
  once you ask for it, or if you already set `METRICS_TOKEN`.
- Webhook alerts have two new fields, `cause` and `url`, and Slack and email
  alerts have extra lines at the end. Existing fields are unchanged.

### Added

- **Why it's down.** Alerts and incidents give the reason, such as "Connection
  refused", "HTTP 503 Service Unavailable" or "TLS certificate expired". The
  public status page doesn't show it.
- **A page for every service** in the admin, with the full error, uptime for 24
  hours to 90 days, a response time chart, the latest failed checks and past
  incidents. Click a service's name to open it.
- **Links in alerts** to that page, and how long the service was down once it
  recovers. Set `PUBLIC_URL`; the Helm chart uses your Ingress host.
- **Prometheus metrics for every service and agent**: status, response time,
  uptime and maintenance. See
  [docs/prometheus-grafana.md](docs/prometheus-grafana.md).
- **A Grafana dashboard and alert rules** in the Helm chart
  (`metrics.grafanaDashboard`, `metrics.prometheusRule`). With the rules,
  Alertmanager can pass alerts on to PagerDuty, Microsoft Teams, Telegram and
  others.
- `make demo-grafana` runs the demo with Prometheus and Grafana.
- API: `GET /api/admin/services/{id}`.

## [0.1.1] - 2026-12-22

Fixes only. If you run 0.1.0, please read the upgrade notes.

### Upgrade notes

- **Check which services are public.** 0.1.0 showed every discovered service on
  the public status page (its name, status, uptime and incidents, not its URL),
  and ignored an unticked "Show on public status page" when you added one by
  hand. This version stores new services correctly, but it can't tell which
  existing ones you made public on purpose, so it leaves them as they are. After
  upgrading, open **Admin → Services** and click the eye icon on each service
  that should be private. To hide all discovered services at once, run this in
  the UptimeHub database:
  `UPDATE services SET is_public = false WHERE source = 'discovered';`
- **Alert channels** saved with "Enabled" off were switched on. Check them under
  **Admin → Alerts**.
- **Uptime figures go up.** 0.1.0 counted outages several times too heavily. Past
  days are recalculated in the background after the first start, as far back as
  check results are kept (90 days by default).
- **Agent groups you deleted** left their services behind. Discovered ones are
  removed during the upgrade; ones you added by hand are kept without an agent,
  so edit them to pick a new one.
- **Upgrade the master first**, then the agents. If several clusters shared one
  agent name, each gets its own agent again; the clusters after the first show
  their services as new, private ones.
- The database changes run by themselves at startup. Back up the database first.

### Fixed

- Services meant to be private no longer appear on the public status page.
- Uptime is the share of time a service was up. Before, a one-hour outage showed
  as 88.46% for the day instead of 95.83% with default settings.
- A service that was never checked shows "No data yet" instead of 100% uptime.
- Agents with the same name in different clusters no longer take over each
  other's identity and delete each other's services.
- Deleting an agent group no longer leaves its services showing their last
  status forever, and the group's name can be used again.
- Services added by hand can be moved to another agent.
- Signing in works at any address, such as a server's IP address, and no longer
  blames the password for other problems.
- Discovery checks databases, caches and queues over TCP on their default ports,
  or on any port with the annotation `monitoring.type: "tcp"`. Before, they were
  checked over HTTP and always showed as down.
- New alert channels can be saved turned off.
- The colored status dots are visible again.
- The Agents page has the right title and shows an error when a group can't be
  created or deleted.

### Changed

- The API stores a service as private when `is_public` is left out of a create
  request, and `uptime_pct` is `null` for services without data.
- The README describes database checks and compares with Gatus accurately.
- CI lints the whole code base instead of only changed lines, so release tags no
  longer fail on older code, and it tests the frontend's API proxy.

## [0.1.0] - 2026-12-21

First public release.

### Added

- Public status page with service groups, 90-day uptime bars, open and past incidents and scheduled maintenance.
- Kubernetes agent that discovers Services and Ingresses labelled `monitoring.enabled=true` and checks them over HTTP or TCP, each on its own interval.
- Multi-cluster setup: agents enroll with agent group tokens and report to one master.
- Automatic incidents after a configurable number of failed checks in a row, resolved on recovery.
- Alerts by email, Slack and webhooks, with a test button for each channel.
- Agents that stop sending heartbeats are marked offline, their services show "unknown", and an alert is sent.
- Admin dashboard: services (create, edit, public or private), incidents, maintenance windows, agents and groups, alert channels.
- Multiple admin users with admin and viewer roles, password change, and login rate limits.
- Maintenance windows pause incidents and alerts for the services they cover.
- Full-stack Helm chart (master, frontend, PostgreSQL, ingress, optional agent) and an agent-only chart.
- Versioned SQL migrations, applied at startup.
- Prometheus `/metrics`, `/livez` and `/readyz` probes, request IDs and structured JSON logs on the master; health and metrics endpoints on the agent.
- OpenAPI 3.1 description of the master API, checked against the routes in CI.
- CI: build, unit and database tests, golangci-lint, govulncheck, CodeQL, Dependabot, Helm lint and schema validation, container images on GitHub Container Registry.

### Security

- Agents can only report results for their own services.
- The public incidents API leaves out private services and internal details such as URLs.
- Agent and enrollment tokens are stored hashed; alert channel secrets are hidden in API responses.
- Frontend dependencies upgraded past known critical vulnerabilities (Next.js 15.5.31, axios 1.22).
- Container images run as non-root on distroless bases.

[Unreleased]: https://github.com/stealthy-developer/UptimeHub/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/stealthy-developer/UptimeHub/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/stealthy-developer/UptimeHub/releases/tag/v0.1.0
