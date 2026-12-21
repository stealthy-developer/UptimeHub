# Contributing to UptimeHub

Thanks for your interest in contributing! This document covers the basics.

## Development setup

Prerequisites: Docker, Go 1.22+ (CI builds with a supported Go release, currently 1.27), Node.js 22+. Optional: golangci-lint v2 and govulncheck for `make lint` and `make vulncheck`.

```bash
# Start everything
make dev

# Or run pieces individually against a local database
make db-up
make master-run       # in one terminal
make frontend-dev     # in another
make agent-run        # optional; needs ENROLLMENT_TOKEN (create a group in the admin UI)
```

The admin UI is at http://localhost:3000/admin/login (dev credentials: `admin@uptimehub.local` / `admin123`).

## Before opening a PR

```bash
# Go components
make master-test
make agent-test
cd master && go vet ./...
cd agent && go vet ./...

make lint             # golangci-lint (CI only fails on new issues)
make vulncheck        # govulncheck

# Frontend
cd frontend && npm run typecheck && npm run build

# Helm chart (if you touched it)
helm lint deploy/helm/uptimehub-agent \
  --set master.url=https://example.com --set master.enrollmentToken=x
```

CI runs the same checks on every pull request.

## Guidelines

- Keep PRs focused — one feature or fix per PR.
- Add or update tests for behavior changes.
- New master configuration must come from environment variables with sane
  defaults (see `master/internal/config/config.go`) and be documented in
  `.env.example`.
- Database schema changes need a new SQL file in
  `master/internal/database/migrations/` (next number, e.g.
  `0004_add_service_tags.sql`) as well as the GORM model change. Migrations
  run in order at startup, each once, in a transaction. Never edit a
  migration that has been released. `make master-db-test` (or CI) checks
  that every model field has a column.

## Reporting bugs

Open an issue with steps to reproduce, expected vs. actual behavior, and
relevant logs (`make dev-logs`).

## API changes

The master's HTTP API is described in [`docs/openapi.yaml`](docs/openapi.yaml).
When you add, remove or change an endpoint, update the spec in the same PR;
CI checks that every route in `master/cmd/server/main.go` is documented
(`python scripts/check-openapi-routes.py`).
