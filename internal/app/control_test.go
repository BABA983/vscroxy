package app

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/egoist/mygo/ui"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/control"
	"github.com/baba983/vscroxy/internal/grpctest"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
)

// Serialize the app like Window.Update does, but exercise the public wire
// contract through a real authenticated listener and client.
func desktopClient(t *testing.T, a *app) *control.Client {
	t.Helper()
	a.control = &desktopControl{jobs: map[string]*controlJob{}}
	var ui sync.Mutex
	path := filepath.Join(t.TempDir(), "desktop.json")
	server, err := control.Start(path, func(ctx context.Context, c control.Command) (any, error) {
		return a.dispatchControl(ctx, c, func(fn func()) {
			ui.Lock()
			defer ui.Unlock()
			fn()
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(); a.closeControl() })
	client, err := control.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func desktopCall(t *testing.T, client *control.Client, action string, params any) jsontext.Value {
	t.Helper()
	var value jsontext.Value
	if err := client.Call(t.Context(), action, params, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestDesktopControlQueriesRedactionAndPaging(t *testing.T) {
	a := &app{chosen: ui.NewSet[int](), requests: []savedRequest{{ID: "saved", Name: "Read", Collection: "Shop/Child", Method: "GET", URL: "http://user:password@example.com/items?token=query-secret#fragment", Headers: "Authorization: header-secret", Body: "body-secret"}}}
	a.flows = []flow{
		{id: 7, live: true, url: "http://user:password@example.com/items?token=query-secret#fragment", reqHeader: http.Header{"Authorization": {"header-secret"}}, reqBody: "\xff\x00body-secret", reqSize: 13, resBody: strings.Repeat("a", 64<<10) + "b", resSize: 64<<10 + 1},
		{id: 2, live: true}, {id: 9}, {id: 5, live: true},
	}
	client := desktopClient(t, a)
	for _, action := range []string{"requests.list", "requests.get", "flows.list", "flows.get", "conditions.fields"} {
		params := map[string]any{}
		if action == "requests.get" {
			params["id"] = "saved"
		} else if action == "flows.get" {
			params["id"] = 7
		}
		value := desktopCall(t, client, action, params)
		for _, secret := range []string{"password", "query-secret", "fragment", "header-secret", "body-secret"} {
			if strings.Contains(string(value), secret) {
				t.Fatalf("%s leaked %s: %s", action, secret, value)
			}
		}
	}
	var page struct {
		Items []struct {
			ID int `json:"id"`
		} `json:"items"`
		NextBefore int `json:"nextBefore"`
	}
	value := desktopCall(t, client, "flows.list", map[string]int{"limit": 2})
	if json.Unmarshal(value, &page) != nil || len(page.Items) != 2 || page.Items[0].ID != 7 || page.Items[1].ID != 5 || page.NextBefore != 5 {
		t.Fatalf("first page: %s", value)
	}
	value = desktopCall(t, client, "flows.list", map[string]int{"limit": 2, "before": 5})
	if json.Unmarshal(value, &page) != nil || len(page.Items) != 1 || page.Items[0].ID != 2 || page.NextBefore != 0 {
		t.Fatalf("second page: %s", value)
	}
	value = desktopCall(t, client, "flows.get", map[string]any{"id": 7, "details": true})
	var details struct {
		RequestBodyBase64     string `json:"requestBodyBase64"`
		ResponseBodyBase64    string `json:"responseBodyBase64"`
		ResponseBodyTruncated bool   `json:"responseBodyTruncated"`
	}
	if err := json.Unmarshal(value, &details); err != nil {
		t.Fatal(err)
	}
	requestBody, _ := base64.StdEncoding.DecodeString(details.RequestBodyBase64)
	responseBody, _ := base64.StdEncoding.DecodeString(details.ResponseBodyBase64)
	if string(requestBody) != "\xff\x00body-secret" || string(responseBody) != strings.Repeat("a", 64<<10) || !details.ResponseBodyTruncated {
		t.Fatal("binary preview lost bytes or truncation marker")
	}
	value = desktopCall(t, client, "collections.list", nil)
	var collections []string
	if json.Unmarshal(value, &collections) != nil || !slices.Equal(collections, []string{"Shop", "Shop/Child"}) {
		t.Fatalf("collections: %s", value)
	}
	for _, tc := range []struct {
		action string
		params any
	}{{"status", map[string]string{"path": "/etc/passwd"}}, {"unknown", nil}, {"requests.get", map[string]string{"id": "missing"}}, {"flows.get", map[string]int{"id": 9}}, {"flows.list", map[string]int{"limit": 201}}, {"capture.recording", map[string]bool{"enabled": false}}, {"capture.recording", map[string]bool{"confirm": true}}} {
		value := desktopCall(t, client, tc.action, tc.params)
		if !strings.Contains(string(value), `"error":`) {
			t.Fatalf("invalid %s accepted: %s", tc.action, value)
		}
	}
	value = desktopCall(t, client, "capture.recording", map[string]bool{"enabled": false, "confirm": true})
	if string(value) != `{"recording":false}` {
		t.Fatalf("explicit false was lost: %s", value)
	}
}

func TestDesktopControlRuleToggleRejectsStaleIdentityAndSaveFailure(t *testing.T) {
	a := &app{chosen: ui.NewSet[int](), rulesPath: filepath.Join(t.TempDir(), "rules.json"), rules: []capture.Rule{{Name: "Block", Type: capture.RuleBlock, Match: "example.com"}}}
	client := desktopClient(t, a)
	var rows []struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(desktopCall(t, client, "rules.list", nil), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("rules: %+v %v", rows, err)
	}
	params := map[string]any{"index": 0, "key": rows[0].Key, "enabled": false, "confirm": true}
	if value := desktopCall(t, client, "rules.set-enabled", params); string(value) != `{"enabled":false}` {
		t.Fatalf("toggle: %s", value)
	}
	data, err := os.ReadFile(a.rulesPath)
	if err != nil || !strings.Contains(string(data), `"disabled": true`) && !strings.Contains(string(data), `"disabled":true`) {
		t.Fatalf("not persisted: %s %v", data, err)
	}
	params["enabled"] = true
	if value := desktopCall(t, client, "rules.set-enabled", params); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("stale key accepted: %s", value)
	}
	// A scenario is switched by name; one that no rule names is refused.
	a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "a.test", Scenario: "Offline"}, a.rules[0]}
	for name, want := range map[string]string{"Offline": `{"scenario":"Offline"}`, "Missing": `"error":`} {
		if value := desktopCall(t, client, "rules.set-scenario", map[string]any{"scenario": name, "confirm": true}); !strings.Contains(string(value), want) || !a.rules[0].ScenarioActive && name == "Offline" {
			t.Fatalf("scenario %s: %s", name, value)
		}
	}
	if value := desktopCall(t, client, "rules.list", nil); !strings.Contains(string(value), `"scenarioActive":true`) {
		t.Fatalf("active scenario not listed: %s", value)
	}
	if value := desktopCall(t, client, "rules.set-scenario", map[string]any{"scenario": "", "confirm": true}); capture.ActiveScenario(a.rules) != "" {
		t.Fatalf("scenario left on: %s", value)
	}
	a.rules = a.rules[1:]
	// Even an idempotent toggle must not claim persistence succeeded when the
	// storage owner rejected it; exercise that through the same public action.
	a.rulesPath = ""
	params["key"], params["enabled"] = controlRuleKey(a.rules[0]), false
	if value := desktopCall(t, client, "rules.set-enabled", params); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("failed write accepted: %s", value)
	}
}

func waitControlRun(t *testing.T, client *control.Client, id string) runner.Report {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		var result struct {
			Done   bool          `json:"done"`
			Report runner.Report `json:"report"`
		}
		if err := client.Call(ctx, "runs.get", map[string]string{"id": id}, &result); err != nil {
			t.Fatal(err)
		}
		if result.Done {
			return result.Report
		}
	}
}

func TestDesktopControlCollectionRunSharesExecutionWithoutPersistingWrites(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-token" || r.URL.Path == "/two" && r.Header.Get("X-Chain") != "carried" {
			http.Error(w, "missing inherited context", 401)
			return
		}
		if r.URL.Path == "/one" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "cookie-secret", Path: "/"})
		} else if cookie, err := r.Cookie("session"); err != nil || cookie.Value != "cookie-secret" {
			http.Error(w, "missing cookie", 401)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	a := &app{chosen: ui.NewSet[int](), srv: requestProxy(t), activeEnv: "local", envs: []environment{{Name: "local", Vars: map[string]string{"token": "shared"}, Current: map[string]string{"token": "private-token"}}}, folders: []request.Folder{{Path: "Shop", Auth: request.Auth{Type: "Bearer", Token: "{{token}}"}}}}
	a.requests = []savedRequest{
		{ID: "one", Name: "One", Collection: "Shop", Method: "GET", URL: upstream.URL + "/one", Auth: request.Auth{Type: request.AuthInherit}, Post: `pm.environment.set("chain","carried"); pm.test(pm.environment.get("token"),()=>pm.expect(true).to.be.true);`},
		{ID: "two", Name: "Two", Collection: "Shop/Child", Method: "GET", URL: upstream.URL + "/two", Headers: "X-Chain: {{chain}}", Auth: request.Auth{Type: request.AuthInherit}, Checks: request.Checks{Status: "200"}},
		{ID: "excluded", Name: "Never", Collection: "Other", Method: "GET", URL: "http://must-not-run.invalid"},
	}
	client := desktopClient(t, a)
	var job struct {
		ID string `json:"id"`
	}
	value := desktopCall(t, client, "collection.run", map[string]any{"collection": "Shop", "iterations": 2, "confirm": true})
	if err := json.Unmarshal(value, &job); err != nil || job.ID == "" {
		t.Fatalf("start: %s %v", value, err)
	}
	report := waitControlRun(t, client, job.ID)
	if report.Completed != 4 || report.Failed != 0 || report.Incomplete || len(report.Results) != 4 || report.Results[1].ID != "two" || report.Results[3].Iteration != 2 {
		t.Fatalf("run: %+v", report)
	}
	data, _ := report.JSON()
	for _, secret := range []string{"private-token", "cookie-secret", "carried"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("report leaked %s", secret)
		}
	}
	if a.envs[0].Vars["chain"] != "" || a.envs[0].Current["token"] != "private-token" || a.runner.running || len(a.runner.rows) != 0 {
		t.Fatal("remote run modified desktop variables or Runner drafts")
	}
}

func TestDesktopControlRunCancellationAndBusyGuard(t *testing.T) {
	started := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer upstream.Close()
	a := &app{chosen: ui.NewSet[int](), srv: requestProxy(t), requests: []savedRequest{{ID: "wait", Name: "Wait", Method: "GET", URL: upstream.URL}}}
	client := desktopClient(t, a)
	params := map[string]any{"id": "wait", "confirm": true}
	var job struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(desktopCall(t, client, "request.run", params), &job); err != nil || job.ID == "" {
		t.Fatal("request did not start")
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("upstream never reached")
	}
	if value := desktopCall(t, client, "request.run", params); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("overlapping run accepted: %s", value)
	}
	desktopCall(t, client, "runs.cancel", map[string]any{"id": job.ID, "confirm": true})
	report := waitControlRun(t, client, job.ID)
	if !report.Incomplete || report.Problem != "cancelled" {
		t.Fatalf("cancellation became a passing run: %+v", report)
	}
}

func TestDesktopControlHARExportRedactionAndBinaryRoundTrip(t *testing.T) {
	body := "\xff\x00binary-secret"
	path := filepath.Join(t.TempDir(), "body")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{chosen: ui.NewSet[int](), flows: []flow{
		{id: 2, live: true, method: "POST", url: "http://user:password@example.com/upload?token=query-secret#fragment", status: 201,
			reqHeader:  http.Header{"Authorization": {"header-secret"}, "Content-Type": {"application/octet-stream"}},
			respHeader: http.Header{"Set-Cookie": {"cookie-secret"}, "Location": {"http://example.com/?key=redirect-secret"}, "Content-Encoding": {"dcz"}},
			reqBody:    body, reqSize: len(body), resBody: "preview", resFile: path, resSize: len(body), resBinary: true},
		{id: 7, live: true, method: "GET", url: "http://example.com/second", status: 204},
		{id: 9, live: false}, {id: 10, live: true, kind: "WebSocket"},
	}}
	client := desktopClient(t, a)
	params := map[string]any{"ids": []int{7, 2}}
	value := desktopCall(t, client, "flows.export-har", params)
	for _, secret := range []string{"password", "query-secret", "fragment", "header-secret", "cookie-secret", "redirect-secret", "binary-secret"} {
		if strings.Contains(string(value), secret) {
			t.Fatalf("redacted HAR leaked %s: %s", secret, value)
		}
	}
	var doc harFile
	if err := json.Unmarshal(value, &doc); err != nil || doc.Log.Version != "1.2" || len(doc.Log.Entries) != 2 || doc.Log.Entries[0].Request.URL != "http://example.com/second" || doc.Log.Entries[1].Request.PostData != nil || doc.Log.Entries[1].Response.Content.Text != "" || doc.Log.Entries[1].Response.Content.Comment != "" {
		t.Fatalf("redacted HAR or requested order incorrect: %s, %v", value, err)
	}
	params["details"] = true
	value = desktopCall(t, client, "flows.export-har", params)
	if err := json.Unmarshal(value, &doc); err != nil || len(doc.Log.Entries) != 2 {
		t.Fatalf("raw HAR: %s, %v", value, err)
	}
	e := doc.Log.Entries[1]
	if e.Request.URL != a.flows[0].url || e.Request.PostData == nil || e.Request.PostData.Encoding != "base64" || e.Response.Content.Encoding != "base64" || harBody(e.Response.Content) != body || harBody(harContent{Text: e.Request.PostData.Text, Encoding: e.Request.PostData.Encoding}) != body {
		t.Fatalf("raw binary bodies did not round trip: %+v", e)
	}
	if e.Response.Content.Comment != "Encoded with dcz; shown as received." {
		t.Fatalf("raw HAR lost the undecoded encoding: %+v", e.Response.Content)
	}
	if a.flows[0].reqHeader.Get("Authorization") != "header-secret" || a.flows[0].resFile != path {
		t.Fatal("export changed captured originals")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if value := desktopCall(t, client, "flows.export-har", params); !strings.Contains(string(value), `"error":`) || strings.Contains(string(value), path) {
		t.Fatalf("missing body silently exported or path disclosed: %s", value)
	}
	delete(params, "details")
	if value := desktopCall(t, client, "flows.export-har", params); strings.Contains(string(value), `"error":`) {
		t.Fatalf("redacted export tried to read missing body: %s", value)
	}
	for _, params := range []any{nil, map[string]any{"ids": []int{}}, map[string]any{"ids": []int{2, 2}}, map[string]any{"ids": []int{-1}}, map[string]any{"ids": []int{9}}, map[string]any{"ids": []int{2, 999}}, map[string]any{"ids": []int{10}}, map[string]any{"ids": []int{2}, "path": "/tmp/not-allowed"}} {
		if value := desktopCall(t, client, "flows.export-har", params); !strings.Contains(string(value), `"error":`) {
			t.Fatalf("invalid selection accepted: %s", value)
		}
	}
}

func TestDesktopControlHARExportRejectsPartialAndOversizedPayloads(t *testing.T) {
	a := &app{chosen: ui.NewSet[int](), flows: []flow{{id: 1, live: true, method: "POST", url: "http://example.com", status: 200}}}
	client := desktopClient(t, a)
	params := map[string]any{"ids": []int{1}, "details": true}
	// Exactly the aggregate limit fits. Neither a per-body check nor checking
	// only the preview length would reject the second, cumulatively larger case.
	a.flows[0].reqBody = strings.Repeat("a", controlHARBodyLimit-1)
	a.flows[0].resBody = "b"
	value := desktopCall(t, client, "flows.export-har", params)
	var doc harFile
	if err := json.Unmarshal(value, &doc); err != nil || len(doc.Log.Entries) != 1 || doc.Log.Entries[0].Request.PostData == nil || len(doc.Log.Entries[0].Request.PostData.Text) != controlHARBodyLimit-1 || doc.Log.Entries[0].Response.Content.Text != "b" {
		t.Fatalf("boundary export rejected: %s", value[:min(len(value), 200)])
	}
	a.flows[0].resBody = "bc"
	if value := desktopCall(t, client, "flows.export-har", params); !strings.Contains(string(value), `"error":`) {
		t.Fatal("aggregate body budget not enforced")
	}
	a.flows[0].reqBody, a.flows[0].resBody, a.flows[0].resSize = "", "short", 6
	if value := desktopCall(t, client, "flows.export-har", params); !strings.Contains(string(value), `"error":`) {
		t.Fatal("partial retained body exported as complete")
	}
	a.flows[0].resSize, a.flows[0].resError = 5, "private-error-contents"
	if value := desktopCall(t, client, "flows.export-har", params); !strings.Contains(string(value), `"error":`) || strings.Contains(string(value), "private-error-contents") {
		t.Fatalf("body error leaked or was ignored: %s", value)
	}
}

func TestDesktopControlRuleImportIsAtomicPersistentAndAppliesToTraffic(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }))
	defer upstream.Close()
	a := &app{chosen: ui.NewSet[int](), srv: requestProxy(t), rulesPath: filepath.Join(t.TempDir(), "rules.json"), rules: []capture.Rule{{Name: "Existing", Type: capture.RuleBlock, Match: "other.invalid"}}}
	a.ruleUI.open, a.ruleUI.index, a.ruleUI.draft.Name = true, 0, "Unsaved draft"
	client := desktopClient(t, a)
	if status := getThrough(t, a, upstream.URL); status != 201 {
		t.Fatalf("before import status=%d", status)
	}
	document, err := json.Marshal([]capture.Rule{{Name: "Imported", Type: capture.RuleBlock, Match: upstream.URL}})
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"document": string(document)}
	if value := desktopCall(t, client, "rules.import", params); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("unconfirmed import succeeded: %s", value)
	}
	params["confirm"] = true
	if value := desktopCall(t, client, "rules.import", params); string(value) != `{"imported":1,"total":2}` && string(value) != `{"total":2,"imported":1}` {
		t.Fatalf("import: %s", value)
	}
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(saved) != 2 || saved[0].Name != "Existing" || saved[1].Name != "Imported" || a.ruleUI.draft.Name != "Unsaved draft" || a.ruleUI.index != 0 {
		t.Fatalf("save or existing draft changed: %+v %v", saved, err)
	}
	if status := getThrough(t, a, upstream.URL); status != 403 {
		t.Fatalf("import did not affect subsequent traffic: status=%d", status)
	}
	original, err := os.ReadFile(a.rulesPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		`null`, `[]`, `{}`, `[null]`, `[{"type":"block","match":"ok"},{"type":"invalid","match":"bad"}]`,
		`[{"type":"block","match":"ok","typo":true}]`,
		`[{"type":"block","match":"secret-pattern[","matchMode":"regex"}]`,
		`[{"type":"block","match":"ok","when":[{"name":"X-Test","op":"equals","extra":"bad"}]}]`,
		`[{"type":"block","match":"ok","scenario":"A","scenarioActive":true},{"type":"block","match":"other","scenario":"B","scenarioActive":true}]`,
	} {
		params["document"] = invalid
		value := desktopCall(t, client, "rules.import", params)
		if !strings.Contains(string(value), `"error":`) || strings.Contains(string(value), "secret-pattern") {
			t.Fatalf("invalid batch accepted or disclosed: %s", value)
		}
		data, err := os.ReadFile(a.rulesPath)
		if err != nil || string(data) != string(original) || len(a.rules) != 2 {
			t.Fatal("rejected batch changed saved or active rules")
		}
	}
	// An external edit must not be overwritten or applied to the running proxy.
	if err := os.WriteFile(a.rulesPath, []byte("externally changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	params["document"] = string(document)
	if value := desktopCall(t, client, "rules.import", params); !strings.Contains(string(value), `"error":`) || len(a.rules) != 2 {
		t.Fatalf("failed save was applied: %s", value)
	}
	data, err := os.ReadFile(a.rulesPath)
	if err != nil || string(data) != "externally changed" {
		t.Fatal("external edit overwritten")
	}
}

func TestDesktopControlRuleEditsUseFingerprintsAndNormalize(t *testing.T) {
	a := &app{chosen: ui.NewSet[int](), rulesPath: filepath.Join(t.TempDir(), "rules.json"), rules: []capture.Rule{{Name: "Block", Type: capture.RuleBlock, Match: "example.com"}}}
	client := desktopClient(t, a)
	keyAt := func(index int) string {
		var rows []struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(desktopCall(t, client, "rules.list", nil), &rows); err != nil || len(rows) <= index {
			t.Fatalf("rules: %+v %v", rows, err)
		}
		return rows[index].Key
	}
	var created struct {
		Index int    `json:"index"`
		Key   string `json:"key"`
	}
	value := desktopCall(t, client, "rules.create", map[string]any{"rule": map[string]any{"type": "break", "match": " /api/login ", "method": "post", "scenario": "Login"}, "confirm": true})
	if err := json.Unmarshal(value, &created); err != nil || created.Index != 1 {
		t.Fatalf("create: %s %v", value, err)
	}
	// Breakpoints take no scenario, and methods and match text are trimmed.
	if got := a.rules[1]; got.Scenario != "" || got.Match != "/api/login" || got.Method != "POST" || got.ScenarioActive {
		t.Fatalf("created rule not normalized: %+v", got)
	}
	if value := desktopCall(t, client, "rules.update", map[string]any{"index": 1, "key": "stale", "rule": map[string]any{"type": "block", "match": "x.test"}, "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("stale key accepted: %s", value)
	}
	if value := desktopCall(t, client, "rules.create", map[string]any{"rule": map[string]any{"type": "unknown", "match": "x.test"}, "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("unknown type accepted: %s", value)
	}
	a.ruleUI.open = true
	if value := desktopCall(t, client, "rules.update", map[string]any{"index": 1, "key": keyAt(1), "rule": map[string]any{"type": "block", "match": "x.test"}, "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("update accepted under an open editor: %s", value)
	}
	a.ruleUI.open = false
	desktopCall(t, client, "rules.update", map[string]any{"index": 1, "key": created.Key, "rule": map[string]any{"type": "map_remote", "match": "api.example.com", "target": "https://other.test"}, "confirm": true})
	if a.rules[1].Type != capture.RuleMapRemote || a.rules[1].Target != "https://other.test" {
		t.Fatalf("update not applied: %+v", a.rules[1])
	}
	if value := desktopCall(t, client, "rules.delete", map[string]any{"index": 0, "key": "stale", "confirm": true}); !strings.Contains(string(value), `"error":`) || len(a.rules) != 2 {
		t.Fatalf("stale delete accepted: %s", value)
	}
	desktopCall(t, client, "rules.delete", map[string]any{"index": 0, "key": keyAt(0), "confirm": true})
	if len(a.rules) != 1 || a.rules[0].Type != capture.RuleMapRemote {
		t.Fatalf("delete left %+v", a.rules)
	}
	data, err := os.ReadFile(a.rulesPath)
	if err != nil || strings.Contains(string(data), `"block"`) || !strings.Contains(string(data), "other.test") {
		t.Fatalf("persisted rules: %s %v", data, err)
	}
	rule := capture.Rule{Type: capture.RuleRewrite, Target: "# agent rule\r\nwhen: request.host = example.com\r\nthen:\r\n  - set: {request.header.X-Debug: debug}\r\n"}
	desktopCall(t, client, "rules.create", map[string]any{"rule": rule, "confirm": true})
	var read struct {
		Document string `json:"document"`
	}
	if err := json.Unmarshal(desktopCall(t, client, "rules.get", map[string]any{"index": 1, "details": true}), &read); err != nil || read.Document != rule.Target {
		t.Fatal("unexpected YAML", err)
	}
	a.flows = []flow{{live: true, id: 42, url: "https://example.com/users"}}
	var result capture.RewriteResult
	if err := json.Unmarshal(desktopCall(t, client, "rules.preview", map[string]any{"id": 42, "document": rule.Target, "details": true}), &result); err != nil || result.Applied != 1 {
		t.Fatal(result, err)
	}
	rule.Target = "when: request.host = example.com\nthen:\n  - if: response.status >= 500\n    delay: 2s"
	desktopCall(t, client, "rules.update", map[string]any{"rule": rule, "index": 1, "key": keyAt(1), "confirm": true})
	if saved, err := capture.LoadRules(a.rulesPath); err != nil || len(saved) != 2 || saved[1].Target != rule.Target {
		t.Fatalf("rewrite update not persisted: %v", err)
	}
}

func TestControlConditionDiscovery(t *testing.T) {
	client := desktopClient(t, &app{})
	var rows []struct {
		Path      string   `json:"path"`
		Phase     string   `json:"phase"`
		Operators []string `json:"operators"`
	}
	if err := json.Unmarshal(desktopCall(t, client, "conditions.fields", nil), &rows); err != nil {
		t.Fatal(err)
	}
	phases := map[string]string{}
	for _, row := range rows {
		phases[row.Path] = row.Phase
		if slices.Contains(row.Operators, ">=") != slices.Contains([]string{"request.size", "response.size", "response.status", "duration"}, row.Path) {
			t.Errorf("incorrect comparisons for %s", row.Path)
		}
	}
	if phases["note"] != "capture" || phases["response.status"] != "response" || phases["request.json."] != "request" {
		t.Fatal("missing or incorrect field availability", phases)
	}
}

func TestControlSearchAndRewriteUseSameExchange(t *testing.T) {
	const doc = `when: request.size = 40 AND request.json.name = david AND client.ip = 127.0.0.1
then:
  - replace: {request.header.X-Mode: demo}`
	f := flow{live: true, id: 42, method: "POST", url: "https://example.com/users", host: "example.com", path: "/users",
		reqBody: `{"name":"david"}`, reqSize: 16, reqWire: 40, conn: conn{client: "127.0.0.1"},
		reqHeader: http.Header{"Content-Type": {"application/json"}, "Content-Encoding": {"gzip"}, "X-Mode": {"original"}}}
	a := &app{flows: []flow{f}}
	client := desktopClient(t, a)
	when, _, _ := strings.Cut(strings.TrimPrefix(doc, "when: "), "\n")
	page := desktopCall(t, client, "flows.list", map[string]string{"expression": when})
	if !strings.Contains(string(page), `"id":42`) {
		t.Fatal("search missed the decoded request with 40 bytes on the wire")
	}
	data := desktopCall(t, client, "rules.preview", map[string]any{"id": 42, "document": doc, "details": true})
	var result capture.RewriteResult
	if err := json.Unmarshal(data, &result); err != nil || result.Applied != 1 {
		t.Fatal("preview disagrees with search", err, result.Applied)
	}
	if f.reqHeader.Get("X-Mode") != "original" || strings.Contains(string(data), "original") {
		t.Fatal("preview changed or exposed the source header")
	}
}

func TestDesktopControlFlowFiltersMarksAndClear(t *testing.T) {
	at := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	a := &app{chosen: ui.NewSet[int](), flows: []flow{
		{id: 1, live: true, method: "GET", host: "api.example.com:443", status: 200, at: at},
		{id: 2, live: true, method: "POST", host: "api.example.com:443", status: 500, at: at.Add(time.Hour)},
		{id: 3, live: true, method: "GET", host: "other.test", status: 200, at: at.Add(2 * time.Hour)},
	}}
	client := desktopClient(t, a)
	ids := func(params map[string]any) []int {
		var page struct {
			Items []struct {
				ID int `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(desktopCall(t, client, "flows.list", params), &page); err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, item := range page.Items {
			got = append(got, item.ID)
		}
		return got
	}
	for _, tc := range []struct {
		name   string
		params map[string]any
		want   []int
	}{
		{"host ignores case and matches the hostname of host:port", map[string]any{"host": "API.example.com"}, []int{2, 1}},
		{"host with port and method", map[string]any{"host": "api.example.com:443", "method": "get"}, []int{1}},
		{"status", map[string]any{"status": 200}, []int{3, 1}},
		{"inclusive time window", map[string]any{"since": at.Add(time.Hour).Format(time.RFC3339Nano), "until": at.Add(time.Hour).Format(time.RFC3339)}, []int{2}},
	} {
		if got := ids(tc.params); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v; want %v", tc.name, got, tc.want)
		}
	}
	if value := desktopCall(t, client, "flows.annotate", map[string]any{"id": 1, "color": "Teal", "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("unknown color accepted: %s", value)
	}
	desktopCall(t, client, "flows.annotate", map[string]any{"id": 1, "color": "Blue", "note": "  checkout  ", "pinned": true, "confirm": true})
	if f := a.flows[0]; f.color != "Blue" || f.note != "checkout" || !f.pinned {
		t.Fatalf("annotation not applied: %+v", f)
	}
	desktopCall(t, client, "flows.clear", map[string]any{"confirm": true})
	if got := ids(nil); !slices.Equal(got, []int{1}) {
		t.Fatalf("clear kept %v; want only the pinned flow", got)
	}
}

func TestDesktopControlBreakpointsSSLAndSessions(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	a.bp = &capture.Breakpoint{ID: 7, Method: "GET", URL: "https://api.example.com/?token=secret-token"}
	a.bps = []capture.Breakpoint{{ID: 8, Phase: capture.PhaseResponse, Method: "POST", URL: "https://api.example.com/queued"}}
	client := desktopClient(t, a)
	list := string(desktopCall(t, client, "breakpoints.list", nil))
	if strings.Contains(list, "secret-token") || !strings.Contains(list, `"current":true`) || !strings.Contains(list, `"phase":"response"`) {
		t.Fatalf("breakpoints.list = %s", list)
	}
	if value := desktopCall(t, client, "breakpoints.resolve", map[string]any{"id": 8, "outcome": "continue", "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("queued breakpoint resolved: %s", value)
	}
	desktopCall(t, client, "breakpoints.resolve", map[string]any{"id": 7, "outcome": "abort", "confirm": true})
	if a.bp != nil {
		t.Fatal("abort left the breakpoint on screen")
	}

	desktopCall(t, client, "ssl.update", map[string]any{"domains": []string{"API.example.com", "*.internal.test"}, "confirm": true})
	if value := desktopCall(t, client, "ssl.update", map[string]any{"domains": []string{"https://x.test"}, "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("URL accepted as a domain: %s", value)
	}
	ssl := string(desktopCall(t, client, "ssl.get", nil))
	if !strings.Contains(ssl, `"hosts":["api.example.com","*.internal.test"]`) || !strings.Contains(ssl, `"all":false`) {
		t.Fatalf("ssl.get = %s", ssl)
	}
	desktopCall(t, client, "ssl.update", map[string]any{"all": true, "confirm": true})
	if ssl := string(desktopCall(t, client, "ssl.get", nil)); !strings.Contains(ssl, `"all":true`) || !strings.Contains(ssl, `"*.internal.test"`) {
		t.Fatalf("all did not keep domains: %s", ssl)
	}

	if value := desktopCall(t, client, "sessions.open", map[string]any{"key": "missing", "confirm": true}); !strings.Contains(string(value), `"error":`) {
		t.Fatalf("missing session opened: %s", value)
	}
	var saved struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(desktopCall(t, client, "sessions.save", map[string]any{"confirm": true}), &saved); err != nil || saved.Key == "" {
		t.Fatalf("save: %+v %v", saved, err)
	}
	if list := string(desktopCall(t, client, "sessions.list", nil)); !strings.Contains(list, saved.Key) {
		t.Fatalf("saved session not listed: %s", list)
	}
	if value := desktopCall(t, client, "sessions.open", map[string]any{"key": saved.Key, "confirm": true}); string(value) != `{"opened":true}` {
		t.Fatalf("open: %s", value)
	}
}

// status gives the terminal wrapper the live capture address and the public
// certificate paths, never the bearer token.
func TestControlStatusReportsCaptureAddressAndCACertificate(t *testing.T) {
	dir := t.TempDir()
	srv, err := capture.New("127.0.0.1:0", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	a := workspaceApp()
	a.srv = srv
	a.caPath = filepath.Join(dir, "vscroxy-ca-cert.pem")
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.localControl = true
	client := desktopClient(t, a)
	value := desktopCall(t, client, "status", nil)
	var status struct {
		ProxyRunning bool   `json:"proxyRunning"`
		ProxyAddr    string `json:"proxyAddr"`
		CAPath       string `json:"caPath"`
		BundlePath   string `json:"bundlePath"`
	}
	if err := json.Unmarshal(value, &status); err != nil {
		t.Fatal(err)
	}
	if !status.ProxyRunning || status.ProxyAddr != srv.Addr() {
		t.Fatalf("status capture = %+v, want %q", status, srv.Addr())
	}
	if status.CAPath != a.caPath {
		t.Fatalf("status caPath = %q, want %q", status.CAPath, a.caPath)
	}
	if want := filepath.Join(dir, "client-ca-bundle.pem"); status.BundlePath != want {
		t.Fatalf("status bundlePath = %q, want %q", status.BundlePath, want)
	}
	if strings.Contains(string(value), "token") {
		t.Fatalf("status leaked a token field: %s", value)
	}
	if a.controlLastUsed.IsZero() {
		t.Fatal("an authenticated status call did not record its time")
	}
}

func TestLocalControlSettingStartsAndStopsEndpoint(t *testing.T) {
	dir := t.TempDir()
	a := &app{chosen: ui.NewSet[int](), controlPath: filepath.Join(dir, "control.json"), settingsPath: filepath.Join(dir, "settings.json")}
	a.setLocalControl(true)
	if !a.controlRunning() {
		t.Fatal("switch on did not start the endpoint")
	}
	if _, err := control.Load(a.controlPath); err != nil {
		t.Fatalf("discovery file: %v", err)
	}
	if saved, err := loadSettings(a.settingsPath); err != nil || !saved.LocalControl {
		t.Fatalf("choice not saved: %+v %v", saved, err)
	}
	if bundle, _ := a.exportConfig(); bundle.Settings == nil || bundle.Settings.LocalControl {
		t.Fatal("exported configuration carries this computer's automation choice")
	}
	a.setLocalControl(false)
	if a.controlRunning() {
		t.Fatal("switch off left the endpoint running")
	}
	if _, err := os.Stat(a.controlPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("discovery file survived: %v", err)
	}
	if saved, err := loadSettings(a.settingsPath); err != nil || saved.LocalControl {
		t.Fatalf("off not saved: %+v %v", saved, err)
	}
}

func TestControlMocksStartServeAndStop(t *testing.T) {
	_, schema := grpctest.Echo(t)
	a := workspaceApp()
	a.requests = []savedRequest{
		{ID: "one", Name: "One", Collection: "Shop", Method: "GET", URL: "http://api.test/x",
			Examples: []request.Example{{ID: "ok", Name: "ok", Request: request.ExampleRequest{Method: "GET", URL: "http://api.test/x"}, Status: 200, Body: "mocked"}}},
		{ID: "echo", Name: "Echo", Collection: "Shop", Protocol: "gRPC", URL: "http://unused",
			GRPC:     request.GRPCConfig{Schema: schema, Method: "/grpctest.Echo/Unary"},
			Examples: []request.Example{{ID: "grpc", Name: "grpc", Status: 200, Body: `"grpc-mocked"`}}},
	}
	client := desktopClient(t, a)
	start := desktopCall(t, client, "mock.start", map[string]any{"collection": "Shop", "confirm": true, "rateLimit": 5, "errorRate": 0})
	var running mockSummary
	if err := json.Unmarshal(start, &running); err != nil || running.URL == "" || running.GRPCURL == "" || running.RateLimit != 5 {
		t.Fatalf("start = %s, %v", start, err)
	}
	resp, err := http.Get(running.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "mocked" {
		t.Fatalf("mock answered %d %q", resp.StatusCode, body)
	}
	grpc := request.Request{Protocol: "gRPC", URL: running.GRPCURL, Body: `"hello"`,
		GRPC: request.GRPCConfig{Schema: schema, Method: "/grpctest.Echo/Unary"}}.Execute(t.Context(), nil, request.Context{}, nil, nil)
	if grpc.Err != nil || grpc.Response == nil || !strings.Contains(grpc.Response.ResponseBody, "grpc-mocked") {
		t.Fatalf("gRPC mock: %+v err=%v", grpc.Response, grpc.Err)
	}
	list := desktopCall(t, client, "mock.get", map[string]any{})
	var mocks struct {
		Mocks []mockSummary `json:"mocks"`
	}
	if err := json.Unmarshal(list, &mocks); err != nil || len(mocks.Mocks) != 1 || mocks.Mocks[0].Collection != "Shop" {
		t.Fatalf("get = %s, %v", list, err)
	}
	if stop := desktopCall(t, client, "mock.stop", map[string]any{"collection": "Shop", "confirm": true}); !strings.Contains(string(stop), "true") {
		t.Fatalf("stop = %s", stop)
	}
	if _, err := http.Get(running.URL + "/x"); err == nil {
		t.Fatal("mock still answers after stop")
	}
	// A start without confirmation is refused and creates nothing.
	if _, err := a.controlMocks(control.Command{Action: "mock.start", Params: jsontext.Value(`{"collection":"Shop"}`)}); err == nil {
		t.Fatal("unconfirmed start accepted")
	}
}

func TestControlOpenAPILintAndSync(t *testing.T) {
	a := workspaceApp()
	a.requests = []savedRequest{{ID: "one", Name: "List", Collection: "Shop", Method: "GET", URL: "http://api.test/items"}}
	source := `{"openapi":"3.0.3","info":{"title":"Shop","version":"1"},"paths":{` +
		`"/items":{"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"type":"object"}}}}}}},` +
		`"/orders":{"post":{"responses":{"201":{"description":"created"}}}}}}`
	a.addAPI(apiSpec{Source: source, Collection: "Shop"}, true)
	id := a.activeAPI().spec.ID
	client := desktopClient(t, a)
	lint := desktopCall(t, client, "openapi.lint", map[string]any{"id": id})
	if !strings.Contains(string(lint), "operation-id-missing") {
		t.Fatalf("lint = %s", lint)
	}
	dry := desktopCall(t, client, "openapi.sync", map[string]any{"id": id, "direction": "to-collection"})
	if !strings.Contains(string(dry), `"added":1`) || len(a.requests) != 1 {
		t.Fatalf("dry run = %s, requests = %d", dry, len(a.requests))
	}
	applied := desktopCall(t, client, "openapi.sync", map[string]any{"id": id, "direction": "to-collection", "write": true, "confirm": true})
	if !strings.Contains(string(applied), `"written":true`) || len(a.requests) != 2 {
		t.Fatalf("apply = %s, requests = %d", applied, len(a.requests))
	}
}
