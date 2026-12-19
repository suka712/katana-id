package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/audit"
)

// activity lists the signed-in user's recent events as "kind outcome
// agent action".
func (s *server) activity(cookie string) []string {
	s.t.Helper()
	code, body := s.do("GET", "/v1/activity", "", "Cookie", cookie)
	if code != 200 {
		s.t.Fatalf("activity: %d %v", code, body)
	}
	var out []string
	for _, e := range body["events"].([]any) {
		m := e.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v %v %v", m["kind"], m["outcome"], m["agent"], m["action"]))
	}
	return out
}

func TestActivity(t *testing.T) {
	ns := bus(t)
	s := newServerOnBus(t, ns.URL())
	cookie, other := s.signIn(), s.signIn()

	id, secret := s.grant(cookie, "scheduler-7")
	tok := s.token(secret, "scheduler-7")
	if code, _ := s.exchange(secret, "scheduler-7", "calendar", "events:delete"); code != 400 {
		t.Fatalf("exchange beyond the grant: %d", code)
	}
	code, claims := s.do("POST", "/v1/verify", "", "Authorization", "Bearer "+tok, "Katana-Audience", "calendar")
	if code != 200 {
		t.Fatalf("verify: %d", code)
	}
	user := claims["sub"].(string)

	// A katana-verifier on the same bus denies something: it shows too.
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, _ := jetstream.New(nc)
	ctx := context.Background()
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: "verifier-eu-1"}, audit.StreamOptions{MaxBytes: 16 << 20})
	if err != nil {
		t.Fatal(err)
	}
	em.Emit(audit.Event{Kind: audit.KindDecide, Outcome: "denied", User: user, Agent: "scheduler-7", Audience: "calendar", Action: "events.delete", Rule: "line 3"})
	em.Close(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for len(s.activity(cookie)) < 4 {
		if time.Now().After(deadline) {
			t.Fatalf("the verifier's event never arrived: %v", s.activity(cookie))
		}
		time.Sleep(20 * time.Millisecond)
	}

	if code, _ := s.do("POST", "/v1/revoke", url.Values{"token": {tok}}.Encode(), "Content-Type", "application/x-www-form-urlencoded"); code != 200 {
		t.Fatalf("revoke token: %d", code)
	}
	if code, _ := s.do("POST", "/v1/agent-tokens/revoke", `{"agent_id":"scheduler-7"}`, "Cookie", cookie); code != 204 {
		t.Fatalf("revoke agent: %d", code)
	}
	if code, _ := s.do("DELETE", "/v1/grants/"+id, "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}

	want := []string{
		"issue ok scheduler-7 events:create",
		"issue invalid_scope scheduler-7 events:delete",
		"verify ok scheduler-7 <nil>",
		"decide denied scheduler-7 events.delete",
		"revoke ok scheduler-7 token",
		"revoke ok scheduler-7 agent",
		"revoke ok scheduler-7 grant",
	}
	if got := s.activity(cookie); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("activity:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := s.activity(other); len(got) != 0 {
		t.Fatalf("another user sees %v", got)
	}
	if code, _ := s.do("GET", "/v1/activity", ""); code != 401 {
		t.Fatalf("signed out: %d", code)
	}

	// A browser's EventSource gets the same, then each new event live.
	srv := httptest.NewServer(s.h)
	defer srv.Close()
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(sctx, "GET", srv.URL+"/v1/activity", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cookie", cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		t.Fatalf("stream: %d %s", res.StatusCode, ct)
	}
	lines := bufio.NewScanner(res.Body)
	next := func() map[string]any {
		t.Helper()
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var m map[string]any
				json.Unmarshal([]byte(data), &m)
				return m
			}
		}
		t.Fatalf("stream ended: %v", lines.Err())
		return nil
	}
	for range want {
		next()
	}
	_, secret2 := s.grant(cookie, "mailer-2")
	s.token(secret2, "mailer-2")
	if e := next(); e["kind"] != "issue" || e["agent"] != "mailer-2" || e["token_id"] == nil {
		t.Fatalf("live event: %v", e)
	}
}
