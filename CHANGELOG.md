# Changelog

All notable changes to UptimeHub are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Until 1.0, minor
versions may include breaking changes; they are called out under **Changed**.

## [Unreleased]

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

[Unreleased]: https://github.com/stealthy-developer/UptimeHub/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/stealthy-developer/UptimeHub/releases/tag/v0.1.0
