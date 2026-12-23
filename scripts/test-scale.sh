#!/usr/bin/env bash
# Proves that the server runs as several replicas: starts compose.yaml's three
# behind their load balancer, checks that they act as one (server/e2e), then
# kills one of them, and later Redis, under load. Every request has to work.
#
# It leaves the stack running: docker compose down -v removes it.
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose up --build --detach --quiet-pull
LOG=$(mktemp)
trap 'rm -f "$LOG"' EXIT

e2e() { # test name
  docker run --rm --network katana_default -v "$PWD/server:/src:ro" -w /src \
    -v katana-ci-go:/go -v katana-ci-gocache:/root/.cache/go-build \
    -e KATANA_E2E=1 -e KATANA_E2E_DB='postgres://katana:dev-only@postgres:5432/katana?sslmode=disable' \
    golang:1.27 go test ./e2e -count=1 -v -run "^$1\$"
}
for _ in $(seq 60); do curl -sf -o /dev/null localhost:8080/health && curl -sf -o /dev/null localhost:8090/health && break; sleep 1; done

e2e TestReplicasAgree

e2e TestNobodyNotices > "$LOG" 2>&1 &
RUN=$!
until grep -q 'load started' "$LOG"; do
  kill -0 $RUN 2>/dev/null || { cat "$LOG"; exit 1; }
  sleep 0.2
done
VICTIM=$(docker compose ps -q server | head -1)
step() { sleep "$1"; echo "    +$SECONDS s: $2"; }
SECONDS=0
step 5 "kill -9 one replica";  docker kill "$VICTIM" >/dev/null
step 8 "start it again";       docker start "$VICTIM" >/dev/null
step 5 "kill -9 Redis";        docker compose kill redis >/dev/null 2>&1
step 5 "start it again";       docker compose start redis >/dev/null 2>&1
STATUS=0; wait $RUN || STATUS=$?
cat "$LOG"
exit $STATUS
