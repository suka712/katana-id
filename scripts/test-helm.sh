#!/usr/bin/env bash
# Installs infra/helm on a throwaway cluster on this machine (kind: one control
# plane, two workers), then, under load, rolls out a new version, tries a broken
# one and empties a node. No request may fail, every check has to be in the audit
# log, the autoscaler has to react, and no pod may need a restart.
#
# Needs Docker, kind, helm and kubectl. It uses a kubeconfig of its own, so it
# can't touch any other cluster.
set -euo pipefail
cd "$(dirname "$0")/.."
CLUSTER=katana-test
TMP=$(mktemp -d)
export KUBECONFIG="$TMP/kubeconfig"
cleanup() { kind delete cluster --name $CLUSTER >/dev/null 2>&1 || true; rm -rf "$TMP"; }
trap cleanup EXIT
step() { echo "== $*"; }

step "images, and a cluster"
(
  docker build -q --target server -t katana-server:one server >/dev/null # the others reuse its build
  docker build -q --target verifier -t katana-verifier:one server >/dev/null
  docker build -q --target audit -t katana-audit:one server >/dev/null
  for t in server verifier audit; do docker tag katana-$t:one katana-$t:two; done
) & IMAGES=$!
kind create cluster --name $CLUSTER --quiet --config - <<'YAML'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes: [{ role: control-plane }, { role: worker }, { role: worker }]
YAML
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.9.2/components.yaml >/dev/null
kubectl -n kube-system patch deployment metrics-server --type json \
  -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]' >/dev/null
kubectl apply -f infra/helm/test/deps.yaml >/dev/null # pulls while ours are loaded
wait $IMAGES
kind load docker-image --name $CLUSTER katana-{server,verifier,audit}:{one,two} >"$TMP/load" 2>&1 || { cat "$TMP/load" >&2; exit 1; }
kubectl wait --for=condition=Available deployment --all --timeout=300s >/dev/null
kubectl wait --for=condition=Ready pod/load --timeout=120s >/dev/null

release() { helm upgrade --install katana infra/helm -f infra/helm/test/values.yaml --set image.tag="$1" --wait --timeout "$2"; }
step "helm install"
release one 5m >/dev/null
kubectl get pods -o wide -l app.kubernetes.io/instance=katana | awk '{print "   " $1, $2, $3, $7}'

step "a grant and a token"
sql() { kubectl exec deploy/postgres -- psql -qtAX -U postgres -c "$1"; }
curl_in() { kubectl exec load -- curl -sf "$@"; }
json() { python3 -c "import json,sys; print(json.load(sys.stdin)['$1'])"; }
sql "INSERT INTO users (username, email) VALUES ('demo', 'demo@example.com')"
SESSION=$(sql "INSERT INTO sessions (email, expires_at) VALUES ('demo@example.com', now() + interval '1 hour') RETURNING token")
SECRET=$(curl_in http://katana-server/v1/grants -b "session=$SESSION" -d '{"agent_id":"scheduler-7","scopes":["events:write"],"audiences":["calendar"],"days":1}' | json secret)
token() {
  curl_in http://katana-server/v1/token -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange -d subject_token="$SECRET" \
    -d subject_token_type=urn:katana:token-type:grant -d actor_token=scheduler-7 -d actor_token_type=urn:katana:token-type:agent-id \
    -d audience=calendar -d scope=events:write | json access_token
}

LOADS=()
load() { # name, URL, processes: checks one token until /tmp/stop exists
  TOKEN=$(token)
  kubectl exec load -- sh -c "rm -f /tmp/stop; for i in \$(seq $3); do (while [ ! -e /tmp/stop ]; do
    curl -s -o /dev/null -w '%{http_code}\n' -X POST -H 'Authorization: Bearer $TOKEN' '$2/v1/verify?aud=calendar&n=[1-50]'; done > /tmp/$1.\$i) & done; wait" &
  LOADS+=($!)
}
stop_load() { kubectl exec load -- touch /tmp/stop; wait "${LOADS[@]}"; LOADS=(); }
answers() { # every answer has to be a 200
  kubectl exec load -- sh -c "cat /tmp/$1.*" | sort | uniq -c | sed "s/^/   $1:/"
  [[ $(kubectl exec load -- sh -c "cat /tmp/$1.* | sort -u") == 200 ]]
}
on() { kubectl get pods -l app.kubernetes.io/name=katana-server -o jsonpath='{range .items[?(@.status.phase=="Running")]}{.spec.containers[0].image}{"\n"}{end}' | sort | uniq -c; }

step "under load: a new version, a broken one, and a node taken away"
load server http://katana-server 3
load verifier http://katana-verifier 3
sleep 3
release two 5m >/dev/null; on
! release broken 20s >/dev/null 2>&1 || { echo "a missing image was rolled out" >&2; exit 1; }
[[ $(kubectl get pods -o jsonpath='{.items[*].spec.containers[*].image}') == *katana-server:broken* ]] || { echo "the broken version was never tried" >&2; exit 1; }
helm rollback katana --wait --timeout 3m >/dev/null; on
NODE=$(kubectl get pod -l app.kubernetes.io/name=katana-server -o jsonpath='{.items[0].spec.nodeName}')
kubectl drain "$NODE" --ignore-daemonsets --delete-emptydir-data --timeout=180s >/dev/null 2>&1
kubectl uncordon "$NODE" >/dev/null
desired() { kubectl get hpa katana-server -o jsonpath='{.status.desiredReplicas}'; }
for _ in $(seq 30); do (( $(desired) > 2 )) && break; sleep 2; done
N=$(desired)
kubectl get hpa | sed 's/^/   /'
stop_load
answers server; answers verifier
(( N > 2 )) || { echo "the autoscaler left it at $N pods" >&2; exit 1; }
RESTARTS=$(kubectl get pods -l app.kubernetes.io/instance=katana -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.status.containerStatuses[0].restartCount}{"\n"}{end}' | awk '$2 > 0')
[[ -z $RESTARTS ]] || { echo "restarted: $RESTARTS" >&2; exit 1; }

step "the audit log has every check, once"
WANT=$(kubectl exec load -- sh -c 'cat /tmp/verifier.* | wc -l' | tr -d ' ')
events() { kubectl exec deploy/clickhouse -- clickhouse-client -u katana --password test-only -q "SELECT count() FROM katana.audit_events"; }
for _ in $(seq 30); do GOT=$(events); (( GOT >= WANT )) && break; sleep 2; done
sleep 5; GOT=$(events) # nothing twice, either
echo "   $WANT checks, $GOT events"
[[ $GOT == "$WANT" ]] || exit 1
echo "All good"
