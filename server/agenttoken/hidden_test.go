package agenttoken

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// Hidden revocations refuse the same tokens as plain ones, no more and no
// fewer, whatever mix of them comes.
func TestHiddenRefusesTheSame(t *testing.T) {
	keys, err := NewKeyring(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	pick := func(what string, n int) string { return fmt.Sprintf("%s-%d", what, rand.IntN(n)) }
	refused, accepted := 0, 0
	for range 200 {
		iss := &Issuer{Name: "https://katana.test", Keys: keys, Now: clock}
		cfg := Config{Issuer: "https://katana.test", Keys: keys, Now: clock, CacheSize: 64}
		plain, hidden := NewVerifier(cfg), NewVerifier(cfg)
		type issued struct {
			tok string
			c   Claims
		}
		var toks []issued
		for range 12 {
			now = now.Add(time.Duration(rand.IntN(3)) * time.Second)
			tok, c, err := iss.Issue(Request{UserID: pick("user", 3), AgentID: pick("agent", 3), GrantID: pick("grant", 4), Audience: "t", Scopes: []string{"s"}, TaskID: "x"})
			if err != nil {
				t.Fatal(err)
			}
			toks = append(toks, issued{tok, c})
		}
		for step := range 4 {
			some := toks[rand.IntN(len(toks))].c
			r := Revocation{ID: fmt.Sprint(step), At: now.Unix() - int64(rand.IntN(10))}
			switch rand.IntN(4) {
			case 0:
				r.Kind, r.JTI, r.At = RevokeToken, some.ID, some.ExpiresAt
			case 1:
				r.Kind, r.Grant = RevokeGrant, some.GrantID
			case 2:
				r.Kind, r.User, r.Agent = RevokeAgent, some.Subject, some.Actor.Subject
			case 3:
				r.Kind, r.User = RevokeUser, some.Subject
			}
			h := r.Hidden()
			if err := plain.Apply(r); err != nil {
				t.Fatal(err)
			}
			if err := hidden.Apply(h); err != nil {
				t.Fatal(err)
			}
			wire, _ := json.Marshal(h)
			for _, name := range []string{r.JTI, r.Grant, r.User, r.Agent} {
				if name != "" && strings.Contains(string(wire), name) {
					t.Fatalf("%s names %s", wire, name)
				}
			}
			for _, tok := range toks {
				_, a := plain.Verify(tok.tok, "t")
				_, b := hidden.Verify(tok.tok, "t")
				if a != b {
					t.Fatalf("after %+v, for %+v: plain says %v, hidden %v", r, tok.c, a, b)
				}
				if a == nil {
					accepted++
				} else {
					refused++
				}
			}
		}
		now = now.Add(time.Hour) // all of it is over: nothing may pile up
		hidden.Sweep()
		if n := len(hidden.rev.hidden) + len(hidden.rev.hiddenTokens); n != 0 {
			t.Fatalf("%d hidden revocations left after every token expired", n)
		}
	}
	if refused < 500 || accepted < 500 {
		t.Fatalf("%d refused, %d accepted: the runs prove little", refused, accepted)
	}
	v := NewVerifier(Config{Keys: keys})
	for _, bad := range []Revocation{{Kind: RevokeUser, Hash: "short", At: 1}, {Kind: "x", Hash: "AAAAAAAAAAAAAAAAAAAAAA", At: 1}, {Kind: RevokeUser, Hash: "AAAAAAAAAAAAAAAAAAAAAA"}} {
		if v.Apply(bad) == nil {
			t.Errorf("applied %+v", bad)
		}
	}
}
