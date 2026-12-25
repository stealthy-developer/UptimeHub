# UptimeHub Helm chart (full stack)

Installs everything UptimeHub needs in one release:

| Component | What it is | Toggle |
|-----------|------------|--------|
| master | Status page, admin UI, API, built-in checks, incidents, alerts | always |
| postgresql | Single-instance PostgreSQL with a PVC; not needed with `sqlite.enabled` | `postgresql.enabled` |
| ingress | One host for the web pages and the API | `ingress.enabled` |
| agent | Finds and checks the services of the cluster the chart is installed in | `agent.enabled` |

To monitor more clusters, install the separate `uptimehub-agent` chart in each of them and point it at this master.

## Install

From the published chart (each release is pushed to GitHub Container Registry):

```bash
helm install uptimehub oci://ghcr.io/stealthy-developer/charts/uptimehub --version 1.3.0 \
  -n uptimehub --create-namespace \
  --set ingress.enabled=true --set ingress.host=status.example.com
```

Or from a clone of the repository:

```bash
helm install uptimehub ./deploy/helm/uptimehub -n uptimehub --create-namespace \
  --set ingress.enabled=true --set ingress.host=status.example.com
```

The admin password is generated on first start and printed once in the master logs (or set `master.adminPassword`). The JWT secret and the database password are generated once and kept in the release Secret across upgrades.

For a small install, `--set sqlite.enabled=true` leaves out PostgreSQL: one pod
keeps everything in a file on its volume. When it grows, `sqlite.copyToPostgresql`
[moves the data to PostgreSQL](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/operations.md#move-from-the-file-to-postgresql). There is no
way back from PostgreSQL to a file.

Add the first address to check in **Admin → Services**; the master checks it
itself. To have the services of this cluster found by label, create an agent group in **Admin → Agents → Groups** and turn on the in-cluster agent:

```bash
helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
  --set agent.enabled=true --set agent.enrollmentToken=<token>
```

## Common settings

| Value | Default | Notes |
|-------|---------|-------|
| `imageTag` | `""` (the chart's appVersion) | Tag for both images, such as `1.3.0`; `latest` follows `main` |
| `master.existingSecret` | `""` | Secret with `JWT_SECRET` and optionally `ADMIN_PASSWORD` |
| `master.env` | `production` | `development` is for trying things out: it allows a weak JWT secret and signs you in with `admin123` |
| `sqlite.enabled` | `false` | Keep the data in one file on a volume, without PostgreSQL; for new, small installs |
| `sqlite.copyToPostgresql` | `false` | With `sqlite.enabled=false`: copies the file into the empty PostgreSQL before the master starts, once |
| `postgresql.enabled` | `true` | Set `false` and fill `externalDatabase.*` for a managed database |
| `externalDatabase.existingSecret` | `""` | Secret with `DB_PASSWORD` |
| `agent.watchNamespace` | `""` | Empty watches all namespaces |
| `master.rawCheckDays` | `7` | Full days every single check result is kept, before it is summed up |
| `master.checkRetentionDays` | `90` | Days check results are kept in all |
| `master.builtinChecks` | `true` | Let the master check services itself |
| `master.alertGrouping` | `true` | One alert for services of an agent that fail together |
| `master.remindAfter` | `""` | Remind the team when nobody is on an outage this long after the alert, such as `30m`; empty never does |
| `master.certWarnDays` | `14` | Days before a TLS certificate runs out to warn first; `0` never warns |
| `master.domainWarnDays` | `30` | The same for domain names; `0` never warns and asks no registry |
| `master.internetCheck` | `""` | Who is asked whether the master has internet when a check of a public address fails: public name servers, or your own list of `host:port`; `"false"` turns it off |
| `agent.watchChanges` | `false` | Alerts name new versions and restarts just before an outage. The agent may then also list Deployments, StatefulSets and DaemonSets |
| `agent.allowPublic` | `false` | Lets the annotation `monitoring.public` put a service on the status page |
| `master.oidc.issuer` | `""` | [Single sign-on](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/single-sign-on.md) with a company login |
| `master.passwordLogin` | `true` | `false` leaves single sign-on as the only way in |
| `master.publicUrl` | the Ingress host | Alerts link to the service's page there |
| `master.trustedProxies` | private networks | Proxies whose `X-Forwarded-For` is believed, for the limits on signing in |
| `master.statusCopy.to` | `""` | [A copy of the status page](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/status-page-copy.md) in a bucket, such as `s3://my-status-page`, for when the cluster is down |
| `master.smtp.host` | `""` | A mail server, so that visitors can get [incident news by email](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/visitor-emails.md); needs `master.smtp.from` too |
| `config` | `{}` | Services, alert channels and the look of the status page [from a file](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/config-file.md), so that they can live in Git |
| `metrics.serviceMonitor.enabled` | `false` | Lets the Prometheus Operator scrape UptimeHub |
| `metrics.prometheusRule.enabled` | `false` | Alert rules for the Prometheus Operator |
| `metrics.grafanaDashboard.enabled` | `false` | Dashboard for Grafana's sidecar |
| `master.metricsToken` | `""` | Bearer token for `/metrics` |

The three `metrics.*` options also add every service by name to `/metrics`,
private ones included; see
[Prometheus and Grafana](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/prometheus-grafana.md).

See `values.yaml` for everything else, including resources, probes and security contexts.

## Notes

- Keep `master.replicaCount` at 1 for now: the aggregation and retention workers are not leader-elected yet.
- The bundled PostgreSQL is a single pod without backups. For production data use a managed database or an operator such as CloudNativePG.
- **Argo CD and other tools that only render the chart:** the secrets that the chart generates come out different every time, which signs everybody out and locks the bundled PostgreSQL. Set `master.existingSecret`, and `postgresql.password` or your own database.
- Upgrades, backups, a lost password and proxies are explained in [Running UptimeHub](https://github.com/stealthy-developer/UptimeHub/blob/main/docs/operations.md).
- With `sqlite.enabled`, back up with `kubectl exec deploy/uptimehub-master -- /server backup - > uptimehub-backup.db`.
- The master serves the web pages and the API on one address, so no CORS setup is needed.
- The Service `<release>-frontend` is left from before 0.3.0, when a separate pod served the web pages. It leads to the master now, and stays for all of 1.x. Set `frontend.enabled=false` if nothing uses it.
