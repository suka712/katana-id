# KatanaID benchmarks

A number counts only if anyone can rerun it and get close. Every run here
writes a dated result file to `results/`, with the date, git commit, machine,
Go version, the exact command and the raw data (every run's ns/op, or the raw
HDR latency histogram). The table below is built from those files by
`katana-bench report`; don't edit it by hand.

**Labels.** `dev-only` results come from a developer machine (a fanless M2
MacBook Air with 4 performance and 4 efficiency cores, sharing the machine with
everything else open on it; Low Power Mode was on when checked on Dec 19, so
likely for earlier runs too). They show direction, not capacity, and are never quoted as
headline numbers. Only runs on the reference machines (two 8-vCPU AWS compute
instances in one zone: one server, one load generator) are labelled `headline`.

## What is measured

| Test | How | Target (to test against, not a claim) |
|---|---|---|
| Cached token checks | `BenchmarkVerifyCached`: 10,000 tokens already checked once, all cores checking at once | 5M/s on 8 vCPU |
| Cold token checks | `BenchmarkVerifyCold`: the same with the cache off, so every check verifies the Ed25519 signature | 100k/s on 8 vCPU |
| Token signing | `BenchmarkIssue`: the issuer's signing step, all cores | (issuance target, 20k/s at p99 under 10 ms, is measured over HTTP later) |
| Verify over HTTP | `katana-bench http` against `katana-verifier`: a fixed arrival rate (open loop), latency from when each request was due | 150k req/s at p99 under 2 ms |
| Policy decision | `bench/policy`: the 21 rules in `bench/policy/rules.policy` for four tools, given to Katana's engine and, through `policy.ToRego`, to OPA; the same 10,000 generated inputs; each decision timed alone on one goroutine, then decisions a second with every core busy | p99 under 20 µs, 5x faster than OPA on the same rules |
| Revocation reach | `katana-bench revoke`: 50 verifier processes follow the revocation bus, each with every test token already checked and cached; 1,000 token revocations go on the bus at a fixed rate; each verifier reports the moment it refuses a revoked token | p99 under 250 ms to 50 verifiers |
| Audit ingest | `katana-bench audit`: 4 emitter processes send plausible audit events at a fixed rate (open loop) through `audit.Emitter`, into a NATS stream on disk in its own process; `katana-audit`'s ingester, in another, moves them into ClickHouse; then ClickHouse is asked how many it holds, once each | 500k events/s for 10 minutes, zero lost |

The micro benchmarks live in `server/agenttoken/bench_test.go`. Each runs on
every core (`b.RunParallel`), 10 times; the table shows the median. ns/op is
wall time per check with all cores busy, so 1e9 / ns/op is the machine's throughput.

The load generator is open loop: it sends at the set rate whatever the server
does, and measures each request from the moment it was due, not the moment it
went out. A server that stalls shows up as latency instead of as fewer
requests (no coordinated omission). Each result also records the send lag, how
late the generator itself was: if that is high, the generator or the whole
machine stalled, not only the server.

HTTP results from before Dec 29, 2026 used an older generator that charged some
of its own delays to the server: it was up to 1 ms late on an idle Linux
machine, set up its workers after the clock had started, and used `net/http`'s
client, which ran out of CPU before the verifier did. Don't compare them with
later ones.

## Running

From `server/`:

```sh
# Micro benchmarks: 10 runs each, median recorded
go run ./cmd/katana-bench micro

# Verify over HTTP: a throwaway key, a verifier that trusts it, then load
go run ./cmd/katana-bench keys -dir /tmp/kb/keys
go run ./cmd/katana-verifier -issuer https://bench.katana.local -jwks /tmp/kb/keys/jwks.json -audience bench &
go run ./cmd/katana-bench http -keys /tmp/kb/keys -rate 20000 -duration 60s

# Revocation reach: NATS inside katana-bench, 50 verifier processes, 1,000 revocations at 100/s
go build -o /tmp/kb/ ./cmd/katana-bench && /tmp/kb/katana-bench revoke -verifiers 50 -revocations 1000 -rate 100

# Policy decisions, Katana against OPA. A module of its own, so OPA stays out of the server's dependencies
(cd ../bench/policy && go run . -duration 10s)

# Audit ingest: a local ClickHouse, then 500k events/s for 10 minutes
docker run -d --name katana-clickhouse -p 127.0.0.1:18123:8123 -e CLICKHOUSE_USER=katana \
  -e CLICKHOUSE_PASSWORD=dev -e CLICKHOUSE_DB=katana_bench clickhouse/clickhouse-server:26.11
/tmp/kb/katana-bench audit -clickhouse http://katana:dev@127.0.0.1:18123/katana_bench -rate 500000 -duration 10m
# How fast the ingester drains a backlog on its own: send first, ingest after
/tmp/kb/katana-bench audit -clickhouse ... -rate 500000 -duration 30s -ingest-after

# The highest rate that keeps p99 under 1 ms, five runs out of five
# (needs katana-bench, katana-verifier and keys/ in /tmp/kb)
python3 ../bench/ladder.py /tmp/kb 60 100:60000,50000,40000,30000 1600:80000,70000,60000,50000

# Rebuild the table below
go run ./cmd/katana-bench report
```

Build the binaries (`go build -o /tmp/kb/ ./cmd/...`) for real runs: `go run`
works but adds its own compile step to the clock. On one machine the load
generator and the verifier compete for the same cores, which is one more reason
Mac runs are `dev-only`. Pass `-note` to record anything unusual about a run.
Keep a Mac plugged in, open and under one `caffeinate -i` for the whole series,
not one per run: it can fall asleep in the gap.

### How the policy test keeps the comparison fair

Both engines get the same rules: `policy.ToRego` writes OPA's from the same
file. Before timing, the run checks that every engine decides every input the
same way, and `go test` in `bench/policy` checks the rules file on 20,000
inputs and 400 random policies on 200 inputs each (CI runs 2,000). OPA is
timed twice: given a Go map, which it converts on every call, and given input
it converted ahead, its fastest path. The speed-up quoted is against the
fastest. Each decision is timed alone, so its latency includes reading the
clock twice, a few tens of nanoseconds: that weighs on Katana, not on OPA.

### What the audit test counts

Every event an emitter is handed has a name, its emitter's node and a
sequence number, and every row in ClickHouse carries both. At the end the
run counts rows and distinct names for its own nodes: **lost** is events
sent but not stored, **duplicates** rows stored more than once, and the run
exits 4 if either isn't zero. Lag is from `Emit` until ClickHouse stored the
row (its `ingested` default), read with ClickHouse's t-digest quantiles; it
includes the emitters' 100 ms flush, the ingester's 1 s batching, and the
two clocks' difference (ClickHouse in Docker against the Mac). The emitters
time every 64th `Emit` call. The backlog peak is the most the stream held
waiting for ClickHouse: bounded means ingest kept up.

### What the revocation test times

From the moment a revocation was due to go on the bus (Katana publishes it
right after writing it to the database) until a verifier's next check of the
token says `revoked`. It doesn't include the HTTP call that asked for the
revocation or the database write before it. Sends are open loop, like the HTTP
test: each revocation's clock starts when it was due, so a slow publish can't
hide. Each of the 1,000 x 50 pairs is one sample ("per verifier"); "all 50 by"
is the slowest verifier per revocation. The fleet, the bus and the sender share
one machine, so they share one clock; it also means they share its cores.

## CI

On every pipeline that changes `server/`, the `bench` job runs the micro
benchmarks for the change and for its base (`main`, or the previous commit on
`main`) back to back on the same runner, and fails as a warning if any median
is more than 10% slower (`katana-bench compare`). Shared runners are noisy, so
a warning means "look", not "revert": rerun the job before acting on it.

## Findings so far (dev-only)

- **Audit ingest holds 250k events/s for 10 minutes on the Mac, with
  ClickHouse on the same machine** (Dec 19): 150M events, each stored once,
  none lost; the backlog never passed 47 MB, and lag from `Emit` to stored
  stayed at 0.6 s p50, 1.2 s max. At 500k/s it kept up for a minute (30M
  stored once, 1.2 s p99 lag) but not for ten (below). Drained on its own,
  the ingester stored 737k/s from a 15M backlog. One 250k/s run was voided:
  the Mac slept through 15 minutes of it; reruns are kept awake with
  `caffeinate`.
- **The audit benchmark caught a silent-loss bug in the first ingester**
  (Dec 18): 3,558,871 of 15M events acknowledged but never stored, reported
  as lost (exit 4). Near a flush deadline the ingester fetched with waits as
  short as 1 ms, so NATS delivered batches into pull requests the client had
  already given up on; two minutes later the stream sent them again, and the
  ingester, assuming batches arrive in order, took them for stored ones. It
  now uses the continuous pull iterator, assumes no order, and tracks each
  batch as on its way or stored (`server/audit/ingest.go`).
- **A missing audit event is always a counted one** (Dec 18). In the two
  10-minute runs at 500k/s the stream filled and emitters dropped 41.7M and
  77.2M of 300M events; ClickHouse held exactly the rest, each once. Drops
  are the designed answer to a full stream, so the 500k/s target failed on
  this machine; nothing went missing that wasn't counted.
- **On the Mac, ClickHouse is what runs out** (Dec 19). Every Katana process
  together (four emitters at 500k/s, NATS, the ingester) used about 1.3
  cores; ClickHouse's container used 2.7 cores at one minute and 5.7 by
  three, storing ~290k/s. Per row, measured on its own: about 1.15 µs
  parsing RowBinary over HTTP (one thread per insert), 0.37 µs writing,
  and ~0.33 µs every time a merge rewrites it. Long runs on this fanless
  MacBook Air slow 2 to 4 times as it heats, so its 10-minute numbers
  measure the laptop as much as the pipeline; the headline run puts
  ClickHouse on its own machine, as planned.
- **Codec and insert size don't change ClickHouse's CPU** (Dec 19, same
  rows, interleaved): ZSTD(1) and LZ4 both 370 ms per 100k rows inserted and
  33 ms merged; ZSTD 27% smaller. 200k- and 500k-row inserts cost the same
  per row; bigger ones make fewer parts to merge.
- **Emit costs 74 ns on one core, 46 ns with eight** (`go test -bench Emit
  ./audit`, no stream), without allocating. In the runs, with the machine
  saturated, every 64th call timed: ~0.2 to 0.7 µs at p50.

- **The check is not the cost of HTTP verify.** A CPU profile of
  `katana-verifier` at 30k req/s on the Mac (Dec 18) put the verify handler
  under 1% of its CPU: 41% went to read/write system calls, 24% to the network
  poller and 23% to the Go scheduler parking and waking threads. The verifier
  used about 40 µs of CPU per request. So the HTTP number mostly measures the
  network stack; the levers are fewer, busier connections or a batch endpoint,
  not the verifier code. Profile with `katana-verifier -pprof 127.0.0.1:6060`.
- **Verify over HTTP at 20k req/s: p99 0.13 to 0.16 ms, ten runs out of ten**
  (Dec 29): 60 seconds each, 12M requests, none failed; p50 0.07 to 0.08 ms,
  p99.9 0.23 to 0.66 ms, worst single request 21 ms. The verifier had its
  default settings and shared the M2 with the generator, over loopback: no
  network is included, and after its first use a token is answered from the
  cache. This replaces the two Dec 18 runs, whose 0.23 ms and 123 ms came from
  the older generator.
- **On the Mac, 50k req/s is the highest rate that kept p99 under 1 ms five
  times out of five** (Dec 29, `bench/ladder.py`, 60 seconds a run): p99 0.27
  to 0.36 ms with `GOGC=1600`, 15M requests, none failed. With default settings
  it was 30k, at 0.23 to 0.35 ms. Every higher rate failed at least once, and
  one failure ends a rate: with default settings, 40k passed three times and
  then hit 280 ms, 50k passed twice and then hit 58 ms. In the worst runs the
  generator was just as late as the verifier, so the whole Mac was stalling: it
  was in everyday use, in Low Power Mode. p99.9 went up to 16 ms at 50k and 53
  ms at 30k, so quote p99 only. Ten earlier runs at 60k and 80k are void: the
  Mac slept through some and was on battery and busy for the rest (none of them
  passed either).
- **What's left in the verifier's tail is mostly garbage collection** (Dec 29,
  single 6-second runs on an i5-11300H, verifier on two of its four cores). It
  keeps about 12 MB alive, so by default Go collects 26 times a second at 60k
  req/s. `GOGC=1600` took p99 from 1.3 ms to 0.16 ms there, and from 4.2 ms to
  2.2 ms at 100k, for about 200 MB more memory. It is an environment variable,
  so a busy verifier can have it today.

- **Policy decisions take 0.17 µs, 56 to 73 times faster than OPA** (Dec 18):
  on the same 21 rules and 10,000 inputs, Katana's engine decided in 167 ns
  at p50 and 375 ns at p99 in both runs, without allocating. OPA 1.23.3 took
  9 to 12 µs at p50 and 29 to 61 µs at p99. OPA's tail moves from run to run
  because it allocates on every decision, so its p99 rides on garbage
  collection; the p50 ratio is the steady one to quote. On all 8 cores:
  32 to 34 million decisions a second against 150,000 to 340,000.
- **A policy adds about 1 µs to a verify over HTTP** (Dec 19, `go test
  -bench Authorizer ./policy`): reading a three-field `Katana-Resource` header
  and deciding took 1.05 µs and 19 allocations, nearly all of it the JSON.
  Next to an HTTP round trip that is noise, so it stays simple for now.
- **No decision cache.** The plan had one in front of the policy engine. At
  under 0.2 µs a decision costs less than hashing its input would, so a cache
  would only add memory and staleness.
- **OPA's `not` is not plain negation around a call.** With an attribute
  missing, OPA treats `not x in [...]` and `not x < 5` as false, because it
  moves a call's arguments out of the `not` before negating; `not x == y`
  stays true. The random policies in `bench/policy` caught it; `ToRego`
  negates only helper rules, which OPA negates as expected.
- **Revocations reach 50 verifiers in single-digit milliseconds** (Dec 18):
  at 100 revocations a second, each verifier refused a revoked token within
  6.3 ms at p99, and all 50 within 8.9 ms, against a 250 ms target. No refusal
  went missing at any rate, from 50,000 to 500,000 per run. At 5,000/s
  the slowest verifier per revocation reached 98 ms at p99: the fleet, NATS and
  the sender share the Mac's 8 cores, so that tail is the machine filling up.
- **Faster at 1,000/s than at 100/s** (p50 0.63 ms against 3.0 ms per
  verifier), repeatably. Not yet explained; a guess, not a finding: at 100/s
  every message wakes 50 idle processes, and macOS takes time to wake them.
  Worth a look on Linux before the headline run.

## Results

<!-- results:start -->
| Date (UTC) | Label | Machine | Test | Result | Latency p50 / p99 / p99.9 | Commit |
|---|---|---|---|---|---|---|
| 2026-12-29 10:38 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.15 ms / **0.29 ms** / 7.70 ms | `e767ddd4a325` |
| 2026-12-29 10:37 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.14 ms / **0.27 ms** / 0.39 ms | `e767ddd4a325` |
| 2026-12-29 10:36 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.15 ms / **0.36 ms** / 8.74 ms | `e767ddd4a325` |
| 2026-12-29 10:35 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.16 ms / **0.31 ms** / 0.51 ms | `e767ddd4a325` |
| 2026-12-29 10:34 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.17 ms / **0.36 ms** / 16.09 ms | `e767ddd4a325` |
| 2026-12-29 10:32 | dev-only | Apple M2, 8 cores | Verify over HTTP at 60k req/s for 1m0s | **60k req/s**, 0 failed | 0.18 ms / **20.43 ms** / 50.56 ms | `e767ddd4a325` |
| 2026-12-29 10:31 | dev-only | Apple M2, 8 cores | Verify over HTTP at 70k req/s for 1m0s | **70k req/s**, 0 failed | 0.20 ms / **21.05 ms** / 92.35 ms | `e767ddd4a325` |
| 2026-12-29 10:30 | dev-only | Apple M2, 8 cores | Verify over HTTP at 80k req/s for 1m0s | **80k req/s**, 0 failed | 0.23 ms / **15.42 ms** / 84.22 ms | `e767ddd4a325` |
| 2026-12-29 10:29 | dev-only | Apple M2, 8 cores | Verify over HTTP at 90k req/s for 1m0s | **90k req/s**, 0 failed | 0.30 ms / **15.33 ms** / 36.77 ms | `e767ddd4a325` |
| 2026-12-29 10:28 | dev-only | Apple M2, 8 cores | Verify over HTTP at 30k req/s for 1m0s | **30k req/s**, 0 failed | 0.09 ms / **0.34 ms** / 27.63 ms | `e767ddd4a325` |
| 2026-12-29 10:27 | dev-only | Apple M2, 8 cores | Verify over HTTP at 30k req/s for 1m0s | **30k req/s**, 0 failed | 0.10 ms / **0.28 ms** / 9.46 ms | `e767ddd4a325` |
| 2026-12-29 10:26 | dev-only | Apple M2, 8 cores | Verify over HTTP at 30k req/s for 1m0s | **30k req/s**, 0 failed | 0.09 ms / **0.31 ms** / 36.96 ms | `e767ddd4a325` |
| 2026-12-29 10:25 | dev-only | Apple M2, 8 cores | Verify over HTTP at 30k req/s for 1m0s | **30k req/s**, 0 failed | 0.09 ms / **0.35 ms** / 33.63 ms | `e767ddd4a325` |
| 2026-12-29 10:24 | dev-only | Apple M2, 8 cores | Verify over HTTP at 30k req/s for 1m0s | **30k req/s**, 0 failed | 0.10 ms / **0.23 ms** / 52.51 ms | `e767ddd4a325` |
| 2026-12-29 10:23 | dev-only | Apple M2, 8 cores | Verify over HTTP at 40k req/s for 1m0s | **40k req/s**, 0 failed | 0.15 ms / **280.32 ms** / 475.13 ms | `e767ddd4a325` |
| 2026-12-29 10:22 | dev-only | Apple M2, 8 cores | Verify over HTTP at 40k req/s for 1m0s | **40k req/s**, 0 failed | 0.11 ms / **0.26 ms** / 12.76 ms | `e767ddd4a325` |
| 2026-12-29 10:20 | dev-only | Apple M2, 8 cores | Verify over HTTP at 40k req/s for 1m0s | **40k req/s**, 0 failed | 0.11 ms / **0.24 ms** / 0.54 ms | `e767ddd4a325` |
| 2026-12-29 10:19 | dev-only | Apple M2, 8 cores | Verify over HTTP at 40k req/s for 1m0s | **40k req/s**, 0 failed | 0.12 ms / **0.33 ms** / 28.35 ms | `e767ddd4a325` |
| 2026-12-29 10:18 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.20 ms / **58.11 ms** / 99.58 ms | `e767ddd4a325` |
| 2026-12-29 10:17 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.15 ms / **0.71 ms** / 6.83 ms | `e767ddd4a325` |
| 2026-12-29 10:16 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | **50k req/s**, 0 failed | 0.10 ms / **0.35 ms** / 6.87 ms | `e767ddd4a325` |
| 2026-12-29 10:15 | dev-only | Apple M2, 8 cores | Verify over HTTP at 60k req/s for 1m0s | **60k req/s**, 0 failed | 0.12 ms / **4.71 ms** / 20.64 ms | `e767ddd4a325` |
| 2026-12-29 10:12 | dev-only | Apple M2, 8 cores | Verify over HTTP at 70k req/s for 1m0s | **70k req/s**, 0 failed | 0.13 ms / **2.09 ms** / 17.89 ms | `e767ddd4a325` |
| 2026-12-29 04:32 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.14 ms** / 0.66 ms | `96bcdf2b3c44` |
| 2026-12-29 04:31 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.26 ms | `96bcdf2b3c44` |
| 2026-12-29 04:30 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.24 ms | `96bcdf2b3c44` |
| 2026-12-29 04:29 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.23 ms | `96bcdf2b3c44` |
| 2026-12-29 04:28 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.23 ms | `96bcdf2b3c44` |
| 2026-12-29 04:27 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.23 ms | `96bcdf2b3c44` |
| 2026-12-29 04:26 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.23 ms | `96bcdf2b3c44` |
| 2026-12-29 04:25 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.13 ms** / 0.24 ms | `96bcdf2b3c44` |
| 2026-12-29 04:24 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.07 ms / **0.14 ms** / 0.24 ms | `96bcdf2b3c44` |
| 2026-12-29 04:22 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.08 ms / **0.16 ms** / 0.32 ms | `96bcdf2b3c44` |
| 2026-12-18 21:30 | dev-only | Apple M2, 8 cores | Audit ingest alone: a backlog of 15.0M events on NATS, drained into ClickHouse | **737k events/s**, 0 lost, 0 duplicated | – | `92f562c2efba` |
| 2026-12-18 21:29 | dev-only | Apple M2, 8 cores | Audit ingest: 500k events/s for 1m0s from 4 emitters, through NATS on disk into ClickHouse (lag from Emit to stored) | **30.0M of 30.0M stored**, 0 lost, 0 duplicated; 491k stored/s | 653.05 ms / **1.2 s** / 1.2 s | `92f562c2efba` |
| 2026-12-18 21:28 | dev-only | Apple M2, 8 cores | Audit ingest: 250k events/s for 10m0s from 4 emitters, through NATS on disk into ClickHouse (lag from Emit to stored) | **150.0M of 150.0M stored**, 0 lost, 0 duplicated; 250k stored/s | 609.25 ms / **1.1 s** / 1.2 s | `cb6d1570baba` |
| 2026-12-18 20:45 | dev-only | Apple M2, 8 cores | Audit ingest: 500k events/s for 10m0s from 4 emitters, through NATS on disk into ClickHouse (lag from Emit to stored) | **222.8M of 300.0M stored**, 77.2M dropped by emitters (stream full), 0 unaccounted, 0 duplicated; 263k stored/s | 237.1 s / **311.7 s** / 313.9 s | `3d42196f839c` |
| 2026-12-18 18:34 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: Katana | **32.2M decisions/s** on all cores; **71x** faster than OPA 1.23.3, Go map input at p50 | 0.17 µs / **0.38 µs** / 0.46 µs | `78f80d00c47b` |
| 2026-12-18 18:34 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: OPA 1.23.3, input converted ahead | **153k decisions/s** on all cores | 12.26 µs / **35.30 µs** / 58.53 µs | `78f80d00c47b` |
| 2026-12-18 18:34 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: OPA 1.23.3, Go map input | **186k decisions/s** on all cores | 11.88 µs / **28.88 µs** / 65.18 µs | `78f80d00c47b` |
| 2026-12-18 18:33 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: Katana | **34.3M decisions/s** on all cores; **56x** faster than OPA 1.23.3, input converted ahead at p50 | 0.17 µs / **0.38 µs** / 0.46 µs | `78f80d00c47b` |
| 2026-12-18 18:33 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: OPA 1.23.3, input converted ahead | **343k decisions/s** on all cores | 9.38 µs / **61.05 µs** / 100.35 µs | `78f80d00c47b` |
| 2026-12-18 18:33 | dev-only | Apple M2, 8 cores | Policy decision, 21 rules: OPA 1.23.3, Go map input | **145k decisions/s** on all cores | 21.58 µs / **52.90 µs** / 103.81 µs | `78f80d00c47b` |
| 2026-12-18 18:04 | dev-only | Apple M2, 8 cores | Revocation reach: 5k revocations at 1000/s to 50 verifiers (per verifier) | **all 50 by 7.48 ms** at p99, 0 of 250000 reports missing | 0.63 ms / **3.69 ms** / 6.11 ms | `e348e91dba50` |
| 2026-12-18 18:04 | dev-only | Apple M2, 8 cores | Revocation reach: 10k revocations at 5000/s to 50 verifiers (per verifier) | **all 50 by 97.79 ms** at p99, 0 of 500000 reports missing | 1.94 ms / **8.57 ms** / 44.51 ms | `aebdb1ef8ea4` |
| 2026-12-18 18:03 | dev-only | Apple M2, 8 cores | Revocation reach: 1k revocations at 100/s to 50 verifiers (per verifier) | **all 50 by 8.87 ms** at p99, 0 of 50000 reports missing | 3.02 ms / **6.27 ms** / 8.96 ms | `aebdb1ef8ea4` |
| 2026-12-18 05:33 | dev-only | Apple M2, 8 cores | Verify over HTTP at 150k req/s for 1m0s | overloaded: 41k req/s of 150k asked, 5 failed | 24.8 s / **66.6 s** / 67.1 s | `df66b8f438a0` |
| 2026-12-18 05:29 | dev-only | Apple M2, 8 cores | Verify over HTTP at 100k req/s for 1m0s | overloaded: 40k req/s of 100k asked, 0 failed | 27.5 s / **66.6 s** / 67.0 s | `df66b8f438a0` |
| 2026-12-18 05:26 | dev-only | Apple M2, 8 cores | Verify over HTTP at 50k req/s for 1m0s | overloaded: 44k req/s of 50k asked, 1 failed | 8.2 s / **10.0 s** / 10.1 s | `df66b8f438a0` |
| 2026-12-18 05:25 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.10 ms / **0.23 ms** / 19.01 ms | `df66b8f438a0` |
| 2026-12-18 05:21 | dev-only | Apple M2, 8 cores | Verify over HTTP at 20k req/s for 1m0s | **20k req/s**, 0 failed | 0.09 ms / **123.26 ms** / 248.19 ms | `ef12bda6c99a` |
| 2026-12-18 05:20 | dev-only | Apple M2, 8 cores | Cached token checks, in-process | **36.5M checks/s** (median of 10) |  | `ef12bda6c99a` |
| 2026-12-18 05:20 | dev-only | Apple M2, 8 cores | Cold token checks (signature), in-process | **107k checks/s** (median of 10) |  | `ef12bda6c99a` |
| 2026-12-18 05:20 | dev-only | Apple M2, 8 cores | Token signing, in-process | **202k tokens/s** (median of 10) |  | `ef12bda6c99a` |
<!-- results:end -->
