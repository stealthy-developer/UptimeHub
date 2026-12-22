#!/usr/bin/env bash
# Keeps UptimeHub light: runs it with 100 services checked every 30 seconds by
# the master itself, prints what its containers use, and fails when they need
# more than the limits below. Needs Docker on Linux with cgroup v2.
#
#   ./scripts/check-footprint.sh sqlite     # one container
#   ./scripts/check-footprint.sh postgres   # the master and PostgreSQL
set -euo pipefail
cd "$(dirname "$0")/.."
data="${1:-sqlite}"
if [ "$data" = postgres ]; then
  containers="master postgres"
  file=deploy/docker/compose.yaml
  max_memory_mb=80 # together
else
  containers="uptimehub"
  file=deploy/docker/compose.containers.yaml
  max_memory_mb=30
  # Copying the status page every minute is part of what is measured
  export STATUS_COPY_TO=/data
fi
main="${containers%% *}"
max_image_mb=60   # the master's image, unpacked
services=100
measure=120       # seconds

base=http://localhost:18081
export JWT_SECRET=footprint-test-footprint-test-footprint DB_PASSWORD=footprint UPTIMEHUB_VERSION=footprint UPTIMEHUB_PORT=18081
compose() { docker compose -p uh-footprint -f "$file" "$@"; }
cleanup() { docker rm -f uh-footprint-target > /dev/null 2>&1 || true; compose down -v > /dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

docker build -q -t ghcr.io/stealthy-developer/uptimehub-master:footprint -f master/Dockerfile .
compose up -d --pull missing "$main" 2> /dev/null
for i in $(seq 1 60); do curl -fsS "$base/readyz" > /dev/null 2>&1 && break; sleep 1; done
docker run -d --name uh-footprint-target --network uh-footprint_default nginx:alpine > /dev/null

# The setup is for production, so the password is the one from the log
password=$(compose logs "$main" | grep -i "generated admin password" | grep -oE '[0-9a-f]{16,}' | tail -1)
token=$(curl -fsS "$base/api/admin/login" -H 'Content-Type: application/json' -d "{\"email\":\"admin@uptimehub.local\",\"password\":\"$password\"}" | jq -r .token)
api() { curl -fsS -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$@"; }
for i in $(seq 1 30); do
  agent=$(api "$base/api/admin/agents" | jq -r '.[] | select(.built_in) | .id')
  [ -n "$agent" ] && break
  sleep 1
done
for i in $(seq 1 "$services"); do
  api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"service $i\",\"type\":\"http\",\"url\":\"http://uh-footprint-target/?$i\",\"agent_id\":\"$agent\",\"check_interval\":30,\"is_public\":true}"
done
sleep 60
up=$(curl -fsS "$base/api/status" | jq '[.[] | select(.status == "up")] | length')
[ "$up" = "$services" ] || { echo "::error::only $up of $services services are up"; compose logs --tail 40 "$main"; exit 1; }
# As with visitors around
for path in / /admin/login /api/status; do curl -fsS -o /dev/null -w "$path answered in %{time_total}s\n" "$base$path"; done

if [ "$data" = sqlite ]; then
  copy=$(api "$base/api/admin/status-copy" | jq -c '{bytes, problem}')
  echo "copy of the status page: $copy"
  jq -e '.bytes > 0 and .problem == ""' <<< "$copy" > /dev/null || { echo "::error::the status page is not copied"; exit 1; }
fi

stat_dir() { echo "/sys/fs/cgroup/system.slice/docker-$(compose ps -q --no-trunc "$1").scope"; }
cpu() { awk '/^usage_usec/ {print $2}' "$(stat_dir "$1")/cpu.stat"; }
memory() { awk '$1 == "anon" || $1 == "shmem" {sum += $2} END {printf "%.1f", sum / 1e6}' "$(stat_dir "$1")/memory.stat"; }
declare -A before
for c in $containers; do before[$c]=$(cpu "$c"); done
sleep "$measure"
total=0
for c in $containers; do
  share=$(awk -v a="$(cpu $c)" -v b="${before[$c]}" -v s="$measure" 'BEGIN {printf "%.2f", (a - b) / s / 1e4}')
  mb=$(memory $c)
  total=$(awk -v a="$total" -v b="$mb" 'BEGIN {printf "%.1f", a + b}')
  echo "$c: $mb MB of memory, $share% of one CPU core"
done
image=$(docker image inspect -f '{{.Size}}' ghcr.io/stealthy-developer/uptimehub-master:footprint | awk '{printf "%.0f", $1 / 1e6}')
echo "$data, together: $total MB for $services services; image: $image MB"
awk -v t="$total" -v m="$max_memory_mb" 'BEGIN {exit !(t <= m)}' || { echo "::error::$total MB is more than $max_memory_mb MB"; exit 1; }
[ "$image" -le "$max_image_mb" ] || { echo "::error::the image is $image MB, more than $max_image_mb MB"; exit 1; }
