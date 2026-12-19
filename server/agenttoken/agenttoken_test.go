package agenttoken

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testIssuer = "https://katana.test"

type clock struct{ t atomic.Int64 }

func newClock() *clock {
	c := &clock{}
	c.t.Store(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC).UnixNano())
	return c
}
func (c *clock) Now() time.Time      { return time.Unix(0, c.t.Load()) }
func (c *clock) Add(d time.Duration) { c.t.Add(int64(d)) }

// countingKeys counts lookups, to tell a cache hit from a full check.
type countingKeys struct {
	KeySource
	n atomic.Int64
}

func (k *countingKeys) PublicKey(kid string) (ed25519.PublicKey, bool) {
	k.n.Add(1)
	return k.KeySource.PublicKey(kid)
}

type fixture struct {
	clk  *clock
	ring *Keyring
	iss  *Issuer
	keys *countingKeys
	v    *Verifier
}

func setup(t testing.TB, cacheSize int) *fixture {
	t.Helper()
	clk := newClock()
	ring, err := NewKeyring(10 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ring.now = clk.Now
	keys := &countingKeys{KeySource: ring}
	return &fixture{
		clk:  clk,
		ring: ring,
		iss:  &Issuer{Name: testIssuer, Keys: ring, Now: clk.Now},
		keys: keys,
		v:    NewVerifier(Config{Issuer: testIssuer, Keys: keys, CacheSize: cacheSize, Now: clk.Now}),
	}
}

func (f *fixture) issue(t testing.TB, user string) (string, Claims) {
	t.Helper()
	tok, c, err := f.iss.Issue(Request{UserID: user, AgentID: "scheduler-7", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "task-1"})
	if err != nil {
		t.Fatal(err)
	}
	return tok, c
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestIssueAndVerify(t *testing.T) {
	for _, size := range []int{0, -1} {
		f := setup(t, size)
		tok, issued := f.issue(t, "user-1")
		c, err := f.v.Verify(tok, "calendar")
		if err != nil {
			t.Fatal(err)
		}
		if c != issued {
			t.Fatalf("claims changed on the way: %+v vs %+v", c, issued)
		}
		if c.Actor.Subject != "scheduler-7" || c.Subject != "user-1" || c.ExpiresAt-c.IssuedAt != 300 || c.ID == "" || !c.HasScope("events:create") || c.HasScope("events") {
			t.Fatalf("unexpected claims %+v", c)
		}
	}
}

func TestTokenHeader(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issue(t, "u")
	raw, _ := b64.DecodeString(strings.Split(tok, ".")[0])
	var h map[string]string
	json.Unmarshal(raw, &h)
	if h["alg"] != "EdDSA" || h["typ"] != "at+jwt" || h["kid"] != f.ring.Active().ID {
		t.Fatalf("header %v", h)
	}
}

func TestRefusals(t *testing.T) {
	f := setup(t, 0)
	tok, c := f.issue(t, "u")
	parts := strings.Split(tok, ".")

	other, _ := NewKey()
	foreign, _ := Sign(other, c)
	wrongIss := c
	wrongIss.Issuer = "https://evil.test"
	wrongIssTok, _ := Sign(f.ring.Active(), wrongIss)
	future := c
	future.IssuedAt += 60
	futureTok, _ := Sign(f.ring.Active(), future)
	noActor := c
	noActor.Actor.Subject = ""
	noActorTok, _ := Sign(f.ring.Active(), noActor)
	tampered := c
	tampered.Subject = "someone-else"
	tamperedPayload, _ := json.Marshal(tampered)
	none := b64.EncodeToString([]byte(`{"alg":"none","typ":"at+jwt"}`))

	cases := []struct {
		name, token, aud string
		want             error
	}{
		{"wrong audience", tok, "email", ErrAudience},
		{"unknown key", foreign, "calendar", ErrUnknownKey},
		{"wrong issuer", wrongIssTok, "calendar", ErrIssuer},
		{"issued in the future", futureTok, "calendar", ErrNotYetValid},
		{"no actor", noActorTok, "calendar", ErrMalformed},
		{"payload swapped", parts[0] + "." + b64.EncodeToString(tamperedPayload) + "." + parts[2], "calendar", ErrSignature},
		{"alg none", none + "." + parts[1] + ".", "calendar", ErrMalformed},
		{"two parts", parts[0] + "." + parts[1], "calendar", ErrMalformed},
		{"empty", "", "calendar", ErrMalformed},
		{"garbage", "a.b.c", "calendar", ErrMalformed},
		{"too long", tok + strings.Repeat("A", MaxTokenLen), "calendar", ErrMalformed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.v.Verify(tc.token, tc.aud)
			wantErr(t, err, tc.want)
		})
	}
}

func TestExpiry(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issue(t, "u")
	if _, err := f.v.Verify(tok, "calendar"); err != nil {
		t.Fatal(err)
	}
	f.clk.Add(5*time.Minute + 4*time.Second) // inside the 5 s leeway
	if _, err := f.v.Verify(tok, "calendar"); err != nil {
		t.Fatal(err)
	}
	f.clk.Add(time.Second)
	_, err := f.v.Verify(tok, "calendar") // cached, still refused
	wantErr(t, err, ErrExpired)
}

func TestCacheSkipsSignatureCheck(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issue(t, "u")
	for range 5 {
		if _, err := f.v.Verify(tok, "calendar"); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.keys.n.Load(); n != 1 {
		t.Fatalf("checked the signature %d times, want 1", n)
	}
	// A cached token is still only good at its own audience.
	_, err := f.v.Verify(tok, "email")
	wantErr(t, err, ErrAudience)
}

func TestCacheCollisionNeverMixesTokens(t *testing.T) {
	c := newCache(1024)
	a := &entry{token: "token-a", claims: Claims{Subject: "a", ExpiresAt: 1e10}}
	b := &entry{token: "token-b", claims: Claims{Subject: "b", ExpiresAt: 1e10}}
	c.put(42, a, 0)
	c.put(42, b, 0) // same hash, different token
	if e := c.get(42, "token-b"); e != nil {
		t.Fatalf("token-b got %q's entry", e.claims.Subject)
	}
	if e := c.get(42, "token-a"); e == nil || e.claims.Subject != "a" {
		t.Fatal("lost token-a")
	}
}

func TestCacheStaysBounded(t *testing.T) {
	c := newCache(shardCount * 2)
	for i := range 10_000 {
		c.put(uint64(i), &entry{token: string(rune(i)), claims: Claims{ExpiresAt: 1e10}}, 0)
	}
	for i := range c.shards {
		if n := len(c.shards[i].m); n > 2 {
			t.Fatalf("shard %d holds %d entries, limit 2", i, n)
		}
	}
}

func TestRevokeToken(t *testing.T) {
	for _, size := range []int{0, -1} {
		f := setup(t, size)
		tok, c := f.issue(t, "u")
		other, _ := f.issue(t, "u")
		f.v.Verify(tok, "calendar") // cache it
		f.v.Revoke(c.ID, time.Unix(c.ExpiresAt, 0))
		_, err := f.v.Verify(tok, "calendar")
		wantErr(t, err, ErrRevoked)
		if _, err := f.v.Verify(other, "calendar"); err != nil {
			t.Fatalf("revoking one token refused another: %v", err)
		}
	}
}

func TestRevokeUser(t *testing.T) {
	f := setup(t, 0)
	old, _ := f.issue(t, "alice")
	bob, _ := f.issue(t, "bob")
	f.v.Verify(old, "calendar")
	f.v.RevokeUser("alice", f.clk.Now())
	_, err := f.v.Verify(old, "calendar")
	wantErr(t, err, ErrRevoked)
	if _, err := f.v.Verify(bob, "calendar"); err != nil {
		t.Fatalf("bob refused: %v", err)
	}
	f.clk.Add(time.Second)
	fresh, _ := f.issue(t, "alice")
	if _, err := f.v.Verify(fresh, "calendar"); err != nil {
		t.Fatalf("token issued after the cutoff refused: %v", err)
	}
	// An earlier cutoff never undoes a later one.
	f.v.RevokeUser("alice", f.clk.Now().Add(-time.Hour))
	_, err = f.v.Verify(old, "calendar")
	wantErr(t, err, ErrRevoked)
}

func TestSweepForgetsOnlyWhatIsOver(t *testing.T) {
	f := setup(t, 0)
	tok, c := f.issue(t, "u")
	f.v.Verify(tok, "calendar")
	f.v.Revoke(c.ID, time.Unix(c.ExpiresAt, 0))
	f.v.Sweep()
	_, err := f.v.Verify(tok, "calendar")
	wantErr(t, err, ErrRevoked)
	f.clk.Add(6 * time.Minute)
	f.v.Sweep()
	if len(f.v.rev.tokens) != 0 {
		t.Fatal("expired revocation kept")
	}
	n := 0
	for i := range f.v.cache.shards {
		n += len(f.v.cache.shards[i].m)
	}
	if n != 0 {
		t.Fatalf("%d expired cache entries kept", n)
	}
}

// Run with -race: checks, revocations and sweeps at once.
func TestConcurrentUse(t *testing.T) {
	f := setup(t, 0)
	toks := make([]string, 64)
	for i := range toks {
		toks[i], _ = f.issue(t, "u")
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2000 {
				f.v.Verify(toks[(g+i)%len(toks)], "calendar")
			}
		}()
	}
	for i := range 50 {
		f.v.Revoke("jti-"+string(rune('a'+i)), f.clk.Now().Add(time.Minute))
		f.v.Sweep()
	}
	f.v.RevokeUser("u", f.clk.Now())
	wg.Wait()
	for _, tok := range toks {
		_, err := f.v.Verify(tok, "calendar")
		wantErr(t, err, ErrRevoked)
	}
}

func TestRotation(t *testing.T) {
	f := setup(t, -1)
	tok, _ := f.issue(t, "u")
	next := f.ring.next.ID
	set, err := ParseJWKS(f.ring.JWKS())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := set[next]; !ok {
		t.Fatal("next key not published ahead of use")
	}
	if err := f.ring.Rotate(); err != nil {
		t.Fatal(err)
	}
	if f.ring.Active().ID != next {
		t.Fatal("rotation didn't move to the published next key")
	}
	if _, err := f.v.Verify(tok, "calendar"); err != nil {
		t.Fatalf("token from the retired key refused: %v", err)
	}
	f.clk.Add(4 * time.Minute) // token still alive, key still kept
	f.ring.Rotate()
	if _, err := f.v.Verify(tok, "calendar"); err != nil {
		t.Fatalf("token refused while its key is kept: %v", err)
	}
	f.clk.Add(7 * time.Minute)
	f.ring.Rotate() // prunes keys past their keep time
	if _, ok := f.ring.PublicKey(tok[:0] + headerKid(t, tok)); ok {
		t.Fatal("retired key kept past its time")
	}
}

func headerKid(t *testing.T, tok string) string {
	raw, _ := b64.DecodeString(strings.Split(tok, ".")[0])
	var h struct{ Kid string }
	json.Unmarshal(raw, &h)
	return h.Kid
}

func TestParseJWKSRejectsWrongKid(t *testing.T) {
	k, _ := NewKey()
	bad := strings.Replace(string(MarshalJWKS(k)), k.ID, "made-up", 1)
	if _, err := ParseJWKS([]byte(bad)); err == nil {
		t.Fatal("accepted a key whose id isn't its thumbprint")
	}
}

func TestRemoteKeysFetchesOnUnknownKid(t *testing.T) {
	ring, _ := NewKeyring(time.Hour)
	var fetches atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		w.Write(ring.JWKS())
	}))
	defer srv.Close()
	rk, err := NewRemoteKeys(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	rk.MinInterval = 0
	ring.Rotate()
	ring.Rotate() // a key the client has never seen
	if _, ok := rk.PublicKey(ring.Active().ID); !ok {
		t.Fatal("didn't fetch the new key")
	}
	rk.MinInterval = time.Hour
	before := fetches.Load()
	for range 100 {
		rk.PublicKey("made-up")
	}
	if fetches.Load() != before {
		t.Fatal("made-up key ids made it fetch again inside MinInterval")
	}
}

func TestExchange(t *testing.T) {
	f := setup(t, 0)
	grants := &MemoryGrants{}
	secret := NewGrantSecret()
	grants.Add(secret, Grant{ID: "g1", UserID: "khai", AgentID: "scheduler-7", Scopes: []string{"events:create", "events:read"}, Audiences: []string{"calendar"}, ExpiresAt: time.Now().Add(time.Hour)})
	var outcomes []ExchangeOutcome
	h := ExchangeHandler(f.iss, grants, WithExchangeRecorder(func(o *ExchangeOutcome) { outcomes = append(outcomes, *o) }))

	form := func(edit func(url.Values)) url.Values {
		v := url.Values{
			"grant_type":         {GrantTypeTokenExchange},
			"subject_token":      {secret},
			"subject_token_type": {TokenTypeGrant},
			"actor_token":        {"scheduler-7"},
			"actor_token_type":   {TokenTypeAgentID},
			"audience":           {"calendar"},
			"scope":              {"events:create"},
			"task_id":            {"book-standup"},
		}
		if edit != nil {
			edit(v)
		}
		return v
	}
	post := func(v url.Values) (*httptest.ResponseRecorder, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, "/v1/token", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body)
		return rec, body
	}

	rec, body := post(form(nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %v", rec.Code, body)
	}
	if body["token_type"] != "Bearer" || body["expires_in"] != 300.0 || body["issued_token_type"] != TokenTypeAccessToken || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response %v", body)
	}
	c, err := f.v.Verify(body["access_token"].(string), "calendar")
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "khai" || c.Actor.Subject != "scheduler-7" || c.Scope != "events:create" || c.TaskID != "book-standup" {
		t.Fatalf("claims %+v", c)
	}

	cases := []struct {
		name string
		edit func(url.Values)
		code string
	}{
		{"wrong grant type", func(v url.Values) { v.Set("grant_type", "client_credentials") }, "unsupported_grant_type"},
		{"unknown grant", func(v url.Values) { v.Set("subject_token", NewGrantSecret()) }, "invalid_grant"},
		{"other agent", func(v url.Values) { v.Set("actor_token", "mailer-2") }, "invalid_grant"},
		{"scope beyond the grant", func(v url.Values) { v.Set("scope", "events:create events:delete") }, "invalid_scope"},
		{"no scope", func(v url.Values) { v.Del("scope") }, "invalid_scope"},
		{"audience beyond the grant", func(v url.Values) { v.Set("audience", "email") }, "invalid_target"},
		{"two audiences", func(v url.Values) { v.Add("audience", "calendar") }, "invalid_target"},
		{"no actor", func(v url.Values) { v.Del("actor_token") }, "invalid_request"},
		{"bad task id", func(v url.Values) { v.Set("task_id", "a b") }, "invalid_request"},
		{"refresh token wanted", func(v url.Values) { v.Set("requested_token_type", "urn:ietf:params:oauth:token-type:refresh_token") }, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec, body := post(form(tc.edit))
			if rec.Code != 400 || body["error"] != tc.code {
				t.Fatalf("got %d %v, want 400 %s", rec.Code, body, tc.code)
			}
		})
	}

	rec, body = post(form(func(v url.Values) { v.Del("task_id") }))
	if rec.Code != 200 || !strings.HasPrefix(body["task_id"].(string), "task_") {
		t.Fatalf("no task id made up: %v", body)
	}

	// Only exchanges whose grant was found are reported: then the user and
	// agent are known, even when refused.
	var codes []string
	for _, o := range outcomes {
		codes = append(codes, o.Code)
		if o.Grant == nil || o.Grant.UserID != "khai" || o.Request == nil || o.Audience == "" {
			t.Errorf("outcome %+v", o)
		}
		if (o.Claims != nil) != (o.Code == "ok") {
			t.Errorf("%s: claims %v", o.Code, o.Claims)
		}
	}
	if got := strings.Join(codes, " "); got != "ok invalid_grant invalid_scope invalid_target ok" {
		t.Fatalf("recorded %s", got)
	}
	if outcomes[0].Claims.TaskID != "book-standup" || outcomes[0].Task != "book-standup" || outcomes[2].Scopes[1] != "events:delete" {
		t.Fatalf("first outcome %+v", outcomes[0])
	}
}

func TestVerifyHandler(t *testing.T) {
	f := setup(t, 0)
	tok, c := f.issue(t, "u")
	h := VerifyHandler(f.v, "")
	call := func(auth, aud string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/verify", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if aud != "" {
			req.Header.Set("Katana-Audience", aud)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := call("Bearer "+tok, "calendar")
	var body struct {
		Active bool
		Sub    string
		Act    struct{ Sub string }
		Jti    string
		Exp    int64
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !body.Active || body.Sub != "u" || body.Act.Sub != "scheduler-7" || body.Jti != c.ID || body.Exp != c.ExpiresAt {
		t.Fatalf("body %+v", body)
	}
	if rec.Header().Get("Katana-Agent") != "scheduler-7" || rec.Header().Get("Katana-Scope") != "events:create" {
		t.Fatalf("headers %v", rec.Header())
	}
	if rec := call("bearer "+tok, "calendar"); rec.Code != 200 {
		t.Fatalf("lower-case scheme refused: %d", rec.Code)
	}

	for _, tc := range []struct {
		auth, aud string
		status    int
		code      string
	}{
		{"", "calendar", 401, "missing_token"},
		{"Basic abc", "calendar", 401, "missing_token"},
		{"Bearer " + tok, "email", 401, "wrong_audience"},
		{"Bearer junk", "calendar", 401, "malformed"},
		{"Bearer " + tok, "", 400, "missing_audience"},
	} {
		rec := call(tc.auth, tc.aud)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"error":"`+tc.code+`"`) {
			t.Errorf("%q at %q: got %d %s", tc.auth, tc.aud, rec.Code, rec.Body)
		}
		if tc.status == 401 && !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer ") {
			t.Errorf("401 without WWW-Authenticate")
		}
	}
}

func (f *fixture) issueFor(t testing.TB, user, agent, grant string) (string, Claims) {
	t.Helper()
	tok, c, err := f.iss.Issue(Request{UserID: user, AgentID: agent, Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "task-1", GrantID: grant})
	if err != nil {
		t.Fatal(err)
	}
	return tok, c
}

func TestApplyKinds(t *testing.T) {
	type tok struct{ user, agent, grant string }
	all := []tok{{"alice", "scheduler-7", "g1"}, {"alice", "scheduler-7", "g2"}, {"alice", "mailer-2", "g3"}, {"bob", "scheduler-7", "g4"}}
	for _, tc := range []struct {
		r       Revocation
		refused []bool // per token in all
	}{
		{Revocation{Kind: RevokeGrant, Grant: "g1"}, []bool{true, false, false, false}},
		{Revocation{Kind: RevokeAgent, User: "alice", Agent: "scheduler-7"}, []bool{true, true, false, false}},
		{Revocation{Kind: RevokeUser, User: "alice"}, []bool{true, true, true, false}},
	} {
		for _, size := range []int{0, -1} {
			f := setup(t, size)
			toks := make([]string, len(all))
			for i, a := range all {
				toks[i], _ = f.issueFor(t, a.user, a.agent, a.grant)
				f.v.Verify(toks[i], "calendar") // cached, where there is a cache
			}
			tc.r.At = f.clk.Now().Unix()
			if err := f.v.Apply(tc.r); err != nil {
				t.Fatal(err)
			}
			for i, tk := range toks {
				_, err := f.v.Verify(tk, "calendar")
				if got := errors.Is(err, ErrRevoked); got != tc.refused[i] {
					t.Errorf("%s revocation, cache %d: token %v refused=%v, want %v (%v)", tc.r.Kind, size, all[i], got, tc.refused[i], err)
				}
			}
			// The cutoff leaves later tokens alone.
			f.clk.Add(time.Second)
			fresh, _ := f.issueFor(t, "alice", "scheduler-7", "g1")
			if _, err := f.v.Verify(fresh, "calendar"); err != nil {
				t.Errorf("%s revocation refused a token issued after it: %v", tc.r.Kind, err)
			}
		}
	}
}

func TestApplyRejectsBadRevocations(t *testing.T) {
	f := setup(t, 0)
	now := f.clk.Now().Unix()
	for _, r := range []Revocation{
		{Kind: "everything", At: now},
		{Kind: RevokeToken, At: now},
		{Kind: RevokeToken, JTI: "x"},
		{Kind: RevokeGrant, At: now},
		{Kind: RevokeAgent, User: "alice", At: now},
		{Kind: RevokeUser, At: now},
	} {
		if err := f.v.Apply(r); err == nil {
			t.Errorf("%+v applied", r)
		}
	}
	tok, _ := f.issue(t, "alice")
	if _, err := f.v.Verify(tok, "calendar"); err != nil {
		t.Fatalf("a refused revocation still revoked something: %v", err)
	}
}

func TestSweepForgetsCutoffs(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issueFor(t, "alice", "scheduler-7", "g1")
	now := f.clk.Now().Unix()
	f.v.Apply(Revocation{Kind: RevokeGrant, Grant: "g1", At: now})
	f.v.Apply(Revocation{Kind: RevokeAgent, User: "alice", Agent: "scheduler-7", At: now})
	f.v.Apply(Revocation{Kind: RevokeUser, User: "alice", At: now})
	f.clk.Add(4 * time.Minute)
	f.v.Sweep()
	_, err := f.v.Verify(tok, "calendar")
	wantErr(t, err, ErrRevoked)
	f.clk.Add(2 * time.Minute) // every token from before the cutoffs has expired
	f.v.Sweep()
	if n := len(f.v.rev.grants) + len(f.v.rev.agents) + len(f.v.rev.users); n != 0 {
		t.Fatalf("%d spent cutoffs kept", n)
	}
}

func TestAuthenticSkipsAudienceAndRevocation(t *testing.T) {
	f := setup(t, 0)
	tok, c := f.issue(t, "alice")
	f.v.Revoke(c.ID, time.Unix(c.ExpiresAt, 0))
	if got, err := f.v.Authentic(tok); err != nil || got.ID != c.ID {
		t.Fatalf("Authentic: %v %v", got, err)
	}
	_, err := f.v.Authentic(tok[:len(tok)-4] + "AAAA")
	wantErr(t, err, ErrSignature)
	f.clk.Add(6 * time.Minute)
	_, err = f.v.Authentic(tok)
	wantErr(t, err, ErrExpired)
}

func TestGrantIDInToken(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issueFor(t, "alice", "scheduler-7", "g1")
	c, err := f.v.Verify(tok, "calendar")
	if err != nil || c.GrantID != "g1" {
		t.Fatalf("grant id: %q %v", c.GrantID, err)
	}
	plain, _ := f.issue(t, "alice")
	if raw, _ := b64.DecodeString(strings.Split(plain, ".")[1]); strings.Contains(string(raw), "grant_id") {
		t.Fatalf("a token without a grant carries grant_id: %s", raw)
	}
}

func TestVerifyHandlerAuthorizer(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issue(t, "u")
	h := VerifyHandler(f.v, "calendar", WithAuthorizer(func(r *http.Request, c *Claims) (bool, string, error) {
		switch a := r.Header.Get("Katana-Action"); {
		case a == "":
			return false, "", errors.New(`send the action as Katana-Action: <action>`)
		case a == "events.create" && c.Subject == "u":
			return true, "line 1", nil
		}
		return false, `line "2"`, nil
	}))
	call := func(auth, action string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/verify", nil)
		req.Header.Set("Authorization", auth)
		req.Header.Set("Katana-Action", action)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("Bearer "+tok, "events.create"); rec.Code != 200 || rec.Header().Get("Katana-Rule") != "line 1" || rec.Header().Get("Katana-User") != "u" {
		t.Fatalf("allowed: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	rec := call("Bearer "+tok, "events.delete")
	var body map[string]any
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != 403 || body["active"] != false || body["rule"] != `line "2"` || body["error"] != "denied" {
		t.Fatalf("denied: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "insufficient_scope") || rec.Header().Get("Katana-User") != "" {
		t.Fatalf("denied headers: %v", rec.Header())
	}
	if rec := call("Bearer "+tok, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"active":false,"error":"invalid_request","error_description":"send the action as Katana-Action: \u003caction\u003e"`) {
		t.Fatalf("undecidable: %d %s", rec.Code, rec.Body)
	}
	// A bad token never reaches the authorizer.
	if rec := call("Bearer junk", "events.create"); rec.Code != 401 {
		t.Fatalf("bad token: %d", rec.Code)
	}
}

func TestVerifyHandlerRecorder(t *testing.T) {
	f := setup(t, 0)
	tok, c := f.issue(t, "u")
	var got []Outcome
	h := VerifyHandler(f.v, "calendar",
		WithAuthorizer(func(r *http.Request, _ *Claims) (bool, string, error) {
			if r.Header.Get("Katana-Action") == "" {
				return false, "", errors.New("no action")
			}
			return r.Header.Get("Katana-Action") == "events.create", "line 4", nil
		}),
		WithRecorder(func(o *Outcome) { got = append(got, *o) }))
	for _, tc := range []struct{ auth, action string }{
		{"Bearer " + tok, "events.create"},
		{"Bearer " + tok, "events.delete"},
		{"Bearer " + tok, ""},
		{"Bearer junk", "events.create"},
		{"", "events.create"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/verify", nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		req.Header.Set("Katana-Action", tc.action)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	want := []struct {
		code, rule string
		claims     bool
	}{{"ok", "line 4", true}, {"denied", "line 4", true}, {"invalid_request", "", true}, {"malformed", "", false}, {"missing_token", "", false}}
	if len(got) != len(want) {
		t.Fatalf("%d outcomes recorded, want %d", len(got), len(want))
	}
	for i, w := range want {
		o := got[i]
		if o.Code != w.code || o.Rule != w.rule || (o.Claims != nil) != w.claims || o.Request == nil {
			t.Errorf("outcome %d: %+v, want %+v", i, o, w)
		}
		if w.claims && (o.Claims.ID != c.ID || o.Audience != "calendar") {
			t.Errorf("outcome %d: claims %+v audience %q", i, o.Claims, o.Audience)
		}
	}
}

func TestVerifyHandlerLimiter(t *testing.T) {
	f := setup(t, 0)
	tok, _ := f.issue(t, "u")
	var allow bool
	var asked int
	var codes []string
	h := VerifyHandler(f.v, "calendar",
		WithLimiter(func(c *Claims) (bool, time.Duration) {
			asked++
			return allow, 1500 * time.Millisecond
		}),
		WithAuthorizer(func(*http.Request, *Claims) (bool, string, error) { return false, "never", nil }),
		WithRecorder(func(o *Outcome) { codes = append(codes, o.Code) }))
	ask := func(auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/verify", nil)
		req.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	w := ask("Bearer " + tok)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "2" ||
		w.Body.String() != `{"active":false,"error":"rate_limited","retry_after_ms":1500}` {
		t.Fatalf("limited: %d %q %s", w.Code, w.Header().Get("Retry-After"), w.Body)
	}
	allow = true
	if w := ask("Bearer " + tok); w.Code != http.StatusForbidden {
		t.Fatalf("within the rate, the authorizer still decides: %d", w.Code)
	}
	if ask("Bearer junk"); asked != 2 {
		t.Fatalf("the limiter was asked about a bad token")
	}
	if fmt.Sprint(codes) != "[rate_limited denied malformed]" {
		t.Fatalf("recorded %v", codes)
	}
}
