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

`GET /v1/grants` lists active grants, `DELETE /v1/grants/{id}` revokes one (no
new tokens; issued ones live out their five minutes), and
`POST /v1/agent-tokens/revoke` refuses every token the user has right away.
Up to 20 active grants per user, each 1 to 90 days.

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

Revocations reach the server's own verifier at once. Pushing them to every
verifier is milestone 2.
