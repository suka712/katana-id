// katana-demo runs the whole story in one process: a Katana issuer, a
// calendar MCP tool guarded by Katana, and an agent, scheduler-7, booking
// meetings for Khai. It prints what each side sees: the agent's calls and
// answers, and what Katana decided about each.
//
//	go run ./cmd/katana-demo
//
// Nothing leaves the machine; no account, database or key is needed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"gitlab.com/nauri/katana-id/demo/agent"
	"gitlab.com/nauri/katana-id/demo/calendar"
	"gitlab.com/nauri/katana-id/demo/guard"
	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/policy"
	"gitlab.com/nauri/katana-id/server/ratelimit"
)

// Rules is the calendar's policy: a tool call's name is the action and its
// arguments the resource.
const Rules = `# The demo calendar's rules.
allow list_events if "events:read" in scopes
allow create_event if "events:write" in scopes and resource.duration_minutes <= 120
allow delete_event if "events:delete" in scopes
`

func main() {
	quiet := flag.Bool("quiet", false, "print only the agent's side, not Katana's decisions")
	flag.Parse()
	log.SetFlags(0)
	if _, err := run(context.Background(), os.Stdout, !*quiet); err != nil {
		log.Fatal(err)
	}
}

// grants is the issuer's grant store, in memory, with revoking.
type grants struct {
	mu      sync.Mutex
	bySum   map[[32]byte]agenttoken.Grant
	revoked map[string]bool
}

func (g *grants) add(secret string, gr agenttoken.Grant) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.bySum[agenttoken.HashGrantSecret(secret)] = gr
}

func (g *grants) LookupGrant(_ context.Context, secret string) (agenttoken.Grant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gr, ok := g.bySum[agenttoken.HashGrantSecret(secret)]
	if !ok || g.revoked[gr.ID] || time.Now().After(gr.ExpiresAt) {
		return agenttoken.Grant{}, agenttoken.ErrUnknownGrant
	}
	return gr, nil
}

// Outcome is what the scenario saw, for the test.
type Outcome struct {
	Calls     []string      // "tool: answer", in order
	Decisions []audit.Event // what Katana recorded
}

func run(ctx context.Context, w io.Writer, showKatana bool) (*Outcome, error) {
	out := &Outcome{}
	var mu sync.Mutex
	say := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }

	// Katana: the issuer and the verifier the tool uses.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	base := "http://" + l.Addr().String()
	keys, err := agenttoken.NewKeyring(15 * time.Minute)
	if err != nil {
		return nil, err
	}
	issuer := &agenttoken.Issuer{Name: base + "/katana", Keys: keys}
	store := &grants{bySum: map[[32]byte]agenttoken.Grant{}, revoked: map[string]bool{}}
	verifier := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuer.Name, Keys: keys})

	p, err := policy.Compile(Rules)
	if err != nil {
		return nil, err
	}
	lim, err := ratelimit.New(ratelimit.Limits{Agent: ratelimit.Limit{Rate: 5, Burst: 5}})
	if err != nil {
		return nil, err
	}
	g := guard.New(guard.Config{
		Verifier: verifier, Audience: "calendar", Policy: policy.NewLive(p), Limiter: lim,
		Record: func(e audit.Event) {
			mu.Lock()
			out.Decisions = append(out.Decisions, e)
			mu.Unlock()
			if showKatana {
				what := e.Action
				if what == "" {
					what = "token"
				}
				line := "      katana: " + what + " " + e.Outcome
				if e.Rule != "" {
					line += " (rule at " + e.Rule + ")"
				}
				say("%s", line)
			}
		},
	})

	// The tool: a calendar MCP server behind the guard.
	server := calendar.NewServer(calendar.NewStore())
	server.AddReceivingMiddleware(g.Middleware())
	mux := http.NewServeMux()
	mux.Handle("POST /katana/v1/token", agenttoken.ExchangeHandler(issuer, store))
	mux.Handle("/mcp", auth.RequireBearerToken(g.TokenVerifier(), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: base + "/.well-known/oauth-protected-resource",
	})(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)))
	mux.Handle("/.well-known/oauth-protected-resource", auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource: base + "/mcp", AuthorizationServers: []string{issuer.Name},
	}))
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	defer srv.Close()

	// Khai grants the agent: read and write, not delete.
	secret := agenttoken.NewGrantSecret()
	store.add(secret, agenttoken.Grant{ID: "grant-1", UserID: "khai", AgentID: "scheduler-7",
		Scopes: []string{"events:read", "events:write"}, Audiences: []string{"calendar"}, ExpiresAt: time.Now().Add(30 * 24 * time.Hour)})
	say("Khai grants scheduler-7 events:read and events:write on his calendar, for 30 days.")
	say("The calendar's rules:\n%s", indent(Rules))

	a := &agent.Agent{ID: "scheduler-7", Grant: secret, TokenURL: base + "/katana/v1/token", Audience: "calendar", Scopes: []string{"events:read", "events:write"}}
	a.Task("plan-week")
	sess, err := a.Connect(ctx, base+"/mcp")
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer sess.Close()
	say("scheduler-7 trades the grant for a 5-minute token for task plan-week, and connects.")

	call := func(name string, args map[string]any) string {
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		var answer string
		switch {
		case errors.Is(err, agent.ErrRefused):
			answer = "refused: the token was revoked, and Katana won't issue another for this grant"
		case err != nil:
			answer = "failed: " + err.Error()
		case res.IsError:
			answer = "refused: " + text(res)
		default:
			answer = summary(res.StructuredContent)
		}
		mu.Lock()
		out.Calls = append(out.Calls, name+": "+answer)
		mu.Unlock()
		return answer
	}
	show := func(label, answer string) { say("  %-48s → %s", label, clip(answer, 110)) }

	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, t := range tools.Tools {
		names = append(names, t.Name)
	}
	say("  tools offered: %s", strings.Join(names, ", "))

	now := time.Now()
	days := (8 - int(now.Weekday())) % 7
	if days == 0 {
		days = 7
	}
	monday := time.Date(now.Year(), now.Month(), now.Day()+days, 9, 0, 0, 0, time.Local).Format(time.RFC3339)
	show("create_event Standup, 15 min", call("create_event", map[string]any{"title": "Standup", "start": monday, "duration_minutes": 15}))
	show("create_event Offsite, all day (480 min)", call("create_event", map[string]any{"title": "Offsite", "start": monday, "duration_minutes": 480}))
	show("list_events", call("list_events", nil))
	show("delete_event ev_1 (not granted)", call("delete_event", map[string]any{"id": "ev_1"}))

	time.Sleep(time.Second) // the bucket fills again
	say("A second later, scheduler-7 loops: 8 calls at once.")
	var wg sync.WaitGroup
	answers := make([]string, 8)
	for i := range answers {
		wg.Add(1)
		go func() { defer wg.Done(); answers[i] = call("list_events", nil) }()
	}
	wg.Wait()
	limited := 0
	for _, s := range answers {
		if strings.Contains(s, "rate limited") {
			limited++
		}
	}
	say("  %d answered, %d rate limited (5 a second, in bursts of up to 5)", len(answers)-limited, limited)

	// Khai revokes the grant: no new tokens, and its live ones refused.
	store.mu.Lock()
	store.revoked["grant-1"] = true
	store.mu.Unlock()
	if err := verifier.Apply(agenttoken.Revocation{ID: "rev-1", Kind: agenttoken.RevokeGrant, Grant: "grant-1", At: time.Now().Unix()}); err != nil {
		return nil, err
	}
	say("Khai revokes the grant.")
	show("list_events", call("list_events", nil))
	_, err = a.Token(ctx)
	show("a new token for the grant", fmt.Sprint(err))
	say("Katana recorded %d events.", len(out.Decisions))
	return out, nil
}

// summary says what a tool answered, briefly.
func summary(v any) string {
	b, _ := json.Marshal(v)
	var r struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Events []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"events"`
	}
	json.Unmarshal(b, &r)
	switch {
	case r.ID != "":
		return "created " + r.ID + " (" + r.Title + ")"
	case r.Events != nil:
		var titles []string
		for _, e := range r.Events {
			titles = append(titles, e.ID+" "+e.Title)
		}
		return fmt.Sprintf("%d event(s): %s", len(r.Events), strings.Join(titles, ", "))
	}
	return string(b)
}

func text(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
