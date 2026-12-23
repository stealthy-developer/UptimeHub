#!/usr/bin/env bash
# Checks the smallest install the way its user would: one container without
# any settings, which keeps its data, its sessions and its password over a
# restart, can be backed up, and finds the server's containers. Needs Docker.
#
#   ./scripts/check-one-container.sh
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "::error::$1"; docker logs --tail 40 "${2:-uh-one}" 2>&1 || true; exit 1; }
image=ghcr.io/stealthy-developer/uptimehub-master:one-container
export UPTIMEHUB_VERSION=one-container UPTIMEHUB_PORT=18083
compose() { docker compose -p uh-watch -f deploy/docker/compose.containers.yaml "$@"; }
cleanup() {
  docker rm -f uh-one uh-one-login uh-one-storage uh-one-blog uh-one-db uh-one-inbox > /dev/null 2>&1 || true
  docker volume rm uh-one-data > /dev/null 2>&1 || true
  compose down -v > /dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
docker build -q -t "$image" -f master/Dockerfile . > /dev/null

wait_for() { # URL
  for i in $(seq 1 60); do curl -fsS "$1/readyz" > /dev/null 2>&1 && return; sleep 0.5; done
  return 1
}
password() { sed -nE 's/.*[Gg]enerated admin password[^:]*: *([0-9a-f]{16,}).*/\1/p' | tail -1; }
sign_in() { # URL, password
  curl -fsS "$1/api/admin/login" -H 'Content-Type: application/json' -d "{\"email\":\"admin@uptimehub.local\",\"password\":\"$2\"}" | jq -r .token
}
api() { curl -fsS -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$@"; }
builtin_agent() {
  for i in $(seq 1 30); do
    agent=$(api "$base/api/admin/agents" | jq -r '.[] | select(.built_in) | .id')
    [ -n "$agent" ] && return
    sleep 1
  done
  return 1
}
service_is() { # name, status
  for i in $(seq 1 90); do
    [ "$(api "$base/api/admin/services" | jq -r --arg n "$1" '.[] | select(.name == $n) | .status')" = "$2" ] && return
    sleep 1
  done
  return 1
}

echo "── One container, no settings"
start=$(date +%s%N)
docker run -d --name uh-one -v uh-one-data:/data -p 18082:8080 "$image" > /dev/null
base=http://localhost:18082
wait_for "$base" || fail "it did not become ready"
echo "ready after $((($(date +%s%N) - start) / 1000000)) ms"
curl -fsS "$base/" | grep -q '<title>UptimeHub' || fail "there is no status page"
pw=$(docker logs uh-one 2>&1 | password)
[ -n "$pw" ] || fail "the log has no admin password"
token=$(sign_in "$base" "$pw")
builtin_agent || fail "there is no built-in agent"
api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"Itself\",\"type\":\"http\",\"url\":\"http://localhost:8080/livez\",\"agent_id\":\"$agent\",\"check_interval\":5,\"is_public\":true}"
service_is Itself up || fail "the new service did not come up"
for i in $(seq 1 40); do
  [ "$(docker inspect -f '{{.State.Health.Status}}' uh-one)" = healthy ] && break
  sleep 1
done
[ "$(docker inspect -f '{{.State.Health.Status}}' uh-one)" = healthy ] || fail "Docker does not see it as healthy"

echo "── Signed in like a browser"
page() { curl -sS -b /tmp/uh-browser -c /tmp/uh-browser -H 'Content-Type: application/json' -o /tmp/uh-answer -w '%{http_code}' "$@"; }
rm -f /tmp/uh-browser
code=$(page -H 'X-UptimeHub-Page: 1' "$base/api/admin/login" -d "{\"email\":\"admin@uptimehub.local\",\"password\":\"$pw\",\"cookie\":true}")
[ "$code" = 200 ] || fail "signing in with a cookie: $code"
if grep -q token /tmp/uh-answer; then fail "the page gets to see its token"; fi
grep -q '^#HttpOnly_localhost.*uptimehub_session' /tmp/uh-browser || fail "scripts can read the session"
[ "$(page "$base/api/admin/services")" = 200 ] || fail "the cookie does not work"
code=$(page "$base/api/admin/agent-groups" -d '{"name":"from another site"}')
[ "$code" = 403 ] || fail "another site can change things ($code)"
[ "$(page -H 'X-UptimeHub-Page: 1' -X POST "$base/api/admin/logout")" = 200 ] || fail "signing out failed"
[ "$(page "$base/api/admin/services")" = 401 ] || fail "still signed in after signing out"
head -c 100000 /dev/zero | tr '\0' x > /tmp/uh-big
[ "$(page "$base/api/admin/login" --data-binary @/tmp/uh-big)" = 413 ] || fail "strangers can send big requests"

echo "── A lost password"
new=$(docker exec uh-one /server reset-password | sed -nE 's/.*: *([0-9a-f]{16,}).*/\1/p')
[ -n "$new" ] || fail "reset-password shows no password"
sign_in "$base" "$pw" > /dev/null 2>&1 && fail "the old password still works"
pw=$new
token=$(sign_in "$base" "$pw") || fail "the new password does not work"

echo "── Backup while it runs"
docker exec uh-one /server backup /data/backup.db
docker exec uh-one /server backup /data/backup.db 2> /dev/null && fail "a second backup replaced the first"
docker exec uh-one /server backup - > /tmp/uptimehub-backup.db
[ "$(head -c 15 /tmp/uptimehub-backup.db)" = "SQLite format 3" ] || fail "the copy sent out is not a database"
rm /tmp/uptimehub-backup.db
docker exec uh-one /server version > /dev/null

echo "── A new container with the same volume"
docker stop uh-one > /dev/null
[ "$(docker inspect -f '{{.State.ExitCode}}' uh-one)" = 0 ] || fail "it did not stop cleanly"
docker rm uh-one > /dev/null
docker run -d --name uh-one -v uh-one-data:/data -p 18082:8080 "$image" > /dev/null
wait_for "$base" || fail "it did not become ready again"
[ "$(api "$base/api/admin/services" | jq -r '.[].name')" = Itself ] || fail "the data or the session is gone"
sign_in "$base" "$pw" > /dev/null || fail "the password is gone"

echo "── The backup works as a database"
docker rm -f uh-one > /dev/null
docker run -d --name uh-one -v uh-one-data:/data -e SQLITE_PATH=/data/backup.db -p 18082:8080 "$image" > /dev/null
wait_for "$base" || fail "the backup does not start"
[ "$(api "$base/api/admin/services" | jq -r '.[].name')" = Itself ] || fail "the backup is not complete"
docker rm -f uh-one > /dev/null

echo "── A copy of the status page that outlives the server"
# SeaweedFS stands in for the storage service: it checks signatures like the others
storage=http://localhost:18086 base=http://localhost:18084
storage_for() { # what people without a key may do
  echo '{"identities": [{"name": "uptimehub", "credentials": [{"accessKey": "uptimehub", "secretKey": "a-long-secret"}], "actions": ["Admin", "Read", "Write", "List"]}, {"name": "anonymous", "actions": ['"$1"']}]}' > /tmp/uh-storage.json
}
storage_for ''
chmod a+r /tmp/uh-storage.json
docker run -d --name uh-one-storage -p 18086:8333 -v /tmp/uh-storage.json:/etc/uh-storage.json:ro chrislusf/seaweedfs:4.58 \
  server -dir=/data -s3 -s3.config=/etc/uh-storage.json > /dev/null
new_bucket() { curl -fsS -o /dev/null -X PUT --aws-sigv4 aws:amz:us-east-1:s3 --user uptimehub:a-long-secret "$storage/status"; }
for i in $(seq 1 60); do new_bucket 2> /dev/null && break; [ "$i" -lt 60 ] || fail "the storage service did not start" uh-one-storage; sleep 1; done
with_copy() { # secret key
  docker run -d --name uh-one --network host -v uh-one-data:/data -e SQLITE_PATH=/data/copy.db -e APP_PORT=18084 -e ADMIN_PASSWORD=correct-horse-1 \
    -e STATUS_COPY_TO=s3://status -e STATUS_COPY_ENDPOINT=$storage -e STATUS_COPY_ACCESS_KEY_ID=uptimehub -e STATUS_COPY_SECRET_ACCESS_KEY="$1" \
    -e STATUS_COPY_URL=$storage/status/index.html -e STATUS_COPY_INTERVAL=10 "$image" > /dev/null
  wait_for "$base" || fail "it did not become ready with a copy"
  token=$(sign_in "$base" correct-horse-1)
}
copy_state() { api "$base/api/admin/status-copy" -X POST | jq -c .; }
with_copy a-long-secret
builtin_agent || fail "there is no built-in agent"
for service in Shop:true Payroll:false; do
  api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"${service%:*}\",\"type\":\"http\",\"url\":\"http://localhost:18084/livez\",\"agent_id\":\"$agent\",\"check_interval\":5,\"is_public\":${service#*:}}"
  service_is "${service%:*}" up || fail "${service%:*} did not come up"
done
state=$(copy_state)
echo "$state"
jq -e '.problem == "" and .bytes > 1000 and (.address_problem | contains("open to everybody"))' <<< "$state" > /dev/null || fail "it doesn't notice that nobody can read the copy"
storage_for '"Read:status"'
docker restart uh-one-storage > /dev/null
for i in $(seq 1 60); do curl -fsS -o /dev/null "$storage/status/index.html" 2> /dev/null && break; sleep 1; done
state=$(copy_state)
jq -e '.problem == "" and .address_problem == ""' <<< "$state" > /dev/null || fail "the copy is wrong: $state"
[ "$(curl -fsS "$base/api/site" | jq -r .copy_url)" = "$storage/status/index.html" ] || fail "the status page doesn't link to the copy"
docker rm -f uh-one > /dev/null
page=$(curl -fsS -D /tmp/copy-headers "$storage/status/index.html") || fail "the copy is gone with the server" uh-one-storage
grep -qi '^content-type: text/html' /tmp/copy-headers || fail "browsers would download the copy" uh-one-storage
grep -qi '^cache-control: public, max-age=30' /tmp/copy-headers || fail "caches may keep the copy for long" uh-one-storage
grep -q "All Systems Operational" <<< "$page" && grep -q ">Shop<" <<< "$page" || fail "the copy doesn't show the public service" uh-one-storage
if grep -q "Payroll\|localhost" <<< "$page"; then fail "the copy tells too much" uh-one-storage; fi
echo "the copy has $(wc -c <<< "$page") bytes"
with_copy not-the-secret
copy_state | jq -e '.problem | contains("Check the secret access key")' > /dev/null || fail "a wrong key isn't explained"
docker rm -f uh-one uh-one-storage > /dev/null

echo "── Single sign-on with a real provider (Dex)"
# Both on the host's network, so that they and curl use the same addresses
login=http://localhost:18085 base=http://localhost:18084
cat > /tmp/uh-dex.yaml << YAML
issuer: $login
storage: { type: memory }
web: { http: 0.0.0.0:18085 }
oauth2: { skipApprovalScreen: true }
staticClients:
  - { id: uptimehub, secret: a-secret, name: UptimeHub, redirectURIs: ["$base/api/admin/sso/callback"] }
connectors:
  - { type: mockCallback, id: mock, name: Example }  # signs in kilgore@kilgore.trout, in the group "authors"
YAML
chmod a+r /tmp/uh-dex.yaml
docker run -d --name uh-one-login --network host -v /tmp/uh-dex.yaml:/etc/dex/config.yaml:ro ghcr.io/dexidp/dex:v2.42.0 dex serve /etc/dex/config.yaml > /dev/null
docker run -d --name uh-one --network host -e APP_PORT=18084 -e PUBLIC_URL=$base -e OIDC_ISSUER=$login -e OIDC_CLIENT_ID=uptimehub \
  -e OIDC_CLIENT_SECRET=a-secret -e OIDC_NAME=Example -e OIDC_SCOPES="openid email profile groups" -e OIDC_ADMIN_GROUPS=authors -e PASSWORD_LOGIN=false "$image" > /dev/null
wait_for "$base" || fail "it did not become ready with single sign-on"
for i in $(seq 1 60); do curl -fsS $login/.well-known/openid-configuration > /dev/null 2>&1 && break; sleep 0.5; done
rm -f /tmp/uh-cookies
end=$(curl -sS -L -b /tmp/uh-cookies -c /tmp/uh-cookies -o /dev/null -w '%{url_effective}' "$base/api/admin/sso/start")
[ "$end" = "$base/admin" ] || { docker logs uh-one-login 2>&1 | tail -20; fail "single sign-on ended at $end"; }
session=$(curl -fsS -b /tmp/uh-cookies "$base/api/admin/me")
jq -e '.email == "kilgore@kilgore.trout" and .role == "admin"' <<< "$session" > /dev/null || fail "the wrong person is signed in"
key=$(curl -fsS -b /tmp/uh-cookies -H 'X-UptimeHub-Page: 1' -H 'Content-Type: application/json' "$base/api/admin/api-keys" -d '{"name":"pipeline","role":"viewer","expires_in_days":1}' | jq -r .token)
curl -fsS -o /dev/null -H "Authorization: Bearer $key" "$base/api/admin/services" || fail "the API key does not work"
code=$(curl -s -o /dev/null -w '%{http_code}' "$base/api/admin/login" -H 'Content-Type: application/json' -d '{"email":"admin@uptimehub.local","password":"x"}')
[ "$code" = 403 ] || fail "passwords still work ($code)"
docker rm -f uh-one uh-one-login > /dev/null

echo "── The server's containers"
docker run -d --name uh-one-blog --label uptimehub.enable=true --label uptimehub.name=Blog nginx:alpine > /dev/null
docker run -d --name uh-one-db nginx:alpine > /dev/null
compose up -d --pull missing 2> /dev/null
base=http://localhost:18083
wait_for "$base" || fail "the Compose setup did not become ready" uh-watch-uptimehub-1
token=$(sign_in "$base" "$(compose logs uptimehub | password)")
builtin_agent || fail "there is no built-in agent" uh-watch-uptimehub-1
service_is Blog up || fail "the labelled container was not found" uh-watch-uptimehub-1
unwatched=$(api "$base/api/admin/containers" | jq -r '.unwatched[].name' | sort | tr '\n' ' ')
echo "nobody is watching: $unwatched"
[ "$unwatched" = "uh-one-db " ] || fail "expected only uh-one-db" uh-watch-uptimehub-1
api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"Database\",\"type\":\"container\",\"url\":\"uh-one-db\",\"agent_id\":\"$agent\",\"check_interval\":5}"
service_is Database up || fail "the container check failed" uh-watch-uptimehub-1
docker kill uh-one-db > /dev/null
service_is Database down || fail "the stopped container is not down" uh-watch-uptimehub-1
api "$base/api/admin/incidents" | jq -e '.[0].cause == "Container stopped (exit code 137)"' > /dev/null || fail "the incident does not say why" uh-watch-uptimehub-1
docker start uh-one-db > /dev/null
service_is Database up || fail "the container is not up again" uh-watch-uptimehub-1

echo "── A new version that stops right away"
docker pull -q busybox > /dev/null
docker rm -f uh-one-db > /dev/null
docker run -d --name uh-one-db busybox sh -c 'exit 3' > /dev/null
service_is Database down || fail "the broken version is not down" uh-watch-uptimehub-1
for i in $(seq 1 30); do
  latest=$(api "$base/api/admin/incidents" | jq -c '.[0] | {cause, changes: [.changes[]?.summary]}')
  grep -q "New version: nginx:alpine → busybox" <<< "$latest" && break
  sleep 1
done
echo "$latest"
jq -e '.cause == "Container stopped (exit code 3)" and (.changes | index("New version: nginx:alpine → busybox") != null)' <<< "$latest" > /dev/null || fail "the incident does not name the new version" uh-watch-uptimehub-1

echo "── Fire drill"
docker run -d --name uh-one-inbox --network uh-watch_default traefik/whoami > /dev/null
api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Inbox","type":"webhook","enabled":true,"config":{"url":"http://uh-one-inbox/"}}'
api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Broken","type":"webhook","enabled":true,"config":{"url":"http://nowhere.invalid/"}}'
drill=$(api "$base/api/admin/alerts/drill" -d "$(api "$base/api/admin/services" | jq -c '{service_id: .[0].id}')")
echo "$drill" | jq -c .
jq -e '[.channels[] | .channel + " " + (.sent | tostring)] | sort == ["Broken false", "Inbox true"]' <<< "$drill" > /dev/null || fail "the drill is wrong" uh-watch-uptimehub-1

echo "── UptimeHub can only read"
code=$(docker run --rm --network uh-watch_docker curlimages/curl -s -o /dev/null -w '%{http_code}' -X POST http://docker-reader:2375/containers/uh-one-db/stop)
[ "$code" = 403 ] || fail "the proxy let a change through ($code)" uh-watch-docker-reader-1
echo "all good"
