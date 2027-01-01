# Changelog

All notable changes to UptimeHub are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).
[What stays the same in 1.x](docs/stability.md) says what you can build on.

## [Unreleased]

## [1.4.2] - 2027-01-01

### Upgrade notes

- Nothing has to be changed. If a program of yours reads the `description` of webhooks, let it read `cause` or `status`, because there are
  more sentences now.
- **Going back to 1.4.1** works.

### Fixed

- **Alerts say what is really wrong.** They said "Shop is not responding" for every failure, also when the page opened and only its text was
  missing. People then looked for a server that is down. Now that sentence is only there when nothing comes back, and otherwise it is
  one of these. The reason, such as "HTTP 503 Service Unavailable", is still below it:

  | What the check found | The alert |
  |---|---|
  | A status code from 400 on | Shop is responding with an error |
  | The expected text is missing | Shop is responding, but does not show the expected content |
  | Another status code that you don't accept, too many redirects, or an answer that breaks off | Shop is responding, but not as expected |
  | A certificate that ran out or isn't trusted | Shop has a problem with its security certificate |
  | The name isn't found, or its DNS record is gone or another one | Shop has a DNS problem |
  | The container stopped or isn't healthy | Shop is not running as it should |
  | Nobody knows more, for example because Docker didn't answer | the check of Shop failed |

  The status page, its copy and its feed say the same, the page and its copy in nine languages. They don't tell the reason, as before.
  Incidents from before the upgrade keep their words. The new translations haven't been read by anybody who grew up with the languages
  ([you can help](docs/languages.md#does-a-sentence-sound-wrong)).
- **"Shop is back up" no longer says "Shop is not responding" below it,** but that it has recovered. Webhooks keep the incident's own
  `description`.
- An answer that breaks off in the middle has the reason "The answer broke off", and not "Connection closed without an answer".

## [1.4.1] - 2027-01-01

Use this version in place of 1.4.0. The program is the same.

### Fixed

- **1.4.0 has no container images**, so its Helm charts can't start anything. A check in its build looked for the image before it was
  built, and stopped the build. The checks now take the newest release that has an image.

## [1.4.0] - 2026-12-30

### Upgrade notes

- Nothing has to be changed. The database gets one column. Outages from before the upgrade keep the length that people were told.
- **Going back to 1.3.0** works.

**Not tried yet:** `compose.https.yaml` with a certificate from Let's Encrypt for a real name. The test uses a certificate that Caddy makes
itself.

### Added

- **One server with HTTPS** ([how](README.md#run-it-on-one-server)): `deploy/docker/compose.https.yaml` starts UptimeHub together
  with Caddy, which gets the certificate by itself. Until now, the shortest way to a server on the internet had no HTTPS.
- In the API and webhooks: `failing_since` of an incident, for when the checks began to fail. `started_at` still is when the incident was
  opened.

### Changed

- **"Was down for" counts from the first failed check.** It counted from the alert, which only comes after several failed checks, so with a check every minute an
  outage of 99 seconds was told as 10. The new way holds for alerts, reminders, emails to visitors, the admin and the copy of the status
  page. What went wrong before that check can't be known, and planned maintenance doesn't count.
- **"Shop is down" can't arrive after "Shop is back up" any more.** An alert that doesn't get through is sent again after 10 seconds, a
  minute and 5 minutes. When the service was back by then, the late alert came last. Now it is left out, because the newer one says
  how long the service was down and why. Webhooks still get everything.
- The docs say how to keep port 8080 closed next to a proxy, what to check when scripts build a page in the browser, how many
  visits an interval makes, and that `text` in the file takes variables.

## [1.3.0] - 2026-12-25

### Upgrade notes

- Nothing has to be changed. The database gets a few columns. Your alert channels go on hearing about everything.
- **Emails to visitors and the copy of the status page now speak nine languages,** like the status page. Visitors who signed up before
  this version go on getting emails in English. If you chose one language for everybody under **Admin → Status page**, it now counts for the
  emails and the copy as well.
- **Going back to 1.2.0** works. Channels that only hear about some services then hear about everything again, and `only_groups` and
  `only_services` have to be taken out of [the file](docs/config-file.md) first.

**Not tried yet:** the translations, including the new ones for emails, haven't been read by anybody who grew up with the languages ([you can
help](docs/languages.md#does-a-sentence-sound-wrong)); emails in Arabic and Urdu haven't been looked at in real mail programs; and channels for
some services haven't been used with real accounts of the chat apps. If something doesn't work for you, please
[tell us](https://github.com/stealthy-developer/UptimeHub/issues).

### Added

- **Alert channels that only hear about some services** ([how](docs/operations.md#a-channel-for-each-team)), for teams that share one UptimeHub:
  pick groups, single services or both. In an outage of several services, each team reads about its own ones. The fire drill, reminders,
  warnings and "I'm on it" follow the same choice.
- **The admin says when nobody would hear about a service,** and the page of each service says where its alerts go.
- **Emails to visitors in their language** ([how](docs/languages.md)): the one that the page had when they signed up.
- **The copy of the status page in the visitor's language,** also when it is out of date and the server is gone.
- In the file and the API: `only_groups` and `only_services` of an alert channel. In the API: `language` when somebody signs up for news.

### Changed

- Emails to visitors about several things at once have shorter subjects, such as "Open incidents: 1, resolved: 1".

## [1.2.0] - 2026-12-25

### Upgrade notes

- Nothing has to be changed. The database gets a few columns.
- **The status page now speaks nine languages,** and shows visitors the first one of their browser that it knows. To keep it in English for
  everybody, choose English under **Admin → Status page**.
- **With the alert rules for Prometheus:** there is a new one, `UptimeHubPlaceFailing`, for services that are checked from several places.
- **Going back to 1.1.0** works. A language in [the file](docs/config-file.md) has to be taken out first.

**Not tried yet:** the translations haven't been read by anybody who grew up with the languages ([you can
help](docs/languages.md#does-a-sentence-sound-wrong)); and reminders with real accounts of the chat apps. If something doesn't work for you, please
[tell us](https://github.com/stealthy-developer/UptimeHub/issues).

### Added

- **The status page in the visitor's language** ([how](docs/languages.md)): Arabic, Chinese, English, French, German, Japanese, Portuguese,
  Spanish and Urdu, also for the page to sign up for news by email. Visitors can choose another one, and you can set one for everybody.
  The emails, the copy of the page and the admin stay in English.
- **A reminder when nobody is on an outage** ([how](docs/operations.md#who-looks-after-an-outage)): with `REMIND_AFTER=30m`, the team hears again when
  nobody has pressed "I'm on it" 30 minutes after the alert, three times at most. It is off unless you set it.
- **Each place in Prometheus and Grafana** ([how](docs/prometheus-grafana.md#metrics)): `uptimehub_service_place_up` and
  `uptimehub_service_place_response_time_seconds`, a panel in the dashboard, and an alert rule.
- In the file and the API: `language` of the status page. In the Helm chart: `master.remindAfter`.

### Fixed

- The browser tab keeps the name of your status page. It could go back to "UptimeHub" when the page loaded fast.

## [1.1.0] - 2026-12-25

### Upgrade notes

- Nothing has to be changed. The database gets a table and a few columns.
- Upgrade the server first. Agents of 1.0 can already check from another place; they need 1.1 for pings.
- **With Helm**, the pods of a new install ask for the setting that lets them [send pings](docs/checks.md#pings). Kubernetes counts it as
  safe. If your cluster has a policy against it, set `master.podSecurityContext.sysctls=null`. An upgrade with
  `--reuse-values` leaves the pods as they are.
- **Going back to 1.0.0** works. Delete services of the type "Ping" first, because it takes them for websites that are down. A
  service with several places is then checked by its first one only.

**Not tried yet:** places in different parts of the world, with real networks between them (the tests use containers
on one computer that get cut off from each other); pings in Kubernetes with CRI-O; and "I'm on it" with real accounts of the chat apps. If
something doesn't work for you, please [tell us](https://github.com/stealthy-developer/UptimeHub/issues).

### Added

- **Checks from several places** ([how](docs/places.md)): a service is down when more than half of the places can't reach it, and
  the incident says from where. When only some can't, there is no outage, but a warning after 5 minutes. A place is one
  small container on any server with Docker, and needs no open port. The admin shows the command for it.
- **Pings** ([how](docs/checks.md#pings)) for what has neither a page nor an open port, such as a router. UptimeHub still doesn't run as root.
- **"I'm on it"** ([how](docs/operations.md#who-looks-after-an-outage)): one click tells the team who looks after an outage.
- In the file: `ping` and `also_from`. In the API: the type `ping`, `also_from`, `places`, `failing_from`, `taken_by`, and
  `/api/admin/incidents/{id}/taken`.

## [1.0.0] - 2026-12-24

From now on, your setup, scripts and dashboards keep working with every 1.x version. This is the
[promise](docs/stability.md), and this version fixes what would have been in its way.

### Upgrade notes

With the Helm chart, the Docker Compose files from here or a data file, nothing has to be changed. Look at these if you:

- **run the server with PostgreSQL in your own way, without `APP_ENV`.** It now means `production`. Without a `JWT_SECRET`,
  everybody signs in again once, and the server refuses one that is short or an example. If it made its first user with
  `admin123` as the password and you never changed that, do it now: **Admin → Account**.
- **have a setting that makes no sense**, such as `CERT_WARN_DAYS=two weeks`. It used to be ignored in silence. Now the server or
  the agent doesn't start and says which one it is. An empty setting still means the default.
- **use the API in scripts:**
  - `PUT` for the status page, a maintenance window or an alert channel leaves alone what you leave out. Send an empty value to clear
    something.
  - Deleting a service, an agent group or an alert channel that isn't there answers 404 instead of 200.
  - An alert channel with a missing or unknown setting is a 400. Before, only its first alert showed that.
  - `/api/status/{id}/history` no longer has `service.type`, and neither has `/api/status`. It was always empty.
  - `/api/maintenance` leaves out private services, and maintenance that is only about those.

Upgrades from any version since 0.1.0 work. **Going back to 0.11.0** works too. With PostgreSQL, set `JWT_SECRET` for it.

**Not tried with real accounts yet:** alerts through Slack, Discord, Telegram, Microsoft Teams and ntfy; signing in with Okta, Entra ID
and Google; the copy of the status page at a cloud provider; emails to visitors through a mail provider. The tests
use stand-ins that follow each one's documentation. If one of them doesn't work for you, please
[tell us](https://github.com/stealthy-developer/UptimeHub/issues). For alerts, the test button of a channel shows it.

### Added

- **Move from the file to PostgreSQL** ([how](docs/operations.md#move-from-the-file-to-postgresql)) with all history, users and
  settings: `copy-to-postgres` in the container, or `sqlite.copyToPostgresql` in the Helm chart. PostgreSQL gets everything or nothing, and
  the file stays as it is.
- **[What stays the same in 1.x](docs/stability.md):** settings, Helm values, the file, the API, webhooks, labels and metrics.
- **[What a webhook gets](docs/webhooks.md)**, field by field.
- `JWT_SECRET` is optional with PostgreSQL too. Without one, UptimeHub makes a secret and keeps it in the database.
- Settings in seconds also take a time, such as `5m`.

### Changed

- `APP_ENV` is `production` unless it says `development`, with PostgreSQL as with a file.
- The agent no longer reads `DEFAULT_RETRIES` and `FAILURE_THRESHOLD`, which did nothing. Each service has its own.

### Fixed

- A database password with a space or a quote in it works.
- `/api/status/{id}/history` answers with an error when the database fails, and not with an empty history.

## [0.11.0] - 2026-12-24

### Upgrade notes

- Nothing has to be changed. The database gets a table and two columns.
- **New:** once a day, UptimeHub asks the registries of your services' domain names when they run out
  ([what they see](docs/checks.md#domain-names)). `DOMAIN_WARN_DAYS=0` turns this off.
- Upgrade agents before they check DNS records. Older ones leave those services "unknown".
- **Going back to 0.10.0** works. Delete services of the type "DNS record" first, because it takes
  them for websites that are down.

### Added

- **Domain warnings** ([how](docs/checks.md#domain-names)): an alert 30 days, 7 days and 1 day before a domain name runs out.
- **DNS checks** ([how](docs/checks.md#dns-records)): an alert when an A, AAAA, CNAME, MX, NS or TXT record is gone, or says
  something else than it should.
- **Response times on the status page**, for the last 24 hours. Off until you turn it on under
  **Admin → Status page**.
- **Change many services at once:** pick them in the list to set their group, interval, agent and
  more, or to delete them. `POST /api/admin/services/bulk` does it for scripts.
- `dns`, `record` and `status_page.response_times` in the [file](docs/config-file.md), `DOMAIN_WARN_DAYS`, and
  `master.domainWarnDays` in the Helm chart.

### Fixed

- The average response time of an hour leaves out failed checks, which only took until they gave up.

## [0.10.0] - 2026-12-24

Alerts you can trust: fewer false alarms, and no more sites that are broken but look fine.

### Upgrade notes

- Nothing has to be changed. The database gets a few columns.
- **New:** when a check of a public address fails, UptimeHub opens a connection to a public name
  server (Cloudflare, Google, Quad9) to see whether its own server has internet at all. It sends
  nothing. `INTERNET_CHECK=false` turns this off, and your own addresses can take their place.
- Upgrade agents before you use a text, status codes or headers for services that they check.
  Agents before 0.10 ignore them.
- **Going back to 0.9.0** works. It doesn't know the new settings, so a service that only counts
  as up with other status codes or with headers may show as down, and maintenance no longer
  comes back.

### Added

- **What a good answer looks like** ([how](docs/checks.md#what-a-good-answer-looks-like)): a text that the page must have, the
  status codes that count as up, and headers to send, such as a login. The values of headers are never
  shown again, and are not sent to another server that a redirect leads to.
- **Lost internet** ([how](docs/checks.md#when-your-own-internet-is-down)): when UptimeHub's own server has no internet, services out there are
  "unknown" and not "down". That time doesn't count, and there is one message instead of an alert
  for everything. Services in the same network are watched as usual.
- **Slow warnings** ([how](docs/checks.md#slow-services)): set from when on a service is slow, and get a warning after 5 slow minutes, and
  another message when it is fast again. It doesn't count as downtime.
- **Maintenance that repeats** every day, week or month, for backups and updates that run by themselves. It
  keeps its time when daylight saving time begins or ends.
- The settings `text`, `status_codes`, `headers` and `slow` in the [file](docs/config-file.md).
- `INTERNET_CHECK`, and `master.internetCheck` in the Helm chart.

### Changed

- The web pages are built with Next.js 16. They look the same and work in the same browsers as
  before. Next.js 15 gets no security fixes after January 2027.

## [0.9.0] - 2026-12-23

Backups that didn't run, visitors who want to know, and a setup that lives in Git.

### Upgrade notes

- Nothing has to be changed. News by email and the file are off until you set them up.
- The database gets two tables and a few columns. Incidents and maintenance from before
  the upgrade are never sent to visitors.
- **Going back to 0.8.0** works. Delete scheduled jobs first: 0.8.0 doesn't know them and
  would report them as down.
- `GET /api/admin/services` can now have services with the type `heartbeat` and without a `url`, and
  with the source `file`. Those can't be changed through the API (409).

### Added

- **Scheduled jobs** ([how](docs/scheduled-jobs.md)): a backup or another cron job calls an address
  when it is done. An alert goes out when that call is late, or says that the job failed.
- **News by email for visitors** ([how](docs/visitor-emails.md)): people sign up on the status page and hear
  about incidents and planned maintenance of public services. They confirm their address first, and
  stop the emails with one click, which deletes it. Needs a mail server (`SMTP_HOST`, `SMTP_FROM`).
- **Setup from a file** ([how](docs/config-file.md)): services, alert channels and the look of the status page in
  one YAML file (`CONFIG_FILE`), read again whenever it changes. **Admin → Services** has your
  present setup as a file to start with, and `server check-config` finds mistakes in a pull request.
- Helm: `master.smtp` and `config`.
- Metrics `uptimehub_subscribers`, `uptimehub_visitor_mail_failing` and `uptimehub_config_file_ok`, and alert rules
  for the last two.

### Changed

- When the time of planned maintenance is changed, visitors who get emails hear about the new
  time.

### Fixed

- Alerts by email now have a date and an ID, which some mail servers insist on, and letters such as
  é arrive whole in the subject. Port 465 works.

## [0.8.0] - 2026-12-23

Steady and safe for strangers to run. Sessions, sign-in limits and pages are harder
to misuse, an outage can't get lost any more, and there is a way back in when
a password is lost.

### Upgrade notes

- **Everybody signs in once more** after the upgrade, because the session moved to a
  cookie. API keys and tokens in scripts keep working.
- **Proxies:** `X-Forwarded-For` is now only believed from proxies in private
  networks. Until now any address was believed. If the last proxy in front of
  UptimeHub is on the internet, or a CDN is in front of your own proxy, list their
  address ranges in `TRUSTED_PROXIES` ([more](docs/operations.md#behind-a-proxy)). Otherwise
  the limit on failed sign-ins counts all visitors as one.
- **`CORS_ORIGINS`** no longer contains `http://localhost:3000` in production. This only
  matters if you host the pages on another address than the API: list it, and
  keep both on the same site.
- **Pages run only their own scripts.** If your proxy adds a script to them, let it
  replace the `Content-Security-Policy` header.
- **Planned maintenance no longer counts as downtime.** The uptime of the last 7
  days is worked out again when the new version starts, so it may go up. Older days
  stay as they are.
- `GET /api/admin/incidents` returns the newest 200 and all open ones; use `limit` and
  `before` for more. `POST /api/admin/sso/finish`, which only the sign-in
  page used, is gone. Lists answer with an error (500) when the database can't be
  read, instead of being empty.
- Numbers of a service that make no sense are refused, such as a timeout of more
  than 300 seconds or an interval of more than a day. Existing services stay as they are.
- The database gets one column (`alert_logs.title`) and an index. Going back to
  0.7.0 works; people sign in once more.
- Agents of older versions keep working.

### Added

- **`server reset-password`** sets a new password from the command line when nobody
  can sign in any more.
- **Sign out everywhere else** under **Admin → Account**.
- **Sent alerts** under **Admin → Alerts**: the last 50, to which channel, and
  whether they arrived.
- Incidents can be corrected, deleted, opened again and tied to a service.
- Agents show their version, whether they are older than the server, and when
  their clock is wrong. One that is gone can be removed.
- [Running UptimeHub](docs/operations.md): upgrades, backup and restore, a lost password,
  proxies, and a checklist before you open it to the internet.
- The status page shows the uptime of the last 30 days on phones too.

### Changed

- The status page says "There Is an Open Incident" when there is one and all services
  are up. It said "All Systems Operational" above it.
- Viewers no longer see buttons that they can't use.
- After signing in you come back to the page that you wanted to open.
- The admin pages say when the server or its database doesn't answer, instead of asking you to sign in again.
- Helm: `master.trustedProxies`.

### Fixed

- A database that was away for a moment could leave a service down without an incident,
  and nobody was told. The status and its incident are now stored together, and
  tried again with the next check.
- An agent whose clock is ahead hid what its services did until that time had come.
- An agent that was restarted after it had been offline sent no alert that it is back.
- An agent's version was forgotten with its first heartbeat.
- An incident that was opened again still had its old end.
- On phones and with screen readers, form fields were not connected to their labels.

### Security

- Sessions are in a cookie that scripts can't read (`HttpOnly`, `SameSite=Strict`), and
  changes need a header that no other site can send. Before, a script on the page
  could have read the session.
- Nobody can lock you out by guessing your password: a browser that you have signed in with
  is counted by itself.
- Pages have a Content-Security-Policy, and the admin pages can't be shown inside
  another site.
- Requests have a size limit, and slow ones end.
- Trying out passwords in the form to change your password is limited too.

## [0.7.0] - 2026-12-22

A status page that outlives your server. UptimeHub can keep a copy of it somewhere
else, for the moment people need it most.

### Upgrade notes

- Nothing changes until you set up the copy, and nothing has to be done. The
  database stays as it is, and going back to 0.6.0 works.
- Agents don't change. Those of older versions keep working.
- `/api/status` and `/api/maintenance` now answer with an error (500) when the
  database can't be read. Until now they said that there are no services and no
  maintenance.

### Added

- **A copy of the status page** in the cloud storage of any provider that speaks the S3
  protocol, or in a folder. It is one small page with everything in it, renewed
  every minute. It shows what the public status page shows and nothing else, and it says
  so itself when it is out of date ([how](docs/status-page-copy.md)).
- **Admin → Status page** shows how copying goes, looks whether people can really
  open the copy, and has a button to copy right away.
- An alert when copying has failed for 15 minutes, a metric
  (`uptimehub_status_copy_timestamp_seconds`) and an alert rule for Prometheus.

### Changed

- The status page reads the history of all services at once, not one after the other,
  so it answers faster when there are many.

## [0.6.0] - 2026-12-22

For teams. Sign in with the company login, let pipelines use the API, set services
up from the cluster, and give the status page your own name.

### Upgrade notes

- **The agent's role may now also list HTTPRoutes** of the Gateway API, next to
  Services and Ingresses. Only labelled ones are used, and clusters without the
  Gateway API see no difference. If you manage the role yourself, add `list` on
  `httproutes` in `gateway.networking.k8s.io`; without it everything else works.
- **If you already label HTTPRoutes** with `monitoring.enabled=true`, their
  hostnames appear as private services after the agent's upgrade.
- The pages no longer load fonts from Google. They use the ones on the visitor's
  device, so they look a little different, and nobody but your server sees who
  opens the status page.
- With no public services, the status page now says "No services here yet"
  instead of "All Systems Operational".
- The database gets two tables (`api_keys`, `sites`) and two columns. Nothing is
  removed, and going back to 0.5.0 works. People who only have single sign-on
  can't sign in there.
- Agents of older versions keep working. Upgrade them to use the new annotations
  and HTTPRoutes.

### Added

- **Single sign-on** with any OpenID Connect provider, by account or by group, and
  a setting that turns passwords off. It is off until you set it up
  ([how](docs/single-sign-on.md)).
- **API keys** for scripts and pipelines: read-only or not, with an end date and
  the day they were last used.
- **Annotations** `monitoring.name`, `monitoring.group` and `monitoring.interval`,
  and `monitoring.public` where the agent allows it (`agent.allowPublic`).
- **Gateway API:** labelled HTTPRoutes are found and checked at their hostnames.
- **Your own status page:** name, logo, color, a short text and a link to your
  website, under **Admin → Status page**.
- **Badges** with the status or uptime of a public service, or of all of them.
- **A feed** of incidents and planned maintenance at `/feed.atom`.

### Fixed

- "Last updated" on the status page was the time the page was drawn, also when the
  server didn't answer any more. It is now the time of the data, and the page says
  when it can't reach the server.
- One new service that wasn't checked yet turned the whole status page to "Status
  Unknown".

## [0.5.0] - 2026-12-22

Smarter about outages. One failing server or network is one alert instead of
twenty, the alert says what changed just before, and certificates that forgot to
renew are noticed while there is still time.

### Upgrade notes

- **Services that fail together now share one alert.** Services of the same
  agent that go down within 10 minutes of each other are one outage: "5 services
  are down", with their names and reasons, and one more alert when they are back.
  A single service that fails is told about right away, as before. An alert only
  waits, 45 seconds at most, while other services of that agent have begun to
  fail too. `ALERT_GROUPING=false` (Helm: `master.alertGrouping=false`) goes back
  to one alert for every service.
- **Webhooks still get one message for every service**, in the form they had,
  with a few more fields. So scripts and ticket systems keep working.
- **Certificates of https addresses get a warning** 14 days before they run out,
  and again 7, 3 and 1 days before. After the upgrade, one that is already that
  close is told about within the hour. `CERT_WARN_DAYS=0` turns this off.
- An alert that a channel doesn't accept is sent again after 10 seconds, 1 minute
  and 5 minutes. Until now it was lost.
- Deleting a service closes its open incident, and so does removing its label in
  Kubernetes. Until now it stayed open for good.
- The database gets a few more columns and a table (`changes`). Nothing is
  removed, and going back to 0.4.0 works. No alert is sent twice for incidents
  from before the upgrade.
- Agents of older versions keep working. Upgrade them too to get certificate
  warnings for the services they check.

### Added

- **What changed just before.** Alerts, incidents and the service's page name a
  new version, a restart, new settings, a new certificate or another address:
  "Changed 4m before: New version: shop:1.4 → shop:1.5".
  - Docker: nothing to set up, for containers next to UptimeHub that it checks.
  - Kubernetes: turn it on with `agent.watchChanges=true`. The agent may then
    also list Deployments, StatefulSets and DaemonSets, which is why it is off
    until you ask. Only the names of images and a hash of the other settings leave
    the cluster.
- **Fire drill.** Under **Alerting**, play an outage of a service: every enabled
  channel gets the alert, marked as a drill, and the page shows which ones took
  it, how fast, and how long a real outage would take to be noticed.
- **Hint when everything is down.** When nothing an agent checks works any more,
  the alert points at the agent's own network.
- **Certificates on each service's page**, and in the metrics as
  `uptimehub_service_certificate_expiry_timestamp_seconds`, with an alert rule.
- Alerts that were due when UptimeHub was restarted are sent after the restart.

### Changed

- The master waits up to 40 seconds for a PostgreSQL server that is still
  starting. On a fresh Helm install it restarted a few times instead.
- The incidents page shows services that failed together as one group.
- Checks open a new connection at least every 10 minutes, so that a renewed
  certificate, or one that ran out, is noticed.

## [0.4.0] - 2026-12-22

One server is enough. UptimeHub now runs as a single container with its data in
one file, and finds the containers next to it. PostgreSQL works as before.

```bash
docker run -d --name uptimehub --restart unless-stopped -p 8080:8080 -v uptimehub:/data \
  ghcr.io/stealthy-developer/uptimehub-master:0.4.0
```

### Upgrade notes

- **Installs with PostgreSQL stay on PostgreSQL**, and nothing has to be done.
  The image looks for any `DB_*` setting (`DB_HOST`, `DB_PASSWORD` and so on)
  and only uses a file when there is none. If you run the image without any of
  them, against a database on `localhost`, set `DB_DRIVER=postgres`.
- There is no tool yet to move the data from PostgreSQL to a file, or back.
- The database schema didn't change, so going back to 0.3.0 works. Services of
  the new type "container" and channels of the new types fail there.
- Webhooks and Slack count an answer of 300 or more as a failure now, instead of
  400 or more.
- The API refuses to save a channel of an unknown type. Until now it was saved,
  and every alert to it failed.

### Added

- **Data in one file.** Without a `DB_*` setting, the container keeps
  everything in `/data/uptimehub.db` (SQLite). The secret that signs sessions
  is made and kept there too, so there is nothing to configure. With 100
  services that needs about 10 MB of memory. Helm: `sqlite.enabled=true` for a new
  install.
- **Backups while it runs:**
  `docker exec uptimehub /server backup - > uptimehub-backup.db`
- **Docker containers.** With `DOCKER_HOST` set, containers with the label
  `uptimehub.enable=true` are watched by themselves, and the Services page lists
  the running containers that nobody is watching, with a button to change that.
  A container is up while it runs and its health check passes, and an alert says
  why it isn't: "Container stopped (out of memory)".
  [`deploy/docker/compose.containers.yaml`](deploy/docker/compose.containers.yaml)
  sets it up so that UptimeHub can read, and never change, what runs.
- **Alerts through Discord, Telegram, Microsoft Teams and ntfy**, next to email,
  Slack and webhooks. ntfy sends push messages to a phone without an account.
- The image has a health check, so `docker ps` shows whether UptimeHub is ready.

### Changed

- The admin pages work on phones: the menu folds away, tables fit the screen,
  and the buttons of alert channels no longer need a mouse to appear.
- Testing an alert channel shows the reason when it fails, such as "chat not
  found", on the page.
- Errors of alert channels no longer contain the channel's address.

## [0.3.0] - 2026-12-22

The light release. UptimeHub now runs as two containers instead of four, with
half the memory (about 47 MB in all for 100 services, PostgreSQL included) and
less than a tenth of the storage. It is also easier to use without Kubernetes.

### Upgrade notes

- **Old check results are summed up.** Until now every single result was kept
  for 90 days. From this version on, that is so for the last 7 full days. Older
  results are added up in steps of 15 minutes: how many checks, how many
  failed, and the average and slowest response time. This starts with the first
  start of 0.3.0, removes the single results and can't be undone. Uptime
  figures, incidents and their causes stay exactly as they are. What goes is the
  exact time and error message of single failed checks older than 7 days.
  **To keep every single result**, set `RAW_CHECK_DAYS=90` (Helm:
  `master.rawCheckDays: 90`) before you upgrade.
- PostgreSQL reuses the space this frees, but its files don't get smaller by
  themselves. To give the space back to the disk, run
  `VACUUM FULL check_results;` once. It blocks the table while it runs.
- **The separate frontend is gone.** The master serves the web pages.
  - With Helm, the frontend pods disappear. The Ingress and the Service
    `<release>-frontend` lead to the master, so addresses stay the same. The
    old `frontend.*` settings for image, resources and so on have no effect.
    If you had set `frontend.enabled=false`, the master now shows the web pages
    too.
  - With the repository's `docker-compose.yml`, run
    `docker compose up --build -d --remove-orphans`. The pages are on port 8080
    now, and port 3000 still works.
  - If you run the images yourself, point your proxy at the master (port 8080)
    and remove the frontend container. The image `uptimehub-frontend` gets no
    new versions. 0.2.0 of it keeps working with this master for the time being.
- **`/metrics` through a proxy needs a token.** The master refuses it to
  requests that a proxy or Ingress passed on, unless `METRICS_TOKEN` is set.
  Prometheus inside the cluster is not affected.
- In `docker-compose.yml` the sample agent only starts with
  `--profile agent` (or `COMPOSE_PROFILES=agent` in `.env`).
- The images are now built from the root of the repository:
  `docker build -f master/Dockerfile .`
- Going back to 0.2.0 works, but the long response time charts then miss the
  summed-up part.

### Added

- **Built-in checks.** The master checks websites, APIs and TCP ports itself.
  New services use this unless you pick an agent. Services that have no agent
  today are left alone. `BUILTIN_CHECKS=false` turns it off.
- **A two-container setup for one server**:
  [`deploy/docker/compose.yaml`](deploy/docker/compose.yaml).
- **Images for ARM** (arm64), such as a Raspberry Pi or an Apple computer.
- A 90-day range on the response time chart.
- Images are also tagged `X.Y`, such as `0.3`, for the newest fix of a release.

### Changed

- The master serves the status page and the admin pages. They are sent
  compressed and cached by the browser.
- The API no longer answers 403 to requests with an `Origin` it doesn't know.
  They get no CORS headers, so browsers still keep other sites from using it,
  and signing in works behind proxies that change the `Host` header.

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

[Unreleased]: https://github.com/stealthy-developer/UptimeHub/compare/v1.4.2...HEAD
[1.4.2]: https://github.com/stealthy-developer/UptimeHub/compare/v1.4.1...v1.4.2
[1.4.1]: https://github.com/stealthy-developer/UptimeHub/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/stealthy-developer/UptimeHub/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/stealthy-developer/UptimeHub/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/stealthy-developer/UptimeHub/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/stealthy-developer/UptimeHub/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.11.0...v1.0.0
[0.11.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/stealthy-developer/UptimeHub/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/stealthy-developer/UptimeHub/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/stealthy-developer/UptimeHub/releases/tag/v0.1.0
