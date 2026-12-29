package cli_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/cli"
	"github.com/baba983/vscroxy/internal/grpctest"
	"github.com/baba983/vscroxy/internal/ntlmtest"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/gorilla/websocket"
)

func write(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRunNativeCollectionAndPostman(t *testing.T) {
	for _, format := range []string{"native", "postman"} {
		t.Run(format, func(t *testing.T) {
			// Native Checks carry an expected error status. Postman exports
			// checks as scripts, not that native HTTP-failure policy.
			status := 200
			if format == "native" {
				status = 409
			}
			var hits atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Header.Get("Authorization") != "Bearer run-private-token" {
					http.Error(w, "missing inherited auth", 401)
					return
				}
				if r.URL.Path == "/login" {
					http.SetCookie(w, &http.Cookie{Name: "session", Value: "private-cookie", Path: "/"})
					fmt.Fprint(w, `{"id":37}`)
					return
				}
				cookie, err := r.Cookie("session")
				var body struct {
					Query     string `json:"query"`
					Variables struct {
						ID int64 `json:"id"`
					} `json:"variables"`
				}
				data, _ := io.ReadAll(r.Body)
				if err != nil || cookie.Value != "private-cookie" || json.Unmarshal(data, &body) != nil || body.Query != "query { item(id: 37) { id } }" || body.Variables.ID != 9007199254740993 || r.Header.Get("X-Row") != "row-value" {
					http.Error(w, "variables, cookie or GraphQL encoding changed", 400)
					return
				}
				w.WriteHeader(status)
				fmt.Fprint(w, `{"ok":true}`)
			}))
			defer upstream.Close()
			root := t.TempDir()
			requests := []request.Request{
				{ID: "login", Name: "Login", Collection: "Shop", Method: "GET", URL: "{{base}}/login", Auth: request.Auth{Type: request.AuthInherit}, Post: `pm.environment.set("id", pm.response.json().id); pm.globals.set("visited", "yes"); pm.collectionVariables.set("ready", "true");`},
				{ID: "query", Name: "Query", Collection: "Shop/Items", Method: "POST", URL: "{{base}}/graphql?secret={{token}}", Auth: request.Auth{Type: request.AuthInherit}, BodyMode: "GraphQL", GraphQL: request.GraphQLBody{Query: "query { item(id: {{id}}) { id } }", Variables: `{"id":9007199254740993}`}, Headers: "X-Row: {{row}}", Checks: request.Checks{Status: "409", JSON: "/ok = true"}, Pre: `pm.expect(pm.globals.get("visited")).to.equal("yes"); pm.expect(pm.collectionVariables.get("ready")).to.equal("true")`, Post: `console.log(pm.environment.get("token")); pm.test(pm.environment.get("token"), () => pm.expect(true).to.be.true); pm.execution.setNextRequest(null);`},
			}
			requests[1].Checks.Status = fmt.Sprint(status)
			folders := []request.Folder{{Path: "Shop", Auth: request.Auth{Type: "Bearer", Token: "{{token}}"}}}
			input := filepath.Join(root, "collections")
			inputs := map[string][]byte{}
			if format == "native" {
				inputs[filepath.Join(input, "Shop", "folder.json")] = write(t, filepath.Join(input, "Shop", "folder.json"), folders[0])
				for _, r := range requests {
					path := filepath.Join(input, filepath.FromSlash(r.Collection), r.Name+".request.json")
					inputs[path] = write(t, path, r)
				}
			} else {
				data, _, err := postman.WriteCollection("Shop", requests, folders)
				if err != nil {
					t.Fatal(err)
				}
				input = filepath.Join(root, "collection.json")
				if err := os.WriteFile(input, data, 0o600); err != nil {
					t.Fatal(err)
				}
				inputs[input] = data
			}
			env := filepath.Join(root, "env.json")
			inputs[env] = write(t, env, map[string]any{"active": "local", "environments": []any{map[string]any{"name": "local", "vars": map[string]string{"base": "http://wrong.invalid", "token": "shared"}, "current": map[string]string{"token": "run-private-token"}}}})
			data := filepath.Join(root, "rows.json")
			inputs[data] = write(t, data, []map[string]string{{"row": "row-value"}, {"row": "must-not-run"}})
			reportPath, junitPath := filepath.Join(root, "reports", "run.json"), filepath.Join(root, "reports", "run.xml")
			var out, errOut bytes.Buffer
			code := cli.Run(t.Context(), []string{"run", "--env", env, "--var", "base=" + upstream.URL, "--data", data, "--folder", "Shop", "--report-json", reportPath, "--report-junit", junitPath, input}, &out, &errOut)
			if code != 0 || hits.Load() != 2 || !strings.Contains(out.String(), "2 completed · 0 failed") {
				t.Fatalf("exit=%d hits=%d stdout=%s stderr=%s", code, hits.Load(), &out, &errOut)
			}
			jsonData, err := os.ReadFile(reportPath)
			if err != nil {
				t.Fatal(err)
			}
			var report runner.Report
			if err := json.Unmarshal(jsonData, &report); err != nil || report.Completed != 2 || report.Failed != 0 || !report.Stopped || report.Incomplete || report.Results[1].Status != status {
				t.Fatalf("report: %+v %v", report, err)
			}
			xmlData, _ := os.ReadFile(junitPath)
			var suite struct {
				Tests int `xml:"tests,attr"`
			}
			if xml.Unmarshal(xmlData, &suite) != nil || suite.Tests != 2 {
				t.Fatalf("JUnit: %s", xmlData)
			}
			for _, output := range []string{out.String(), errOut.String(), string(jsonData), string(xmlData)} {
				for _, secret := range []string{"run-private-token", "private-cookie", "9007199254740993"} {
					if strings.Contains(output, secret) {
						t.Errorf("default output leaked %q", secret)
					}
				}
			}
			for path, before := range inputs {
				after, _ := os.ReadFile(path)
				if !bytes.Equal(before, after) {
					t.Fatalf("input modified: %s", path)
				}
			}
		})
	}
}

func TestRunSetupHint(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"{{baseUrl}}/private?token=secret", "unresolved variable {{baseUrl}}"},
		{"{{private:secret}}/", "unresolved variable"},
		{"https://user:secret@bad host/private", "absolute HTTP"},
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, "first.request.json"), request.Request{Name: "First", Method: "GET", URL: tc.url})
		var output bytes.Buffer
		code := cli.Run(t.Context(), []string{"run", root}, &output, &output)
		if code != 1 || !strings.Contains(output.String(), tc.want) || strings.Contains(output.String(), "secret") || strings.Contains(output.String(), "private") {
			t.Errorf("exit=%d output=%s", code, &output)
		}
	}
}

func TestRunFailureBudgetAndSelection(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer upstream.Close()
	for _, tc := range []struct {
		name, script string
		flags        []string
		code, count  int
		incomplete   bool
	}{
		{"failure continues", `pm.test("failure",()=>pm.expect(false).to.be.true)`, nil, 1, 2, false},
		{"bail", `pm.test("failure",()=>pm.expect(false).to.be.true)`, []string{"--bail"}, 1, 1, false},
		{"loop budget", `pm.execution.setNextRequest("First")`, []string{"--max-steps", "3"}, 2, 3, true},
		{"exact budget", "", []string{"--max-steps", "2"}, 0, 2, false},
		{"unknown jump", `pm.execution.setNextRequest("does-not-exist")`, nil, 2, 1, true},
		{"skip", `pm.execution.skipRequest()`, nil, 0, 2, false},
		{"empty selection", "", []string{"--folder", "missing"}, 2, 0, false},
		{"zero iterations", "", []string{"--iterations", "0"}, 2, 0, false},
		{"negative delay", "", []string{"--delay-request", "-1s"}, 2, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "collections")
			r := request.Request{Name: "First", Method: "GET", URL: upstream.URL, Pre: tc.script}
			write(t, filepath.Join(input, "first.request.json"), r)
			write(t, filepath.Join(input, "last.request.json"), request.Request{Name: "Last", Method: "GET", URL: upstream.URL})
			output := filepath.Join(root, "run.json")
			args := append([]string{"run", "--report-json", output}, tc.flags...)
			var stdout, stderr bytes.Buffer
			code := cli.Run(t.Context(), append(args, input), &stdout, &stderr)
			if code != tc.code {
				t.Fatalf("exit=%d want=%d stdout=%s stderr=%s", code, tc.code, &stdout, &stderr)
			}
			if tc.count > 0 {
				data, _ := os.ReadFile(output)
				var report runner.Report
				if err := json.Unmarshal(data, &report); err != nil || report.Completed != tc.count || report.Incomplete != tc.incomplete {
					t.Fatalf("report=%s, err=%v", data, err)
				}
			}
		})
	}
}

// --delay-request waits once between the two attempts, not before the first.
// A slow machine stretches the gap, so the server records when each attempt
// arrives and the test checks the gap, not the whole run's elapsed time.
func TestRunDelayRequestSpacesAttempts(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
	}))
	defer upstream.Close()
	root := t.TempDir()
	input, output := filepath.Join(root, "collections"), filepath.Join(root, "run.json")
	write(t, filepath.Join(input, "first.request.json"), request.Request{Name: "First", Method: "GET", URL: upstream.URL})
	write(t, filepath.Join(input, "last.request.json"), request.Request{Name: "Last", Method: "GET", URL: upstream.URL})
	const delay = 400 * time.Millisecond
	var stdout, stderr bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "--report-json", output, "--delay-request", delay.String(), input}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &stdout, &stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 2 {
		t.Fatalf("server saw %d attempts, want 2", len(starts))
	}
	gap := starts[1].Sub(starts[0])
	if gap < delay {
		t.Fatalf("second attempt started %v after the first; want at least %v", gap, delay)
	}
	if gap > delay+5*time.Second {
		t.Fatalf("second attempt started %v after the first; want about %v", gap, delay)
	}
}

func TestRunCancellationAndDeadline(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprint(deadline), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if deadline {
				ctx, cancel = context.WithDeadline(t.Context(), time.Time{})
				defer cancel()
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !deadline {
					cancel()
				}
				<-r.Context().Done()
			}))
			defer upstream.Close()
			root := t.TempDir()
			input, output := filepath.Join(root, "collections"), filepath.Join(root, "run.json")
			write(t, filepath.Join(input, "one.request.json"), request.Request{Name: "Wait", Method: "GET", URL: upstream.URL})
			args := []string{"run", "--report-json", output}
			want, attempts := 130, 1
			if deadline {
				want, attempts = 124, 0
			}
			var stdout, stderr bytes.Buffer
			code := cli.Run(ctx, append(args, input), &stdout, &stderr)
			if code != want {
				t.Fatalf("exit=%d want=%d stdout=%s stderr=%s", code, want, &stdout, &stderr)
			}
			data, _ := os.ReadFile(output)
			var report runner.Report
			if json.Unmarshal(data, &report) != nil || !report.Incomplete || report.Completed != attempts || report.Failed != attempts {
				t.Fatalf("cancelled report=%s", data)
			}
		})
	}
}

func TestRunDoesNotOverwriteInputs(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "collections")
	path := filepath.Join(input, "one.request.json")
	before := write(t, path, request.Request{Name: "Never send", Method: "GET", URL: "http://127.0.0.1:1"})
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(input, alias); err != nil {
		t.Fatal(err)
	}
	for _, destination := range []string{path, filepath.Join(alias, "one.request.json"), filepath.Join(alias, "new", "report.json")} {
		var out bytes.Buffer
		if code := cli.Run(t.Context(), []string{"run", "--report-json", destination, input}, &out, &out); code != 2 || !strings.Contains(out.String(), "overlaps an input") {
			t.Fatalf("destination %s: exit=%d %s", destination, code, &out)
		}
	}
	after, _ := os.ReadFile(path)
	if !slices.Equal(before, after) {
		t.Fatal("input overwritten")
	}
}

func TestReportsProtectInputsBeforeSending(t *testing.T) {
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends.Add(1) }))
	defer server.Close()
	root := t.TempDir()
	t.Chdir(root)
	r := request.Request{Name: "Upload", Method: "POST", URL: server.URL, BodyMode: "Binary", BodyFile: "{{file}}"}
	write(t, "collection/upload.request.json", r)
	data, _, err := postman.WriteCollection("Demo", []request.Request{{Collection: "Demo", Name: "Ping", Method: "GET", URL: server.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, "addons/demo.js", "demo")
	write(t, "before.json", runner.LoadReport{Version: 1})
	write(t, "env.json", map[string]any{"globals": map[string]string{"file": "upload.bin"}})
	for file, body := range map[string]string{
		"demo.json": string(data), "rows.csv": "file\nupload.bin\n", "upload.bin": "input",
		"contract.yaml": "openapi: 3.0.3\ninfo: {title: Demo, version: 1.0.0}\npaths: {}\ncomponents:\n  schemas:\n    Item: {$ref: './item.yaml'}\n",
		"item.yaml":     "type: string\n",
	} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link("rows.csv", "alias.csv"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("demo.json", "alias.json"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"ab", "--report-json", "alias.json", "demo.json"},
		{"ab", "--b", "env.json", "--report-junit", "env.json", "demo.json"},
		{"load", "--max-attempts", "1", "--data", "rows.csv", "--report-json", "alias.csv", "demo.json"},
		{"load", "--max-attempts", "1", "--compare-before", "before.json", "--report-json", "before.json", "demo.json"},
		{"run", "--addons", "addons", "--report-json", "addons/demo.js", "demo.json"},
		{"run", "--mock", "demo.json", "--report-html", "demo.json", "collection"},
		{"run", "--contract", "contract.yaml", "--report-json", "item.yaml", "demo.json"},
		{"run", "--data", "rows.csv", "--report-json", filepath.Join(root, "upload.bin"), "collection"},
		{"ab", "--b", "env.json", "--report-json", "upload.bin", "collection"},
	} {
		dest := args[len(args)-2]
		before, err := os.ReadFile(dest)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		code := cli.Run(t.Context(), args, &out, &out)
		after, err := os.ReadFile(dest)
		if code != 2 || !strings.Contains(out.String(), "overlaps an input") || sends.Load() != 0 || err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%v: exit=%d sends=%d changed=%v output=%s", args, code, sends.Load(), !bytes.Equal(before, after), &out)
		}
	}
}

func TestRunLoadsAddons(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Sig") != "addon-ok/scoped-ok" {
			http.Error(w, "addon did not run", 400)
		}
	}))
	defer upstream.Close()
	root := t.TempDir()
	r := request.Request{ID: "one", Name: "One", Collection: "Shop", Method: "GET", URL: upstream.URL,
		Pre: `pm.request.headers.upsert("X-Sig", require("sig").value + "/" + require("@team/pkg").value)`, Checks: request.Checks{Status: "200"}}
	write(t, filepath.Join(root, "collections", "Shop", "One.request.json"), r)
	addons := filepath.Join(root, "addons")
	_ = os.MkdirAll(filepath.Join(addons, "@team"), 0o700)
	_ = os.WriteFile(filepath.Join(addons, "sig.js"), []byte(`module.exports = { value: "addon-ok" };`), 0o600)
	_ = os.WriteFile(filepath.Join(addons, "@team", "pkg.js"), []byte(`module.exports = { value: "scoped-ok" };`), 0o600)
	var out, errOut bytes.Buffer
	if code := cli.Run(t.Context(), []string{"run", "--addons", addons, filepath.Join(root, "collections")}, &out, &errOut); code != 0 {
		t.Fatalf("with addons: exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	out.Reset()
	if code := cli.Run(t.Context(), []string{"run", filepath.Join(root, "collections")}, &out, &errOut); code == 0 {
		t.Fatalf("without --addons the run passed: %s", &out)
	}
}

func TestRunRequestReachesOtherFolders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()
	root := t.TempDir()
	child := request.Request{ID: "child", Name: "Child", Method: "GET", URL: upstream.URL + "/child"}
	parent := request.Request{ID: "parent", Name: "Parent", Method: "GET", URL: upstream.URL + "/parent",
		Pre: `const res = await pm.execution.runRequest("child"); if (res.code !== 200) throw new Error("child " + res.code)`}
	write(t, filepath.Join(root, "collections", "Shop", "Parent.request.json"), parent)
	write(t, filepath.Join(root, "collections", "Other", "Child.request.json"), child)
	var out, errOut bytes.Buffer
	// Only Shop is selected; the child in Other is reached by its ID.
	if code := cli.Run(t.Context(), []string{"run", "--folder", "Shop", filepath.Join(root, "collections")}, &out, &errOut); code != 0 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
}

func TestRunNTLM(t *testing.T) {
	auth := &ntlmtest.Server{Username: "ann", Password: "s3" + "cret", Domain: "EXAMPLE"}
	upstream := httptest.NewUnstartedServer(auth)
	upstream.Config.ConnContext = auth.ConnContext
	upstream.Start()
	defer upstream.Close()
	root := t.TempDir()
	requests := []request.Request{{
		ID: "ntlm", Name: "NTLM", Collection: "Windows", Method: "GET", URL: "{{base}}/orders",
		Auth: request.Auth{Type: request.AuthNTLM, NTLM: request.NTLMAuth{Username: "ann", Password: "s3" + "cret", Domain: "EXAMPLE"}},
	}}
	data, _, err := postman.WriteCollection("Windows", requests, nil)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "collection.json")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "--var", "base=" + upstream.URL, input}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "1 completed · 0 failed") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	if auth.Connections() != 1 || len(auth.Requests()) != 3 {
		t.Errorf("connections=%d requests=%+v, want one connection with three steps", auth.Connections(), auth.Requests())
	}
}

func TestRunNativeGRPCCollection(t *testing.T) {
	endpoint, schema := grpctest.Echo(t)
	root := t.TempDir()
	input := filepath.Join(root, "collections")
	write(t, filepath.Join(input, "Shop", "Echo.request.json"), request.Request{
		ID: "echo", Name: "Echo", Collection: "Shop", Protocol: "gRPC", URL: endpoint, Body: `"hello"`,
		GRPC:    request.GRPCConfig{Schema: schema, Method: "/grpctest.Echo/Unary"},
		Headers: "x-token: " + grpctest.Token,
		Checks:  request.Checks{Headers: "Grpc-Status: 0", JSON: ` = "reply:hello"`},
	})
	reportPath := filepath.Join(root, "reports", "run.json")
	var out, errOut bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "--report-json", reportPath, input}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "1 completed · 0 failed") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report runner.Report
	if err := json.Unmarshal(data, &report); err != nil || report.Completed != 1 || report.Failed != 0 || report.Results[0].Status != 200 {
		t.Fatalf("report: %+v %v", report, err)
	}
}

// A Postman Collection v3 directory is YAML files, not a native library; -i
// selects one item the way --folder does.
func TestRunPostmanV3Directory(t *testing.T) {
	var gotPath, gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	input := filepath.Join("..", "postman", "testdata", "v3", "shop")
	var out, errOut bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "-i", "Shop API/Users", "--var", "baseUrl=" + upstream.URL, "--var", "token=run-token", input}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "1 completed · 0 failed") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	if gotPath != "/users/42" || gotAuth != "Bearer run-token" {
		t.Fatalf("path=%q auth=%q, want the v3 path variable and inherited auth", gotPath, gotAuth)
	}
}

func TestRunHTMLReportAndStateExports(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "private-cookie", Path: "/"})
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	root := t.TempDir()
	input := filepath.Join(root, "collections")
	write(t, filepath.Join(input, "One.request.json"), request.Request{
		ID: "one", Name: `<script>alert("name")</script>`, Method: "GET", URL: "{{base}}/login",
		Post: `pm.environment.set("session", "abc"); pm.globals.set("visit", "2"); pm.globals.unset("gone"); pm.globals.set("temp", "1"); pm.globals.unset("temp");`,
	})
	env := filepath.Join(root, "env.json")
	write(t, env, map[string]any{
		"active":       "local",
		"environments": []any{map[string]any{"name": "local", "vars": map[string]string{"base": "http://wrong.invalid", "keep": "yes"}}},
		"globals":      map[string]string{"gone": "initial", "keepg": "yes"},
	})
	htmlPath := filepath.Join(root, "reports", "run.html")
	envOut := filepath.Join(root, "out", "environment.json")
	globalsOut := filepath.Join(root, "out", "globals.json")
	jarOut := filepath.Join(root, "out", "cookies.json")
	var out, errOut bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "--env", env, "--var", "base=" + upstream.URL,
		"--report-html", htmlPath, "--export-environment", envOut, "--export-globals", globalsOut, "--export-cookie-jar", jarOut, input}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "1 completed · 0 failed") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	page, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "&lt;script&gt;") || strings.Contains(string(page), `<script>alert`) {
		t.Errorf("HTML report does not escape the request name: %s", page)
	}
	envData, _ := os.ReadFile(envOut)
	exported, err := postman.ReadEnvironment(envData)
	if err != nil || exported.Name != "local" || exported.Values["session"] != "abc" || exported.Values["keep"] != "yes" || exported.Values["base"] != upstream.URL {
		t.Fatalf("exported environment: %+v %v\n%s", exported, err, envData)
	}
	globalsData, _ := os.ReadFile(globalsOut)
	exportedGlobals, err := postman.ReadEnvironment(globalsData)
	if err != nil || exportedGlobals.Values["visit"] != "2" || exportedGlobals.Values["keepg"] != "yes" {
		t.Fatalf("exported globals: %+v %v\n%s", exportedGlobals, err, globalsData)
	}
	for _, removed := range []string{"gone", "temp"} {
		if _, ok := exportedGlobals.Values[removed]; ok {
			t.Errorf("exported globals kept unset %q", removed)
		}
	}
	jarData, _ := os.ReadFile(jarOut)
	var jar struct {
		Cookies []struct {
			Name     string `json:"name"`
			Value    string `json:"value"`
			Domain   string `json:"domain"`
			Path     string `json:"path"`
			HostOnly bool   `json:"hostOnly"`
			Session  bool   `json:"session"`
		} `json:"cookies"`
	}
	if err := json.Unmarshal(jarData, &jar); err != nil || len(jar.Cookies) != 1 {
		t.Fatalf("cookie jar: %+v %v\n%s", jar, err, jarData)
	}
	cookie := jar.Cookies[0]
	if cookie.Name != "session" || cookie.Value != "private-cookie" || cookie.Domain != "127.0.0.1" || cookie.Path != "/" || !cookie.HostOnly || !cookie.Session {
		t.Fatalf("cookie = %+v", cookie)
	}
}

// The CLI runs WebSocket saved messages and streaming gRPC calls, with their
// Checks and scripts, like the desktop Runner.
func TestRunLongLivedProtocols(t *testing.T) {
	endpoint, schema := grpctest.Echo(t)
	upgrader := websocket.Upgrader{}
	wsDone := make(chan struct{})
	wsConn := make(chan *websocket.Conn, 1)
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		wsConn <- conn
		defer conn.Close()
		defer close(wsDone)
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err := conn.WriteMessage(kind, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	}))
	defer func() {
		select {
		case conn := <-wsConn:
			_ = conn.Close()
		default:
		}
		ws.Close()
		select {
		case <-wsDone:
		case <-time.After(5 * time.Second):
			t.Error("the WebSocket echo handler did not return")
		}
	}()
	root := t.TempDir()
	input := filepath.Join(root, "collections")
	write(t, filepath.Join(input, "Chat.request.json"), request.Request{
		ID: "chat", Name: "Chat", Collection: "Streams", Protocol: "gRPC", URL: endpoint,
		GRPC:    request.GRPCConfig{Schema: schema, Method: "/grpctest.Echo/Chat", Messages: []string{`"a"`, `"b"`}},
		Headers: "x-token: " + grpctest.Token,
		Checks:  request.Checks{Headers: "Grpc-Status: 0\nGrpc-Received: 2"},
		Post:    `pm.test("two echoes", () => pm.expect(pm.response.json()).to.have.length(2))`,
	})
	write(t, filepath.Join(input, "Echo.request.json"), request.Request{
		ID: "echo", Name: "Echo", Collection: "Streams", Method: "GET", URL: "ws" + ws.URL[4:],
		WebSocket: request.WebSocketConfig{Messages: []request.WebSocketMessage{{Payload: "one"}, {Payload: "two"}}, WaitMS: 150},
		Checks:    request.Checks{Status: "101", JSON: `/0 = "echo:one"` + "\n" + `/1 = "echo:two"`},
	})
	reportPath := filepath.Join(root, "reports", "run.json")
	var out, errOut bytes.Buffer
	code := cli.Run(t.Context(), []string{"run", "--report-json", reportPath, input}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "2 completed · 0 failed") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &out, &errOut)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report runner.Report
	if err := json.Unmarshal(data, &report); err != nil || report.Completed != 2 || report.Failed != 0 {
		t.Fatalf("report: %+v %v", report, err)
	}
	statuses := map[string]int{}
	for _, attempt := range report.Results {
		statuses[attempt.Name] = attempt.Status
	}
	if statuses["Chat"] != 200 || statuses["Echo"] != 101 {
		t.Fatalf("statuses: %v", statuses)
	}
}

func TestVersionFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := cli.Run(t.Context(), []string{"--version"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "vscroxy-cli "+version.Number) {
		t.Fatalf("version output = %q", out.String())
	}
}
