package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func outlineTree(t *testing.T, text string) []*outlineSymbol {
	t.Helper()
	root, _ := jsonc.ParseTree(text)
	if root == nil {
		t.Fatal("no JSON tree")
	}
	return outlineJSONSymbols(root, text)
}

func outlineLabels(roots []*outlineSymbol) []string {
	var out []string
	var walk func([]*outlineSymbol)
	walk = func(nodes []*outlineSymbol) {
		for _, sym := range nodes {
			out = append(out, sym.label)
			walk(sym.children)
		}
	}
	walk(roots)
	return out
}

func outlineByLabel(roots []*outlineSymbol, label string) *outlineSymbol {
	var found *outlineSymbol
	var walk func([]*outlineSymbol)
	walk = func(nodes []*outlineSymbol) {
		for _, sym := range nodes {
			if sym.label == label && found == nil {
				found = sym
			}
			walk(sym.children)
		}
	}
	walk(roots)
	return found
}

func TestOutlineJSONObjectsArraysAndTruncatedTail(t *testing.T) {
	text := `{"data":{"items":[{"id":3,"sku":"A-1"},{"id":4,"sku":"B-2"}],"total":2},"ok":true}`
	roots := outlineTree(t, text)
	if got, want := outlineLabels(roots), []string{"data", "items", "[0]", "id", "sku", "[1]", "id", "sku", "total", "ok"}; !slices.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	items := outlineByLabel(roots, "items")
	if items == nil || items.hint != "[2]" || !items.branch() || len(items.children) != 2 {
		t.Fatalf("items symbol = %+v", items)
	}
	if first := outlineByLabel(roots, "[0]"); first == nil || first.hint != "{2}" ||
		!strings.Contains(text[first.start:first.end], `"sku":"A-1"`) {
		t.Fatalf("first array object = %+v", first)
	}
	if ok := outlineByLabel(roots, "ok"); ok == nil || ok.hint != "true" {
		t.Fatalf("ok hint = %+v", ok)
	}
	for _, sym := range flattenOutline(roots) {
		if sym.start < 0 || sym.end <= sym.start || sym.end > len(text) {
			t.Fatalf("symbol %q has span %d..%d", sym.label, sym.start, sym.end)
		}
	}

	broken := `{"head":{"items":[{"id":1},`
	partial := outlineTree(t, broken)
	if got := outlineLabels(partial); !slices.Contains(got, "head") || !slices.Contains(got, "items") ||
		!slices.Contains(got, "[0]") || !slices.Contains(got, "id") {
		t.Fatalf("truncated body lost its open nodes: %v", got)
	}
	for _, sym := range flattenOutline(partial) {
		if sym.start < 0 || sym.end > len(broken) || sym.end <= sym.start {
			t.Fatalf("partial symbol %q has span %d..%d", sym.label, sym.start, sym.end)
		}
	}
}

func flattenOutline(roots []*outlineSymbol) []*outlineSymbol {
	var out []*outlineSymbol
	var walk func([]*outlineSymbol)
	walk = func(nodes []*outlineSymbol) {
		for _, sym := range nodes {
			out = append(out, sym)
			walk(sym.children)
		}
	}
	walk(roots)
	return out
}

func TestOutlineJSONChildLimitHasMoreRow(t *testing.T) {
	text := "{"
	for i := range 65 {
		if i > 0 {
			text += ","
		}
		text += `"k` + string(rune('a'+i%26)) + `":` + strconvItoa(i)
	}
	text += "}"
	roots := outlineTree(t, text)
	if len(roots) != 65 {
		t.Fatalf("got %d keys, want 65", len(roots))
	}
	p := &outlinePanel{}
	p.setSymbols(roots)
	if roots[0].parent != "" {
		t.Fatalf("root's parent = %q", roots[0].parent)
	}
	if got := len(p.rootKeys()); got != outlineChildLimit+1 {
		t.Fatalf("root rows = %d, want %d plus more", got, outlineChildLimit)
	}
	if got := len(p.childKeys(roots[0].key)); got != 0 {
		t.Fatalf("a scalar's children = %v", got)
	}
	more := p.byKey["@more"]
	if more == nil || more.label != locales.OutlineMore(5) {
		t.Fatalf("more row = %+v", more)
	}
}

func strconvItoa(i int) string {
	if i == 0 {
		return "0"
	}
	var digits []byte
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	return string(digits)
}

func TestOutlineGraphQLOperationsFragmentsAndFields(t *testing.T) {
	text := "query A { user { id } }\nquery B { node { ...F } }\nfragment F on User { name }"
	roots := parseOutlineSymbols(outlineParseInput{kind: outlineGraphQL, text: text})
	if got, want := outlineLabels(roots), []string{
		"query A", "user", "id", "query B", "node", "...F", "fragment F on User", "name",
	}; !slices.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	all := flattenOutline(roots)
	if all[0].hint != "query" || all[6].hint != "User" {
		t.Fatalf("hints = %q, %q", all[0].hint, all[6].hint)
	}
	for _, sym := range flattenOutline(roots) {
		if sym.start < 0 || sym.end <= sym.start || sym.end > len(text) {
			t.Fatalf("symbol %q has span %d..%d", sym.label, sym.start, sym.end)
		}
	}
}

func TestOutlineScriptBlocksTestsAndBrokenText(t *testing.T) {
	text := `function outer() {
  const inner = 1;
}
describe("suite", function () {
  it("works", function () {
    pm.test("status is 200", function () {});
  });
});
pm.test("body ok", () => {});
const helper = () => 42;`
	symbols := parseOutlineSymbols(outlineParseInput{kind: outlineScript, text: text})
	labels := outlineLabels(symbols)
	for _, want := range []string{"outer", "suite", "works", "test: status is 200", "test: body ok", "helper"} {
		if !slices.Contains(labels, want) {
			t.Fatalf("missing %q in %v", want, labels)
		}
	}
	suite, works, test := outlineByLabel(symbols, "suite"), outlineByLabel(symbols, "works"), outlineByLabel(symbols, "test: status is 200")
	if suite == nil || works == nil || test == nil || works.parent != suite.key || test.parent != works.key {
		t.Fatalf("nesting: suite=%+v works=%+v test=%+v", suite, works, test)
	}
	for _, sym := range flattenOutline(symbols) {
		if sym.start < 0 || sym.end <= sym.start || sym.end > len(text) {
			t.Fatalf("symbol %q has span %d..%d", sym.label, sym.start, sym.end)
		}
	}
	for _, broken := range []string{
		"",
		"function (",
		"describe('unfinished', () => { pm.test( ",
		"pm.test('x', function () { if ( {",
		"const x = () =>",
		"{{{ not javascript",
		strings.Repeat("function f() { ", 128),
	} {
		got := parseOutlineSymbols(outlineParseInput{kind: outlineScript, text: broken})
		for _, sym := range flattenOutline(got) {
			if sym.start < 0 || sym.end <= sym.start || sym.end > len(broken) {
				t.Fatalf("broken source %q produced span %d..%d", broken[:min(24, len(broken))], sym.start, sym.end)
			}
		}
	}
}

func outlineScene(t *testing.T, body string, setup ...func(*app)) (*app, *ui.Tester, string) {
	t.Helper()
	a := workspaceApp()
	a.flows[0].resBody, a.flows[0].bytes = body, len(body)
	a.flows[0].respHeader = http.Header{"Content-Type": {"application/json"}}
	a.syncDetail()
	a.bodyModes(a.flows[0], 0)
	a.bodyMode[0] = 1
	a.outline.open = true
	for _, fn := range setup {
		fn(a)
	}
	prevWindow, prevTick := lastWindow.Load(), beforeTick
	tt := newTester(t, func() {
		// This bare view is the window the app shows, as app.view would be:
		// register it so step's tick runs in it, not in a test before this one.
		c := ui.Current()
		a.uiContext.Store(c)
		lastWindow.Store(c)
		beforeTick = a.beforeTick
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8)).Children(func() {
			ui.Row().Style(s.Width(1180)).Children(func() { a.bodySideView(a.flows[0], 0) })
		})
	}, 2400, 1280)
	tt.SetScale(1)
	tt.Frame()
	t.Cleanup(func() {
		lastWindow.Store(prevWindow)
		beforeTick = prevTick
	})
	return a, tt, a.bodyText[0].Buffer.String()
}

// outlinePaneScene builds the real body pane at a given width, so layout
// tests see the editor and the outline sharing the same room.
func outlinePaneScene(t *testing.T, body string, pane float32) (*app, *ui.Tester, *outlinePanel) {
	t.Helper()
	a := workspaceApp()
	a.flows[0].resBody, a.flows[0].bytes = body, len(body)
	a.flows[0].respHeader = http.Header{"Content-Type": {"application/json"}}
	a.syncDetail()
	a.bodyModes(a.flows[0], 0)
	a.bodyMode[0] = 1
	a.outline.open = true
	a.showJSONPath = true // the restore button sits in the breadcrumb row
	prevWindow, prevTick := lastWindow.Load(), beforeTick
	tt := newTester(t, func() {
		ctx := ui.Current()
		ctx.SetTheme(uikit.Theme(false))
		// The bare view is the window the app shows; register it for step.
		a.uiContext.Store(ctx)
		lastWindow.Store(ctx)
		beforeTick = a.beforeTick
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8)).Children(func() { a.bodySideView(a.flows[0], 0) })
	}, pane+16, 540)
	setLocale(t, tt, "en-US")
	tt.Frame()
	t.Cleanup(func() {
		lastWindow.Store(prevWindow)
		beforeTick = prevTick
	})
	panel := a.outline.active
	if panel == nil {
		t.Fatal("no outline panel for the body")
	}
	for _, sym := range panel.all {
		if sym.branch() {
			panel.expanded.Add(sym.key)
		}
	}
	if at := strings.Index(body, `"sku"`); at >= 0 {
		a.bodyText[0].Select(at+1, at+1)
	}
	tt.Frame()
	return a, tt, panel
}

func TestOutlineClickRevealAndFollowCursor(t *testing.T) {
	const body = `{"omegaOnly":{"sku":"A-1"},"other":2}`
	a, tt, text := outlineScene(t, body)
	p := a.outline.active
	if p == nil || len(p.roots) == 0 {
		t.Fatalf("no outline: %+v", p)
	}
	if !tt.HasText(locales.Outline()) {
		t.Fatalf("outline section did not render: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, locales.FilterOutline()); !ok {
		t.Fatalf("outline has no filter field: %v", tt.Texts())
	}

	// Follow the caret: an open child is chosen while its parent stays in
	// the path. Clicking another row moves the caret and reveals its text.
	at := strings.Index(text, `"sku"`) + 4
	a.bodyText[0].Select(at, at)
	step(tt)
	if row, found := tt.AccessByRole(ui.RoleTreeItem, "sku"); !found || !row.Selected {
		t.Fatalf("the caret did not choose sku in the outline: %+v, found %t", row, found)
	}
	a.bodyText[0].Select(0, 0)
	step(tt)
	view := a.bodyText[0]
	if _, found := tt.AccessByRole(ui.RoleTreeItem, "omegaOnly"); !found {
		t.Fatal("no outline tree item for omegaOnly")
	}
	if err := tt.Click("omegaOnly"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	omega := outlineByLabel(p.roots, "omegaOnly")
	if omega == nil || view.Cursor() != omega.start {
		t.Fatalf("click moved the caret to %d, want symbol start %v", view.Cursor(), omega)
	}
	tt.Frame()
	if row, found := tt.AccessByRole(ui.RoleTreeItem, "omegaOnly"); !found || !row.Selected {
		t.Fatalf("the clicked row is not the outline's choice: %+v, found %t", row, found)
	}
}

func TestOutlineFilterKeepsAncestorsAndMatches(t *testing.T) {
	const body = `{"data":{"items":[{"id":3,"sku":"A-1"},{"id":4,"sku":"B-2"}],"total":2},"ok":true}`
	a, tt, _ := outlineScene(t, body)
	p := a.outline.active
	p.query = "sku"
	step(tt)
	labels := make([]string, 0, len(p.filterRoots))
	for _, key := range p.filterRoots {
		labels = append(labels, p.symbol(key).label)
	}
	if len(p.filterRoots) != 1 || labels[0] != "data" {
		t.Fatalf("filter roots = %v", labels)
	}
	if len(p.filterKids["0"]) != 1 || p.symbol(p.filterKids["0"][0]).label != "items" {
		t.Fatalf("filter hid an ancestor: %+v", p.filterKids)
	}
	if len(p.filterKids["0/0"]) != 2 {
		t.Fatalf("both sku rows should survive: %+v", p.filterKids)
	}
	if len(p.matches) == 0 {
		t.Fatal("filter kept rows without recording matches")
	}
	if !p.expanded.Has("0") || !p.expanded.Has("0/0") {
		t.Fatalf("matching ancestors are not open: %v", p.expanded)
	}
	p.query = ""
	step(tt)
	if len(p.filterRoots) != 0 || len(p.rootKeys()) != 2 {
		t.Fatalf("clearing the filter did not restore the roots: %v", p.rootKeys())
	}
}

// TestOutlineSharesBreadcrumbTree shows the breadcrumb bar and the outline on
// one JSON editor. The parse seam counts the one tree both readers use; the
// outline's parse seam checks that it received that exact tree. A second
// jsonc.ParseTree call in outlineLoad would fail the identity check.
func TestOutlineSharesBreadcrumbTree(t *testing.T) {
	parses, wrongTree := 0, 0
	var crumbs *jsonBreadcrumbs
	body := `{"data":{"items":[{"id":1},{"id":2}],"total":2},"ok":true}`
	a, tt, _ := outlineScene(t, body, func(app *app) {
		crumbs = &app.jsonCrumbs[0]
		crumbs.parse = func(text string) (*jsonc.Node, []jsonc.ParseError) {
			parses++
			return jsonc.ParseTree(text)
		}
		app.outline.parse = func(in outlineParseInput) []*outlineSymbol {
			if in.kind == outlineJSON && in.tree != crumbs.root {
				wrongTree++
			}
			return parseOutlineSymbols(in)
		}
	})
	if parses != 1 || wrongTree != 0 || len(crumbs.path.Segments) == 0 || len(a.outline.active.roots) == 0 {
		t.Fatalf("first frame: %d parses, %d foreign trees, %d crumbs, %d outline roots",
			parses, wrongTree, len(crumbs.path.Segments), len(a.outline.active.roots))
	}
	text := a.bodyText[0].Buffer.String()
	for _, offset := range []int{2, strings.Index(text, `"items"`), strings.Index(text, `"ok"`), 1} {
		if offset < 0 {
			t.Fatalf("no caret target in %q", text)
		}
		a.bodyText[0].Select(offset, offset)
		tt.Frame()
	}
	if parses != 1 || wrongTree != 0 {
		t.Fatalf("four caret moves with a bar and an outline: %d parses, %d foreign trees", parses, wrongTree)
	}
	a.bodyText[0].Buffer.Set(`{"data":{"items":[{"id":3}],"total":1},"ok":false}`)
	step(tt)
	tt.Frame()
	if parses != 2 || wrongTree != 0 {
		t.Fatalf("new buffer version: %d parses, %d foreign trees", parses, wrongTree)
	}
}

func TestOutlineScanCap(t *testing.T) {
	const kind = outlineScript
	small := "// " + strings.Repeat("a", jsonBreadcrumbScanLimit-3)
	view := &editor.State{Buffer: editor.NewBuffer(small)}
	target := outlineTarget{key: "cap", kind: kind}
	parses := 0
	a := workspaceApp()
	a.outline.parse = func(in outlineParseInput) []*outlineSymbol {
		parses++
		return parseOutlineSymbols(in)
	}
	p := a.outlineLoad(view, target)
	if p.tooLarge || parses != 1 || len(p.roots) != 0 {
		t.Fatalf("body at the cap: tooLarge=%v parses=%d roots=%d", p.tooLarge, parses, len(p.roots))
	}
	view.Buffer.Set(small + "b")
	p = a.outlineLoad(view, target)
	if !p.tooLarge || parses != 1 {
		t.Fatalf("body over the cap: tooLarge=%v parses=%d", p.tooLarge, parses)
	}
	tt := newTester(t, func() {
		a.outlineSection(p, view, ui.Current().Theme())
	}, 900, 400)
	tt.Frame()
	if !tt.HasText(locales.OutlineTooLarge()) {
		t.Fatalf("no size hint in the outline section: %v", tt.Texts())
	}
}

func TestOutlineNarrowLayout(t *testing.T) {
	const body = `{
  "shippingAddressPostalCode": "94105",
  "data": { "items": [{ "id": 3, "sku": "A-1" }] },
  "ok": true
}`
	const label = "shippingAddressPostalCode"
	const hint = `"94105"`
	// The editor draws the same value in colored spans, so an exact match
	// beside the filter field can only be the outline's value hint.
	hintInTree := func(tt *ui.Tester) bool {
		filter, _ := tt.Find(locales.FilterOutline())
		hint, found := tt.Find(hint)
		return found && hint.X >= filter.X
	}

	t.Run("wide", func(t *testing.T) {
		_, tt, p := outlinePaneScene(t, body, 1164)
		if p.compact || p.collapsed || !hintInTree(tt) {
			t.Fatalf("wide pane: compact=%t collapsed=%t hints=%t", p.compact, p.collapsed, hintInTree(tt))
		}
	})
	t.Run("compact", func(t *testing.T) {
		_, tt, p := outlinePaneScene(t, body, 740)
		if !p.compact || p.collapsed {
			t.Fatalf("compact pane: compact=%t collapsed=%t", p.compact, p.collapsed)
		}
		if hintInTree(tt) {
			t.Fatal("value hints still use the room the compact labels need")
		}
		row, found := tt.AccessByRole(ui.RoleTreeItem, label)
		if !found {
			t.Fatalf("no tree row for %q", label)
		}
		tt.MoveTo(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		tt.Advance(700 * time.Millisecond)
		tip, found := tt.AccessByRole(ui.RoleTooltip, "")
		if !found {
			t.Fatal("the truncated label has no tooltip")
		}
		shown := false
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleText && info.Name == label &&
				info.Bounds.X >= tip.Bounds.X && info.Bounds.Y >= tip.Bounds.Y &&
				info.Bounds.X+info.Bounds.W <= tip.Bounds.X+tip.Bounds.W &&
				info.Bounds.Y+info.Bounds.H <= tip.Bounds.Y+tip.Bounds.H {
				shown = true
			}
		}
		if !shown {
			t.Fatalf("the tooltip does not show the whole label: %+v", tip.Bounds)
		}
	})
	t.Run("collapsed", func(t *testing.T) {
		_, tt, p := outlinePaneScene(t, body, 500)
		if !p.compact || !p.collapsed {
			t.Fatalf("collapsed pane: compact=%t collapsed=%t", p.compact, p.collapsed)
		}
		if _, found := tt.Find(locales.FilterOutline()); found {
			t.Fatal("the outline section is still in the collapsed pane")
		}
		if _, found := tt.AccessByRole(ui.RoleTreeItem, label); found {
			t.Fatal("outline rows are still in the collapsed pane")
		}
		if button, found := tt.AccessByRole(ui.RoleButton, locales.Outline()); !found || !button.Focusable {
			t.Fatalf("no restore button in the collapsed pane: %+v, found %t", button, found)
		}
		if err := tt.Click(locales.Outline()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.collapsed {
			t.Fatal("restore button did not open the outline")
		}
		for range 3 {
			tt.Frame()
		}
		if p.collapsed {
			t.Fatal("the restored outline collapsed again in the same narrow pane")
		}
		if _, found := tt.Find(locales.FilterOutline()); !found {
			t.Fatal("the restored outline has no filter field")
		}
		tt.Resize(916, 540)
		for range 3 {
			tt.Frame()
		}
		if p.compact || p.collapsed || p.expandedNarrow {
			t.Fatalf("wide pane kept the narrow override: compact=%t collapsed=%t expanded=%t",
				p.compact, p.collapsed, p.expandedNarrow)
		}
		tt.Resize(516, 540)
		for range 3 {
			tt.Frame()
		}
		if !p.collapsed {
			t.Fatal("the outline did not collapse again when the pane narrowed")
		}
	})

	t.Run("collapsed chrome", func(t *testing.T) {
		a, tt, p := outlinePaneScene(t, longOutlineBody(), 500)
		if !p.collapsed {
			t.Fatal("the body with a scrollbar did not collapse the outline")
		}
		a.bodyText[0].Run(editor.Find)
		find := settleBodyFind(t, a, tt)
		find.Query().Set("sku")
		tt.Frame()
		button, found := tt.AccessByRole(ui.RoleButton, locales.Outline())
		if !found {
			t.Fatal("no restore button with the find bar open")
		}
		body, found := tt.Find(locales.BodyText())
		if !found || button.Bounds.Y+button.Bounds.H > body.Y {
			t.Fatalf("restore button reached into the editor: button=%+v body=%+v", button.Bounds, body)
		}
		bar, found := tt.AccessByRole(ui.RoleGroup, "Find")
		if !found {
			t.Fatal("no find bar in the collapsed pane")
		}
		b, f := button.Bounds, bar.Bounds
		if b.X < f.X+f.W && f.X < b.X+b.W && b.Y < f.Y+f.H && f.Y < b.Y+b.H {
			t.Fatalf("restore button covers the find bar: button=%+v find=%+v", b, f)
		}
	})
}

// TestOutlineNarrowThreshold checks the pane widths at which the outline
// drops value hints and steps aside. The mode comes from the laid-out pane
// now, so each width is drawn for real rather than set on the panel.
func TestOutlineNarrowThreshold(t *testing.T) {
	const body = `{"ok":true}`
	at := func(pane float32) *outlinePanel {
		t.Helper()
		_, _, p := outlinePaneScene(t, body, pane)
		return p
	}
	if p := at(outlineCompactWidth); p.compact || p.collapsed {
		t.Fatalf("at the compact threshold: compact=%t collapsed=%t", p.compact, p.collapsed)
	}
	if p := at(outlineCompactWidth - 1); !p.compact || p.collapsed {
		t.Fatalf("below the compact threshold: compact=%t collapsed=%t", p.compact, p.collapsed)
	}
	if p := at(outlineCollapseWidth); !p.compact || p.collapsed {
		t.Fatalf("at the collapse threshold: compact=%t collapsed=%t", p.compact, p.collapsed)
	}
	if p := at(outlineCollapseWidth - 1); !p.compact || !p.collapsed {
		t.Fatalf("below the collapse threshold: compact=%t collapsed=%t", p.compact, p.collapsed)
	}
	// Restoring the outline by hand holds while the pane stays narrow.
	_, tt, p := outlinePaneScene(t, body, outlineCollapseWidth-1)
	if err := tt.Click(locales.Outline()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.collapsed || !p.compact || !p.expandedNarrow {
		t.Fatalf("restored narrow outline collapsed again: compact=%t collapsed=%t expanded=%t", p.compact, p.collapsed, p.expandedNarrow)
	}
	tt.Resize(outlineCollapseWidth+16, 540)
	for range 3 {
		tt.Frame()
	}
	if p.collapsed || p.expandedNarrow {
		t.Fatalf("a wide pane did not reset the narrow override: collapsed=%t expanded=%t", p.collapsed, p.expandedNarrow)
	}
}

func TestOutlineCommandsRegistered(t *testing.T) {
	ids := map[string]bool{}
	for _, cmd := range globalCommands().entries {
		ids[cmd.id] = true
	}
	for _, id := range []string{"outline.focus", "outline.toggle"} {
		if !ids[id] {
			t.Errorf("%s is not in the command registry", id)
		}
	}
	for _, cmd := range globalCommands().entries {
		if cmd.id == "outline.focus" && cmd.key.key == 0 {
			t.Error("outline.focus has no shortcut")
		}
	}
}
