package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/audit"
)

// TestStory runs the demo and checks each answer the agent got and each
// event Katana recorded.
func TestStory(t *testing.T) {
	out, err := run(context.Background(), io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	c := out.Calls
	if len(c) != 13 {
		t.Fatalf("%d calls:\n%s", len(c), strings.Join(c, "\n"))
	}
	for i, want := range []string{
		"create_event: created ev_1 (Standup)",
		"create_event: refused: denied by policy",
		"list_events: 1 event(s): ev_1 Standup",
		"delete_event: refused: denied by policy",
	} {
		if !strings.HasPrefix(c[i], want) {
			t.Errorf("call %d: %q, want %q…", i, c[i], want)
		}
	}
	ok, limited := 0, 0
	for _, s := range c[4:12] {
		switch {
		case strings.HasPrefix(s, "list_events: 1 event"):
			ok++
		case strings.Contains(s, "rate limited"):
			limited++
		default:
			t.Errorf("in the burst: %q", s)
		}
	}
	// A full bucket of 5, and a fifth of a token a second more.
	if ok < 5 || ok > 6 || limited != 8-ok {
		t.Errorf("burst of 8: %d answered, %d rate limited", ok, limited)
	}
	if !strings.Contains(c[12], "token was revoked") {
		t.Errorf("after revoking: %q", c[12])
	}

	var outcomes []string
	for _, e := range out.Decisions {
		if e.User != "" && (e.User != "khai" || e.Agent != "scheduler-7" || e.Task != "plan-week" || e.TokenID == "") {
			t.Errorf("event %+v", e)
		}
		outcomes = append(outcomes, audit.Kinds[e.Kind]+" "+e.Outcome)
	}
	got := strings.Join(outcomes, ",")
	for _, want := range []string{"decide ok,decide denied,decide ok,decide denied,", "verify revoked"} {
		if !strings.Contains(got, want) {
			t.Errorf("recorded %s, want %s in it", got, want)
		}
	}
	if strings.Count(got, "verify rate_limited") != limited {
		t.Errorf("recorded %s: %d rate limited", got, limited)
	}
}
