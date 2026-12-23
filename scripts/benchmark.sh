#!/usr/bin/env bash
# Measures UptimeHub the way its users would meet it, with published images.
# Every number in an article or in the docs should come from here, so that
# anybody can repeat it. Needs Docker on Linux with cgroup v2, jq and Python 3.
#
#   ./scripts/benchmark.sh compare   # size, start and memory next to Uptime Kuma and Gatus
#   ./scripts/benchmark.sh scale     # memory and CPU with 10 to 1000 services
#   ./scripts/benchmark.sh alert     # from "it stopped" to the alert, and 20 services at once
#   ./scripts/benchmark.sh traffic   # the status page with many visitors
#
# Other versions: UPTIMEHUB=image:tag KUMA=image:tag GATUS=image:tag
set -euo pipefail
cd "$(dirname "$0")"
UPTIMEHUB=${UPTIMEHUB:-ghcr.io/stealthy-developer/uptimehub-master:0.8.0}
KUMA=${KUMA:-louislam/uptime-kuma:2.5.13}
GATUS=${GATUS:-ghcr.io/twin/gatus:v5.38.0}
SETTLE=${SETTLE:-120}   # seconds before measuring
MEASURE=${MEASURE:-300} # seconds of measuring
ROUNDS=${ROUNDS:-10}    # outages to time

net=uh-bench tool=uh-bench-tool target=uh-bench-target port=18090
tmp=$(mktemp -d)
summary=${GITHUB_STEP_SUMMARY:-/dev/null}
say() { echo "$*" | tee -a "$summary"; }
fail() { echo "::error::$1"; docker logs --tail 40 $tool 2>&1 || true; exit 1; }
cleanup() {
  docker rm -f $tool $target > /dev/null 2>&1 || true
  docker volume rm uh-bench-data > /dev/null 2>&1 || true
  docker network rm $net > /dev/null 2>&1 || true
  [ -z "${inbox:-}" ] || kill "$inbox" 2> /dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT
docker rm -f $tool $target > /dev/null 2>&1 || true
docker network create $net > /dev/null

now() { date +%s%3N; } # milliseconds
wait_http() { # URL
  for i in $(seq 1 1200); do curl -fsS -o /dev/null -m 2 "$1" 2> /dev/null && return; sleep 0.05; done
  return 1
}
median() { sort -n | awk '{v[NR] = $1} END {print (NR % 2) ? v[(NR + 1) / 2] : (v[NR / 2] + v[NR / 2 + 1]) / 2}'; }
fresh() { docker rm -f $tool > /dev/null 2>&1 || true; docker volume rm uh-bench-data > /dev/null 2>&1 || true; }

# What the container itself uses: its processes' own and shared memory,
# without the files that the kernel keeps in memory for it
group() { echo "/sys/fs/cgroup/system.slice/docker-$(docker inspect -f '{{.Id}}' $tool).scope"; }
memory() { awk '$1 == "anon" || $1 == "shmem" {sum += $2} END {printf "%.1f", sum / 1e6}' "$(group)/memory.stat"; }
cpu() { awk '/^usage_usec/ {print $2}' "$(group)/cpu.stat"; }
requests() { docker logs $target 2>/dev/null | wc -l; }

# Sets mb (the median of a value every 10 seconds), share (of one core) and
# rate (requests that reached the target per second)
measure() {
  local before asked start end
  before=$(cpu) asked=$(requests) start=$(now)
  : > "$tmp/memory"
  for i in $(seq 1 $((MEASURE / 10))); do sleep 10; echo "$(memory)" >> "$tmp/memory"; done
  end=$(now)
  mb=$(median < "$tmp/memory")
  share=$(awk -v a="$(cpu)" -v b="$before" -v ms=$((end - start)) 'BEGIN {printf "%.2f", (a - b) / ms / 10}')
  rate=$(awk -v a="$(requests)" -v b="$asked" -v ms=$((end - start)) 'BEGIN {printf "%.2f", (a - b) / ms * 1000}')
}

# What `docker pull` downloads for amd64, in MB
download() {
  local digest
  digest=$(docker buildx imagetools inspect --raw "$1" | jq -r '.manifests[]? | select(.platform.architecture == "amd64" and .platform.os == "linux") | .digest' | head -1)
  docker buildx imagetools inspect --raw "${1%:*}${digest:+@$digest}" | jq '[.layers[].size] | add / 1e6 * 10 | round / 10'
}

start_target() { docker run -d --name $target --network $net nginx:alpine > /dev/null; }

# ── UptimeHub
start_uptimehub() {
  docker run -d --name $tool --network $net --add-host host.docker.internal:host-gateway -v uh-bench-data:/data \
    -e ADMIN_PASSWORD=correct-horse-1 -p $port:8080 "$UPTIMEHUB" > /dev/null
}
sign_in() {
  token=$(curl -fsS "$base/api/admin/login" -H 'Content-Type: application/json' -d '{"email":"admin@uptimehub.local","password":"correct-horse-1"}' | jq -r .token)
  for i in $(seq 1 30); do
    agent=$(api "$base/api/admin/agents" | jq -r '.[] | select(.built_in) | .id')
    [ -n "$agent" ] && return
    sleep 1
  done
  fail "there is no built-in agent"
}
api() { curl -fsS -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$@"; }
add_service() { # name, URL
  api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"$1\",\"type\":\"http\",\"url\":\"$2\",\"agent_id\":\"$agent\",\"check_interval\":30,\"is_public\":true}"
}
count() { curl -fsS "$base/api/status" | jq --arg s "$1" '[.[] | select(.status == $s)] | length'; }
wait_count() { # status, how many, seconds
  for i in $(seq 1 "$3"); do [ "$(count "$1")" = "$2" ] && return; sleep 1; done
  fail "$(count "$1") services are $1, not $2"
}
base=http://localhost:$port

# ── Uptime Kuma, over the same socket that its web pages use
start_kuma() {
  docker run -d --name $tool --network $net -v uh-bench-data:/app/data -e UPTIME_KUMA_DB_TYPE=sqlite -p $port:3001 "$KUMA" > /dev/null
}
fill_kuma() {
  docker exec -i -w /app $tool node - "$1" "http://$target" << 'JS'
const { io } = require("/app/node_modules/socket.io-client");
const [count, url] = [Number(process.argv[2]), process.argv[3]];
const socket = io("http://localhost:3001", { transports: ["websocket"] });
const ask = (...args) => new Promise((ok, no) => socket.timeout(20000).emit(...args, (late, answer) =>
  late || !answer.ok ? no(late || new Error(answer.msg)) : ok(answer)));
socket.on("connect", async () => {
  try {
    await new Promise((ok) => setTimeout(ok, 3000)); // it begins to listen a moment after it connects
    await ask("setup", "admin", "correct-horse-1");
    await ask("login", { username: "admin", password: "correct-horse-1" });
    for (let i = 1; i <= count; i++) {
      await ask("add", {
        type: "http", name: `service ${i}`, url: `${url}/?${i}`, method: "GET", interval: 30, retryInterval: 30,
        timeout: 24, maxretries: 0, resendInterval: 0, maxredirects: 10, accepted_statuscodes: ["200-299"],
        notificationIDList: {}, conditions: [], kafkaProducerBrokers: [], rabbitmqNodes: [],
        kafkaProducerSaslOptions: { mechanism: "None" }, domainExpiryNotification: false,
      });
    }
    process.exit(0);
  } catch (e) { console.error(e); process.exit(1); }
});
JS
}

# ── Gatus, with its data in a file as well
start_gatus() { # how many endpoints
  {
    printf 'storage: {type: sqlite, path: /data/data.db}\nendpoints:\n'
    for i in $(seq 1 "$1"); do printf '  - {name: service-%s, url: "http://%s/?%s", interval: 30s, conditions: ["[STATUS] == 200"]}\n' "$i" $target "$i"; done
  } > "$tmp/gatus.yaml"
  chmod -R a+rX "$tmp"
  docker run -d --name $tool --network $net -v uh-bench-data:/data -v "$tmp/gatus.yaml:/config/config.yaml:ro" -p $port:8080 "$GATUS" > /dev/null
}

# The address that answers once the tool itself is there. While Uptime Kuma
# prepares its database, another small server answers for it
page() { case $1 in kuma) echo "$base/api/entry-page" ;; *) echo "$base/" ;; esac; }

compare() {
  start_target
  say "### 100 services over HTTP every 30 seconds, one container each, data in SQLite"
  say ""
  say "| | Download | Ready after | Memory | One CPU core | Checks per second |"
  say "|---|---|---|---|---|---|"
  for name in ${TOOLS:-uptimehub gatus kuma}; do
    case $name in uptimehub) image=$UPTIMEHUB ;; gatus) image=$GATUS ;; kuma) image=$KUMA ;; esac
    docker pull -q "$image" > /dev/null
    : > "$tmp/ready"
    for i in 1 2 3 4 5; do
      fresh
      begin=$(now)
      "start_$name" 1
      wait_http "$(page $name)" || fail "$name did not start"
      echo $(($(now) - begin)) >> "$tmp/ready"
    done
    ready=$(median < "$tmp/ready")
    fresh
    "start_$name" 100
    wait_http "$(page $name)" || fail "$name did not start"
    case $name in
      uptimehub) sign_in; for i in $(seq 1 100); do add_service "service $i" "http://$target/?$i"; done ;;
      kuma) sleep 5; fill_kuma 100 || fail "adding monitors failed" ;;
    esac
    sleep "$SETTLE"
    measure
    say "| ${image##*/} | $(download "$image") MB | $ready ms | $mb MB | $share% | $rate |"
  done
}

scale() {
  start_target
  say "### UptimeHub alone, one container, data in SQLite, a check every 30 seconds"
  say ""
  say "| Services | Memory | One CPU core | Checks per second (expected) | /api/status |"
  say "|---|---|---|---|---|"
  for n in ${SERVICES:-10 100 500 1000}; do
    fresh
    start_uptimehub
    wait_http "$base/readyz" || fail "it did not start"
    sign_in
    for i in $(seq 1 "$n"); do add_service "service $i" "http://$target/?$i"; done
    sleep "$SETTLE"
    wait_count up "$n" 60
    measure
    for i in 1 2 3 4 5 6 7 8 9; do curl -fsS -o /dev/null -w '%{time_total}\n' "$base/api/status"; sleep 1; done > "$tmp/times"
    say "| $n | $mb MB | $share% | $rate ($(awk -v n="$n" 'BEGIN {printf "%.2f", n / 30}')) | $(median < "$tmp/times" | awk '{printf "%.1f ms", $1 * 1000}') |"
  done
}

# Writes the time, path and body of every request to $tmp/inbox
start_inbox() {
  python3 -u - "$tmp/inbox" << 'PY' &
import http.server, json, sys, time
class Inbox(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        with open(sys.argv[1], "a") as f:
            f.write(json.dumps({"at": int(time.time() * 1000), "path": self.path, "body": body}) + "\n")
        self.send_response(200); self.end_headers(); self.wfile.write(b"{}")
    def log_message(self, *args): pass
http.server.ThreadingHTTPServer(("0.0.0.0", 18091), Inbox).serve_forever()
PY
  inbox=$!
  touch "$tmp/inbox"
}
messages() { jq -s --arg p "$1" --arg s "$2" '[.[] | select(.path == $p and ($s == "" or .body.status == $s))] | length' "$tmp/inbox"; }

alert() {
  start_target
  start_inbox
  start_uptimehub
  wait_http "$base/readyz" || fail "it did not start"
  sign_in
  api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Program","type":"webhook","enabled":true,"config":{"url":"http://host.docker.internal:18091/webhook"}}'
  add_service shop "http://$target/"
  wait_count up 1 90
  : > "$tmp/noticed"
  for round in $(seq 1 "$ROUNDS"); do
    sleep $((RANDOM % 30 + 5)) # somewhere between two checks
    seen=$(messages /webhook investigating)
    begin=$(now)
    docker kill $target > /dev/null
    for i in $(seq 1 1200); do [ "$(messages /webhook investigating)" -gt "$seen" ] && break; sleep 0.1; done
    [ "$(messages /webhook investigating)" -gt "$seen" ] || { cat "$tmp/inbox"; fail "no alert in round $round"; }
    took=$(jq -s --argjson b "$begin" '[.[] | select(.path == "/webhook" and .body.status == "investigating")] | last | .at - $b' "$tmp/inbox")
    echo "round $round: alert after $took ms"
    echo "$took" >> "$tmp/noticed"
    docker start $target > /dev/null
    wait_count up 1 90
  done
  say "### From a container that stops to the alert: default settings, a check every 30 seconds, 3 failures in a row"
  say ""
  say "$ROUNDS outages: median $(median < "$tmp/noticed" | awk '{printf "%.1f", $1 / 1000}') s, fastest $(sort -n "$tmp/noticed" | head -1 | awk '{printf "%.1f", $1 / 1000}') s, slowest $(sort -n "$tmp/noticed" | tail -1 | awk '{printf "%.1f", $1 / 1000}') s"

  # ntfy is a channel for people, so it gets one message per outage
  api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Phone","type":"ntfy","enabled":true,"config":{"server":"http://host.docker.internal:18091/phone","topic":"alerts"}}'
  for i in $(seq 1 19); do add_service "service $i" "http://$target/?$i"; done
  wait_count up 20 120
  sleep 20
  phone=$(jq -s '[.[] | select(.path | startswith("/phone"))] | length' "$tmp/inbox")
  begin=$(now)
  docker kill $target > /dev/null
  wait_count down 20 180
  sleep 60
  say ""
  say "20 services that stop together: $(($(jq -s '[.[] | select(.path | startswith("/phone"))] | length' "$tmp/inbox") - phone)) message(s) on the phone, the first after $(jq -s --argjson b "$begin" '[.[] | select((.path | startswith("/phone")) and .at >= $b)][0].at - $b | . / 100 | round / 10' "$tmp/inbox") s"
  jq -c 'select(.path | startswith("/phone")) | {at, title: .body.title, message: .body.message}' "$tmp/inbox"
}

traffic() {
  start_target
  start_uptimehub
  wait_http "$base/readyz" || fail "it did not start"
  sign_in
  for i in $(seq 1 100); do add_service "service $i" "http://$target/?$i"; done
  sleep "$SETTLE"
  wait_count up 100 60
  say "### The status page with 100 services, 50 visitors at a time, everything on one machine ($(nproc) cores)"
  say ""
  say "Memory before: $(memory) MB"
  say ""
  say "| | Requests per second | Half within | 99% within | Failed |"
  say "|---|---|---|---|---|"
  for path in / /api/status; do
    docker run --rm --network $net httpd:alpine ab -q -k -n "${REQUESTS:-20000}" -c 50 "http://$tool:8080$path" > "$tmp/ab" 2>&1 || { cat "$tmp/ab"; fail "ab failed"; }
    cat "$tmp/ab"
    say "| $path | $(awk '/^Requests per second/ {printf "%.0f", $4}' "$tmp/ab") | $(awk '$1 == "50%" {print $2}' "$tmp/ab") ms | $(awk '$1 == "99%" {print $2}' "$tmp/ab") ms | $(awk '/^Failed requests/ {print $3}' "$tmp/ab") of $(awk '/^Complete requests/ {print $3}' "$tmp/ab"), not 200: $(awk '/^Non-2xx/ {n = $3} END {print n + 0}' "$tmp/ab") |"
  done
  say ""
  say "Memory after: $(memory) MB"
}

case "${1:-}" in
  compare | scale | alert | traffic) "$1" ;;
  *) sed -n '2,12p' "$0"; exit 2 ;;
esac
