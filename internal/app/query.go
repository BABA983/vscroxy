package app

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/locales"
)

// These bindings belong to the filter dialog, not the expression grammar.
type queryFields struct {
	triage               *captureTriage
	status, header, body *string
}

func (a *app) queryFields() queryFields {
	f := queryFields{triage: &a.filterTriage, status: &a.filterStatus, header: &a.filterHeader}
	if view := a.views.activeView(); view != nil {
		f.body = &view.body
	}
	return f
}

var queryKeys = []struct {
	name  string
	text  bool
	field func(queryFields) *string
}{
	{"expression", false, func(f queryFields) *string { return &f.triage.Expression }},
	{"client.app", true, func(f queryFields) *string { return &f.triage.Client }},
	{"request.host", true, func(f queryFields) *string { return &f.triage.Host }},
	{"endpoint", false, func(f queryFields) *string { return &f.triage.Endpoint }},
	{"folder", false, func(f queryFields) *string { return &f.triage.Folder }},
	{"ip", true, func(f queryFields) *string { return &f.triage.IP }},
	{"request.query", true, func(f queryFields) *string { return &f.triage.Query }},
	{"response.status", false, func(f queryFields) *string { return f.status }},
	{"request.method", false, func(f queryFields) *string { return &f.triage.Method }},
	{"graphql.operation", false, func(f queryFields) *string { return &f.triage.Operation }},
	{"duration", false, func(f queryFields) *string { return &f.triage.Duration }},
	{"response.size", false, func(f queryFields) *string { return &f.triage.Size }},
	{"request.size", false, func(f queryFields) *string { return &f.triage.RequestSize }},
	{"header", false, func(f queryFields) *string { return f.header }},
	{"body", false, func(f queryFields) *string { return f.body }},
	{"color", false, func(f queryFields) *string { return &f.triage.Color }},
	{"note", true, func(f queryFields) *string { return &f.triage.Note }},
}

var slowQuery = fmt.Sprintf(">=%d", slowMillis)

func checkFolder(value string) string {
	host, _, _ := strings.Cut(value, "/")
	if host == "" || strings.HasSuffix(host, ":") || !strings.HasSuffix(value, "/") || strings.ContainsAny(value, "?#") {
		return locales.QueryKeyFolder()
	}
	return ""
}
func checkOperation(value string) string {
	if err := (rules.Matcher{Operation: value}).Validate(); err != nil {
		return err.Error()
	}
	return ""
}

type queryToken struct {
	raw        string
	start, end int
}

func tokenizeQuery(q string) []queryToken {
	var tokens []queryToken
	start, quoted := -1, false
	for i, r := range q {
		if !quoted && strings.ContainsRune(" \t\r\n", r) {
			if start >= 0 {
				tokens = append(tokens, queryToken{q[start:i], start, i})
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		if r == '"' && (i == 0 || q[i-1] != '\\') {
			quoted = !quoted
		}
	}
	if start >= 0 {
		tokens = append(tokens, queryToken{q[start:], start, len(q)})
	}
	return tokens
}

// Only a field, grouping or NOT introduces an expression. Plain addresses
// (localhost:8080) and URL patterns remain literal search input.
func isExpression(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") || len(s) > 3 && strings.EqualFold(s[:3], "NOT") && strings.ContainsAny(s[3:4], " (\t") {
		return true
	}
	i := strings.IndexAny(s, ":=<> \t\n")
	if i <= 0 {
		return false
	}
	_, ok := condition.Lookup(s[:i])
	return ok || strings.HasPrefix(s, "request.") || strings.HasPrefix(s, "response.")
}

type searchMode string

const (
	textSearch     searchMode = "text"
	wildcardSearch searchMode = "wildcard"
	regexSearch    searchMode = "regex"
	legacySearch   searchMode = "legacy"
)

type searchShortcuts uint8

const (
	searchFailed searchShortcuts = 1 << iota
	searchImage
	searchJSON
	searchSlow
	searchPinned
	searchWebSocket
	searchGraphQL
	searchModified
)

var shortcutTerms = []struct {
	name string
	flag searchShortcuts
	hint func() string
}{
	{"@failed", searchFailed, locales.Failed}, {"@image", searchImage, locales.Images},
	{"@json", searchJSON, locales.Json}, {"@slow", searchSlow, locales.CaptureSlowFilter},
	{"@pinned", searchPinned, locales.Pinned}, {"@websocket", searchWebSocket, func() string { return "WebSocket" }},
	{"@graphql", searchGraphQL, locales.GraphqlOperation}, {"@modified", searchModified, locales.RuleActions},
}

func (s searchShortcuts) matches(f *flow) bool {
	return (s&searchFailed == 0 || f.failed()) && (s&searchSlow == 0 || f.millis >= slowMillis) &&
		(s&searchPinned == 0 || f.pinned) && (s&searchModified == 0 || len(f.actions) > 0) &&
		(s&searchWebSocket == 0 || matchesChip(f, 3)) && (s&searchJSON == 0 || matchesChip(f, 5)) &&
		(s&searchImage == 0 || matchesChip(f, 6))
}

// Only complete, unquoted words are scopes. Keep spaces inside the remaining
// phrase intact, including when the input is an address containing an @.
func splitShortcuts(text string) (string, searchShortcuts) {
	if !strings.Contains(text, "@") {
		return text, 0
	}
	var flags searchShortcuts
	var parts []string
	start := 0
	for _, token := range tokenizeQuery(text) {
		for _, term := range shortcutTerms {
			if strings.EqualFold(token.raw, term.name) {
				flags |= term.flag
				if part := strings.TrimSpace(text[start:token.start]); part != "" {
					parts = append(parts, part)
				}
				start = token.end
				break
			}
		}
	}
	if flags == 0 {
		return text, 0
	}
	if tail := strings.TrimSpace(text[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return strings.Join(parts, " "), flags
}

func (c captureConditions) draftExpression() bool {
	return c.mode == "" && isExpression(c.query)
}

// Never broaden a rule by silently discarding a scope or free text.
func (c captureConditions) ruleExpression(body string) string {
	source := c.expression()
	c.triage.Expression = ""
	if source == "" || c.active(body) || c.query != "" && !c.draftExpression() {
		return ""
	}
	if expr, err := condition.Parse(source); err != nil || expr.ValidateRewrite() != nil {
		return ""
	}
	return source
}

func (c captureConditions) expression() string {
	saved := c.triage.Expression
	if !c.draftExpression() {
		return saved
	}
	draft := strings.TrimSpace(c.query)
	if saved == "" {
		return draft
	}
	return "(" + saved + ") AND (" + draft + ")"
}

// A space may introduce AND or OR. Commit the entire expression only on
// Enter or an explicit completion, never in the middle of typing a group.
func (a *app) commitQuery() bool {
	if !conditionsOf(a).draftExpression() {
		return false
	}
	source := conditionsOf(a).expression()
	if _, err := condition.Parse(source); err != nil {
		a.queryProblem = err.Error() + ". " + locales.SearchFieldHint()
		return false
	}
	a.filterTriage.Expression = source
	a.query = ""
	a.applyQuery()
	return true
}

// A keystroke changes one pane, not the shared flow store. Publish the
// filtered rows and draft together so sync doesn't repeat this pass.
func (a *app) applyQuery() {
	a.applyFilterRows()
	v := &a.views
	if v.split {
		v.captureGroupFields(a, v.activeView())
	} else {
		v.capture(a)
	}
	v.wrote = conditionsOf(a)
}

type compiledSearch struct {
	source    string
	expr      *condition.Expr
	shortcuts searchShortcuts
	free      string
}

func (a *app) captureSearch() func(host, path string) bool {
	a.searchProblem, a.queryProblem = "", ""
	c := conditionsOf(a)
	source := c.expression()
	text := strings.TrimSpace(c.query)
	var shortcuts searchShortcuts
	if c.draftExpression() {
		text = ""
	} else if c.mode != legacySearch {
		text, shortcuts = splitShortcuts(text)
	}
	// A contains comparison with the empty string matches any verified
	// operation, including anonymous ones. Use the usual deep body reader.
	if shortcuts&searchGraphQL != 0 {
		if source != "" {
			source = "(" + source + ") AND "
		}
		source += `graphql.operation:""`
	}
	view := a.views.activeView()
	if view != nil && view.compiled.source == source {
		a.compiled = view.compiled
	}
	if source != a.compiled.source {
		a.compiled = compiledSearch{}
		if source != "" {
			expr, err := condition.Parse(source)
			if err != nil {
				a.queryProblem = err.Error() + ". " + locales.SearchFieldHint()
				return func(string, string) bool { return false }
			}
			a.compiled = compiledSearch{source: source, expr: expr}
		}
	}
	regex, wildcard := c.mode == regexSearch, c.mode == wildcardSearch
	if c.mode == "" || c.mode == legacySearch {
		_, params, _ := strings.Cut(text, "?")
		switch {
		case c.mode != legacySearch && strings.Contains(params, "="):
			// Pasted URLs can also end in a slash or contain an asterisk.
		case len(text) > 1 && strings.HasPrefix(text, "/") && strings.HasSuffix(text, "/"):
			regex, text = true, text[1:len(text)-1]
		default:
			wildcard = strings.ContainsAny(text, "*?")
		}
	}
	a.compiled.shortcuts, a.compiled.free = shortcuts, ""
	if !regex && !wildcard {
		a.compiled.free = strings.ToLower(text)
	}
	if view != nil {
		view.compiled = a.compiled
	}
	if text == "" || !regex && !wildcard && view != nil {
		return func(string, string) bool { return true }
	}
	if !regex && !wildcard {
		needle := a.compiled.free
		return func(host, path string) bool { return literalURLMatch(host, path, needle) }
	}
	if len(text) > 4096 {
		a.searchProblem = locales.SearchPatternsAreLimitedTo()
	} else {
		pattern := "(?i)" + text
		if wildcard {
			pattern = "(?is)^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(text)) + "$"
		}
		re, err := regexp.Compile(pattern)
		if err == nil {
			return func(host, path string) bool { return re.MatchString(host + path) }
		}
		a.searchProblem = locales.InvalidSearchPatternWith(err.Error())
	}
	return func(string, string) bool { return false }
}

func literalURLMatch(host, path, needle string) bool {
	if strings.HasPrefix(path, "/") && !strings.Contains(needle, "/") {
		return fuzzyContainsFold(host, needle) || fuzzyContainsFold(path, needle)
	}
	return fuzzyContainsFold(host+path, needle)
}
