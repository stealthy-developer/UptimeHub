# Scheduled jobs

A backup that stops running makes no noise. Nothing is down, so nobody looks, until
somebody needs the backup. UptimeHub can wait for the job instead: the job calls an
address when it is done, and you get an alert when that call doesn't come in time, or
says that the job failed.

![Page of a scheduled job, with the address that it calls and a line for a crontab](images/admin-job.png)

## Set one up

1. In **Admin → Services**, press **Add Service** and pick **Scheduled job (cron, backup)**.
2. Say how often it runs, and how late it may be. A job that runs every day and takes up
   to an hour may be an hour late, or two.
3. The next page has the job's own address. Have the job call it at its end:

   ```crontab
   0 3 * * * /path/to/backup.sh; curl -fsS -m 10 --retry 5 -o /dev/null https://status.example.com/ping/KEY/$?
   ```

`$?` is the exit code of the backup: 0 when it went well. UptimeHub starts to wait after
the first call, so nothing happens before the job has run once.

## What it can say

| Address | Meaning |
|---------|---------|
| `/ping/KEY` or `/ping/KEY/0` | The job went well |
| `/ping/KEY/1` to `/ping/KEY/255` | It failed, with this exit code |
| `/ping/KEY/fail` | It failed |

GET, POST and HEAD all work, so any tool that can open an address will do. When the job
failed, the end of what you send along in a POST is kept, up to 1000 letters. The admin
shows it; alerts and the status page don't, because it may hold anything.

Whoever knows the address can say that the job ran, and nothing else. Treat it like a
password all the same. If it got out, delete the job and add it again.

## Examples

**With the output**, so that the reason is at hand when it fails:

```bash
/path/to/backup.sh > /tmp/backup.log 2>&1
curl -fsS -m 10 --retry 5 -o /dev/null --data-binary @/tmp/backup.log https://status.example.com/ping/KEY/$?
```

**A Kubernetes CronJob**, whose image needs `curl`. In the cluster that runs UptimeHub, its
Service will do as the address:

```yaml
command: ["/bin/sh", "-c"]
args:
  - |
    /backup.sh
    code=$?
    curl -fsS -m 10 --retry 5 -o /dev/null http://uptimehub-master.uptimehub:8080/ping/KEY/$code
    exit $code
```

**systemd**, in the `[Service]` part of the unit that the timer starts:

```ini
ExecStopPost=/bin/sh -c '[ "$SERVICE_RESULT" = success ] && r=0 || r=fail; curl -fsS -m 10 --retry 5 -o /dev/null https://status.example.com/ping/KEY/$r'
```

**GitHub Actions**, as the last step of a scheduled workflow:

```yaml
- if: always()
  run: curl -fsS -m 10 --retry 5 -o /dev/null "https://status.example.com/ping/${{ secrets.JOB_KEY }}/${{ job.status == 'success' && '0' || 'fail' }}"
```

**Windows**, in PowerShell, after a program:

```powershell
& "C:\backup\backup.exe"
Invoke-RestMethod "https://status.example.com/ping/KEY/$LASTEXITCODE"
```

## Good to know

- A job is a service like the others: it has incidents, uptime and alerts, and can be in
  a maintenance window or on the status page. It starts private.
- UptimeHub looks once a minute. A job that says it failed, or that it is back, is told
  about at once.
- While UptimeHub itself is down it can't take calls. `--retry 5` makes up for a restart. A
  call that got lost for good looks like a job that didn't run.
- UptimeHub knows how often a job runs, but not at what time. For one that only
  runs on weekdays, let it be late by the weekend: every day, up to 3 days late.
- The server judges the jobs itself, so they need its built-in checks (`BUILTIN_CHECKS`,
  which is on unless you turned it off).
- Jobs can also be set up [in a file](config-file.md), with a key of your own.
