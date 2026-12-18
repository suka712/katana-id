package policy

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The syntax tree. Rule.Cond is nil when a rule has no condition.

type File struct{ Rules []*Rule }

type Rule struct {
	Allow   bool
	Actions []string
	Cond    Expr
	Line    int
}

type Expr interface{ expr() }

type (
	And struct{ L, R Expr }
	Or  struct{ L, R Expr }
	Not struct{ X Expr }
	Cmp struct {
		Op   string // == != < <= > >= in
		L, R Operand
	}
)

func (*And) expr() {}
func (*Or) expr()  {}
func (*Not) expr() {}
func (*Cmp) expr() {}

// An Operand is an attribute path or a constant: a string, a float64, a bool
// or a []any of those.
type Operand struct {
	Path []string
	Lit  any
}

func (o Operand) isPath() bool { return o.Path != nil }

// Error is a mistake in a policy file, with its place.
type Error struct {
	Line, Col int
	Msg       string
}

func (e *Error) Error() string { return fmt.Sprintf("policy:%d:%d: %s", e.Line, e.Col, e.Msg) }

// Parse reads a policy file.
func Parse(src string) (*File, error) {
	p := &parser{lx: lexer{src: src, line: 1, col: 1}}
	p.next()
	f := &File{}
	for p.tok.kind != tEOF {
		r, err := p.rule()
		if err != nil {
			return nil, err
		}
		f.Rules = append(f.Rules, r)
	}
	return f, nil
}

type tokKind int

const (
	tEOF tokKind = iota
	tName
	tString
	tNumber
	tOp
	tPunct // ( ) [ ] ,
	tErr
)

type token struct {
	kind      tokKind
	text      string
	num       float64
	line, col int
}

type lexer struct {
	src       string
	pos       int
	line, col int
}

func (l *lexer) peek() byte {
	if l.pos < len(l.src) {
		return l.src[l.pos]
	}
	return 0
}

func (l *lexer) advance() {
	if l.src[l.pos] == '\n' {
		l.line, l.col = l.line+1, 1
	} else {
		l.col++
	}
	l.pos++
}

func isNameStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '*'
}

func isNameChar(c byte) bool {
	return isNameStart(c) || c >= '0' && c <= '9' || c == '.' || c == ':' || c == '-'
}

func (l *lexer) token() token {
	for l.pos < len(l.src) {
		c := l.peek()
		if c == '#' {
			for l.pos < len(l.src) && l.peek() != '\n' {
				l.advance()
			}
		} else if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			l.advance()
		} else {
			break
		}
	}
	t := token{line: l.line, col: l.col}
	if l.pos >= len(l.src) {
		t.kind = tEOF
		return t
	}
	start := l.pos
	c := l.peek()
	switch {
	case isNameStart(c):
		for l.pos < len(l.src) && isNameChar(l.peek()) {
			l.advance()
		}
		t.kind, t.text = tName, l.src[start:l.pos]
	case c >= '0' && c <= '9':
		for l.pos < len(l.src) && (l.peek() >= '0' && l.peek() <= '9' || l.peek() == '.') {
			l.advance()
		}
		n, err := strconv.ParseFloat(l.src[start:l.pos], 64)
		if err != nil {
			return token{kind: tErr, text: "bad number " + l.src[start:l.pos], line: t.line, col: t.col}
		}
		if l.pos < len(l.src) && isNameStart(l.peek()) {
			unit := map[byte]float64{'s': 1, 'm': 60, 'h': 3600, 'd': 86400}[l.peek()]
			l.advance()
			if unit == 0 || l.pos < len(l.src) && isNameChar(l.peek()) {
				return token{kind: tErr, text: "a number ends in a duration unit, s, m, h or d, or in nothing", line: t.line, col: t.col}
			}
			n *= unit
		}
		t.kind, t.num, t.text = tNumber, n, l.src[start:l.pos]
	case c == '"':
		l.advance()
		var b strings.Builder
		for {
			if l.pos >= len(l.src) || l.peek() == '\n' {
				return token{kind: tErr, text: "a string is missing its closing quote", line: t.line, col: t.col}
			}
			c := l.peek()
			l.advance()
			if c == '"' {
				break
			}
			if c == '\\' {
				if l.pos >= len(l.src) {
					continue
				}
				e := l.peek()
				l.advance()
				switch e {
				case '"', '\\':
					b.WriteByte(e)
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				default:
					return token{kind: tErr, text: `a string escape is \", \\, \n or \t`, line: t.line, col: t.col}
				}
				continue
			}
			b.WriteByte(c)
		}
		if !utf8.ValidString(b.String()) {
			return token{kind: tErr, text: "a string is not valid UTF-8", line: t.line, col: t.col}
		}
		t.kind, t.text = tString, b.String()
	default:
		for _, op := range []string{"==", "!=", "<=", ">=", "<", ">"} {
			if strings.HasPrefix(l.src[l.pos:], op) {
				for range op {
					l.advance()
				}
				t.kind, t.text = tOp, op
				return t
			}
		}
		if strings.IndexByte("()[],", c) >= 0 {
			l.advance()
			t.kind, t.text = tPunct, string(c)
			return t
		}
		return token{kind: tErr, text: fmt.Sprintf("unexpected %q", c), line: t.line, col: t.col}
	}
	return t
}

var keywords = map[string]bool{"allow": true, "deny": true, "if": true, "and": true, "or": true, "not": true, "in": true, "true": true, "false": true}

type parser struct {
	lx  lexer
	tok token
}

func (p *parser) next() { p.tok = p.lx.token() }

func (p *parser) fail(t token, format string, args ...any) error {
	if t.kind == tErr {
		return &Error{t.line, t.col, t.text}
	}
	return &Error{t.line, t.col, fmt.Sprintf(format, args...)}
}

func (p *parser) is(kind tokKind, text string) bool { return p.tok.kind == kind && p.tok.text == text }

func (p *parser) rule() (*Rule, error) {
	if !p.is(tName, "allow") && !p.is(tName, "deny") {
		return nil, p.fail(p.tok, "a rule starts with allow or deny")
	}
	r := &Rule{Allow: p.tok.text == "allow", Line: p.tok.line}
	p.next()
	for {
		if p.tok.kind != tName || keywords[p.tok.text] || !validAction(p.tok.text) {
			return nil, p.fail(p.tok, "expected an action, such as events.create, events.* or *")
		}
		r.Actions = append(r.Actions, p.tok.text)
		p.next()
		if !p.is(tPunct, ",") {
			break
		}
		p.next()
	}
	if p.is(tName, "if") {
		p.next()
		cond, err := p.or()
		if err != nil {
			return nil, err
		}
		r.Cond = cond
	}
	if p.tok.kind != tEOF && !p.is(tName, "allow") && !p.is(tName, "deny") {
		return nil, p.fail(p.tok, "expected and, or, or the next rule")
	}
	return r, nil
}

func (p *parser) or() (Expr, error) {
	l, err := p.and()
	for err == nil && p.is(tName, "or") {
		p.next()
		var r Expr
		if r, err = p.and(); err == nil {
			l = &Or{l, r}
		}
	}
	return l, err
}

func (p *parser) and() (Expr, error) {
	l, err := p.not()
	for err == nil && p.is(tName, "and") {
		p.next()
		var r Expr
		if r, err = p.not(); err == nil {
			l = &And{l, r}
		}
	}
	return l, err
}

func (p *parser) not() (Expr, error) {
	if p.is(tName, "not") {
		p.next()
		x, err := p.not()
		if err != nil {
			return nil, err
		}
		return &Not{x}, nil
	}
	if p.is(tPunct, "(") {
		p.next()
		x, err := p.or()
		if err != nil {
			return nil, err
		}
		if !p.is(tPunct, ")") {
			return nil, p.fail(p.tok, "expected )")
		}
		p.next()
		return x, nil
	}
	return p.cmp()
}

func (p *parser) cmp() (Expr, error) {
	start := p.tok
	l, err := p.operand()
	if err != nil {
		return nil, err
	}
	var op string
	switch {
	case p.tok.kind == tOp:
		op = p.tok.text
	case p.is(tName, "in"):
		op = "in"
	default:
		return nil, p.fail(p.tok, "expected a comparison: == != < <= > >= or in")
	}
	opTok := p.tok
	p.next()
	r, err := p.operand()
	if err != nil {
		return nil, err
	}
	if !l.isPath() && !r.isPath() {
		return nil, p.fail(start, "this compares two constants; one side must be an attribute")
	}
	switch op {
	case "<", "<=", ">", ">=":
		for _, o := range []Operand{l, r} {
			if _, ok := o.Lit.(float64); !o.isPath() && !ok {
				return nil, p.fail(opTok, "%s compares numbers", op)
			}
		}
	case "in":
		if _, ok := r.Lit.([]any); !r.isPath() && !ok {
			return nil, p.fail(opTok, "in needs a list on its right")
		}
		if _, ok := l.Lit.([]any); ok {
			return nil, p.fail(start, "a list can't be in a list here")
		}
	}
	return &Cmp{op, l, r}, nil
}

func (p *parser) operand() (Operand, error) {
	t := p.tok
	switch {
	case t.kind == tString:
		p.next()
		return Operand{Lit: t.text}, nil
	case t.kind == tNumber:
		p.next()
		return Operand{Lit: t.num}, nil
	case t.kind == tName && (t.text == "true" || t.text == "false"):
		p.next()
		return Operand{Lit: t.text == "true"}, nil
	case t.kind == tName && !keywords[t.text]:
		path := strings.Split(t.text, ".")
		for _, seg := range path {
			if !validIdent(seg) {
				return Operand{}, p.fail(t, "%q is not an attribute: use names like resource.owner", t.text)
			}
		}
		p.next()
		return Operand{Path: path}, nil
	case p.is(tPunct, "["):
		p.next()
		list := []any{}
		for !p.is(tPunct, "]") {
			o, err := p.operand()
			if err != nil {
				return Operand{}, err
			}
			if o.isPath() {
				return Operand{}, p.fail(t, "a list holds constants only")
			}
			if _, ok := o.Lit.([]any); ok {
				return Operand{}, p.fail(t, "a list can't hold a list")
			}
			list = append(list, o.Lit)
			if !p.is(tPunct, ",") {
				break
			}
			p.next()
		}
		if !p.is(tPunct, "]") {
			return Operand{}, p.fail(p.tok, "expected , or ]")
		}
		p.next()
		return Operand{Lit: list}, nil
	}
	return Operand{}, p.fail(t, "expected an attribute or a constant")
}

func validIdent(s string) bool {
	if s == "" || !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z' || s[0] == '_') {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// validAction: a name, a name ending in .* or :*, or *.
func validAction(s string) bool {
	if s == "*" {
		return true
	}
	if i := strings.IndexByte(s, '*'); i >= 0 {
		if i != len(s)-1 || i < 2 || s[i-1] != '.' && s[i-1] != ':' {
			return false
		}
		s = s[:i-1]
	}
	if s == "" || strings.ContainsAny(s, "*") {
		return false
	}
	return !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..")
}
