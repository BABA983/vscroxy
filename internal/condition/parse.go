package condition

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/textproto"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"
)

type Expr struct {
	clauses        []*node
	fields         []string
	response, body bool
}

// UsesField reports dependencies by Field.Path, including inside NOT and OR.
func (e *Expr) UsesField(path string) bool { return slices.Contains(e.fields, path) }

func (e *Expr) NeedsResponse() bool { return e.response }
func (e *Expr) NeedsBody() bool     { return e.body }

type node struct {
	op, path, value string
	field           Field
	keys            []any
	literal         any
	number          int64
	left, right     *node
}

// Parse ANDs independently parsed lines, so OR cannot escape a YAML list item.
func Parse(lines ...string) (*Expr, error) {
	e := new(Expr)
	if len(lines) == 0 {
		return nil, errors.New("missing condition")
	}
	for i, s := range lines {
		p := parser{rest: s, expr: e}
		n, err := p.parse(0, 0)
		if err == nil && strings.TrimSpace(p.rest) != "" {
			err = errors.New("expected AND or OR")
		}
		if err != nil {
			return nil, fmt.Errorf("condition %d: %w", i+1, err)
		}
		e.clauses = append(e.clauses, n)
	}
	return e, nil
}

type parser struct {
	rest string
	expr *Expr
}

func (p *parser) take(word string) bool {
	s := strings.TrimSpace(p.rest)
	n := len(word)
	if len(s) < n || !strings.EqualFold(s[:n], word) {
		return false
	}
	if n > 1 && len(s) > n && !strings.ContainsRune(" \t\r\n()", rune(s[n])) {
		return false
	}
	p.rest = s[n:]
	return true
}
func (p *parser) parse(prec, depth int) (*node, error) {
	if depth > 64 {
		return nil, errors.New("condition nested too deeply")
	}
	if prec < 2 {
		op := []string{"OR", "AND"}[prec]
		n, err := p.parse(prec+1, depth)
		for err == nil && p.take(op) {
			var r *node
			r, err = p.parse(prec+1, depth)
			n = &node{op: op, left: n, right: r}
		}
		return n, err
	}
	if p.take("NOT") {
		n, err := p.parse(2, depth+1)
		return &node{op: "NOT", left: n}, err
	}
	if p.take("(") {
		n, err := p.parse(0, depth+1)
		if err == nil && !p.take(")") {
			err = errors.New("missing )")
		}
		return n, err
	}
	s := strings.TrimSpace(p.rest)
	i := strings.IndexAny(s, " \t\r\n:=<>()")
	if i <= 0 {
		return nil, errors.New("expected field and comparison")
	}
	path := s[:i]
	f, ok := Lookup(path)
	if !ok {
		return nil, errors.New("unknown field")
	}
	n := &node{path: path, field: f}
	p.expr.fields = append(p.expr.fields, f.Path)
	p.expr.response = p.expr.response || f.Response
	p.expr.body = p.expr.body || f.Body
	if strings.HasSuffix(f.Path, ".header.") {
		key := path[len(f.Path):]
		if !httpguts.ValidHeaderFieldName(key) {
			return nil, errors.New("invalid header name")
		}
		n.path = f.Path + textproto.CanonicalMIMEHeaderKey(key)
	}
	if strings.HasSuffix(f.Path, ".json.") {
		var err error
		n.keys, err = JSONPath(strings.TrimPrefix(path[len(f.Path)-1:], "."))
		if err != nil {
			return nil, err
		}
	}
	s = strings.TrimSpace(s[i:])
	for _, op := range []string{">=", "<=", "=", ":", ">", "<"} {
		if strings.HasPrefix(s, op) {
			n.op = op
			s = strings.TrimSpace(s[len(op):])
			break
		}
	}
	if n.op == "" || s == "" || strings.ContainsRune("=:<>()", rune(s[0])) {
		return nil, errors.New("expected comparison and value")
	}
	quoted := s[0] == '"'
	if quoted {
		dec := json.NewDecoder(strings.NewReader(s))
		if err := dec.Decode(&n.value); err != nil {
			return nil, errors.New("invalid quoted value")
		}
		p.rest = s[dec.InputOffset():]
	} else {
		end := strings.IndexAny(s, " \t\r\n()")
		if end < 0 {
			end = len(s)
		}
		n.value = s[:end]
		p.rest = s[end:]
		if strings.ContainsRune(n.value, '"') {
			return nil, errors.New("invalid quote")
		}
	}
	if f.Numeric {
		num, err := strconv.ParseInt(n.value, 10, 64)
		if err != nil || num < 0 || n.op == ":" || quoted {
			return nil, errors.New("expected numeric comparison, e.g. response.status >= 400")
		}
		n.number = num
	} else if n.op != ":" && n.op != "=" {
		return nil, errors.New("expected : or =")
	}
	if n.op == ":" {
		n.value = strings.ToLower(n.value)
	}
	if len(n.keys) > 0 {
		n.literal = n.value
		if !quoted && json.Valid([]byte(n.value)) {
			d := json.NewDecoder(strings.NewReader(n.value))
			d.UseNumber()
			if err := d.Decode(&n.literal); err != nil {
				return nil, err
			}
		}
	}
	return n, nil
}
