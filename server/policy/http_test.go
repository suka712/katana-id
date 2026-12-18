package policy

import (
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

func TestAuthorizer(t *testing.T) {
	p, err := Compile(`
allow events.create if resource.calendar == user and resource.attendees <= 20
deny events.create if agent == "intern"
`)
	if err != nil {
		t.Fatal(err)
	}
	live := NewLive(p)
	authorize := live.Authorizer()
	c := &agenttoken.Claims{Subject: "u1", Actor: agenttoken.Actor{Subject: "scheduler-7"}}
	ask := func(action, resource string) (bool, string, error) {
		r := httptest.NewRequest("POST", "/v1/verify", nil)
		if action != "" {
			r.Header.Set("Katana-Action", action)
		}
		if resource != "" {
			r.Header.Set("Katana-Resource", resource)
		}
		return authorize(r, c)
	}

	if ok, rule, err := ask("events.create", `{"calendar":"u1","attendees":3}`); !ok || rule != "line 2" || err != nil {
		t.Fatalf("own calendar: %v %q %v", ok, rule, err)
	}
	if ok, rule, err := ask("events.create", `{"calendar":"u2","attendees":3}`); ok || rule != "" || err != nil {
		t.Fatalf("someone else's: %v %q %v", ok, rule, err)
	}
	if ok, _, _ := ask("events.create", ""); ok {
		t.Fatal("allowed with no resource")
	}
	for _, bad := range []string{`[1]`, `null`, `{"calendar":`, `"u1"`, `{"a":"` + strings.Repeat("x", MaxResourceHeader) + `"}`} {
		if _, _, err := ask("events.create", bad); err == nil {
			t.Errorf("resource %.20q accepted", bad)
		}
	}
	if _, _, err := ask("", ""); err == nil || !strings.Contains(err.Error(), "Katana-Action") {
		t.Fatalf("no action: %v", err)
	}

	// A new policy applies to the next request.
	p2, _ := Compile(`allow events.*`)
	live.Set(p2)
	if ok, rule, _ := ask("events.delete", ""); !ok || rule != "line 1" {
		t.Fatalf("after Set: %v %q", ok, rule)
	}
}

// BenchmarkAuthorizer is what -policy adds to a verify: reading the
// Katana-Resource header and deciding.
func BenchmarkAuthorizer(b *testing.B) {
	p, err := Compile(`
allow events.create if resource.calendar == user and resource.attendees <= 20 and "events:create" in scopes
deny events.* if resource.locked == true
`)
	if err != nil {
		b.Fatal(err)
	}
	authorize := NewLive(p).Authorizer()
	c := &agenttoken.Claims{Subject: "u1", Actor: agenttoken.Actor{Subject: "scheduler-7"}, Scope: "events:read events:create"}
	r := httptest.NewRequest("POST", "/v1/verify", nil)
	r.Header.Set("Katana-Action", "events.create")
	r.Header.Set("Katana-Resource", `{"calendar":"u1","attendees":3,"title":"Standup"}`)
	b.ReportAllocs()
	for b.Loop() {
		if ok, _, _ := authorize(r, c); !ok {
			b.Fatal("denied")
		}
	}
}
