package main

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/revbus"
)

// firstEvents reads the feed up to "ready".
func (s *server) firstEvents() (events []string) {
	s.t.Helper()
	srv := httptest.NewServer(s.h)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/v1/revocations")
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	for lines := bufio.NewScanner(res.Body); lines.Scan() && lines.Text() != "event: ready"; {
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
			events = append(events, data)
		}
	}
	if len(events) == 0 {
		s.t.Fatal("the feed is empty")
	}
	return events
}

// A verifier that has nothing but the public URL of the server hears of every
// kind of revocation.
func TestOutsideVerifierOnTheFeed(t *testing.T) {
	s := newServer(t)
	srv := httptest.NewServer(s.h)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // before srv.Close, which waits for connections to end
	keys, err := agenttoken.NewRemoteKeys(ctx, srv.URL+"/.well-known/jwks.json")
	if err != nil {
		t.Fatal(err)
	}
	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuerURL, Keys: keys})
	f := revbus.FollowFeed(ctx, srv.URL+"/v1/revocations", v, nil)
	select {
	case <-f.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("never caught up")
	}

	cookie := s.signIn()
	id, secret := s.grant(cookie, "scheduler-7")
	_, secret2 := s.grant(cookie, "mailer-2")
	one, two, mail := s.token(secret, "scheduler-7"), s.token(secret, "scheduler-7"), s.token(secret2, "mailer-2")
	accepted(t, s, v, one, "a new token")

	s.revokeToken(one)
	refusedSoon(t, v, one, "token revoked")
	accepted(t, s, v, two, "the grant's other token")

	if code, _ := s.do("DELETE", "/v1/grants/"+id, "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}
	refusedSoon(t, v, two, "grant revoked")
	accepted(t, s, v, mail, "another grant's token")

	if code, _ := s.do("POST", "/v1/agent-tokens/revoke", `{"agent_id":"mailer-2"}`, "Cookie", cookie); code != 204 {
		t.Fatalf("revoke agent: %d", code)
	}
	refusedSoon(t, v, mail, "agent revoked")

	other := s.signIn()
	_, secret3 := s.grant(other, "scheduler-7")
	last := s.token(secret3, "scheduler-7")
	accepted(t, s, v, last, "another user's token")
	if code, _ := s.do("POST", "/v1/agent-tokens/revoke", "", "Cookie", other); code != 204 {
		t.Fatalf("revoke all: %d", code)
	}
	refusedSoon(t, v, last, "user's tokens revoked")

	if n := s.metric("katana_revocation_feed_connections"); n != 1 {
		t.Fatalf("%v connections in the metrics, want 1", n)
	}
}
