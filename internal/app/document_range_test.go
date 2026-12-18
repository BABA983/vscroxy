package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func FuzzDocumentRange(f *testing.F) {
	for _, text := range []string{"", "\r\n", "猫\r\n😀e\u0301\rX\n\r\n\n", "\r\r\n"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 512 || !utf8.ValidString(text) {
			t.Skip()
		}
		view := editor.NewBuffer(text).String()
		for i := 0; i <= len(text); i++ {
			start, end, ok := editorRange(text, i, len(text))
			valid := utf8.ValidString(text[:i]) && !(strings.HasSuffix(text[:i], "\r") && strings.HasPrefix(text[i:], "\n"))
			if ok != valid {
				t.Fatalf("boundary %d: got %v", i, ok)
			}
			if !ok {
				continue
			}
			at, back := documentOffset(text, start)
			want := strings.ReplaceAll(strings.ReplaceAll(text[i:], "\r\n", "\n"), "\r", "\n")
			if !back || at != i || end != len(view) || view[start:end] != want {
				t.Fatalf("range %d mapped to %d:%d and back to %d", i, start, end, at)
			}
		}
	})
}

func TestSearchReplaceDocumentEndings(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"LF", "猫\nneedle\n😀needle\n"}, {"CRLF", "猫\r\nneedle\r\n😀needle\r\n"},
		{"CR", "猫\rneedle\r😀needle\r"}, {"mixed", "猫\r\nneedle\re\u0301😀needle\n\r\n"},
	} {
		for _, mode := range []string{"closed", "clean", "dirty"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				a, first := searchReplaceFixture(t)
				a.requests[0].Body = tc.text
				if err := a.persistRequests(a.requests); err != nil {
					t.Fatal(err)
				}
				original := tc.text
				var body ui.Reader[string]
				if mode != "closed" {
					a.openSaved(first.key())
					if mode == "dirty" {
						original += "local"
					}
					a.composeBody = original
					a.bodyEditor = &editor.State{Buffer: editor.NewBuffer(original)}
					body = a.bodyTextField().observe()
				}
				const replacement = "新\r\n行"
				results := prepareSearch(t, a, "needle", replacement)
				if len(results) != 2 || results[0].line != 2 || results[1].line != 3 || results[1].target.start != strings.LastIndex(original, "needle") {
					t.Fatal("wrong line or document offset")
				}
				if !a.applySearchReplace() {
					t.Fatal("replace rejected")
				}
				want := strings.ReplaceAll(original, "needle", replacement)
				if mode != "closed" {
					buf := a.bodyEditor.Buffer
					if a.composeBody != want || body.Get() != want || documentText(buf) != want || a.dirty() != (mode == "dirty") {
						t.Fatalf("draft %q, signal %q, buffer %q, want %q", a.composeBody, body.Get(), documentText(buf), want)
					}
					if !buf.Undo() || documentText(buf) != original || !buf.Redo() || documentText(buf) != want {
						t.Fatal("not a single reversible step")
					}
				}
				if mode == "dirty" {
					want = tc.text
				}
				if got := savedBody(t, a, "one"); got != want {
					t.Fatalf("saved %q, want %q", got, want)
				}
			})
		}
	}
}

func TestSearchReplaceRejectsInvalidBatch(t *testing.T) {
	for _, reason := range []string{"overlap", "half rune", "half CRLF", "undo", "replaced buffer", "changed suffix"} {
		t.Run(reason, func(t *testing.T) {
			a, first := searchReplaceFixture(t)
			a.openSaved(first.key())
			const text = "猫\r\nneedle\rneedle"
			a.composeBody = text
			a.bodyEditor = &editor.State{Buffer: editor.NewBuffer(text)}
			a.globals = map[string]string{"value": "needle"}
			prepareSearch(t, a, "needle", "changed")
			a.openSearchPreview()
			changes := a.searchAll.replace.changes
			if len(changes) != 3 {
				t.Fatalf("got %d changes", len(changes))
			}
			buf := a.bodyEditor.Buffer
			switch reason {
			case "overlap":
				changes[1].Start = changes[0].End - 1
			case "half rune":
				changes[0].Start = 1
			case "half CRLF":
				changes[0].Start = 4
			case "undo":
				buf.Edit(editor.Edit{Text: "!"})
				buf.Undo()
			case "replaced buffer":
				a.bodyEditor = &editor.State{Buffer: editor.NewBuffer(text)}
			case "changed suffix":
				a.composeBody += "!"
				buf.Edit(editor.Edit{Start: buf.Len(), End: buf.Len(), Text: "!"})
			}
			before := a.composeBody
			if a.applySearchReplace() || a.globals["value"] != "needle" || a.composeBody != before || documentText(a.bodyEditor.Buffer) != before {
				t.Fatal("invalid preview mutated a resource")
			}
		})
	}
}

func TestDocumentRenameAndReveal(t *testing.T) {
	a, first := variableRenameFixture(t)
	a.openSaved(first.key())
	d := a.requestDocument
	const text = "猫\r\n{{token}}\re\u0301😀{{token}}\n"
	d.composeBody = text
	d.composeTab = composeTabBody
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	results := prepareSearch(t, a, "{{token}}", "x")
	for _, r := range results {
		if r.target.code == problemFieldBody && r.line == 3 {
			a.openSearchResult(r)
			break
		}
	}
	step(tt)
	if d.bodyEditor.SelectedText() != "{{token}}" || d.bodyEditor.CursorPos().Line != 2 {
		t.Fatal("search did not select second match")
	}
	d.bodyEditor.Select(0, 0)
	a.openVariableRename(variableTarget{Name: "token", Scope: variableScope{Kind: "Environment", Path: "Dev"}, Defined: true})
	a.variableRename.input = "longToken"
	a.prepareVariableRename()
	for _, m := range a.variableRename.changes {
		if m.Code == problemFieldBody && m.Line == 3 && m.LineText == "e\u0301😀{{token}}" {
			a.openVariableMatch(m)
			break
		}
	}
	step(tt)
	if d.bodyEditor.SelectedText() != "{{token}}" || d.bodyEditor.CursorPos().Line != 2 {
		t.Fatal("reference did not select second match")
	}
	if !a.applyVariableRename() {
		t.Fatal("rename rejected")
	}
	step(tt)
	want := strings.ReplaceAll(text, "token", "longToken")
	if d.composeBody != want || !d.dirty() || savedBody(t, a, "one") != strings.ReplaceAll(first.Body, "token}}", "longToken}}") {
		t.Fatal("rename mixed up draft and saved copy")
	}
	if err := tt.Click(locales.RequestBody()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.composeBody != text || a.envs[0].Vars["longToken"] == "" {
		t.Fatal("one editor undo should only restore the draft")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if d.composeBody != want {
		t.Fatal("redo did not restore both references")
	}
}

func TestSearchOpensSavedDocumentAtMatch(t *testing.T) {
	a, first := searchReplaceFixture(t)
	a.requests[0].Body = "one\r\ntwo\r猫😀 {{tenant}}\n"
	if err := a.persistRequests(a.requests); err != nil {
		t.Fatal(err)
	}
	a.sidebarMode = sidebarSearch
	results := prepareSearch(t, a, "{{tenant}}", "{{account}}")
	tt := newTester(t, a.view, 1240, 760)
	tt.Frame()
	if err := tt.Click(locales.OpenSearchResult(results[0].resource)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.requestDocument == nil || a.savedKey != first.key() || a.bodyEditor == nil || a.bodyEditor.SelectedText() != "{{tenant}}" || a.bodyEditor.CursorPos().Line != 2 {
		t.Fatal("saved result did not select the reference after mounting")
	}
	if !a.applySearchReplace() || a.composeBody != "one\r\ntwo\r猫😀 {{account}}\n" || a.dirty() {
		t.Fatal("opening a result before replacing left the draft behind")
	}
	step(tt)
	buf := a.bodyEditor.Buffer
	if !buf.Undo() {
		t.Fatal("missing editor undo")
	}
	step(tt)
	if !a.dirty() || savedBody(t, a, "one") == a.composeBody {
		t.Fatal("editor undo also changed the file")
	}
	version := buf.Version()
	a.undo()
	step(tt)
	if a.dirty() || savedBody(t, a, "one") != a.composeBody || buf.Version() != version || !buf.Redo() {
		t.Fatal("workspace undo replayed the editor change or left a stale baseline")
	}
}

func TestDocumentQuickFixMixedAndStale(t *testing.T) {
	const text = "猫\r\n😀\re\u0301{{tenat}}\n"
	a, d := quickFixTestApp(t, savedRequest{Name: "Mixed", Method: "POST", URL: "https://api.test", Body: text})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	m := markerFor(t, a, d, "tenat")
	if m.Range.StartLineNumber != 3 || m.Range.StartColumn != 4 {
		t.Fatalf("wrong marker: %+v", m.Range)
	}
	fixes := a.quickFixesForMarker(m)
	buf := d.bodyEditor.Buffer
	buf.Edit(editor.Edit{Text: "!"})
	buf.Undo()
	for _, fix := range fixes {
		if strings.Contains(fix.label, locales.ChangeToVariable("tenant")) {
			fix.apply()
		}
	}
	if documentText(buf) != text {
		t.Fatal("stale quick fix survived edit and undo")
	}
	applyFix(t, a, m, locales.ChangeToVariable("tenant"))
	step(tt)
	if d.composeBody != strings.Replace(text, "tenat", "tenant", 1) || !buf.Undo() || documentText(buf) != text {
		t.Fatal("quick fix changed other bytes")
	}
}

func TestDocumentURLRevealAndUndo(t *testing.T) {
	const prefix = "https://api.test/猫😀e\u0301/"
	const text = prefix + "{{tenat}}/{{tenat}}"
	a, d := quickFixTestApp(t, savedRequest{Name: "Unicode", Method: "GET", URL: text})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	for _, m := range a.variableMatches("tenat") {
		if m.Code == problemFieldURL && m.Start == len(prefix) {
			a.openVariableMatch(m)
			break
		}
	}
	step(tt)
	start, end := d.urlField.TextSelection()
	if start != utf8.RuneCountInString(prefix) || end != start+9 {
		t.Fatalf("URL selection: %d:%d", start, end)
	}
	applyFix(t, a, markerFor(t, a, d, "tenat"), locales.ChangeToVariable("tenant"))
	step(tt)
	if d.composeURL != strings.Replace(text, "tenat", "tenant", 1) {
		t.Fatal("wrong URL occurrence")
	}
	d.urlInput.Focus()
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.composeURL != text {
		t.Fatal("native undo lost original URL")
	}
}

func TestSearchReplaceMultilineValue(t *testing.T) {
	a, _ := searchReplaceFixture(t)
	a.globals = map[string]string{"note": "猫\r\nneedle\r😀needle"}
	prepareSearch(t, a, "needle", "new")
	if !a.applySearchReplace() || a.globals["note"] != "猫\r\nnew\r😀new" {
		t.Fatal("multiline variable edits did not compose")
	}
}

func TestSearchReplaceJoinsCRLF(t *testing.T) {
	a, first := searchReplaceFixture(t)
	a.openSaved(first.key())
	const original = "猫\rneedle\n😀"
	a.composeBody = original
	buf := editor.NewBuffer(original)
	a.bodyEditor = &editor.State{Buffer: buf}
	prepareSearch(t, a, "needle", "")
	if !a.applySearchReplace() || a.composeBody != "猫\r\n😀" || buf.String() != "猫\n😀" || !buf.Undo() || documentText(buf) != original {
		t.Fatal("deletion should form one CRLF break")
	}
}
