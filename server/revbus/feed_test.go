package revbus

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for start := time.Now(); !ok(); time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("still not: %s", what)
		}
	}
}

func TestFeed(t *testing.T) {
	e := newEnv(t)
	feed := &Feed{}
	srv := httptest.NewServer(feed)
	defer srv.Close()
	v := e.verifier()
	refused := func(tok string) func() bool {
		return func() bool { _, err := v.Verify(tok, "calendar"); return errors.Is(err, agenttoken.ErrRevoked) }
	}
	before, c := e.token("before")
	feed.Add(agenttoken.Revocation{ID: "1", Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt})
	feed.Add(agenttoken.Revocation{ID: "1", Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt}) // a repeat

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	f := FollowFeed(ctx, srv.URL, v, func(agenttoken.Revocation) { calls++ })
	select {
	case <-f.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("never caught up")
	}
	if !refused(before)() || f.Applied() != 1 || f.Down() != 0 {
		t.Fatalf("ready, but applied %d and down for %s", f.Applied(), f.Down())
	}

	during, _ := e.token("during")
	other, _ := e.token("other")
	feed.Add(agenttoken.Revocation{ID: "2", Kind: agenttoken.RevokeUser, User: "during", At: time.Now().Unix()})
	waitFor(t, "a new revocation is applied", refused(during))

	// The connection breaks, and a revocation is made before it is back.
	srv.CloseClientConnections()
	missed, _ := e.token("missed")
	feed.Add(agenttoken.Revocation{ID: "3", Kind: agenttoken.RevokeUser, User: "missed", At: time.Now().Unix()})
	waitFor(t, "the one made while it was away is applied", refused(missed))
	waitFor(t, "it is up again", func() bool { return f.Down() == 0 })
	if _, err := v.Verify(other, "calendar"); err != nil {
		t.Fatalf("a token nobody revoked: %v", err)
	}
	if f.Applied() != 3 {
		t.Fatalf("applied %d, want each of 3 once", f.Applied())
	}

	// The server stops: its connections end, and the follower says so.
	feed.Close()
	waitFor(t, "nobody is connected", func() bool { return feed.Open() == 0 })
	waitFor(t, "the follower knows it is cut off", func() bool { return f.Down() > 0 })
}

// What a stranger sees, byte for byte, and how many of them may look.
func TestFeedToStrangers(t *testing.T) {
	feed := &Feed{Client: func(r *http.Request) string { return r.Header.Get("From") }}
	srv := httptest.NewServer(feed)
	defer srv.Close()
	for i, r := range []agenttoken.Revocation{
		{Kind: agenttoken.RevokeUser, User: "0b0c1d9e-user"},
		{Kind: agenttoken.RevokeAgent, User: "0b0c1d9e-user", Agent: "scheduler-7"},
		{Kind: agenttoken.RevokeGrant, Grant: "77aa-grant"},
	} {
		r.ID, r.At = fmt.Sprint("id-", i), 1_800_000_000
		feed.Add(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	open := func(from string) *http.Response {
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
		req.Header.Set("From", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := open("a")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %v", res.Status, res.Header)
	}
	var seen strings.Builder
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() && lines.Text() != "event: ready" {
		seen.WriteString(lines.Text() + "\n")
	}
	if n := strings.Count(seen.String(), "data: {"); n != 3 {
		t.Fatalf("%d events:\n%s", n, seen.String())
	}
	for _, name := range []string{"0b0c1d9e", "scheduler", "77aa"} {
		if strings.Contains(seen.String(), name) {
			t.Fatalf("the feed names %s:\n%s", name, seen.String())
		}
	}

	for range feedMaxClient - 1 {
		open("a")
	}
	if res := open("a"); res.StatusCode != 503 || res.Header.Get("Retry-After") == "" {
		t.Fatalf("one client's connection %d: %s", feedMaxClient+1, res.Status)
	}
	if res := open("b"); res.StatusCode != 200 {
		t.Fatalf("another client pays for it: %s", res.Status)
	}
	cancel()
	waitFor(t, "everyone who left is forgotten", func() bool { return feed.Open() == 0 && len(feed.clients) == 0 })
}
