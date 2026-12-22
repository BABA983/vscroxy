package app

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/locales"
)

type querySuggestion struct{ text, hint string }

const maxQuerySuggestions = 8

func queryValue(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n()\"\\") && !strings.ContainsAny(s[:1], ":=<>") {
		return s
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// The input reports rune offsets. Keep byte ranges while scanning and convert
// back only at the editor boundary. Parentheses never belong to an edit.
type queryRange struct {
	start, end int
	prefix     string
	fieldOnly  bool
}

func comparisonAt(q string, at, until int) queryRange {
	start, end := 0, len(q)
	scanner := condition.NewScanner(q)
	for {
		tok, err := scanner.Next()
		if err != nil || tok.Kind == condition.TokenEOF {
			break
		}
		if tok.Kind != condition.TokenOpen && tok.Kind != condition.TokenClose && tok.Kind != condition.TokenKeyword {
			continue
		}
		if tok.Start >= at {
			end = tok.Start
			break
		}
		if tok.End <= at {
			start = tok.End
		}
	}
	start = at - len(strings.TrimLeft(q[start:at], " \t"))
	end = at + len(strings.TrimRight(q[at:end], " \t"))
	if until > end {
		return queryRange{start: at, end: until}
	}
	// Changing a field in an existing comparison keeps the operator and value.
	if op := strings.IndexAny(q[start:end], ":=<>"); op >= 0 && start+op >= at {
		end = start + len(strings.TrimSpace(q[start:start+op]))
		return queryRange{start, end, q[start:min(at, end)], true}
	}
	return queryRange{start, end, q[start:at], false}
}

func (r queryRange) choice(q string, s querySuggestion) queryChoice {
	insert := s.text
	if r.fieldOnly {
		if i := strings.IndexAny(insert, " :"); i >= 0 {
			insert = insert[:i]
		}
	}
	left := q[:r.start] + insert
	return queryChoice{value: left + q[r.end:], caret: utf8.RuneCountInString(left), text: insert, hint: s.hint}
}

func queryNeedsValue(text string) bool {
	return strings.HasSuffix(text, ":") || strings.HasSuffix(text, ".") || strings.HasSuffix(text, " ")
}

var fieldHints = map[string]func() string{
	"request.host":      locales.QueryKeyHost,
	"request.path":      locales.Path,
	"request.method":    locales.QueryKeyMethod,
	"request.url":       locales.Url,
	"request.query":     locales.QueryKeyQuery,
	"request.query.":    locales.QueryParameter,
	"request.scheme":    locales.HttpFieldScheme,
	"request.json.":     locales.RequestBody,
	"response.json.":    locales.ResponseBody,
	"request.header.":   locales.RequestHeader,
	"response.header.":  locales.ResponseHeader,
	"response.status":   locales.Status,
	"request.body":      locales.RequestBody,
	"response.body":     locales.ResponseBody,
	"body":              locales.QueryKeyBody,
	"request.size":      locales.QueryKeyRequestSize,
	"response.size":     locales.QueryKeySize,
	"duration":          locales.QueryKeyDuration,
	"client.app":        locales.QueryKeyApp,
	"client.ip":         locales.Client,
	"server.ip":         locales.RemoteIp,
	"note":              locales.QueryKeyNote,
	"color":             locales.QueryKeyColor,
	"graphql.operation": locales.QueryKeyOperation,
}

func fieldDetail(f condition.Field) string {
	kind, example := locales.Text(), ""
	if f.Numeric {
		kind, example = locales.CompleteNumber(), "1024"
	}
	if len(f.Values) != 0 {
		example = f.Values[0]
	}
	switch f.Path {
	case "request.host":
		example = "example.com"
	case "request.path":
		example = "/api"
	case "request.json.", "response.json.":
		kind, example = locales.Json(), "data[0].id"
	case "request.header.", "response.header.":
		example = "Content-Type"
	case "request.query.":
		example = "page"
	}
	parts := []string{kind}
	if label := fieldHints[f.Path]; label != nil {
		parts = append(parts, label())
	}
	if example != "" {
		parts = append(parts, example)
	}
	return strings.Join(parts, " · ")
}

var captureHeaderNames = func() []string {
	names := slices.Clone(condition.HeaderNames)
	for _, key := range slices.Sorted(maps.Keys(headerDocs)) {
		name := http.CanonicalHeaderKey(key)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}()

type completionScope struct {
	rule                      bool
	target                    string // set or replace; empty for a condition
	requestOnly, responseOnly bool
}

func (s completionScope) allows(f condition.Field) bool {
	if s.rule && f.Phase == condition.PhaseCapture || s.requestOnly && f.Phase != condition.PhaseRequest || s.responseOnly && f.Phase != condition.PhaseResponse {
		return false
	}
	return s.target == "" || strings.HasSuffix(f.Path, ".header.") || f.Path == "request.query." || f.Path == "response.status" || f.Path == textPath(true) || f.Path == textPath(false) || s.target == "replace" && f.Type == condition.TypeJSON
}

func (a *app) querySuggestions(prefix string, asked bool) []querySuggestion {
	return a.scopedSuggestions(prefix, asked, completionScope{})
}

func (a *app) scopedSuggestions(prefix string, asked bool, scope completionScope) []querySuggestion {
	var out []querySuggestion
	if prefix == "" && !asked {
		return nil
	}
	lower := strings.ToLower(prefix)
	key := strings.TrimSpace(prefix)
	if f, ok := condition.Lookup(key); ok && scope.target == "" && scope.allows(f) && !strings.ContainsAny(key, ":=<> \t") && (!strings.HasSuffix(f.Path, ".") || key != prefix) {
		out = append(out, querySuggestion{key + " = ", locales.Equals()})
		if f.Numeric {
			return append(out,
				querySuggestion{key + " >= ", locales.CompleteAtLeast()},
				querySuggestion{key + " < ", locales.CompleteBelow()},
				querySuggestion{key + " <= ", locales.CompleteAtMost()},
				querySuggestion{key + " > ", locales.CompleteAbove()})
		}
		return append(out, querySuggestion{key + ":", locales.Contains()})
	}
	for _, field := range condition.Fields {
		path := field.Path
		if scope.allows(field) && strings.HasSuffix(path, ".header.") && strings.HasPrefix(lower, path) {
			return a.queryHeaders(prefix, field, scope)
		}
	}
	if i := strings.IndexAny(prefix, ":=<>"); i >= 0 {
		field, ok := condition.Lookup(strings.TrimSpace(prefix[:i]))
		if !ok || !scope.allows(field) || scope.target != "" {
			return nil
		}
		return a.queryValues(prefix, i, field)
	}
	return a.queryFieldsForScope(prefix, scope)
}

func (a *app) queryHeaders(prefix string, field condition.Field, scope completionScope) []querySuggestion {
	var out []querySuggestion
	path := field.Path
	rest := prefix[len(path):]
	name, value, op := rest, "", ""
	if i := strings.IndexAny(rest, ":="); i >= 0 {
		name, value, op = strings.TrimSpace(rest[:i]), rest[i+1:], rest[i:i+1]
	}
	candidates, typed, hint := captureHeaderNames, name, fieldHints[path]()
	if sample, ok := a.rewriteSample(); ok {
		h := sample.reqHeader
		if field.Response {
			h = sample.respHeader
		}
		candidates = slices.Concat(slices.Sorted(maps.Keys(h)), candidates)
	}
	if scope.target != "" {
		candidates = slices.DeleteFunc(slices.Clone(candidates), func(key string) bool {
			switch http.CanonicalHeaderKey(key) {
			case "Content-Length", "Transfer-Encoding", "Content-Encoding", "Connection", "Host", "Upgrade", "Trailer":
				return true
			}
			return false
		})
	}
	if op != "" {
		if scope.target != "" {
			return nil
		}
		name = strings.ToLower(name)
		typed = strings.Trim(value, ` "`)
		candidates = headerValues[name]
		hint = locales.Contains()
		if op == "=" {
			op, hint = " = ", locales.Equals()
		} else if name == "content-type" {
			candidates = slices.Concat(condition.ContentTypes, candidates)
		}
	}
	if op == "" && scope.target == "" && slices.Contains(candidates, typed) {
		return []querySuggestion{{path + typed + ":", locales.Contains()}, {path + typed + " = ", locales.Equals()}}
	}
	if typed != "" {
		candidates = rankHeaderSuggestions(typed, candidates, maxQuerySuggestions)
	}
	seen := map[string]bool{}
	for _, candidate := range candidates[:min(len(candidates), maxQuerySuggestions)] {
		text := candidate
		if scope.target == "" {
			text += ":"
		}
		if op != "" {
			text = http.CanonicalHeaderKey(name) + op + queryValue(strings.TrimSpace(candidate))
		}
		if path+text != prefix && !seen[text] {
			out = append(out, querySuggestion{path + text, hint})
			seen[text] = true
		}
	}
	return out
}

func (a *app) queryValues(prefix string, i int, field condition.Field) []querySuggestion {
	var out []querySuggestion
	key := field.Path
	typed := strings.TrimLeft(prefix[i:], ":=<> \t")
	lead := prefix[:len(prefix)-len(typed)]
	op := strings.TrimSpace(lead[i:])
	if field.Numeric && op == ":" || !field.Numeric && op != "=" && op != ":" {
		return nil
	}
	typed = strings.Trim(typed, `"`)
	var choices []querySuggestion
	for _, v := range field.Values {
		choices = append(choices, querySuggestion{v, fieldHints[key]()})
	}
	if key == "request.host" || key == "client.app" {
		if a.views.sourceCounts != nil {
			a.views.sourceCounts.Get()
		}
		domains := a.domains
		if key == "client.app" {
			domains = a.clients
		}
		for _, d := range domains {
			choices = append(choices, querySuggestion{d.name, fmt.Sprint(d.n)})
		}
	}
	if key == "request.host" && len(choices) == 0 || key == "request.path" {
		for i := len(a.flows) - 1; i >= max(0, len(a.flows)-100); i-- {
			u, err := url.Parse(a.flows[i].url)
			if err != nil {
				continue
			}
			v := u.Hostname()
			if key == "request.path" {
				v = u.EscapedPath()
			}
			if v != "" {
				choices = append(choices, querySuggestion{v, fieldHints[key]()})
			}
		}
	}
	seen := map[string]bool{}
	for _, hit := range a.fuzzyList(typed, "query-values-"+key, fmt.Sprint(choices), len(choices), func(i int) fuzzyListItem { return fuzzyListItem{label: choices[i].text} }, true) {
		v := choices[hit.index]
		if v.text != typed && !seen[v.text] {
			out = append(out, querySuggestion{lead + queryValue(v.text), v.hint})
			seen[v.text] = true
			if len(out) == maxQuerySuggestions {
				break
			}
		}
	}
	if key == "request.host" && op == "=" && strings.Contains(typed, ".") && !strings.ContainsAny(typed, " *\t\"/():") {
		wild := lead + "*." + typed
		// OR binds more loosely than AND and NOT. Keep both hosts under
		// the same constraints, even in a nested expression.
		out = slices.Insert(out, min(1, len(out)), querySuggestion{wild, locales.CompleteSubdomains()}, querySuggestion{"(" + lead + typed + " OR " + wild + ")", locales.CompleteHostFamily()})
	}
	return out
}

func (a *app) queryFieldsForScope(prefix string, scope completionScope) []querySuggestion {
	var out []querySuggestion
	lower := strings.ToLower(prefix)
	if !scope.requestOnly && scope.target == "" {
		for _, value := range condition.ContentTypes {
			if prefix == "" && value == "image" || len(prefix) >= 2 && strings.HasPrefix(value, lower) {
				hint := locales.ResponseHeader()
				if value == "image" {
					hint = locales.SearchImageResponses()
				}
				out = append(out, querySuggestion{"response.header.Content-Type:" + value, hint})
			}
		}
		if len(prefix) == 3 && prefix[0] >= '1' && prefix[0] <= '5' && strings.Trim(prefix, "0123456789") == "" {
			out = append(out, querySuggestion{"response.status = " + prefix, locales.Status()})
		}
	}
	request := strings.HasPrefix(lower, "request.json") && !scope.responseOnly
	if scope.target != "set" && (request || !scope.requestOnly && strings.HasPrefix(lower, "response.json")) {
		f, ok := a.rewriteSample()
		body, hint := f.resBody, locales.ResponseBody()
		if request {
			body, hint = f.reqBody, locales.RequestBody()
		}
		if ok && len(body) <= 256<<10 && (request || !f.resBinary) {
			var visit func(*jsonNode)
			visit = func(n *jsonNode) {
				if len(out) >= maxQuerySuggestions {
					return
				}
				if path := rewriteJSONPath(n, request); strings.HasPrefix(strings.ToLower(path), lower) {
					if scope.target == "" {
						path += " = "
					}
					if path != prefix {
						out = append(out, querySuggestion{path, hint})
					}
				}
				for _, child := range n.children {
					visit(child)
				}
			}
			for _, root := range parseJSON(body).roots {
				visit(root)
			}
		}
	}
	for _, f := range condition.Fields {
		if scope.allows(f) && strings.HasSuffix(f.Path, ".header.") && strings.HasPrefix(f.Path, lower) {
			out = append(out, querySuggestion{f.Path, fieldDetail(f)})
		}
	}
	for _, hit := range a.fuzzyList(strings.TrimSpace(prefix), "condition-fields", "", len(condition.Fields), func(i int) fuzzyListItem { return fuzzyListItem{label: condition.Fields[i].Path} }, true) {
		f := condition.Fields[hit.index]
		path := f.Path
		if !scope.allows(f) || path == prefix && strings.HasSuffix(path, ".") || strings.HasSuffix(path, ".header.") && strings.HasPrefix(path, lower) {
			continue
		}
		switch {
		case strings.HasSuffix(path, "."):
		case f.Numeric || path == "request.host" || path == "request.method" || path == "request.path" || path == "request.scheme":
			path += " = "
		default:
			path += ":"
		}
		out = append(out, querySuggestion{path, fieldDetail(f)})
	}
	return out
}
