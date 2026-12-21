#!/usr/bin/env python3
"""Check that docs/openapi.yaml documents exactly the routes in the master.

Reads route registrations (r.GET(...), group.POST(...), x := y.Group(...))
from master/cmd/server/main.go and compares them with the spec's paths.
Exits non-zero and prints the differences when they disagree.
"""
import re
import sys

import yaml

MAIN = "master/cmd/server/main.go"
SPEC = "docs/openapi.yaml"

src = open(MAIN, encoding="utf-8").read()
prefix = {"r": ""}
routes = set()
group_re = re.compile(r'(\w+)\s*:?=\s*(\w+)\.Group\("([^"]*)"\)')
route_re = re.compile(r'\b(\w+)\.(GET|POST|PUT|PATCH|DELETE)\("([^"]*)"')
for line in src.splitlines():
    g = group_re.search(line)
    if g:
        var, parent, path = g.groups()
        prefix[var] = prefix.get(parent, "") + path
        continue
    m = route_re.search(line)
    if m:
        var, method, path = m.groups()
        if var not in prefix:
            print(f"unknown router variable {var!r} in: {line.strip()}")
            sys.exit(2)
        full = re.sub(r":(\w+)", r"{\1}", prefix[var] + path)
        routes.add((method.lower(), full))

spec = yaml.safe_load(open(SPEC, encoding="utf-8"))
documented = set()
for path, item in spec.get("paths", {}).items():
    for method in ("get", "post", "put", "patch", "delete"):
        if method in item:
            documented.add((method, path))

missing = sorted(routes - documented)
extra = sorted(documented - routes)
for m, p in missing:
    print(f"not in {SPEC}: {m.upper()} {p}")
for m, p in extra:
    print(f"in {SPEC} but not served: {m.upper()} {p}")
if missing or extra:
    sys.exit(1)
print(f"OK: {len(routes)} routes documented")
