<div align="center">

<img src="docs/images/logo.svg" alt="UptimeHub logo" width="96" height="96">

# UptimeHub

**Lightweight uptime monitoring with a public status page, for one server or many Kubernetes clusters.**
Enter an address, or label a Service in Kubernetes. UptimeHub checks it, shows it on your status page and tells you why when it goes down.

[![CI](https://github.com/stealthy-developer/UptimeHub/actions/workflows/ci.yml/badge.svg)](https://github.com/stealthy-developer/UptimeHub/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-16-000000?logo=next.js)
![Kubernetes](https://img.shields.io/badge/Kubernetes-ready-326CE5?logo=kubernetes&logoColor=white)

[Quick start](#quick-start) · [Screenshots](#screenshots) · [How it works](#how-it-works) · [Configuration](#configuration) · [Roadmap](#roadmap) · [Contributing](#contributing)

<img src="docs/images/status-page.png" alt="UptimeHub public status page showing service groups, 90-day uptime bars and an open incident" width="900">

<sub>The status page running on the built-in demo data (<code>make demo</code>).</sub>

</div>

## Why UptimeHub?

It starts small: one container watches your websites, APIs and ports, and tells
you which of your Docker containers nobody is watching. And it grows into
Kubernetes, where most uptime tools stop: they sit outside, need every URL by
hand and can't reach anything that isn't public. UptimeHub runs a small agent
**inside** each cluster instead:

- **No per-endpoint config.** Add the label `monitoring.enabled: "true"` to a
  Service or Ingress and it is monitored within a minute. Remove it and it's gone.
- **Sees internal services.** Internal APIs (over HTTP), databases and queues (over
  TCP) are checked on the cluster network, without exposing them.
- **Many clusters, one status page.** Every cluster's agent reports to one master,
  so your users see one page and your team gets one set of alerts.
- **Light.** The status page, the admin, the API and the checks are one small Go
  program. With 100 services it uses about 12 MB of memory with its data in a
  file ([measured](scripts/check-footprint.sh) on every change). Old results are
  summed up, so 90 days of a service take about 5 MB.
- **Self-hosted and open source.** Your data stays with you, in one file or in
  your PostgreSQL. MIT licensed.

How it compares with two popular open-source tools:

| | UptimeHub | [Uptime Kuma](https://github.com/louislam/uptime-kuma) | [Gatus](https://github.com/TwiN/gatus) |
|---|---|---|---|
| Add a monitor | Web UI, one click for a Docker container, a label on a container, Service, Ingress or HTTPRoute, or a YAML file | Web UI, per URL | YAML, per endpoint ([gatus-sidecar](https://github.com/home-operations/gatus-sidecar), a separate project, can generate it from a cluster) |
| Checks internal cluster services | Yes, from inside each cluster | Only if it can reach them | Only if it can reach them |
| Lists running containers nobody watches | Yes | No | No |
| Many clusters, one status page | Yes, one agent per cluster | No | [Experimental](https://github.com/TwiN/gatus#remote-instances-experimental), one Gatus per cluster |
| Public status page and incidents | Yes | Yes | Yes |
| Check types | HTTP, TCP, ping, DNS, Docker containers, scheduled jobs | Many | Many |
| Checks from several places | Yes, on your own servers, and down when most of them agree | One monitor per place, through [Globalping](https://blog.globalping.io/global-monitoring-uptime-kuma-and-globalping/) | One Gatus per place, [experimental](https://github.com/TwiN/gatus#remote-instances-experimental) |
| Alert channels | 7: email, Slack, Discord, Telegram, Teams, ntfy, webhooks | Many | Many |

If you need many check types today, Uptime Kuma and Gatus are great choices.
UptimeHub is at its best when your services run in containers and monitoring
should follow what you deploy.

## Features

- **Public status page:** live status per service, 90-day uptime bars, open and past incidents, scheduled maintenance, with your own name, logo and color
- **A copy that stays up when your server is down:** the status page in cloud storage or a folder, renewed every minute, that says how old it is ([how](docs/status-page-copy.md))
- **News by email for visitors:** people leave their address on the status page and hear about incidents and maintenance; confirmed by them, stopped with one click ([how](docs/visitor-emails.md))
- **Response times for visitors,** if you like: how fast each service answered in the last 24 hours
- **In the visitor's language,** also the emails and the copy: Arabic, Chinese, English, French, German, Japanese, Portuguese, Spanish or Urdu ([how](docs/languages.md))
- **Badges and a feed:** show the status in a README, and let people follow incidents in a feed reader
- **Built-in checks:** the server checks websites, APIs and TCP ports itself, no agent needed
- **Scheduled jobs:** an alert when a backup or another cron job fails, or doesn't run at all ([how](docs/scheduled-jobs.md))
- **Setup from a file:** keep services, alerts and the look of the status page in Git, as one YAML file, and check it in a pull request ([how](docs/config-file.md))
- **Docker:** watches containers on its server by label, and lists the running ones that nobody is watching
- **Kubernetes auto-discovery:** Services (checked over cluster DNS), Ingresses and Gateway API HTTPRoutes (checked on their hostnames) with a label; annotations set the name, group and interval
- **Multi-cluster:** one master, any number of agents enrolled with group tokens
- **Automatic incidents:** opened after a set number of failed checks in a row, resolved on recovery
- **One alert per outage:** services that fail together are one message, not twenty, and one more when they are back
- **What changed just before:** the alert names the new version, restart or certificate that came minutes earlier, for Docker containers and, [when you turn it on](docs/architecture.md#what-changed-before-an-outage), in Kubernetes
- **Certificate warnings** 14, 7, 3 and 1 days before a TLS certificate runs out
- **Fire drill:** play an outage and see which alerts arrive, and how fast
- **The reason it's down:** "Connection refused", "HTTP 503" or "TLS certificate expired" in the alert and the incident, with the full error, recent failures and response times on each service's page
- **Alerts:** email, Slack, Discord, Telegram, Microsoft Teams, ntfy (push on your phone) and [webhooks](docs/webhooks.md), with a test button for each channel. A channel can hear about [some services only](docs/operations.md#a-channel-for-each-team), for teams that share one UptimeHub
- **Prometheus and Grafana:** metrics for every service and each place that checks it, a ready-made dashboard and alert rules, so Alertmanager can reach PagerDuty, Opsgenie and the rest ([how](docs/prometheus-grafana.md))
- **Dead agent detection:** an agent that stops reporting is marked offline, its services show "unknown", and you get an alert
- **Maintenance windows:** no incidents, alerts or downtime while planned work is going on, once or every day, week or month
- **Broken pages that answer "200 OK":** a check can look for a text on the page, accept only some status codes and send headers such as a login ([how](docs/checks.md#what-a-good-answer-looks-like))
- **No false alarms when your own internet is down:** services out there are "unknown" then, not "down", and you get one message about it ([how](docs/checks.md#when-your-own-internet-is-down))
- **Slow warnings:** you hear about a service that answers, but takes too long, without calling it downtime
- **Domain warnings:** 30 days, 7 days and 1 day before a domain name runs out ([how](docs/checks.md#domain-names))
- **DNS checks:** an alert when a record is gone or says something else ([how](docs/checks.md#dns-records))
- **Checks from several places:** down only when more than half of them can't reach it, and a warning that names the one that can't ([how](docs/places.md))
- **"I'm on it":** one click tells the team who looks after an outage, and [a reminder](docs/operations.md#who-looks-after-an-outage), if you like, when nobody does
- **Pings** for what has neither a page nor an open port ([how](docs/checks.md#pings))
- **HTTP and TCP checks** with per-service interval, timeout, retries and failure threshold
- **Many services at once:** pick them in the list, and change their group, interval or agent in one go ([how](docs/checks.md#several-services-at-once))
- **Admin dashboard** that works on a phone, with users and two roles (admin, viewer)
- **Safe to open to the internet:** sessions that scripts can't read, limits on guessing passwords that can't lock you out, and pages that run only their own scripts ([checklist](docs/operations.md#before-you-open-it-to-the-internet))
- **Single sign-on** with a company login: Keycloak, Authentik, Okta, Entra ID, Google or any other OpenID Connect provider ([how](docs/single-sign-on.md))
- **API keys** for scripts and pipelines, read-only or not, with an end date
- **Stable:** settings, API and webhooks that [keep working in every 1.x version](docs/stability.md), and one command that [moves the data from the file to PostgreSQL](docs/operations.md#move-from-the-file-to-postgresql)
- **Ready to operate:** Helm charts, health probes, JSON logs, versioned database migrations, an [OpenAPI spec](docs/openapi.yaml)

<img src="docs/images/admin-outage.png" alt="Two services that failed together, with the new version that was started 4 minutes before" width="800">

Give the status page your own name, logo and color:

<img src="docs/images/status-page-branded.png" alt="The status page with the name, logo and color of a made-up shop" width="800">

Visitors read it in [their language](docs/languages.md):

<img src="docs/images/status-page-de.png" alt="The same status page in German" width="800">

And keep a copy of it somewhere else, which people can still read when your server
is down ([how](docs/status-page-copy.md)):

<img src="docs/images/status-copy-old.png" alt="The copy 20 minutes after the server went down. It says that it is out of date, and since when" width="800">

## Quick start

### Try it in one command (no cluster needed)

You need Docker with Compose.

```bash
git clone https://github.com/stealthy-developer/UptimeHub.git
cd UptimeHub
make demo          # or: docker compose --profile demo up --build -d
```

Then open:

- **Status page:** http://localhost:8080
- **Admin:** http://localhost:8080/admin/login, signing in as `admin@uptimehub.local` / `admin123`

`make demo` fills the database with made-up sample data (two clusters, a dozen
services, 90 days of history, an open incident) and keeps it live. Run
`make demo-reset` to start the sample data over, and
`docker compose --profile demo down -v` to remove everything.

### Run it on one server

You need Docker, nothing else:

```bash
docker run -d --name uptimehub --restart unless-stopped \
  -p 8080:8080 -v uptimehub:/data \
  ghcr.io/stealthy-developer/uptimehub-master:latest
docker logs uptimehub 2>&1 | grep -i "admin password"
```

Open http://localhost:8080/admin/login, sign in as `admin@uptimehub.local` with
the password from the last command, and add an address under **Services**. It is
checked within seconds.

All data is in one file in the volume `uptimehub`. To back it up while UptimeHub
runs:

```bash
docker exec uptimehub /server backup - > uptimehub-backup.db
```

Keep that file private: it also holds the tokens of your alert channels. How to
restore it, upgrade, get back in without a password and run UptimeHub behind a
proxy is in [docs/operations.md](docs/operations.md).

<img src="docs/images/admin-add-service.png" alt="Form to add a service: type, name, address, and who checks it" width="800">

**On a server on the internet,** give it HTTPS before you sign in. With a name that leads to the
server and the ports 80 and 443 open, this starts UptimeHub together with
[Caddy](https://caddyserver.com), which gets the certificate by itself:

```bash
curl -fsSLO https://raw.githubusercontent.com/stealthy-developer/UptimeHub/main/deploy/docker/compose.https.yaml
echo "DOMAIN=status.example.com" > .env
docker compose -f compose.https.yaml up -d
docker compose -f compose.https.yaml logs uptimehub | grep -i "admin password"
```

Then open `https://status.example.com/admin/login`. Other settings, such as `CONFIG_FILE`, go into `.env` as well.

### Watch the server's containers

To let UptimeHub see your Docker containers, start it with this Compose file
instead. It adds a small [proxy](https://github.com/Tecnativa/docker-socket-proxy)
that lets UptimeHub read the list of containers and nothing more:

```bash
curl -fsSLO https://raw.githubusercontent.com/stealthy-developer/UptimeHub/main/deploy/docker/compose.containers.yaml
docker compose -f compose.containers.yaml up -d
docker compose -f compose.containers.yaml logs uptimehub | grep -i "admin password"
```

The **Services** page then lists the running containers that nobody is watching:

<img src="docs/images/admin-containers.png" alt="List of running containers that nobody is watching, each with a Watch button" width="800">

A container can also ask for it with a label, and is then watched wherever you
start it:

```yaml
services:
  shop:
    image: my-shop
    labels:
      uptimehub.enable: "true"
```

It counts as up while it runs and its health check passes. More labels, for a
page to check, a name or the status page, are in
[docs/architecture.md](docs/architecture.md#docker-containers).

Prefer PostgreSQL? [`deploy/docker/compose.yaml`](deploy/docker/compose.yaml)
runs UptimeHub with a database server. You can also start with the file and
[move later](docs/operations.md#move-from-the-file-to-postgresql).

### Check it from another place

A small container on a server somewhere else makes sure that an outage is one, and not only trouble at one provider. Create a
group under **Admin → Agents → Groups**, and the page shows the command to run there. [How it works](docs/places.md).

<img src="docs/images/admin-places.png" alt="A service that works from one place and can't be reached from another" width="800">

### Watch a backup

Add a **Scheduled job** under **Services**, and let the job call its address when it is
done. If that call doesn't come in time, or brings an exit code other than 0, you get
an alert:

```crontab
0 3 * * * /path/to/backup.sh; curl -fsS -m 10 --retry 5 -o /dev/null https://status.example.com/ping/KEY/$?
```

Examples for Kubernetes, systemd, GitHub Actions and Windows are in
[docs/scheduled-jobs.md](docs/scheduled-jobs.md).

### Run it in your cluster

1. Install UptimeHub and PostgreSQL with Helm. For a small install, add
   `--set sqlite.enabled=true` to leave PostgreSQL out:

   ```bash
   helm install uptimehub ./deploy/helm/uptimehub -n uptimehub --create-namespace \
     --set ingress.enabled=true --set ingress.host=status.example.com
   ```

   The admin password is printed once in the master's logs:
   `kubectl logs -n uptimehub deploy/uptimehub-master | grep -i password`

   You can add addresses to check by hand from here on. The next steps let
   UptimeHub find the services in your clusters by itself.

2. In **Admin → Agents → Groups**, create a group and copy its enrollment token.

3. Turn on the agent for this cluster:

   ```bash
   helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
     --set agent.enabled=true --set agent.enrollmentToken=<token>
   ```

   For other clusters, install just the agent and point it at your master. Give
   each cluster's agent a name you'll recognize:

   ```bash
   helm install uptimehub-agent ./deploy/helm/uptimehub-agent -n monitoring --create-namespace \
     --set agent.name=prod-us-east \
     --set master.url=https://status.example.com \
     --set master.enrollmentToken=<token>
   ```

4. Label what you want to monitor:

   ```yaml
   apiVersion: v1
   kind: Service
   metadata:
     name: checkout
     labels:
       monitoring.enabled: "true"
     annotations:
       monitoring.path: "/healthz"   # default: /health
       monitoring.port: "8080"       # default: the first service port
       monitoring.type: "http"       # or "tcp", which only opens a connection
       monitoring.name: "Checkout"   # default: namespace/name
       monitoring.group: "Shop"      # default: the namespace
       monitoring.interval: "60s"    # default: 30 seconds
   ```

   Or from the command line:

   ```bash
   kubectl label service checkout monitoring.enabled=true
   ```

   Services on the default port of a common database, cache or queue
   (PostgreSQL, MySQL, Redis, MongoDB, RabbitMQ, Kafka and others) get a TCP check
   without the annotation.

   Ingresses and Gateway API HTTPRoutes take the same label, and are checked at
   their hostnames. All annotations are listed in
   [docs/architecture.md](docs/architecture.md#kubernetes-annotations).

   The service shows up in **Admin → Services** within a minute. Discovered
   services start private; click the eye icon to show one on the status page.

### Connect Prometheus and Grafana

If you run [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack),
three settings give you metrics, alert rules and this dashboard:

```bash
helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
  --set metrics.serviceMonitor.enabled=true --set metrics.serviceMonitor.labels.release=kube-prometheus-stack \
  --set metrics.prometheusRule.enabled=true --set metrics.prometheusRule.labels.release=kube-prometheus-stack \
  --set metrics.grafanaDashboard.enabled=true --set-string metrics.grafanaDashboard.labels.grafana_dashboard=1
```

<img src="docs/images/grafana-dashboard.png" alt="UptimeHub dashboard in Grafana: services by status, uptime, response times and agents">

Without Kubernetes, `make demo-grafana` shows it on the demo data. Details, the
list of metrics and who can read them: [docs/prometheus-grafana.md](docs/prometheus-grafana.md).

See the [full-stack chart README](deploy/helm/uptimehub/README.md) for external
databases, existing secrets and other options.

## Screenshots

| Admin dashboard | Services |
|---|---|
| <img src="docs/images/admin-dashboard.png" alt="Admin dashboard with service, agent and incident counts"> | <img src="docs/images/admin-services.png" alt="Services list with discovered and manual services, public and private"> |
| **Agents** | **Incidents** |
| <img src="docs/images/admin-agents.png" alt="Agents in two production clusters and one offline staging agent"> | <img src="docs/images/admin-incidents.png" alt="Incident list with an open incident and resolved ones"> |

| **One service: why it failed, and how fast it answers** | |
| <img src="docs/images/admin-service.png" alt="Page of one service with the reason of the last failure, uptime, response time chart, failed checks and incidents"> | |

On a phone:

<img src="docs/images/admin-phone.png" alt="Status page, dashboard, services and incidents on a phone" width="900">

More: [several services at once](docs/images/admin-bulk.png), [a scheduled job](docs/images/admin-job.png), [signing up for news](docs/images/subscribe.png), [alert channels and the fire drill](docs/images/admin-alerts.png), [what a channel hears about](docs/images/admin-scope.png), [API keys](docs/images/admin-api-keys.png), [the look of the status page](docs/images/admin-status-page.png), [the whole status page](docs/images/status-page-full.png).
All screenshots are taken from the real app running on the demo data, by the
[Screenshots workflow](.github/workflows/screenshots.yml).

## How it works

```mermaid
flowchart LR
    subgraph c1["Your clusters"]
        svc["Labelled Services<br/>and Ingresses"]
        agent["Agent"]
        agent -- "discover + check" --> svc
    end
    agent -- "results and heartbeats<br/>(outgoing HTTPS only)" --> master["Master<br/>status page + admin + API"]
    master -- "built-in checks" --> sites["Websites, APIs, ports,<br/>Docker containers"]
    master --> db[("One file<br/>or PostgreSQL")]
    master -- "alerts" --> alerts["Email · Slack · Discord · Telegram<br/>Teams · ntfy · Webhooks"]
    prom["Prometheus · Grafana<br/>(optional)"] -- "/metrics" --> master
    jobs["Scheduled jobs"] -- "I'm done" --> master
    users(["Your users"]) --> master
```

1. The **agent** watches the Kubernetes API for labelled Services and Ingresses and
   reports them to the master.
2. It checks each one on its own interval (HTTP status, or a TCP connect) and sends
   the results in batches.
3. The **master** stores results, works out each service's status, opens and
   resolves incidents and sends alerts. It also builds hourly and daily uptime history.
   It can check services itself too, so a small setup needs no agent.
4. The master also serves the **web pages**: the public status page and the admin.

Agents only make outgoing calls, so clusters need no inbound access. More
detail, with a sequence diagram and the status rules, is in
[docs/architecture.md](docs/architecture.md).

| Component | Tech | Code |
|-----------|------|------|
| Master | Go, Gin, GORM, SQLite or PostgreSQL | [`master/`](master) |
| Agent | Go, client-go | [`agent/`](agent) |
| Checks, used by both | Go | [`checks/`](checks) |
| Web pages, built into the master | Next.js, Tailwind CSS, React Query | [`frontend/`](frontend) |
| Helm charts | Full stack, and agent only | [`deploy/helm/`](deploy/helm) |

## Configuration

The master is configured with environment variables. [.env.example](.env.example)
lists all of them; the main ones are below. Their names and meanings, like those of the API, the Helm
values and the file, [stay the same in 1.x](docs/stability.md).

| Variable | Default | Notes |
|----------|---------|-------|
| `APP_ENV` | `production` | `development` is for trying things out: weak secrets are allowed, and the first password is `admin123` |
| `DB_DRIVER` | `auto` in the image | `postgres`, `sqlite`, or `auto`: PostgreSQL when a `DB_*` setting is there, otherwise the file `/data/uptimehub.db` |
| `DOCKER_HOST` | empty | Docker server whose containers are watched, such as `tcp://docker-reader:2375` |
| `JWT_SECRET` | made and kept in the database | Signs sessions; your own needs 32+ characters (`openssl rand -hex 32`) |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` | `admin@uptimehub.local` / generated | First admin; in production a random password is printed once in the logs |
| `CHECK_RETENTION_DAYS` | `90` | Days check results are kept; uptime history is kept forever |
| `RAW_CHECK_DAYS` | `7` | Full days every single result is kept, before results are summed up in steps of 15 minutes |
| `BUILTIN_CHECKS` | `true` | Let the master check services itself |
| `AGENT_OFFLINE_AFTER` | `180` | Seconds without a heartbeat before an agent is marked offline |
| `PUBLIC_URL` | empty | Where people open UptimeHub, such as `https://status.example.com`; alerts and emails link to it |
| `TRUSTED_PROXIES` | private networks | [Proxies](docs/operations.md#behind-a-proxy) whose `X-Forwarded-For` is believed; `none` for nobody |
| `ALERT_GROUPING` | `true` | One alert for services of an agent that fail together; `false` sends one for each |
| `REMIND_AFTER` | empty | [Reminds the team](docs/operations.md#who-looks-after-an-outage) when nobody is on an outage this long after the alert, such as `30m` |
| `CERT_WARN_DAYS` | `14` | Days before a TLS certificate runs out to warn for the first time; `0` turns the warnings off |
| `DOMAIN_WARN_DAYS` | `30` | The same for [domain names](docs/checks.md#domain-names); `0` asks no registry |
| `INTERNET_CHECK` | public name servers | Who is asked [whether this server has internet](docs/checks.md#when-your-own-internet-is-down) when a check fails; `false` turns it off |
| `STATUS_COPY_TO`, `STATUS_COPY_*` | empty | [A copy of the status page](docs/status-page-copy.md) for when the server is down, such as `s3://my-status-page` |
| `SMTP_HOST`, `SMTP_*` | empty | A mail server, so that visitors can get [news by email](docs/visitor-emails.md) |
| `CONFIG_FILE` | empty | [A YAML file](docs/config-file.md) with services, alerts and the look of the status page |
| `OIDC_ISSUER`, `OIDC_*` | empty | [Single sign-on](docs/single-sign-on.md) with a company login |
| `PASSWORD_LOGIN` | `true` | `false` leaves single sign-on as the only way in |
| `METRICS_TOKEN` | empty | When set, `/metrics` needs `Authorization: Bearer <token>` |
| `METRICS_SERVICES` | on with `METRICS_TOKEN` | Adds every service by name to `/metrics`, see [docs/prometheus-grafana.md](docs/prometheus-grafana.md) |

Agent settings (master URL, enrollment token, intervals, which namespace to
watch) are Helm values: see
[deploy/helm/uptimehub-agent/values.yaml](deploy/helm/uptimehub-agent/values.yaml).

Scripts can do what the admin does, except for accounts and the keys themselves. Make
a key under **Admin → API keys**, for example to add a service from a pipeline:

```bash
curl https://status.example.com/api/admin/services \
  -H "Authorization: Bearer $UPTIMEHUB_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Shop", "type": "http", "url": "https://shop.example.com", "agent_id": "..."}'
```

`GET /api/admin/agents` lists the agents; the one with `built_in` is the server
itself. The whole HTTP API is described in [docs/openapi.yaml](docs/openapi.yaml).

## Roadmap

Ideas for what comes next. Comments and help are welcome, see
[Contributing](#contributing).

- [ ] The admin in more languages

## Contributing

Contributions of all sizes are welcome: bug reports, docs, tests and features.
[CONTRIBUTING.md](CONTRIBUTING.md) explains how to set up a dev environment,
run the checks and open a pull request. `make demo-seed` gives your local
database the same sample data as the screenshots.

## License

[MIT](LICENSE)
