package app

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/locales"
	yaml "github.com/oasdiff/yaml3"
)

type rewriteDraft struct {
	source    *flow
	when      capture.Conditions
	rows      []rewriteRow
	raw       bool
	text      string
	canonical string
}
type rewriteRow struct {
	guard               capture.Conditions
	action, path, value string
}

func newRewriteDraft(r capture.Rule) rewriteDraft {
	if r.Type != capture.RuleRewrite || r.Target == "" {
		return rewriteDraft{when: capture.Conditions{""}, rows: []rewriteRow{{action: "set", path: "request.header."}}}
	}
	doc, err := capture.ReadRewrite(r.Target)
	if err != nil {
		return rewriteDraft{raw: true, text: r.Target}
	}
	d := rewriteDraft{when: doc.When}
	for _, a := range doc.Then {
		row := rewriteRow{guard: a.If, action: "set"}
		fields := a.Set
		if a.Delay != "" {
			row.action, row.value = "delay", a.Delay
		}
		if a.Replace != nil {
			row.action, fields = "replace", a.Replace
		}
		for path, v := range fields {
			row.path = path
			text, isString := v.(string)
			trimmed := strings.TrimSpace(text)
			if !isString || rewriteJSONTarget(path) && (trimmed == "" || jsontext.Value(trimmed).IsValid() || strings.ContainsAny(trimmed[:1], `[{"`)) {
				raw, _ := json.Marshal(v)
				text = string(raw)
			}
			row.value = text
		}
		d.rows = append(d.rows, row)
	}
	// Keep comments, line endings and YAML scalar styles until the form changes.
	d.canonical, _ = d.document()
	d.text = r.Target
	return d
}

func rewriteJSONTarget(path string) bool {
	return strings.HasPrefix(path, "response.json") || strings.HasPrefix(path, "request.json")
}

func (d rewriteDraft) document() (string, error) {
	if d.raw {
		return d.text, nil
	}
	doc := capture.RewriteDocument{When: d.when}
	for _, row := range d.rows {
		step := capture.RewriteAction{If: row.guard}
		value, err := rewriteValue(row.path, row.value)
		if err != nil {
			return "", err
		}
		switch row.action {
		case "delay":
			step.Delay = row.value
		case "replace":
			step.Replace = map[string]any{row.path: value}
		default:
			step.Set = map[string]any{row.path: value}
		}
		doc.Then = append(doc.Then, step)
	}
	text, err := marshalRewrite(doc)
	if err == nil && text == d.canonical {
		return d.text, nil
	}
	return text, err
}

func marshalRewrite(doc capture.RewriteDocument) (string, error) {
	doc.Then = slices.Clone(doc.Then)
	for i, step := range doc.Then {
		doc.Then[i].Set, _ = quoteLeadingBreaks(step.Set).(map[string]any)
		doc.Then[i].Replace, _ = quoteLeadingBreaks(step.Replace).(map[string]any)
	}
	raw, err := yaml.Marshal(doc)
	return string(raw), err // the last line break can belong to a text value
}

// quoteLeadingBreaks is value with texts that start with a line break quoted:
// yaml writes them as blocks that lose it.
func quoteLeadingBreaks(value any) any {
	switch v := value.(type) {
	case string:
		if strings.HasPrefix(v, "\n") {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: v}
		}
	case map[string]any:
		if v == nil {
			return v
		}
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = quoteLeadingBreaks(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = quoteLeadingBreaks(item)
		}
		return out
	}
	return value
}

// rewriteValue is what text typed for the field at path means in a rule: a
// JSON value, or plain text for a header and for a bare word.
func rewriteValue(path, text string) (any, error) {
	if path == "response.status" {
		status, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || status < 200 || status > 599 {
			return nil, errors.New(locales.StatusCodeRange())
		}
		return status, nil
	}
	if !rewriteJSONTarget(path) {
		return text, nil
	}
	raw := jsontext.Value(strings.TrimSpace(text))
	if raw.IsValid() {
		// YAML reads JSON and keeps large integers, but not its surrogate escapes.
		if err := raw.Compact(jsontext.PreserveRawStrings(false)); err != nil {
			return nil, err
		}
		var value any
		err := yaml.Unmarshal(raw, &value)
		return value, err
	}
	if len(raw) == 0 || strings.ContainsAny(string(raw[:1]), `[{"`) {
		return nil, errors.New("invalid JSON")
	}
	return text, nil
}

func (a *app) ruleFromSearch(expression string) {
	a.draftRewrite(expression)
	a.rewriteOpen = a.page != pageSettings
}

func (a *app) draftRewrite(expression string) {
	a.editRule(-1, capture.Rule{Type: capture.RuleRewrite})
	d := &a.ruleUI.rewrite
	d.when[0] = expression
	d.rows[0].action = "replace"
	if expr, err := condition.Parse(expression); err == nil && expr.NeedsResponse() {
		d.rows[0].path = "response.header."
	}
}

func (a *app) rewriteFromValue(f flow, path, old string) {
	if a.draftValueRewrite(f, path, old) {
		a.rewriteOpen = a.page != pageSettings
	}
}

// valueScope matches requests to f's host and path, if it has a host.
func valueScope(f flow) (capture.Conditions, bool) {
	u, err := url.Parse(f.url)
	if err != nil || u.Hostname() == "" {
		return nil, false
	}
	route := u.EscapedPath()
	if route == "" {
		route = "/"
	}
	if strings.ContainsAny(route, "()") {
		route = strconv.Quote(route)
	}
	return capture.Conditions{"request.host = " + u.Hostname(), "request.path = " + route}, true
}

// draftValueRewrite starts a rule that replaces the value at path in requests
// to f's host and path. Its third condition is the old value, unless that must
// not be copied. It reports whether f has a host to match.
func (a *app) draftValueRewrite(f flow, path, old string) bool {
	scope, ok := valueScope(f)
	if !ok {
		return false
	}
	a.draftRewrite(scope[0])
	d := &a.ruleUI.rewrite
	d.source, d.when, d.rows[0].path = &f, scope, path
	a.ruleUI.draft.Scenario = capture.ActiveScenario(a.rules)
	if match := a.oldValueCondition(path, old); match != "" {
		d.when = append(d.when, match)
	}
	return true
}

// oldValueCondition matches messages with the value old at path. It is empty
// for a likely secret, which a rule must not store, and for no scalar.
func (a *app) oldValueCondition(path, old string) string {
	if old == "" || len(old) > 4096 {
		return ""
	}
	if path == "response.status" {
		return path + " = " + old
	}
	plain := old
	if rewriteJSONTarget(path) {
		if old[0] == '{' || old[0] == '[' || old[0] == '"' && json.Unmarshal([]byte(old), &plain) != nil {
			return ""
		}
	} else {
		quoted, err := json.Marshal(old)
		if err != nil {
			return ""
		}
		old = string(quoted)
	}
	if a.safeField(path, plain) {
		return path + " = " + old
	}
	return ""
}

// rewriteJSONKey reports whether a rule's field path can name key.
func rewriteJSONKey(key string) bool {
	return key != "" && !strings.ContainsAny(key, ".[] \t\r\n:=<>()")
}

func rewriteJSONPath(n *jsonNode, requestSide bool) string {
	var parts []string
	for ; n.id.parent != nil; n = n.id.parent {
		if n.id.parent.kind == "array" {
			parts = append(parts, "["+strconv.Itoa(n.id.index)+"]")
			continue
		}
		if !rewriteJSONKey(n.key) {
			return ""
		}
		parts = append(parts, "."+n.key)
	}
	if len(parts) == 0 {
		return ""
	}
	slices.Reverse(parts)
	if requestSide {
		return "request.json" + strings.Join(parts, "")
	}
	return "response.json" + strings.Join(parts, "")
}

func (a *app) saveRewrite() {
	e := &a.ruleUI
	text, err := e.rewrite.document()
	if err != nil {
		e.problem = err.Error()
		return
	}
	r := capture.Rule{Type: capture.RuleRewrite, Target: text, Name: e.draft.Name, Disabled: e.draft.Disabled, Scenario: e.draft.Scenario, Folder: e.draft.Folder, Color: e.draft.Color}
	r.ScenarioActive = r.Scenario != "" && r.Scenario == capture.ActiveScenario(a.rules)
	if err := capture.ValidateRules([]capture.Rule{r}); err != nil {
		e.problem = rewriteProblem(err)
		return
	}
	next := slices.Clone(a.rules)
	if e.index < 0 {
		next = append(next, r)
	} else {
		next[e.index] = r
	}
	if a.applyRuleChanges(next) {
		e.query = ""
		e.finishRewrite()
	}
}

func rewriteProblem(err error) string {
	if strings.Contains(err.Error(), "a response condition cannot change") {
		return locales.RewriteConflict()
	}
	return err.Error()
}

func (e *ruleEditor) finishRewrite() {
	e.problem, e.open, e.index = "", false, -1
	e.rewrite = rewriteDraft{}
	e.chosen.Clear()
}

func previewExchange(f flow) condition.Exchange {
	x := exchangeOf(&f)
	// One sample may use the same spilled body in when, if and replace.
	var bodies [2]*string
	x.ReadBody = func(response bool, _ string) (string, bool, error) {
		side := 0
		if response {
			side = 1
		}
		if bodies[side] == nil {
			body, notice := f.bodyPreview(response)
			if notice != "" || response && f.resBinary {
				return "", false, errors.New("body unavailable")
			}
			bodies[side] = &body
		}
		return *bodies[side], false, nil
	}
	return x
}

func (secrets searchSecrets) rewriteDisplayValue(path, raw string) string {
	if len(raw) > 96 {
		return "••••"
	}
	plain := raw
	if rewriteJSONTarget(path) && strings.HasPrefix(raw, `"`) {
		if err := json.Unmarshal([]byte(raw), &plain); err != nil {
			return "••••"
		}
	}
	if !secrets.safeField(path, plain) {
		return "••••"
	}
	if _, name, ok := strings.Cut(path, ".header."); ok {
		switch strings.ToLower(name) {
		case "content-type", "accept", "cache-control", "accept-language", "content-language":
			return strconv.Quote(raw)
		}
		return "••••"
	}
	// Never expand an object containing unrelated fields in the diff.
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		return "…"
	}
	return raw
}

func (a *app) rewriteSample() (flow, bool) {
	if f := a.ruleUI.rewrite.source; f != nil {
		return *f, true
	}
	return a.current()
}
