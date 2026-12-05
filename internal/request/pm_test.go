package request

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/vault"
)

// A Postman-style flow through the proxy: a pre-request script fetches a
// token with pm.sendRequest, edits the request through pm.request, and
// post-response tests use pm.response, pm.expect and the legacy globals.
func TestPostmanScriptsThroughTheProxy(t *testing.T) {
	var orders *http.Request
	var tokenBody, tokenType string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			b, _ := io.ReadAll(r.Body)
			tokenBody, tokenType = string(b), r.Header.Get("Content-Type")
			fmt.Fprint(w, `{"access_token":"t-123"}`)
		case "/orders":
			orders = r.Clone(t.Context())
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc", Path: "/"})
			w.Header().Set("Content-Type", "application/json")
			json.MarshalWrite(w, map[string]any{"local": r.Header.Get("X-Local"), "items": []int{1, 2}})
		}
	}))
	defer upstream.Close()
	jar, _ := cookiejar.New(nil)
	in := Context{
		Globals: map[string]string{"g": "1"},
		Folders: []Folder{{Path: "Shop", Variables: []Variable{{Name: "base", Initial: upstream.URL}},
			Pre: `pm.collectionVariables.set("seen", "yes"); pm.globals.unset("g")`}},
	}
	r := Request{Name: "List orders", Method: "GET", Collection: "Shop/Orders",
		URL: "{{base}}/orders?page=1", Headers: "Authorization: Bearer {{token}}",
		Pre: `const res = await pm.sendRequest({
	url: pm.variables.get("base") + "/token", method: "POST",
	header: {"Content-Type": "application/json"},
	body: {mode: "raw", raw: JSON.stringify({u: 1})},
});
pm.environment.set("token", res.json().access_token);
pm.variables.set("local", "L");
pm.request.headers.add({key: "X-Local", value: "{{local}}"});
pm.request.url.query.upsert("page", "2");
console.log("event", pm.info.eventName, pm.execution.location.join("/"), pm.globals.has("g"));`,
		Post: `pm.test("status is 200", () => pm.response.to.have.status(200));
pm.test("body", () => {
	pm.expect(pm.response.json()).to.have.property("local", "L");
	pm.expect(pm.response.json().items).to.eql([1, 2]);
});
pm.test("a failing one", () => pm.expect(pm.response.code).to.equal(404));
pm.test.skip("later");
pm.test("cookie", () => pm.expect(pm.cookies.get("session")).to.equal("abc"));
tests["legacy"] = responseCode.code === 200 && JSON.parse(responseBody).local === "L";
pm.response.to.not.be.error;
pm.collectionVariables.set("lastStatus", pm.response.code);`}
	out := r.Execute(t.Context(), testProxy(t), in, map[string]string{"keep": "env"}, jar)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if tokenBody != `{"u":1}` || tokenType != "application/json" {
		t.Errorf("token request body %q, type %q", tokenBody, tokenType)
	}
	if orders == nil {
		t.Fatal("the request was not sent")
	}
	if got := orders.Header.Get("Authorization"); got != "Bearer t-123" {
		t.Errorf("Authorization = %q: the environment value a pre-request script set must expand", got)
	}
	if got := orders.URL.RawQuery; got != "page=2" {
		t.Errorf("query = %q, want the upserted page=2 only", got)
	}
	type result struct {
		Name, Error   string
		Pass, Skipped bool
	}
	var tests []result
	for _, test := range out.Tests {
		tests = append(tests, result{test.Name, test.Error, test.Pass, test.Skipped})
	}
	want := []result{
		{Name: "status is 200", Pass: true},
		{Name: "body", Pass: true},
		{Name: "a failing one", Error: "expected 200 to equal 404"},
		{Name: "later", Pass: true, Skipped: true},
		{Name: "cookie", Pass: true},
		{Name: "legacy", Pass: true},
	}
	if !slices.Equal(tests, want) {
		t.Errorf("tests =\n%+v\nwant\n%+v", tests, want)
	}
	if out.Vars["token"] != "t-123" || out.Vars["keep"] != "env" {
		t.Errorf("environment after the run = %v", out.Vars)
	}
	if _, ok := out.Vars["local"]; ok || out.Locals["local"] != "L" {
		t.Errorf("pm.variables.set must stay local: vars %v, locals %v", out.Vars, out.Locals)
	}
	wantWrites := []Write{
		{Scope: "collection", Path: "Shop", Name: "seen", Value: "yes"},
		{Scope: "global", Name: "g", Unset: true},
		{Scope: "collection", Path: "Shop", Name: "lastStatus", Value: "200"},
	}
	if !slices.Equal(out.Writes, wantWrites) {
		t.Errorf("writes = %+v, want %+v", out.Writes, wantWrites)
	}
	if !slices.ContainsFunc(out.Console, func(m ConsoleMessage) bool {
		return m.Phase == "pre-request" && m.Text == "event prerequest Shop/Orders/List orders false"
	}) {
		t.Errorf("console = %+v", out.Console)
	}
	next := in.Apply(out.Writes, "Shop/Other")
	if _, ok := next.Globals["g"]; ok || in.Globals["g"] != "1" {
		t.Errorf("Apply globals = %v (original %v): it must remove g without mutating the original", next.Globals, in.Globals)
	}
	if got := next.Folders[0].Variables; len(got) != 3 || got[1] != (Variable{Name: "seen", Current: "yes", Local: true}) || got[2] != (Variable{Name: "lastStatus", Current: "200", Local: true}) {
		t.Errorf("Apply collection variables = %+v", got)
	}
	if other := in.Apply(out.Writes, "Elsewhere"); len(other.Folders[0].Variables) != 1 {
		t.Error("collection writes must not reach a request in another collection")
	}
}

func TestLodashThroughTheProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if string(body) != `{"ids":[7,3],"total":9}` || r.Header.Get("X-Label") != "order-7" {
			t.Errorf("sent body = %q, label = %q", body, r.Header.Get("X-Label"))
		}
		fmt.Fprint(w, `{"items":[{"id":7,"qty":2},{"id":3,"qty":6},{"id":7,"qty":1}]}`)
	}))
	defer upstream.Close()
	srv := testProxy(t)
	r := Request{Method: "POST", URL: upstream.URL, Pre: `
		const _ = require('lodash');
		pm.test('module caching and isolation', () => {
			pm.expect(_.VERSION).to.equal('4.18.1');
			pm.expect(require('lodash')).to.equal(_);
			pm.expect(pm.require('lodash')).to.equal(_);
			pm.expect(_.scriptMarker).to.equal(undefined);
			pm.expect(_.template('order-<%= id %>')({id: 7})).to.equal('order-7');
		});
		const items = [{id: 7, qty: 2}, {id: 3, qty: 6}, {id: 7, qty: 1}];
		pm.request.body.update(JSON.stringify({ids: _.map(_.uniqBy(items, 'id'), 'id'), total: _.sumBy(items, 'qty')}));
		pm.request.headers.upsert({key: 'X-Label', value: _.template('order-<%= id %>')({id: 7})});
		_.scriptMarker = true;
		_.templateSettings.interpolate = /{{([\s\S]+?)}}/g;
	`, Post: `
		const _ = require('lodash');
		pm.test('fresh module after pre-request', () => {
			pm.expect(_.scriptMarker).to.equal(undefined);
			pm.expect(_.template('order-<%= id %>')({id: 3})).to.equal('order-3');
		});
		pm.test('response utilities', () => {
			const items = _.get(pm.response.json(), 'items');
			pm.expect(_.chain(items).groupBy('id').mapValues(group => _.sumBy(group, 'qty')).value()).to.deep.equal({'7': 3, '3': 6});
			const copy = _.cloneDeep(items);
			copy[0].qty = 99;
			pm.expect(items[0].qty).to.equal(2);
			pm.expect(_.isEqual(_.merge({a: {x: 1}}, {a: {y: 2}}), {a: {x: 1, y: 2}})).to.equal(true);
			pm.expect(_.camelCase('order line-id')).to.equal('orderLineId');
		});
		pm.test('existing require and allowlist', () => {
			pm.expect(require('chai').expect).to.equal(pm.expect);
			['lodash/fp', 'https://example.com/lodash.js', 'left-pad'].forEach(name => {
				pm.expect(() => require(name)).to.throw();
			});
			// fs is Postman's empty browser shim; process and timers are the
			// browser globals bundled libraries expect.
			pm.expect(Object.keys(require('fs'))).to.deep.equal([]);
			pm.expect(typeof process).to.equal('object');
			pm.expect(process.browser).to.equal(true);
			pm.expect(typeof setTimeout).to.equal('function');
		});
		_.scriptMarker = true;
	`}
	for range 2 {
		out := r.Execute(t.Context(), srv, Context{}, nil, nil)
		if out.Err != nil {
			t.Fatalf("%s: %v", out.Stage, out.Err)
		}
		if len(out.Tests) != 4 {
			t.Fatalf("tests = %+v, want 4 results", out.Tests)
		}
		for _, result := range out.Tests {
			if !result.Pass {
				t.Errorf("%s: %s", result.Name, result.Error)
			}
		}
	}
}

func TestJSONSchemaAssertionsThroughTheProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/text" {
			fmt.Fprint(w, "not JSON")
			return
		}
		fmt.Fprint(w, `{"id":7,"items":[{"sku":"AB-12","quantity":2}],"email":"not-an-email"}`)
	}))
	defer upstream.Close()
	srv := testProxy(t)
	for _, tc := range []struct {
		name, path, script string
		pass               bool
		errors             []string
	}{
		{"nested reference", "/", `pm.response.to.have.jsonSchema({
			$schema: "http://json-schema.org/draft-07/schema#",
			type: "object", required: ["id", "items"],
			properties: {id: {type: "integer"}, items: {type: "array", minItems: 1, items: {$ref: "#/definitions/item"}}},
			definitions: {item: {type: "object", required: ["sku", "quantity"], additionalProperties: false,
				properties: {sku: {type: "string", pattern: "^[A-Z]{2}-[0-9]+$"}, quantity: {type: "integer", minimum: 1}}}}
		}).and.have.status(200)`, true, nil},
		{"all errors by default", "/", `pm.response.to.have.jsonSchema({type: "object", required: ["missing"], properties: {id: {type: "string"}}})`, false, []string{"missing", "should be string"}},
		{"first error option", "/", `pm.response.to.have.jsonSchema({type: "object", required: ["missing"], properties: {id: {type: "string"}}}, {allErrors: false})`, false, []string{"missing"}},
		{"negated mismatch", "/", `pm.response.to.not.have.jsonSchema({type: "array"})`, true, nil},
		{"negated match", "/", `pm.response.to.not.have.jsonSchema({type: "object"})`, false, []string{"expected data to not satisfy schema"}},
		{"format checked", "/", `pm.response.to.have.jsonSchema({properties: {email: {type: "string", format: "email"}}})`, false, []string{"email", "format"}},
		{"format option", "/", `pm.response.to.have.jsonSchema({properties: {email: {type: "string", format: "email"}}}, {format: false})`, true, nil},
		{"expect data", "/", `pm.expect(pm.response.json().items).to.have.jsonSchema({type: "array", items: {properties: {quantity: {enum: [2]}}}})`, true, nil},
		{"expect invalid data", "/", `pm.expect(pm.response.json().items).to.have.jsonSchema({type: "array", items: {properties: {quantity: {enum: [3]}}}})`, false, []string{"data[0].quantity", "allowed values"}},
		{"expect negation", "/", `pm.expect(7).to.not.have.jsonSchema({type: "string"})`, true, nil},
		{"coercion option", "/", `var data = {id: "7"}; pm.expect(data).to.have.jsonSchema({properties: {id: {type: "integer"}}}, {coerceTypes: true}); pm.expect(data.id).to.equal(7); pm.expect({id: "7"}).to.not.have.jsonSchema({properties: {id: {type: "integer"}}})`, true, nil},
		{"coercion off by default", "/", `pm.expect({id: "7"}).to.have.jsonSchema({properties: {id: {type: "integer"}}})`, false, []string{"id", "should be integer"}},
		{"registered reference", "/", `pm.response.to.have.jsonSchema({$ref: "https://schema.test/order"}, {schemas: [{$id: "https://schema.test/order", type: "object", required: ["id"]}]})`, true, nil},
		{"unresolved reference", "/", `pm.response.to.not.have.jsonSchema({$ref: "https://schema.test/missing"})`, false, []string{"can't resolve reference"}},
		{"invalid schema", "/", `pm.response.to.not.have.jsonSchema({type: "unknown"})`, false, []string{"schema is invalid"}},
		{"object schema required", "/", `pm.response.to.have.jsonSchema(true)`, false, []string{"to be an object"}},
		{"non JSON body", "/text", `pm.response.to.not.have.jsonSchema({type: "object"})`, false, []string{"response body is not JSON"}},
		{"async schema rejected", "/", `pm.response.to.have.jsonSchema({$async: true, type: "array"})`, false, []string{"Asynchronous JSON schemas are not supported"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Request{Method: "GET", URL: upstream.URL + tc.path,
				Post: "pm.test('schema', () => {" + tc.script + "}); pm.test('continues', () => pm.response.to.have.status(200));"}
			out := r.Execute(t.Context(), srv, Context{}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			if len(out.Tests) != 2 || !out.Tests[1].Pass {
				t.Fatalf("tests = %+v; want the schema result and a passing subsequent test", out.Tests)
			}
			got := out.Tests[0]
			if got.Pass != tc.pass {
				t.Errorf("pass = %v, want %v: %s", got.Pass, tc.pass, got.Error)
			}
			for _, fragment := range tc.errors {
				if !strings.Contains(got.Error, fragment) {
					t.Errorf("error = %q, want %q", got.Error, fragment)
				}
			}
			if tc.name == "first error option" && strings.Contains(got.Error, "should be string") {
				t.Errorf("allErrors: false collected the second error: %s", got.Error)
			}
		})
	}
}

func TestScriptControlsTheRun(t *testing.T) {
	var hits int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/slow" {
			time.Sleep(2100 * time.Millisecond)
		}
	}))
	defer upstream.Close()
	srv := testProxy(t)

	skip := Request{Method: "GET", URL: upstream.URL, Pre: `pm.execution.skipRequest()`, Post: `pm.test("never", () => {})`}
	out := skip.Execute(t.Context(), srv, Context{}, nil, nil)
	if !out.Skipped || out.Err != nil || hits != 0 || len(out.Tests) != 0 || out.Failed() || out.Outcome() != "Skipped by script" {
		t.Errorf("skipRequest: skipped %v, err %v, hits %d, tests %v", out.Skipped, out.Err, hits, out.Tests)
	}

	next := Request{Method: "GET", URL: upstream.URL, Post: `postman.setNextRequest("Checkout")`}
	if out := next.Execute(t.Context(), srv, Context{}, nil, nil); out.Next == nil || *out.Next != "Checkout" {
		t.Errorf("setNextRequest = %v", out.Next)
	}
	stop := Request{Method: "GET", URL: upstream.URL, Post: `pm.execution.setNextRequest(null)`}
	if out := stop.Execute(t.Context(), srv, Context{}, nil, nil); out.Next == nil || *out.Next != "" {
		t.Errorf("setNextRequest(null) = %v, want a stop", out.Next)
	}

	// Waiting on the network does not use up the script's CPU budget.
	slow := Request{Method: "GET", URL: upstream.URL, Pre: `await pm.sendRequest("` + upstream.URL + `/slow")`}
	if out := slow.Execute(t.Context(), srv, Context{}, nil, nil); out.Err != nil {
		t.Errorf("a slow pm.sendRequest: %s: %v", out.Stage, out.Err)
	}

	broken := Request{Method: "GET", URL: upstream.URL, Post: "pm.test(\"ok\", () => {})\nnotDefined()"}
	out = broken.Execute(t.Context(), srv, Context{}, nil, nil)
	if out.Err == nil || !strings.Contains(out.Err.Error(), "ReferenceError: notDefined is not defined") || !strings.Contains(out.Err.Error(), "post-response.js:2") {
		t.Errorf("error = %v, want the ReferenceError at line 2", out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Errorf("tests before the error = %+v, want them kept", out.Tests)
	}
}

func TestScriptsUseTheVaultOnlyWhenAllowed(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer upstream.Close()
	srv := testProxy(t)
	secrets := vault.Secrets{
		{Name: "here", Value: "h-secret", Domains: []string{"127.0.0.1"}},
		{Name: "there", Value: "t-secret", Domains: []string{"api.example.com"}},
	}
	script := `const v = await pm.vault.get("here");
pm.test("read", () => pm.expect(v).to.equal("h-secret"));
pm.test("missing", async () => pm.expect(await pm.vault.get("nope")).to.be.undefined);
pm.test("other host", async () => {
	let refused = false;
	try { await pm.vault.get("there") } catch (e) { refused = /not allowed/.test(e.message) }
	pm.expect(refused).to.be.true;
});
await pm.vault.set("new", "n-secret");
pm.test("own write", async () => pm.expect(await pm.vault.get("new")).to.equal("n-secret"));`
	r := Request{Method: "GET", URL: upstream.URL, Post: script}

	out := r.Execute(t.Context(), srv, Context{Vault: secrets.Lookup}, nil, nil)
	if out.Err == nil || !strings.Contains(out.Err.Error(), "may not use the vault") {
		t.Errorf("without permission: err = %v", out.Err)
	}
	out = r.Execute(t.Context(), srv, Context{Vault: secrets.Lookup, ScriptVault: true}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	for _, test := range out.Tests {
		if !test.Pass {
			t.Errorf("%s: %s", test.Name, test.Error)
		}
	}
	if len(out.Tests) != 4 || !slices.Equal(out.Writes, []Write{{Scope: "vault", Name: "new", Value: "n-secret"}}) {
		t.Errorf("tests %+v, writes %+v", out.Tests, out.Writes)
	}
	for _, m := range out.Console {
		if strings.Contains(m.Text, "secret") && m.Text != "pm.vault.set(new)" {
			t.Errorf("console leaks a secret: %q", m.Text)
		}
	}
}

// pm.response.cookies reads each Set-Cookie header's name and value, split at
// the first "=", and ignores the attributes.
func TestResponseCookiesReadSetCookie(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "Session=abc; Path=/; HttpOnly")
		w.Header().Add("Set-Cookie", "TOKEN=a=b; Max-Age=60")
	}))
	defer upstream.Close()
	out := Request{Method: "GET", URL: upstream.URL, Post: `pm.test("cookies", () => {
	pm.expect(pm.response.cookies.get("Session")).to.equal("abc");
	pm.expect(pm.response.cookies.get("TOKEN")).to.equal("a=b");
	pm.expect(pm.response.cookies.get("session")).to.equal(undefined);
	pm.expect(pm.response.cookies.has("Session", "abc")).to.equal(true);
	pm.expect(pm.response.cookies.has("Session", "Path")).to.equal(false);
	pm.expect(pm.response.cookies.has("missing")).to.equal(false);
	pm.expect(pm.response.cookies.toObject()).to.eql({Session: "abc", TOKEN: "a=b"});
})`}.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("tests = %+v", out.Tests)
	}
}

// pm.cookies keeps the names the server set, and get and has match them
// exactly as Postman does.
func TestCookiesKeepTheNamesTheServerSet(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "foo1=bar1; Path=/")
		w.Header().Add("Set-Cookie", "Foo2=bar2; Path=/")
	}))
	defer upstream.Close()
	jar, _ := cookiejar.New(nil)
	out := Request{Method: "GET", URL: upstream.URL, Post: `pm.test("cookies", () => {
	pm.expect(pm.cookies.toObject()).to.eql({foo1: "bar1", Foo2: "bar2"});
	pm.expect(pm.cookies.get("foo1")).to.equal("bar1");
	pm.expect(pm.cookies.get("Foo2")).to.equal("bar2");
	pm.expect(pm.cookies.get("Foo1")).to.equal(undefined);
	pm.expect(pm.cookies.has("foo1")).to.equal(true);
	pm.expect(pm.cookies.has("FOO1")).to.equal(false);
})`}.Execute(t.Context(), testProxy(t), Context{}, nil, jar)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("tests = %+v", out.Tests)
	}
}

// Variable scopes keep the value type a script sets for get and toObject,
// while replaceIn uses Postman's string form.
func TestVariableScopesKeepTypes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	r := Request{Method: "GET", URL: upstream.URL, Collection: "Shop/Orders", Pre: `
		pm.environment.set("n", 42);
		pm.environment.set("flag", true);
		pm.environment.set("obj", {a: [1, 2]});
		pm.variables.set("local", 7);
		pm.collectionVariables.set("cv", {x: 1});
		pm.globals.set("g", [1, 2, 3]);
		pm.variables.set("joined", pm.variables.replaceIn("{{n}}|{{obj}}|{{flag}}"));
	`, Post: `pm.test("types", () => {
		pm.expect(pm.environment.get("n")).to.equal(42);
		pm.expect(typeof pm.environment.get("n")).to.equal("number");
		pm.expect(pm.environment.get("flag")).to.equal(true);
		pm.expect(pm.environment.get("obj")).to.deep.equal({a: [1, 2]});
		pm.expect(pm.environment.toObject().n).to.equal(42);
		pm.expect(pm.variables.get("local")).to.equal(7);
		pm.expect(pm.variables.toObject().local).to.equal(7);
		pm.expect(pm.collectionVariables.get("cv")).to.deep.equal({x: 1});
		pm.expect(pm.collectionVariables.toObject().cv.x).to.equal(1);
		pm.expect(pm.globals.get("g")).to.deep.equal([1, 2, 3]);
		pm.expect(pm.globals.toObject().g[2]).to.equal(3);
		pm.expect(pm.variables.get("joined")).to.equal('42|{"a":[1,2]}|true');
	})`}
	out := r.Execute(t.Context(), testProxy(t), Context{Folders: []Folder{{Path: "Shop"}}}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("tests = %+v", out.Tests)
	}
	if out.TypedVars["n"] != int64(42) {
		t.Fatalf("typed environment n = %#v", out.TypedVars["n"])
	}
	if out.Vars["n"] != "42" {
		t.Fatalf("environment string form = %q, want 42", out.Vars["n"])
	}
}

// Transfer-Encoding is response framing, not a replayable request header.
// Scripts and the response Headers text still see what the server sent.
func TestTransferEncodingIsVisibleToScriptsAndHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "chunked")
	}))
	defer upstream.Close()
	out := Request{Method: "GET", URL: upstream.URL, Post: `pm.test("transfer encoding", () => {
	pm.expect(pm.response.headers.has("transfer-encoding")).to.equal(true);
	pm.expect(pm.response.headers.get("transfer-encoding")).to.equal("chunked");
})`}.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("tests = %+v", out.Tests)
	}
	if out.Response == nil || out.Response.ResponseHeader.Get("Transfer-Encoding") != "chunked" {
		t.Fatalf("response header = %v", out.Response)
	}
}

// pm.request.url has postman-collection's shape: host and path arrays, a
// port, hash, query PropertyList and the Url methods. Query edits still
// change the request that is sent.
func TestRequestURLHasPostmanShape(t *testing.T) {
	var sent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.URL.RequestURI()
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	r := Request{Method: "GET", URL: upstream.URL + "/one/two?x=1#frag", Pre: `
		pm.expect(pm.request.url.protocol).to.equal("http");
		pm.expect(pm.request.url.host).to.eql(["127", "0", "0", "1"]);
		pm.expect(pm.request.url.port).to.be.a("string");
		pm.expect(pm.request.url.path).to.eql(["one", "two"]);
		pm.expect(pm.request.url.hash).to.equal("frag");
		pm.expect(pm.request.url.query.get("x")).to.equal("1");
		pm.expect(pm.request.url.getHost()).to.equal("127.0.0.1");
		pm.expect(pm.request.url.getPath()).to.equal("/one/two");
		pm.expect(pm.request.url.getPathWithQuery()).to.equal("/one/two?x=1");
		pm.expect(pm.request.url.getQueryString()).to.equal("x=1");
		pm.expect(pm.request.url.getRemote()).to.equal(pm.request.url.getHost() + ":" + pm.request.url.port);
		pm.expect(pm.request.url.getRaw()).to.equal(pm.request.url.toString());
		pm.expect(_.get(pm.request, "url.path[1]")).to.equal("two");
		pm.request.url.query.upsert("x", "2");
	`}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if sent != "/one/two?x=2" {
		t.Fatalf("sent = %q, want the query edit", sent)
	}
}

// Legacy postman.getResponseHeader returns the last value of a repeated
// header, case-insensitively, and null when absent; getResponseCookie names
// the response cookie it finds.
func TestLegacyResponseHelpers(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Multi", "one")
		w.Header().Add("X-Multi", "two")
		w.Header().Add("Set-Cookie", "Session=abc; Path=/")
	}))
	defer upstream.Close()
	out := Request{Method: "GET", URL: upstream.URL, Post: `pm.test("legacy", () => {
	pm.expect(postman.getResponseHeader("x-multi")).to.equal("two");
	pm.expect(postman.getResponseHeader("missing")).to.equal(null);
	var cookie = postman.getResponseCookie("Session");
	pm.expect(cookie && cookie.name).to.equal("Session");
	pm.expect(cookie && cookie.value).to.equal("abc");
	pm.expect(postman.getResponseCookie("session")).to.equal(null);
})`}.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("tests = %+v", out.Tests)
	}
}

// pm.sendRequest accepts every header form Postman accepts: a HeaderList,
// an array, a "Key: value" string and a plain object.
func TestSendRequestAcceptsPostmanHeaderForms(t *testing.T) {
	for _, tc := range []struct {
		name, header, want string
	}{
		{"header list", "pm.request.headers", "from-request"},
		{"array", `[{key: "X-Form", value: "array"}, {key: "X-Skip", value: "no", disabled: true}]`, "array"},
		{"string", `"X-Form: string"`, "string"},
		{"object", `{"X-Form": "object"}`, "object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"header":%q}`, r.Header.Get("X-Form"))
			}))
			defer upstream.Close()
			req := Request{Method: "GET", URL: upstream.URL, Headers: "X-Form: from-request", Post: fmt.Sprintf(`
				pm.test("headers", function (done) {
					pm.sendRequest({url: pm.request.url, method: "GET", header: %s}, function (err, res) {
						pm.expect(err).to.be.null;
						pm.expect(res.code).to.equal(200);
						pm.expect(res.json().header).to.equal(%q);
						done();
					});
				});`, tc.header, tc.want)}
			out := req.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			if len(out.Tests) != 1 || !out.Tests[0].Pass {
				t.Fatalf("tests = %+v", out.Tests)
			}
		})
	}
}

// pm.request.auth shows the auth the request sends, including inherited auth,
// and a pre-request script's edits change what is sent.
func TestRequestAuthEditsReachTheSend(t *testing.T) {
	var sent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("Authorization")
	}))
	defer upstream.Close()
	srv := testProxy(t)
	folder := Context{Folders: []Folder{{Auth: Auth{Type: "Bearer", Token: "folder"}}}}

	inherited := Request{Method: "GET", URL: upstream.URL, Auth: Auth{Type: AuthInherit}, Pre: `
		pm.expect(pm.request.auth.type).to.equal("bearer");
		pm.expect(pm.request.auth.get("token")).to.equal("folder");
		pm.request.auth.set("token", "script");`}
	sent = "unset"
	if out := inherited.Execute(t.Context(), srv, folder, nil, nil); out.Err != nil || sent != "Bearer script" {
		t.Fatalf("inherited: err %v, sent %q", out.Err, sent)
	}

	basic := Request{Method: "GET", URL: upstream.URL, Auth: Auth{Type: "Bearer", Token: "own"}, Pre: `
		pm.request.auth.type = "basic";
		pm.request.auth.set("username", "ada");
		pm.request.auth.set("password", "pw");`}
	sent = "unset"
	if out := basic.Execute(t.Context(), srv, Context{}, nil, nil); out.Err != nil || sent != "Basic YWRhOnB3" {
		t.Fatalf("switch to basic: err %v, sent %q", out.Err, sent)
	}

	none := Request{Method: "GET", URL: upstream.URL, Auth: Auth{Type: "Bearer", Token: "own"}, Pre: `pm.request.auth.type = "noauth"`}
	sent = "unset"
	if out := none.Execute(t.Context(), srv, Context{}, nil, nil); out.Err != nil || sent != "" {
		t.Fatalf("noauth: err %v, sent %q", out.Err, sent)
	}

	unknown := Request{Method: "GET", URL: upstream.URL, Auth: Auth{Type: "Bearer"}, Pre: `pm.request.auth.get("nope")`}
	if out := unknown.Execute(t.Context(), srv, Context{}, nil, nil); out.Err == nil {
		t.Fatal("an unknown auth field must fail the script")
	}
	// A type without a token field must not accept a write that would be dropped.
	aws := Request{Method: "GET", URL: upstream.URL, Auth: Auth{Type: AuthAWS}, Pre: `
		pm.expect(pm.request.auth.type).to.equal("awsv4");
		pm.request.auth.set("token", "x");`}
	if out := aws.Execute(t.Context(), srv, Context{}, nil, nil); out.Stage != "Pre-request script failed" || out.Err == nil {
		t.Fatalf("aws field write: stage %q, err %v", out.Stage, out.Err)
	}
}

// removableJar is a cookie jar that also removes cookies, as the app's store
// does, keyed by host.
type removableJar struct{ hosts map[string][]*http.Cookie }

func (j *removableJar) Cookies(u *url.URL) []*http.Cookie { return j.hosts[u.Hostname()] }

func (j *removableJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.hosts[u.Hostname()] = append(j.hosts[u.Hostname()], cookies...)
}

func (j *removableJar) RemoveCookie(u *url.URL, name string) {
	var kept []*http.Cookie
	for _, c := range j.hosts[u.Hostname()] {
		if c.Name != name {
			kept = append(kept, c)
		}
	}
	j.hosts[u.Hostname()] = kept
}

func (j *removableJar) ClearDomain(u *url.URL) { delete(j.hosts, u.Hostname()) }

// pm.cookies.jar() reads and changes the send's jar for the URL a script names;
// another host's cookie of the same name is not touched.
func TestCookieJarScriptsReadAndChangeTheJar(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()
	jar := &removableJar{hosts: map[string][]*http.Cookie{
		"api.test":   {{Name: "stale", Value: "1"}, {Name: "keep", Value: "2"}},
		"other.test": {{Name: "stale", Value: "3"}},
	}}
	req := Request{Method: "GET", URL: upstream.URL, Post: `pm.test("jar", () => {
	const jar = pm.cookies.jar();
	const pairs = (url) => { let got; jar.getAll(url, (e, all) => { got = all.map(c => c.name + "=" + c.value).sort(); }); return got; };
	jar.set("https://api.test/", "token", "xyz");
	pm.expect(pairs("https://api.test/")).to.eql(["keep=2", "stale=1", "token=xyz"]);
	jar.get("https://api.test/", "token", (e, v) => pm.expect(v).to.equal("xyz"));
	jar.get("https://api.test/", "missing", (e, v) => pm.expect(v).to.equal(null));
	jar.unset("https://api.test/", "stale");
	pm.expect(pairs("https://api.test/")).to.eql(["keep=2", "token=xyz"]);
	jar.clear("https://other.test/");
	pm.expect(pairs("https://other.test/")).to.eql([]);
	pm.expect(pairs("https://api.test/")).to.eql(["keep=2", "token=xyz"]);
	jar.clear("https://api.test/");
	pm.expect(pairs("https://api.test/")).to.eql([]);
})`}
	if out := req.Execute(t.Context(), testProxy(t), Context{}, nil, jar); out.Err != nil || out.Failed() {
		t.Fatalf("%s: err %v, tests %+v", out.Stage, out.Err, out.Tests)
	}
}
