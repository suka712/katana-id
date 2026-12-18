package revbus

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
)

const issuer = "https://katana.test"

type env struct {
	t    *testing.T
	ns   *natsembed.Server
	iss  *agenttoken.Issuer
	keys *agenttoken.Keyring
}

func newEnv(t *testing.T) *env {
	ns, err := natsembed.Start(natsembed.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ns.Close)
	keys, err := agenttoken.NewKeyring(10 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, ns: ns, iss: &agenttoken.Issuer{Name: issuer, Keys: keys}, keys: keys}
}

func (e *env) conn() *nats.Conn {
	nc, err := e.ns.Connect()
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(nc.Close)
	return nc
}

func (e *env) publisher() *Publisher {
	p, err := NewPublisher(context.Background(), e.conn(), StreamOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

func (e *env) verifier() *agenttoken.Verifier {
	return agenttoken.NewVerifier(agenttoken.Config{Issuer: issuer, Keys: e.keys})
}

func (e *env) token(user string) (string, agenttoken.Claims) {
	tok, c, err := e.iss.Issue(agenttoken.Request{UserID: user, AgentID: "scheduler-7", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "t"})
	if err != nil {
		e.t.Fatal(err)
	}
	return tok, c
}

func (e *env) follow(ctx context.Context, v *agenttoken.Verifier) *Follower {
	f, err := Follow(ctx, e.conn(), v, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	select {
	case <-f.Ready():
	case <-time.After(5 * time.Second):
		e.t.Fatal("follower never caught up")
	}
	return f
}

func revokeToken(id string, c agenttoken.Claims) agenttoken.Revocation {
	return agenttoken.Revocation{ID: id, Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt}
}

func waitRevoked(t *testing.T, v *agenttoken.Verifier, tok string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err := v.Verify(tok, "calendar")
		if errors.Is(err, agenttoken.ErrRevoked) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still not revoked: %v", err)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestRevocationReachesEveryVerifier(t *testing.T) {
	e := newEnv(t)
	pub := e.publisher()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	vs := []*agenttoken.Verifier{e.verifier(), e.verifier(), e.verifier()}
	tok, c := e.token("alice")
	other, _ := e.token("bob")
	for _, v := range vs {
		e.follow(ctx, v)
		if _, err := v.Verify(tok, "calendar"); err != nil { // and cache it
			t.Fatal(err)
		}
	}
	if err := pub.Publish(ctx, revokeToken("r1", c)); err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		waitRevoked(t, v, tok)
		if _, err := v.Verify(other, "calendar"); err != nil {
			t.Fatalf("another token refused: %v", err)
		}
	}
}

func TestLateFollowerCatchesUp(t *testing.T) {
	e := newEnv(t)
	pub := e.publisher()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var toks []string
	for i, user := range []string{"a", "b", "c"} {
		tok, c := e.token(user)
		toks = append(toks, tok)
		if err := pub.Publish(ctx, revokeToken(string(rune('x'+i)), c)); err != nil {
			t.Fatal(err)
		}
	}
	v := e.verifier()
	f := e.follow(ctx, v) // Ready: everything already in the stream is applied
	if f.Applied() != 3 {
		t.Fatalf("applied %d of 3 before Ready", f.Applied())
	}
	for _, tok := range toks {
		if _, err := v.Verify(tok, "calendar"); !errors.Is(err, agenttoken.ErrRevoked) {
			t.Fatalf("late follower accepted a revoked token: %v", err)
		}
	}
}

func TestRepeatedIDIsStoredOnce(t *testing.T) {
	e := newEnv(t)
	pub := e.publisher()
	_, c := e.token("alice")
	ctx := context.Background()
	for range 3 {
		if err := pub.Publish(ctx, revokeToken("same", c)); err != nil {
			t.Fatal(err)
		}
	}
	js, _ := jetstream.New(e.conn())
	s, err := js.Stream(ctx, Stream)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := s.Info(ctx)
	if info.State.Msgs != 1 {
		t.Fatalf("stream holds %d copies", info.State.Msgs)
	}
}

func TestFollowerWaitsForTheStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := e.verifier()
	got := make(chan *Follower)
	go func() {
		f, err := Follow(ctx, e.conn(), v, nil)
		if err != nil {
			t.Error(err)
		}
		got <- f
	}()
	time.Sleep(300 * time.Millisecond) // the follower is waiting: no stream yet
	pub := e.publisher()
	f := <-got
	<-f.Ready()
	tok, c := e.token("alice")
	pub.Send(revokeToken("r1", c))
	waitRevoked(t, v, tok)
}

func TestOnApplyAndDown(t *testing.T) {
	e := newEnv(t)
	pub := e.publisher()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	applied := make(chan agenttoken.Revocation, 1)
	nc := e.conn()
	f, err := Follow(ctx, nc, e.verifier(), func(r agenttoken.Revocation) { applied <- r })
	if err != nil {
		t.Fatal(err)
	}
	<-f.Ready()
	_, c := e.token("alice")
	pub.Send(revokeToken("r1", c))
	select {
	case r := <-applied:
		if r.ID != "r1" || r.JTI != c.ID {
			t.Fatalf("onApply got %+v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("onApply never ran")
	}
	if f.Down() != 0 {
		t.Fatal("down while connected")
	}
	nc.Close()
	time.Sleep(50 * time.Millisecond)
	if f.Down() == 0 {
		t.Fatal("not down after the connection closed")
	}
}
