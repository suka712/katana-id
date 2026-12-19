// Package guard puts Katana in front of an MCP server written with the
// official Go SDK. Every HTTP request must carry an agent token issued for
// this server; every tool call is then rate-limited, decided by a policy,
// and recorded, before the tool runs.
//
//	g := guard.New(guard.Config{Verifier: v, Audience: "calendar", Policy: live, Limiter: lim, Record: em.Emit})
//	server.AddReceivingMiddleware(g.Middleware())
//	handler := auth.RequireBearerToken(g.TokenVerifier(), nil)(mcp.NewStreamableHTTPHandler(...))
//
// The policy sees the tool's name as the action and its arguments as the
// resource, so a rule such as
//
//	allow create_event if "events:write" in scopes and resource.duration_minutes <= 120
//
// allows short meetings only. A refused call reaches the agent as a tool
// error it can read ("denied by policy: ..."), not as a protocol failure, so
// an LLM agent can tell what it may not do and why.
package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/policy"
	"gitlab.com/nauri/katana-id/server/ratelimit"
)

// Config says what the guard checks.
type Config struct {
	Verifier *agenttoken.Verifier
	Audience string // this server's name in a token's aud
	// Policy decides each tool call. Nil allows every call a good token
	// makes: the token check alone.
	Policy *policy.Live
	// Limiter caps how fast each agent, and each user's agents, call tools.
	// Nil sets no limit.
	Limiter *ratelimit.Limiter
	// Record gets an event for each refused token and each tool call. It
	// must not block (audit.Emitter.Emit doesn't).
	Record func(audit.Event)
}

// Guard checks tokens and tool calls for one MCP server.
type Guard struct{ cfg Config }

// New makes a guard.
func New(cfg Config) *Guard { return &Guard{cfg: cfg} }

type claimsKey struct{}

// TokenVerifier checks a request's agent token, for
// auth.RequireBearerToken. The token's user becomes the session's user, so
// the SDK keeps one user's session away from another's requests.
func (g *Guard) TokenVerifier() auth.TokenVerifier {
	return func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		c, err := g.cfg.Verifier.Verify(token, g.cfg.Audience)
		if err != nil {
			code := "malformed"
			var e *agenttoken.Error
			if errors.As(err, &e) {
				code = e.Code
			}
			g.record(audit.Event{Kind: audit.KindVerify, Outcome: code, Audience: g.cfg.Audience})
			return nil, fmt.Errorf("%w: %s", auth.ErrInvalidToken, code)
		}
		return &auth.TokenInfo{
			Scopes:     strings.Fields(c.Scope),
			Expiration: time.Unix(c.ExpiresAt, 0),
			UserID:     c.Subject,
			Extra:      map[string]any{"katana": &c},
		}, nil
	}
}

// Claims returns the checked token of the request a tool handler serves.
func Claims(req *mcp.CallToolRequest) *agenttoken.Claims {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return nil
	}
	c, _ := req.Extra.TokenInfo.Extra["katana"].(*agenttoken.Claims)
	return c
}

// Middleware checks each tool call before its tool runs. Other methods,
// such as listing tools, need only the token.
func (g *Guard) Middleware() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if method != "tools/call" || !ok {
				return next(ctx, method, req)
			}
			c := Claims(call)
			if c == nil {
				return refused("no agent token reached this call"), nil
			}
			name := call.Params.Name
			e := audit.Event{Kind: audit.KindDecide, User: c.Subject, Agent: c.Actor.Subject, Audience: g.cfg.Audience,
				Action: name, Task: c.TaskID, TokenID: c.ID}
			if g.cfg.Limiter != nil {
				if ok, wait := g.cfg.Limiter.Allow(c.Subject, c.Actor.Subject); !ok {
					e.Kind, e.Outcome = audit.KindVerify, "rate_limited"
					g.record(e)
					return refused(fmt.Sprintf("rate limited: %s is over its limit; try again in %s", c.Actor.Subject, wait.Round(time.Millisecond))), nil
				}
			}
			if g.cfg.Policy != nil {
				var args map[string]any
				if len(call.Params.Arguments) > 0 {
					json.Unmarshal(call.Params.Arguments, &args) // not an object: decided with no resource
				}
				d := g.cfg.Policy.Get().Decide(policy.Input(c, name, args))
				e.Rule = d.Rule
				if !d.Allow {
					e.Outcome = "denied"
					g.record(e)
					if d.Rule == "" {
						return refused(fmt.Sprintf("denied by policy: no rule allows %s for %s with these arguments", name, c.Actor.Subject)), nil
					}
					return refused(fmt.Sprintf("denied by policy: %s refuses %s", d.Rule, name)), nil
				}
			}
			res, err := next(ctx, method, req)
			e.Outcome = "ok"
			if err != nil {
				e.Outcome = "error"
			}
			g.record(e)
			return res, err
		}
	}
}

func (g *Guard) record(e audit.Event) {
	if g.cfg.Record != nil {
		g.cfg.Record(e)
	}
}

func refused(why string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: why}}}
}
