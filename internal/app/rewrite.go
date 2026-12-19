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
	"github.com/baba983/vscroxy/internal/request"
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
		var value any = row.value
		if rewriteJSONTarget(row.path) {
			text := strings.TrimSpace(row.value)
			if jsontext.Value(text).IsValid() {
				if err := yaml.Unmarshal([]byte(text), &value); err != nil {
					return "", err
				}
			} else if text == "" || strings.ContainsAny(text[:1], `[{"`) {
				return "", errors.New("invalid JSON")
			}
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
	raw, err := yaml.Marshal(doc)
	text := strings.TrimSpace(string(raw))
	if err == nil && text == d.canonical {
		return d.text, nil
	}
	return text, err
}

func (a *app) ruleFromSearch(expression string) {
	a.editRule(-1, capture.Rule{Type: capture.RuleRewrite})
	d := &a.ruleUI.rewrite
	d.when[0] = expression
	d.rows[0].action = "replace"
	if expr, err := condition.Parse(expression); err == nil && expr.NeedsResponse() {
		d.rows[0].path = "response.header."
	}
	a.rewriteOpen = a.page != pageSettings
}

func (a *app) rewriteFromValue(f flow, path, old string) {
	u, err := url.Parse(f.url)
	if err != nil || u.Hostname() == "" {
		return
	}
	a.ruleFromSearch("request.host = " + u.Hostname())
	d := &a.ruleUI.rewrite
	d.source = &f
	route := u.EscapedPath()
	if route == "" {
		route = "/"
	}
	if strings.ContainsAny(route, "()") {
		route = strconv.Quote(route)
	}
	d.when = append(d.when, "request.path = "+route)
	d.rows[0].path = path
	if old == "" || len(old) > 4096 {
		return
	}
	plain := old
	if rewriteJSONTarget(path) {
		if old[0] == '{' || old[0] == '[' || old[0] == '"' && json.Unmarshal([]byte(old), &plain) != nil {
			return
		}
	} else {
		quoted, err := json.Marshal(old)
		if err != nil {
			return
		}
		old = string(quoted)
	}
	if a.safeField(path, plain) {
		d.when = append(d.when, path+" = "+old)
	}
}

func rewriteJSONPath(n *jsonNode, requestSide bool) string {
	var parts []string
	for ; n.id.parent != nil; n = n.id.parent {
		if n.id.parent.kind == "array" {
			parts = append(parts, "["+strconv.Itoa(n.id.index)+"]")
			continue
		}
		if n.key == "" || strings.ContainsAny(n.key, ".[] \t\r\n:=<>()") {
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

func previewFlow(text string, f flow) (capture.RewriteResult, error) {
	w, err := capture.CompileRewrite(text)
	if err != nil {
		return capture.RewriteResult{}, err
	}
	return previewSample(w, f), nil
}

func previewSample(w capture.Rewrite, f flow) capture.RewriteResult {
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
	return w.Preview(x, rewriteDisplayValue)
}

func rewriteDisplayValue(path, raw string) string {
	if len(raw) > 96 || request.IsSensitiveHeader(path) || looksSecret(raw) {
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
