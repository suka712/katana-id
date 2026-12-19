package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/resend/resend-go/v3"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/internal/db"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/features/apikeys"
	authpkg "gitlab.com/nauri/katana-id/server/internal/features/auth"
)

const issuerURL = "https://katana.test"

type server struct {
	t       *testing.T
	h       http.Handler
	queries *gendb.Queries
}

// newServer builds the real router. It needs a disposable Postgres in TEST_DB_URL; CI sets it.
func newServer(t *testing.T) *server { return newServerOnBus(t, "") }

// newServerOnBus is newServer with its revocation bus at natsURL ("" for its own, in-process).
func newServerOnBus(t *testing.T, natsURL string) *server {
	dbURL := os.Getenv("TEST_DB_URL")
	if dbURL == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	queries, pool, err := db.Connect(context.Background(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.RunMigrations(dbURL); err != nil {
		t.Fatal(err)
	}
	auth := authpkg.NewHandler(queries, resend.NewClient("re_test"))
	env := &config.Env{IssuerURL: issuerURL}
	agentAuth, err := newAgentAuth(context.Background(), pool, auth.SessionEmail, issuerURL, natsURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agentAuth.close)
	return &server{t, newRouter(env, auth, apikeys.NewHandler(pool, auth.SessionEmail), agentAuth), queries}
}

// signIn makes a user and a session for them, and returns the session cookie.
func (s *server) signIn() string {
	s.t.Helper()
	ctx := context.Background()
	email := uuid.NewString() + "@example.com"
	if _, err := s.queries.CreateUser(ctx, gendb.CreateUserParams{Username: "test", Email: email}); err != nil {
		s.t.Fatal(err)
	}
	sess, err := s.queries.CreateSession(ctx, gendb.CreateSessionParams{Email: email, ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}})
	if err != nil {
		s.t.Fatal(err)
	}
	return "session=" + uuid.UUID(sess.Token.Bytes).String()
}

func (s *server) do(method, path, body string, headers ...string) (int, map[string]any) {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (s *server) exchange(secret, agent, aud, scope string) (int, map[string]any) {
	form := url.Values{
		"grant_type":         {agenttoken.GrantTypeTokenExchange},
		"subject_token":      {secret},
		"subject_token_type": {agenttoken.TokenTypeGrant},
		"actor_token":        {agent},
		"actor_token_type":   {agenttoken.TokenTypeAgentID},
		"audience":           {aud},
		"scope":              {scope},
	}
	return s.do("POST", "/v1/token", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
}

func TestAgentTokenFlow(t *testing.T) {
	s := newServer(t)
	cookie := s.signIn()

	// A grant, made by the signed-in user.
	code, g := s.do("POST", "/v1/grants", `{"agent_id":"scheduler-7","scopes":["events:create","events:read"],"audiences":["calendar"],"days":7}`, "Cookie", cookie)
	if code != 201 {
		t.Fatalf("create grant: %d %v", code, g)
	}
	secret := g["secret"].(string)
	if !strings.HasPrefix(secret, agenttoken.GrantPrefix) || !strings.HasPrefix(secret, g["prefix"].(string)) {
		t.Fatalf("grant %v", g)
	}
	if code, list := s.do("GET", "/v1/grants", "", "Cookie", cookie); code != 200 || len(list["grants"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, list)
	}
	if strings.Contains(func() string {
		_, l := s.do("GET", "/v1/grants", "", "Cookie", cookie)
		b, _ := json.Marshal(l)
		return string(b)
	}(), secret) {
		t.Fatal("the list shows the secret")
	}

	// The agent trades it for a token, and the tool checks the token.
	code, tok := s.exchange(secret, "scheduler-7", "calendar", "events:create")
	if code != 200 {
		t.Fatalf("exchange: %d %v", code, tok)
	}
	bearer := "Bearer " + tok["access_token"].(string)
	code, v := s.do("POST", "/v1/verify", "", "Authorization", bearer, "Katana-Audience", "calendar")
	if code != 200 || v["active"] != true || v["act"].(map[string]any)["sub"] != "scheduler-7" || v["scope"] != "events:create" {
		t.Fatalf("verify: %d %v", code, v)
	}
	if _, err := uuid.Parse(v["sub"].(string)); err != nil {
		t.Fatalf("sub should be the user's id, got %v", v["sub"])
	}

	// The JWKS has the key that signed it.
	code, jwks := s.do("GET", "/.well-known/jwks.json", "")
	raw, _ := json.Marshal(jwks)
	set, err := agenttoken.ParseJWKS(raw)
	if code != 200 || err != nil || len(set) < 2 {
		t.Fatalf("jwks: %d %v %v", code, err, jwks)
	}
	ver := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuerURL, Keys: set})
	if _, err := ver.Verify(tok["access_token"].(string), "calendar"); err != nil {
		t.Fatalf("an outside verifier with the published JWKS refused it: %v", err)
	}

	// Asking for more than the grant gives fails.
	if code, e := s.exchange(secret, "scheduler-7", "calendar", "events:delete"); code != 400 || e["error"] != "invalid_scope" {
		t.Fatalf("scope beyond grant: %d %v", code, e)
	}
	if code, e := s.exchange(secret, "mailer-2", "calendar", "events:create"); code != 400 || e["error"] != "invalid_grant" {
		t.Fatalf("other agent: %d %v", code, e)
	}

	// Revoke all: the token stops working at once.
	if code, _ := s.do("POST", "/v1/agent-tokens/revoke", "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke all: %d", code)
	}
	if code, v := s.do("POST", "/v1/verify", "", "Authorization", bearer, "Katana-Audience", "calendar"); code != 401 || v["error"] != "revoked" {
		t.Fatalf("after revoke all: %d %v", code, v)
	}

	// Revoking the grant stops new tokens.
	if code, _ := s.do("DELETE", "/v1/grants/"+g["id"].(string), "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}
	if code, e := s.exchange(secret, "scheduler-7", "calendar", "events:create"); code != 400 || e["error"] != "invalid_grant" {
		t.Fatalf("revoked grant still exchanges: %d %v", code, e)
	}
}

func TestGrantRules(t *testing.T) {
	s := newServer(t)
	cookie := s.signIn()
	other := s.signIn()

	if code, _ := s.do("POST", "/v1/grants", `{"agent_id":"a","scopes":["s"],"audiences":["t"]}`); code != 401 {
		t.Fatalf("grant without signing in: %d", code)
	}
	for _, body := range []string{
		`{"agent_id":"","scopes":["s"],"audiences":["t"]}`,
		`{"agent_id":"has space","scopes":["s"],"audiences":["t"]}`,
		`{"agent_id":"a","scopes":[],"audiences":["t"]}`,
		`{"agent_id":"a","scopes":["s"],"audiences":[]}`,
		`{"agent_id":"a","scopes":["s s"],"audiences":["t"]}`,
		`{"agent_id":"a","scopes":["s"],"audiences":["t"],"days":91}`,
		`{"agent_id":"a","scopes":["s"],"audiences":["t"],"extra":1}`,
		`not json`,
	} {
		if code, _ := s.do("POST", "/v1/grants", body, "Cookie", cookie); code != 400 {
			t.Errorf("%s: got %d, want 400", body, code)
		}
	}

	_, g := s.do("POST", "/v1/grants", `{"agent_id":"a","scopes":["s","s"],"audiences":["t"]}`, "Cookie", cookie)
	if len(g["scopes"].([]any)) != 1 {
		t.Fatalf("repeated scope kept: %v", g)
	}
	// Someone else's grant looks the same as no grant.
	if code, _ := s.do("DELETE", "/v1/grants/"+g["id"].(string), "", "Cookie", other); code != 404 {
		t.Fatalf("revoked another user's grant: %d", code)
	}
	for i := 1; i < 20; i++ {
		if code, _ := s.do("POST", "/v1/grants", `{"agent_id":"a","scopes":["s"],"audiences":["t"]}`, "Cookie", cookie); code != 201 {
			t.Fatalf("grant %d: %d", i+1, code)
		}
	}
	if code, e := s.do("POST", "/v1/grants", `{"agent_id":"a","scopes":["s"],"audiences":["t"]}`, "Cookie", cookie); code != 409 {
		t.Fatalf("21st grant: %d %v", code, e)
	}
}

func TestRoutesStillReachNormalize(t *testing.T) {
	s := newServer(t)
	if code, _ := s.do("GET", "/v1/normalizers", ""); code != 200 {
		t.Fatalf("normalizers: %d", code)
	}
	if code, e := s.do("POST", "/v1/token", "grant_type=password", "Content-Type", "application/x-www-form-urlencoded"); code != 400 || e["error"] != "unsupported_grant_type" {
		t.Fatalf("token route: %d %v", code, e)
	}
}

// TestDiscovery: a client that knows only the issuer finds every endpoint
// from the metadata, and each is served here.
func TestDiscovery(t *testing.T) {
	s := newServer(t)
	code, m := s.do("GET", "/.well-known/oauth-authorization-server", "")
	if code != 200 || m["issuer"] != issuerURL || m["token_endpoint"] != issuerURL+"/v1/token" {
		t.Fatalf("%d %v", code, m)
	}
	for field, method := range map[string]string{"token_endpoint": "POST", "jwks_uri": "GET", "revocation_endpoint": "POST"} {
		url, _ := m[field].(string)
		path, ok := strings.CutPrefix(url, issuerURL)
		if !ok {
			t.Fatalf("%s %q is not under the issuer", field, url)
		}
		if code, _ := s.do(method, path, ""); code == 404 || code == 405 {
			t.Errorf("%s %s: %d", method, path, code)
		}
	}
}
