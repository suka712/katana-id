package policy

import (
	"encoding/json"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

const calendar = `
# Calendar tool
allow events.create, events.update
  if resource.owner == user
  and resource.duration <= 2h
  and agent in ["scheduler-7", "assistant"]

allow events.read if resource.owner == user or user in resource.shared_with

deny events.* if resource.calendar == "board" and not ("board:write" in scopes)

deny * if resource.locked == true
allow files:* if "files:read" in scopes
`

func in(js string) map[string]any {
	var m map[string]any
	d := json.NewDecoder(strings.NewReader(js))
	d.UseNumber() // numbers arrive as json.Number, like from a server that keeps them exact
	if err := d.Decode(&m); err != nil {
		panic(err)
	}
	return m
}

func TestDecide(t *testing.T) {
	p, err := Compile(calendar)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		input string
		allow bool
		rule  string
	}{
		{"owner books a short meeting", `{"action":"events.create","user":"u1","agent":"scheduler-7","resource":{"owner":"u1","duration":3600}}`, true, "line 3"},
		{"too long", `{"action":"events.create","user":"u1","agent":"scheduler-7","resource":{"owner":"u1","duration":10800}}`, false, ""},
		{"exactly 2h", `{"action":"events.update","user":"u1","agent":"assistant","resource":{"owner":"u1","duration":7200}}`, true, "line 3"},
		{"other agent", `{"action":"events.create","user":"u1","agent":"mailer-2","resource":{"owner":"u1","duration":60}}`, false, ""},
		{"someone else's calendar", `{"action":"events.create","user":"u1","agent":"scheduler-7","resource":{"owner":"u2","duration":60}}`, false, ""},
		{"no duration: missing is false", `{"action":"events.create","user":"u1","agent":"scheduler-7","resource":{"owner":"u1"}}`, false, ""},
		{"duration of the wrong type", `{"action":"events.create","user":"u1","agent":"scheduler-7","resource":{"owner":"u1","duration":"1h"}}`, false, ""},
		{"read own", `{"action":"events.read","user":"u1","resource":{"owner":"u1"}}`, true, "line 8"},
		{"read shared", `{"action":"events.read","user":"u1","resource":{"owner":"u2","shared_with":["u3","u1"]}}`, true, "line 8"},
		{"read not shared", `{"action":"events.read","user":"u1","resource":{"owner":"u2","shared_with":["u3"]}}`, false, ""},
		{"board without scope: deny wins", `{"action":"events.read","user":"u1","scopes":["events:read"],"resource":{"owner":"u1","calendar":"board"}}`, false, "line 10"},
		{"board with scope", `{"action":"events.read","user":"u1","scopes":["board:write"],"resource":{"owner":"u1","calendar":"board"}}`, true, "line 8"},
		{"board, no scopes at all: not of missing is true", `{"action":"events.read","user":"u1","resource":{"owner":"u1","calendar":"board"}}`, false, "line 10"},
		{"locked, any action", `{"action":"files:get","scopes":["files:read"],"resource":{"locked":true}}`, false, "line 12"},
		{"files prefix", `{"action":"files:get","scopes":["files:read"]}`, true, "line 13"},
		{"unknown action", `{"action":"payments.send","user":"u1","resource":{"owner":"u1"}}`, false, ""},
		{"no action", `{"user":"u1"}`, false, ""},
		{"float64", `{"action":"events.create","user":"u1","agent":"assistant","resource":{"owner":"u1","duration":60.0}}`, true, "line 3"},
	} {
		got := p.Decide(in(tc.input))
		if got.Allow != tc.allow || got.Rule != tc.rule {
			t.Errorf("%s: got %+v, want allow=%v rule=%q", tc.name, got, tc.allow, tc.rule)
		}
	}
}

func TestDecideTypedInput(t *testing.T) {
	p, err := Compile(`allow x if user == "u" and n >= 3 and tags == ["a", "b"] and meta == m2 and "a" in tags`)
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]any{"action": "x", "user": "u", "n": int64(3), "tags": []string{"a", "b"},
		"meta": map[string]string{"k": "v"}, "m2": map[string]any{"k": "v"}}
	if !p.Allowed(ok) {
		t.Fatal("typed Go values should compare like their JSON forms")
	}
	ok["m2"] = map[string]any{"k": "w"}
	if p.Allowed(ok) {
		t.Fatal("different objects compared equal")
	}
}

func TestParseErrors(t *testing.T) {
	for src, want := range map[string]string{
		`permit x`:                      "starts with allow or deny",
		`allow`:                         "expected an action",
		`allow x*`:                      "expected an action",
		`allow *.x`:                     "expected an action",
		`allow x if`:                    "expected an attribute or a constant",
		`allow x if user`:               "expected a comparison",
		`allow x if "a" == "b"`:         "two constants",
		`allow x if user < "a"`:         "compares numbers",
		`allow x if user in "a"`:        "needs a list",
		`allow x if [1] in tags`:        "list can't be in a list",
		`allow x if user == "abc`:       "closing quote",
		`allow x if n < 5y`:             "duration unit",
		`allow x if (user == "a"`:       "expected )",
		`allow x if user == "a" user`:   "expected and, or, or the next rule",
		`allow x if user-name == "a"`:   "not an attribute",
		`allow x if user in [a]`:        "constants only",
		"allow x\n  if user == \"a\" &": `unexpected '&'`,
	} {
		_, err := Compile(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want an error with %q", src, err, want)
		}
	}
	_, err := Compile("allow x\n  if user == 5y")
	if e, ok := err.(*Error); !ok || e.Line != 2 {
		t.Errorf("error line: %v", err)
	}
}

func TestDurationsAndPrecedence(t *testing.T) {
	p, err := Compile(`allow x if a == 1 or b == 1 and c == 1
allow y if not a == 1 and b == 90s
allow z if d <= 7d`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(js string, want bool) {
		t.Helper()
		if got := p.Allowed(in(js)); got != want {
			t.Errorf("%s: %v", js, got)
		}
	}
	check(`{"action":"x","a":1}`, true)         // a or (b and c)
	check(`{"action":"x","b":1}`, false)        // b alone isn't enough
	check(`{"action":"y","b":90}`, true)        // not a (missing), b == 90 s
	check(`{"action":"y","a":1,"b":90}`, false) // not binds tighter than and
	check(`{"action":"z","d":604800}`, true)    // 7d
	check(`{"action":"z","d":604801}`, false)
}

func BenchmarkDecide(b *testing.B) {
	p, err := Compile(calendar)
	if err != nil {
		b.Fatal(err)
	}
	input := in(`{"action":"events.create","user":"u1","agent":"scheduler-7","scopes":["events:create"],"resource":{"owner":"u1","duration":3600,"calendar":"team"}}`)
	b.ReportAllocs()
	for b.Loop() {
		if !p.Allowed(input) {
			b.Fatal("denied")
		}
	}
}

func TestToRegoShape(t *testing.T) {
	p, err := Compile(`allow a.*, b if x == "1" and (y > 2 or not "s" in scopes)
deny * if not (u == 1 or v == 2)`)
	if err != nil {
		t.Fatal(err)
	}
	got := p.ToRego()
	for _, want := range []string{
		"package katana", "default allow := false", "allow if {\n\tnot deny\n\tpermit\n}",
		"permit if {\n\tis_string(input.action)\n\tstartswith(input.action, \"a.\")\n\tinput[\"x\"] == \"1\"\n\tcond_2\n}",
		"permit if {\n\tinput.action == \"b\"\n\tinput[\"x\"] == \"1\"\n\tcond_2\n}",
		"cond_2 if {\n\tis_number(input[\"y\"])\n\tinput[\"y\"] > 2\n}",
		"cond_2 if {\n\tnot cond_1\n}",
		"cond_1 if {\n\tis_array(input[\"scopes\"])\n\t\"s\" in input[\"scopes\"]\n}",
		"deny if {\n\tnot cond_3\n}",
		"cond_3 if {\n\tinput[\"u\"] == 1\n}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing:\n%s\n\nin:\n%s", want, got)
		}
	}
}

func TestInputFromClaims(t *testing.T) {
	p, err := Compile(`allow events.create if resource.owner == user and agent == "scheduler-7" and "events:create" in scopes and audience == "calendar" and task == "t1"`)
	if err != nil {
		t.Fatal(err)
	}
	c := &agenttoken.Claims{Subject: "u1", Actor: agenttoken.Actor{Subject: "scheduler-7"}, Scope: "events:read events:create", Audience: "calendar", TaskID: "t1"}
	if !p.Allowed(Input(c, "events.create", map[string]any{"owner": "u1"})) {
		t.Fatal("denied")
	}
	if p.Allowed(Input(c, "events.create", nil)) {
		t.Fatal("allowed without a resource")
	}
}
