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

The alert says that the website answers, and what is wrong: "Shop is responding, but does not show the expected content" and "The
expected text is not on the page". The [status page](languages.md) only has the first sentence.

Agents need version 0.10 or newer for these settings. Older ones ignore them.

**When scripts build the page in the browser,** the server goes on sending the same frame with "200 OK" while the API behind it
is gone, and visitors look at an error. So add the API as a service of its own, with an address that needs no login, and
a text that is only in a good answer.

## How often

Every check is a visit, and every 30 seconds is about 86,000 of them a month from each place. That is nothing for your own server.
Some providers count requests and traffic, though, and stop a site on a free plan that has used them up. An **interval** of one
minute halves that, and you hear about an outage 30 seconds later at most, because a service that fails is checked again after
10 seconds.

## Slow services

**Slow from** is a time in milliseconds, for websites and TCP ports. When as many answers in a row
take longer as it takes failures to be down (3, unless you changed it), the service is slow:

- Its status is "degraded", also on the status page.
- After 5 minutes you get one alert, with the average time. Services that are slow together share it.
- When it is fast again, you hear that too.

It has no incident and doesn't count as downtime, because it answers. To find a good limit, look at the
response times on the service's page.

## DNS records

A service of the type **DNS record** is up while a name has a record: `A`, `AAAA`, `CNAME`, `MX`, `NS` or
`TXT`. That notices a record that somebody deleted, or a name server that doesn't answer.

With **What it must say**, it also notices a change. One of the records must be that:

| Record | Such as | |
|--------|---------|---|
| `A`, `AAAA` | `203.0.113.7` | |
| `CNAME` | `shop.example.net` | Where the name leads in the end, after all aliases |
| `MX` | `mail.example.com`, or `10 mail.example.com` | With or without the priority |
| `NS` | `ns1.example.net` | |
| `TXT` | `v=spf1` | It is enough when a record has this in it |

UptimeHub asks the name server that its own computer uses, so it can take as long as the record's TTL
until it sees a change. An agent asks the name server of its cluster, and needs version 0.11 or newer.
Older ones leave the service "unknown".

## Pings

A service of the type **Ping** is up while the server answers a ping. Use it for what has neither a page nor an open port, such as a
router, a printer or a VPN gateway. For a website, check the page instead: a server can answer pings with a broken shop on it.

UptimeHub sends a ping every second until one is answered or the timeout is over, so one lost packet is no outage. Some
servers and firewalls never answer pings, and then this check can't work.

**Who may send them:** UptimeHub doesn't run as root, so its system has to allow it with the setting
`net.ipv4.ping_group_range`.

- **Docker** allows it by itself, since version 20.10.
- **Kubernetes:** the Helm charts ask for it. After an upgrade with `--reuse-values`, add
  `--set 'master.podSecurityContext.sysctls[0].name=net.ipv4.ping_group_range' --set-string 'master.podSecurityContext.sysctls[0].value=0 2147483647'`,
  and the same for `agent.podSecurityContext`. For the chart that has only the agent, it is `podSecurityContext`.
- **Elsewhere**, as root on that computer: `sysctl -w net.ipv4.ping_group_range="0 2147483647"`.

Where it isn't allowed, the form says so instead of adding a service that would always seem to be down. Agents need version
1.1 or newer.

## Domain names

When nobody renews a domain name, the website and the email under it stop, and somebody else can take it.
UptimeHub looks up when the domains of your services run out, and warns 30 days, 7 days and 1 day before, in one alert
for all that are due. The date is on the page of each service.

There is nothing to set up. Once a day it asks the registry of each domain with
[RDAP](https://about.rdap.org), the successor of WHOIS, and the list of registries comes from IANA. They
get to see the registered name, such as `example.com`, and nothing else.

- **Some countries' registries don't tell**, or don't have RDAP. There is no date and no warning then, so look at
  the page of a service once to see whether yours does.
- **Many domains renew themselves**, often only shortly before. The alert says so, and there is no other one once the
  date has moved.
- Names inside your network, IP addresses, and names that belong to a provider, such as `shop.github.io`, are
  left out.

`DOMAIN_WARN_DAYS=60` warns earlier, and `0` turns it off and asks nobody.

## From several places

A second and a third place can check the same address. A service is then down when more than half of them can't reach it, so
trouble at one of them raises no alarm: [Checks from several places](places.md).

## Several services at once

Pick services in the list under **Admin → Services**, and a form above it changes one setting for all of them, or
deletes them. All of them change, or none. What a service doesn't have, such as the interval of a
scheduled job, stays out of it.

<img src="images/admin-bulk.png" alt="Two services are picked, and get the group Databases" width="800">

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
report either, and is shown as offline. With [several places](places.md), the others carry on.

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
