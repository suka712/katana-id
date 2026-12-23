#!/usr/bin/env bash
# Runs the checks of .gitlab-ci.yml on this machine, in the same images, with
# throwaway databases. For when CI can't run, and before pushing.
#
#   scripts/ci-local.sh            every job
#   scripts/ci-local.sh server     one job: server, policy, alerts, terraform or client
set -euo pipefail
cd "$(dirname "$0")/.."

ID="katana-ci-$$"
# Module and build caches survive between runs; sources are mounted read-only.
GO=(docker run --rm --network "$ID" -v "$PWD:/src:ro" -v katana-ci-go:/go -v katana-ci-gocache:/root/.cache/go-build)

cleanup() {
  docker rm -f "$ID-postgres" "$ID-redis" "$ID-clickhouse" >/dev/null 2>&1 || true
  docker network rm "$ID" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker network create "$ID" >/dev/null

server() {
  docker run -d --name "$ID-postgres" --network "$ID" --network-alias postgres \
    -e POSTGRES_DB=test -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17 >/dev/null
  docker run -d --name "$ID-redis" --network "$ID" --network-alias redis redis:8-alpine >/dev/null
  docker run -d --name "$ID-clickhouse" --network "$ID" --network-alias clickhouse \
    -e CLICKHOUSE_DB=katana_test -e CLICKHOUSE_USER=katana -e CLICKHOUSE_PASSWORD=ci-only \
    clickhouse/clickhouse-server:26.11 >/dev/null
  "${GO[@]}" -w /src/server \
    -e TEST_DB_URL='postgres://postgres@postgres:5432/test?sslmode=disable' \
    -e TEST_REDIS_URL=redis://redis:6379/0 \
    -e TEST_CLICKHOUSE_URL=http://katana:ci-only@clickhouse:8123/katana_test \
    golang:1.27 bash -euc '
      test -z "$(gofmt -l .)" || { gofmt -l .; exit 1; }
      go mod tidy -diff
      go vet ./...
      for i in $(seq 60); do curl -sf http://clickhouse:8123/ping >/dev/null && break; sleep 1; done
      for i in $(seq 60); do (echo > /dev/tcp/postgres/5432) 2>/dev/null && break; sleep 1; done
      go test ./...
      go build -o /dev/null ./...'
}

policy() {
  "${GO[@]}" -w /src/bench/policy golang:1.27 bash -euc '
    test -z "$(gofmt -l .)" || { gofmt -l .; exit 1; }
    go vet ./...
    go test . -args -policies 2000'
}

alerts() {
  docker run --rm -v "$PWD/ops:/ops:ro" -w /ops/prometheus --entrypoint sh prom/prometheus:v3.9.0 -euc '
    promtool check config prometheus.yml
    promtool test rules alerts_test.yml
    ksx=$(mktemp -d) && cp alerts.yml ../ksx/prometheus.yml $ksx/ && touch $ksx/metrics-token
    promtool check config $ksx/prometheus.yml'
}

terraform() {
  # Copied: init writes next to the sources.
  docker run --rm -v "$PWD/infra:/src:ro" --entrypoint sh hashicorp/terraform:1.17.3 -euc '
    mkdir /infra && cd /src && tar --exclude=.terraform -cf - . | tar -xf - -C /infra && cd /infra
    terraform fmt -check -recursive -diff
    for d in box ecs/foundation ecs/service; do
      terraform -chdir=$d init -backend=false -input=false -lockfile=readonly >/dev/null
      terraform -chdir=$d validate
      terraform -chdir=$d test
    done'
}

client() {
  # Copied, so the image does not share node_modules with this machine.
  docker run --rm -v "$PWD/client:/src:ro" -v katana-ci-pnpm:/pnpm node:22 bash -euc '
    mkdir /app && cd /src && tar --exclude=./node_modules --exclude=./dist --exclude="./.env*" -cf - . | tar -xf - -C /app
    cd /app && corepack enable && pnpm config set store-dir /pnpm
    pnpm install --frozen-lockfile && pnpm run build'
}

(( $# )) || set -- server policy alerts terraform client
for job; do
  echo "== $job"
  "$job"
  echo "== $job passed"
done
