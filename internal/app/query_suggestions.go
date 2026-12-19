package app

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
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

// Complete the current comparison, including a spaced operator, without
// overwriting neighboring clauses or splitting a quoted value.
func queryTokenAt(q string, caret int) (start, end int, prefix string) {
	at := len(q)
	for i := range q {
		if caret == 0 {
			at = i
			break
		}
		caret--
	}
	start, end = at, at
	for _, t := range tokenizeQuery(q) {
		if t.start > at {
			break
		}
		if t.end >= at {
			end = t.end
		}
		if t.end < at && (strings.EqualFold(t.raw, "AND") || strings.EqualFold(t.raw, "OR") || strings.EqualFold(t.raw, "NOT")) {
			start = at
			continue
		}
		if start == at {
			start = t.start + len(t.raw) - len(strings.TrimLeft(t.raw, "("))
		}
	}
	if start > at {
		return at, at, ""
	}
	for end > at && q[end-1] == ')' {
		end--
	}
	return start, end, q[start:at]
}

func completeQuery(q string, caret int, text string) (string, int) {
	start, end, _ := queryTokenAt(q, caret)
	left := q[:start] + text
	return left + q[end:], utf8.RuneCountInString(left)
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

func (a *app) querySuggestions(prefix string, asked bool) []querySuggestion {
	var out []querySuggestion
	if prefix == "" && !asked {
		return nil
	}
	lower := strings.ToLower(prefix)
	for _, scope := range []string{"response.header.", "request.header."} {
		if !strings.HasPrefix(lower, scope) {
			continue
		}
		rest := prefix[len(scope):]
		name, value, op := rest, "", ""
		if i := strings.IndexAny(rest, ":="); i >= 0 {
			name, value, op = strings.TrimSpace(rest[:i]), rest[i+1:], rest[i:i+1]
		}
		candidates, typed, hint := captureHeaderNames, name, locales.Header()
		if op != "" {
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
		if typed != "" {
			candidates = rankHeaderSuggestions(typed, candidates, maxQuerySuggestions)
		}
		for _, candidate := range candidates[:min(len(candidates), maxQuerySuggestions)] {
			text := candidate + ":"
			if op != "" {
				text = http.CanonicalHeaderKey(name) + op + queryValue(strings.TrimSpace(candidate))
			}
			if scope+text != prefix {
				out = append(out, querySuggestion{scope + text, hint})
			}
		}
		return out
	}
	if i := strings.IndexAny(prefix, ":=<>"); i >= 0 {
		key := strings.TrimSpace(prefix[:i])
		field, ok := condition.Lookup(key)
		if !ok {
			return nil
		}
		typed := strings.TrimLeft(prefix[i:], ":=<> ")
		lead := prefix[:len(prefix)-len(typed)]
		typed = strings.Trim(typed, `"`)
		var choices []querySuggestion
		for _, v := range field.Values {
			choices = append(choices, querySuggestion{v, ""})
		}
		if key == "request.host" || key == "client.app" {
			if a.views.sourceCounts == nil {
				a.views.sourceCounts = ui.NewSignal(struct{}{})
			}
			a.views.sourceCounts.Get()
			domains := a.domains
			if key == "client.app" {
				domains = a.clients
			}
			for _, d := range domains {
				choices = append(choices, querySuggestion{d.name, fmt.Sprint(d.n)})
			}
		}
		for _, hit := range a.fuzzyList(typed, "query-values-"+key, fmt.Sprint(choices), len(choices), func(i int) fuzzyListItem { return fuzzyListItem{label: choices[i].text} }, true) {
			v := choices[hit.index]
			if v.text != typed {
				out = append(out, querySuggestion{lead + queryValue(v.text), v.hint})
			}
		}
		return out
	}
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
	for _, scope := range []string{"response.header.", "request.header."} {
		if strings.HasPrefix(scope, lower) {
			out = append(out, querySuggestion{scope, fieldHints[scope]()})
		}
	}
	for _, hit := range a.fuzzyList(prefix, "condition-fields", "", len(condition.Fields), func(i int) fuzzyListItem { return fuzzyListItem{label: condition.Fields[i].Path} }, true) {
		f := condition.Fields[hit.index]
		path := f.Path
		if strings.HasSuffix(path, ".header.") && strings.HasPrefix(path, lower) {
			continue
		}
		hint := ""
		if label := fieldHints[path]; label != nil {
			hint = label()
		}
		switch {
		case strings.HasSuffix(path, "."):
		case f.Numeric || path == "request.host" || path == "request.method" || path == "request.path" || path == "request.scheme":
			path += " = "
		default:
			path += ":"
		}
		out = append(out, querySuggestion{path, hint})
	}
	return out
}
