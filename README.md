<p align="center">
  <img src="client/public/logo.svg" width="72" alt="KatanaID logo" />
</p>

<h1 align="center">KatanaID</h1>
<p align="center">Scoped, short-lived tokens for AI agents acting for people, checked by every tool they call.</p>

<p align="center">
  <a href="https://katanaid.com">katanaid.com</a> ·
  <a href="server/api/AGENTS.md">API guide</a> ·
  <a href="bench/README.md">Benchmarks</a>
</p>

---

When an AI agent books a meeting or sends an email for someone, the tool on
the other end should know three things: which agent this is, who it acts for,
and what it may do right now. KatanaID answers all three with a token that
lasts five minutes, and lets the person take it back at once.

## How it works

1. **A person grants an agent** a set of scopes on named tools, for up to 90
   days. The agent never holds the person's own credentials.
2. **For each task the agent trades the grant for a token** (OAuth token
   exchange, RFC 8693): a signed JWT naming the agent, the person, the tool,
   the scopes and the task, valid for five minutes.
3. **The tool checks the token** without calling KatanaID: in-process with
   the Go library, or over HTTP through `katana-verifier` running beside it.
4. **A policy decides each action.** Rules such as "meetings of two hours at
   most" are written in a small language and compiled once.
5. **Revoking is pushed to every verifier** over a NATS bus: one token, a
   grant, one agent, or all of a person's agents.
6. **Every decision is recorded** in an audit log in ClickHouse.

The calls are in [`server/api/AGENTS.md`](server/api/AGENTS.md).

> Status: early, and built in the open. The API is live on AWS; there is no
> console yet, so grants are created over the API. The earlier datetime
> normalization endpoint is still served but no longer developed.

## Measured so far

On a laptop, so labelled dev-only; the headline runs will be on AWS. Each
finding, with how it was measured, is in [`bench/README.md`](bench/README.md).

- Policy decisions: 0.17 µs at p50, 56 to 73 times faster than OPA on the
  same rules.
- Audit pipeline: 250,000 events a second for 10 minutes, each stored once,
  none lost.
- Recording an audit event: 74 ns, without allocating.

## Repository

| Path | What |
|---|---|
| `server/agenttoken` | Issuing and checking agent tokens, keys, revocation |
| `server/policy` | The policy language and its compiler |
| `server/audit` | Audit events: emitter, NATS stream, ClickHouse ingester |
| `server/revbus` | The revocation bus |
| `server/cmd/server` | The API |
| `server/cmd/katana-verifier` | Token checks over HTTP, beside a tool |
| `server/cmd/katana-audit` | Moves audit events into ClickHouse |
| `server/cmd/katana-bench` | Load generators for the benchmarks |
| `bench/` | Benchmark instructions and every result |
| `infra/` | Deploying the API to AWS |
| `client/` | The site |

## Development

We're open to contributions — reach out via khiem@sukaseven.com or tran3ah@mail.uc.edu to get involved.

### Prerequisites

- Node.js 24+
- Go 1.27+
- PostgreSQL
- Optional: NATS (the API embeds one when `NATS_URL` is empty) and ClickHouse (for the audit log)

### Backend

```bash
cd server
cp .env.example .env  # configure DB_URL, PORT, RESEND_API_KEY, ALLOWED_ORIGINS (ISSUER_URL and NATS_URL are optional)
go run ./cmd/server
```

Tests that need a database are skipped unless `TEST_DB_URL` points at a disposable one:

```bash
createdb katana_test
TEST_DB_URL="postgres://localhost:5432/katana_test?sslmode=disable" go test ./...
```

The audit ingester's tests also need a disposable ClickHouse database, in
`TEST_CLICKHOUSE_URL` (for example `http://user:password@127.0.0.1:8123/katana_test`).

### Frontend

```bash
cd client
cp .env.example .env  # configure VITE_API_URL
pnpm install
pnpm dev
```

The frontend runs on `http://localhost:5173`, the backend on `http://localhost:8080`.

## Contributors

<a href="https://github.com/trnahnh"><img src="https://github.com/trnahnh.png" width="56" height="56" style="border-radius:50%" alt="Anh Tran" /></a>
<a href="https://github.com/suka712"><img src="https://github.com/suka712.png" width="56" height="56" style="border-radius:50%" alt="Khiem Nguyen" /></a>

[Anh Tran](https://github.com/trnahnh) & [Khiem Nguyen](https://github.com/suka712)
