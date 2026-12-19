# Agent tokens

An AI agent acting for a user gets a 5-minute token for each task, and every
tool it calls checks that token. The token says which agent this is (`act`),
who it acts for (`sub`), which tool may accept it (`aud`), what it may do
(`scope`) and for which task (`task_id`). The code is in `server/agenttoken`.

## 1. The user grants an agent (signed in)

```sh
curl -b session=... -X POST https://api.katanaid.com/v1/grants \
  -d '{"agent_id":"scheduler-7","scopes":["events:create"],"audiences":["calendar"],"days":30}'
# 201 {"id":"...","secret":"ktg_...", ...}   the secret is shown once
```

`GET /v1/grants` lists active grants and `DELETE /v1/grants/{id}` revokes one:
no new tokens, and the ones it already gave out stop working (section 4). Up to
20 active grants per user, each 1 to 90 days.

## 2. The agent trades the grant for a token (RFC 8693)

```sh
curl -X POST https://api.katanaid.com/v1/token \
  -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
  -d subject_token=ktg_... -d subject_token_type=urn:katana:token-type:grant \
  -d actor_token=scheduler-7 -d actor_token_type=urn:katana:token-type:agent-id \
  -d audience=calendar -d scope=events:create -d task_id=book-standup
# 200 {"access_token":"eyJ...","token_type":"Bearer","expires_in":300,"scope":"events:create","task_id":"book-standup", ...}
```

Scopes and audience must fit inside the grant. Errors use the OAuth shape:
`{"error":"invalid_scope","error_description":"..."}`. For now the grant
secret is the agent's only credential; agent keys come later.

## 3. The tool checks the token

In Go, in-process (no network call; cached checks take tens of nanoseconds):

```go
keys, _ := agenttoken.NewRemoteKeys(ctx, "https://api.katanaid.com/.well-known/jwks.json")
v := agenttoken.NewVerifier(agenttoken.Config{Issuer: "https://api.katanaid.com", Keys: keys})
claims, err := v.Verify(token, "calendar")
```

From any language, over HTTP, by forwarding the tool call's own header:

```sh
curl -X POST https://api.katanaid.com/v1/verify \
  -H "Authorization: Bearer eyJ..." -H "Katana-Audience: calendar"
# 200 {"active":true,"sub":"<user id>","act":{"sub":"scheduler-7"},"scope":"events:create", ...}
# 401 {"active":false,"error":"expired"}   (or revoked, wrong_audience, bad_signature, ...)
```

Or run `katana-verifier` next to the tool, which does the same with its own
cache. The keys are at `/.well-known/jwks.json`; they rotate daily, and the
next key is published a day before it signs anything.

## 4. Revoking

Four ways, from narrowest to widest:

| What | Who | Call |
|---|---|---|
| One token | whoever holds it, such as an agent whose task is done | `POST /v1/revoke` with `token=eyJ...` (RFC 7009) |
| One grant: no new tokens, and its live ones stop | the user | `DELETE /v1/grants/{id}` |
| One agent's tokens | the user | `POST /v1/agent-tokens/revoke` with `{"agent_id":"scheduler-7"}` |
| Every token the user has | the user | `POST /v1/agent-tokens/revoke` with no body |

`/v1/revoke` answers 200 whether or not the token was valid, as RFC 7009 asks,
so it tells a stranger nothing. Agent and user revocations are cutoffs in whole
seconds: tokens issued at or before that second are refused, later ones work.

Each revocation is recorded in the database, takes effect in Katana's own
verifier at once, and goes out on the revocation bus (NATS JetStream) to every
verifier that follows it. A verifier reads every revocation that still matters
before it takes requests, then applies each new one as it arrives:

```sh
katana-verifier -issuer https://api.katanaid.com -jwks https://api.katanaid.com/.well-known/jwks.json \
  -audience calendar -nats nats://bus.internal:4222 -max-stale 30s
```

```go
nc, _ := nats.Connect("nats://bus.internal:4222")
follower, _ := revbus.Follow(ctx, nc, v, nil) // package server/revbus
<-follower.Ready()                            // every revocation that still matters is applied
```

With `-max-stale 30s`, katana-verifier refuses every token (503,
`revocations_stale`) once it has lost the bus for 30 seconds, rather than accept
tokens that may have been revoked meanwhile. Without it, it keeps checking with
what it has. `bench/README.md` has how fast revocations reach a fleet.

A Katana server with no `NATS_URL` runs the bus inside its own process, which is
enough for one node; several nodes share a NATS cluster. The public API at
api.katanaid.com is one node, so for now only its own `/v1/verify` hears its
revocations. A feed over HTTPS for verifiers outside it comes next.

## 5. Deciding what a token may do

A good token says who the agent is and for whom it acts. Whether it may do
this particular thing to this particular resource is a policy, and
`katana-verifier -policy` decides it in the same call:

```
# calendar.policy
allow events.create, events.update
  if resource.calendar == user
  and resource.attendees <= 20
  and "events:write" in scopes

allow events.read if resource.calendar == user
deny events.* if resource.locked == true
```

```sh
katana-verifier -issuer https://api.katanaid.com -jwks https://api.katanaid.com/.well-known/jwks.json \
  -audience calendar -policy calendar.policy

curl -X POST localhost:8090/v1/verify -H "Authorization: Bearer eyJ..." \
  -H "Katana-Action: events.create" -H 'Katana-Resource: {"calendar":"u_123","attendees":3}'
# 200 {"active":true,...}                              Katana-Rule: line 2
# 403 {"active":false,"error":"denied","rule":"line 8"}  a deny rule held ("" when no rule allows it)
# 400 {"active":false,"error":"invalid_request",...}     no Katana-Action, or a resource that isn't a JSON object
```

The rules see `user`, `agent`, `scopes` (a list), `audience` and `task` from
the token, `action` from `Katana-Action`, and `resource` from
`Katana-Resource` (at most 8 KiB). Deny wins over allow, and nothing is
allowed unless a rule says so. A comparison with a missing attribute is false,
so a resource the tool didn't describe can't satisfy an allow. The language is
described in `server/policy/doc.go`. `kill -HUP` makes the verifier read the
file again; if the new rules don't compile, it logs why and keeps the old ones.

"active" is true only on a 200, so a client that reads nothing else still
refuses what the policy denies. In Go, without HTTP:
`policy.Compile(src)` then `p.Allowed(policy.Input(&claims, "events.create", resource))`.
A decision takes well under a microsecond; `bench/README.md` compares it with
OPA on the same rules.

## 6. The audit log

Every answer can be recorded: which agent, for which user, asked to do what,
which rule decided, and what came of it. `katana-verifier -audit` puts an
event on the bus for each request; `katana-audit` moves them into ClickHouse.

```sh
katana-verifier ... -nats nats://bus.internal:4222 -audit -node verifier-eu-1
katana-audit -nats nats://bus.internal:4222 -clickhouse http://katana:secret@clickhouse.internal:8123/katana
```

```sql
-- What has scheduler-7 done for this user today, and what was refused?
SELECT time, kind, action, outcome, rule
FROM audit_events
WHERE user_id = 'u_123' AND agent_id = 'scheduler-7' AND time > today()
ORDER BY time
```

Recording never holds up an answer: `Emit` costs well under a microsecond
and returns before anything leaves the process. Events go to the bus in
batches every 100 ms, onto a stream on disk that keeps each batch until
ClickHouse has it. If ClickHouse is down, events wait on the stream (1 GiB by
default, about ten million events); if the stream fills too, verifiers queue
64 MiB more each, then drop events and count them. Nothing goes missing
without being counted. Rows are kept 90 days.

The stream is created by whichever of the two starts first, with its size;
change it afterwards with the `nats` CLI.

## 7. Rate limits

An agent stuck in a loop can make thousands of calls a minute. The verifier
can cap how fast each agent acts for each user, and how fast a user's agents
act together:

```sh
katana-verifier ... -rate-agent 10/s:50 -rate-user 30/s
# 429 {"active":false,"error":"rate_limited","retry_after_ms":180}  Retry-After: 1
```

A limit is a token bucket: `10/s:50` allows 10 requests a second, in bursts
of up to 50 (`600/m` and `30/h` work too; the burst defaults to one
second's worth). The check comes before the policy, so every request with
a good token counts, including ones the policy would deny. Audit events
record these requests with the outcome `rate_limited`.

Each verifier decides alone, in about 30 ns, with no network call. With
`-nats`, the verifiers in one `-rate-group` (by default, those with the same
`-audience`) tell each other every 100 ms what each agent used, and each
charges that to its own buckets. Over time a fleet allows about the limit,
not the limit once per verifier. In the moment it can let more through: a
burst spread across verifiers can pass the burst at each of them, plus
100 ms of the rate, before they hear of each other. Every verifier is then
charged for it, so the excess is paid back with refused requests. Keep
bursts small when a fleet is large. If the bus is down, each verifier
enforces the limit on its own.

## 8. Watching agents live

A signed-in user can see what their agents are doing as it happens: tokens
issued or refused, checks, policy decisions, and revocations. This is what
the console's live view reads.

```sh
curl -H "Cookie: session=..." https://api.katanaid.com/v1/activity
# {"events":[{"time":"2026-12-19T09:00:00.123456Z","kind":"issue","outcome":"ok",
#   "agent":"scheduler-7","audience":"calendar","action":"events:create",
#   "task":"task_...","token_id":"..."}, ...]}
```

```js
const live = new EventSource("https://api.katanaid.com/v1/activity", { withCredentials: true });
live.addEventListener("activity", (e) => show(JSON.parse(e.data)));
live.addEventListener("dropped", (e) => note(JSON.parse(e.data).count + " events skipped"));
```

The stream starts with the same recent events, oldest first, then sends
each new one. `kind` is `issue`, `verify`, `decide` or `revoke`, and
`outcome` is `ok` or the error the agent got. `action` holds the scopes
asked for (issue), the action decided (decide), or what was revoked
(revoke: `token`, `agent`, `grant` or `user`). To stop an agent from the
same view, use `POST /v1/agent-tokens/revoke` with `{"agent_id":"..."}` or
`DELETE /v1/grants/{id}` (section 4).

The server shows its own events. It also shows those of every
`katana-verifier -audit` on the same NATS bus (`NATS_URL`). It keeps the
last 50 events of each of its 2,000 most recently active users, in memory
only (about 30 MB when full): a restart forgets them, and the audit log
(section 6) keeps the history. Each user can have 5 live views
open. A view that falls behind skips events rather than slow anything
down, and says how many it skipped.
