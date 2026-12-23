#!/bin/sh
# CI: run the micro benchmarks for this commit and for its base on the same
# runner, then flag any that got more than 10% slower (exit 3).
set -eu
cd "$(dirname "$0")/../server"
COUNT="${BENCH_COUNT:-6}"
BENCH='^Benchmark(VerifyCached|VerifyCold|Issue)$'
run() { go test -run '^$' -bench "$BENCH" -benchmem -count "$COUNT" ./agenttoken; }

if [ "${CI_COMMIT_BRANCH:-}" = "${CI_DEFAULT_BRANCH:-main}" ]; then
  BASE="${CI_COMMIT_BEFORE_SHA:-}"
  case "$BASE" in ''|0000000000000000000000000000000000000000) BASE="HEAD~1" ;; esac
  git fetch -q --depth=50 origin "${CI_DEFAULT_BRANCH:-main}" || true
else
  git fetch -q --depth=200 origin "${CI_DEFAULT_BRANCH:-main}"
  BASE="$(git merge-base FETCH_HEAD HEAD)"
fi
echo "base: $BASE"

mkdir -p ../bench/ci
run | tee ../bench/ci/new.txt
rm -f ../bench/ci/old.txt
BASEDIR="$(mktemp -d)/base"
trap 'git worktree remove --force "$BASEDIR" 2>/dev/null || true' EXIT
if git worktree add -q --detach "$BASEDIR" "$BASE" 2>/dev/null && [ -d "$BASEDIR/server/agenttoken" ]; then
  (cd "$BASEDIR/server" && run) | tee ../bench/ci/old.txt
else
  echo "the base has no agenttoken package yet: nothing to compare"
fi
# Built first: `go run` would turn exit 3 (a warning in CI) into exit 1 (a failure).
go build -o "$(dirname "$BASEDIR")/katana-bench" ./cmd/katana-bench
"$(dirname "$BASEDIR")/katana-bench" compare -threshold 10 ../bench/ci/old.txt ../bench/ci/new.txt
