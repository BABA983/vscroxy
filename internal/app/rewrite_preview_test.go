package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestRewriteTrialReadsOnlyRequiredBodies(t *testing.T) {
	file := filepath.Join(t.TempDir(), "response")
	if err := os.WriteFile(file, []byte(`{"name":"Ada"}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := capture.CompileRewrite(`when: request.method = GET
then:
  - replace: {response.json.name: Grace}
  - if: response.json.name = Grace
    delay: 1m`)
	if err != nil {
		t.Fatal(err)
	}
	f := flow{id: 9, method: "GET", url: "https://example.com/", status: 200, reqFile: file + ".gone", resFile: file, resBody: `{"name":`}
	flows := []flow{f, f, f, f, f}
	flows[1].method, flows[1].resFile = "POST", file+".gone"
	flows[2].resFile = file + ".gone"
	flows[3].resSize = 1<<20 + 1
	flows[4].resBinary = true
	rows := rewriteTrials(t.Context(), p, flows, searchSecrets{})
	if rows[0].unknown || !rows[0].matched || rows[0].result.Delay != time.Minute || rows[0].result.Applied != 2 {
		t.Fatal("replacement must feed the guard without waiting")
	}
	if rows[1].unknown || rows[1].matched {
		t.Fatal("a miss must not require the response file")
	}
	for _, row := range rows[2:] {
		if !row.unknown || !row.matched {
			t.Fatal("incomplete data cannot prove a skip")
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != `{"name":"Ada"}` {
		t.Fatal("changed history")
	}
}

func TestRewriteHistorySelection(t *testing.T) {
	a, tt := rulesApp(t)
	a.flows[1].reqHeader = http.Header{"Accept": {"text/plain"}}
	a.editRule(-1, capture.Rule{Type: capture.RuleRewrite, Target: `when: request.host = api.example.com
then:
  - replace: {request.header.Accept: text/html}`})
	step(tt)
	if err := tt.Click(locales.RuleTry()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if err := tt.Click(locales.RewriteHistory()); err != nil {
		t.Fatal(err)
	}
	waitInspection(t, tt, func() bool { return tt.HasText("#2 · " + locales.RewriteChanged()) })
	if err := tt.Click("#2 · " + locales.RewriteChanged()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Preview #2 · Applied / skipped 1 / 0") || a.flows[1].reqHeader.Get("Accept") != "text/plain" {
		t.Fatal("selection must show the second offline diff without editing history")
	}
	if err := tt.Click(locales.RewriteValue()); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Frame()
	if tt.HasText("#2 · " + locales.RewriteChanged()) {
		t.Fatal("edit retained stale batch")
	}
}

func TestRewriteChangeDetails(t *testing.T) {
	r := rewriteTrial{id: 1, matched: true, unknown: true, result: capture.RewriteResult{
		Applied: 1, Skipped: 6, Changes: []capture.RewriteChange{
			{Path: "request.header.Accept", Before: "application/json", After: "text/html"},
			{Path: "a", Reason: "body unavailable"},
			{Path: "b", Reason: "body too large"},
			{Path: "c", Reason: "condition mismatch"},
			{Path: "d", Reason: "header missing"},
			{Path: "e", Reason: "invalid JSON"},
			{Path: "f", Reason: "JSON field missing"},
		},
	}}
	tt := newTester(t, func() { ui.Column().Children(r.detail) }, 900, 400)
	setLocale(t, tt, "en-US")
	tt.Frame()
	for _, want := range []string{
		"request.header.Accept   application/json → text/html", locales.RewriteFuture(),
		"a · Unknown: Body unavailable or incomplete", "b · Unknown: Body too large",
		"c · Skipped: Condition mismatch", "d · Skipped: Header missing",
		"e · Skipped: Invalid JSON", "f · Skipped: JSON field missing",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q", want)
		}
	}
}
