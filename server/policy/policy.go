package policy

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Policy is a compiled policy. It is safe for concurrent use.
type Policy struct {
	file  *File
	exact map[string]*bucket // rules naming the action exactly
	wild  []prefixed         // rules for events.*, files:* and *, in file order
}

type bucket struct{ deny, allow []*rule }

type prefixed struct {
	prefix string // "" matches every action
	r      *rule
}

type rule struct {
	allow bool
	id    string // "line N"
	cond  func(map[string]any) bool
}

func (r *rule) holds(in map[string]any) bool { return r.cond == nil || r.cond(in) }

// Decision is the answer, and the rule that gave it: empty when nothing
// allowed the action, so it was denied by default.
type Decision struct {
	Allow bool
	Rule  string
}

// Compile parses and compiles a policy file.
func Compile(src string) (*Policy, error) {
	f, err := Parse(src)
	if err != nil {
		return nil, err
	}
	p := &Policy{file: f, exact: map[string]*bucket{}}
	for _, r := range f.Rules {
		cr := &rule{allow: r.Allow, id: "line " + strconv.Itoa(r.Line)}
		if r.Cond != nil {
			cr.cond = compile(r.Cond)
		}
		for _, a := range r.Actions {
			if strings.HasSuffix(a, "*") {
				p.wild = append(p.wild, prefixed{strings.TrimSuffix(a, "*"), cr})
				continue
			}
			b := p.exact[a]
			if b == nil {
				b = &bucket{}
				p.exact[a] = b
			}
			if r.Allow {
				b.allow = append(b.allow, cr)
			} else {
				b.deny = append(b.deny, cr)
			}
		}
	}
	return p, nil
}

// Decide answers for one input. The action is in["action"].
func (p *Policy) Decide(in map[string]any) Decision {
	action, _ := in["action"].(string)
	b := p.exact[action]
	if b != nil {
		for _, r := range b.deny {
			if r.holds(in) {
				return Decision{false, r.id}
			}
		}
	}
	for _, w := range p.wild {
		if !w.r.allow && strings.HasPrefix(action, w.prefix) && w.r.holds(in) {
			return Decision{false, w.r.id}
		}
	}
	if b != nil {
		for _, r := range b.allow {
			if r.holds(in) {
				return Decision{true, r.id}
			}
		}
	}
	for _, w := range p.wild {
		if w.r.allow && strings.HasPrefix(action, w.prefix) && w.r.holds(in) {
			return Decision{true, w.r.id}
		}
	}
	return Decision{}
}

// Allowed is Decide(in).Allow.
func (p *Policy) Allowed(in map[string]any) bool { return p.Decide(in).Allow }

func compile(e Expr) func(map[string]any) bool {
	switch e := e.(type) {
	case *And:
		l, r := compile(e.L), compile(e.R)
		return func(in map[string]any) bool { return l(in) && r(in) }
	case *Or:
		l, r := compile(e.L), compile(e.R)
		return func(in map[string]any) bool { return l(in) || r(in) }
	case *Not:
		x := compile(e.X)
		return func(in map[string]any) bool { return !x(in) }
	case *Cmp:
		return compileCmp(e)
	}
	panic("policy: unknown expression")
}

func compileCmp(c *Cmp) func(map[string]any) bool {
	l, r := c.L, c.R
	if !l.isPath() { // keep the attribute on the left: x op k
		l, r = r, l
		c = &Cmp{Op: flip[c.Op], L: l, R: r}
	}
	path := l.Path
	// Fast paths for an attribute against a constant: the usual shape.
	if !r.isPath() {
		switch k := r.Lit.(type) {
		case string:
			switch c.Op {
			case "==":
				return func(in map[string]any) bool { s, ok := lookup(in, path).(string); return ok && s == k }
			case "!=":
				return func(in map[string]any) bool { v, ok := get(in, path); return ok && !equal(v, k) }
			}
		case float64:
			switch c.Op {
			case "<":
				return func(in map[string]any) bool { n, ok := num(lookup(in, path)); return ok && n < k }
			case "<=":
				return func(in map[string]any) bool { n, ok := num(lookup(in, path)); return ok && n <= k }
			case ">":
				return func(in map[string]any) bool { n, ok := num(lookup(in, path)); return ok && n > k }
			case ">=":
				return func(in map[string]any) bool { n, ok := num(lookup(in, path)); return ok && n >= k }
			}
		case []any:
			if set, ok := stringSet(k); ok && c.Op == "in" {
				return func(in map[string]any) bool { s, ok := lookup(in, path).(string); _, hit := set[s]; return ok && hit }
			}
		}
	}
	// Everything else: both sides fetched, then compared.
	op := c.Op
	return func(in map[string]any) bool {
		a, ok := get(in, path)
		if !ok {
			return false
		}
		b, ok := r.Lit, true
		if r.isPath() {
			if b, ok = get(in, r.Path); !ok {
				return false
			}
		}
		switch op {
		case "==":
			return equal(a, b)
		case "!=":
			return !equal(a, b)
		case "in":
			return member(a, b)
		case "in~": // b in a: the attribute is the list (a flipped "in")
			return member(b, a)
		}
		x, ok1 := num(a)
		y, ok2 := num(b)
		if !ok1 || !ok2 {
			return false
		}
		switch op {
		case "<":
			return x < y
		case "<=":
			return x <= y
		case ">":
			return x > y
		default:
			return x >= y
		}
	}
}

// flip turns "k op x" into "x op' k".
var flip = map[string]string{"==": "==", "!=": "!=", "<": ">", "<=": ">=", ">": "<", ">=": "<=", "in": "in~"}

// lookup returns the attribute at path, or nil (also for an explicit null:
// callers that care tell the two apart with get).
func lookup(in map[string]any, path []string) any {
	v, _ := get(in, path)
	return v
}

func get(in map[string]any, path []string) (any, bool) {
	var cur any = in
	for _, seg := range path {
		switch m := cur.(type) {
		case map[string]any:
			v, ok := m[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case map[string]string:
			v, ok := m[seg]
			if !ok {
				return nil, false
			}
			cur = v
		default:
			return nil, false
		}
	}
	return cur, true
}

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	case float32:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func equal(a, b any) bool {
	if x, ok := num(a); ok {
		y, ok := num(b)
		return ok && x == y
	}
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	case []any, []string:
		n, ok := length(b)
		if !ok || n != lengthOf(a) {
			return false
		}
		for i := range n {
			if !equal(index(a, i), index(b, i)) {
				return false
			}
		}
		return true
	case map[string]any, map[string]string:
		n, ok := mapLen(b)
		if !ok || n != mapLenOf(a) {
			return false
		}
		for _, k := range mapKeys(a) {
			av, _ := mapGet(a, k)
			bv, ok := mapGet(b, k)
			if !ok || !equal(av, bv) {
				return false
			}
		}
		return true
	}
	return false
}

func member(x, list any) bool {
	switch l := list.(type) {
	case []any:
		for _, e := range l {
			if equal(x, e) {
				return true
			}
		}
	case []string:
		s, ok := x.(string)
		for _, e := range l {
			if ok && e == s {
				return true
			}
		}
	}
	return false
}

func length(v any) (int, bool) {
	switch l := v.(type) {
	case []any:
		return len(l), true
	case []string:
		return len(l), true
	}
	return 0, false
}

func lengthOf(v any) int { n, _ := length(v); return n }

func index(v any, i int) any {
	if l, ok := v.([]any); ok {
		return l[i]
	}
	return v.([]string)[i]
}

func mapKeys(v any) []string {
	var keys []string
	switch m := v.(type) {
	case map[string]any:
		for k := range m {
			keys = append(keys, k)
		}
	case map[string]string:
		for k := range m {
			keys = append(keys, k)
		}
	}
	return keys
}

func mapLen(v any) (int, bool) {
	switch m := v.(type) {
	case map[string]any:
		return len(m), true
	case map[string]string:
		return len(m), true
	}
	return 0, false
}

func mapLenOf(v any) int { n, _ := mapLen(v); return n }

func mapGet(m any, k string) (any, bool) {
	switch m := m.(type) {
	case map[string]any:
		v, ok := m[k]
		return v, ok
	case map[string]string:
		v, ok := m[k]
		return v, ok
	}
	return nil, false
}

func stringSet(list []any) (map[string]struct{}, bool) {
	set := make(map[string]struct{}, len(list))
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		set[s] = struct{}{}
	}
	return set, true
}
