# KatanaID benchmarks

A number counts only if anyone can rerun it and get close. Every run here
writes a dated result file to `results/`, with the date, git commit, machine,
Go version, the exact command and the raw data (every run's ns/op, or the raw
HDR latency histogram). The table below is built from those files by
`katana-bench report`; don't edit it by hand.

**Labels.** `dev-only` results come from a developer machine (an M2 Mac with 4
performance and 4 efficiency cores, sharing the machine with everything else
open on it). They show direction, not capacity, and are never quoted as
headline numbers. Only runs on the reference machines (two 8-vCPU AWS compute
instances in one zone: one server, one load generator) are labelled `headline`.

## What is measured

| Test | How | Target (to test against, not a claim) |
|---|---|---|
| Cached token checks | `BenchmarkVerifyCached`: 10,000 tokens already checked once, all cores checking at once | 5M/s on 8 vCPU |
| Cold token checks | `BenchmarkVerifyCold`: the same with the cache off, so every check verifies the Ed25519 signature | 100k/s on 8 vCPU |
| Token signing | `BenchmarkIssue`: the issuer's signing step, all cores | (issuance target, 20k/s at p99 under 10 ms, is measured over HTTP later) |
| Verify over HTTP | `katana-bench http` against `katana-verifier`: a fixed arrival rate (open loop), latency from when each request was due | 150k req/s at p99 under 2 ms |

The micro benchmarks live in `server/agenttoken/bench_test.go`. Each runs on
every core (`b.RunParallel`), 10 times; the table shows the median. ns/op is
wall time per check with all cores busy, so 1e9 / ns/op is the machine's throughput.

The load generator is open loop: it sends at the set rate whatever the server
does, and measures each request from the moment it was due, not the moment it
went out. A server that stalls shows up as latency instead of as fewer
requests (no coordinated omission).

## Running

From `server/`:

```sh
# Micro benchmarks: 10 runs each, median recorded
go run ./cmd/katana-bench micro

# Verify over HTTP: a throwaway key, a verifier that trusts it, then load
go run ./cmd/katana-bench keys -dir /tmp/kb
go run ./cmd/katana-verifier -issuer https://bench.katana.local -jwks /tmp/kb/jwks.json -audience bench &
go run ./cmd/katana-bench http -keys /tmp/kb -rate 20000 -duration 60s

# Rebuild the table below
go run ./cmd/katana-bench report
```

Build the binaries (`go build -o /tmp/kb/ ./cmd/...`) for real runs: `go run`
works but adds its own compile step to the clock. On one machine the load
generator and the verifier compete for the same cores, which is one more reason
Mac runs are `dev-only`. Pass `-note` to record anything unusual about a run.

## CI

On every pipeline that changes `server/`, the `bench` job runs the micro
benchmarks for the change and for its base (`main`, or the previous commit on
`main`) back to back on the same runner, and fails as a warning if any median
is more than 10% slower (`katana-bench compare`). Shared runners are noisy, so
a warning means "look", not "revert": rerun the job before acting on it.

## Results

<!-- results:start -->
<!-- results:end -->
