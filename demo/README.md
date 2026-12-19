# Demo: an MCP tool guarded by Katana

An agent, `scheduler-7`, books meetings for Khai through a calendar exposed as
an [MCP](https://modelcontextprotocol.io) tool. Katana decides what the agent
may do, call by call, and Khai can stop it at once.

```sh
cd demo && go run ./cmd/katana-demo
```

Everything runs in one process on your machine: a Katana issuer, the
calendar's MCP server behind Katana, and the agent. No account, database or
key is needed. What it prints:

```
Khai grants scheduler-7 events:read and events:write on his calendar, for 30 days.
scheduler-7 trades the grant for a 5-minute token for task plan-week, and connects.
      katana: create_event ok (rule at line 3)
  create_event Standup, 15 min                     → created ev_1 (Standup)
      katana: create_event denied
  create_event Offsite, all day (480 min)          → refused: denied by policy: no rule allows create_event …
      katana: delete_event denied
  delete_event ev_1 (not granted)                  → refused: denied by policy: no rule allows delete_event …
A second later, scheduler-7 loops: 8 calls at once.
  5 answered, 3 rate limited (5 a second, in bursts of up to 5)
Khai revokes the grant.
      katana: token revoked
  list_events                                      → refused: the token was revoked, and Katana won't issue another …
```

## What happens

1. Khai's grant names the agent, the tool (`calendar`) and the scopes. The
   agent never holds Khai's own credentials.
2. For each task the agent trades the grant for a token that lasts 5 minutes
   ([RFC 8693](https://datatracker.ietf.org/doc/html/rfc8693) token exchange),
   and sends it on every MCP request.
3. The calendar checks the token itself, with no call to Katana: signature,
   expiry, that it was issued for this tool (as the
   [MCP authorization spec](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)
   requires), and revocation.
4. Each tool call is then rate-limited and decided by the calendar's policy.
   The tool's name is the action and its arguments the resource, so the rules
   can say "meetings of two hours at most". A refused call comes back as a tool
   error the agent can read, so an LLM agent learns what it may not do.
5. Every decision is recorded as an audit event.
6. When Khai revokes the grant, the agent's live token is refused at once and
   no new one is issued.

## Guarding your own MCP server

Package `guard` does steps 3 to 5 for a server written with the
[official Go SDK](https://github.com/modelcontextprotocol/go-sdk):

```go
keys, _ := agenttoken.NewRemoteKeys(ctx, "https://api.katanaid.com/.well-known/jwks.json")
v := agenttoken.NewVerifier(agenttoken.Config{Issuer: "https://api.katanaid.com", Keys: keys})
g := guard.New(guard.Config{Verifier: v, Audience: "calendar", Policy: rules, Limiter: lim, Record: emitter.Emit})

server.AddReceivingMiddleware(g.Middleware())
http.Handle("/mcp", auth.RequireBearerToken(g.TokenVerifier(), &auth.RequireBearerTokenOptions{
	ResourceMetadataURL: "https://calendar.example.com/.well-known/oauth-protected-resource",
})(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)))
```

Tool handlers read the checked token with `guard.Claims(req)`: the user it
acts for is `Subject`, the agent `Actor.Subject`. Follow the revocation bus
(`revbus.Follow`) so revocations reach the verifier, as `katana-verifier` does.

This is a module of its own, so the MCP SDK stays out of the server's
dependencies.
