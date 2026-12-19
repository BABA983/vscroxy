package condition

import (
	"encoding/json"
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
	rewriteErr     *Error
}

// UsesField reports dependencies by Field.Path, including inside NOT and OR.
func (e *Expr) UsesField(path string) bool { return slices.Contains(e.fields, path) }

func (e *Expr) NeedsResponse() bool { return e.response }
func (e *Expr) NeedsBody() bool     { return e.body }

// ValidateRewrite rejects capture-only dependencies even in unreachable branches.
func (e *Expr) ValidateRewrite() error {
	if e.rewriteErr != nil {
		return e.rewriteErr
	}
	return nil
}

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
		return nil, &Error{Message: "missing condition"}
	}
	for i, s := range lines {
		p := parser{scanner: NewScanner(s), expr: e}
		p.scanner.line = i + 1
		p.advance()
		n, err := p.parse(0, 0)
		if err == nil && p.token.Kind != TokenEOF {
			err = p.problem("expected AND or OR")
		}
		if err != nil {
			return nil, err
		}
		e.clauses = append(e.clauses, n)
	}
	return e, nil
}

type parser struct {
	scanner *Scanner
	token   Token
	err     error
	expr    *Expr
}

func (p *parser) advance() {
	p.token, p.err = p.scanner.Next()
}

func (p *parser) problem(message string) error {
	return &Error{Line: p.scanner.line, Span: p.token.Span, Message: message}
}

func (p *parser) take(word string) bool {
	if !strings.EqualFold(p.token.Text, word) {
		return false
	}
	p.advance()
	return true
}
func (p *parser) parse(prec, depth int) (*node, error) {
	if depth > 64 {
		return nil, p.problem("condition nested too deeply")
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
			err = p.problem("missing )")
		}
		return n, err
	}
	if p.token.Kind != TokenField {
		return nil, p.problem("expected field and comparison")
	}
	path := p.token.Text
	f, ok := Lookup(path)
	if !ok {
		return nil, p.problem("unknown field")
	}
	n := &node{path: path, field: f}
	if f.Phase == PhaseCapture && p.expr.rewriteErr == nil {
		p.expr.rewriteErr = &Error{Line: p.scanner.line, Span: p.token.Span, Message: f.Path + " is only available after capture and cannot be used in rewrites"}
	}
	p.expr.fields = append(p.expr.fields, f.Path)
	p.expr.response = p.expr.response || f.Response
	p.expr.body = p.expr.body || f.Body
	if strings.HasSuffix(f.Path, ".header.") {
		key := path[len(f.Path):]
		if !httpguts.ValidHeaderFieldName(key) {
			return nil, p.problem("invalid header name")
		}
		n.path = f.Path + textproto.CanonicalMIMEHeaderKey(key)
	}
	if strings.HasSuffix(f.Path, ".json.") {
		var err error
		n.keys, err = JSONPath(strings.TrimPrefix(path[len(f.Path)-1:], "."))
		if err != nil {
			return nil, p.problem(err.Error())
		}
	}
	p.advance()
	if p.token.Kind != TokenOperator {
		return nil, p.problem("expected comparison and value")
	}
	n.op = p.token.Text
	const numericError = "expected numeric comparison, e.g. response.status >= 400"
	if !slices.Contains(f.Operators, n.op) {
		if f.Numeric {
			return nil, p.problem(numericError)
		}
		return nil, p.problem("expected : or =")
	}
	p.advance()
	if p.err != nil {
		return nil, p.err
	}
	if p.token.Kind != TokenValue {
		return nil, p.problem("expected comparison and value")
	}
	quoted := p.token.Quoted
	n.value = p.token.Text
	if f.Numeric {
		num, err := strconv.ParseInt(n.value, 10, 64)
		if err != nil || num < 0 || quoted {
			return nil, p.problem(numericError)
		}
		n.number = num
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
				return nil, p.problem("invalid JSON value")
			}
		}
	}
	p.advance()
	return n, nil
}
