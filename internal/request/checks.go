package request

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"golang.org/x/net/http/httpguts"
)

// Checks stay declarative: sharing a case never imports executable scripts.
// JSON checks address scalar fields with RFC 6901 pointers, not body snapshots.
type Checks struct {
	Status  string `json:"status,omitempty"`
	Headers string `json:"headers,omitempty"`
	JSON    string `json:"json,omitempty"`
	// Snapshot compares the whole response body. Status and Headers above
	// still apply, so promoting an example fills all three.
	Snapshot *Snapshot `json:"snapshot,omitempty"`
}

type JSONCheck struct {
	pointer jsontext.Pointer
	want    jsontext.Value
}

func (r Checks) Parse() (int, http.Header, []JSONCheck, error) {
	if r.Snapshot != nil {
		if err := r.Snapshot.Validate(); err != nil {
			return 0, nil, nil, err
		}
	}
	status := 0
	if r.Status != "" {
		var err error
		status, err = strconv.Atoi(r.Status)
		if err != nil || status < 100 || status > 599 {
			return 0, nil, nil, errors.New("Expected status must be an HTTP code from 100 to 599, or empty.")
		}
	}
	headers := http.Header{}
	for i, line := range strings.Split(r.Headers, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return 0, nil, nil, fmt.Errorf("Header check line %d must be a valid Name: Value pair.", i+1)
		}
		headers.Add(name, value)
	}
	var checks []JSONCheck
	for i, line := range strings.Split(r.JSON, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		path, value, ok := strings.Cut(line, " = ")
		pointer, want := jsontext.Pointer(strings.TrimSpace(path)), jsontext.Value(strings.TrimSpace(value))
		if !ok || !pointer.IsValid() || !want.IsValid() || want.Kind() == '{' || want.Kind() == '[' {
			return 0, nil, nil, fmt.Errorf("JSON check line %d: use /field/path = a JSON string, number, boolean or null.", i+1)
		}
		checks = append(checks, JSONCheck{pointer, want})
	}
	return status, headers, checks, nil
}

func (r Checks) Evaluate(f capture.Flow) []TestResult {
	status, headers, checks, _ := r.Parse() // Validated before sending.
	var results []TestResult
	if status != 0 {
		results = append(results, TestResult{
			Name:     fmt.Sprintf("Status equals %d (received %d)", status, f.Status),
			Pass:     status == f.Status,
			Expected: strconv.Itoa(status),
			Actual:   strconv.Itoa(f.Status),
		})
	}
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		values := f.ResponseHeader.Values(name)
		actual := strings.Join(values, ", ")
		for _, want := range headers[name] {
			// Any repeated header may match; missing is not equal to empty.
			result := TestResult{
				Name:     "Header " + name + " equals expected value",
				Pass:     slices.Contains(values, want),
				Expected: want,
				Actual:   actual,
			}
			if len(values) == 0 {
				result.Error = "header not found"
			}
			results = append(results, result)
		}
	}
	complete := f.ResponseBodySize <= len(f.ResponseBody) && f.ResponseBodyError == ""
	for _, check := range checks {
		result := TestResult{
			Name:     "JSON " + string(check.pointer) + " equals expected value",
			Expected: string(check.want),
		}
		got, ok := jsonField(jsontext.Value(f.ResponseBody), check.pointer)
		switch {
		case !complete:
			result.Error = "response body was truncated"
		case !ok:
			result.Error = "field not found"
		default:
			result.Pass = equalJSONScalar(got, check.want)
			result.Actual = string(got)
			// A JSON check compares two values, so a failure can be read
			// side by side like a script's assertion.
			result.HasDiff = true
		}
		results = append(results, result)
	}
	if r.Snapshot != nil {
		mismatches := r.Snapshot.Evaluate(f.ResponseBody, complete)
		results = append(results, TestResult{Name: "Body matches snapshot", Pass: len(mismatches) == 0, Error: strings.Join(mismatches, "\n")})
	}
	return results
}

// Script writes the checks as a Postman test script, for an export: one
// pm.test per result Evaluate reports, under the same name. Numbers compare
// as JavaScript does, so past 2^53 two IDs Evaluate tells apart can pass.
func (r Checks) Script() (string, error) {
	status, headers, checks, err := r.Parse()
	if err != nil || status == 0 && len(headers) == 0 && len(checks) == 0 && r.Snapshot == nil {
		return "", err
	}
	quote := func(s string) string {
		b, _ := json.Marshal(s)
		return jsLiteral(b)
	}
	var b strings.Builder
	b.WriteString("// " + brand.DisplayName + " Checks\n(function () {\n")
	if status != 0 {
		fmt.Fprintf(&b, "\tpm.test(%s + pm.response.code + \")\", function () {\n\t\tpm.expect(pm.response.code).to.equal(%d);\n\t});\n",
			quote(fmt.Sprintf("Status equals %d (received ", status)), status)
	}
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		for _, want := range headers[name] {
			// Any repeated header may match; missing is not equal to empty.
			fmt.Fprintf(&b, "\tpm.test(%s, function () {\n\t\tpm.expect(pm.response.headers.all().some(function (h) { return h.key.toLowerCase() === %s && h.value === %s; }), %s).to.be.true;\n\t});\n",
				quote("Header "+name+" equals expected value"), quote(strings.ToLower(name)), quote(want), quote("a "+name+" header of "+want))
		}
	}
	if len(checks) > 0 {
		b.WriteString(`	// field walks a JSON Pointer's tokens into the response body.
	function field(tokens) {
		var value;
		try { value = JSON.parse(pm.response.text()); } catch (e) { return { found: false }; }
		for (var i = 0; i < tokens.length; i++) {
			var token = tokens[i];
			if (Array.isArray(value)) {
				if (!/^(0|[1-9][0-9]*)$/.test(token) || Number(token) >= value.length) return { found: false };
				value = value[Number(token)];
			} else if (value !== null && typeof value === "object" && Object.prototype.hasOwnProperty.call(value, token)) {
				value = value[token];
			} else {
				return { found: false };
			}
		}
		return { found: true, value: value };
	}
`)
		for _, check := range checks {
			tokens, _ := json.Marshal(slices.Collect(check.pointer.Tokens()))
			fmt.Fprintf(&b, "\tpm.test(%s, function () {\n\t\tvar got = field(%s);\n\t\tpm.expect(got.found, %s).to.be.true;\n\t\tpm.expect(got.value).to.equal(%s);\n\t});\n",
				quote("JSON "+string(check.pointer)+" equals expected value"), jsLiteral(tokens), quote(string(check.pointer)+" in the JSON body"), jsLiteral(check.want))
		}
	}
	if snapshot := r.Snapshot; snapshot != nil {
		writeSnapshotScript(&b, *snapshot, quote)
	}
	b.WriteString("})();")
	return b.String(), nil
}

// jsLiteral is JSON as a JavaScript literal: the same text, with the line
// separators JSON allows in strings escaped for older engines.
func jsLiteral(b []byte) string {
	return strings.NewReplacer("\u2028", `\u2028`, "\u2029", `\u2029`).Replace(string(b))
}

// MatchJSONScalar applies the same type and number comparisons as a JSON
// assertion. An invalid document is not evidence for an exclusion filter.
func MatchJSONScalar(raw jsontext.Value, pointer jsontext.Pointer, want jsontext.Value) (bool, error) {
	if !raw.IsValid() || !pointer.IsValid() || !want.IsValid() || want.Kind() == '{' || want.Kind() == '[' {
		return false, errors.New("invalid JSON document or scalar condition")
	}
	got, ok := lookupJSONField(raw, pointer)
	return ok && equalJSONScalar(got, want), nil
}

func jsonField(raw jsontext.Value, pointer jsontext.Pointer) (jsontext.Value, bool) {
	if !raw.IsValid() {
		return nil, false
	}
	return lookupJSONField(raw, pointer)
}

func lookupJSONField(raw jsontext.Value, pointer jsontext.Pointer) (jsontext.Value, bool) {
	for token := range pointer.Tokens() {
		switch raw.Kind() {
		case '{':
			var object map[string]jsontext.Value
			if json.Unmarshal(raw, &object) != nil {
				return nil, false
			}
			var ok bool
			raw, ok = object[token]
			if !ok {
				return nil, false
			}
		case '[':
			var array []jsontext.Value
			i, err := strconv.Atoi(token)
			if err != nil || strconv.Itoa(i) != token || json.Unmarshal(raw, &array) != nil || i < 0 || i >= len(array) {
				return nil, false
			}
			raw = array[i]
		default:
			return nil, false
		}
	}
	return raw, true
}

func equalJSONScalar(a, b jsontext.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	if a.Kind() == '0' {
		// Do not round large IDs to float64, nor confuse 42 with "42".
		for _, raw := range []jsontext.Value{a, b} {
			if len(raw) > 1024 {
				return false
			}
			if _, exp, ok := strings.Cut(strings.ToLower(string(raw)), "e"); ok {
				n, err := strconv.Atoi(exp)
				if err != nil || n < -10000 || n > 10000 {
					return false
				}
			}
		}
		x, ok := new(big.Rat).SetString(string(a))
		y, valid := new(big.Rat).SetString(string(b))
		return ok && valid && x.Cmp(y) == 0
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && x == y
}

// Only names travel with a case, never the active environment's values.
func (r Request) Variables() []string {
	var names []string
	texts := []string{r.Method, r.URL, r.Headers}
	if r.Protocol == "Socket.IO" {
		texts = append(texts, r.SocketIO.Namespace, r.SocketIO.Auth, r.SocketIO.Event, r.SocketIO.Attachments)
	}
	if r.Protocol == "MQTT" {
		texts = append(texts, r.MQTT.mqttStrings()...)
	}
	if r.Protocol == "MCP" {
		texts = append(texts, r.MCP.Command, r.MCP.Args, r.MCP.WorkingDir, r.MCP.Tool, r.MCP.ToolArgs,
			r.MCP.ResourceURI, r.MCP.Prompt, r.MCP.PromptArgs)
		for _, field := range r.MCP.Env {
			if !field.Disabled {
				texts = append(texts, field.Name, field.Value)
			}
		}
	}
	if r.Protocol == "Socket.IO" || r.BodyMode == "" || r.BodyMode == "Raw" {
		texts = append(texts, r.Body)
	} else if r.BodyMode == "None" {
		// No body is sent.
	} else if r.BodyMode == "Binary" {
		texts = append(texts, r.BodyFile)
	} else if r.BodyMode == "GraphQL" {
		texts = append(texts, r.GraphQL.Query, r.GraphQL.Variables)
	} else {
		for _, field := range r.Form {
			if !field.Disabled {
				texts = append(texts, field.Name, field.Value)
			}
		}
	}
	switch r.Auth.Type {
	case "Bearer":
		texts = append(texts, r.Auth.Token)
	case "Basic", AuthDigest:
		texts = append(texts, r.Auth.Username, r.Auth.Password)
	case AuthAWS:
		for _, f := range r.Auth.AWS.fields() {
			texts = append(texts, *f)
		}
	case AuthJWT:
		for _, f := range r.Auth.JWT.fields() {
			texts = append(texts, *f)
		}
	case AuthOAuth1:
		for _, f := range r.Auth.OAuth1.fields() {
			texts = append(texts, *f)
		}
	case AuthHawk:
		for _, f := range r.Auth.Hawk.fields() {
			texts = append(texts, *f)
		}
	case AuthEdgeGrid:
		for _, f := range r.Auth.EdgeGrid.fields() {
			texts = append(texts, *f)
		}
	case AuthASAP:
		for _, f := range r.Auth.ASAP.fields() {
			texts = append(texts, *f)
		}
	case AuthNTLM:
		for _, f := range r.Auth.NTLM.fields() {
			texts = append(texts, *f)
		}
	case "API key":
		texts = append(texts, r.Auth.Key, r.Auth.Value)
	}
	for _, text := range texts {
		for {
			_, rest, ok := strings.Cut(text, "{{")
			if !ok {
				break
			}
			name, tail, ok := strings.Cut(rest, "}}")
			if !ok {
				break
			}
			names = append(names, strings.TrimSpace(name))
			text = tail
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// writeSnapshotScript exports a whole-response snapshot as a pm.test. It
// mirrors Snapshot.Evaluate: structural JSON comparison, with learned paths
// skipped or checked by type.
func writeSnapshotScript(b *strings.Builder, snapshot Snapshot, quote func(string) string) {
	mode := snapshot.VaryMode
	if mode == "" {
		mode = SnapshotVaryIgnore
	}
	b.WriteString("\tpm.test(\"Body matches snapshot\", function () {\n")
	if _, ok := decodeSnapshotJSON(snapshot.Body); !ok {
		fmt.Fprintf(b, "\t\tpm.expect(pm.response.text()).to.eql(%s);\n\t});\n", quote(snapshot.Body))
		return
	}
	fmt.Fprintf(b, "\t\tvar want = JSON.parse(%s);\n", quote(snapshot.Body))
	b.WriteString(`		var got;
		try { got = JSON.parse(pm.response.text()); } catch (e) { pm.expect.fail("response is not JSON"); return; }
		var vary = {};
`)
	for _, path := range snapshot.Vary {
		fmt.Fprintf(b, "\t\tvary[%s] = %s;\n", quote(path), quote(mode))
	}
	b.WriteString(`		var kind = function (v) {
			if (v === null) return "null";
			if (Array.isArray(v)) return "array";
			return typeof v === "object" ? "object" : typeof v;
		};
		var token = function (s) { return s.replace(/~/g, "~0").replace(/\//g, "~1"); };
		var walk = function (w, g, p) {
			if (Object.prototype.hasOwnProperty.call(vary, p)) {
				if (vary[p] === "type" && kind(w) !== kind(g)) return [p + ": expected " + kind(w) + ", got " + kind(g)];
				return [];
			}
			var kw = kind(w), kg = kind(g), out = [];
			if (kw !== kg) return [p + ": expected " + kw + ", got " + kg];
			if (kw === "object") {
				var keys = Object.keys(w).sort(), all = Object.keys(g).sort(), i;
				for (i = 0; i < keys.length; i++) {
					if (!Object.prototype.hasOwnProperty.call(g, keys[i])) out.push(p + "/" + token(keys[i]) + ": missing from the response");
					else out = out.concat(walk(w[keys[i]], g[keys[i]], p + "/" + token(keys[i])));
				}
				for (i = 0; i < all.length; i++) if (!Object.prototype.hasOwnProperty.call(w, all[i])) out.push(p + "/" + token(all[i]) + ": unexpected field");
			} else if (kw === "array") {
				if (w.length !== g.length) out.push(p + ": expected " + w.length + " items, got " + g.length);
				for (var j = 0; j < Math.min(w.length, g.length); j++) out = out.concat(walk(w[j], g[j], p + "/" + j));
			} else if (w !== g) {
				out.push(p + ": value differs");
			}
			return out;
		};
		var problems = walk(want, got, "");
		pm.expect(problems, problems.join("\n")).to.eql([]);
	});
`)
}
