#!/usr/bin/env bash
# Installs this checkout in a throwaway Kubernetes cluster, and upgrades the
# given release to it, the way people do: with Helm, and an agent that finds a
# labelled Service. Then it breaks that service with a new version and looks
# whether the incident says so. The fresh install gets its services from a file
# in the chart's values. A third install moves from its file to PostgreSQL.
# Needs Docker, kind, kubectl, helm and jq.
#
#   ./scripts/check-cluster.sh 0.3.0
set -euo pipefail
cd "$(dirname "$0")/.."
last=${1:?the release to upgrade from}
version=$(sed -n 's/^version: //p' deploy/helm/uptimehub/Chart.yaml)
cluster=uptimehub-check
registry=ghcr.io/stealthy-developer
export KUBECONFIG; KUBECONFIG=$(mktemp)
trap 'kill $(jobs -p) 2> /dev/null || true; kind delete cluster --name $cluster > /dev/null 2>&1 || true; rm -f "$KUBECONFIG"' EXIT
fail() {
  echo "::error::$1"
  kubectl get pods -A || true
  for ns in fresh upgraded moved; do
    for app in $(kubectl -n "$ns" get deploy,sts -o name 2> /dev/null); do echo "── $ns $app"; kubectl -n "$ns" logs "$app" --tail 30 2>&1 | grep -vi password || true; done
  done
  exit 1
}
wait_for() { # seconds, what, command...
  local limit=$1 what=$2 start=$SECONDS; shift 2
  until "$@" > /dev/null 2>&1; do
    [ $((SECONDS - start)) -lt "$limit" ] || fail "$what: not after $limit seconds"
    sleep 2
  done
  echo "   $what (after $((SECONDS - start)) s)"
}
open_master() { # namespace, local port: forwards it and signs in
  (while :; do kubectl -n "$1" port-forward svc/uptimehub-master "$2:8080" > /dev/null 2>&1 || true; sleep 1; done) &
  base=http://localhost:$2
  wait_for 60 "$1 answers" curl -fsS "$base/readyz"
  # The first log has the generated password; it stays the same later
  [ -n "${password:-}" ] || password=$(kubectl -n "$1" logs deploy/uptimehub-master | sed -nE 's/.*[Gg]enerated admin password[^:]*: *([0-9a-f]{16,}).*/\1/p' | tail -1)
  token=$(curl -fsS "$base/api/admin/login" -H 'Content-Type: application/json' -d "{\"email\":\"admin@uptimehub.local\",\"password\":\"$password\"}" | jq -r .token)
}
api() { local path=$1; shift; curl -fsS -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$base$path" "$@"; }
web_is() { [ "$(api /api/admin/services | jq -r '.[] | select(.discovery_key == "svc/demo/web") | .status')" = "$1" ]; }
image() { # tag, nginx's answer
  printf 'FROM nginx:alpine\nRUN echo "server { listen 80; location / { return %s; } }" > /etc/nginx/conf.d/default.conf\n' "$2" | docker build -q --provenance=false -t "demo-web:$1" - > /dev/null
}

echo "── Cluster and images"
kind create cluster --name $cluster --wait 60s > /dev/null 2>&1 &
cluster_ready=$!
docker build -q --provenance=false -t "$registry/uptimehub-master:$version" -f master/Dockerfile . > /dev/null &
master_ready=$!
docker build -q --provenance=false -t "$registry/uptimehub-agent:$version" -f agent/Dockerfile . > /dev/null &
agent_ready=$!
image 1 200; image 2 503
wait $cluster_ready; wait $master_ready; wait $agent_ready
kind load docker-image --name $cluster "$registry/uptimehub-master:$version" "$registry/uptimehub-agent:$version" demo-web:1 demo-web:2 > /dev/null 2>&1
# Before the timing starts: how long a download takes says nothing
docker exec $cluster-control-plane crictl pull "$(helm template t deploy/helm/uptimehub | sed -nE 's/^ *image: "?([^"]*postgres[^"]*)"?$/\1/p' | head -1)" > /dev/null
kubectl create namespace demo > /dev/null
kubectl -n demo create deployment web --image=demo-web:1 > /dev/null
kubectl -n demo expose deployment web --port=80 > /dev/null
kubectl -n demo label service web monitoring.enabled=true > /dev/null
# Only the kind of object is needed: nothing serves the route here
kubectl apply --server-side -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.3.0/standard-install.yaml > /dev/null

echo "── Fresh installs of $version and $last"
# At the same time, in namespaces of their own
file='{"services":[{"name":"Itself","url":"http://localhost:8080/livez","interval":"10s"}]}'
helm install uptimehub deploy/helm/uptimehub -n fresh --create-namespace --wait --timeout 4m --set-json "config=$file" > /dev/null &
fresh=$!
before_move=0.11.0
helm install uptimehub oci://$registry/charts/uptimehub --version $before_move -n moved --create-namespace --wait --timeout 4m --set sqlite.enabled=true > /dev/null 2>&1 &
moved=$!
helm install uptimehub oci://$registry/charts/uptimehub --version "$last" -n upgraded --create-namespace --wait --timeout 4m > /dev/null 2>&1 || fail "$last did not install"
wait $fresh || fail "$version did not install"
wait $moved || fail "$before_move did not install"
restarts=$(kubectl -n fresh get pods -l app.kubernetes.io/component=master -o jsonpath='{.items[0].status.containerStatuses[0].restartCount}')
[ "$restarts" = 0 ] || fail "the master restarted $restarts times while the database was starting"
echo "   the master waited for the database"

echo "── Agent of $last, turned on with an upgrade"
open_master upgraded 18090
helm upgrade uptimehub oci://$registry/charts/uptimehub --version "$last" -n upgraded --reuse-values --wait --timeout 4m \
  --set agent.enabled=true --set agent.enrollmentToken="$(api /api/admin/agent-groups -d '{"name":"local"}' | jq -r .token)" > /dev/null 2>&1
wait_for 180 "the labelled service is up" web_is up
before=$(api /api/admin/services | jq -S '[.[] | {id, name, type, url, is_public, agent_id}]')

echo "── Upgrade to $version"
helm upgrade uptimehub deploy/helm/uptimehub -n upgraded --reuse-values --wait --timeout 4m --set agent.watchChanges=true --set agent.allowPublic=true > /dev/null
wait_for 60 "the same password works" api /api/admin/me
[ "$before" = "$(api /api/admin/services | jq -S '[.[] | {id, name, type, url, is_public, agent_id}]')" ] || fail "the upgrade changed services"
knows_version() { api /api/admin/services | jq -e '.[] | select(.discovery_key == "svc/demo/web") | .version == "demo-web:1"'; }
wait_for 150 "the agent sees which version runs" knows_version

echo "── Annotations and a route"
kubectl -n demo annotate service web monitoring.name=Shop monitoring.group=Customers monitoring.interval=20s monitoring.public=true > /dev/null
kubectl apply -f - > /dev/null << YAML
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: { name: shop, namespace: demo, labels: { monitoring.enabled: "true" } }
spec:
  hostnames: [shop.example.com]
  rules: [{ backendRefs: [{ name: web, port: 80 }] }]
YAML
annotated() { api /api/admin/services | jq -e '.[] | select(.discovery_key == "svc/demo/web") | .name == "Shop" and .group_name == "Customers" and .check_interval == 20 and .is_public'; }
wait_for 150 "the annotations count" annotated
routed() { api /api/admin/services | jq -e 'any(.discovery_key == "route/demo/shop/shop.example.com" and .url == "https://shop.example.com/health" and (.is_public | not))'; }
wait_for 90 "the route is found" routed
kubectl -n demo delete httproute shop > /dev/null
unrouted() { api /api/admin/services | jq -e 'all(.discovery_key != "route/demo/shop/shop.example.com")'; }
wait_for 90 "the deleted route is gone" unrouted

echo "── Services from a file"
main_base=$base main_token=$token password=
open_master fresh 18091
from_file() { [ "$(api /api/admin/services | jq -r '.[] | .name + " " + .status + " " + .source')" = "$1 up file" ]; }
wait_for 60 "the service in the file is up" from_file Itself
# The first upgrade after an install restarts the master, because the generated
# secrets are looked up from then on. This one gets that out of the way.
helm upgrade uptimehub deploy/helm/uptimehub -n fresh --reuse-values --wait --timeout 4m > /dev/null
wait_for 60 "the file counts after a restart" from_file Itself
pod=$(kubectl -n fresh get pods -l app.kubernetes.io/component=master --field-selector status.phase=Running -o name)
helm upgrade uptimehub deploy/helm/uptimehub -n fresh --reuse-values --wait --timeout 4m --set-json "config=${file/Itself/Renamed}" > /dev/null
wait_for 150 "a changed file counts" from_file Renamed
[ "$pod" = "$(kubectl -n fresh get pods -l app.kubernetes.io/component=master --field-selector status.phase=Running -o name)" ] || fail "changing the file restarted the master"
self=$(api /api/admin/agents | jq -r '.[] | select(.built_in) | .id')
api /api/admin/services -o /dev/null -d "{\"name\":\"Pinged\",\"type\":\"ping\",\"url\":\"127.0.0.1\",\"agent_id\":\"$self\",\"check_interval\":10}" || fail "the master may not send pings"
pinged() { [ "$(api /api/admin/services | jq -r '.[] | select(.name == "Pinged") | .status')" = up ]; }
wait_for 60 "a ping is answered" pinged

echo "── From the file to PostgreSQL"
password=
open_master moved 18092
self=$(api /api/admin/agents | jq -r '.[] | select(.built_in) | .id')
api /api/admin/services -o /dev/null -d "{\"name\":\"Itself\",\"type\":\"http\",\"url\":\"http://localhost:8080/livez\",\"agent_id\":\"$self\",\"check_interval\":10}"
what() { api /api/admin/services | jq -S '[.[] | {id, name, type, url, agent_id}]'; }
in_file=$(what)
helm upgrade uptimehub deploy/helm/uptimehub -n moved --reuse-values --wait --timeout 4m --set sqlite.enabled=false --set sqlite.copyToPostgresql=true > /dev/null || fail "the move failed"
wait_for 60 "still signed in, with PostgreSQL" api /api/admin/me
kubectl -n moved get statefulset uptimehub-postgresql > /dev/null || fail "there is no PostgreSQL"
[ "$in_file" = "$(what)" ] || fail "the move changed services"
itself_is_up() { [ "$(api /api/admin/services | jq -r '.[].status')" = up ]; }
wait_for 60 "the service is checked" itself_is_up
kubectl -n moved rollout restart deploy/uptimehub-master > /dev/null
kubectl -n moved rollout status deploy/uptimehub-master --timeout 2m > /dev/null || fail "a restart copies again"
helm upgrade uptimehub deploy/helm/uptimehub -n moved --reuse-values --wait --timeout 4m --set sqlite.copyToPostgresql=false > /dev/null
wait_for 60 "the same without the old volume" api /api/admin/me
[ "$in_file" = "$(what)" ] || fail "something is gone after the move"
kubectl -n moved get pvc uptimehub-master-data > /dev/null || fail "the volume with the file is gone"
base=$main_base token=$main_token

echo "── A new version that doesn't work"
kubectl -n demo set image deployment/web demo-web=demo-web:2 > /dev/null
wait_for 180 "the service is down" web_is down
says_why() { api /api/admin/incidents | jq -e 'map(select(.service.discovery_key == "svc/demo/web"))[0] | .cause == "HTTP 503 Service Unavailable" and (.changes | any(.summary == "New version: demo-web:1 → demo-web:2"))'; }
wait_for 90 "the incident names the new version" says_why

echo "── What a good answer looks like, for an agent"
web=$(api /api/admin/services | jq -r '.[] | select(.discovery_key == "svc/demo/web") | .id')
expect() { api "/api/admin/services/$web" -o /dev/null -X PUT -d "{\"status_codes\":\"503\",\"expect_text\":\"$1\"}"; }
expect "Temporarily Unavailable"
wait_for 180 "the agent accepts the status code and finds the text" web_is up
expect "Add to basket"
wait_for 180 "the agent misses the text" web_is down

agent=$(api /api/admin/services | jq -r '.[] | select(.discovery_key == "svc/demo/web") | .agent_id')
api /api/admin/services -o /dev/null -d "{\"name\":\"Name\",\"type\":\"dns\",\"url\":\"web.demo.svc.cluster.local\",\"dns_record\":\"A\",\"expect_text\":\"$(kubectl -n demo get service web -o jsonpath='{.spec.clusterIP}')\",\"agent_id\":\"$agent\",\"check_interval\":10}"
name_is_up() { [ "$(api /api/admin/services | jq -r '.[] | select(.name == "Name") | .status')" = up ]; }
wait_for 120 "the agent looks up a DNS record" name_is_up

echo "── Back to $last"
helm rollback uptimehub 2 -n upgraded --wait --timeout 4m > /dev/null
kubectl -n demo set image deployment/web demo-web=demo-web:1 > /dev/null
wait_for 60 "the same password works" api /api/admin/me
wait_for 180 "the service is up again" web_is up
echo "all good"
