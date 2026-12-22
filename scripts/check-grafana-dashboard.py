#!/usr/bin/env python3
"""Run every query of the Grafana dashboard against a live Prometheus.

    scripts/check-grafana-dashboard.py http://localhost:9090

Fails when Prometheus rejects a query, or when a query finds nothing although
UptimeHub has demo data (queries that only match problems may be empty).
Needs only the standard library.
"""
import json
import sys
import urllib.error
import urllib.parse
import urllib.request

DASHBOARD = "deploy/helm/uptimehub/files/grafana-dashboard.json"
base = sys.argv[1].rstrip("/") if len(sys.argv) > 1 else "http://localhost:9090"


def query(expr):
    url = f"{base}/api/v1/query?" + urllib.parse.urlencode({"query": expr})
    try:
        with urllib.request.urlopen(url, timeout=30) as res:
            return json.load(res)
    except urllib.error.HTTPError as err:
        return json.load(err)


failed = 0
for panel in json.load(open(DASHBOARD, encoding="utf-8"))["panels"]:
    for target in panel["targets"]:
        expr = target["expr"].replace("$group", ".*").replace("$agent", ".*")
        answer = query(expr)
        found = len(answer.get("data", {}).get("result", []))
        ok = answer["status"] == "success" and found > 0
        print(f"{'ok  ' if ok else 'FAIL'} {panel['title']} [{target['refId']}]: {found} series {answer.get('error', '')}")
        failed += not ok
if failed:
    sys.exit(f"{failed} dashboard queries failed")
