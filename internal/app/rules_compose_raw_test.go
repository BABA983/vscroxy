package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// rulesApp opens the Rules page on rules, with a path Save can write.
func rulesApp(t *testing.T, rules ...capture.Rule) (*app, *ui.Tester) {
	t.Helper()
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.rules = rules
	a.openRules()
	tt := newTester(t, a.view, 1180, 760)
	setLocale(t, tt, "en-US")
	tt.Frame()
	return a, tt
}

func TestQuickRewriteCompletesAndSaves(t *testing.T) {
	a, tt := rulesApp(t)
	a.flows[0].resBody = `{"data":[{"name":"david"}]}`
	if err := tt.Click(locales.NewRule()); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.RuleChange()+"…"); err != nil {
		t.Fatal(err)
	}
	step(tt) // the address has the focus
	trace := &updateTrace{}
	a.updates.trace = trace
	tt.Type("meth")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	a.updates.trace = nil
	if trace.scans != 0 || trace.syncs != 0 || trace.menuScans != 0 {
		t.Fatalf("completion woke the workspace: %+v", trace)
	}
	if strings.TrimSpace(a.ruleUI.rewrite.when[0]) != "request.method =" {
		t.Fatalf("Tab produced %q", a.ruleUI.rewrite.when)
	}
	n := parseJSON(a.flows[0].resBody).roots[0].children[0].children[0].children[0]
	a.rewriteFromValue(a.flows[0], rewriteJSONPath(n, false), n.value)
	a.picked = 1
	step(tt)
	if err := tt.Click(locales.RuleTry()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.RewriteValue()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	trace = &updateTrace{}
	a.updates.trace = trace
	tt.Type(`lucy`)
	tt.Frame()
	a.updates.trace = nil
	waitInspection(t, tt, func() bool { return tt.HasText(locales.Preview() + " #1 · " + locales.RewriteHits() + " 1 / 0") })
	if trace.scans != 0 || trace.syncs != 0 || trace.menuScans != 0 {
		t.Fatalf("preview woke the workspace: %+v", trace)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(saved) != 1 || !strings.Contains(saved[0].Target, `response.json.data[0].name = "david"`) || !strings.Contains(saved[0].Target, `response.json.data[0].name: lucy`) || a.ruleUI.open {
		t.Fatalf("Enter: %v, %v, %s", saved, err, a.ruleUI.problem)
	}
	if err := tt.Click("Rule 1: " + ruleSummary(a.rules[0])); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.SaveRule()) || a.ruleUI.rewrite.rows[0].value != "lucy" {
		t.Fatal("row did not reopen the editor")
	}
	if err := tt.Click(locales.MatchUrl()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("api.example.com")
	tt.Frame()
	if when := a.ruleUI.rewrite.when; len(when) != 2 || when[0] != "request.host = api.example.com" || !strings.HasPrefix(when[1], "response.json.") {
		t.Fatalf("a wider address must keep the other conditions: %q", when)
	}
}

func TestRewritePreservesUneditedYAML(t *testing.T) {
	const text = "# keep this comment\r\nwhen: request.host = example.com\r\nthen:\r\n  - set: {request.header.X-Mode: demo}\r\n"
	a, tt := rulesApp(t, capture.Rule{Type: capture.RuleRewrite, Target: text})
	a.editRule(0, a.rules[0])
	step(tt)
	a.ruleUI.draft.Disabled = true
	a.saveRule()
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(saved) != 1 || !saved[0].Disabled || saved[0].Target != text {
		t.Fatalf("saving metadata rewrote YAML: %v", err)
	}
}

func TestRewriteFromSearchPreservesExpression(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	tt := newTester(t, a.view, 1440, 760)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	const expression = "(request.method = GET OR request.method = POST) AND response.status >= 500"
	tt.Type(expression)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click(locales.SearchCreateRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := &a.ruleUI.rewrite
	if !a.ruleUI.open || len(d.when) != 1 || d.when[0] != expression || d.rows[0].path != "response.header." {
		t.Fatal("did not carry over the response predicate")
	}
	d.rows[0].path = "request.header.X-Debug"
	a.saveRule()
	if a.ruleUI.problem != locales.RewriteConflict() {
		t.Fatal("expected an actionable phase error", a.ruleUI.problem)
	}
}

// TestRulesFilterHidesNonMatchingRows filters by name, type and URL, says when
// nothing matches, and clears the filter from that empty state.
func TestRulesFilterHidesNonMatchingRows(t *testing.T) {
	list := []capture.Rule{
		{Name: "Alpha", Type: capture.RuleBlock, Match: "/alpha"},
		{Name: "Beta", Type: capture.RuleMapRemote, Match: "/beta"},
	}
	for len(list) < manyRules { // a short list has no filter
		list = append(list, capture.Rule{Type: capture.RuleBlock, Match: fmt.Sprint("/other/", len(list))})
	}
	_, tt := rulesApp(t, list...)
	if !tt.HasText("Rule 1: Alpha") || !tt.HasText("Rule 2: Beta") {
		t.Fatalf("rules did not list before filtering: %q", tt.Texts())
	}
	if err := tt.Click(locales.SearchRules()); err != nil {
		t.Fatalf("the rules list has no filter field: %v", err)
	}
	tt.Frame()
	tt.Type("beta")
	tt.Frame()
	if tt.HasText("Rule 1: Alpha") {
		t.Fatalf("filter kept Alpha, which matches neither name, type nor URL: %q", tt.Texts())
	}
	if !tt.HasText("Rule 2: Beta") {
		t.Fatalf("filter hid Beta, whose name matches: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("no-such-rule")
	tt.Frame()
	if !tt.HasText(locales.NoMatchingRules()) || !tt.HasText(locales.NoRulesMatch("no-such-rule")) {
		t.Fatalf("filtering to nothing did not say so: %q", tt.Texts())
	}
	if err := tt.Click(locales.ClearRuleFilter()); err != nil {
		t.Fatalf("the empty state has no clear button: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Rule 1: Alpha") || !tt.HasText("Rule 2: Beta") {
		t.Fatalf("clearing the filter did not bring the rules back: %q", tt.Texts())
	}
}

// TestRulesMultiSelectDisablesEveryChosenRule chooses a row, adds another with
// Cmd-click, and disables both through the bulk bar, which writes the rules
// file exactly as a single switch does.
func TestRulesMultiSelectDisablesEveryChosenRule(t *testing.T) {
	a, tt := rulesApp(t,
		capture.Rule{Name: "Alpha", Type: capture.RuleBlock, Match: "/alpha"},
		capture.Rule{Name: "Beta", Type: capture.RuleBlock, Match: "/beta"},
		capture.Rule{Name: "Gamma", Type: capture.RuleBlock, Match: "/gamma"},
	)
	if err := tt.Click("Rule 1: Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.HoldModifiers(ui.Cmd)
	if err := tt.Click("Rule 2: Beta"); err != nil {
		t.Fatalf("Cmd-click did not add the second rule: %v", err)
	}
	tt.HoldModifiers(0)
	tt.Frame()
	if !tt.HasText(locales.RulesChosen(2)) || !tt.HasText(locales.DisableSelectedRules()) {
		t.Fatalf("two chosen rules did not show the bulk bar: %q", tt.Texts())
	}
	if err := tt.Click(locales.DisableSelectedRules()); err != nil {
		t.Fatal(err)
	}
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 3 || !saved[0].Disabled || !saved[1].Disabled || saved[2].Disabled {
		t.Fatalf("bulk disable saved %+v", saved)
	}
}

// TestComposeTemplateFillsAnEmptyDraftAndIsGoneOnceDirty fills a new request
// from the Start from menu and hides the menu after the draft has an edit.
func TestComposeTemplateFillsAnEmptyDraftAndIsGoneOnceDirty(t *testing.T) {
	a := workspaceApp()
	a.openCompose()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if !tt.HasText(locales.StartFrom()) {
		t.Fatalf("an empty draft has no Start from menu: %q", tt.Texts())
	}
	if err := tt.Click(locales.StartFrom()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.StartFromPostJSON()); err != nil {
		t.Fatalf("the template menu has no POST JSON: %v", err)
	}
	tt.Frame()
	d := a.requestDocument
	if d == nil || d.composeMethod != "POST" || !strings.Contains(d.composeURL, "https://") ||
		!strings.Contains(d.composeHeaders, "Content-Type: application/json") ||
		!strings.Contains(d.composeBody, "{") {
		t.Fatalf("POST JSON filled %+v (method %q, url %q, headers %q, body %q)", d, d.composeMethod, d.composeURL, d.composeHeaders, d.composeBody)
	}
	a.openCompose()
	step(tt)
	before := a.requestDocument.urlInput.Bounds()
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://api.example.com/dirty")
	tt.Frame()
	if tt.HasText(locales.StartFrom()) {
		t.Fatalf("Start from stayed on a dirty draft: %q", tt.Texts())
	}
	if after := a.requestDocument.urlInput.Bounds(); before.W <= 0 || before != after {
		t.Fatalf("hiding templates moved the URL field: %v -> %v", before, after)
	}
}

// TestComposePasteCurlUsesTheClipboard reads a stubbed clipboard through the
// menu and fills the draft as the cURL importer describes it.
func TestComposePasteCurlUsesTheClipboard(t *testing.T) {
	a := workspaceApp()
	a.openCompose()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.SetClipboard("curl 'https://api.example.com/login' -X POST -H 'X-Bench: yes' -H 'Content-Type: application/json' --data-raw '{\"name\":\"ada\"}'")
	tt.Frame()
	if err := tt.Click(locales.StartFrom()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.PasteCurl()); err != nil {
		t.Fatalf("the Start from menu has no Paste cURL: %v", err)
	}
	tt.Frame()
	d := a.requestDocument
	if d == nil || d.composeMethod != "POST" || d.composeURL != "https://api.example.com/login" ||
		!strings.Contains(d.composeHeaders, "X-Bench: yes") || d.composeBody != `{"name":"ada"}` {
		t.Fatalf("pasted cURL filled %+v (method %q, url %q, headers %q, body %q)", d, d.composeMethod, d.composeURL, d.composeHeaders, d.composeBody)
	}
}

// TestSendIsDisabledWithoutAHost disables Send on the empty https:// draft
// instead of sending it only to report a setup failure.
func TestSendIsDisabledWithoutAHost(t *testing.T) {
	a := workspaceApp()
	a.openCompose()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	var send ui.AccessInfo
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleButton && item.Name == locales.Send() {
			send = item
		}
	}
	if send.Name == "" || !send.Disabled {
		t.Fatalf("Send is not disabled on an empty URL: %+v", send)
	}
	if send.Description != locales.SendNeedsHost() {
		t.Fatalf("Send does not say why it is disabled: %q", send.Description)
	}
	tt.ClickAt(ui.Point{X: send.Bounds.X + send.Bounds.W/2, Y: send.Bounds.Y + send.Bounds.H/2})
	tt.Frame()
	if a.requestDocument.composeWaiting || a.requestDocument.sentSet || tt.HasText(locales.NoProxyRunningStartCapture()) {
		t.Fatalf("the disabled Send still started a request: waiting=%v sent=%v", a.requestDocument.composeWaiting, a.requestDocument.sentSet)
	}
	a.requestDocument.setURL("https://api.example.com")
	for _, waiting := range []bool{false, true, false} {
		a.requestDocument.composeWaiting = waiting
		a.requestDocument.publishSend()
		step(tt)
		label := locales.Send()
		if waiting {
			label = locales.Sending()
		}
		for _, name := range []string{label, locales.MoreSendOptions()} {
			button, ok := tt.AccessNamed(name)
			if !ok || button.Disabled != waiting || button.Description == locales.SendNeedsHost() {
				t.Fatalf("waiting=%v: stale %q button: %+v", waiting, name, button)
			}
		}
	}
}

// TestRawJoinsThePaneRowsOnlyWithRoom checks both panes: at a wide width Raw
// is a tab of the first row; at the narrow inspector width it is in More.
func TestRawJoinsThePaneRowsOnlyWithRoom(t *testing.T) {
	a := workspaceApp()
	// A spilled body leaves the captured request read-only, the pane that
	// has the Raw request view.
	a.flows[0].reqFile = "/nonexistent/read-only-body"
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	a.workbench.focused = true
	step(tt)
	tt.Frame()
	if _, ok := tt.Find("Request pane: Raw"); !ok {
		t.Fatalf("Raw is not a request tab at the wide width: %q", tt.Texts())
	}
	if _, ok := tt.Find("Response pane: Raw"); !ok {
		t.Fatalf("Raw is not a response tab at the wide width: %q", tt.Texts())
	}
	if err := tt.Click(locales.ResponsePaneOptions()); err != nil {
		t.Fatalf("the wide response row has no More menu: %v", err)
	}
	tt.Frame()
	for _, item := range tt.Menu() {
		if item == locales.Raw() {
			t.Fatal("More lists Raw while Raw is in the response row")
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.workbench.focused = false
	step(tt)
	tt.Frame()
	if _, ok := tt.Find("Request pane: Raw"); ok {
		t.Fatal("Raw stayed in the request row at the narrow width")
	}
	if err := tt.Click(locales.RequestPaneOptions()); err != nil {
		t.Fatalf("the narrow request row has no More menu: %v", err)
	}
	tt.Frame()
	if err := chooseMenu(tt, locales.Raw()); err != nil {
		t.Fatalf("More does not list Raw: %v", err)
	}
	if a.inspect.tab[0] != composeTabRaw {
		t.Fatalf("choosing Raw from More selected tab %d", a.inspect.tab[0])
	}
	if _, ok := tt.Find("Response pane: Raw"); ok {
		t.Fatal("Raw stayed in the response row at the narrow width")
	}
	if err := tt.Click(locales.ResponsePaneOptions()); err != nil {
		t.Fatalf("the narrow response row has no More menu: %v", err)
	}
	tt.Frame()
	if err := chooseMenu(tt, locales.Raw()); err != nil {
		t.Fatalf("response More does not list Raw: %v", err)
	}
	if a.inspect.tab[1] != resViewRaw {
		t.Fatalf("choosing Raw from the response More selected tab %d", a.inspect.tab[1])
	}
}
