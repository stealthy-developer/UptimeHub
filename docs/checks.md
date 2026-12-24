# Checks

What UptimeHub looks at, and how to keep it from crying wolf. Every setting here is optional.

## What a good answer looks like

A website counts as up when it answers with a status code from 200 to 399. That misses pages
that are broken and say "200 OK" all the same: an empty page after a bad deployment, an error
in the middle of the shop, or the parking page of a domain that ran out. Open a service under
**Admin → Services**, and **What a good answer looks like** has more:

| Setting | |
|---------|---|
| **Text on the page** | The page must have this text, in its first MB. Pick one that is only there when all is well, such as "Add to basket". Capitals count. It must be in the page as the server sends it: what a script adds later in the browser isn't seen |
| **Accepted status codes** | Such as `200-299, 401`. When a 301 or 302 is among them, that redirect is the answer, and isn't followed |
| **Headers to send** | A login or an API key, such as `Authorization: Bearer ...`, or `Host` |

<img src="images/admin-answer.png" alt="The part of the form with the text on the page, accepted status codes, slow from, and headers to send" width="800">

The values of headers are kept like the secrets of alert channels: the admin and the API never show them
again. They are sent only to the server in the address, and not to another one that a
redirect leads to. When you change the address to another server, enter them again.

The alert says what is wrong: "The expected text is not on the page".

Agents need version 0.10 or newer for these settings. Older ones ignore them.

## Slow services

**Slow from** is a time in milliseconds, for websites and TCP ports. When as many answers in a row
take longer as it takes failures to be down (3, unless you changed it), the service is slow:

- Its status is "degraded", also on the status page.
- After 5 minutes you get one alert, with the average time. Services that are slow together share it.
- When it is fast again, you hear that too.

It has no incident and doesn't count as downtime, because it answers. To find a good limit, look at the
response times on the service's page.

## When your own internet is down

When the server that runs UptimeHub loses its internet connection, every website seems to be down. So
when a check of a public address fails, UptimeHub first looks whether there is internet at all. If there
isn't:

- Services on the internet are "unknown", and no incident is opened. That time counts neither as up nor as
  down.
- Services in the same network, such as `192.168.1.5`, `nas.local` or a container, are watched as usual.
- After a minute there is one alert. It reaches channels in the same network. Those on the internet get one
  when the connection is back, with how long it was gone.
- The admin pages say so.

**How it looks:** it opens and closes a connection to `1.1.1.1`, `8.8.8.8` and `9.9.9.9` (port 443), which belong
to three companies, and to an IPv6 address. One answer is enough. Nothing is sent, and it happens once at the start and then only after a failure.

**It never hides an outage for long.** When one of your public services answers although none of those do, something
blocks them, and they are ignored from then on. A server that never had internet reports every failure, as before.

To ask other addresses, set `INTERNET_CHECK=10.0.0.1:53,example.com:443`. `INTERNET_CHECK=false` turns it off.

This is for services that UptimeHub's own server checks. An agent that loses its connection can't
report either, and is shown as offline.

## Maintenance that repeats

Backups and updates that run by themselves can have a window that comes back every day, week or month, under
**Admin → Maintenance**. While it runs, outages of its services open no incident, send no alert and don't
count.

- It keeps its time by the clock of whoever set it up, also when daylight saving time begins or ends.
- One on the 31st is on the last day of shorter months.
- Visitors see a daily one only while it runs, and the others from a day before. People who get news by email hear
  about the first time only.

A script can open a window too, for example before a deployment:

```bash
curl https://status.example.com/api/admin/maintenance \
  -H "Authorization: Bearer $UPTIMEHUB_KEY" -H "Content-Type: application/json" \
  -d "{\"title\": \"Deployment\", \"scheduled_start\": \"$(date -u +%FT%TZ)\", \"scheduled_end\": \"$(date -u -d '+10 minutes' +%FT%TZ)\"}"
```
