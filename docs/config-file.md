# Set up from a file

Services, alert channels and the look of the status page can come from one YAML file. Keep
it in Git, and changes go through a pull request like the rest of your setup. The admin
pages stay as they are, and you can mix both.

```yaml
# uptimehub.yaml
status_page:
  title: Example Status
  description: How our services are doing right now.
  homepage: https://www.example.com
  color: "#14b8a6"
  response_times: true
  language: de

services:
  - name: Website
    url: https://www.example.com
    text: Add to basket
    slow: 2s
    public: true

  - name: Database
    tcp: db.internal:5432
    group: Backend

  - name: Nightly backup
    every: 24h
    grace: 2h

alerts:
  - name: Operations
    type: slack
    config:
      webhook_url: ${SLACK_WEBHOOK_URL}
```

## Start with one

**From what you have:** **Admin → Services** has a link to download your setup as a file.
Using it changes nothing: services keep their history, because they are recognized
by their name. Secrets are left out, and variables are in their place.

**Tell UptimeHub where it is** with `CONFIG_FILE`. Mount the folder and not the file alone, or
Docker keeps showing the old one after an editor has replaced it:

```bash
docker run -d --name uptimehub --restart unless-stopped \
  -p 8080:8080 -v uptimehub:/data \
  -v ./config:/etc/uptimehub:ro \
  -e CONFIG_FILE=/etc/uptimehub/uptimehub.yaml \
  -e SLACK_WEBHOOK_URL=... \
  ghcr.io/stealthy-developer/uptimehub-master:latest
```

**With Helm**, put the same thing under `config` in your values. The chart does the rest:

```yaml
# values.yaml
config:
  services:
    - name: Website
      url: https://www.example.com
  alerts:
    - name: Operations
      type: slack
      config: { webhook_url: "${SLACK_WEBHOOK_URL}" }
master:
  extraEnv:
    - name: SLACK_WEBHOOK_URL
      valueFrom: { secretKeyRef: { name: my-alerts, key: slack } }
```

UptimeHub looks at the file every 10 seconds, so no restart is needed. In Kubernetes it
takes a minute or two until a change arrives in the pod.

## The rules

- **The file wins.** What is in it can't be changed in the admin, which marks it with *file*.
- **What you take out of the file is deleted**, with its history.
- **What was never in the file stays yours:** services added in the admin, or found by agents and
  Docker, are left alone.
- **A section that is missing is left to the admin.** Take out `alerts` altogether, and
  its channels stay as they are and can be changed in the admin again. The same happens to
  everything when you take `CONFIG_FILE` away.
- **A file with a mistake changes nothing.** The last good version stays in use, and the
  admin pages say what is wrong. An empty or missing file counts as a mistake.

## Check it in a pull request

```bash
docker run --rm -i ghcr.io/stealthy-developer/uptimehub-master:latest check-config - < uptimehub.yaml
```

It prints every mistake, and ends with an exit code of 1 when there is one. It needs neither
your database nor your secrets, and lists the variables that the server needs.

## Services

Each needs a `name` and exactly one of the first six:

| Setting | Default | |
|---------|---------|---|
| `url` | | A web address to check |
| `tcp` | | `host:port` that must take connections |
| `dns` | | A name whose DNS record is looked up, such as `example.com` |
| `ping` | | A name or an IP address that must [answer pings](checks.md#pings) |
| `container` | | The name of a Docker container on UptimeHub's server (needs `DOCKER_HOST`) |
| `every` | | A [scheduled job](scheduled-jobs.md) that reports this often, such as `24h` or `7d` |
| `group` | none | The heading on the status page |
| `public` | `false` | `true` shows it on the status page |
| `agent` | the server itself | The name of the agent that checks it (`url`, `tcp`, `dns` and `ping`) |
| `also_from` | none | The names of [more agents](places.md) that check it, such as `[frankfurt, virginia]`. `Built-in` is the server itself |
| `interval` | `30s` | Time between checks, from 5 seconds to a day |
| `timeout` | `10s` | How long an answer may take, up to 5 minutes |
| `retries` | `3` | Tries within one check |
| `failures` | `3` | Failed checks in a row until it is down |
| `record` | `A` | The DNS record to look up: `A`, `AAAA`, `CNAME`, `MX`, `NS` or `TXT` (`dns`) |
| `text` | none | The page must have this text (`url`), or the record must say it (`dns`) |
| `status_codes` | `200-399` | Status codes that count as up, such as `200-299, 401` (`url`) |
| `headers` | none | Headers to send, such as `Authorization: Bearer ${SHOP_TOKEN}` (`url`) |
| `slow` | never | Warn when answers take longer, such as `800ms` or `2s` (`url` and `tcp`) |
| `grace` | a tenth of `every`, 1 hour at most | How late a job may be |
| `key` | made by UptimeHub | The secret part of a job's address, 16 letters or more. Handy as a variable, because the job needs it too |
| `id` | the name | Recognizes the service when you change its name, so that it keeps its history |

Times are such as `30s`, `5m`, `1h30m`, `7d` or `2w`; a plain number is in seconds.

To rename a service without losing its history, give it an `id` first, and change the
name after that.

## Alerts

`name`, `type` and `config`, and `enabled: false` to pause one.

A channel hears about everything, unless you name groups or services. Then it hears about [only those](operations.md#a-channel-for-each-team):

```yaml
alerts:
  - name: Shop team
    type: slack
    config: { webhook_url: "${SHOP_SLACK_URL}" }
    only_groups: [Storefront]
    only_services: [Payments]   # the name or id in this file, or the name of one that is only in the admin
```

A name in `only_services` that fits no service is a warning under **Admin → Alerts**. It never makes the channel hear about everything.

| Type | `config` |
|------|----------|
| `slack` | `webhook_url`, `channel` |
| `discord`, `teams` | `webhook_url` |
| `telegram` | `bot_token`, `chat_id`, `thread_id` |
| `ntfy` | `topic`, `server`, `token` |
| `email` | `host`, `port`, `user`, `password`, `from`, `to` (a list) |
| `webhook` | `url`, `headers` ([what it gets](webhooks.md)) |

## Secrets

Don't put them in the file. `${NAME}` takes the environment variable `NAME` of the server, in
addresses, `text`, keys, headers, the texts of the status page and everywhere in `config`. A variable that isn't
set is a mistake, so nothing is sent to half an address. `$${NAME}` stays `${NAME}`.

UptimeHub's own secrets, such as `JWT_SECRET` and `SMTP_PASSWORD`, can't be used, because whoever
may change the file could then send them somewhere.

## What stays in the admin

Users, API keys, agents, incidents, maintenance and the logo.
