# Contributing to UptimeHub

Thanks for your interest in UptimeHub! Contributions of every size help:
reporting a bug, improving the docs, adding a test, or building a feature.

By taking part you agree to follow our [Code of Conduct](CODE_OF_CONDUCT.md).

## Ways to contribute

- **Report a bug** with the [bug form](https://github.com/stealthy-developer/UptimeHub/issues/new?template=bug_report.yml).
- **Suggest a feature** with the [feature form](https://github.com/stealthy-developer/UptimeHub/issues/new?template=feature_request.yml),
  or start a conversation in [Discussions](https://github.com/stealthy-developer/UptimeHub/discussions).
- **Pick up an issue.** Issues labelled
  [`good first issue`](https://github.com/stealthy-developer/UptimeHub/labels/good%20first%20issue)
  are small and well described; [`help wanted`](https://github.com/stealthy-developer/UptimeHub/labels/help%20wanted)
  are bigger ones we'd love help with. Comment on the issue to say you're working on it, so two people don't do the same work.
- **Improve the docs**: typos, unclear steps, missing examples. These PRs are always welcome.

For larger changes (a new check type, a new alert channel, schema changes),
please open an issue or discussion first so we can agree on the approach
before you spend time on it.

Security problems are the exception: report them privately as described in
[SECURITY.md](SECURITY.md).

## How a contribution flows

1. **Fork** the repository and clone your fork.
2. **Create a branch** from `main`: `git checkout -b fix/agent-ingress-port`.
3. **Make your change**, with tests where it changes behavior.
4. **Run the checks** below.
5. **Push** and open a **pull request** against `main`. The template asks what
   changed, why, and how you tested it.
6. **CI runs** automatically: build, tests, lint, vulnerability scan, frontend
   build, Helm lint and API spec check.
7. A maintainer **reviews** it. Expect questions or small change requests; that's normal.
8. Once approved and green, it's **merged** and goes out in the next release.

## Development setup

Prerequisites: Docker with Compose, Go (CI builds with 1.27; the modules need
1.26 or newer), Node.js 22+. Optional: golangci-lint v2 and govulncheck for
`make lint` and `make vulncheck`, Helm for chart changes.

For day-to-day work, run the pieces yourself against a local database:

```bash
make db-up            # PostgreSQL in Docker
make master-run       # API and built-in checks on :8080, in one terminal
make frontend-dev     # web pages on :3000 with live reload, in another
make agent-run        # optional; needs ENROLLMENT_TOKEN and MASTER_URL
```

The built pages are part of the master: `make web` puts them there. Or start
everything at once with `make dev`. The admin UI is then at
http://localhost:8080/admin/login (dev credentials: `admin@uptimehub.local` /
`admin123`). `make help` lists every target.

To try discovery for real, run a local cluster with
[kind](https://kind.sigs.k8s.io) or [k3d](https://k3d.io), install the agent
chart pointing at your master, and label a Service.

## Before opening a PR

```bash
# Go components
make checks-test      # the checker, shared by the master and the agent
make master-test
make agent-test
make master-db-test   # the same on PostgreSQL; needs DATABASE_URL to a disposable one
cd checks && go vet ./...
cd master && go vet ./...
cd agent && go vet ./...

make lint             # golangci-lint (CI checks the whole code base)
make vulncheck        # govulncheck

# Frontend
cd frontend && npm run typecheck && npm run build

# Helm charts (if you touched them)
helm lint deploy/helm/uptimehub
helm lint deploy/helm/uptimehub-agent \
  --set master.url=https://example.com --set master.enrollmentToken=x
```

CI runs the same checks on every pull request.

## Guidelines

- **One thing per PR.** Small PRs get reviewed faster.
- **Commit and PR titles** follow [Conventional Commits](https://www.conventionalcommits.org):
  `feat(agent): add TLS expiry checks`, `fix(frontend): ...`, `docs: ...`.
  The type and scope end up in the changelog.
- **Tests** for behavior changes. Go tests sit next to the code (`*_test.go`);
  database and API tests run on a temporary SQLite file, and on PostgreSQL too
  when `DATABASE_URL` is set (CI does both).
- **Configuration**: new master settings come from environment variables with
  sane defaults (see `master/internal/config/config.go`) and are documented in
  `.env.example`. New agent settings are exposed as Helm values.
- **Database changes** need two new SQL files with the same number, one for
  PostgreSQL in `master/internal/database/migrations/` and one for SQLite in
  its folder `sqlite/` (for example `0007_add_service_tags.sql`), as well as
  the GORM model change. Raw SQL has to work on both: see
  `master/internal/database/dialect`. Migrations
  run in order at startup, each once, in a transaction. Never edit a migration
  that has been released. `make master-db-test` (or CI) checks that every
  model field has a column. A new table also goes into the list in
  `master/internal/database/copy.go`, or moving to PostgreSQL stops; a test
  reminds you.
- **Nothing that people use may break** within 1.x: settings, Helm values, the
  file, the API, webhooks, labels and metrics.
  [docs/stability.md](docs/stability.md) says what that means. A `PUT` leaves
  alone what a request doesn't mention, so new fields can't be reset by old scripts.
- **API changes**: the master's HTTP API is described in
  [`docs/openapi.yaml`](docs/openapi.yaml). When you add, remove or change an
  endpoint, update the spec in the same PR; CI checks that every route in
  `master/cmd/server/main.go` is documented
  (`python scripts/check-openapi-routes.py`).
- **UI changes**: include a screenshot in the PR description.

## Reporting bugs

Use the bug form and include steps to reproduce, what you expected, what
happened, and relevant logs (`make dev-logs`, or `kubectl logs` for the master
and agent). Remove tokens and passwords from logs first.

## Getting help

Ask in [Discussions](https://github.com/stealthy-developer/UptimeHub/discussions),
or comment on the issue you're working on. There are no silly questions.

## License

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE) that covers this project.
