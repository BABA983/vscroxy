package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestCaptureRewriteHeader(t *testing.T) {
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.flows[0].reqHeader.Set("X-Region", `east "1"`)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(`east "1"`); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.rewriteOpen || a.settingsOpen || !tt.HasText(locales.RewriteExisting()) {
		t.Fatal("header did not open the local replace editor")
	}
	tt.Type("west")
	tt.Frame()
	if err := tt.Click(locales.SaveRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rules, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(rules) != 1 || a.settingsOpen || a.rewriteOpen || a.ruleUI.open {
		t.Fatalf("local save: %v, %s", err, a.ruleUI.problem)
	}
	doc, err := capture.ReadRewrite(rules[0].Target)
	want := capture.Conditions{"request.host = api.example.com", "request.path = /projects", `request.header.X-Region = "east \"1\""`}
	if err != nil || !slices.Equal(doc.When, want) || doc.Then[0].Replace["request.header.X-Region"] != "west" {
		t.Fatalf("wrong replacement: %+v (%v)", doc, err)
	}
}

func TestCaptureRewriteJSON(t *testing.T) {
	for side, phase := range []string{"response", "request"} {
		t.Run(phase, func(t *testing.T) {
			a := snapshotApp()
			a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
			a.flows[0].reqBody, a.flows[0].resBody = `{"id":123}`, `{"id":123}`
			a.flows[0].reqSize, a.flows[0].resSize = 10, 10
			if side == 1 {
				a.inspect.tab[0] = composeTabBody
			}
			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			a.bodyMode[side] = 2
			step(tt)
			waitInspection(t, tt, func() bool { return a.jsonReader[side].ready })
			if err := tt.Click("123"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			d := &a.ruleUI.rewrite
			if !a.rewriteOpen || a.settingsOpen || len(d.when) != 3 || d.when[2] != phase+".json.id = 123" || d.rows[0].path != phase+".json.id" {
				t.Fatalf("wrong target or conditions: %v", d.when)
			}
			tt.Type("456")
			tt.Frame()
			waitInspection(t, tt, func() bool { return tt.HasText(phase + ".json.id   123 → 456") })
			if err := tt.Click(locales.CaptureRewriteFull()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.settingsOpen || a.rewriteOpen || !tt.HasText(locales.SaveRule()) || d.source == nil || d.rows[0].value != "456" || len(d.when) != 3 {
				t.Fatal("handoff lost the draft")
			}
			if err := tt.Click(locales.SaveRule()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			rules, err := capture.LoadRules(a.rulesPath)
			if err != nil || len(rules) != 1 {
				t.Fatal("missing saved JSON rule", err)
			}
			plan, err := capture.CompileRewrite(rules[0].Target)
			if err != nil {
				t.Fatal(err)
			}
			r := plan.Preview(previewExchange(a.flows[0]), a.fieldSecrets().rewriteDisplayValue)
			if r.Applied != 1 || r.Changes[0].After != "456" {
				t.Fatal("saved rule did not preserve the numeric replacement", err)
			}
		})
	}
}

func TestCaptureRewriteSensitive(t *testing.T) {
	a := workspaceApp()
	secrets := newSearchSecrets([]string{"vault-example"})
	for path, old := range map[string]string{
		"request.header.Authorization": "private", "response.header.Set-Cookie": "private",
		"request.json.session.id": `"private"`, "response.json.apiKey": `"private"`,
		"response.json.id": `"Bearer private"`, "request.header.X-Test": "{{private}}",
		"request.json.pwd": `"private"`, "response.json.cookie": `"private"`,
	} {
		if secrets.rewriteDisplayValue(path, old) != "••••" {
			t.Errorf("unmasked preview for %s", path)
		}
		a.rewriteFromValue(a.flows[0], path, old)
		d := &a.ruleUI.rewrite
		if len(d.when) != 2 || d.rows[0].value != "" {
			t.Errorf("copied sensitive field %s", path)
		}
	}
	if secrets.rewriteDisplayValue("request.json.name", `"vault-example"`) != "••••" {
		t.Fatal("exposed a known secret in an ordinary field")
	}
}

func TestCaptureRewriteDismiss(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	a.filterTriage.Expression = "request.method = GET OR request.method = POST"
	a.query = "response.status >= 400"
	tt := newTester(t, a.view, 1440, 760)
	tt.Frame()
	if err := tt.Click(locales.SearchCreateRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.rewriteOpen || !slices.Equal(a.ruleUI.rewrite.when, capture.Conditions{"(request.method = GET OR request.method = POST) AND (response.status >= 400)"}) {
		t.Fatal("search lost part of its scope", a.ruleUI.rewrite.when)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.rewriteOpen || a.ruleUI.open || a.settingsOpen || len(a.rules) != 0 || a.query != "response.status >= 400" {
		t.Fatal("dismissal did not return to the same search")
	}
}
