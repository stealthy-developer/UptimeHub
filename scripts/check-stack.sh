#!/usr/bin/env bash
# Checks a running demo stack (`make demo`) the way a visitor would see it:
# the master serves the pages, keeps private things private, and checks a new
# service itself, without an agent.
#
#   ./scripts/check-stack.sh http://localhost:8080
set -euo pipefail
base="${1:-http://localhost:8080}"
fail() { echo "::error::$1"; exit 1; }

for i in $(seq 1 90); do
  curl -fsS "$base/readyz" > /dev/null 2>&1 && break
  [ "$i" -lt 90 ] || fail "the master did not become ready"
  sleep 2
done

echo "── Pages"
for path in / /admin /admin/login /admin/services /admin/services/detail; do
  curl -fsS "$base$path" | grep -q '<title>UptimeHub' || fail "$path is not a page"
  echo "$path"
done
script=$(curl -fsS "$base/" | grep -oE '/_next/static/[^"]+\.js' | head -1)
curl -fsS -o /dev/null -D - -H 'Accept-Encoding: gzip' "$base$script" | tr -d '\r' | grep -iE '^(content-encoding|cache-control):' | tee /tmp/script-headers
grep -qi 'content-encoding: gzip' /tmp/script-headers || fail "scripts are not sent compressed"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/no-such-page")" = 404 ] || fail "an unknown page must be a 404"
curl -fsS -o /dev/null -D - "$base/admin" | tr -d '\r' > /tmp/page-headers
grep -qiE "^content-security-policy: .*script-src 'self' 'sha256-.*frame-ancestors 'none'" /tmp/page-headers || fail "admin pages may run any script"
echo "$(grep -i '^content-security-policy:' /tmp/page-headers | wc -c) bytes of policy"
old="/admin/services/3f0c2a4e-9d1b-4c58-8a77-0123456789ab"
curl -s -o /dev/null -w '%{redirect_url}' "$base$old" | grep -q '/admin/services/detail?id=3f0c2a4e' || fail "links in older alerts are broken"

echo "── Metrics stay private behind a proxy"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/metrics")" = 200 ] || fail "/metrics must work directly"
[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Forwarded-For: 203.0.113.9' "$base/metrics")" = 403 ] || fail "/metrics must be refused through a proxy"

echo "── A service checked by the master itself"
login() {
  curl -fsS "$base/api/admin/login" -H 'Content-Type: application/json' -H 'Origin: http://an-address-nobody-listed.example' \
    -d '{"email":"admin@uptimehub.local","password":"admin123"}' | jq -r .token
}
for i in $(seq 1 60); do token=$(login 2> /dev/null) && break; sleep 2; done
[ -n "${token:-}" ] || fail "could not sign in"
api() { curl -fsS -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$@"; }

for i in $(seq 1 30); do
  agent=$(api "$base/api/admin/agents" | jq -r '.[] | select(.built_in) | .id')
  [ -n "$agent" ] && break
  sleep 2
done
[ -n "$agent" ] || fail "there is no built-in agent"
# The master checks its own health page
id=$(api "$base/api/admin/services" -d "{\"name\":\"UptimeHub itself\",\"type\":\"http\",\"url\":\"http://localhost:8080/livez\",\"agent_id\":\"$agent\",\"check_interval\":5}" | jq -r .id)
for i in $(seq 1 30); do
  status=$(api "$base/api/admin/services/$id" | jq -r .service.status)
  [ "$status" = up ] && break
  sleep 1
done
[ "$status" = up ] || fail "the new service is $status after 30 seconds"
echo "up after about $i seconds"
api -X DELETE "$base/api/admin/services/$id" > /dev/null
