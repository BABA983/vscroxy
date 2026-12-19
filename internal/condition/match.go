package condition

import (
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Exchange holds the values available at the current evaluation phase.
// Path excludes the query. RawQuery excludes '?'. Sizes are bytes, duration ms.
type Exchange struct {
	Host, Method, Path, URL, Scheme, RawQuery   string
	RequestHeader, ResponseHeader               http.Header
	RequestBody, ResponseBody                   string
	Status, RequestSize, ResponseSize, Duration int
	ClientApp, ClientIP, ServerIP, Note, Color  string
	Operations                                  []string
	// Optional for disk-backed captures. A non-empty contains argument asks
	// for a streaming substring search; otherwise return the full text.
	ReadBody func(response bool, contains string) (text string, found bool, err error)
}

func (e *Expr) Match(x Exchange) (bool, error) {
	for _, n := range e.clauses {
		ok, err := n.match(&x)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (n *node) match(x *Exchange) (bool, error) {
	switch n.op {
	case "NOT":
		ok, err := n.left.match(x)
		return !ok && err == nil, err
	case "OR", "AND":
		ok, err := n.left.match(x)
		if err == nil && ok == (n.op == "OR") {
			return ok, nil
		}
		right, other := n.right.match(x)
		if other == nil && right == (n.op == "OR") {
			return right, nil
		}
		if err != nil {
			return false, err
		}
		return right, other
	}
	if n.field.Body {
		if n.path != "body" {
			return n.body(x, n.field.Response)
		}
		ok, err := n.body(x, false)
		if ok {
			return true, nil
		}
		ok, other := n.body(x, true)
		if ok {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return false, other
	}
	var value string
	switch n.field.Path {
	case "request.host":
		value = x.Host
		if host, _, err := net.SplitHostPort(value); err == nil {
			value = host
		}
		if n.op == "=" {
			if strings.HasPrefix(n.value, "*.") {
				return len(value) > len(n.value)-1 && strings.HasSuffix(strings.ToLower(value), strings.ToLower(n.value[1:])), nil
			}
			return strings.EqualFold(value, n.value), nil
		}
	case "request.method":
		value = x.Method
	case "request.scheme":
		value = x.Scheme
	case "request.path":
		value = x.Path
	case "request.url":
		value = x.URL
	case "request.query":
		value = x.RawQuery
	case "request.query.":
		q, _ := url.ParseQuery(x.RawQuery)
		return slices.ContainsFunc(q[n.path[len(n.field.Path):]], n.text), nil
	case "request.header.", "response.header.":
		h := x.RequestHeader
		if n.field.Response {
			h = x.ResponseHeader
		}
		key := n.path[len(n.field.Path):]
		for name, values := range h {
			if strings.EqualFold(name, key) && slices.ContainsFunc(values, n.text) {
				return true, nil
			}
		}
		return false, nil
	case "response.status":
		return x.Status != 0 && n.compare(x.Status), nil
	case "request.size":
		return n.compare(x.RequestSize), nil
	case "response.size":
		return n.compare(x.ResponseSize), nil
	case "duration":
		return n.compare(x.Duration), nil
	case "client.app":
		value = x.ClientApp
	case "client.ip":
		value = x.ClientIP
	case "server.ip":
		value = x.ServerIP
	case "graphql.operation":
		return slices.ContainsFunc(x.Operations, n.text), nil
	case "note":
		value = x.Note
	case "color":
		value = x.Color
	default:
		panic("unhandled condition field")
	}
	return n.text(value), nil
}

func (n *node) text(value string) bool {
	if n.op == ":" {
		return strings.Contains(strings.ToLower(value), n.value)
	}
	return value == n.value
}
func (n *node) compare(value int) bool {
	v := int64(value)
	switch n.op {
	case ">":
		return v > n.number
	case "<":
		return v < n.number
	case ">=":
		return v >= n.number
	case "<=":
		return v <= n.number
	default:
		return v == n.number
	}
}
func (n *node) body(x *Exchange, response bool) (bool, error) {
	text := x.RequestBody
	if response {
		text = x.ResponseBody
	}
	if x.ReadBody != nil {
		if n.keys == nil && n.op == ":" && n.value != "" {
			_, ok, err := x.ReadBody(response, n.value)
			return ok, err
		}
		raw, _, err := x.ReadBody(response, "")
		if err != nil {
			return false, err
		}
		text = raw
	}
	if n.keys == nil {
		return n.text(text), nil
	}
	var v any
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	if d.Decode(&v) != nil || strings.TrimSpace(text[d.InputOffset():]) != "" {
		return false, nil
	}
	v, ok := JSONValue(v, n.keys)
	if !ok {
		return false, nil
	}
	if n.op == ":" {
		s, ok := v.(string)
		return ok && n.text(s), nil
	}
	if number, ok := v.(json.Number); ok {
		want, numeric := n.literal.(json.Number)
		return numeric && EqualJSONNumber(number.String(), want.String()), nil
	}
	return reflect.DeepEqual(v, n.literal), nil
}

// EqualJSONNumber compares validated JSON numbers without rounding large IDs.
func EqualJSONNumber(a, b string) bool {
	for _, raw := range []string{a, b} {
		if len(raw) > 1024 {
			return false
		}
		if _, exp, ok := strings.Cut(strings.ToLower(raw), "e"); ok {
			n, err := strconv.Atoi(exp)
			if err != nil || n < -10000 || n > 10000 {
				return false
			}
		}
	}
	x, ok := new(big.Rat).SetString(a)
	y, valid := new(big.Rat).SetString(b)
	return ok && valid && x.Cmp(y) == 0
}

// JSONValue distinguishes a missing field from an explicit JSON null.
func JSONValue(v any, keys []any) (any, bool) {
	for _, key := range keys {
		switch k := key.(type) {
		case string:
			m, _ := v.(map[string]any)
			var exists bool
			v, exists = m[k]
			if !exists {
				return nil, false
			}
		case int:
			a, _ := v.([]any)
			if k < 0 || k >= len(a) {
				return nil, false
			}
			v = a[k]
		default:
			return nil, false
		}
	}
	return v, true
}
