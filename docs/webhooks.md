# Webhook alerts

A channel of the type **Webhook** sends every alert as JSON in a `POST` to an address of yours, for programs that
UptimeHub has no channel for. Add it under **Admin → Alerts** or [in the file](config-file.md#alerts).

```json
{
  "id": "5f0c1a52-6f0e-4b7c-9f35-0d9b1f1f0a11",
  "title": "Shop is experiencing issues",
  "description": "Automated incident: Shop is responding with an error",
  "status": "investigating",
  "severity": "major",
  "cause": "HTTP 503 Service Unavailable",
  "url": "https://status.example.com/admin/services/detail?id=...",
  "started_at": "2026-12-24T15:04:05Z",
  "failing_since": "2026-12-24T15:03:12Z",
  "resolved_at": null,
  "service": { "id": "...", "name": "Shop", "status": "down", "group": "Customers" },
  "outage_id": "5f0c1a52-6f0e-4b7c-9f35-0d9b1f1f0a11",
  "changes": [
    { "kind": "version", "summary": "New version: shop:1 → shop:2", "happened_at": "2026-12-24T15:01:00Z" }
  ]
}
```

| Field | |
|-------|---|
| `id` | The incident. The message that it is over has the same one. Warnings without an incident have an `id` of their own |
| `description` | The kind of problem in one sentence, for people. Its words can change, so let programs read `cause` and `status` |
| `status` | `resolved` when it is over; `investigating`, `identified` or `monitoring` before. Also in the header `X-UptimeHub-Event` |
| `severity` | `minor`, `major` or `critical` |
| `cause` | Why the check failed, when that is known |
| `url` | The page about it in the admin, with `PUBLIC_URL` |
| `started_at` | When the incident was opened, which is after several failed checks |
| `failing_since` | When the checks began to fail. The alerts for people count from here how long it was down |
| `resolved_at` | `null` until it is over |
| `service` | Left out when the alert isn't about one service, such as an agent that stopped reporting |
| `outage_id` | The same for services that failed together. People get one message about those, and a webhook one for each |
| `changes` | What happened to the service [just before](architecture.md#what-changed-before-an-outage), newest first |
| `drill` | `true` for a fire drill: nothing is wrong |

Fields without a value are left out, except `resolved_at`. New ones can come with any version.

That somebody [is on it](operations.md#who-looks-after-an-outage), or that nobody is, is news for people, and isn't sent to webhooks.

**Your answer:** any status from 200 to 299 means that the message arrived. Otherwise UptimeHub sends it again after
10 seconds, 1 minute and 5 minutes. One that comes late can arrive after a newer one, so go by the times in it. The last alerts and what became of them are under **Admin → Alerts**.

**Is it really UptimeHub?** Give the channel a header that nobody else knows, and check it on your side. The form doesn't ask
for headers yet; the [file](config-file.md#alerts) and the API take them:

```yaml
alerts:
  - name: Tickets
    type: webhook
    config:
      url: https://tickets.example.com/hook
      headers: { Authorization: "Bearer ${TICKETS_TOKEN}" }
```
