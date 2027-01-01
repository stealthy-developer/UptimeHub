# Architecture

UptimeHub has two parts, and small setups only need the first:

| Part | Runs where | Tech | Job |
|------|-----------|------|-----|
| **Master** | Once, anywhere the agents can reach | Go, Gin, GORM, PostgreSQL or SQLite; pages in Next.js, Tailwind, React Query | Serves the status page, the admin pages and the API, checks services itself, stores results, works out each service's status, opens and resolves incidents, sends alerts |
| **Agent** (optional) | Inside each Kubernetes cluster you want to monitor | Go, client-go | Finds labelled Services and Ingresses, checks them over HTTP or TCP, reports results |

The web pages are built into plain files and embedded in the master's binary,
so no Node.js runs in production. The master's own checks use the same code as
the agent ([`checks/`](../checks)). In the admin they appear as an agent called
"Built-in", and they only check the services assigned to them.

The smallest install is the master alone. It then keeps its data in one SQLite
file instead of PostgreSQL, and can watch the Docker containers next to it.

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
        master["Master (Go)<br/>status page + admin<br/>API + built-in checks"]
        db[("PostgreSQL<br/>or one file")]
        master --> db
    end

    master -- "read only, optional" --> docker["Docker containers<br/>on its server"]
    master -- "HTTP / TCP checks" --> sites["Websites, APIs, ports<br/>the master can reach"]

    agentA -- "register, discovery,<br/>results, heartbeat (HTTPS)" --> master
    agentB -- "HTTPS" --> master
    master -- "alerts" --> channels["Email · Slack · Discord · Telegram<br/>Teams · ntfy · Webhooks"]
    prometheus["Prometheus · Grafana<br/>(optional)"] -- "/metrics" --> master
    visitors(["Your users"]) --> master
    admins(["Your team"]) --> master
```

## From a label to an alert

What happens after you label a Service, and when it stops answering:

```mermaid
sequenceDiagram
    autonumber
    participant K as Kubernetes API
    participant A as Agent
    participant M as Master
    participant DB as Database
    participant N as Alert channels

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
        M->>DB: open incident, with the reason and its outage
        M->>N: one alert per outage, with what changed before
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
    up --> degraded: slow (as many checks in a row)
```

A slow service is `degraded` with `slow_since` set. It has no incident, and its uptime stays the
same. While this server has no internet connection, its checks of public addresses say
nothing, and `up` and `degraded` become `unknown`. See [Checks](checks.md) for both.

While a service is inside a maintenance window, going down opens no incident
and sends no alert. If it is still down when the window ends, the incident is
opened then. The time inside the window counts neither as up nor as down.

Maintenance that repeats is one row that always holds the present or the next time. When a
time is over, it is copied to a row of its own (`repeat_of`), so that it stays out of the
uptime, and the first row moves on by the clock of its `time_zone`.

## Several places

A service has one agent of its own (`agent_id`) and can have [more](places.md) (`also_from`). All of them check it and
report as usual. The master then does this with each check:

1. It keeps it as the newest one of that place, in `service_places`.
2. It counts the places whose newest check is not too old and whose agent is active. The service is down for them when more than half
   failed.
3. One place speaks for the service: its own agent while that agrees with most places, otherwise the first one that does. Only
   the checks of that place go into `check_results`, and only when they say the same as most places.

Everything after that is the same as with one place: `failure_threshold`, incidents, uptime, response times and the size of the
database. A service with one place skips all of this.

A place that fails while the service is up is no outage. After 5 minutes there is one warning for all services that can't be
reached from there (`warned_at`), and one when they can be again.

## Outages

Services of one agent that go down within 10 minutes of each other are one
**outage**. Each keeps an incident of its own, with the same `outage_id`, but
people hear about it once:

- When a service goes down, the alert goes out at once, unless other services
  of that agent are `degraded`: those may be part of the same outage. Then it
  waits until they have recovered or failed, 45 seconds at most.
- Services that fail later in the same outage are told about in one more alert.
- The alert that they are back waits up to 2 minutes for the last ones.
- When nothing that an agent checks works any more, the alert says so, because
  the agent's own network is then the first place to look.

What still has to be told is stored with the incident (`alerted_at`,
`recovery_alerted_at`), so an alert that is due isn't lost when the master
restarts. [Webhooks](webhooks.md) get one message for every incident, because programs read
them; `outage_id` tells which belong together.

Somebody can say that they are on it. `taken_by` and `taken_at` are then set on every open incident of the outage, and
services that fail later in it get them too. Visitors never see that. With `REMIND_AFTER`, the master looks every 30 seconds for
outages without `taken_by`, and notes with their incidents when it reminded people and how often (`reminded_at`, `reminders`).

### What changed before an outage

Most outages follow a change. The master keeps a list of changes for each
service, and alerts and incidents name those from 30 minutes before the outage
until 2 minutes after it began:

| Change | Known from |
|--------|------------|
| New version, new build, restart | The Docker server at `DOCKER_HOST`: the image, its ID and the start time of the containers with the name in the service's address |
| New version, new settings, restart | An agent with `WATCH_CHANGES=true` (Helm: `agent.watchChanges`): the pod template of the Deployment, StatefulSet or DaemonSet that a Service selects, or that an Ingress leads to |
| New TLS certificate | The checks of https addresses |
| Another address | The admin |

Containers are compared every minute, and once more right before an alert goes
out. In Kubernetes the agent looks at every config sync. It needs permission to
list workloads for that, so it is off by default. Their settings may hold
passwords, so only the names of images, the time of a `kubectl rollout restart`
and a hash of the rest are sent to the master.

A service that keeps restarting is one entry with a count.

## Scheduled jobs

A [scheduled job](scheduled-jobs.md) is a service of the type `heartbeat`. Nobody checks it: it
calls `/ping/<key>` itself, and the call is stored with the service (`last_ping_at`,
`last_ping_problem`). Once a minute the master turns that into the result of a check: fine, failed,
or late when the last call is older than the interval and the grace together. From there
on it is a service like the others, with a failure threshold of 1, because waiting was
the grace. A failure, and the first good call after one, count at once.

Nobody is late in the first 2 minutes after a start, so that jobs can make up for calls
that the master missed. The key is left out of the logs.

## News for visitors

With a mail server, incident updates and maintenance that nobody has been told about
(`mailed_at` is empty) become one email every few minutes, and that email goes to each confirmed
subscriber. Both are stored first, so a restart loses nothing and repeats
nothing but the one email that was under way. What goes in it follows the status page:
public services only, without the cause. The status page and its feed say what kind of trouble it is, such as "Shop is
responding with an error", and not more. See
[News by email](visitor-emails.md#what-visitors-get) for the limits.

## Setup from a file

The master reads [`CONFIG_FILE`](config-file.md) every 10 seconds, checks all of it, and then makes the
database match it in one transaction. Services from the file have the source `file` and are
recognized by their `id` or name, and everything else works with them as with those that
somebody added in the admin.

## Signing in

`POST /api/admin/login` checks the password, and single sign-on asks the
provider. Either way the browser gets a signed session for 24 hours in a cookie
that scripts can't read and that only UptimeHub's own pages can use:

- Everything that changes something also needs the header `X-UptimeHub-Page`. A page of
  another site can make a browser send the cookie, but not that header.
- Every user has a number that is part of their sessions. Changing the password or the
  role, or signing out everywhere, raises it, and older sessions end at once.
- Another cookie remembers for 180 days that somebody has signed in with this browser.
  Its wrong passwords are counted by themselves, so that a stranger who keeps
  guessing can't lock the owner out.

Scripts send an API key instead, or a token from the same login, in the
`Authorization` header, and need none of this.

## Data

| Table | Holds | Kept for |
|-------|-------|---------|
| `check_results` | Every check: up or down, status code, response time, error | `RAW_CHECK_DAYS` (7 full days) |
| `check_summaries` | Older checks, added up in steps of 15 minutes: how many, how many failed, response times | `CHECK_RETENTION_DAYS` (90) |
| `uptime_aggregations` | Hourly and daily uptime % (share of the checked time a service was up) and average response time | Forever |
| `incidents`, `incident_updates` | Automatic and manual incidents with their timeline, and why the check failed (admins only) | Forever |
| `domains` | When the domain names of services run out | As long as a service uses them |
| `service_places` | The newest check from each place, for services with several | As long as the place checks it |
| `changes` | New versions, restarts, certificates and addresses of services | `CHECK_RETENTION_DAYS` (90) |
| `alert_logs` | Which alert went to which channel, and whether it arrived | `CHECK_RETENTION_DAYS` (90) |
| `services`, `agents`, `agent_groups` | What is monitored, and by whom | Until deleted |
| `subscribers` | Email addresses of visitors who asked for news | Until they stop it; 2 days without a confirmation |
| `visitor_mails` | The emails to them, without addresses | 30 days |
| `maintenance_windows`, `notification_channels`, `admin_users`, `api_keys`, `sites` | Admin data | Until deleted |
| `settings` | What the server keeps for itself, such as the key that signs sessions | Forever |

A service checked every 30 seconds takes about 5 MB this way, instead of 50 to
70 MB when every check is kept for 90 days.

Prometheus can read the current figures from `/metrics`; the database stays the
only store. [Prometheus and Grafana](prometheus-grafana.md) explains how to
connect them, and why it is this way round.

The schema is managed by numbered SQL migrations in
[`master/internal/database/migrations`](../master/internal/database/migrations),
applied in order at startup.

### PostgreSQL or a file

Everything works with both, and the same tests run on both.

| | SQLite file | PostgreSQL |
|---|---|---|
| Good for | One server, up to a few hundred services | Larger installs, or a database you already look after |
| Runs | Nothing next to UptimeHub | A database server |
| Backup | `/server backup -`, while it runs | `pg_dump`, or what you already use |

The container image takes the file unless a `DB_*` setting is there.
`/server copy-to-postgres` [moves an install](operations.md#move-from-the-file-to-postgresql) from
the file to PostgreSQL.

## Kubernetes annotations

A Service, Ingress or Gateway API HTTPRoute with the label
`monitoring.enabled=true` is found by the agent. These annotations go next to it:

| Annotation | Meaning |
|------------|---------|
| `monitoring.path` | Path to check; `/health` otherwise |
| `monitoring.port` | Port of a Service; its first one otherwise |
| `monitoring.type` | `http`, or `tcp` to only open a connection (Services) |
| `monitoring.scheme` | `http` for an HTTPRoute whose Gateway has no TLS |
| `monitoring.name`, `monitoring.group` | What to call it and where to list it; `namespace/name` and the namespace otherwise |
| `monitoring.interval` | Time between checks, such as `60`, `90s` or `5m` |
| `monitoring.public` | `true` shows it on the status page. Only counts with `agent.allowPublic` (`ALLOW_PUBLIC`), because otherwise everyone who may annotate a Service could publish something there |

An annotation counts when it is new or changes. What you change in the admin in
between stays. A service that its annotation put on the status page leaves it
again when the annotation goes.

Hostnames with a `*` are skipped. A cluster without the Gateway API works as
before.

## API keys

A key starts with `uhk_` and is stored as a hash. It has a role of its own but
never does more than the person who made it, and is deleted with them. Keys can't
touch users, passwords or other keys, so a leaked one can't be turned into
lasting access.

## Docker containers

With `DOCKER_HOST` set, the master lists the containers of that Docker server
every 15 seconds. It only reads.

- A container with the label `uptimehub.enable=true` becomes a service by
  itself. It is removed 10 minutes after the container is gone, so an update
  doesn't lose its history.
- Running containers that no service checks are listed in the admin under
  **Services**. `uptimehub.enable=false` hides one.
- By default a container is up while it runs and its health check, if it has
  one, passes. With `uptimehub.port` or `uptimehub.url` it is checked over the
  network instead, like any other address.

| Label | Meaning |
|-------|---------|
| `uptimehub.enable` | `true` watches the container, `false` hides it from the list |
| `uptimehub.name`, `uptimehub.group` | What to call it; the Compose service and project otherwise |
| `uptimehub.port`, `uptimehub.path` | Check `http://<container>:<port><path>`. UptimeHub must be on the same Docker network |
| `uptimehub.type` | `tcp` only opens a connection to that port |
| `uptimehub.url` | Check this address instead |
| `uptimehub.public` | `true` shows it on the status page |
| `uptimehub.interval` | Seconds between checks |

Name, group, public and interval are only read when the service is added, so
changes in the admin stay.

## The copy of the status page

With `STATUS_COPY_TO` the master writes the public status page to a bucket or a
folder every minute ([how to set it up](status-page-copy.md)). It is one page with
everything in it, made by a Go template and not by the web pages above, because
those ask the API for everything they show. It is filled by the same functions as
the public API, so it can't know more.

The master only ever replaces it with a complete new one. When the database doesn't
answer, the old copy stays. The page compares the time it was made with the time
now, and calls itself out of date after 5 minutes. It trusts the clock of the
storage service more than that of the device it is read on.

## Where to look in the code

| Area | Path |
|------|------|
| API routes | [`master/cmd/server/main.go`](../master/cmd/server/main.go) |
| Status, incidents | [`master/internal/services/monitor.go`](../master/internal/services/monitor.go) |
| Outages and their alerts | [`master/internal/services/outage.go`](../master/internal/services/outage.go) |
| Changes, certificates | [`changes.go`](../master/internal/services/changes.go), [`certificates.go`](../master/internal/services/certificates.go) |
| Single sign-on | [`master/internal/sso`](../master/internal/sso), [`master/internal/handlers/sso.go`](../master/internal/handlers/sso.go) |
| Offline agents | [`master/internal/services/agent_health.go`](../master/internal/services/agent_health.go) |
| Uptime history | [`master/internal/services/aggregator.go`](../master/internal/services/aggregator.go) |
| Alerts | [`master/internal/notifier`](../master/internal/notifier) |
| Kubernetes discovery | [`agent/internal/discovery`](../agent/internal/discovery) |
| Checks and scheduling | [`checks/checker`](../checks/checker), [`checks/scheduler`](../checks/scheduler) |
| Docker containers | [`master/internal/services/docker.go`](../master/internal/services/docker.go), [`master/internal/docker`](../master/internal/docker) |
| From the file to PostgreSQL | [`master/internal/database/copy.go`](../master/internal/database/copy.go) |
| SQL for both databases | [`master/internal/database/dialect`](../master/internal/database/dialect) |
| Scheduled jobs | [`master/internal/services/jobs.go`](../master/internal/services/jobs.go), [`master/internal/handlers/ping.go`](../master/internal/handlers/ping.go) |
| News by email for visitors | [`master/internal/visitors`](../master/internal/visitors), [`master/internal/mail`](../master/internal/mail) |
| Setup from a file | [`master/internal/setup`](../master/internal/setup) |
| Lost internet connection | [`checks/internet`](../checks/internet), [`connection.go`](../master/internal/services/connection.go) |
| Slow services, repeating maintenance | [`slow.go`](../master/internal/services/slow.go), [`repeat.go`](../master/internal/services/repeat.go) |
| Domain names | [`domains`](../master/internal/domains), [`domains.go`](../master/internal/services/domains.go) |
| Several places | [`places.go`](../master/internal/services/places.go), [`place_warnings.go`](../master/internal/services/place_warnings.go) |
| Pings | [`checks/checker/ping.go`](../checks/checker/ping.go) |
| Who is on it, and reminders | [`taken.go`](../master/internal/services/taken.go), [`reminders.go`](../master/internal/services/reminders.go) |
| What a channel hears about | [`models.go`](../master/internal/models/models.go) (`Hears`), [`notifier.go`](../master/internal/notifier/notifier.go), [`scope.ts`](../frontend/src/lib/scope.ts) |
| Languages of the status page | [`languages.ts`](../frontend/src/lib/languages.ts), [`translations.ts`](../frontend/src/lib/translations.ts) |
| Languages of the emails and the copy | [`master/internal/languages`](../master/internal/languages) |
| Built-in checks | [`master/internal/services/builtin.go`](../master/internal/services/builtin.go) |
| Summing up old checks | [`master/internal/services/summary.go`](../master/internal/services/summary.go) |
| Serving the web pages | [`master/internal/web`](../master/internal/web) |
| Copy of the status page | [`master/internal/statuscopy`](../master/internal/statuscopy), [`master/internal/handlers/status_copy.go`](../master/internal/handlers/status_copy.go) |
| Status page | [`frontend/src/app/page.tsx`](../frontend/src/app/page.tsx) |
| API reference | [`docs/openapi.yaml`](openapi.yaml) |
