package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestHostFamilyCompletionKeepsMethod(t *testing.T) {
	a, tt := rulesApp(t)
	if err := tt.Click(locales.RewriteHeader()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.QuickRewrite()); err != nil {
		t.Fatal(err)
	}
	tt.Type("request.method = GET AND request.host = example.com")
	tt.Frame()
	if err := tt.Click("request.method = GET AND (request.host = example.com OR request.host = *.example.com)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	expr, err := condition.Parse(a.ruleUI.rewrite.when...)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, host string
		want         bool
	}{
		{"GET", "example.com", true}, {"GET", "a.example.com", true},
		{"POST", "a.example.com", false}, {"GET", "badexample.com", false},
	} {
		if got, err := expr.Match(condition.Exchange{Method: tc.method, Host: tc.host}); err != nil || got != tc.want {
			t.Fatalf("%v: %v, %v", tc, got, err)
		}
	}
}

func TestSearchTabKeepsFollowingClauseEditable(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	const suffix = `) AND note:"中文🙂"`
	tt.Type("(request.method = PO" + suffix)
	for range utf8.RuneCountInString(suffix) {
		tt.Key(0, ui.KeyLeft)
	}
	tt.Key(0, ui.KeyTab)
	tt.Type(" OR request.method = GET")
	if a.query != "(request.method = POST OR request.method = GET"+suffix || a.filterTriage.Expression != "" {
		t.Fatalf("search %q, committed %q", a.query, a.filterTriage.Expression)
	}
}

func TestCompletionEditsMiddleComparison(t *testing.T) {
	a, tt := rulesApp(t)
	if err := tt.Click(locales.RewriteJSON()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.QuickRewrite()); err != nil {
		t.Fatal(err)
	}
	const left = `request.path = "中文🙂 (AND) \"OR\"" and NOT(`
	const right = `) OR request.host = demo.test`
	tt.Type(left + "methOld" + right)
	tt.Frame()
	for range len(right) + 3 {
		tt.Key(0, ui.KeyLeft)
	}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("GE")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := a.ruleUI.rewrite.when[0]; got != left+"request.method = GET"+right {
		t.Fatalf("edited %q", got)
	}
}

func TestYAMLCompletionContext(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqBody = `{"user":{"name":"test"}}`
	a.flows[0].resBody = `{"data":[{"name":"test"}]}`
	for _, tc := range []struct{ source, from, to string }{
		{"when: request.method = POST\nthen:\n  - replace:\n      request.json.user.na|: demo", "user.na", "user.name"},
		{"when: response.status = 200\nthen:\n  - replace:\n      request.json.user.na|: demo", "", ""},
		{"when: note|\nthen:\n  - delay: 1s", "", ""},
		{"when: 'request.path = \"中文🙂 AND (x)\" OR (meth|Old = POST)' # keep\r\nthen:\r\n  - delay: 1s", "methOld", "request.method"},
		{"when:\n  - request.method = PO|STX\nthen:\n  - set: {request.header.X: abc}", "POSTX", "POST"},
		{"when: response.status = 200\nthen:\n  - replace:\n      response.header.Cont|: text", "Cont", "Content-Type"},
		{"when: request.method = GET\nthen:\n  - replace:\n      response.json.data[0].na|: demo", "[0].na", "[0].name"},
		{"when: response.status |\nthen:\n  - delay: 2s", "status ", "status >= "},
		{"when: request.method = GET\nthen:\n  - set:\n      request.header.Cont|", "Cont", "Content-Type: "},
		{"when: request.method = GET\nthen:\n  - set:\n      request.header.Content-Len|", "", ""},
		{"when: request.method = GET\nthen:\n  - if:\n      - response.status = 40|\n    delay: 1s", "40", "401"},
		{"when: response.sta|\nthen:\n  - set: {request.header.X: demo}", "", ""},
		{"when: request.method = GET\nthen:\n  - if: response.sta|\n    set: {request.header.X: demo}", "", ""},
		{"when: response.status = 200\nthen:\n  - set: {request.header.A|: demo}", "", ""},
		{"when: request.method = GET\nthen:\n  - set: {response.json.|: demo}", "", ""},
		{"then:\n  - set: {request.header.X: meth|}", "", ""},
		{"when: request.method = GET # meth|", "", ""},
	} {
		left, right, _ := strings.Cut(tc.source, "|")
		at := utf8.RuneCountInString(left)
		_, rows := a.yamlChoices(left+right, at, at)
		if tc.to == "" && len(rows) == 0 {
			continue
		}
		want := strings.Replace(left+right, tc.from, tc.to, 1)
		found := false
		for _, c := range rows {
			if c.value == want && c.hint != "" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %q, got %+v", tc.source, want, rows)
		}
	}
}

func TestYAMLTabCompletesFieldAndValue(t *testing.T) {
	a, tt := rulesApp(t)
	if err := tt.Click("YAML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("YAML · " + locales.QuickRewrite()); err != nil {
		t.Fatal(err)
	}
	tt.Type("when: meth")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := a.ruleUI.rewrite.text; got != "when: request.method = POST" {
		t.Fatalf("Tab produced %q", got)
	}
	tt.Type(" AND request.host = example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Type("then:")
	if got := a.ruleUI.rewrite.text; got != "when: request.method = POST AND request.host = example.com\nthen:" {
		t.Fatalf("Enter changed the host: %q", got)
	}
}
