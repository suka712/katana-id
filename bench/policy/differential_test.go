package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/policy"
)

// agree checks that Katana and OPA decide every input the same way.
func agree(t *testing.T, src string, inputs []map[string]any) {
	t.Helper()
	ctx := context.Background()
	p, err := policy.Compile(src)
	if err != nil {
		t.Fatalf("compile: %v\n%s", err, src)
	}
	o, err := newOPA(ctx, p)
	if err != nil {
		t.Fatalf("%v\n%s", err, p.ToRego())
	}
	bad := 0
	for _, in := range inputs {
		want, err := o.allowed(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Decide(in); got.Allow != want {
			if bad++; bad <= 3 {
				js, _ := json.Marshal(in)
				t.Errorf("katana %v (%s), OPA %v\ninput: %s\npolicy:\n%s\nrego:\n%s", got.Allow, got.Rule, want, js, src, p.ToRego())
			}
		}
	}
	if bad > 0 {
		t.Fatalf("%d of %d inputs decided differently", bad, len(inputs))
	}
}

func TestRulesFileAgreesWithOPA(t *testing.T) {
	in := inputs(20000, 7)
	agree(t, rulesFile, in)
	p, _ := policy.Compile(rulesFile)
	allowed := 0
	for _, x := range in {
		if p.Allowed(x) {
			allowed++
		}
	}
	// Both answers well represented, or agreement means little.
	if share := float64(allowed) / float64(len(in)); share < 0.2 || share > 0.8 {
		t.Fatalf("only %.0f%% allowed: the inputs don't exercise the rules", share*100)
	}
}

// Random policies over a small vocabulary, against random inputs that mix
// types, nulls and missing attributes: where two engines would differ.
var randomPolicies = flag.Int("policies", 400, "random policies to check")

func TestRandomPoliciesAgreeWithOPA(t *testing.T) {
	r := rand.New(rand.NewPCG(42, 42))
	for i := range *randomPolicies {
		src := randomPolicy(r)
		ins := make([]map[string]any, 200)
		for j := range ins {
			ins[j] = randomInput(r)
		}
		t.Run(fmt.Sprint(i), func(t *testing.T) { agree(t, src, ins) })
	}
}

var (
	paths   = []string{"a", "b", "c", "r.x", "r.y", "l"}
	strs    = []string{`"s1"`, `"s2"`, `""`}
	nums    = []string{"0", "1", "2.5", "100", "90s"}
	lists   = []string{`["s1", 1, true]`, `["s2"]`, `[]`, `[1, 2.5]`}
	actions = []string{"x", "y", "x.*", "*", "x.a", "y:*"}
)

func randomPolicy(r *rand.Rand) string {
	pick := func(xs []string) string { return xs[r.IntN(len(xs))] }
	var b strings.Builder
	for range 1 + r.IntN(5) {
		b.WriteString(pick([]string{"allow", "deny"}) + " " + pick(actions))
		if r.IntN(3) == 0 {
			b.WriteString(", " + pick(actions))
		}
		if r.IntN(6) > 0 {
			b.WriteString(" if " + randomExpr(r, 3))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func randomExpr(r *rand.Rand, depth int) string {
	pick := func(xs []string) string { return xs[r.IntN(len(xs))] }
	if depth > 0 {
		switch r.IntN(5) {
		case 0:
			return "(" + randomExpr(r, depth-1) + " and " + randomExpr(r, depth-1) + ")"
		case 1:
			return "(" + randomExpr(r, depth-1) + " or " + randomExpr(r, depth-1) + ")"
		case 2:
			return "not " + randomExpr(r, depth-1)
		}
	}
	path := pick(paths)
	switch r.IntN(4) {
	case 0: // == or != against anything
		other := pick(append(append(append([]string{pick(paths)}, strs...), nums...), "true", "false", pick(lists)))
		if r.IntN(2) == 0 {
			return other + " " + pick([]string{"==", "!="}) + " " + path
		}
		return path + " " + pick([]string{"==", "!="}) + " " + other
	case 1: // ordering
		other := pick(append([]string{pick(paths)}, nums...))
		if r.IntN(2) == 0 {
			return other + " " + pick([]string{"<", "<=", ">", ">="}) + " " + path
		}
		return path + " " + pick([]string{"<", "<=", ">", ">="}) + " " + other
	case 2: // something in a constant list
		return path + " in " + pick(lists)
	default: // something in an attribute
		left := pick(append(append([]string{pick(paths)}, strs...), nums...))
		return left + " in " + path
	}
}

func randomValue(r *rand.Rand, depth int) any {
	switch r.IntN(9) {
	case 0:
		return nil
	case 1:
		return []string{"s1", "s2", ""}[r.IntN(3)]
	case 2:
		return []float64{0, 1, 2.5, 100, 90}[r.IntN(5)]
	case 3:
		return r.IntN(2) == 0
	case 4:
		return []any{"s1", 1.0, true}
	case 5:
		return []any{"s2"}
	case 6:
		return []any{}
	case 7:
		if depth > 0 {
			return map[string]any{"x": randomValue(r, depth-1), "y": randomValue(r, depth-1)}
		}
		return "s1"
	default:
		return []any{1.0, 2.5}
	}
}

func randomInput(r *rand.Rand) map[string]any {
	in := map[string]any{}
	switch r.IntN(8) {
	case 0: // no action
	case 1:
		in["action"] = 5.0
	default:
		in["action"] = []string{"x", "y", "x.a", "x.b", "y:z", "z"}[r.IntN(6)]
	}
	for _, k := range []string{"a", "b", "c", "l"} {
		if r.IntN(5) > 0 {
			in[k] = randomValue(r, 1)
		}
	}
	switch r.IntN(4) {
	case 0: // no r
	case 1:
		in["r"] = "not a map"
	default:
		m := map[string]any{}
		for _, k := range []string{"x", "y"} {
			if r.IntN(5) > 0 {
				m[k] = randomValue(r, 1)
			}
		}
		in["r"] = m
	}
	return in
}
