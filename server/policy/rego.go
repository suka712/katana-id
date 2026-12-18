package policy

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ToRego writes the policy as a Rego module with the same decisions:
// package katana, with data.katana.allow the answer. It exists so OPA can be
// measured on exactly the same rules, and to check one engine against the
// other.
func (p *Policy) ToRego() string {
	w := &regoWriter{}
	var rules []string
	for _, r := range p.file.Rules {
		var body []string
		if r.Cond != nil {
			body = w.conj(r.Cond)
		}
		head := "permit"
		if !r.Allow {
			head = "deny"
		}
		for _, a := range r.Actions {
			var match []string
			switch {
			case a == "*":
			case strings.HasSuffix(a, "*"):
				match = []string{"is_string(input.action)", "startswith(input.action, " + quote(strings.TrimSuffix(a, "*")) + ")"}
			default:
				match = []string{"input.action == " + quote(a)}
			}
			rules = append(rules, fmt.Sprintf("# line %d\n%s", r.Line, regoRule(head, append(match, body...))))
		}
	}
	var b strings.Builder
	b.WriteString("# Written by policy.ToRego. Decision: data.katana.allow.\npackage katana\n\nimport rego.v1\n\n")
	b.WriteString("default allow := false\n\ndefault permit := false\n\ndefault deny := false\n\n")
	b.WriteString("allow if {\n\tnot deny\n\tpermit\n}\n")
	for _, r := range rules {
		b.WriteString("\n" + r)
	}
	for _, h := range w.helpers {
		b.WriteString("\n" + h)
	}
	return b.String()
}

type regoWriter struct {
	helpers []string
	n       int
}

func regoRule(head string, body []string) string {
	if len(body) == 0 {
		body = []string{"true"}
	}
	return head + " if {\n\t" + strings.Join(body, "\n\t") + "\n}\n"
}

// helper defines a rule that holds when any of bodies does, and returns its name.
func (w *regoWriter) helper(bodies [][]string) string {
	w.n++
	name := "cond_" + strconv.Itoa(w.n)
	for _, b := range bodies {
		w.helpers = append(w.helpers, regoRule(name, b))
	}
	return name
}

// conj turns e into expressions that must all hold.
func (w *regoWriter) conj(e Expr) []string {
	switch e := e.(type) {
	case *And:
		return append(w.conj(e.L), w.conj(e.R)...)
	case *Or:
		var bodies [][]string
		for _, d := range disjuncts(e) {
			bodies = append(bodies, w.conj(d))
		}
		return []string{w.helper(bodies)}
	case *Not:
		// Always negate a rule, never an expression: OPA moves a call's
		// arguments out of a not before negating, so when an attribute is
		// missing "not x in [...]" and "not x < 5" are false, where this
		// language says true. "not cond_1" negates as expected.
		inner := w.conj(e.X)
		if len(inner) == 1 && strings.HasPrefix(inner[0], "cond_") {
			return []string{"not " + inner[0]}
		}
		return []string{"not " + w.helper([][]string{inner})}
	case *Cmp:
		return leaf(e)
	}
	panic("policy: unknown expression")
}

func disjuncts(e Expr) []Expr {
	if o, ok := e.(*Or); ok {
		return append(disjuncts(o.L), disjuncts(o.R)...)
	}
	return []Expr{e}
}

func leaf(c *Cmp) []string {
	l, r := operand(c.L), operand(c.R)
	switch c.Op {
	case "==", "!=":
		return []string{l + " " + c.Op + " " + r}
	case "in":
		if c.R.isPath() {
			return []string{"is_array(" + r + ")", l + " in " + r}
		}
		return []string{l + " in " + r}
	}
	var out []string // < <= > >=: numbers only, as in Decide
	for _, o := range []Operand{c.L, c.R} {
		if o.isPath() {
			out = append(out, "is_number("+operand(o)+")")
		}
	}
	return append(out, l+" "+c.Op+" "+r)
}

func operand(o Operand) string {
	if o.isPath() {
		var b strings.Builder
		b.WriteString("input")
		for _, seg := range o.Path {
			b.WriteString("[" + quote(seg) + "]")
		}
		return b.String()
	}
	return literal(o.Lit)
}

func literal(v any) string {
	switch v := v.(type) {
	case string:
		return quote(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case []any:
		items := make([]string, len(v))
		for i, e := range v {
			items[i] = literal(e)
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	panic(fmt.Sprintf("policy: no Rego for %T", v))
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
