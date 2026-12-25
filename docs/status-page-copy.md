# A copy of the status page

When the server that runs UptimeHub is down, so is the status page on it, just when
people want to read it. UptimeHub can keep a copy somewhere else: in the cloud
storage of any provider, or in a folder. It is one small page in [the language of the
reader](languages.md), renewed every minute, and it stays readable when your server isn't.

![A copy of the status page 20 minutes after the server went down. It says that it is out of date, and since when](images/status-copy-old.png)

The copy knows its own age. When it hasn't been renewed for 5 minutes, it says
that it is out of date and since when, and "Status Unknown" takes the
place of "All Systems Operational". Below that, people see how things were.

Readers see it in the language of their browser, here in Urdu:

![The same copy in Urdu, from right to left](images/status-copy-ur.png)

It is off until you set it up.

## Set it up

You need a bucket at a storage service that speaks the S3 protocol, which most do,
and a key that may write to it. Keep it with **another provider than your server**,
or at least in another data center.

```bash
docker run -d --name uptimehub --restart unless-stopped \
  -p 8080:8080 -v uptimehub:/data \
  -e STATUS_COPY_TO=s3://my-status-page \
  -e STATUS_COPY_ENDPOINT=https://<account>.r2.cloudflarestorage.com \
  -e STATUS_COPY_ACCESS_KEY_ID=... \
  -e STATUS_COPY_SECRET_ACCESS_KEY=... \
  -e STATUS_COPY_URL=https://status.example.com/index.html \
  ghcr.io/stealthy-developer/uptimehub-master:latest
```

With one of the Compose files, put the same settings in `.env`. With Helm:

```bash
helm upgrade uptimehub ./deploy/helm/uptimehub -n uptimehub --reuse-values \
  --set master.statusCopy.to=s3://my-status-page \
  --set master.statusCopy.endpoint=https://<account>.r2.cloudflarestorage.com \
  --set master.statusCopy.accessKeyId=... \
  --set master.statusCopy.secretAccessKey=... \
  --set master.statusCopy.url=https://status.example.com/index.html
```

Then open **Admin → Status page**. It says when the last copy was made, or what is
wrong, and has a button to copy right away.

| Setting | Default | |
|---------|---------|---|
| `STATUS_COPY_TO` | empty: no copy | `s3://bucket`, `s3://bucket/folder` or `s3://bucket/page.html`. Or the full path of a folder, see below |
| `STATUS_COPY_ENDPOINT` | Amazon S3 | The address of the storage service, without the bucket |
| `STATUS_COPY_REGION` | `us-east-1` | See the next table |
| `STATUS_COPY_ACCESS_KEY_ID`, `STATUS_COPY_SECRET_ACCESS_KEY` | empty | The key. It only needs to write this one file |
| `STATUS_COPY_URL` | empty | Where people open the copy. The status page then links to it, and UptimeHub looks every hour whether it can be read there |
| `STATUS_COPY_INTERVAL` | `60` | Seconds between two copies, 10 or more |

| Storage | Endpoint | Region |
|---------|----------|--------|
| Amazon S3 | leave empty | the bucket's |
| Cloudflare R2 | `https://<account>.r2.cloudflarestorage.com` | leave empty |
| Backblaze B2 | `https://s3.<region>.backblazeb2.com` | the one in the endpoint |
| Google Cloud Storage, with an HMAC key | `https://storage.googleapis.com` | leave empty |
| SeaweedFS, Garage, MinIO and others | its address | leave empty, or what it is set to |

UptimeHub's own tests run against SeaweedFS. The other lines come from the providers'
documentation. If yours needs something else, please open an issue.

### Let people read it

The bucket, or the one file in it, must be open to everybody, and is best reached at
an address of your own with https. How to do that depends on the provider:

- **Cloudflare R2:** connect a domain to the bucket. The `r2.dev` address is only
  meant for trying things out and is limited. R2 shows nothing at `/`, so give out
  the address with `/index.html`, or add a rule that rewrites `/` to it.
- **Amazon S3:** put CloudFront in front, with `index.html` as its default root
  object. The website address of a bucket itself has no https.

This is all the key has to be allowed on Amazon S3:

```json
{
  "Version": "2012-10-17",
  "Statement": [{ "Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::my-status-page/index.html" }]
}
```

### Which address to give out

People can only use the copy if they know its address, and they won't learn it from a
server that is down. So either

- **give out the copy's address as your status page.** It is a minute behind at most.
  Your own UptimeHub then needs no public address at all; or
- keep giving out your own, and set `STATUS_COPY_URL`. The status page then links
  to the copy in its last lines, for those who looked before.

### In a folder

`STATUS_COPY_TO=/copy` writes `/copy/index.html` instead. That helps when the folder
is a share on another machine, or when something else sends it on (rsync, Syncthing,
`rclone`). A folder on the same server goes down with it. In a container, mount
the folder and let user 65532 write to it:

```bash
docker run ... -v /mnt/share/status:/copy -e STATUS_COPY_TO=/copy ...
```

## What is in it

![The whole copy, while the server is up](images/status-copy.png)

What the public status page shows, and nothing else: the public services with their
90 days, open incidents, the last 10 resolved ones, planned maintenance, and your
name, logo and color. Private services, addresses, reasons of failures, and the
address of your UptimeHub are not in it. The page loads nothing from anywhere, so nobody
else learns who reads it.

- **A service that you make private** is gone from the copy a minute later, as
  long as copying works.
- **Keep versioning off** for the bucket. It would keep every copy ever made, also
  with services that are private by now.
- **When you turn the copy off,** the last one stays where it is. Delete it there.

One copy every minute is about 43,000 writes a month, of one file of 30 to 90 KB plus your logo. If your
provider's price for writes matters to you, make the interval longer. The page calls
itself out of date after three intervals then, if that is more than 5 minutes.

## When copying fails

The last copy stays, and tells its readers that it is old. After 15 minutes your alert channels get a
message, and one more when it works again. **Admin → Status page** and the
master's log say what is wrong:

| It says | Look at |
|---------|---------|
| `SignatureDoesNotMatch` | The secret key; also a space or line break at its end |
| `AccessDenied` | Whether the key may write to this bucket |
| `AuthorizationHeaderMalformed`, `PermanentRedirect` | The region |
| `RequestTimeTooSkewed` | The clock of your server |
| "open to everybody?" | The copy is there, but people can't read it |
| "another page, not the copy" | `STATUS_COPY_URL`, often `/index.html` is missing |

With Prometheus, `uptimehub_status_copy_timestamp_seconds` is the time of the last
copy, and the [alert rules](prometheus-grafana.md) have `UptimeHubStatusCopyOld`.

Nobody is told that the server itself is down by a copy. For that, let something
outside watch it: another UptimeHub, or Prometheus with `UptimeHubDown`.
