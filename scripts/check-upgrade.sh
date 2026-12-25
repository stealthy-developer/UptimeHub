#!/usr/bin/env bash
# Upgrades an install from a released version to this checkout and back, on a
# database with 90 days of checks, and compares what is recorded before and
# after. Needs Docker; uses its own containers and removes them.
#
#   ./scripts/check-upgrade.sh 0.1.1
set -euo pipefail
cd "$(dirname "$0")/.."
old_image="ghcr.io/stealthy-developer/uptimehub-master:${1:?the version to upgrade from}"
new_image="uptimehub-master:upgrade-test"
port=18080

cleanup() { docker rm -f uh-upgrade-master uh-upgrade-db > /dev/null 2>&1 || true; docker network rm uh-upgrade > /dev/null 2>&1 || true; }
fail() { echo "::error::$1"; docker logs --tail 40 uh-upgrade-master || true; exit 1; }
sql() { docker exec -i uh-upgrade-db psql -U postgres -v ON_ERROR_STOP=1 -qAt "$@"; }
start() {
  docker rm -f uh-upgrade-master > /dev/null 2>&1 || true
  docker run -d --name uh-upgrade-master --network uh-upgrade -p "$port:8080" \
    -e APP_ENV=development -e DB_HOST=uh-upgrade-db -e DB_USER=postgres -e DB_PASSWORD=test -e DB_NAME=postgres "$1" > /dev/null
  for i in $(seq 1 60); do
    curl -fsS "http://localhost:$port/readyz" > /dev/null 2>&1 && return
    sleep 1
  done
  fail "$1 did not become ready"
}
wait_for_log() {
  for i in $(seq 1 120); do
    # Not a pipe: grep stops at the first match, and "docker logs" failing to write the rest would count as no match
    grep -q "$1" < <(docker logs uh-upgrade-master 2>&1) && return
    sleep 1
  done
  fail "no \"$1\" in the log"
}
daily="SELECT md5(string_agg(service_id::text || period_start || uptime_pct, ',' ORDER BY service_id, period_start))
       FROM uptime_aggregations WHERE period_type = 'daily' AND period_start < current_date - 1"

# Versions from 0.3.0 on have summaries already
sums() { [ -n "$(sql -c "SELECT to_regclass('check_summaries')")" ]; }
checks() {
  sql -c "SELECT sum(c), sum(f), sum(t), max(m) FROM (
    SELECT count(*) c, count(*) FILTER (WHERE NOT is_up) f, sum(response_time) FILTER (WHERE is_up) t, max(response_time) FILTER (WHERE is_up) m FROM check_results
    $(sums && echo 'UNION ALL SELECT sum(checks), sum(failures), sum(total_ms), max(max_ms) FROM check_summaries')) every"
}

trap cleanup EXIT
cleanup
docker build -q -t "$new_image" -f master/Dockerfile .
docker network create uh-upgrade > /dev/null
docker run -d --name uh-upgrade-db --network uh-upgrade -e POSTGRES_PASSWORD=test postgres:16-alpine > /dev/null
until docker exec uh-upgrade-db pg_isready -h 127.0.0.1 -U postgres > /dev/null 2>&1; do sleep 1; done

echo "── ${1}, with 90 days of checks every 30 seconds"
start "$old_image"
sql << 'SQL'
INSERT INTO services (id, name, url, is_public, created_at)
SELECT ('00000000-0000-0000-0000-00000000000' || i)::uuid, 'service ' || i, 'http://127.0.0.1:1', true, now() - interval '100 days' FROM generate_series(1, 3) i;
INSERT INTO check_results (service_id, agent_id, status_code, response_time, is_up, checked_at, created_at)
SELECT s.id, gen_random_uuid(), CASE WHEN up THEN 200 ELSE 503 END, 20 + n % 60, up, at, at
FROM services s, generate_series(0, 88 * 2880 - 1) n,
     LATERAL (SELECT current_date - 88 + n * interval '30 seconds' AS at) t,
     LATERAL (SELECT NOT (at::date = current_date - 20 AND at::time BETWEEN '10:00' AND '10:59:59') AS up) u;
SQL
start "$old_image" # works out the daily uptime of all those days
wait_for_log "Uptime history rebuilt"
told="Summed up the checks"
if sums; then wait_for_log "$told"; told="Uptime history rebuilt"; fi
before=$(checks)
uptime=$(sql -c "$daily")
size=$(sql -c "SELECT pg_total_relation_size('check_results')")

echo "── this version"
start "$new_image"
wait_for_log "$told"
[ "$(sql -c "SELECT count(*) FROM check_results WHERE checked_at < current_date - 7")" = 0 ] || fail "old results are left"
[ "$(sql -c "SELECT count(*) FROM check_results WHERE checked_at >= current_date - 7 AND checked_at < current_date")" = $((3 * 7 * 2880)) ] || fail "the last 7 days are not complete"
after=$(checks)
echo "checks|failures|total ms|slowest: $before before, $after after"
[ "$before" = "$after" ] || fail "checks were lost or counted twice"
[ "$uptime" = "$(sql -c "$daily")" ] || fail "the uptime of past days changed"
[ "$(sql -c "SELECT count(*) FROM services WHERE agent_id IS NOT NULL")" = 0 ] || fail "services were assigned without asking"
sql -c "VACUUM FULL check_results" -c "VACUUM FULL check_summaries"
echo "storage per service: $((size / 3 / 1000000)) MB before, $(sql -c "SELECT round((pg_total_relation_size('check_results') + pg_total_relation_size('check_summaries')) / 3e6, 1)") MB after"

echo "── back to ${1}"
start "$old_image"
wait_for_log "Uptime history rebuilt"
[ "$(curl -fsS "http://localhost:$port/api/status" | jq length)" = 3 ] || fail "the status page is empty"
[ "$uptime" = "$(sql -c "$daily")" ] || fail "going back changed the uptime of past days"
token=$(curl -fsS "http://localhost:$port/api/admin/login" -H 'Content-Type: application/json' -d '{"email":"admin@uptimehub.local","password":"admin123"}' | jq -r .token)
curl -fsS -o /dev/null "http://localhost:$port/api/admin/services" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -d '{"name":"added after going back","type":"http","url":"http://127.0.0.1:1"}' || fail "no service can be added after going back"
echo "all good"
