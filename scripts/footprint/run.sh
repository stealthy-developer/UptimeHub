#!/usr/bin/env bash
# Measures UptimeHub, Gatus and Uptime Kuma, each checking the same 100
# addresses every 30 seconds. Temporary; not for main.
set -uo pipefail
N=100
sum() { # name: memory now, CPU over 180 s
  local names=("$@") ; declare -A before
  for c in "${names[@]}"; do id=$(docker inspect -f '{{.Id}}' "$c"); before[$c]=$(awk '/usage_usec/{print $2}' /sys/fs/cgroup/system.slice/docker-$id.scope/cpu.stat); done
  sleep 180
  for c in "${names[@]}"; do
    id=$(docker inspect -f '{{.Id}}' "$c"); d=/sys/fs/cgroup/system.slice/docker-$id.scope
    after=$(awk '/usage_usec/{print $2}' $d/cpu.stat)
    anon=$(awk '$1=="anon"{print $2}' $d/memory.stat); shmem=$(awk '$1=="shmem"{print $2}' $d/memory.stat); cur=$(cat $d/memory.current); peak=$(cat $d/memory.peak 2>/dev/null || echo 0)
    awk -v c="$c" -v a="$after" -v b="${before[$c]}" -v an="$anon" -v s="$shmem" -v cu="$cur" -v p="$peak" 'BEGIN{printf "RESULT %-22s cpu %.2f%% of a core | memory anon %.1f MB + shmem %.1f MB, total with cache %.1f MB, peak %.1f MB\n",c,(a-b)/180e6*100,an/1e6,s/1e6,cu/1e6,p/1e6}'
  done
}
size() { docker image inspect -f '{{.Size}}' "$1" | awk -v i="$1" '{printf "RESULT image %-45s %.0f MB unpacked\n",i,$1/1e6}'; }

docker compose build -q
docker compose up -d postgres master frontend
for i in $(seq 1 60); do curl -fsS http://localhost:8080/readyz >/dev/null 2>&1 && break; sleep 1; done
NET=$(docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}' uptimehub-master)
docker run -d --name target --network "$NET" nginx:alpine >/dev/null
TOKEN=$(curl -fsS -H 'Content-Type: application/json' -d '{"email":"admin@uptimehub.local","password":"admin123"}' http://localhost:8080/api/admin/login | jq -r .token)
A=(-fsS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json')
export ENROLLMENT_TOKEN=$(curl "${A[@]}" -d '{"name":"g"}' http://localhost:8080/api/admin/agent-groups | jq -r .token)
docker compose up -d agent
sleep 8
AID=$(curl "${A[@]}" http://localhost:8080/api/admin/agents | jq -r '.[0].id'); echo "agent $AID"
for i in $(seq 1 $N); do curl "${A[@]}" -d "{\"name\":\"s$i\",\"type\":\"http\",\"url\":\"http://target/?$i\",\"agent_id\":\"$AID\",\"check_interval\":30,\"is_public\":true}" http://localhost:8080/api/admin/services >/dev/null; done
sleep 150
curl -fsS -o /dev/null http://localhost:3000/; for i in 1 2 3 4 5; do curl -fsS -o /dev/null -w 'RESULT status API %{time_total}s\n' http://localhost:3000/api/status; done
sum uptimehub-master uptimehub-frontend uptimehub-agent uptimehub-postgres
Q="docker exec uptimehub-postgres psql -U uptimehub -At -c"
$Q "select 'RESULT checks '||count(*)||', up '||count(*) filter (where is_up)||', bytes per check '||pg_total_relation_size('check_results')/count(*)||', database '||pg_size_pretty(pg_database_size('uptimehub')) from check_results"
for i in uptimehub-master uptimehub-frontend uptimehub-agent; do size $(docker inspect -f '{{.Config.Image}}' $i); done
size postgres:16-alpine
docker compose stop

mkdir -p /tmp/gatus && { echo -e "metrics: true\nstorage:\n  type: sqlite\n  path: /data/data.db\nendpoints:"; for i in $(seq 1 $N); do echo -e "  - name: s$i\n    url: http://target/?$i\n    interval: 30s\n    conditions: ['[STATUS] == 200']"; done; } > /tmp/gatus/config.yaml
mkdir -p /tmp/gatus-data && chmod 777 /tmp/gatus-data
docker run -d --name gatus --network "$NET" -p 8081:8080 -v /tmp/gatus:/config -v /tmp/gatus-data:/data twinproduction/gatus:stable
sleep 240
curl -fsS http://localhost:8081/api/v1/endpoints/statuses | jq -r '"RESULT gatus endpoints \(length)"'
sum gatus; size twinproduction/gatus:stable; sudo ls -la /tmp/gatus-data; docker rm -f gatus >/dev/null

docker run -d --name kuma --network "$NET" -p 3002:3001 -e UPTIME_KUMA_DB_TYPE=sqlite louislam/uptime-kuma:2
sleep 60
sum kuma; echo "RESULT (above: Uptime Kuma idle)"
cd /tmp && npm init -y >/dev/null && npm i socket.io-client@4 >/dev/null 2>&1
cat > k.mjs <<'J'
import { io } from 'socket.io-client';
const s = io('http://localhost:3002', { transports: ['websocket'] });
const call = (...a) => new Promise((r) => s.timeout(15000).emit(...a, (e, x) => r(e ? { err: String(e) } : x)));
s.on('connect', async () => {
  console.log(await call('setup', 'admin', 'Footprint-123!'));
  console.log(await call('login', { username: 'admin', password: 'Footprint-123!', token: '' }));
  let ok = 0, last;
  for (let i = 1; i <= 100; i++) {
    last = await call('add', { type: 'http', name: 's' + i, url: 'http://target/?' + i, method: 'GET', interval: 30, retryInterval: 30, resendInterval: 0, maxretries: 0, timeout: 24, notificationIDList: {}, ignoreTls: false, upsideDown: false, expiryNotification: false, maxredirects: 10, accepted_statuscodes: ['200-299'], dns_resolve_type: 'A', dns_resolve_server: '1.1.1.1', docker_container: '', docker_host: null, proxyId: null, mqttUsername: '', mqttPassword: '', mqttTopic: '', mqttSuccessMessage: '', authMethod: null, httpBodyEncoding: 'json', kafkaProducerBrokers: [], kafkaProducerSaslOptions: { mechanism: 'None' }, kafkaProducerSsl: false, kafkaProducerAllowAutoTopicCreation: false, gamedigGivenPortOnly: true, conditions: [], rabbitmqNodes: [], active: true });
    if (last?.ok) ok++;
  }
  console.log('RESULT kuma monitors added', ok, JSON.stringify(last)); process.exit(0);
});
setTimeout(() => { console.log('timeout'); process.exit(1); }, 200000);
J
node k.mjs; sleep 150
sum kuma; size louislam/uptime-kuma:2
docker exec kuma sh -c 'ls -la /app/data | head -20'
