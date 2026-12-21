# UptimeHub Helm chart (full stack)

Installs everything UptimeHub needs in one release:

| Component | What it is | Toggle |
|-----------|------------|--------|
| master | Go API, incidents, alerts, aggregation | always |
| frontend | Public status page and admin UI | `frontend.enabled` |
| postgresql | Single-instance PostgreSQL with a PVC | `postgresql.enabled` |
| ingress | One host: `/` to the frontend, `/api` and `/health` to the master | `ingress.enabled` |
| agent | Monitors the cluster the chart is installed in | `agent.enabled` |

To monitor more clusters, install the separate `uptimehub-agent` chart in each of them and point it at this master.

## Install

From the published chart (each release is pushed to GitHub Container Registry):

```bash
helm install uptimehub oci://ghcr.io/stealthy-developer/charts/uptimehub --version 0.1.1 \
  -n uptimehub --create-namespace \
  --set ingress.enabled=true --set ingress.host=status.example.com
```

Or from a clone of the repository:

```bash
helm install uptimehub ./deploy/helm/uptimehub -n uptimehub --create-namespace \
  --set ingress.enabled=true --set ingress.host=status.example.com
```

The admin password is generated on first start and printed once in the master logs (or set `master.adminPassword`). The JWT secret and the database password are generated once and kept in the release Secret across upgrades.

Then create an agent group in **Admin → Agents → Groups** and turn on the in-cluster agent:

```bash
helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
  --set agent.enabled=true --set agent.enrollmentToken=<token>
```

## Common settings

| Value | Default | Notes |
|-------|---------|-------|
| `imageTag` | `""` (the chart's appVersion) | Tag for all three images, such as `0.1.1`; `latest` follows `main` |
| `master.existingSecret` | `""` | Secret with `JWT_SECRET` and optionally `ADMIN_PASSWORD` |
| `master.env` | `production` | `development` relaxes the JWT secret check |
| `postgresql.enabled` | `true` | Set `false` and fill `externalDatabase.*` for a managed database |
| `externalDatabase.existingSecret` | `""` | Secret with `DB_PASSWORD` |
| `agent.watchNamespace` | `""` | Empty watches all namespaces |

See `values.yaml` for everything else, including resources, probes and security contexts.

## Notes

- Keep `master.replicaCount` at 1 for now: the aggregation and retention workers are not leader-elected yet.
- The bundled PostgreSQL is a single pod without backups. For production data use a managed database or an operator such as CloudNativePG.
- Browsers only talk to one host: the frontend forwards `/api` to the master (and the Ingress sends `/api` straight to the master), so no CORS setup is needed.
