package app

// Query syntax for the capture search field.
//
// The field holds free text, which matches a request's host and path as it
// always has, and key:value tokens that set the same conditions as the
// Filters dialog and the context menus. A token becomes a chip once
// whitespace follows it, or on Enter. Until then it is left out of the free
// text, so a half-typed token never empties the table by acting as a URL
// search. Only the keys below are syntax: "localhost:8080" is still text.

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/locales"
)

// queryKey is one key of the syntax and the condition it sets. check returns
// what is wrong with a value, or "" when the value is valid. A text key holds
// several conditions, one per token, in the text syntax of text_conditions.go;
// def is the operator a bare value takes.
type queryKey struct {
	name  string
	text  bool
	def   byte
	field func(queryFields) *string
	check func(string) string
}

// Chips read their own pane's fields. Edits go through the app's mirror
// after the pane has taken focus.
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

// queryKeys are in the order their chips show.
var queryKeys = []queryKey{
	{name: "app", text: true, def: '=', field: func(f queryFields) *string { return &f.triage.Client }},
	{name: "host", text: true, def: '=', field: func(f queryFields) *string { return &f.triage.Host }},
	{name: "endpoint", field: func(f queryFields) *string { return &f.triage.Endpoint }},
	{name: "folder", field: func(f queryFields) *string { return &f.triage.Folder }, check: checkFolder},
	{name: "ip", text: true, def: '=', field: func(f queryFields) *string { return &f.triage.IP }},
	{name: "query", text: true, def: '~', field: func(f queryFields) *string { return &f.triage.Query }},
	{name: "status", field: func(f queryFields) *string { return f.status }, check: checkStatus},
	{name: "method", field: func(f queryFields) *string { return &f.triage.Method }},
	{name: "operation", field: func(f queryFields) *string { return &f.triage.Operation }, check: checkOperation},
	{name: "duration", field: func(f queryFields) *string { return &f.triage.Duration }, check: checkNumber("duration", "ms")},
	{name: "size", field: func(f queryFields) *string { return &f.triage.Size }, check: checkNumber("size", "response bytes")},
	{name: "reqsize", field: func(f queryFields) *string { return &f.triage.RequestSize }, check: checkNumber("reqsize", "request bytes")},
	{name: "header", field: func(f queryFields) *string { return f.header }},
	{name: "body", field: func(f queryFields) *string { return f.body }},
	{name: "color", field: func(f queryFields) *string { return &f.triage.Color }},
	{name: "note", text: true, def: '~', field: func(f queryFields) *string { return &f.triage.Note }},
}

// queryKeyHint says what a key takes, for the suggestions the query bar lists.
func queryKeyHint(name string) string {
	switch name {
	case "app":
		return locales.QueryKeyApp()
	case "host":
		return locales.QueryKeyHost()
	case "endpoint":
		return locales.QueryKeyEndpoint()
	case "folder":
		return locales.QueryKeyFolder()
	case "ip":
		return locales.QueryKeyIP()
	case "query":
		return locales.QueryKeyQuery()
	case "status":
		return locales.QueryKeyStatus()
	case "method":
		return locales.QueryKeyMethod()
	case "operation":
		return locales.QueryKeyOperation()
	case "duration":
		return locales.QueryKeyDuration()
	case "size":
		return locales.QueryKeySize()
	case "reqsize":
		return locales.QueryKeyRequestSize()
	case "header":
		return locales.QueryKeyHeader()
	case "body":
		return locales.QueryKeyBody()
	case "color":
		return locales.QueryKeyColor()
	case "note":
		return locales.QueryKeyNote()
	}
	return ""
}

// slowQuery is what the bare word "slow" sets: the same 1 s threshold as the
// Duration column's highlight and the sidebar's Slow.
var slowQuery = fmt.Sprintf(">=%d", slowMillis)

// captureSearch compiles once per filter pass, never per row or into the
// rules' process-wide regexp cache. The field's free text is a substring
// match, unless it is written as a pattern: a text wrapped in slashes is a
// regular expression and one with * or ? is a wildcard, both over the whole
// host and path (including query) as the field's old pattern modes were.
// Chips are conditions, so they never end up in the pattern.
func (a *app) captureSearch() func(host, path string) bool {
	a.searchProblem = ""
	text := strings.TrimSpace(queryText(a.query))
	if text == "" {
		return func(string, string) bool { return true }
	}
	regex, wildcard := false, strings.ContainsAny(text, "*?")
	if len(text) > 1 && strings.HasPrefix(text, "/") && strings.HasSuffix(text, "/") {
		regex, wildcard, text = true, false, text[1:len(text)-1]
	}
	if !regex && !wildcard {
		needle := strings.ToLower(text)
		// A slash-free literal cannot span the host and a slash-prefixed path.
		separate := !strings.Contains(needle, "/")
		return func(host, path string) bool {
			if separate && strings.HasPrefix(path, "/") {
				return strings.Contains(strings.ToLower(host), needle) || strings.Contains(strings.ToLower(path), needle)
			}
			return strings.Contains(strings.ToLower(host+path), needle)
		}
	}
	var expr string
	switch {
	case len(text) > 4096:
		a.searchProblem = locales.SearchPatternsAreLimitedTo()
	case wildcard:
		expr = "(?is)^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(text)) + "$"
	default:
		expr = "(?i)" + text
	}
	if a.searchProblem == "" {
		re, err := regexp.Compile(expr)
		if err == nil {
			return func(host, path string) bool { return re.MatchString(host + path) }
		}
		a.searchProblem = locales.InvalidSearchPatternWith(err.Error())
	}
	return func(string, string) bool { return false }
}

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

func checkStatus(value string) string {
	for part := range strings.SplitSeq(value, ",") {
		if _, _, ok := statusBounds(part); !ok {
			return "status takes a code, class or range, such as 404, >=400, 4xx or 200-299"
		}
	}
	return ""
}

func checkNumber(name, unit string) func(string) string {
	return func(value string) string {
		if _, ok := numericCondition(0, value); !ok {
			return fmt.Sprintf("%s takes a number of %s, such as >=500", name, unit)
		}
		return ""
	}
}

// queryToken is one whitespace-separated part of the field, q[start:end]
// in bytes. key is "" for free text; done means whitespace follows it, so
// the user has finished it.
type queryToken struct {
	raw, key, value string
	start, end      int
	done            bool
}

// tokenizeQuery splits the field at whitespace outside double quotes, so
// app:"Google Chrome" is one token.
func tokenizeQuery(q string) []queryToken {
	var tokens []queryToken
	start, quoted := -1, false
	for i, r := range q + " " {
		space := r == ' ' || r == '\t' || r == '\n'
		switch {
		case start < 0 && !space:
			start, quoted = i, r == '"'
		case start >= 0 && r == '"' && i > start:
			quoted = !quoted
		case start >= 0 && space && !quoted:
			t := parseQueryToken(q[start:i], i < len(q))
			t.start, t.end = start, i
			tokens = append(tokens, t)
			start = -1
		}
	}
	if start >= 0 {
		// An unclosed quote runs to the end of the field.
		t := parseQueryToken(q[start:], false)
		t.start, t.end = start, len(q)
		tokens = append(tokens, t)
	}
	return tokens
}

func parseQueryToken(raw string, done bool) queryToken {
	t := queryToken{raw: raw, done: done}
	if len(raw) > 1 && strings.HasPrefix(raw, "/") && strings.HasSuffix(raw, "/") {
		return t // a regular expression, whatever it holds
	}
	if strings.EqualFold(raw, "slow") {
		t.key, t.value = "slow", slowQuery
		return t
	}
	key, value, ok := strings.Cut(raw, ":")
	if !ok || queryKeyNamed(strings.ToLower(key)) == nil {
		return t
	}
	t.key = strings.ToLower(key)
	t.value = strings.TrimSpace(strings.Trim(value, `"`))
	if t.key == "method" {
		t.value = strings.ToUpper(t.value)
	}
	return t
}

func queryKeyNamed(name string) *queryKey {
	if name == "slow" {
		name = "duration"
	}
	for i := range queryKeys {
		if queryKeys[i].name == name {
			return &queryKeys[i]
		}
	}
	return nil
}

// queryText is the field's free text, the part that searches host and path.
func queryText(q string) string {
	var words []string
	for _, t := range tokenizeQuery(q) {
		if t.key == "" {
			words = append(words, t.raw)
		}
	}
	return strings.Join(words, " ")
}

// commitQuery turns the finished tokens of the field into conditions, or
// every token when all is set (Enter). A token with an invalid value stays
// in the field and queryProblem says why. It reports whether a condition
// changed. A key that is already set is replaced: one key holds one value,
// and content fields use the Filters dialog's AND/OR combination.
func (a *app) commitQuery(all bool) bool {
	a.queryProblem = ""
	tokens := tokenizeQuery(a.query)
	var kept []string
	committed := false
	for _, t := range tokens {
		key := queryKeyNamed(t.key)
		if t.key == "" || !(t.done || all) || key == nil {
			kept = append(kept, t.raw)
			continue
		}
		if key.text {
			// A text key adds one condition, keeping the others on the field.
			// Its text is the token as written after the colon, so quotes and
			// operators such as ! or ^ survive.
			cond := t.raw[strings.IndexByte(t.raw, ':')+1:]
			_, problem := parseTextCondition(cond, key.def)
			field := key.field(a.queryFields())
			if problem != "" || field == nil {
				a.queryProblem = cmp.Or(a.queryProblem, problem)
				kept = append(kept, t.raw)
				continue
			}
			*field = addTextCondition(*field, cond)
			committed = true
			continue
		}
		problem := ""
		if t.value == "" {
			problem = locales.NeedsValueSuchAs(t.key, t.key+":…")
		} else if key.check != nil {
			problem = key.check(t.value)
		}
		field := key.field(a.queryFields())
		if problem != "" || field == nil {
			a.queryProblem = cmp.Or(a.queryProblem, problem)
			kept = append(kept, t.raw)
			continue
		}
		switch key.name {
		case "endpoint":
			a.filterTriage.Folder = ""
		case "folder":
			a.filterTriage.Endpoint = ""
		}
		*field = t.value
		committed = true
	}
	if !committed {
		return false
	}
	// Keep the space the user typed after the last token, so the next word
	// does not run into the free text before it.
	a.query = strings.Join(kept, " ")
	if a.query != "" && !all && tokens[len(tokens)-1].done {
		a.query += " "
	}
	a.views.capture(a)
	a.applyFilter()
	return true
}

// queryChip is a condition as the syntax writes it, for a chip a click turns
// back into text. It is "" for a condition the syntax has no key for.
func queryChip(key, value string) string {
	if key == "duration" && value == slowQuery {
		return "slow"
	}
	if strings.ContainsAny(value, " \t") {
		value = `"` + value + `"`
	}
	return key + ":" + value
}

// querySuggestion is one line of the query bar's autocomplete: the token it
// writes, and what it means.
type querySuggestion struct{ text, hint string }

// maxQuerySuggestions keeps the popup within the activity strip and the top
// rows of the table it covers.
const maxQuerySuggestions = 8

// queryTokenAt is where the token holding caret, in runes, starts and ends
// in q, in bytes, and how much of it is before the caret. Between tokens it
// is an empty token at the caret.
func queryTokenAt(q string, caret int) (start, end int, prefix string) {
	at := len(q)
	for i := range q {
		if caret == 0 {
			at = i
			break
		}
		caret--
	}
	for _, t := range tokenizeQuery(q) {
		if t.start <= at && at <= t.end {
			return t.start, t.end, q[t.start:at]
		}
	}
	return at, at, ""
}

// querySuggestions completes the token being typed: a key while it has no
// colon, then the values this capture holds for it. An empty token lists
// the keys only when the user asked for the list, by a click or Down
// (asked), not after each space typed.
func (a *app) querySuggestions(prefix string, asked bool) []querySuggestion {
	var out []querySuggestion
	key, typed, hasValue := strings.Cut(prefix, ":")
	if !hasValue {
		if prefix == "" && !asked {
			return nil
		}
		// Suggestions are IntelliSense, not a tree find: VS Code's
		// suggestModel.ts filters with fuzzyScore, so rank by the same
		// quick-open scorer the palette uses (fuzzyScorer.ts).
		// Hints explain the keys. Matching their translated prose can turn a
		// plain path search into a completion when the user presses Enter.
		for _, hit := range a.fuzzyList(prefix, "query-suggest-keys", "", len(queryKeys), func(i int) fuzzyListItem {
			return fuzzyListItem{label: queryKeys[i].name + ":"}
		}, true) {
			k := queryKeys[hit.index]
			out = append(out, querySuggestion{k.name + ":", queryKeyHint(k.name)})
		}
		if fuzzyTextMatches(prefix, "slow") && !strings.EqualFold(strings.Trim(prefix, `"`), "slow") {
			out = append(out, querySuggestion{"slow", "1 s or longer"})
		}
		return out
	}
	key = strings.ToLower(key)
	var values []querySuggestion
	switch key {
	case "status":
		values = []querySuggestion{{"2xx", "Success"}, {"3xx", "Redirect"}, {"4xx", "Client error"}, {"5xx", "Server error"}, {">=400", "Any error"}}
	case "host":
		for _, d := range a.domains {
			values = append(values, querySuggestion{d.name, fmt.Sprint(d.n)})
		}
	case "app":
		for _, d := range a.clients {
			values = append(values, querySuggestion{d.name, fmt.Sprint(d.n)})
		}
	case "method":
		seen := map[string]int{}
		for _, f := range a.flows {
			if f.method != "" {
				seen[f.method]++
			}
		}
		for _, m := range slices.Sorted(maps.Keys(seen)) {
			values = append(values, querySuggestion{m, fmt.Sprint(seen[m])})
		}
	}
	typed = strings.Trim(typed, `"`)
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.text
	}
	hits := a.fuzzyList(typed, "query-suggest-"+key, strings.Join(names, "\x00"), len(values), func(i int) fuzzyListItem {
		return fuzzyListItem{label: values[i].text, detail: values[i].hint}
	}, true)
	for _, hit := range hits {
		v := values[hit.index]
		if strings.EqualFold(v.text, typed) {
			// Already written: a space or Enter takes it.
			continue
		}
		out = append(out, querySuggestion{queryChip(key, v.text), v.hint})
	}
	return out
}

// completeQuery writes text in place of the token holding caret, in runes,
// and returns the field and where the caret goes, after it. A key keeps the
// caret on it for the value; anything else is a whole token, so a space
// follows it and commitQuery takes it.
func completeQuery(q string, caret int, text string) (string, int) {
	start, end, _ := queryTokenAt(q, caret)
	rest := q[end:]
	if !strings.HasSuffix(text, ":") {
		text += " "
		rest = strings.TrimLeft(rest, " \t")
	}
	q = q[:start] + text + rest
	return q, utf8.RuneCountInString(q[:start] + text)
}
