package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/revbus"
)

// bus is a NATS server the test shares with the Katana server under test, so
// an outside verifier can follow the same revocations a tool would.
func bus(t *testing.T) *natsembed.Server {
	ns, err := natsembed.Start(natsembed.Options{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ns.Close)
	return ns
}

// outsideVerifier trusts the server's published keys and follows the bus.
func outsideVerifier(t *testing.T, s *server, ns *natsembed.Server) *agenttoken.Verifier {
	_, jwks := s.do("GET", "/.well-known/jwks.json", "")
	raw, _ := json.Marshal(jwks)
	set, err := agenttoken.ParseJWKS(raw)
	if err != nil {
		t.Fatal(err)
	}
	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuerURL, Keys: set})
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f, err := revbus.Follow(ctx, nc, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("outside verifier never caught up")
	}
	return v
}

func (s *server) grant(cookie, agent string) (id, secret string) {
	s.t.Helper()
	code, g := s.do("POST", "/v1/grants", `{"agent_id":"`+agent+`","scopes":["events:create"],"audiences":["calendar"]}`, "Cookie", cookie)
	if code != 201 {
		s.t.Fatalf("grant: %d %v", code, g)
	}
	return g["id"].(string), g["secret"].(string)
}

func (s *server) token(secret, agent string) string {
	s.t.Helper()
	code, tok := s.exchange(secret, agent, "calendar", "events:create")
	if code != 200 {
		s.t.Fatalf("exchange: %d %v", code, tok)
	}
	return tok["access_token"].(string)
}

// verifyCode is what the server's own /v1/verify says.
func (s *server) verifyCode(tok string) (int, any) {
	code, v := s.do("POST", "/v1/verify", "", "Authorization", "Bearer "+tok, "Katana-Audience", "calendar")
	return code, v["error"]
}

func refusedSoon(t *testing.T, v *agenttoken.Verifier, tok, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err := v.Verify(tok, "calendar")
		if errors.Is(err, agenttoken.ErrRevoked) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the outside verifier still says %v", what, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func accepted(t *testing.T, s *server, v *agenttoken.Verifier, tok, what string) {
	t.Helper()
	if code, e := s.verifyCode(tok); code != 200 {
		t.Fatalf("%s: server refused it: %d %v", what, code, e)
	}
	if _, err := v.Verify(tok, "calendar"); err != nil {
		t.Fatalf("%s: outside verifier refused it: %v", what, err)
	}
}

func TestRevocationsReachEveryVerifier(t *testing.T) {
	ns := bus(t)
	s := newServerOnBus(t, ns.URL())
	out := outsideVerifier(t, s, ns)
	cookie := s.signIn()
	_, schedSecret := s.grant(cookie, "scheduler-7")
	mailGrant, mailSecret := s.grant(cookie, "mailer-2")
	sched, mail := s.token(schedSecret, "scheduler-7"), s.token(mailSecret, "mailer-2")
	accepted(t, s, out, sched, "before")
	accepted(t, s, out, mail, "before")

	// One token, by whoever holds it (RFC 7009).
	revoke := func(tok string) int {
		code, _ := s.do("POST", "/v1/revoke", url.Values{"token": {tok}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
		return code
	}
	if code := revoke(sched); code != 200 {
		t.Fatalf("revoke token: %d", code)
	}
	if code, e := s.verifyCode(sched); code != 401 || e != "revoked" {
		t.Fatalf("server after token revoke: %d %v", code, e)
	}
	refusedSoon(t, out, sched, "token revoke")
	accepted(t, s, out, mail, "another agent's token after a token revoke")
	if code := revoke(sched); code != 200 {
		t.Fatalf("revoking it again: %d", code)
	}
	if code := revoke("not-a-token"); code != 200 {
		t.Fatalf("revoking garbage: %d, want 200 (RFC 7009)", code)
	}
	if code, e := s.do("POST", "/v1/revoke", "", "Content-Type", "application/x-www-form-urlencoded"); code != 400 || e["error"] != "invalid_request" {
		t.Fatalf("revoke with no token: %d %v", code, e)
	}

	// One agent's tokens, by the user.
	sched2 := s.token(schedSecret, "scheduler-7")
	if code, e := s.do("POST", "/v1/agent-tokens/revoke", `{"agent_id":"scheduler-7"}`, "Cookie", cookie); code != 204 {
		t.Fatalf("revoke agent: %d %v", code, e)
	}
	refusedSoon(t, out, sched2, "agent revoke")
	if code, e := s.verifyCode(sched2); code != 401 || e != "revoked" {
		t.Fatalf("server after agent revoke: %d %v", code, e)
	}
	accepted(t, s, out, mail, "another agent's token after an agent revoke")
	if code, _ := s.do("POST", "/v1/agent-tokens/revoke", `{"agent_id":"has space"}`, "Cookie", cookie); code != 400 {
		t.Fatalf("bad agent id: %d", code)
	}

	// A grant: no new tokens, and its live ones stop too.
	if code, _ := s.do("DELETE", "/v1/grants/"+mailGrant, "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}
	refusedSoon(t, out, mail, "grant revoke")
	if code, e := s.verifyCode(mail); code != 401 || e != "revoked" {
		t.Fatalf("server after grant revoke: %d %v", code, e)
	}
	if code, _ := s.do("DELETE", "/v1/grants/"+mailGrant, "", "Cookie", cookie); code != 404 {
		t.Fatalf("revoking a revoked grant: %d", code)
	}
}

// A restarted server publishes recent revocations again from the database,
// so a bus that lost them, or a new one, still carries them to verifiers that
// may still trust the old keys (they cache the JWKS for five minutes).
func TestRestartPublishesRecentRevocationsAgain(t *testing.T) {
	s1 := newServerOnBus(t, bus(t).URL())
	cookie := s1.signIn()
	_, secret := s1.grant(cookie, "scheduler-7")
	tok := s1.token(secret, "scheduler-7")
	if code, _ := s1.do("POST", "/v1/agent-tokens/revoke", "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke all: %d", code)
	}

	ns := bus(t)                      // a fresh, empty bus
	newServerOnBus(t, ns.URL())       // the restarted server, same database
	out := outsideVerifier(t, s1, ns) // trusts the old keys, follows the new bus
	if _, err := out.Verify(tok, "calendar"); !errors.Is(err, agenttoken.ErrRevoked) {
		t.Fatalf("after the restart, a verifier on the new bus accepts a revoked token: %v", err)
	}
}

// TestRevokedGrantOnAnotherNode: a node that keeps a copy of a grant stops
// exchanging it as soon as the revocation reaches it over the bus, long
// before the copy would expire; and the revocation's cutoff outlasts any
// copy, so a token a node gave out from one anyway is refused.
func TestRevokedGrantOnAnotherNode(t *testing.T) {
	ns := bus(t)
	a, b := newServerOnBus(t, ns.URL()), newServerOnBus(t, ns.URL())
	cookie := a.signIn()
	id, secret := a.grant(cookie, "scheduler-7")
	b.token(secret, "scheduler-7") // b now keeps a copy

	start := time.Now()
	if code, e := a.do("DELETE", "/v1/grants/"+id, "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d %v", code, e)
	}
	if code, e := a.exchange(secret, "scheduler-7", "calendar", "events:create"); code != 400 || e["error"] != "invalid_grant" {
		t.Fatalf("a, which revoked it: %d %v", code, e)
	}
	for {
		code, e := b.exchange(secret, "scheduler-7", "calendar", "events:create")
		if code == 400 && e["error"] == "invalid_grant" {
			break
		}
		if code != 200 || time.Since(start) > 5*time.Second {
			t.Fatalf("b, %v after the revocation: %d %v", time.Since(start), code, e)
		}
		time.Sleep(20 * time.Millisecond) // under the per-IP limit of 600 a minute
	}
	t.Logf("b stopped exchanging the grant %v after it was revoked", time.Since(start).Round(time.Millisecond))

	revs, err := a.queries.RecentRevocations(context.Background(), pgtype.Timestamptz{Time: start.Add(-time.Second), Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	var cutoff time.Time
	for _, r := range revs {
		if r.Kind == agenttoken.RevokeGrant && r.Target == id {
			cutoff = r.Cutoff.Time
		}
	}
	if lo := start.Add(grantCacheAge).Truncate(time.Second); cutoff.Before(lo) {
		t.Errorf("cutoff %v, want %v or later: copies live %v", cutoff, lo, grantCacheAge)
	}
}
