# Checks from several places

One place can be wrong. When its provider has trouble, your shop seems to be down although every customer can buy.
And a shop that only fails for people in one part of the world looks fine from another. So let more than one
place check it.

<img src="images/admin-places.png" alt="The page of a service that is checked from two places. It works from one, and can't be reached from the other" width="800">

## Add a place

A place is an agent, and an agent is one small container. It works on any server with Docker, such as the smallest
virtual server at another provider. It only makes outgoing connections, so no port has to be open.

1. In **Admin → Agents → Groups**, create a group, such as "Places". The page then shows the command for the next step with
   its token in it.
2. Run it on the other server, with a name that you will recognize:

   ```bash
   docker run -d --name uptimehub-agent --restart unless-stopped \
     -e MASTER_URL=https://status.example.com \
     -e ENROLLMENT_TOKEN=... \
     -e AGENT_NAME=frankfurt \
     -e IN_CLUSTER=false \
     ghcr.io/stealthy-developer/uptimehub-agent:latest
   ```

3. Open a service under **Admin → Services**, and tick the places under **Check it from more places**. To do it for many at once,
   [pick them in the list](checks.md#several-services-at-once).

The agents in your Kubernetes clusters are places too, and so is UptimeHub's own server. In [a file](config-file.md#services),
the setting is `also_from`:

```yaml
services:
  - name: Shop
    url: https://shop.example.com
    also_from: [frankfurt, virginia]
```

## When it is down

**A service is down when more than half of the places that report can't reach it.**

| Places | Down when |
|--------|-----------|
| 2 | both can't reach it |
| 3 | 2 can't |
| 5 | 3 can't |

Three places are a good number: with one of them gone, the other two still agree or disagree clearly. The incident says from
where it fails: "Connection refused, from 2 of 3 places. It works from virginia". It names a place as working only when that has reached the service since the outage began.

**When only some can't reach it,** there is no incident and no downtime. The list of services and the page of the service
show who can't. After 5 minutes you get one warning, and one more when it is over. If a place can't
reach several services, they share the warning.

**In Prometheus and Grafana,** `uptimehub_service_place_up` says for each place whether it reaches the service, and the
[dashboard and the alert rules](prometheus-grafana.md) use it.

**A place that stops reporting** doesn't count until it is back. If no place reports, the service is "unknown".

## Good to know

- Each place checks on the service's interval. Three places are three visits to your site every 30 seconds.
- The response times and the history come from the first place while it agrees with most of the others, and from another one when it
  doesn't. More places therefore don't make the database grow.
- [Headers](checks.md#what-a-good-answer-looks-like) of a check, such as a login, go to every place that does
  it. Only use servers that you trust with them.
- A name such as `shop.internal` or a private address has to be reachable from every place that you tick.
- Containers and scheduled jobs have one place.
- Agents from 1.0 on can be places. [Pings](checks.md#pings) need 1.1.
