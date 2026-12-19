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
	"unicode/utf8"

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

// Rewrite is an immutable rule shared by the two proxy phases and by all
// samples in a historical preview. Each exchange gets its own rewritePlan.
type Rewrite struct {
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

func CompileRewrite(text string) (Rewrite, error) {
	var w Rewrite
	doc, err := ReadRewrite(text)
	if err != nil {
		return w, err
	}
	w.when, err = condition.Parse(doc.When...)
	if err != nil {
		return w, err
	}
	if err := w.when.ValidateRewrite(); err != nil {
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
		if err := g.ValidateRewrite(); err != nil {
			return s, false, err
		}
		s.guard = g
	}
	if a.Delay != "" && a.Set == nil && a.Replace == nil {
		d, err := time.ParseDuration(a.Delay)
		if err != nil || d <= 0 || d > time.Minute {
			return s, false, errors.New("delay must be positive and at most 1m")
		}
		s.path, s.delay = "delay", d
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
		if ok && strings.HasSuffix(f.Path, ".json.") && s.replace {
			keys, err := condition.JSONPath(strings.TrimPrefix(path[len(f.Path)-1:], "."))
			if err != nil {
				return s, f.Response, err
			}
			s.keys = keys
			raw, err := json.Marshal(v, json.Deterministic(true))
			if err != nil {
				return s, f.Response, errors.New("invalid JSON replacement")
			}
			s.value = string(raw)
			return s, f.Response, nil
		}
		if !ok || !strings.HasSuffix(f.Path, ".header.") {
			return s, false, errors.New("set or replace a header, or replace a request.json or response.json field")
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
		x.Scheme, x.Host = u.Scheme, u.Hostname()
		x.Path, x.RawQuery, _ = strings.Cut(u.RequestURI(), "?")
	}
	return x
}

type RewriteResult struct {
	Matched bool            `json:"-"`
	Changes []RewriteChange `json:"-"`
	Applied int             `json:"applied"`
	Skipped int             `json:"skipped"`
	Removed []string        `json:"removed,omitempty"`
	Delay   time.Duration   `json:"-"`
}

type RewriteChange struct {
	Path, Before, After, Reason string
}

// PreviewRewrite takes decoded text and wire sizes. A ReadBody callback can
// supply text lazily or signal that a complete body is unavailable.
func PreviewRewrite(text string, x condition.Exchange) (RewriteResult, error) {
	w, err := CompileRewrite(text)
	if err != nil {
		return RewriteResult{}, err
	}
	return w.Preview(x, nil), nil
}

// Preview never sends requests or waits. Without a local display formatter
// it reports only types and counts, never captured values.
func (w Rewrite) Preview(x condition.Exchange, display func(path, raw string) string) RewriteResult {
	x.RequestHeader = x.RequestHeader.Clone()
	x.ResponseHeader = x.ResponseHeader.Clone()
	p := newRewritePlan(x, true)
	p.display = display
	p.result.Matched = p.run(w, false) && p.run(w, true)
	return p.result
}

func (w Rewrite) NeedsResponse() bool {
	return w.when.NeedsResponse() || len(w.response) != 0
}

type rewritePlan struct {
	condition.Exchange
	display                                func(path, raw string) string
	result                                 RewriteResult
	preview, requestEdited, responseEdited bool
}

func newRewritePlan(x condition.Exchange, preview bool) *rewritePlan {
	p := &rewritePlan{Exchange: x, preview: preview}
	// A later guard must see the edited text, even with a lazy source.
	p.ReadBody = func(response bool, contains string) (string, bool, error) {
		text, edited, size, header := p.RequestBody, p.requestEdited, p.RequestSize, p.RequestHeader
		if response {
			text, edited, size, header = p.ResponseBody, p.responseEdited, p.ResponseSize, p.ResponseHeader
		}
		if !edited && x.ReadBody != nil {
			var err error
			text, _, err = x.ReadBody(response, "")
			if err != nil {
				return "", false, errUnreadableBody
			}
		} else if size > len(text) && (text == "" || identityEncoding(contentEncoding(header))) {
			return "", false, errUnreadableBody
		}
		if len(text) > maxScriptBody || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return "", false, errUnreadableBody
		}
		return text, contains != "" && strings.Contains(strings.ToLower(text), contains), nil
	}
	return p
}

func mismatch(e *condition.Expr, x condition.Exchange) string {
	ok, err := e.Match(x)
	if err != nil {
		return "body unavailable"
	}
	if !ok {
		return "condition mismatch"
	}
	return ""
}

// run checks when once, in the earliest phase with all required fields.
func (p *rewritePlan) run(w Rewrite, response bool) bool {
	steps := w.request
	if response {
		steps = w.response
	}
	if response == w.when.NeedsResponse() {
		if reason := mismatch(w.when, p.Exchange); reason != "" {
			for _, group := range [][]rewriteStep{w.request, w.response} {
				for _, s := range group {
					p.record(RewriteChange{Path: s.path, Reason: reason})
				}
			}
			return false
		}
	}
	for _, s := range steps {
		c := RewriteChange{Path: s.path}
		if s.guard != nil {
			c.Reason = mismatch(s.guard, p.Exchange)
		}
		if c.Reason == "" {
			p.apply(s, response, &c)
		}
		p.record(c)
	}
	return true
}

func (p *rewritePlan) record(c RewriteChange) {
	if c.Reason == "" {
		p.result.Applied++
	} else {
		p.result.Skipped++
	}
	if p.preview {
		c.Path = previewPath(c.Path)
		p.result.Changes = append(p.result.Changes, c)
	}
}

func previewPath(path string) string {
	if len(path) <= 160 {
		return path
	}
	end := 157
	for !utf8.RuneStart(path[end]) {
		end--
	}
	return path[:end] + "…"
}

func (p *rewritePlan) apply(s rewriteStep, response bool, c *RewriteChange) {
	h, body, size, edited := &p.RequestHeader, &p.RequestBody, &p.RequestSize, &p.requestEdited
	if response {
		h, body, size, edited = &p.ResponseHeader, &p.ResponseBody, &p.ResponseSize, &p.responseEdited
	}
	switch {
	case s.delay > 0:
		p.result.Delay += s.delay
		c.After = s.delay.String()
	case s.header != "":
		count := 0
		var first string
		for k, values := range *h {
			if strings.EqualFold(k, s.header) && len(values) > 0 {
				count += len(values)
				first = values[0]
			}
		}
		if count == 0 && s.replace {
			c.Reason = "header missing"
			return
		}
		if p.preview {
			c.Before, c.After = fmt.Sprintf("%d values", count), "1 value"
			if count == 1 {
				c.Before = "1 value"
			}
			if p.display != nil {
				if count == 1 {
					c.Before = p.display(s.path, first)
				}
				c.After = p.display(s.path, s.value)
			}
		}
		if *h == nil {
			*h = http.Header{}
		}
		for k := range *h {
			if k != s.header && strings.EqualFold(k, s.header) {
				delete(*h, k)
			}
		}
		(*h).Set(s.header, s.value)
		if !response && strings.EqualFold(s.header, "Content-Type") {
			p.Operations = nil
		}
	default:
		text, _, err := p.ReadBody(response, "")
		if err != nil {
			c.Reason = "body unavailable"
			return
		}
		if !jsontext.Value(text).IsValid() {
			c.Reason = "invalid JSON"
			return
		}
		start, end := jsonRange(text, s.keys)
		if end == 0 {
			c.Reason = "JSON field missing"
			return
		}
		if len(text)-(end-start)+len(s.value) > maxScriptBody {
			c.Reason = "body too large"
			return
		}
		if p.preview {
			removedFields(s.path, text[start:end], s.value, &p.result.Removed)
			if p.display == nil {
				c.Before, c.After = jsonSummary(text[start:end]), jsonSummary(s.value)
			} else {
				c.Before, c.After = p.display(s.path, text[start:end]), p.display(s.path, s.value)
			}
		}
		*body = text[:start] + s.value + text[end:]
		if !response {
			p.Operations = nil
		}
		*size, *edited = len(*body), true
		if *h == nil {
			*h = http.Header{}
		}
		setEditedBodyHeaders(*h, int64(*size))
	}
}

// Describe the type and length only. Even an innocuous field can hold secrets.
func jsonSummary(raw string) string {
	kind := map[jsontext.Kind]string{'{': "object", '[': "array", '"': "string", '0': "number", 't': "boolean", 'f': "boolean", 'n': "null"}[jsontext.Value(raw).Kind()]
	return fmt.Sprintf("%s (%d bytes)", kind, len(raw))
}

func removedFields(path, old, next string, out *[]string) {
	var before, after map[string]jsontext.Value
	if json.Unmarshal([]byte(old), &before) != nil {
		return
	}
	_ = json.Unmarshal([]byte(next), &after)
	for k, v := range before {
		if n, ok := after[k]; !ok {
			*out = append(*out, previewPath(path+"."+k))
		} else if v.Kind() == '{' {
			removedFields(path+"."+k, string(v), string(n), out)
		}
	}
	slices.Sort(*out)
}

// Locate just the selected value, preserving whitespace and numeric precision elsewhere.
func jsonRange(body string, keys []any) (int, int) {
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
