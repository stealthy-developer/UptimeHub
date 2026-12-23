# Benchmarks

What UptimeHub 0.8.0 needs, and how fast it is. [`scripts/benchmark.sh`](../scripts/benchmark.sh)
measures all of this with the published images, on any Linux machine with
Docker. To run it on GitHub, start the **Benchmark** workflow by hand.

Measured on December 23, 2026 on GitHub Actions runners (`ubuntu-latest`, 4 cores).
Every part ran twice, apart from Uptime Kuma, which ran once. The tables show the
result that is worse for UptimeHub.

## Next to other tools

100 services over HTTP every 30 seconds, one container each, data in SQLite.
Memory is the median over 5 minutes, 2 minutes after the start.

![Memory while watching 100 services: UptimeHub 12 MB, Gatus 16 MB, Uptime Kuma 129 MB](images/benchmark-memory.png)

| | Download | Answers after | Memory | One CPU core |
|---|---|---|---|---|
| UptimeHub 0.8.0 | 14 MB | 0.4 s | 11.8 MB | 0.38% |
| Gatus 5.38.0 | 26 MB | 0.2 s | 16.0 MB | 0.30% |
| Uptime Kuma 2.5.13 | 619 MB | 1.4 s | 129 MB | 1.1% |

Uptime Kuma can check many more kinds of things, and its standard image brings a
browser and a database server for that. This is about size, not about which tool is better.

## More services

UptimeHub alone, one container, data in SQLite, a check every 30 seconds.

| Services | Memory | One CPU core | `/api/status` |
|---|---|---|---|
| 10 | 9.7 MB | 0.2% | 1.3 ms |
| 100 | 12.0 MB | 0.4% | 2.4 ms |
| 500 | 17.6 MB | 0.9% | 6.2 ms |
| 1,000 | 23.0 MB | 1.9% | 11.5 ms |

With PostgreSQL next to it, 100 services take about 50 MB together. For more than
a few hundred services we suggest PostgreSQL: these tests ran for minutes, not
months.

## From an outage to the alert

Default settings: a check every 30 seconds, and 3 failures in a row. A container
was stopped 20 times at random moments.

| Fastest | Half within | Slowest |
|---|---|---|
| 32 s | 45 s | 63 s |

20 services that stop at the same moment: one message on a channel for people, after
60 seconds.

## Visitors

100 services on the status page, 50 visitors at a time, 20,000 requests each. The
visitors ran on the same machine.

| | Requests per second | Half within | 99% within | Failed |
|---|---|---|---|---|
| `/` | 28,660 | 1 ms | 9 ms | 0 |
| `/api/status` | 1,677 | 26 ms | 84 ms | 0 |

Memory went from 11 to 21 MB while they were there.
