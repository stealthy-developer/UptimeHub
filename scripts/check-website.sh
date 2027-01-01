#!/usr/bin/env bash
# Watches a website the way the docs describe it for one server: HTTPS with
# compose.https.yaml, a setup from a file, and alerts on a phone. The website
# and the phone are stand-ins, and the website loses its text, gets slow and
# goes away. Needs Docker, curl and jq, and the ports 80 and 443.
#
#   ./scripts/check-website.sh            this code
#   ./scripts/check-website.sh release    the last release, from the registry
#
# INTERVAL=1m checks as often as a real setup would and also waits for the
# alert about slow answers, which takes about 25 minutes.
set -euo pipefail
cd "$(dirname "$0")/.."
interval=${INTERVAL:-5s}
version=website-check
if [ "${1:-}" = release ]; then
  version=$(git ls-remote --tags --refs https://github.com/stealthy-developer/UptimeHub 'v*' | sed 's|.*/v||' | grep -v -- - | sort -V | tail -1)
fi
work=$(mktemp -d)
site=uh-website-site
compose() { docker compose -p uh-website -f "$work/compose.https.yaml" -f "$work/here.yaml" "$@"; }
cleanup() {
  docker rm -f "$site" > /dev/null 2>&1 || true
  compose down -v > /dev/null 2>&1 || true
}
trap cleanup EXIT
fail() { echo "::error::$1"; sudo -n ss -ltnp 2> /dev/null | grep -E ':(80|443) ' || true; compose logs --tail 40 || true; cat "$work/site/inbox" || true; exit 1; }

mkdir "$work/config" "$work/site"
cp deploy/docker/compose.https.yaml "$work/"
# Some of GitHub's machines use port 443 of 127.0.0.2 themselves
cat > "$work/here.yaml" << 'YAML'
services:
  caddy:
    ports: !override ["127.0.0.1:80:80", "127.0.0.1:443:443"]
YAML
if [ "${1:-}" != release ]; then
  docker build -q -t "ghcr.io/stealthy-developer/uptimehub-master:$version" -f master/Dockerfile . > /dev/null
fi

# The website: what it answers is in the file "mode". What is posted to it, as
# an ntfy server would get it, ends up in the file "inbox".
cat > "$work/site/site.py" << 'PY'
import http.server, pathlib, time
here = pathlib.Path("/site")
class Site(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with open(here / "visits", "a") as f: f.write(self.headers.get("User-Agent", "") + "\n")
        mode = (here / "mode").read_text().strip()
        if mode == "slow": time.sleep(4)
        page = b"<h1>Something went wrong</h1>" if mode == "blank" else b"<h1>Add to basket</h1>"
        self.send_response(200); self.end_headers(); self.wfile.write(page)
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        with open(here / "inbox", "ab") as f: f.write(body.replace(b"\n", b" ") + b"\n")
        self.send_response(200); self.end_headers()
    def log_message(self, *args): pass
http.server.ThreadingHTTPServer(("", 8000), Site).serve_forever()
PY
echo good > "$work/site/mode"
touch "$work/site/inbox" "$work/site/visits"

cat > "$work/config/uptimehub.yaml" << YAML
status_page:
  title: "\${SITE_NAME} status"
services:
  - name: Website
    url: "\${SITE_URL}"
    text: "\${SITE_TEXT}"
    slow: 3s
    timeout: 15s
    interval: $interval
    public: true
alerts:
  - name: Phone
    type: ntfy
    config: { server: "\${NTFY_SERVER}", topic: "\${NTFY_TOPIC}" }
YAML
cat > "$work/.env" << ENV
DOMAIN=localhost
UPTIMEHUB_VERSION=$version
CONFIG_FILE=/etc/uptimehub/uptimehub.yaml
SITE_NAME=Example
SITE_URL=http://$site:8000/
SITE_TEXT=Add to basket
NTFY_SERVER=http://$site:8000
NTFY_TOPIC=example-status
ENV
chmod -R a+rX "$work"

echo "── UptimeHub $version with HTTPS, set up from a file"
docker run --rm -i "ghcr.io/stealthy-developer/uptimehub-master:$version" check-config - < "$work/config/uptimehub.yaml" || fail "check-config finds mistakes in a good file"
compose up -d 2> "$work/up" || { cat "$work/up"; fail "it does not start"; }
docker run -d --name "$site" --network uh-website_default -v "$work/site:/site" python:3-alpine python /site/site.py > /dev/null
for _ in $(seq 1 60); do
  compose cp caddy:/data/caddy/pki/authorities/local/root.crt "$work/root.crt" > /dev/null 2>&1 &&
    curl -fsS --cacert "$work/root.crt" https://localhost/readyz > /dev/null 2>&1 && break
  sleep 1
done
get() { curl -fsS --cacert "$work/root.crt" "$@"; }
get https://localhost/readyz > /dev/null || fail "it can't be reached with HTTPS"
[ "$(curl -s -o /dev/null -w '%{redirect_url}' http://localhost/)" = https://localhost/ ] || fail "HTTP doesn't lead to HTTPS"
[ -z "$(docker ps -q --filter name=uh-website-uptimehub --filter publish=8080)" ] || fail "port 8080 is open next to HTTPS"
pw=$(compose logs uptimehub 2>&1 | sed -nE 's/.*[Gg]enerated admin password[^:]*: *([0-9a-f]{16,}).*/\1/p' | tail -1)
[ -n "$pw" ] || fail "the log has no admin password"
get https://localhost/api/admin/login -H 'Content-Type: application/json' -d "{\"email\":\"admin@uptimehub.local\",\"password\":\"$pw\"}" | jq -e .token > /dev/null || fail "the password in the log doesn't work"
[ "$(get https://localhost/api/site | jq -r .title)" = "Example status" ] || fail "the status page doesn't look as the file says"

status() { get https://localhost/api/status | jq -r '.[] | select(.name == "Website") | .status'; }
turns() { # status, what happened
  local from=$SECONDS
  until [ "$(status)" = "$1" ]; do
    [ $((SECONDS - from)) -lt 600 ] || fail "$2: the website is '$(status)' and not '$1'"
    sleep 1
  done
  echo "$2: \"$1\" after $((SECONDS - from)) s"
}
heard() { # number of the alert, words in it
  local from=$SECONDS
  until [ "$(wc -l < "$work/site/inbox")" -ge "$1" ]; do
    [ $((SECONDS - from)) -lt 600 ] || fail "alert $1 did not arrive"
    sleep 1
  done
  sed -n "$1p" "$work/site/inbox" | jq -r '"   on the phone: " + .title + " | " + .message'
  sed -n "$1p" "$work/site/inbox" | grep -q "$2" || fail "alert $1 doesn't say \"$2\""
}

turns up "A page that is fine"
echo "── The page loses its text, and still says 200 OK"
echo blank > "$work/site/mode"
turns down "Without its text"
heard 1 "The expected text is not on the page"
# 1.4.0 and older said that it isn't responding, so this isn't for the last release
[ "${1:-}" = release ] || sed -n 1p "$work/site/inbox" | grep -q "responding, but does not show the expected content" || fail "the alert doesn't say that the website answers"
echo good > "$work/site/mode"
turns up "With its text again"
heard 2 "back up"
# It was down from the first failed check on, and not only from the alert on.
# 1.3.0 and older told less, so this isn't for the last release
[ "${1:-}" = release ] || sed -n 2p "$work/site/inbox" | grep -qE 'Was down for: ((1[5-9]|[2-9][0-9])s|[0-9]+m)' || fail "the alert says that the website was down for too short a time"
echo "── The page gets slow"
echo slow > "$work/site/mode"
turns degraded "With answers after 4 s"
alerts=2
if [ "$interval" != 5s ]; then
  heard 3 slow
  alerts=3
fi
echo good > "$work/site/mode"
turns up "Fast again"
if [ "$interval" != 5s ]; then
  heard 4 Website
  alerts=4
fi
echo "── The website goes away"
docker stop -t 1 "$site" > /dev/null
turns down "Without a server"
docker start "$site" > /dev/null
turns up "With a server again"
# The phone was gone together with the website, so it can't hear that the
# website is down until the website is back. That is old news by then.
from=$SECONDS
until tail -n +$((alerts + 1)) "$work/site/inbox" | grep -q "back up"; do
  [ $((SECONDS - from)) -lt 120 ] || fail "nobody hears that the website is back"
  sleep 1
done
sleep 12 # an alert that failed is tried again after 10 seconds
tail -n +$((alerts + 1)) "$work/site/inbox" | jq -r '"   on the phone: " + .title + " | " + .message'
# 1.3.0 and older told it all the same, so this isn't for the last release
[ "${1:-}" = release ] || tail -1 "$work/site/inbox" | grep -q "back up" || fail "the last thing people hear is that the website is down"
echo "visits to the website: $(wc -l < "$work/site/visits") in $SECONDS s"
