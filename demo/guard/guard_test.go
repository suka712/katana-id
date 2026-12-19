package guard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
)

// TestTokenForAnotherTool: a good token for another audience is refused
// before any MCP handling, with the challenge pointing at the metadata.
func TestTokenForAnotherTool(t *testing.T) {
	keys, err := agenttoken.NewKeyring(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	iss := &agenttoken.Issuer{Name: "https://katana.test", Keys: keys}
	var got []audit.Event
	g := New(Config{Verifier: agenttoken.NewVerifier(agenttoken.Config{Issuer: iss.Name, Keys: keys}), Audience: "calendar",
		Record: func(e audit.Event) { got = append(got, e) }})
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	h := auth.RequireBearerToken(g.TokenVerifier(), &auth.RequireBearerTokenOptions{ResourceMetadataURL: "https://tool.test/.well-known/oauth-protected-resource"})(
		mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))

	ask := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	email, _, err := iss.Issue(agenttoken.Request{UserID: "khai", AgentID: "mailer-2", Audience: "email", Scopes: []string{"mail:send"}, TaskID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, token string }{{"another tool's", email}, {"none", ""}, {"junk", "junk"}} {
		w := ask(tc.token)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), `resource_metadata="https://tool.test/`) {
			t.Errorf("%s token: %d %q", tc.name, w.Code, w.Header().Get("WWW-Authenticate"))
		}
	}
	if len(got) != 2 || got[0].Outcome == "" || got[0].Outcome == "ok" || got[0].Audience != "calendar" {
		t.Fatalf("recorded %+v", got)
	}
}
