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
agent_image=ghcr.io/stealthy-developer/uptimehub-agent:one-container
export UPTIMEHUB_VERSION=one-container UPTIMEHUB_PORT=18083
compose() { docker compose -p uh-watch -f deploy/docker/compose.containers.yaml "$@"; }
cleanup() {
  docker rm -f uh-one uh-one-login uh-one-storage uh-one-mail uh-one-blog uh-one-db uh-one-inbox uh-one-shop uh-one-pg uh-one-frankfurt uh-one-virginia uh-one-quiet > /dev/null 2>&1 || true
  docker volume rm uh-one-data > /dev/null 2>&1 || true
  docker network rm uh-one-room uh-one-move uh-one-world > /dev/null 2>&1 || true
  compose down -v > /dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
docker build -q -t "$agent_image" -f agent/Dockerfile . > /dev/null &
agent_built=$!
docker build -q -t "$image" -f master/Dockerfile . > /dev/null
wait $agent_built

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

echo "── A scheduled job"
job=$(api "$base/api/admin/services" -d '{"name":"Backup","type":"heartbeat","job_every":3600}' | jq -r .ping_path)
report() { curl -s -o /dev/null -w '%{http_code}' "$base$1" "${@:2}"; }
[ "$(report "$job")" = 200 ] || fail "the job can't report"
service_is Backup up || fail "the job reported, and is not up"
[ "$(report "$job/3" --data-binary $'copying\nrsync: no space left on device')" = 200 ] || fail "the job can't say that it failed"
service_is Backup down || fail "the job failed, and is not down"
api "$base/api/admin/incidents" | jq -e '.[0] | .title == "Backup did not run as planned" and .cause == "Job failed: exit code 3"' > /dev/null || fail "the incident of the job is wrong"
[ "$(report "$job/0")" = 200 ] && service_is Backup up || fail "the job is not up again"
[ "$(report /ping/not-a-key-of-any-job)" = 404 ] || fail "a wrong key works"
if docker logs uh-one 2>&1 | grep -qF "${job#/ping/}"; then fail "the job's key is in the log"; fi
docker rm -f uh-one > /dev/null

echo "── Set up from a file"
rm -rf /tmp/uh-config && mkdir /tmp/uh-config && chmod 755 /tmp/uh-config
config() { cat > /tmp/uh-config/new && chmod a+r /tmp/uh-config/new && mv /tmp/uh-config/new /tmp/uh-config/uptimehub.yaml; }
config << 'YAML'
status_page: { title: Acme, language: de }
services:
  - { name: Itself, url: "http://localhost:8080/livez", interval: 5s, public: true }
  - { name: Backup, every: 24h, key: "${BACKUP_KEY}" }
alerts:
  - { name: Hook, type: webhook, config: { url: "${HOOK_URL}" }, only_services: [Backup] }
YAML
docker run --rm -i "$image" check-config - < /tmp/uh-config/uptimehub.yaml || fail "check-config finds mistakes in a good file"
echo 'services: [{ name: Shop, ulr: "https://shop.example.com" }]' | docker run --rm -i "$image" check-config - 2> /tmp/uh-answer && fail "check-config takes a bad file"
grep -q ulr /tmp/uh-answer || fail "check-config doesn't say what is wrong: $(cat /tmp/uh-answer)"
docker run -d --name uh-one -v /tmp/uh-config:/etc/uptimehub:ro -e CONFIG_FILE=/etc/uptimehub/uptimehub.yaml -e ADMIN_PASSWORD=correct-horse-1 \
  -e BACKUP_KEY=a-key-that-is-long-enough -e HOOK_URL=http://nowhere.invalid/ -p 18082:8080 "$image" > /dev/null
wait_for "$base" || fail "it did not become ready with a file"
token=$(sign_in "$base" correct-horse-1)
service_is Itself up || fail "the service in the file is not checked"
[ "$(report /ping/a-key-that-is-long-enough)" = 200 ] || fail "the job in the file has another key"
[ "$(curl -fsS "$base/api/site" | jq -r '.title + " " + .language')" = "Acme de" ] || fail "the status page doesn't look as the file says"
[ "$(api "$base/api/admin/alerts/channels" | jq -r '.[] | .name + " " + .source')" = "Hook file" ] || fail "the alert channel is missing"
backup=$(api "$base/api/admin/services" | jq -r '.[] | select(.name == "Backup") | .id')
[ "$(api "$base/api/admin/alerts/channels" | jq -r '.[0].only_services | join(" ")')" = "$backup" ] || fail "the alert channel hears about something else than the file says"
id=$(api "$base/api/admin/services" | jq -r '.[] | select(.name == "Itself") | .id')
[ "$(report "/api/admin/services/$id" -X DELETE -H "Authorization: Bearer $token")" = 409 ] || fail "what is in the file can be deleted"
api "$base/api/admin/config-file/export" | docker run --rm -i "$image" check-config - || fail "the exported file has mistakes"
file_says() { # jq filter
  for i in $(seq 1 30); do api "$base/api/admin/config-file" | jq -e "$1" > /dev/null && return; sleep 1; done
  return 1
}
echo 'services: [{ name: Itself, url: "not an address" }]' | config
file_says '.problems | length == 1' || fail "nobody hears about the mistake"
[ "$(api "$base/api/admin/services" | jq length)" = 2 ] || fail "a file with a mistake changed something"
echo 'services: [{ name: Itself, url: "http://localhost:8080/readyz", interval: 5s }]' | config
file_says '.problems == [] and .services == 1' || fail "the new file is not in use"
[ "$(api "$base/api/admin/services" | jq -r '.[] | .id + " " + .url')" = "$id http://localhost:8080/readyz" ] || fail "the new file is not what counts"
docker rm -f uh-one > /dev/null
docker volume rm uh-one-data > /dev/null

echo "── Upgrade from the last release, and back"
last=$(git ls-remote --tags --refs https://github.com/stealthy-developer/UptimeHub 'v*' | sed 's|.*/v||' | grep -vx "$(sed -n 's/^version: //p' deploy/helm/uptimehub/Chart.yaml)" | sort -V | tail -1)
with_version() { # image
  docker rm -f uh-one > /dev/null 2>&1 || true
  docker run -d --name uh-one -v uh-one-data:/data -e ADMIN_PASSWORD=correct-horse-1 -p 18082:8080 "$1" > /dev/null
  wait_for "$base" || fail "$1 did not become ready"
}
with_version "${image%:*}:$last"
token=$(sign_in "$base" correct-horse-1)
builtin_agent || fail "there is no built-in agent"
api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"Shop\",\"type\":\"http\",\"url\":\"http://localhost:8080/livez\",\"agent_id\":\"$agent\",\"check_interval\":5,\"is_public\":true}"
service_is Shop up || fail "the service did not come up in $last"
api "$base/api/admin/incidents" -o /dev/null -d '{"title":"Old news","severity":"minor","status":"investigating","description":"From before"}'
known() { api "$base/api/admin/services" | jq -c '[.[] | {id, name, type, url, is_public, agent_id, source}]'; api "$base/api/admin/incidents" | jq -c '[.[] | {id, title, status}]'; }
before=$(known)
grep -q "Old news" <<< "$before" || fail "the incident is missing in $last"
for version in "$image" "${image%:*}:$last"; do
  with_version "$version"
  [ "$(known)" = "$before" ] || fail "$version has other services or incidents, or another session"
  service_is Shop up || fail "$version does not check the service"
done
echo "from $last and back: nothing is lost"

echo "── From the file to PostgreSQL"
# The file was last used by $last, and the password has what connection strings trip over
docker network create uh-one-move > /dev/null
secret="it's a \\ secret"
docker run -d --name uh-one-pg --network uh-one-move -e POSTGRES_USER=uptimehub -e POSTGRES_PASSWORD="$secret" postgres:17-alpine > /dev/null
copy() { docker run --rm --network uh-one-move -v uh-one-data:/data -e DB_HOST=uh-one-pg -e DB_PASSWORD="$secret" "$image" copy-to-postgres "$@"; }
copy > /tmp/uh-answer 2>&1 && fail "it copies a file that is in use"
grep -q "stop UptimeHub first" /tmp/uh-answer || fail "it doesn't say that UptimeHub is running: $(cat /tmp/uh-answer)"
docker rm -f uh-one > /dev/null # not a clean stop, so a part of the data is next to the file
copy || fail "the copy failed" uh-one-pg
in_postgres() { docker exec uh-one-pg psql -U uptimehub -qAt -c "$1"; }
[ "$(in_postgres 'SELECT count(*) > 0 FROM check_results')" = t ] || fail "the checks are missing" uh-one-pg
docker run -d --name uh-one --network uh-one-move -v uh-one-data:/data -e DB_HOST=uh-one-pg -e DB_PASSWORD="$secret" -p 18082:8080 "$image" > /dev/null
wait_for "$base" || fail "it did not become ready with PostgreSQL"
[ "$(known)" = "$before" ] || fail "PostgreSQL has other services or incidents, or the session ended"
sign_in "$base" correct-horse-1 > /dev/null || fail "the password is gone"
service_is Shop up || fail "the service is not checked"
if docker logs uh-one 2>&1 | grep -qi "generated admin password"; then fail "it started as a new install"; fi
copy > /tmp/uh-answer 2>&1 && fail "a second copy went over the data"
grep -q "already has data" /tmp/uh-answer || fail "it doesn't say why it copies nothing: $(cat /tmp/uh-answer)"
copy --once || fail "--once minds a copy that is there"
[ "$(known)" = "$before" ] || fail "the second copy changed something"
docker rm -f uh-one uh-one-pg > /dev/null
with_version "$image"
[ "$(known)" = "$before" ] || fail "the file is not what it was"
docker rm -f uh-one > /dev/null
docker network rm uh-one-move > /dev/null
docker volume rm uh-one-data > /dev/null

echo "── What a good answer looks like"
# A network without a way out, and the internet through a second one, which can be unplugged
docker network create --internal uh-one-room > /dev/null
docker run -d --name uh-one-shop --network uh-one-room traefik/whoami > /dev/null # answers with the headers it got
docker run -d --name uh-one --network uh-one-room -e ADMIN_PASSWORD=correct-horse-1 "$image" > /dev/null
docker network connect bridge uh-one
base=http://$(docker inspect -f '{{(index .NetworkSettings.Networks "uh-one-room").IPAddress}}' uh-one):8080
wait_for "$base" || fail "it did not become ready between two networks"
token=$(sign_in "$base" correct-horse-1)
builtin_agent || fail "there is no built-in agent"
add() { # name, type, address, more as JSON
  jq -n --arg n "$1" --arg t "$2" --arg u "$3" --arg a "$agent" --argjson more "${4:-{\}}" \
    '{name: $n, type: $t, url: $u, agent_id: $a, check_interval: 5, timeout: 2, failure_threshold: 1} + $more' | api "$base/api/admin/services" -o /dev/null -d @-
}
cause_of() { api "$base/api/admin/incidents" | jq -r --arg n "$1 " '[.[] | select(.title | startswith($n))][0].cause'; }
add Inbox http http://uh-one-shop/ '{"headers": {"X-Key": "not-for-everybody"}, "expect_text": "X-Key: not-for"}'
add Basket http http://uh-one-shop/ '{"expect_text": "Add to basket"}'
add Login http http://localhost:8080/api/admin/services '{"status_codes": "200-299, 401"}'
add Unasked http http://localhost:8080/api/admin/services
add Crawl http 'http://uh-one-shop/?wait=400ms' '{"slow_ms": 100}'
service_is Inbox up || fail "the header did not arrive, or the text was not found"
service_is Basket down || fail "a page without its text is not down"
service_is Login up || fail "an accepted status code is not up"
service_is Unasked down || fail "401 is up without being accepted"
service_is Crawl degraded || fail "a slow service is not degraded"
[ "$(cause_of Basket)" = "The expected text is not on the page" ] || fail "the incident doesn't name the missing text: $(cause_of Basket)"
[ "$(cause_of Crawl)" = null ] || fail "a slow service has an incident"
shop_ip=$(docker inspect -f '{{(index .NetworkSettings.Networks "uh-one-room").IPAddress}}' uh-one-shop)
add "Record" dns uh-one-shop "{\"dns_record\": \"A\", \"expect_text\": \"$shop_ip\"}"
add "Moved" dns uh-one-shop '{"dns_record": "A", "expect_text": "192.0.2.1"}'
add "Domain" dns example.com '{"dns_record": "NS"}'
service_is Record up || fail "the DNS record is not found"
service_is Moved down || fail "a DNS record that says something else is not down"
[ "$(cause_of Moved)" = "The DNS record says something else" ] || fail "the incident doesn't say what is wrong with the record: $(cause_of Moved)"
if api "$base/api/admin/services" | grep -q not-for-everybody; then fail "the API shows the value of a header"; fi

echo "── Several services at once"
ids() { api "$base/api/admin/services" | jq -c --arg names "$1" '[.[] | select(.name | IN($names | split(",")[])) | .id]'; }
[ "$(api "$base/api/admin/services/bulk" -d "{\"ids\": $(ids Moved,Unasked), \"group_name\": \"Old\", \"check_interval\": 10}" | jq -c .)" = '{"changed":2,"deleted":0}' ] || fail "two services can't be changed at once"
[ "$(api "$base/api/admin/services" | jq -r '[.[] | select(.group_name == "Old" and .check_interval == 10) | .name] | sort | join(",")')" = "Moved,Unasked" ] || fail "the change is not there"
api "$base/api/admin/services/bulk" -o /dev/null -d "{\"ids\": $(ids Moved,Unasked), \"delete\": true}"
[ "$(ids Moved,Unasked)" = "[]" ] || fail "the services are still there"

echo "── When a domain name runs out"
# The first look is a minute after the start, and has to be over before the internet is unplugged below
for i in $(seq 1 80); do
  domain=$(api "$base/api/admin/services/$(ids Domain | jq -r '.[0]')" | jq -c .domain)
  [ "$domain" != null ] && break
  sleep 1
done
echo "the registry says: $domain"
# Not a failure: the registry belongs to somebody else
jq -e '.name == "example.com" and .problem == "" and (.expires_at | fromdate) > now' <<< "$domain" > /dev/null || { echo "::warning::the registry didn't tell when example.com runs out: $domain"; docker logs uh-one 2>&1 | grep -i domain || true; }

echo "── Maintenance that repeats"
start=$(date -u -d '+3 seconds' +%FT%TZ)
api "$base/api/admin/maintenance" -o /dev/null -d "{\"title\":\"Backup\",\"scheduled_start\":\"$start\",\"scheduled_end\":\"$(date -u -d '+8 seconds' +%FT%TZ)\",\"repeats\":\"daily\"}"

echo "── No internet here"
add Website tcp 8.8.8.8:443
add Gone tcp 192.0.2.1:443 # nobody has this address
service_is Website up || fail "the service on the internet is not up"
service_is Gone down || fail "a service that is down on the internet is not down"
api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Next door","type":"webhook","enabled":true,"config":{"url":"http://uh-one-shop/"}}'
incidents=$(api "$base/api/admin/incidents" | jq length)
lost_since() { api "$base/api/admin/agents" | jq -r '.[] | select(.built_in) | .metadata.internet_lost_since // empty'; }
told() { # title of an alert
  for i in $(seq 1 90); do
    api "$base/api/admin/alerts/log" | jq -e --arg t "$1" 'any(.[]; .sent and (.title | contains($t)))' > /dev/null && return
    sleep 1
  done
  return 1
}
[ -z "$(lost_since)" ] || fail "it says that there is no internet, and there is"
docker network disconnect bridge uh-one
service_is Website unknown || fail "without internet, the service out there is not unknown"
[ -n "$(lost_since)" ] || fail "it doesn't say that there is no internet"
told "This server has no internet connection" || fail "nobody hears that there is no internet"
service_is Inbox up || fail "a service next door is not watched without internet"
[ "$(api "$base/api/admin/incidents" | jq length)" = "$incidents" ] || fail "there are incidents because of our own connection"
docker network connect bridge uh-one
service_is Website up || fail "it is not up again with internet"
told "This server's internet connection is back" || fail "nobody hears that the internet is back"
[ -z "$(lost_since)" ] || fail "it still says that there is no internet"
service_is Gone down || fail "what was down before is not down any more"
next=$(date -u -d "$start + 1 day" +%FT%TZ)
api "$base/api/admin/maintenance" | jq -e --arg next "$next" 'any(.[]; .title == "Backup" and .repeats == "daily" and (.scheduled_start | sub("\\.[0-9]+"; "")) == $next)' > /dev/null || fail "the maintenance does not come back at $next: $(api "$base/api/admin/maintenance")"
docker rm -f uh-one uh-one-shop > /dev/null
docker network rm uh-one-room > /dev/null

echo "── Checks from several places"
# Three places reach the shop through one network, and the server can be cut off from it
docker network create uh-one-room > /dev/null
docker network create uh-one-world > /dev/null
docker run -d --name uh-one-shop --network uh-one-world traefik/whoami > /dev/null
shop_ip=$(docker inspect -f '{{(index .NetworkSettings.Networks "uh-one-world").IPAddress}}' uh-one-shop)
docker run -d --name uh-one --network uh-one-room -e ADMIN_PASSWORD=correct-horse-1 -e REMIND_AFTER=1m -e METRICS_SERVICES=true -p 18082:8080 "$image" > /dev/null
docker network connect uh-one-world uh-one
base=http://localhost:18082
wait_for "$base" || fail "it did not become ready with two networks"
token=$(sign_in "$base" correct-horse-1)
builtin_agent || fail "there is no built-in agent"
enroll=$(api "$base/api/admin/agent-groups" -d '{"name":"elsewhere"}' | jq -r .token)
place() { # name, more for docker run
  docker run -d --name "uh-one-$1" --network uh-one-room -e MASTER_URL=http://uh-one:8080 -e ENROLLMENT_TOKEN="$enroll" -e AGENT_NAME="$1" -e IN_CLUSTER=false \
    -e HEARTBEAT_INTERVAL=5 -e CONFIG_SYNC_INTERVAL=5 -e REPORT_INTERVAL=1 -e RECHECK_INTERVAL=2 "${@:2}" "$agent_image" > /dev/null
  docker network connect uh-one-world "uh-one-$1"
}
place frankfurt; place virginia
place quiet --sysctl net.ipv4.ping_group_range="1 0"
agent_id() { api "$base/api/admin/agents" | jq -r --arg n "$1" '.[] | select(.name == $n and .status == "active") | .id'; }
for i in $(seq 1 60); do [ -n "$(agent_id frankfurt)" ] && [ -n "$(agent_id virginia)" ] && [ -n "$(agent_id quiet)" ] && break; sleep 1; done
frankfurt=$(agent_id frankfurt) virginia=$(agent_id virginia)
[ -n "$frankfurt" ] && [ -n "$virginia" ] || fail "the agents did not enroll" uh-one-frankfurt
add Shop http "http://$shop_ip/" "{\"also_from\": [\"$frankfurt\", \"$virginia\"]}"
add Pinged ping "$shop_ip" "{\"also_from\": [\"$frankfurt\"]}"
api "$base/api/admin/alerts/channels" -o /dev/null -d "{\"name\":\"Phone\",\"type\":\"ntfy\",\"enabled\":true,\"config\":{\"server\":\"http://uh-one-inbox\",\"topic\":\"ops\"}}"
api "$base/api/admin/alerts/channels" -o /dev/null -d '{"name":"Program","type":"webhook","enabled":true,"config":{"url":"http://uh-one-inbox/"}}'
# Two teams: one hears about the shop only, and one about a group where nothing goes down
add Itself http http://localhost:8080/livez '{"group_name": "Office"}'
shop=$(api "$base/api/admin/services" | jq -r '.[] | select(.name == "Shop") | .id')
team() { api "$base/api/admin/alerts/channels" -o /dev/null -d "{\"name\":\"$1\",\"type\":\"ntfy\",\"enabled\":true,\"config\":{\"server\":\"http://uh-one-inbox\",\"topic\":\"team\"},$2}"; }
team "Shop team" "\"only_services\":[\"$shop\"]"
team "Office team" '"only_groups":["Office"]'
docker run -d --name uh-one-inbox --network uh-one-room traefik/whoami > /dev/null
code=$(curl -s -o /tmp/uh-answer -w '%{http_code}' -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$base/api/admin/services" \
  -d "{\"name\":\"Quiet\",\"type\":\"ping\",\"url\":\"$shop_ip\",\"agent_id\":\"$(agent_id quiet)\"}")
[ "$code" = 400 ] && grep -q "may not send pings" /tmp/uh-answer || fail "an agent that may not send pings: $code $(cat /tmp/uh-answer)" uh-one-quiet
places_say() { # service, jq filter on the details
  id=$(api "$base/api/admin/services" | jq -r --arg n "$1" '.[] | select(.name == $n) | .id')
  for i in $(seq 1 60); do api "$base/api/admin/services/$id" > /tmp/uh-answer; jq -e "$2" /tmp/uh-answer > /dev/null && return; sleep 1; done
  jq -c '{status: .service.status, places}' /tmp/uh-answer
  return 1
}
places_say Shop '.service.status == "up" and (.places | length == 3) and all(.places[]; .check.is_up)' || fail "the shop is not up from all three places" uh-one-frankfurt
places_say Pinged '.service.status == "up" and (.places | length == 2) and all(.places[]; .check.is_up)' || fail "the pings don't arrive" uh-one-frankfurt
docker network disconnect uh-one-world uh-one
places_say Shop '[.places[] | .check.is_up] == [false, true, true]' || fail "the server still reaches the shop"
sleep 8 # some more failures
places_say Shop '.service.status == "up" and .places[0].failing_since != null' || fail "one place alone makes the shop go down"
api "$base/api/admin/services" | jq -e '.[] | select(.name == "Shop") | .failing_from == ["this server"]' > /dev/null || fail "the list doesn't say from where the shop can't be reached"
api "$base/api/admin/incidents" | jq -e 'all(.[]; .title | startswith("Shop") | not)' > /dev/null || fail "there is an incident for one place"
seen_from() { curl -fsS "$base/metrics" | sed -nE "s/^uptimehub_service_place_up\{.*service_name=\"Shop\".*agent=\"$1\".*\} ([01])$/\1/p"; }
[ "$(seen_from Built-in)$(seen_from frankfurt)$(seen_from virginia)" = 011 ] || fail "the metrics don't say who reaches the shop: $(curl -fsS "$base/metrics" | grep _place_up)"
docker stop uh-one-shop > /dev/null
service_is Shop down || fail "the shop is not down"
service_is Pinged down || fail "the ping is not down"
# The last place may not have looked yet when the incident opens
[[ "$(cause_of Shop)" =~ "from "(all|"2 of")" 3 places"$ ]] || fail "the incident doesn't say from where: $(cause_of Shop)"

echo "── A reminder, and I'm on it"
for i in $(seq 1 3); do told "Nobody is on it yet" && break; [ "$i" -lt 3 ] || fail "nobody is reminded of the outage"; done
sent=$(api "$base/api/admin/alerts/log" | jq -c '[.[] | select(.title | contains("Nobody is on it")) | .channel] | sort')
[ "$sent" = '["Phone","Shop team"]' ] || fail "the wrong channels are reminded, or too often: $sent"
incident=$(api "$base/api/admin/incidents" | jq -r '[.[] | select(.title | startswith("Shop "))][0].id')
api "$base/api/admin/incidents/$incident/taken" -X POST | jq -e '.taken_by != "" and .taken_at != null' > /dev/null || fail "nobody is on it"
told "is on it: " || fail "the team doesn't hear who is on it"
sent=$(api "$base/api/admin/alerts/log" | jq -c '[.[] | select(.title | contains("is on it: ")) | .channel] | sort')
[ "$sent" = '["Phone","Shop team"]' ] || fail "the wrong channels hear who is on it: $sent"
if curl -fsS "$base/api/incidents" | grep -q taken; then fail "visitors see who is on it"; fi
docker start uh-one-shop > /dev/null
service_is Shop up || fail "the shop is not up again"
[ "$(report "/api/admin/incidents/$incident/taken" -X POST -H "Authorization: Bearer $token")" = 409 ] || fail "somebody can look after what is over"
sent=$(api "$base/api/admin/alerts/log" | jq -c '[.[] | {channel, title}]')
jq -e 'any(.[]; .channel == "Phone" and (.title | test("Pinged|2 services"))) and any(.[]; .channel == "Shop team" and (.title | contains("Shop")))' <<< "$sent" > /dev/null || fail "a team hears nothing: $sent"
jq -e 'all(.[]; .channel != "Office team" and (.channel != "Shop team" or (.title | test("Pinged|services") | not)))' <<< "$sent" > /dev/null || fail "a team hears about the services of others: $sent"
docker rm -f uh-one uh-one-shop uh-one-inbox uh-one-frankfurt uh-one-virginia uh-one-quiet > /dev/null
docker network rm uh-one-room uh-one-world > /dev/null

echo "── News by email for visitors, with a real mail server"
base=http://localhost:18084 inbox=http://localhost:18087
docker run -d --name uh-one-mail -p 18087:8025 -p 18088:1025 -e MP_SMTP_AUTH="uptimehub:a-secret" -e MP_SMTP_AUTH_ALLOW_INSECURE=true axllent/mailpit:v1.31.5 > /dev/null
docker run -d --name uh-one --network host -e APP_PORT=18084 -e ADMIN_PASSWORD=correct-horse-1 -e PUBLIC_URL=$base \
  -e SMTP_HOST=localhost -e SMTP_PORT=18088 -e SMTP_USER=uptimehub -e SMTP_PASSWORD=a-secret -e SMTP_FROM=status@example.com "$image" > /dev/null
wait_for "$base" || fail "it did not become ready with a mail server"
token=$(sign_in "$base" correct-horse-1)
builtin_agent || fail "there is no built-in agent"
visitor() { curl -fsS -H 'X-UptimeHub-Page: 1' -H 'Content-Type: application/json' -o /dev/null "$base/api/subscribers$1" -d "$2"; }
letter() { # words in the subject: waits for the email to the visitor
  for i in $(seq 1 "${2:-30}"); do
    id=$(curl -fsS "$inbox/api/v1/messages" | jq -r --arg s "$1" '[.messages[] | select(.To[0].Address == "visitor@example.com" and (.Subject | contains($s)))][0].ID // empty')
    [ -n "$id" ] && return
    sleep 1
  done
  return 1
}
visitor "" '{"email":"Visitor@example.com","language":"de"}' || fail "nobody can sign up"
letter "Bitte bestätigen" || fail "the email with the link did not arrive"
link=$(curl -fsS "$inbox/api/v1/message/$id" | jq -r .Text | grep -oE 'confirm=[0-9a-f]{64}' | cut -d= -f2)
visitor /confirm "{\"token\":\"$link\"}" || fail "the link does not work"
for service in Shop:true Payroll:false; do
  api "$base/api/admin/services" -o /dev/null -d "{\"name\":\"${service%:*}\",\"type\":\"tcp\",\"url\":\"localhost:18089\",\"agent_id\":\"$agent\",\"check_interval\":5,\"failure_threshold\":1,\"is_public\":${service#*:}}"
  service_is "${service%:*}" down || fail "${service%:*} is not down"
done
letter Shop 240 || fail "the visitor hears nothing about the incident"
curl -fsS "$inbox/api/v1/message/$id" | jq -r .Text > /tmp/uh-answer
grep -q "Shop ist ausgefallen" /tmp/uh-answer || fail "the email doesn't say what happened, in German: $(cat /tmp/uh-answer)"
if curl -fsS "$inbox/api/v1/messages" | grep -q Payroll || grep -q "Payroll\|18089" /tmp/uh-answer; then fail "the email tells too much"; fi
leave=$(curl -fsS "$inbox/api/v1/message/$id/headers" | jq -r '."List-Unsubscribe"[0]' | tr -d '<>')
curl -fsS -o /dev/null "$leave" -d 'List-Unsubscribe=One-Click' || fail "the unsubscribe button of mail programs does not work"
[ "$(api "$base/api/admin/subscribers" | jq '.confirmed + .waiting')" = 0 ] || fail "the address is still there"
docker rm -f uh-one uh-one-mail > /dev/null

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
grep -q "data-t=operational>" <<< "$page" && grep -q ">Shop<" <<< "$page" || fail "the copy doesn't show the public service" uh-one-storage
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
