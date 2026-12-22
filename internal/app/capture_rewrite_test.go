package app

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestCaptureRewriteHeader(t *testing.T) {
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.flows[0].reqHeader.Set("X-Region", `east "1"`)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	// A click only selects text; the menu's More conditions opens the form.
	if err := tt.Click(`east "1"`); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.rewriteOpen {
		t.Fatal("a click opened the form")
	}
	a.rewriteFromValue(a.flows[0], "request.header.X-Region", `east "1"`)
	step(tt)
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
			if a.rewriteOpen {
				t.Fatal("a click opened the form")
			}
			a.rewriteFromValue(a.flows[0], phase+".json.id", "123")
			step(tt)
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

func TestCaptureValueMenuChangesLaterResponses(t *testing.T) {
	a := snapshotApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.flows[0].resBody = `{"id":73,"name":"jack","vip":false}`
	a.flows[0].resSize = len(a.flows[0].resBody)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	waitInspection(t, tt, func() bool { return a.bodyText[0] != nil })
	view := a.bodyText[0]
	// edit right-clicks text in the body and types over the offered value.
	edit := func(text, value string) {
		t.Helper()
		body, caret := a.bodyReader[0].Bounds(), ui.Rect{}
		if r, ok := view.Rect(strings.Index(view.Buffer.String(), text) + 2); ok {
			caret = r
		}
		tt.RightClickAt(ui.Point{X: body.X + caret.X, Y: body.Y + caret.Y + caret.H/2})
		tt.Frame()
		if err := pickMenu(tt, locales.ValueEdit()); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		tt.Type(value)
		tt.Frame()
	}
	enter := func() {
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	result := func(body string) string {
		t.Helper()
		rules, err := capture.LoadRules(a.rulesPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rules {
			f := a.flows[0]
			f.resBody, f.resSize = body, len(body)
			plan, err := capture.CompileRewrite(r.Target)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range plan.Preview(previewExchange(f), func(_, raw string) string { return raw }).Changes {
				if c.Reason == "" {
					body = strings.Replace(body, c.Before, c.After, 1)
				}
			}
		}
		return body
	}

	// Text typed over a string stays a string, even when it reads as a number.
	edit("jack", "123")
	enter()
	if got := result(`{"name":"jack"}`); got != `{"name":"123"}` || a.valueEdit.open || a.ruleUI.open {
		t.Fatalf("after the first change: %s", got)
	}
	// The same old value again changes its rule, which would otherwise win.
	edit("jack", "lucy")
	enter()
	if got := result(`{"name":"jack"}`); got != `{"name":"lucy"}` || len(a.rules) != 1 {
		t.Fatalf("after the second change: %s, %d rules", got, len(a.rules))
	}
	if got := result(`{"name":"bob"}`); got != `{"name":"bob"}` {
		t.Fatalf("another value changed: %s", got)
	}
	edit("jack", "amy")
	if err := tt.Click(locales.ValueEditOnly("jack")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.SaveRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := result(`{"name":"bob"}`); got != `{"name":"amy"}` {
		t.Fatalf("any value: %s", got)
	}
	edit("false", "true")
	enter()
	if got := result(`{"name":"bob","vip":false}`); got != `{"name":"amy","vip":true}` {
		t.Fatalf("a boolean: %s", got)
	}

	if len(a.rules) != 1 {
		t.Fatalf("one endpoint's changes are in %d rules", len(a.rules))
	}

	saved := a.rules[0].Target
	edit("jack", "nobody")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.valueEdit.open || len(a.rules) != 1 || a.rules[0].Target != saved {
		t.Fatal("Escape did not discard the change")
	}
	edit("73", "74")
	if err := tt.Click(locales.ValueEditMore()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := a.ruleUI.rewrite; a.valueEdit.open || !a.rewriteOpen || len(d.when) != 3 || d.rows[0].value != "74" {
		t.Fatal("the full editor did not take the draft")
	}
}

// throughRules is f as a later request to its endpoint would be captured.
func throughRules(t *testing.T, a *app, f flow, sent string) flow {
	t.Helper()
	f.resBody, f.originals = sent, map[string]string{}
	for _, r := range a.rules {
		f.resSize = len(f.resBody)
		plan, err := capture.CompileRewrite(r.Target)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range plan.Preview(previewExchange(f), func(_, raw string) string { return raw }).Changes {
			if c.Reason != "" {
				continue
			}
			if _, kept := f.originals[c.Path]; !kept {
				f.originals[c.Path] = c.Before
			}
			f.resBody = strings.Replace(f.resBody, c.Before, c.After, 1)
		}
	}
	f.resSize = len(f.resBody)
	return f
}

func TestCaptureJSONEdit(t *testing.T) {
	const sent = `{"id":9007199254740993,"user":{"name":"jack","tags":["a","b"]},"vip":false}`
	a := snapshotApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	f := a.flows[0]
	f.resBody, f.resSize = sent, len(sent)
	edit := func(f flow, from, to string) {
		t.Helper()
		body, _ := prettyBodyText(f.resBody, nil)
		after := strings.Replace(body, from, to, 1)
		if after == body {
			t.Fatalf("%q is not in the body", from)
		}
		a.jsonEdit = jsonEdit{source: f, body: body, view: &editor.State{Buffer: editor.NewBuffer(after)}}
		if err := a.saveJSONEdit(); err != nil {
			t.Fatal(err)
		}
	}
	notes := func(f flow) map[string]valueNote {
		return a.valueNotes(f, false, bodyValues(f.resBody), shortValue)
	}

	// Only the changed fields are fixed: the others still come from the server.
	edit(f, `"jack"`, `"lucy 😀"`)
	edit(f, `false`, `true`)
	got := throughRules(t, a, f, `{"id":8,"user":{"name":"bob","tags":["c"]},"vip":false}`)
	if got.resBody != `{"id":8,"user":{"name":"lucy 😀","tags":["c"]},"vip":true}` || len(a.rules) != 1 {
		t.Fatalf("%s from %d rules", got.resBody, len(a.rules))
	}
	// The capture that was edited says what comes next, the next one what was.
	if n := notes(f); len(n) != 2 || n["response.json.user.name"] != (valueNote{next: `"lucy 😀"`}) {
		t.Fatalf("pending: %v", n)
	}
	next := throughRules(t, a, f, sent)
	if n := notes(next); len(n) != 2 || n["response.json.user.name"] != (valueNote{was: `"jack"`}) || n["response.json.vip"] != (valueNote{was: "false"}) {
		t.Fatalf("originals: %v", n)
	}
	// Changing a changed value updates it; typing the original stops changing it.
	edit(next, `"lucy 😀"`, `"amy"`)
	if n := notes(next); n["response.json.user.name"] != (valueNote{was: `"jack"`, next: `"amy"`}) {
		t.Fatalf("changed again: %v", n)
	}
	edit(next, `true`, `false`)
	if got := throughRules(t, a, f, sent); got.resBody != strings.Replace(sent, "jack", "amy", 1) {
		t.Fatalf("after restoring vip: %s", got.resBody)
	}
	// A new field saves its object, which takes over the change inside it.
	next = throughRules(t, a, f, sent)
	edit(next, `"amy",`, `"amy", "age": 3,`)
	if got := throughRules(t, a, f, sent); got.resBody != `{"id":9007199254740993,"user":{"age":3,"name":"amy","tags":["a","b"]},"vip":false}` {
		t.Fatalf("after adding a field: %s", got.resBody)
	}
	next = throughRules(t, a, f, sent)
	next.originals = map[string]string{"response.json.user": `{"name":"jack","tags":["a","b"]}`}
	edit(next, `"age": 3,`, ``)
	edit(next, `"amy"`, `"jack"`)
	next.resBody = `{"id":1,"user":{"age":3},"vip":false}`
	edit(next, `{
    "age": 3
  }`, `{"tags":["a","b"],"name":"jack"}`)
	if len(a.rules) != 0 {
		t.Fatalf("the original left a rule: %s", a.rules[0].Target)
	}
	// A list of another length is saved whole, and so is a body whose keys change.
	edit(f, `"b"`, `"b", "c"`)
	if got := throughRules(t, a, f, sent); got.resBody != strings.Replace(sent, `"b"`, `"b","c"`, 1) {
		t.Fatalf("after adding an item: %s", got.resBody)
	}
	edit(f, `"vip"`, `"new.key"`)
	if got := throughRules(t, a, f, `{"other":1}`); got.resBody != `{"id":9007199254740993,"new.key":false,"user":{"name":"jack","tags":["a","b"]}}` {
		t.Fatalf("the whole body: %s", got.resBody)
	}
}

func TestCaptureJSONEditMenu(t *testing.T) {
	a := snapshotApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.flows[0].resBody = `{"user":{"name":"jack"}}`
	a.flows[0].resSize = len(a.flows[0].resBody)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	waitInspection(t, tt, func() bool { return a.bodyText[0] != nil })
	menu := func(item string) {
		t.Helper()
		view := a.bodyText[0]
		body := a.bodyReader[0].Bounds()
		caret, _ := view.Rect(strings.Index(view.Buffer.String(), "jack") + 1)
		tt.RightClickAt(ui.Point{X: body.X + caret.X, Y: body.Y + caret.Y + caret.H/2})
		tt.Frame()
		if err := pickMenu(tt, item); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	menu(locales.JsonEdit())
	view := a.jsonEdit.view
	if !a.jsonEdit.open || !tt.HasText(locales.JsonEditNone()) {
		t.Fatal("the JSON editor did not open")
	}
	view.Buffer.Set(`{"user":{"name":}}`)
	tt.Frame()
	if !tt.HasText(locales.JsonEditInvalid()) {
		t.Fatal("broken JSON is not reported", tt.Texts())
	}
	view.Buffer.Set(`{"user":{"name":"lucy"}}`)
	tt.Frame()
	if !tt.HasText(locales.JsonEditFields("user.name")) {
		t.Fatal("the changed field is not named", tt.Texts())
	}
	if err := tt.Click(locales.SaveRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.jsonEdit.open || len(a.rules) != 1 || !tt.HasText(`"lucy"`) {
		t.Fatalf("saved %d rules: %v", len(a.rules), tt.Texts())
	}
	a.bodyMode[0] = 2
	step(tt)
	waitInspection(t, tt, func() bool { return tt.HasText(`→ "lucy"`) })
	a.bodyMode[0] = 0
	step(tt)
	menu(locales.ValueRestore())
	if len(a.rules) != 0 || tt.HasText(`"lucy"`) {
		t.Fatalf("restoring left %d rules: %v", len(a.rules), tt.Texts())
	}
}

func TestCaptureParamMenuAndListMark(t *testing.T) {
	a := snapshotApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	f := &a.flows[0]
	f.url, f.path = "https://api.example.com/projects?page=41&q=x", "/projects?page=41&q=x"
	a.inspect.tab[0] = composeTabParams
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if n := changedByRules(*f); n != "" {
		t.Fatalf("an untouched capture is marked %q", n)
	}
	if err := tt.RightClick("41"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if err := pickMenu(tt, locales.ValueEdit()); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	tt.Type("42")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.rules) != 1 || !tt.HasText("→ 42") {
		t.Fatalf("saved %d rules: %v", len(a.rules), tt.Texts())
	}
	f.url, f.path = "https://api.example.com/projects?page=42&q=x", "/projects?page=42&q=x"
	f.actions, f.originals = []string{"Rewrite request"}, map[string]string{"request.query.page": "41"}
	step(tt)
	if n := changedByRules(*f); n != "request.query.page" {
		t.Fatalf("the list says %q", n)
	}
	if n := changedByRules(flow{actions: []string{"No Caching", "Network · 3G", "Request script a.js failed"}}); n != "" {
		t.Fatalf("not changed by a rule: %q", n)
	}
}

func TestCaptureEveryItemStatusAndText(t *testing.T) {
	a := snapshotApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	f := a.flows[0]
	const sent = `{"items":[{"n":"a"},{"n":"b"},{"x":1}],"n":"c"}`
	f.resBody, f.resSize = sent, len(sent)
	set := func(path, now, text string, every bool) {
		t.Helper()
		a.valueEdit = valueEdit{open: true, source: f, path: path, before: now, match: a.oldValueCondition(path, now), quoted: strings.HasPrefix(now, `"`), text: text, every: every}
		if err := a.saveValueEdit(); err != nil || a.valueEdit.open {
			t.Fatal(path, err)
		}
	}
	// One item, then every item, which takes over, then one item again.
	set("response.json.items[1].n", `"b"`, "z", false)
	set("response.json.items[0].n", `"a"`, "z", true)
	if len(a.rules) != 1 || !strings.HasSuffix(a.rules[0].Target, "then:\n    - replace:\n        response.json.items[*].n: z\n") {
		t.Fatalf("every item: %v", a.rules)
	}
	want := map[string]valueNote{"response.json.items[0].n": {next: `"z"`}, "response.json.items[1].n": {next: `"z"`}}
	if n := a.valueNotes(f, false, bodyValues(sent), shortValue); !maps.Equal(n, want) {
		t.Fatalf("pending: %v", n)
	}
	set("response.json.items[0].n", `"a"`, "y", false)
	if got := throughRules(t, a, f, sent); got.resBody != `{"items":[{"n":"y"},{"n":"b"},{"x":1}],"n":"c"}` {
		t.Fatalf("one item: %s", got.resBody)
	}
	set("response.json.items[0].n", `"a"`, "a", false)
	if len(a.rules) != 0 {
		t.Fatalf("the original left a rule: %v", a.rules)
	}

	set("response.status", "200", "503", false)
	set(delayPath, "", "2", false)
	if n := a.resultNotes(f); n.status.next != "503" || n.delay.next != "+2s" || len(a.rules) != 1 {
		t.Fatalf("result: %+v from %v", n, a.rules)
	}
	set("response.status", "200", "200", false)
	if n := a.resultNotes(f); n.status != (valueNote{}) || n.delay.next != "+2s" {
		t.Fatalf("status restored: %+v", n)
	}
	a.valueEdit.path = "response.status"
	for _, bad := range []string{"", "ok", "199", "600"} {
		a.valueEdit.text = bad
		if err := a.saveValueEdit(); err == nil {
			t.Fatalf("status %q was saved", bad)
		}
	}
	a.rules = nil

	f.resBody, f.resSize = "hello\n", 6
	a.jsonEdit = jsonEdit{source: f, text: true, body: f.resBody, view: &editor.State{Buffer: editor.NewBuffer("bye\n")}}
	if err := a.saveJSONEdit(); err != nil || len(a.rules) != 1 {
		t.Fatal(err, a.rules)
	}
	if n := a.valueNotes(f, false, bodyValues(f.resBody), shortValue)[textPath(false)]; !strings.HasPrefix(n.next, "bye") {
		t.Fatalf("text: %+v", n)
	}
	for _, text := range []string{"bye\n", "bye", "bye\n\n", "a\r\nb\r\n", "  x \n\ty\n", "\n<p>\n"} {
		a.jsonEdit = jsonEdit{source: f, text: true, body: f.resBody, view: &editor.State{Buffer: editor.NewBuffer(text)}}
		if err := a.saveJSONEdit(); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if got := throughRules(t, a, f, f.resBody); got.resBody != text {
			t.Fatalf("text %q became %q", text, got.resBody)
		}
	}
	if n := changedByRules(flow{originals: map[string]string{"response.json.a[0].n": "1", "response.json.a[3].n": "2", "response.json.b[2]": "3"}}); n != "response.json.a[*].n\nresponse.json.b[2]" {
		t.Fatalf("the list says %q", n)
	}
}
