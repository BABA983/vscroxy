package request

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
)

func TestPreRequestScriptChangesTheRequest(t *testing.T) {
	req := &Prepared{
		Method: "GET",
		URL:    "http://127.0.0.1:8099/page.html",
		Header: http.Header{},
	}
	run := &scriptRun{vars: map[string]string{"token": "abc"}}
	src := `
		pm.request.method = "POST"
		pm.request.body.raw = JSON.stringify({name: "vscroxy"})
		pm.request.headers.upsert("Authorization", "Bearer " + pm.variables.get("token"))
		pm.request.headers.upsert("X-Drop", "1")
		pm.request.headers.remove("X-Drop")
		pm.environment.set("last", pm.request.url.toString())
		console.log("ready")
	`
	if err := runScript(src, run, map[string]any{"req": req}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if got, want := req.Get("Authorization"), "Bearer abc"; got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
	if got := req.Get("X-Drop"); got != "" {
		t.Errorf("X-Drop = %q, want it removed", got)
	}
	if want := `{"name":"vscroxy"}`; req.Body != want {
		t.Errorf("body = %q, want %q", req.Body, want)
	}
	if run.vars["last"] != "http://127.0.0.1:8099/page.html" {
		t.Errorf("vars.last = %q", run.vars["last"])
	}
	if len(run.logs) != 1 || run.logs[0] != "ready" {
		t.Errorf("logs = %v", run.logs)
	}
}

func TestPostResponseScriptAsserts(t *testing.T) {
	res := &jsResponse{
		Status: 200,
		Body:   `{"id": 7, "name": "vscroxy"}`,
		Header: http.Header{"Content-Type": {"application/json"}},
	}
	run := &scriptRun{vars: map[string]string{}}
	src := `
		pm.test("status is 200", function () { pm.expect(pm.response.code === 200).to.be.true })
		pm.test("content type is json", function () { pm.expect(pm.response.headers.get("Content-Type") === "application/json").to.be.true })
		var body = pm.response.json()
		pm.test("the name is vscroxy", function () { pm.expect(body.name === "vscroxy").to.be.true })
		pm.test("a wrong one fails", function () { pm.expect(pm.response.code === 404).to.be.true })
		pm.environment.set("id", String(body.id))
	`
	if err := runScript(src, run, map[string]any{"res": res}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(run.tests) != 4 {
		t.Fatalf("tests = %+v, want four", run.tests)
	}
	for i, want := range []bool{true, true, true, false} {
		if run.tests[i].Pass != want {
			t.Errorf("test %d (%s) pass = %v, want %v", i, run.tests[i].Name, run.tests[i].Pass, want)
		}
	}
	if run.passed() != 3 {
		t.Errorf("passed = %d, want 3", run.passed())
	}
	if run.vars["id"] != "7" {
		t.Errorf("vars.id = %q, want 7", run.vars["id"])
	}
}

func TestScriptErrorIsReported(t *testing.T) {
	run := &scriptRun{vars: map[string]string{}}
	if err := runScript("this is not javascript(", run, nil); err == nil {
		t.Fatal("a broken script ran without an error")
	}
	// An empty script is fine and asserts nothing.
	if err := runScript("   \n", run, nil); err != nil || len(run.tests) != 0 {
		t.Errorf("empty script = %v, %+v", err, run.tests)
	}
}

func TestCancellingRunningScriptStopsItsLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, done := make(chan struct{}), make(chan error, 1)
	go func() {
		run := &scriptRun{send: func(*Prepared) (capture.Flow, error) { close(entered); return capture.Flow{Status: 200}, nil }}
		done <- runScriptContext(ctx, `pm.sendRequest("http://example.test/"); for (;;) {}`, run, nil)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("script did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("interrupted script reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("script ignored cancellation")
	}
}

// TestScriptSeesMultipartFieldsWithoutReadingFiles checks Postman's shape:
// pm.request.body.mode is formdata, each row keeps its key, and a file row
// exposes src as the authored path. The path is never opened.
func TestScriptSeesMultipartFieldsWithoutReadingFiles(t *testing.T) {
	req := &Prepared{
		Method:   "POST",
		URL:      "http://127.0.0.1:8099/upload",
		BodyMode: "Multipart",
		Form: []Field{
			{Name: "ownerId", Value: "ONR", ContentType: "text/plain"},
			{Name: "file", Value: "/definitely/not/read.bin", File: true, ContentType: "video/mp4"},
		},
		Header: http.Header{},
	}
	run := &scriptRun{vars: map[string]string{}}
	src := `
		pm.test("mode", function () { pm.expect(pm.request.body.mode).to.equal("formdata") })
		pm.test("text row", function () { pm.expect(pm.request.body.formdata[0].key).to.equal("ownerId"); pm.expect(pm.request.body.formdata[0].value).to.equal("ONR") })
		pm.test("file row", function () { pm.expect(pm.request.body.formdata[1].type).to.equal("file"); pm.expect(pm.request.body.formdata[1].src).to.equal("/definitely/not/read.bin") })
		pm.test("content types", function () { pm.expect(pm.request.body.formdata[0].contentType).to.equal("text/plain"); pm.expect(pm.request.body.formdata[1].contentType).to.equal("video/mp4") })
		pm.environment.set("raw", pm.request.body.raw)
	`
	if err := runScript(src, run, map[string]any{"req": req}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.passed() != 4 {
		t.Fatalf("tests = %+v", run.tests)
	}
	if run.vars["raw"] != "" {
		t.Errorf("multipart raw body = %q, want empty", run.vars["raw"])
	}
}
