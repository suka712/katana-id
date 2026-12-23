<p align="center">
  <img src="client/public/logo.svg" width="72" alt="KatanaID logo" />
</p>

<h1 align="center">KatanaID</h1>
<p align="center">Identity for AI agents: short-lived, scoped tokens that say who an agent is, who it acts for and what it may do.</p>

<p align="center">
  <a href="https://katanaid.com">katanaid.com</a> ·
  <a href="server/api/AGENTS.md">API guide</a> ·
  <a href="server/api/openapi.yaml">OpenAPI</a> ·
  <a href="bench/README.md">Benchmarks</a>
</p>

---

When an AI agent books a meeting for someone, the calendar on the other end
should know which agent this is, who it acts for, and whether it may do this
now. Handing agents a person's own API key answers none of that and can't be
taken back in part. KatanaID gives the agent a token for one task at one tool.
It lasts five minutes, and the person can revoke it at any time.

| Measured (dev-only: one M2 MacBook Air, Dec 2026) | Result |
|---|---|
| Verify over HTTP, 20,000 req/s for a minute | p50 0.10 ms, **p99 0.23 ms** (another run, on a busier Mac: p99 123 ms) |
| Verify in-process, token seen before / new | 36.5M/s / 107k/s on 8 cores |
| A revocation reaching 50 verifiers | **p99 6.3 ms** each, 8.9 ms for the last of the 50 |
| A policy decision (21 rules) | p50 0.17 µs, 56 to 73 times faster than OPA on the same rules |
| Audit events into ClickHouse | 250,000/s for 10 minutes: 150M stored once each, none lost |

These numbers show direction, not capacity: load generator and server share one
laptop. How each was measured, the raw data and what didn't work are in
[`bench/`](bench/README.md). Runs on AWS come next.

## How it works

```mermaid
flowchart LR
  person([Person]) -- "1. grants scopes on tools" --> api
  agent([AI agent]) -- "2. grant → 5-minute token" --> api
  agent -- "3. calls with the token" --> tool([Tool])
  tool -- "4. checks it" --> verifier[katana-verifier<br/>or the Go library]
  subgraph katana [KatanaID]
    api[API server]
    pg[(Postgres)]
    api --- pg
  end
  api -. "public keys (JWKS)" .-> verifier
  api -- "5. revocations" --> bus{{NATS JetStream}}
  bus --> verifier
  verifier -- "6. audit events" --> bus
  bus --> ingester[katana-audit] --> ch[(ClickHouse)]
```

1. **A person grants an agent** scopes on named tools, for up to 90 days. The
   agent never holds the person's own credentials.
2. **For each task the agent trades the grant for a token** (OAuth token
   exchange, RFC 8693): an Ed25519-signed JWT naming the agent, the person, the
   tool, the scopes and the task.
3. **The agent calls the tool** with that token, which no other tool accepts.
4. **The tool checks it** without calling KatanaID: in-process with the Go
   library, or through `katana-verifier` beside it. An optional policy file
   decides what each good token may do.
5. **Revoking is pushed** to every verifier, over HTTPS to those that run
   elsewhere: one token, one grant, one agent, or everything acting for a person.
6. **With `-audit`, every answer is recorded** in an audit log: which agent, for
   whom, and which rule decided.

A token, decoded:

```json
{
  "iss": "https://api.katanaid.com", "sub": "<user id>", "act": { "sub": "scheduler-7" },
  "aud": "calendar", "scope": "events:create", "task_id": "book-standup",
  "iat": 1766400000, "exp": 1766400300, "jti": "..."
}
```

## Try it

All of it on one machine, with dashboards and traces ([`ops/`](ops/README.md)):

```bash
docker compose up --build -d
scripts/try.sh         # a grant, a token, checks, a revocation, and the trace of one check
scripts/test-scale.sh  # kills one of three replicas, then Redis, under load: no request may fail
```

Or call by call, with a signed-in session:

```bash
# The person lets scheduler-7 create events on their calendar
curl -b "session=$SESSION" localhost:8080/v1/grants \
  -d '{"agent_id":"scheduler-7","scopes":["events:create"],"audiences":["calendar"]}'

# The agent trades the grant's secret for a token
curl localhost:8080/v1/token \
  -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
  -d subject_token=$GRANT -d subject_token_type=urn:katana:token-type:grant \
  -d actor_token=scheduler-7 -d actor_token_type=urn:katana:token-type:agent-id \
  -d audience=calendar -d scope=events:create

# The calendar checks it
curl -X POST localhost:8080/v1/verify -H "Authorization: Bearer $TOKEN" -H "Katana-Audience: calendar"
# 200 {"active":true,"sub":"...","act":{"sub":"scheduler-7"},"aud":"calendar","scope":"events:create",...}

# Taken back
curl localhost:8080/v1/revoke -d token=$TOKEN
# and the next check: 401 {"active":false,"error":"revoked"}
```

[`server/api/AGENTS.md`](server/api/AGENTS.md) is the full guide.
[`docs/why-not-spiffe.md`](docs/why-not-spiffe.md) is about what this adds to
SPIFFE, and how a grant can be tied to one SPIFFE workload, so that its secret
alone is worth nothing.

> **Status:** early, built in the open. An older version is live on AWS as a
> single node, and `api.katanaid.com` doesn't point at it yet; the setup with
> several replicas is ready in [`infra/`](infra/README.md). There is no console:
> grants are made over the API. The datetime normalization API this repository
> started with is still served, no longer developed, and documented in
> [`server/api/normalize`](server/api/normalize).

## Repository

| Path | What |
|---|---|
| `server/agenttoken` | Issuing and checking tokens, signing keys, revocation |
| `server/revbus` | Carries revocations to every verifier |
| `server/policy` | The policy language and its compiler |
| `server/audit` | Audit events: emitter, NATS stream, ClickHouse ingester |
| `server/cmd/server` | The API |
| `server/cmd/katana-verifier` | Token checks over HTTP, beside a tool |
| `server/cmd/katana-audit` | Moves audit events into ClickHouse |
| `server/cmd/katana-bench` | Load generators for the benchmarks |
| `bench/` | How everything was measured, and every result |
| `ops/` | Replicas and the load balancer; logs, metrics, traces, alerts |
| `infra/` | Where it runs: one AWS server, in Terraform, and how to deploy to it |
| `client/` | The site: React, TypeScript, Vite, Tailwind CSS |

## Development

You need Go 1.27+, Node.js 24+ and PostgreSQL. The rest is optional: Redis is for
running several replicas, the API runs a NATS server inside itself unless
`NATS_URL` is set, and only the audit log uses ClickHouse.

```bash
# API, on http://localhost:8080
cd server
cp .env.example .env  # DB_URL, PORT, RESEND_API_KEY, ALLOWED_ORIGINS
go run ./cmd/server

# Site, on http://localhost:5173
cd client
cp .env.example .env  # VITE_API_URL
pnpm install && pnpm dev
```

`scripts/ci-local.sh` runs what CI runs, in the same images, with throwaway
databases; it needs only Docker. To run the Go tests yourself, point them at
disposable databases. Those that need one are skipped without it:

```bash
TEST_DB_URL="postgres://localhost:5432/katana_test?sslmode=disable" \
TEST_CLICKHOUSE_URL="http://user:password@127.0.0.1:8123/katana_test" go test ./...
```

## Contributors

We're open to contributions: reach out at khiem@sukaseven.com or tran3ah@mail.uc.edu.

<a href="https://github.com/trnahnh"><img src="https://github.com/trnahnh.png" width="56" height="56" style="border-radius:50%" alt="Anh Tran" /></a>
<a href="https://github.com/suka712"><img src="https://github.com/suka712.png" width="56" height="56" style="border-radius:50%" alt="Khiem Nguyen" /></a>

[Anh Tran](https://github.com/trnahnh) & [Khiem Nguyen](https://github.com/suka712)
