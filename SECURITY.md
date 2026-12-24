# Security policy

## Supported versions

Security fixes go into the latest release and `main`. Upgrades within 1.x are
[safe to take](docs/stability.md).

| Version | Supported |
|---------|-----------|
| Latest release (1.x) | Yes |
| Older releases | No, please upgrade |

## Reporting a vulnerability

**Please don't open a public issue for security problems.**

Report it privately through GitHub instead:

1. Go to the [Security tab](https://github.com/stealthy-developer/UptimeHub/security) of this repository.
2. Click **Report a vulnerability**.
3. Describe the problem, the affected version or commit, and how to reproduce it.

You can expect:

- A first reply within **5 working days**.
- An assessment and, if it's confirmed, a plan for a fix.
- Credit in the release notes when the fix ships, if you'd like it.

Please give us a reasonable amount of time to release a fix before you share
details publicly.

## Scope

In scope: the master with its web pages, the agent, the Helm charts and the
container images published from this repository.

Out of scope: problems that need an already-compromised admin account or
cluster, findings from automated scanners without a working example, and
vulnerabilities in dependencies that UptimeHub doesn't use in an affected way
(these are still welcome as normal issues or pull requests).

## Running UptimeHub safely

- Don't set `APP_ENV=development` on a server that others can reach. It allows a weak
  `JWT_SECRET`, and the first password is `admin123`.
- Change or set the first admin password (`ADMIN_PASSWORD`); in production a
  random one is printed once to the logs.
- Put the master behind a proxy with HTTPS before other people use it. It
  serves the status page, the admin pages and the API.
- A backup or the data file holds everything: password hashes, the secret that
  signs sessions, and the addresses and tokens of alert channels. Keep it as
  safe as a password.
- Whoever can use Docker's socket controls the whole server. Give UptimeHub the
  read-only proxy from `deploy/docker/compose.containers.yaml` instead.
- Set `METRICS_TOKEN` if `/metrics` is reachable from outside your network.
  Without one, the master refuses it to requests that a proxy passed on.
  With `METRICS_SERVICES=true` it lists all services by name, private ones too.
- Set `TRUSTED_PROXIES` when the proxy in front isn't in a private network, or
  a CDN is in front of it, so that the limits on signing in see who is asking.

[docs/operations.md](docs/operations.md) explains these, with a checklist.
