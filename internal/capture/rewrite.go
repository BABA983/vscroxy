package capture

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/rules"
	yaml "github.com/oasdiff/yaml3"
	"golang.org/x/net/http/httpguts"
)

const RuleRewrite RuleType = "rewrite"

type Conditions []string

func (c *Conditions) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*c = Conditions{n.Value}
		return nil
	}
	return n.Decode((*[]string)(c))
}
func (c Conditions) MarshalYAML() (any, error) {
	if len(c) == 1 {
		return c[0], nil
	}
	return []string(c), nil
}

type RewriteDocument struct {
	When Conditions
	Then []RewriteAction
}
type RewriteAction struct {
	If      Conditions     `yaml:"if,omitempty"`
	Set     map[string]any `yaml:"set,omitempty"`
	Replace map[string]any `yaml:"replace,omitempty"`
	Delay   string         `yaml:"delay,omitempty"`
}

func ReadRewrite(text string) (RewriteDocument, error) {
	var doc RewriteDocument
	dec := yaml.NewDecoder(strings.NewReader(text))
	var root yaml.Node
	if dec.Decode(&root) != nil || dec.Decode(new(yaml.Node)) != io.EOF || !validRuleNode(&root, 0) {
		return doc, errors.New("expected one YAML rule without aliases or empty conditions")
	}
	dec = yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	if dec.Decode(&doc) != nil || len(doc.Then) == 0 {
		return doc, errors.New("expected when and a list of then actions: set, replace or delay")
	}
	return doc, nil
}

func validRuleNode(n *yaml.Node, depth int) bool {
	if depth > 100 || n.Kind == yaml.AliasNode || n.Tag == "!!merge" {
		return false
	}
	for i, v := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && (depth == 3 && v.Value == "if" || depth == 1 && v.Value == "when") {
			value := n.Content[i+1]
			if value.Tag == "!!null" || value.Kind == yaml.SequenceNode && len(value.Content) == 0 {
				return false
			}
		}
		if !validRuleNode(v, depth+1) {
			return false
		}
	}
	return true
}

type rewrite struct {
	when              *condition.Expr
	request, response []rewriteStep
}
type rewriteStep struct {
	guard               *condition.Expr
	header, value, path string
	keys                []any
	replace             bool
	delay               time.Duration
}

func parseRewrite(r Rule) (rewrite, error) {
	var w rewrite
	doc, err := ReadRewrite(r.Target)
	if err != nil {
		return w, err
	}
	w.when, err = condition.Parse(doc.When...)
	if err != nil {
		return w, err
	}
	for i, a := range doc.Then {
		step, response, err := compileStep(a)
		if err != nil {
			return w, fmt.Errorf("then %d: %w", i+1, err)
		}
		if response {
			w.response = append(w.response, step)
			continue
		}
		if w.when.NeedsResponse() || step.guard != nil && step.guard.NeedsResponse() {
			return w, errors.New("a response condition cannot change a request already sent")
		}
		w.request = append(w.request, step)
	}
	return w, nil
}

func compileStep(a RewriteAction) (rewriteStep, bool, error) {
	var s rewriteStep
	if len(a.If) > 0 {
		g, err := condition.Parse(a.If...)
		if err != nil {
			return s, false, err
		}
		s.guard = g
	}
	if a.Delay != "" && a.Set == nil && a.Replace == nil {
		d, err := time.ParseDuration(a.Delay)
		if err != nil || d <= 0 || d > time.Minute {
			return s, false, errors.New("delay must be positive and at most 1m")
		}
		s.delay = d
		return s, true, nil
	}
	if a.Delay != "" || (a.Set == nil) == (a.Replace == nil) || len(a.Set)+len(a.Replace) != 1 {
		return s, false, errors.New("use one field per set or replace action")
	}
	fields := a.Set
	if a.Replace != nil {
		fields = a.Replace
		s.replace = true
	}
	for path, v := range fields {
		s.path = path
		f, ok := condition.Lookup(path)
		if ok && f.Path == "response.json." && s.replace {
			keys, err := condition.JSONPath(strings.TrimPrefix(path[len("response.json"):], "."))
			if err != nil {
				return s, true, err
			}
			s.keys = keys
			raw, err := json.Marshal(v)
			if err != nil {
				return s, true, errors.New("invalid JSON replacement")
			}
			s.value = string(raw)
			return s, true, nil
		}
		if !ok || !strings.HasSuffix(f.Path, ".header.") {
			return s, false, errors.New("set or replace a header, or replace a response.json field")
		}
		s.header = http.CanonicalHeaderKey(path[len(f.Path):])
		s.value, ok = v.(string)
		if !ok || !httpguts.ValidHeaderFieldName(s.header) || !httpguts.ValidHeaderFieldValue(s.value) {
			return s, false, errors.New("expected a valid header name and text value")
		}
		switch s.header {
		case "Content-Length", "Transfer-Encoding", "Content-Encoding", "Connection", "Host", "Upgrade", "Trailer":
			return s, false, errors.New("unsupported transport header")
		}
		return s, f.Response, nil
	}
	panic("missing field")
}

var errUnreadableBody = errors.New("body unavailable")

func requestExchange(req rules.Request, size int) condition.Exchange {
	x := condition.Exchange{URL: req.URL, Host: req.Host, Method: req.Method, RequestHeader: req.Header, RequestSize: size, ClientApp: req.App, Operations: req.Operations}
	if u, err := url.Parse(req.URL); err == nil {
		x.Scheme, x.Host, x.Path, x.RawQuery = u.Scheme, u.Hostname(), u.EscapedPath(), u.RawQuery
	}
	return x
}

type RewriteResult struct {
	Changes []RewriteChange `json:"-"`
	Applied int             `json:"applied"`
	Skipped int             `json:"skipped"`
	Removed []string        `json:"removed,omitempty"`
	Delay   time.Duration   `json:"-"`
}

type RewriteChange struct {
	Path, Before, After, Reason string
}

// PreviewRewrite never mutates capture headers, waits, or returns captured values.
func PreviewRewrite(text string, x condition.Exchange) (RewriteResult, error) {
	w, err := parseRewrite(Rule{Target: text})
	if err != nil {
		return RewriteResult{}, err
	}
	x.RequestHeader = x.RequestHeader.Clone()
	x.ResponseHeader = x.ResponseHeader.Clone()
	if ok, err := w.when.Match(x); !ok || err != nil {
		return RewriteResult{Skipped: len(w.request) + len(w.response)}, err
	}
	var result RewriteResult
	w.apply(&x, false, &result, true)
	w.apply(&x, true, &result, true)
	return result, nil
}

func (w rewrite) apply(x *condition.Exchange, response bool, result *RewriteResult, preview bool) {
	steps, h := w.request, &x.RequestHeader
	if response {
		steps, h = w.response, &x.ResponseHeader
	}
	if len(steps) == 0 {
		return
	}
	result.Skipped += len(steps)
	for _, s := range steps {
		if s.guard != nil {
			if ok, err := s.guard.Match(*x); !ok || err != nil {
				continue
			}
		}
		switch {
		case s.delay > 0:
			result.Delay += s.delay
		case s.header != "":
			name := s.header
			count := 0
			for k, values := range *h {
				if strings.EqualFold(k, name) {
					count += len(values)
					if k != name {
						delete(*h, k)
					}
				}
			}
			if count == 0 && s.replace {
				continue
			}
			if preview {
				result.Changes = append(result.Changes, RewriteChange{Path: s.path, Before: fmt.Sprintf("%d values", count), After: "1 value"})
			}
			if *h == nil {
				*h = http.Header{}
			}
			(*h).Set(name, s.value)
		default:
			if !textBody([]byte(x.ResponseBody), "") {
				continue
			}
			start, end := jsonRange(x.ResponseBody, s.keys)
			if end == 0 {
				continue
			}
			if preview {
				removedFields(s.path, x.ResponseBody[start:end], s.value, &result.Removed)
			}
			x.ResponseBody = x.ResponseBody[:start] + s.value + x.ResponseBody[end:]
			x.ResponseSize = len(x.ResponseBody)
		}
		result.Skipped--
		result.Applied++
	}
}

func removedFields(path, old, next string, out *[]string) {
	var before, after map[string]jsontext.Value
	if json.Unmarshal([]byte(old), &before) != nil {
		return
	}
	_ = json.Unmarshal([]byte(next), &after)
	for k, v := range before {
		if n, ok := after[k]; !ok {
			*out = append(*out, path+"."+k)
		} else if v.Kind() == '{' {
			removedFields(path+"."+k, string(v), string(n), out)
		}
	}
	slices.Sort(*out)
}

// Locate just the selected value, preserving whitespace and numeric precision elsewhere.
func jsonRange(body string, keys []any) (int, int) {
	if !jsontext.Value(body).IsValid() {
		return 0, 0
	}
	d := jsontext.NewDecoder(strings.NewReader(body))
	for _, key := range keys {
		open, err := d.ReadToken()
		if err != nil {
			return 0, 0
		}
		switch k := key.(type) {
		case int:
			if open.Kind() != '[' {
				return 0, 0
			}
			for range k {
				if d.SkipValue() != nil {
					return 0, 0
				}
			}
		case string:
			if open.Kind() != '{' {
				return 0, 0
			}
			for {
				name, err := d.ReadToken()
				if err != nil || name.Kind() != '"' {
					return 0, 0
				}
				if name.String() == k {
					break
				}
				if d.SkipValue() != nil {
					return 0, 0
				}
			}
		}
	}
	raw, err := d.ReadValue()
	if err != nil {
		return 0, 0
	}
	end := int(d.InputOffset())
	return end - len(raw), end
}
