# Running and watching KatanaID

```bash
docker compose up --build -d   # everything, on this machine
scripts/try.sh                 # one agent's day, then the trace of one check
scripts/test-scale.sh          # kills a replica, then Redis, under load
```

Then open Grafana at <http://localhost:3000/d/katana> and Jaeger at
<http://localhost:16686>.

## Replicas

The stack runs three copies of the server behind nginx. They share nothing in
memory, so any of them can answer any request, and any of them can die:

| What | Where it is | When that is gone |
|---|---|---|
| Users, sessions, grants, the record of revocations | Postgres | Checks go on. Tokens can't be issued or revoked. |
| Rate limits | Redis (`REDIS_URL`), counted in one atomic step | Each replica counts alone until Redis is back |
| New revocations | A Redis stream every replica follows into its own memory, so a check never waits for Redis | Replicas read the record in Postgres four times a second |
| Signing keys | Nowhere: each replica works out the same ones from `SIGNING_SECRET` and the date | |

- A revocation is on the stream before the database commits it and before the
  caller hears back. If Redis doesn't answer, it goes out as soon as it does, or
  when the server next starts.
- Because keys follow from the secret, a restart or a deploy no longer ends live
  tokens. Changing the secret ends them all at once. Whoever has it can sign
  tokens: treat it like a private key. `openssl rand -base64 32` makes one.
- nginx sends a request again when a replica breaks off, but only where twice is
  harmless: `/v1/token`, `/v1/verify`, `/v1/revoke`. A second token for the same
  grant changes nothing, so issuing needs no idempotency keys.
- Redis needs no persistence. Limits start over, and revocations are in
  Postgres.
- Without `REDIS_URL` a server runs alone, as before.

`scripts/test-scale.sh` proves it: `kill -9` on one replica, then on Redis, with
1,000 checks a second running and an agent getting, using and revoking tokens.
Dev-only, on a MacBook Air (Dec 22, 2026):

| | |
|---|---|
| Requests that failed, of 30,000 checks and 136 token round trips | **0** |
| Check through nginx, p50 / p99 | 0.7 ms / 1.5 ms |

How long a revocation takes, from sending the request until the token is refused
(200 of them, one machine, no network in between):

| Refused by | p50 | p99 | Slowest |
|---|---|---|---|
| The last of three replicas | 0.8 ms | 2.1 ms | 3.8 ms |
| A verifier on the bus (NATS) | 0.8 ms | 3.1 ms | 5.0 ms |
| A verifier on the public feed, through nginx | 0.6 ms | 1.7 ms | 3.2 ms |
| All replicas and the feed, while a replica and Redis are killed | 1.2 ms | | 535 ms |

Real networks add their own delay to each. The test fails if any revocation takes
over a second, also during the kills.

With nginx's second tries turned off, the same run fails: a check that was under
way on the killed replica gets a 502.

## Logs

JSON on standard error, one line per event, from every process (`slog`).
`LOG_LEVEL` is `debug`, `info`, `warn` or `error`; `LOG_FORMAT=text` is easier
to read.

```json
{"time":"...","level":"INFO","msg":"request","service":"katana-server","method":"POST","route":"/v1/grants","status":201,"ms":4.1,"bytes":312,"request_id":"req_9f1c...","trace_id":"0af7...","span_id":"b7ad..."}
```

- **One id everywhere.** `request_id` is also in the `X-Request-Id` response
  header and in error bodies, so a user's error message leads to its log lines.
  A traced request's lines carry its `trace_id` too.
- **What is never logged:** tokens, grant secrets, sessions, email addresses,
  query strings, or the ids in a path (`/v1/grants/{id}`, not which one).
- Checks, key fetches and health probes are logged only at `debug`. Metrics
  count them, and the audit log records the ones that matter.

## Metrics

Prometheus metrics, on an address of their own, which should stay private:
`METRICS_ADDR` for the server, `-metrics` for `katana-verifier`, and
`/metrics` on `katana-audit`'s `-addr`.

| Metric | What |
|---|---|
| `katana_verify_duration_seconds{cached}` | Time to answer a check, in the process. `cached="false"` means the signature was checked. |
| `katana_verifications_total{result}` | Checks: `ok`, `expired`, `revoked`, `denied`, ... |
| `katana_token_exchanges_total{result}` | Tokens asked for: `ok` when issued, or the OAuth error |
| `katana_revocations_total{kind}` | Revocations made by this process |
| `katana_revocations_applied_total{kind}` | Revocations in force here, wherever they were made |
| `katana_revocation_lag_seconds` | From a revocation being recorded to it taking effect here |
| `katana_revocation_bus_down_seconds` | How long this process has been cut off from revocations |
| `katana_revocation_feed_connections` | Verifiers on the public feed of revocations |
| `katana_rate_limited_total{limit}` | Requests refused by a rate limit |
| `katana_rate_limit_alone_total` | Times this replica counted alone because Redis didn't answer |
| `katana_audit_events_total{state}` | Audit events emitted, published, dropped |
| `katana_audit_stored_events_total`, `katana_audit_backlog_batches` | Audit events in ClickHouse, and batches waiting for it |
| `katana_http_requests_total`, `katana_http_request_duration_seconds` | Every request, by route |

Labels only take a few fixed values. Users, agents and tools are in the audit
log, where a new one costs a row and not a time series.

Lag compares two machines' clocks, so it is as good as their clocks are.

[`prometheus/alerts.yml`](prometheus/alerts.yml) pages on slow checks, late
revocations and lost audit events; `alerts_test.yml` tests each with
`promtool test rules`. The dashboard is
[`grafana/dashboards/katana.json`](grafana/dashboards/katana.json).

## The live server

The live server is small, so it only answers questions. A Prometheus on ksx, a home
server, asks each replica and the machine itself every 30 seconds, at
`https://api.katanaid.com/internal/metrics/<server1, server2, server3 or host>`.
Without the right token that is a 404. As the questions come in by the front door, a
dead certificate or DNS name shows up too.

```bash
ops/ksx/install.sh you@example.com     # who gets the alerts; needs an AWS login
```

That sets ksx up, or updates it after a change to [`ksx/`](ksx), the alerts or the
dashboard. It runs a Prometheus and an Alertmanager of its own, for ksx's user,
reachable from ksx only. To the Grafana that is there already it adds one data source
and one dashboard, and restarts it the first time.

Alerts go by email through Resend, with the key that sends sign-in codes, so ksx
holds a copy of it. What pages:

- no replica answers for 2 minutes
- over 1% of requests end in a server error
- the server ran out of memory
- slow checks, late revocations, lost audit events

One replica down, little memory or disk left, and Redis gone are emails of the same
kind, marked `ticket`.

**What this misses:** nobody is told if ksx itself is off. And the live server sends
no traces: it has no memory to spare for a collector, and none runs elsewhere.

## Traces

Set `OTEL_EXPORTER_OTLP_ENDPOINT` and a process sends OpenTelemetry traces
there. 1% of requests are traced unless `OTEL_TRACES_SAMPLER` says otherwise.
One check is one trace across three processes:

```
katana-verifier  POST /v1/verify
katana-verifier    check                  signature, times, audience, revocation
katana-verifier    decide                 the policy
katana-verifier    audit publish          waiting for its batch, then NATS
katana-audit         audit store          waiting for its insert
katana-audit           INSERT audit_events
```

The answer doesn't wait for the last three: `Emit` returns at once. The trace
context travels in the batch's NATS header, so untraced events cost nothing
extra, and neither the event format nor the table changed.

A verifier beside a tool joins the tool's own trace (`traceparent`). The public
API doesn't let a stranger's header decide what it traces: it links to that
trace and starts its own.

## What it costs

Dev-only, on a MacBook Air (Dec 22, 2026), as `bench/README.md` explains.
`katana-bench http` at 20,000 req/s for 20 s, nine runs with and nine without,
taking turns:

| Verify over HTTP | Without | With metrics, request ids and tracing set up |
|---|---|---|
| p50, median run | 84 µs | 87 µs |
| p99, median run | 171 µs | 188 µs |

Runs on this Mac spike whatever is running: one of the nine with had a p99 of
272 ms, and a published run without had 123 ms. In the handler alone
(`go test -bench VerifyHandler ./cmd/katana-verifier`), it adds 1.2 µs a check.
The check inside a Go program (`Verifier.Verify`) and `audit.Emit` cost what
they did before.
