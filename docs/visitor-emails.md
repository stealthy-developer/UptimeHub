# News by email for visitors

People who depend on your services can leave their email address on the status page.
They get an email when there is an incident, when there is news about it, when it is
over, and when you plan maintenance.

![The page where visitors enter their email address](images/subscribe.png)

It is off until you give UptimeHub a mail server.

## Set it up

You need a mail server that sends for you: that of your mail provider, or a service
such as Amazon SES, Postmark, Mailgun or Brevo. Let your domain's SPF and DKIM records
allow it, as the provider explains, or the emails end up as spam.

```bash
docker run -d --name uptimehub --restart unless-stopped \
  -p 8080:8080 -v uptimehub:/data \
  -e PUBLIC_URL=https://status.example.com \
  -e SMTP_HOST=smtp.example.com \
  -e SMTP_USER=... \
  -e SMTP_PASSWORD=... \
  -e SMTP_FROM=status@example.com \
  ghcr.io/stealthy-developer/uptimehub-master:latest
```

With one of the Compose files, put the same settings in `.env`. With Helm:

```bash
helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
  --set master.smtp.host=smtp.example.com \
  --set master.smtp.user=... \
  --set master.smtp.password=... \
  --set master.smtp.from=status@example.com
```

Then open **Admin → Status page** and press **Send me a test**.

![The part of the admin that shows how many people get news, with a button to send a test and the list of addresses](images/admin-subscribers.png)

| Setting | Default | |
|---------|---------|---|
| `SMTP_HOST` | empty: no emails | The mail server |
| `SMTP_PORT` | `587` | 465 is encrypted from the start. On other ports the connection is encrypted as soon as the server offers it |
| `SMTP_USER`, `SMTP_PASSWORD` | empty | Leave both out for a server without a login |
| `SMTP_FROM` | none, required | The sender: `status@example.com` or `Example Status <status@example.com>`. Without a name, it gets the title of your status page |
| `PUBLIC_URL` | none, required | Where people open the status page, because the emails link to it |

This is separate from the email channel under **Admin → Alerts**, which is for your team.

## What visitors get

- **Only what the status page shows them.** Incidents and maintenance of private services
  are left out, and so is the reason of a failure, which only admins see.
- **Few emails.** Automatic incidents wait for 2 minutes, so a service that is back by then
  causes none. There are at least 5 minutes between two emails, and everything
  that happened meanwhile is in the next one. After 10 emails in a day, automatic news waits
  for an hour. What you write yourself doesn't.
- Your own words. What you write under **Admin → Incidents** and **Maintenance** goes out
  as you wrote it.

The emails are plain text, with times in UTC, and in [the language](languages.md) that the page had when the visitor signed up. If you
chose one language for everybody, they are in that one. Your own words stay as you wrote them.

## Addresses

- Nobody gets news without asking for it. A new address first gets an email with a link, and
  nothing else until somebody opens it and presses the button. The link works for 2 days, and
  unconfirmed addresses are deleted after that.
- Every email has a link to stop them, and an unsubscribe button in mail programs that
  show one. Stopping them **deletes the address**.
- The page gives the same answer for every address, so that nobody can find out who has signed up.
- One visitor can ask for 10 of the first emails an hour, all together for 300, and one address
  gets it once an hour at most.
- An address that the mail server refuses for good 5 times in a row is deleted.
- Admins see the addresses under **Admin → Status page** and can delete them. Viewers
  only see how many there are.

UptimeHub uses the addresses for nothing else and sends them only to your mail server. They are
in your database and its backups, so mention them in your privacy policy if you need one.

## When emails can't be sent

UptimeHub tries again for a day, and **Admin → Status page** says what the mail server
answered. An email that is under way when UptimeHub restarts goes on where it stopped.
Prometheus can watch `uptimehub_visitor_mail_failing`; the
[alert rules](prometheus-grafana.md#alerts-through-alertmanager) have one for it.

Bounces that come back later, to the mailbox of the sender, are not read. Most mail
services stop sending to such addresses by themselves.
