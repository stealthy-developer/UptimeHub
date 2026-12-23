# Running UptimeHub

What to know once other people rely on it: upgrades, backups, a lost password,
proxies, and a checklist before you open it to the internet.

The examples use the names from the README: a container and a volume
`uptimehub`, or a Helm release `uptimehub` in the namespace `uptimehub`.

## Upgrade

1. Read the **Upgrade notes** of every version in between in the
   [changelog](../CHANGELOG.md).
2. [Make a backup](#back-up-and-restore).
3. Start the new version. It updates the database by itself.

```bash
# One container
docker pull ghcr.io/stealthy-developer/uptimehub-master:latest
docker stop uptimehub && docker rm uptimehub   # the data is in the volume
docker run -d --name uptimehub ...             # the same command as before

# Docker Compose
docker compose pull && docker compose up -d

# Helm
helm upgrade uptimehub oci://ghcr.io/stealthy-developer/charts/uptimehub --version X.Y.Z -n uptimehub --reuse-values
```

Upgrade the server before the agents. An older agent keeps working with a newer
server; **Admin → Agents** says which ones are behind.

To go back, start the old version again. The upgrade notes say when that isn't
possible.

## Back up and restore

A backup holds everything: password hashes, the secret that signs sessions,
the tokens of your alert channels, and the email addresses of visitors who asked for
news. Keep it as safe as a password.

### Data in a file (one container, or `sqlite.enabled`)

This works while UptimeHub runs. Don't copy the file yourself: a part of the
data may still be next to it.

```bash
docker exec uptimehub /server backup - > uptimehub-backup.db
kubectl exec -n uptimehub deploy/uptimehub-master -- /server backup - > uptimehub-backup.db
```

To restore it:

```bash
docker stop uptimehub
docker run --rm -v uptimehub:/data -v "$PWD:/backup:ro" alpine sh -c '
  rm -f /data/uptimehub.db /data/uptimehub.db-wal /data/uptimehub.db-shm
  cp /backup/uptimehub-backup.db /data/uptimehub.db
  chown 65532:65532 /data/uptimehub.db'
docker start uptimehub
```

### PostgreSQL

Use what you already have for your databases, or `pg_dump`:

```bash
# Docker Compose
docker compose exec -T postgres pg_dump -U uptimehub --clean --if-exists uptimehub > uptimehub-backup.sql
# The database of the Helm chart
kubectl exec -n uptimehub uptimehub-postgresql-0 -- pg_dump -U uptimehub --clean --if-exists uptimehub > uptimehub-backup.sql
```

To restore it, stop the server, load the file and start the server again:

```bash
docker compose stop master
docker compose exec -T postgres psql -U uptimehub -d uptimehub -v ON_ERROR_STOP=1 -q < uptimehub-backup.sql
docker compose start master
```

With Helm, stop and start it with
`kubectl scale -n uptimehub deploy/uptimehub-master --replicas=0` (and `1`), and
load the file with `kubectl exec -i`. Keep `JWT_SECRET` too, or everybody has to
sign in again.

Try a restore once before you need it.

## A lost password

Another admin can set a new one under **Admin → Users**. When there is none:

```bash
docker exec uptimehub /server reset-password
kubectl exec -n uptimehub deploy/uptimehub-master -- /server reset-password
```

It prints a new password for `ADMIN_EMAIL`, or for the address you add at the end
of the line, and signs that person out everywhere. Choose your own password
afterwards under **Admin → Account**.

## "Too many failed sign-in attempts"

After 10 wrong passwords an account takes no more of them for 15 minutes, and
after 20 from one address neither does that address. This doesn't affect a
browser that you have signed in with during the last 180 days, so nobody can lock
you out by guessing. In a new browser, wait, or reset the password as above, which
works at once.

If everybody is blocked at the same time, UptimeHub sees all of you with one
address: see the next part.

## Behind a proxy

Put a proxy with HTTPS in front of UptimeHub before other people use it, such as
Caddy, Traefik, nginx or an ingress controller. It only has to pass requests on:

```
status.example.com {
    reverse_proxy localhost:8080
}
```

- **Set `PUBLIC_URL`** to the address that people open. Alerts link to it, and
  single sign-on and emails to visitors need it.
- **Who is asking:** the limits on signing in, and on signing up for news by email, use the visitor's address from
  `X-Forwarded-For`. UptimeHub believes it from proxies in private networks,
  such as the one above. If the last proxy before UptimeHub is on the internet,
  or there is a CDN such as Cloudflare in front of your own proxy, put its
  address ranges in `TRUSTED_PROXIES`, together with those of your own proxy.
  `none` believes nobody, which is right when there is no proxy.
- **Headers:** UptimeHub sends its own `Content-Security-Policy`, which allows only its
  own scripts. A proxy that adds a script to pages, for example to count
  visitors, has to replace that header.
- **`/ping/...`** is what [scheduled jobs](scheduled-jobs.md) call. The keys of the jobs are in those
  addresses, so they end up in the proxy's access log if it keeps one. Whoever reads it could
  say that a job ran, and nothing more.
- **`/metrics`** is refused to requests that come through a proxy unless you set
  `METRICS_TOKEN`.
- **Pages on another address:** the pages are part of the server, and that is the
  setup that is tested. If you host them yourself on another address, it has to be
  on the same site (`status.example.com` and `api.example.com` are), and in
  `CORS_ORIGINS`.

## Before you open it to the internet

- [ ] HTTPS, by a proxy
- [ ] Your own admin password, or [single sign-on](single-sign-on.md)
- [ ] `APP_ENV=production` and a random `JWT_SECRET` with PostgreSQL (the Helm chart and a data file take care of it)
- [ ] `viewer` accounts for people who only look, and API keys instead of passwords in scripts
- [ ] Only the services on the status page that everybody may know about
- [ ] With [news by email](visitor-emails.md): a test email that didn't end up as spam, and a word about it in your privacy policy if you need one
- [ ] A copy of the status page [somewhere else](status-page-copy.md), and a [fire drill](../README.md#features) to see that alerts arrive
- [ ] Backups that you have restored once

## Helm with Argo CD

The chart generates its secrets once and looks them up in the cluster on later
upgrades. Argo CD and other tools that only render the chart can't look, so they
would make new ones every time. Create a Secret with `JWT_SECRET` and name it in
`master.existingSecret`, and for the database of the chart one with
`POSTGRES_PASSWORD` in `postgresql.existingSecret`.
