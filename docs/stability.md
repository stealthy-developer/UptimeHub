# What stays the same in 1.x

From 1.0 on you can build on UptimeHub: scripts, dashboards and setups that work with one 1.x version work
with every later one. Versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html):

- **1.0.x** fixes mistakes.
- **1.x** adds things. What you use keeps its name and its meaning.
- **2.0** would be the first version to take something away. The changelog of a 1.x version says so first, and the old way
  keeps working until then.

A security hole can force an exception. The upgrade notes then say what to do.

## What this covers

| | Stays |
|---|---|
| **Settings** of the server and the agent | The names in [`.env.example`](../.env.example) and in the agent's chart, what they mean, and which ones you need |
| **Helm charts** | The values in `values.yaml`, and an upgrade with `--reuse-values`. The bundled PostgreSQL stays on major version 17 |
| **[Setup from a file](config-file.md)** | The settings in it and what they mean |
| **HTTP API** | The addresses in [`openapi.yaml`](openapi.yaml), what they take and what they answer. That includes badges, the feed and [`/ping/...`](scheduled-jobs.md) |
| **[Webhook alerts](webhooks.md)** | The fields of the message |
| **Labels and annotations** | [`monitoring.*`](architecture.md#kubernetes-annotations) in Kubernetes and [`uptimehub.*`](architecture.md#docker-containers) in Docker |
| **Metrics** | The names and labels of the metrics [in this list](prometheus-grafana.md#metrics) |
| **Commands** | `backup`, `copy-to-postgres`, `reset-password`, `check-config`, `healthcheck`, `version` |
| **Your data** | Every 1.x version upgrades the database of any older version by itself, back to 0.1.0, in a file and in PostgreSQL |
| **Agents** | An agent works with a newer server. Upgrade the server first |

## What can be new in any version

So that adding things doesn't break your script, let it:

- ignore fields in answers, webhooks and metrics that it doesn't know,
- expect new values where the API lists them, such as another type of service or alert channel,
- look at the HTTP status of an error and not at its text. The words are for people and get better.

When you change something with `PUT`, what you leave out stays as it is. An older script therefore can't undo a setting that is
newer than the script.

## What this doesn't cover

- **The tables in the database.** They change between versions. Read the API or the metrics instead.
- The web pages: how they look, their addresses and their cookies.
- The words in alerts, emails and logs.
- The Go packages in this repository. They are not a library.
- The images `latest` and `main`, which follow the newest code. Use a version such as `1.0.0`, or `1.0` for its fixes.
