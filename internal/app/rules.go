package app

import (
	"cmp"
	"crypto/rand"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"golang.org/x/net/http/httpguts"
)

// ruleFilter narrows the Rules list to one tool's kinds. It is a view
// filter: it is not saved with the rules, and Clear returns to all of them.
type ruleFilter uint8

const (
	ruleFilterAll ruleFilter = iota
	ruleFilterMapLocal
	ruleFilterMapRemote
	ruleFilterBreakpoints
	ruleFilterNetwork
)

// ruleEditor is the Rules page of Tools: the rule being edited and the
// request the rules are tested against.
type ruleEditor struct {
	rewrite        rewriteDraft
	open, deleting bool
	index          int // -1 is a new, unsaved rule
	draft          capture.Rule
	kind           string
	filter         ruleFilter
	status         string
	statusValue    float64
	delay          string
	color          string
	headers        string
	problem        string
	unsavedMock    string
	test           string // see ruleTest
	testBody       string
	apps           string // the draft's Apps, comma-separated
	network        networkDraft
	networkPreset  string // copies values, never links a saved rule to a preset
	// body edits a Map Local file's response, read from bodyFor as bodyText;
	// nil for a folder or a file it cannot edit, as bodyNote says.
	body               *editor.State
	bodyFor, bodyText  string
	bodyNote           string
	bodyDir, bodyFresh bool            // bodyFresh: the file does not exist yet
	collapsed          map[string]bool // folder paths closed in the list
	query              string
	chosen             *ui.Set[any] // rule indices; folders are names
	deletingSelected   bool
	// draftRev counts the drafts seeded into the editor, so the form is
	// made anew when another rule (or the saved one) is shown.
	draftRev int
}

var ruleTypes = []capture.RuleType{capture.RuleMapLocal, capture.RuleMapRemote, capture.RuleBlock, capture.RuleScript, capture.RuleCodeMock, capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage, capture.RuleNetwork, capture.RuleRewrite}
var ruleLabels = []string{"Map Local", "Map Remote", "Block", "Script", "Code Mock", "Request breakpoint", "Response breakpoint", "WebSocket message breakpoint", "Network conditions", "Rewrite"}
var ruleIcons = []*ui.SVG{fileInputIcon, lucide.ArrowRightLeft(), lucide.Ban(), scriptsIcon, scriptsIcon, breakIcon, breakIcon, breakIcon, networkIcon, lucide.Replace()}
var hideIcon = lucide.EyeOff()
var rulesIcon = lucide.SlidersHorizontal()

func ruleLabel(kind capture.RuleType) string {
	if i := slices.Index(ruleTypes, kind); i >= 0 {
		return ruleLabels[i]
	}
	return string(kind)
}

// matches reports whether a rule of kind belongs to the filtered tool.
func (f ruleFilter) matches(kind capture.RuleType) bool {
	switch f {
	case ruleFilterMapLocal:
		return kind == capture.RuleMapLocal
	case ruleFilterMapRemote:
		return kind == capture.RuleMapRemote
	case ruleFilterBreakpoints:
		return kind == capture.RuleBreak || kind == capture.RuleBreakResponse || kind == capture.RuleBreakMessage
	case ruleFilterNetwork:
		return kind == capture.RuleNetwork
	}
	return true
}

// kind is the rule a new draft gets while the filter is on.
func (f ruleFilter) kind() capture.RuleType {
	switch f {
	case ruleFilterMapLocal:
		return capture.RuleMapLocal
	case ruleFilterMapRemote:
		return capture.RuleMapRemote
	case ruleFilterBreakpoints:
		return capture.RuleBreak
	case ruleFilterNetwork:
		return capture.RuleNetwork
	}
	return capture.RuleMapRemote
}

// label is the tool's name in the filter line and the palette.
func (f ruleFilter) label() string {
	switch f {
	case ruleFilterMapLocal:
		return locales.MapLocalRules()
	case ruleFilterMapRemote:
		return locales.MapRemoteRules()
	case ruleFilterBreakpoints:
		return locales.BreakpointRules()
	case ruleFilterNetwork:
		return locales.NetworkConditionsRules()
	}
	return locales.Rules()
}

func (a *app) discardRuleDraft() {
	if a.ruleUI.unsavedMock != "" {
		_ = os.Remove(a.ruleUI.unsavedMock)
		a.ruleUI.unsavedMock = ""
	}
}

// editRule shows r, the rule at index or a new one for -1, in the editor.
func (a *app) editRule(index int, r capture.Rule) {
	a.discardRuleDraft()
	e := &a.ruleUI
	e.open, e.deleting, e.index, e.draft, e.kind = true, false, index, r, ruleLabel(r.Type)
	e.rewrite = newRewriteDraft(r)
	e.draftRev++
	if e.chosen == nil {
		e.chosen = ui.NewSet[any]()
	}
	e.status, e.headers, e.problem = strconv.Itoa(cmp.Or(r.Status, 200)), request.HeaderBlock(r.Headers), ""
	e.delay = strconv.FormatInt(r.DelayMS, 10)
	e.color = cmp.Or(r.Color, "None")
	e.statusValue, _ = strconv.ParseFloat(e.status, 64)
	// The draft must not edit the saved rule's slices in place.
	e.draft.Apps, e.draft.When = nil, slices.Clone(r.When)
	e.apps = strings.Join(r.Apps, ", ")
	e.network, e.networkPreset = newNetworkDraft(capture.Throttle{}), ""
	if r.Network != nil {
		e.network = newNetworkDraft(*r.Network)
		e.draft.Network = new(*r.Network)
	}
	e.body, e.bodyFor = nil, ""
	if e.collapsed == nil {
		e.collapsed = map[string]bool{}
	}
}

// loadRuleBody reads the draft's Map Local file into the body editor when
// the target changed, unless the body has edits the new target would lose.
func (a *app) loadRuleBody() {
	e := &a.ruleUI
	target := strings.TrimSpace(e.draft.Target)
	if e.body != nil && (e.bodyFor == target || e.ruleBodyEdited()) {
		return
	}
	if e.body == nil && e.bodyFor == target && (e.bodyDir || e.bodyNote != "") {
		return
	}
	e.body, e.bodyFor, e.bodyText, e.bodyNote, e.bodyDir, e.bodyFresh = nil, target, "", "", false, false
	var data []byte
	if target == "" {
		e.bodyFresh = true
		e.bodyNote = locales.SavingCreatesMock()
	} else if info, err := os.Stat(target); err == nil && info.IsDir() {
		e.bodyDir = true
		return
	} else if errors.Is(err, os.ErrNotExist) {
		e.bodyFresh = true
		e.bodyNote = locales.SavingCreatesFile()
	} else if err != nil {
		e.bodyNote = locales.CannotReadFile(err.Error())
		return
	} else if info.Size() > 8<<20 {
		e.bodyNote = locales.LargerThan8Mib()
		return
	} else if data, err = os.ReadFile(target); err != nil {
		e.bodyNote = locales.CannotReadFile(err.Error())
		return
	} else if !utf8.Valid(data) {
		e.bodyNote = locales.BinaryContentEditOutside()
		return
	}
	e.bodyText = string(data)
	buf := editor.NewBuffer(e.bodyText)
	if strings.EqualFold(filepath.Ext(target), ".json") || jsontext.Value(data).IsValid() {
		buf.SetLanguage(editor.LanguageNamed("json"))
	} else {
		buf.SetLanguage(editor.LanguageNamed(strings.TrimPrefix(filepath.Ext(target), ".")))
	}
	e.body = &editor.State{Buffer: buf, Label: locales.ResponseBody(), Placeholder: `{"ok": true}`}
}

// ruleBodyEdited reports whether the body editor has changes to write.
func (e *ruleEditor) ruleBodyEdited() bool {
	return e.body != nil && documentText(e.body.Buffer) != e.bodyText
}

// openRules shows Tools on Rules with every kind, keeping the rule being
// edited.
func (a *app) openRules() {
	a.ruleUI.filter = ruleFilterAll
	a.showRules()
}

// openRulesFiltered shows Rules with one tool's kinds in front. The palette
// and the Tools menu call it; the filter is a view, not a saved setting.
func (a *app) openRulesFiltered(filter ruleFilter) {
	a.ruleUI.filter = filter
	a.ruleUI.open = false
	a.showRules()
}

// showRules opens the page without changing its filter.
func (a *app) showRules() {
	if !a.ruleUI.open && a.ruleUI.filter != ruleFilterAll {
		if rows := a.ruleRows(); len(rows) > 0 {
			a.editRule(rows[0], a.rules[rows[0]])
		}
	}
	a.openTools("rules")
}

func (a *app) ruleFromFlow(f flow, kind capture.RuleType) {
	if kind == capture.RuleRewrite {
		a.rewriteFromValue(f, "request.header.", "")
		return
	}
	r := capture.Rule{Name: ruleLabel(kind) + " " + f.path, Type: kind, Match: f.url, Method: f.method}
	if kind == capture.RuleMapLocal {
		if a.rulesPath == "" {
			a.warn(locales.RulesStorageIsUnavailable())
			return
		}
		var err error
		r, err = capture.NewMockRule(filepath.Join(filepath.Dir(a.rulesPath), "mocks"), capture.Flow{
			Method: f.method, URL: f.url, Path: f.path, Status: f.status, Kind: f.kind,
			ResponseBody: f.resBody, ResponseBodyFile: f.resFile, ResponseBodySize: f.resSize, ResponseHeader: f.respHeader,
		})
		if err != nil {
			a.fail(locales.CreateMock(), err)
			return
		}
	}
	if capture.ScenarioRule(kind) {
		r.Scenario = capture.ActiveScenario(a.rules)
	}
	a.editRule(-1, r)
	if kind == capture.RuleMapLocal {
		a.ruleUI.unsavedMock = r.Target
	}
	a.openTools("rules")
}

func (a *app) applyRuleChanges(next []capture.Rule) bool {
	return a.applyRuleChangesWithDrop(next, nil)
}

// applyRuleChangesWithDrop applies the rules and gives the undo element
// cleanup for files that only the rules can still reach.
func (a *app) applyRuleChangesWithDrop(next []capture.Rule, drop func()) bool {
	if a.rulesPath == "" {
		a.ruleUI.problem = locales.RulesStorageUnavailable()
		return false
	}
	if err := a.writeRulesWithDrop(next, drop); err != nil {
		a.ruleUI.problem = err.Error()
		return false
	}
	a.rules = next
	if a.srv != nil {
		a.srv.SetRules(next)
	}
	a.ruleUI.problem = ""
	a.done(locales.RulesSavedApplyToNew())
	return true
}

func (a *app) saveRule() {
	e := &a.ruleUI
	r := e.draft
	r.Type = ruleTypes[slices.Index(ruleLabels, e.kind)]
	if r.Type == capture.RuleRewrite {
		a.saveRewrite()
		return
	}
	r.Match, r.Method = strings.TrimSpace(r.Match), strings.ToUpper(strings.TrimSpace(r.Method))
	r.Apps = nil
	for app := range strings.SplitSeq(e.apps, ",") {
		if app = strings.TrimSpace(app); app != "" {
			r.Apps = append(r.Apps, app)
		}
	}
	r.When = nil
	for _, h := range e.draft.When {
		if h.Name = strings.TrimSpace(h.Name); h.Name != "" {
			if h.Op == rules.HeaderPresent {
				h.Value = ""
			}
			r.When = append(r.When, h)
		}
	}
	r.Target = strings.TrimSpace(r.Target)
	r.Scenario = strings.TrimSpace(r.Scenario)
	if r.Type == capture.RuleBreak || r.Type == capture.RuleBreakResponse || r.Type == capture.RuleBreakMessage {
		r.Scenario = ""
	}
	if r.Type != capture.RuleBreakMessage {
		r.Direction = ""
	}
	r.Network = nil
	if r.Type == capture.RuleNetwork {
		conditions, err := e.network.value()
		if err != nil {
			e.problem = err.Error()
			return
		}
		conditions.Name = "Rule"
		r.Network = &conditions
	}
	// Joining an active group inherits its group state, never its Disabled flags.
	r.ScenarioActive = r.Scenario != "" && r.Scenario == capture.ActiveScenario(a.rules)
	r.Status, r.Headers, r.DelayMS, r.Color = 0, nil, 0, ""
	if e.color != "" && e.color != "None" {
		r.Color = e.color
	}
	if r.Type == capture.RuleMapLocal {
		if delay := strings.TrimSpace(e.delay); delay != "" {
			ms, err := strconv.ParseInt(delay, 10, 64)
			if err != nil || ms < 0 || ms > 60_000 {
				e.problem = locales.DelayRange()
				return
			}
			r.DelayMS = ms
		}
		status, err := strconv.Atoi(e.status)
		if err != nil {
			e.problem = locales.ResponseStatusRange()
			return
		}
		r.Status = status
		// Unlike the permissive request editor, a saved rule must not drop
		// a malformed header line silently.
		for line := range strings.SplitSeq(e.headers, "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.Contains(line, ":") {
				e.problem = locales.ResponseHeadersFormat()
				return
			}
		}
		r.Headers = request.ParseHeaderBlock(e.headers)
		if r.Target == "" && e.ruleBodyEdited() {
			if a.rulesPath == "" {
				e.problem = locales.RulesStorageUnavailable()
				return
			}
			ext := ".txt"
			if jsontext.Value(documentText(e.body.Buffer)).IsValid() {
				ext = ".json"
			}
			r.Target = filepath.Join(filepath.Dir(a.rulesPath), "mocks", rand.Text()+ext)
		}
	} else if r.Type != capture.RuleMapRemote && r.Type != capture.RuleScript && r.Type != capture.RuleCodeMock {
		r.Target = ""
	}
	r.PathFrom, r.PathTo = strings.TrimSpace(r.PathFrom), strings.TrimSpace(r.PathTo)
	if r.Type != capture.RuleMapRemote {
		r.PathTo, r.KeepHost = "", false
		if r.Type != capture.RuleMapLocal || !e.bodyDir {
			r.PathFrom = ""
		}
	}
	if r.Type != capture.RuleMapLocal || !e.bodyDir {
		r.NoFallback = false
	}
	if r.Type != capture.RuleBlock {
		r.Block = ""
	}
	next := slices.Clone(a.rules)
	index := e.index
	if index < 0 {
		index = len(next)
		next = append(next, r)
	} else {
		next[index] = r
	}
	if r.Type == capture.RuleMapLocal && e.ruleBodyEdited() {
		// The rule must be valid before its file changes.
		if err := capture.ValidateRules(next); err != nil {
			e.problem = err.Error()
			return
		}
		if err := os.MkdirAll(filepath.Dir(r.Target), 0o700); err != nil {
			e.problem = locales.WriteResponseFile(err.Error())
			return
		}
		body := documentText(e.body.Buffer)
		if err := store.WriteFile(r.Target, []byte(body)); err != nil {
			e.problem = locales.WriteResponseFile(err.Error())
			return
		}
		if r.Target != strings.TrimSpace(e.draft.Target) { // a new file in mocks
			// The draft owns it from now on, and loses it unless saved.
			e.draft.Target, e.unsavedMock = r.Target, r.Target
		}
		e.bodyText, e.bodyFresh = body, false
	}
	if a.applyRuleChanges(next) {
		if e.unsavedMock == r.Target {
			e.unsavedMock = "" // the rule now owns this file
		}
		a.editRule(index, r)
	}
}

// moveRules puts the rules at rows before the one at to, which changes which
// rule wins. The rule being edited stays in the editor, unsaved edits too.
func (a *app) moveRules(rows []int, to int) {
	var order, moved []int // old indexes in their new order
	at := to
	for i := range a.rules {
		if slices.Contains(rows, i) {
			moved = append(moved, i)
			if i < to {
				at--
			}
		} else {
			order = append(order, i)
		}
	}
	order = slices.Insert(order, at, moved...)
	next := make([]capture.Rule, len(order))
	for i, old := range order {
		next[i] = a.rules[old]
	}
	if a.applyRuleChanges(next) && a.ruleUI.index >= 0 {
		a.ruleUI.index = slices.Index(order, a.ruleUI.index)
	}
}

func (a *app) switchRule(i int, on bool) bool {
	next := slices.Clone(a.rules)
	next[i].Disabled = !on
	if !a.applyRuleChanges(next) {
		return false
	}
	if a.ruleUI.index == i {
		a.ruleUI.draft.Disabled = !on
	}
	return true
}

func (a *app) browseRuleFile(folder bool) {
	title := locales.ChooseLocalResponseFile()
	if folder {
		title = locales.ChooseResponseFolder()
	}
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, Directory: folder})
		if err != nil {
			a.fail(locales.ChooseResponse(), err)
			return
		}
		if len(paths) > 0 {
			a.win.Update(func() { a.ruleUI.draft.Target = paths[0] })
		}
	})
}

func (a *app) selectRuleScenario(name string) {
	next, err := capture.SelectScenario(a.rules, name)
	if err != nil {
		a.ruleUI.problem = err.Error()
		return
	}
	if a.applyRuleChanges(next) {
		// Keep unsaved editor content, but do not retain stale selection metadata.
		r := &a.ruleUI.draft
		r.ScenarioActive = r.Scenario != "" && r.Scenario == name
	}
}

// ruleTest is the request the rules are tested against, written as
//
//	[METHOD] URL [@ App]; Header: value; …
//
// The method is GET and the scheme https when left out. ok is false while it
// is not one.
func ruleTest(s string) (req rules.Request, ok bool) {
	parts := strings.Split(s, ";")
	first := strings.TrimSpace(parts[0])
	if at := strings.Index(first, " @"); at >= 0 {
		req.App = strings.TrimSpace(first[at+2:])
		first = strings.TrimSpace(first[:at])
	}
	req.Method = "GET"
	if m, rest, found := strings.Cut(first, " "); found && !strings.Contains(m, "/") {
		req.Method, first = m, strings.TrimSpace(rest)
	}
	if !strings.Contains(first, "://") {
		first = "https://" + first
	}
	u, err := url.Parse(first)
	if err != nil || u.Hostname() == "" || !slices.Contains([]string{"http", "https", "ws", "wss"}, u.Scheme) || u.User != nil || u.Fragment != "" || !httpguts.ValidHeaderFieldName(req.Method) {
		return rules.Request{}, false
	}
	req.URL, req.Host = u.String(), u.Hostname()
	req.Header = http.Header{}
	for _, part := range parts[1:] {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		name, value, found := strings.Cut(part, ":")
		if name = strings.TrimSpace(name); !found || !httpguts.ValidHeaderFieldName(name) {
			return rules.Request{}, false
		}
		req.Header.Add(name, strings.TrimSpace(value))
	}
	return req, true
}

// ruleRows are the rules the page lists, by index: on Mocks, only the
// Map Local and Code Mock rules.
func (a *app) ruleRows() []int {
	var rows []int
	for i, r := range a.rules {
		if a.toolsPage == "mocks" && r.Type != capture.RuleMapLocal && r.Type != capture.RuleCodeMock {
			continue
		}
		if a.toolsPage == "rules" && !a.ruleUI.filter.matches(r.Type) {
			continue
		}
		rows = append(rows, i)
	}
	return rows
}

// ruleTestInfo is what the test request's GraphQL body says: the operations
// it offers, so a preview can pick one, and why they could not be read.
type ruleTestInfo struct {
	operations []string
	problem    string
}

// rulePreviewKey is the mark a rule row shows when the test request is tried:
// the step it acts in, and whether anything is being tried at all.
type rulePreviewKey struct {
	step    int
	testing bool
}

// sameRuleTest tells two test readings alike.
func sameRuleTest(a, b ruleTestInfo) bool {
	return a.problem == b.problem && slices.Equal(a.operations, b.operations)
}

// The preview uses matching conditions and network settings, not the
// response headers. Own the mutable inputs so edits compare against the
// previous values, even when the rule itself wasn't replaced.
func (a *app) previewRulesSnapshot() []capture.Rule {
	snapshot := slices.Clone(a.rules)
	for i := range snapshot {
		r := &snapshot[i]
		r.Headers = nil
		r.Apps = slices.Clone(r.Apps)
		r.When = slices.Clone(r.When)
		if r.Network != nil {
			network := *r.Network
			r.Network = &network
		}
	}
	return snapshot
}

// rulesPage is the rules in the order they are tried beside the one being
// edited. Testing a request numbers the rules that act on it in the order
// they act, and fades the others. Mocks is the same page for the Map Local
// rules alone.
func (a *app) rulesPage(t *ui.Theme, top float32, active bool) {
	e := &a.ruleUI
	mocks := a.toolsPage == "mocks"
	if e.index >= len(a.rules) { // the rules were reloaded from disk
		a.discardRuleDraft()
		e.open, e.index = false, -1
	}
	rows := a.ruleRows()
	// Mocks shows a local response rule, including a new unsaved one. A
	// typed Rules filter likewise closes a draft of another kind, so the
	// list and its editor always describe the same tool.
	if e.open && e.index >= 0 && !slices.Contains(rows, e.index) {
		e.open = false
	}
	if mocks && e.open && e.index < 0 && e.kind != "Map Local" && e.kind != "Code Mock" {
		e.open = false
	}
	if !mocks && e.filter != ruleFilterAll && e.open && e.index < 0 && !e.filter.matches(e.draft.Type) {
		e.open = false
	}
	if !e.open && len(rows) > 0 && (mocks || e.filter != ruleFilterAll) {
		a.editRule(rows[0], a.rules[rows[0]])
	}
	if e.chosen == nil {
		e.chosen = ui.NewSet[any]()
	}
	title, kind := locales.Rules(), e.filter.kind()
	if mocks {
		title, kind = locales.Mocks(), capture.RuleMapLocal
	}
	requestText := observeField(&e.test)
	body := observeField(&e.testBody)
	ui.Watch(requestText.Get, func(value, _ string) { e.test = value })
	ui.Watch(body.Get, func(value, _ string) { e.testBody = value })
	testing := ui.NewMemo(func() bool {
		_, ok := ruleTest(requestText.Get())
		return ok
	})
	test := ui.NewMemoFunc(func() ruleTestInfo {
		var tested ruleTestInfo
		req, ok := ruleTest(requestText.Get())
		if !ok {
			return tested
		}
		ops, err := graphql.RequestOperations(req.Method, req.URL, cmp.Or(req.Header.Get("Content-Type"), "application/json"), body.Get())
		if err != nil {
			tested.problem = err.Error()
			return tested
		}
		for _, op := range ops {
			if op.Name != "" {
				tested.operations = append(tested.operations, op.Name)
			}
		}
		return tested
	}, sameRuleTest)
	saved := projection(a.previewRulesSnapshot, func(x, y []capture.Rule) bool { return reflect.DeepEqual(x, y) })
	breaking := observeField(&a.breakOn)
	preview := ui.NewMemoFunc(func() []capture.RulePreview {
		req, ok := ruleTest(requestText.Get())
		if !ok {
			return nil
		}
		req.Operations = test.Get().operations
		return capture.PreviewRules(saved.Get(), req, breaking.Get())
	}, slices.Equal)

	overview := observeValue(func() bool { return !e.open && !mocks && e.filter == ruleFilterAll }).Get
	testVisible := ui.NewSignal(e.test != "")
	ui.Column().Style(style.Width(300), style.Grow(func() float32 {
		if overview() {
			return 1
		}
		return 0
	}), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			uikit.Heading(title).Style(style.Grow(1))
			ui.Show(overview, func() {
				ui.DynamicOn(testVisible.Get, func(shown bool) {
					label := locales.TestARequest()
					if shown {
						label = locales.Close()
					}
					uikit.LinkButton(label).OnClick(func() {
						testVisible.Set(!shown)
						if shown {
							requestText.Set("")
							body.Set("")
						}
					})
				})
				uikit.MoreMenu(locales.RuleActions(), func(m *ui.Menu) {
					m.Item(locales.Mocks()).OnClick(act(func() { a.openTools("mocks") }))
					m.Item(locales.Scenarios()).OnClick(act(func() { a.openTools("scenarios") }))
					m.Item(locales.Scripts()).OnClick(act(func() { a.openTools("scripts") }))
				})
			}, func() {
				if !mocks {
					uikit.LinkButton(locales.Back()).OnClick(act(func() {
						a.discardRuleDraft()
						e.filter = ruleFilterAll
						requestText.Set("")
						body.Set("")
						e.finishRewrite()
					}))
				}
			})
			uikit.RowIconButton(locales.NewRule(), locales.NewRule(), plusIcon).OnClick(act(func() { a.editRule(-1, capture.Rule{Type: kind}) }))
		})
		ui.Show(observeValue(func() bool { return !mocks && e.filter != ruleFilterAll }).Get, func() {
			uikit.TextActionRow(uikit.SpaceXS, func() ui.Element {
				return uikit.Meta(derive(func() string { return locales.RulesShowingOnly(e.filter.label()) }).Get)
			}, func() {
				uikit.LinkButton(locales.Clear()).OnClick(act(func() {
					e.filter, e.open = ruleFilterAll, false
				}))
			})
		})
		ui.Show(overview, func() { a.quickRewrite(t) })
		ui.Show(func() bool { return !overview() || testVisible.Get() }, func() {
			testInput := uikit.Input(requestText)
			testInput.Placeholder(locales.TestUrlPlaceholder())
			uikit.Tip(testInput.Element, locales.MethodUrlAppHeaderValue()+"\n"+locales.TestGetHttpsApiExample())
			testInput.Label(locales.TestARequest()).Style(style.Font(uikit.FontMono), style.Width(style.Fill))
			ui.Show(derive(func() bool {
				return e.draft.Operation != "" || slices.ContainsFunc(a.rules, func(r capture.Rule) bool { return r.Operation != "" })
			}).Get, func() {
				body := uikit.TextArea(body, locales.TestGraphqlBody())
				body.Placeholder(`{"query":"query Search { items { id } }"}`)
				uikit.Tip(body.Element, locales.PostUsesJsonByDefault())
				body.Style(style.Height(80), style.Width(style.Fill), style.Font(uikit.FontMono))
				ui.Show(func() bool { return testing.Get() && test.Get().problem != "" }, func() {
					uikit.Hint(func() string { return locales.GraphqlNotVerified(test.Get().problem) })
				})
			})
			ui.DynamicOn(ui.NewMemo(func() string {
				if strings.TrimSpace(requestText.Get()) == "" {
					if mocks {
						return locales.LocalFilesAndCodeMocks()
					}
					return locales.RulesAreTriedFromThe()
				}
				if !testing.Get() {
					return locales.EnterAUrlThenApp()
				}
				acting := 0
				for _, p := range preview.Get() {
					acting += min(p.Step, 1)
				}
				if acting > 0 {
					return locales.RulesActInOrder(acting)
				}
				return locales.NoRuleActs()
			}).Get, func(summary string) {
				uikit.Meta(summary).Style(style.SingleLine(true))
			})
			ui.For(func() []capture.RulePreview {
				var out []capture.RulePreview
				for _, p := range preview.Get() {
					if p.Step > 0 && p.Reason != "" {
						out = append(out, p)
					}
				}
				return out
			}, func(p capture.RulePreview) int { return p.Index }, func(p capture.RulePreview) {
				uikit.Meta(p.Reason)
			})
		})
		ui.Show(derive(func() bool { return len(a.scenarioNames()) > 0 }).Get, a.ruleScenario)
		ui.Show(func() bool { return !overview() || len(saved.Get()) > 0 }, func() { a.ruleSearch(t) })
		a.ruleBulkBar()
		ui.Show(derive(func() bool {
			return strings.TrimSpace(e.query) != "" && !slices.ContainsFunc(a.ruleListRows(), func(row ruleListRow) bool { return row.index >= 0 })
		}).Get,

			func() {
				uikit.EmptyState(locales.NoMatchingRules(), locales.NoRulesMatch(strings.TrimSpace(e.query)), func() {
					uikit.PrimaryButton(locales.ClearRuleFilter()).OnClick(act(func() {
						e.query = ""
						e.chosen.Clear()
					}))
				})
			}, func() {
				a.ruleList(t, preview, testing)
			})
	})
	ui.Show(func() bool { return !overview() }, func() {
		ui.Divider()
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
			ui.DynamicOn(derive(func() string { return e.detailKey() }).Get, func(string) {
				if !e.open {
					empty, hint := locales.NoRules(), locales.RulesEmptyHint()
					if mocks {
						empty, hint = locales.NoMocks(), locales.MocksEmptyHint()
					}
					uikit.EmptyState(empty, hint, func() {
						uikit.PrimaryButton(locales.NewRule()).OnClick(act(func() { a.editRule(-1, capture.Rule{Type: kind}) }))
					})
					return
				}
				a.ruleDetail(t)
			})
		})
	})
	uikit.ConfirmDialog(bindField(&e.deleting), func() uikit.ConfirmOptions {
		return uikit.ConfirmOptions{
			Title:         locales.DeleteRuleTitle(),
			Message:       locales.DeleteRuleMessage(),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.Delete(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				e.deleting = false
				next := slices.Delete(slices.Clone(a.rules), e.index, e.index+1)
				if a.applyRuleChanges(next) {
					e.open = false
					if rows := a.ruleRows(); len(rows) > 0 {
						at, _ := slices.BinarySearch(rows, e.index)
						i := rows[min(at, len(rows)-1)]
						a.editRule(i, next[i])
					}
				}
			}),
		}
	})
	uikit.ConfirmDialog(bindField(&e.deletingSelected), func() uikit.ConfirmOptions {
		indices := a.selectedRuleIndexes()
		return uikit.ConfirmOptions{
			Title:         locales.DeleteSelectedRulesTitle(len(indices)),
			Message:       locales.DeleteSelectedRulesMessage(),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.Delete(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				if len(indices) > 0 {
					a.deleteSelectedRules(indices)
					return
				}
				e.deletingSelected = false
			}),
		}
	})
	// The Tools window's menu takes the Save shortcut first.
	ui.Shortcut(ui.Cmd, ui.KeyS, act(func() {
		if e.open {
			a.saveRule()
		}
	}))
}

// detailKey names the draft the form edits: another rule, a kind other than
// the form's, or a draft seeded again makes the form anew.
func (e *ruleEditor) detailKey() string {
	return fmt.Sprintf("%t/%d/%d/%s", e.open, e.index, e.draftRev, e.kind)
}

// ruleSearch filters the list by name, type or match URL. It is above the
// list, so Ctrl/Cmd+F in this page reaches it without a global shortcut.
func (a *app) ruleSearch(t *ui.Theme) {
	e := &a.ruleUI
	ui.Row().Children(func() {
		field, input := uikit.SearchFieldInput(bindField(&e.query), locales.SearchRules(), locales.SearchRules(), false)
		field.Style(style.Width(style.Fill))
		input.OnChange(act(func() { e.chosen.Clear() }))
		input.OnShortcut(0, ui.KeyEscape, func() {
			if e.query == "" {
				return
			}
			e.query = ""
			e.chosen.Clear()
			changed()
		})
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { field.Focus() })
	})
}

// selectedRuleIndexes are the chosen rule rows, with folder keys and rules
// the filter hides left out.
func (a *app) selectedRuleIndexes() []int {
	rows := a.ruleListRows()
	var indices []int
	for _, key := range a.ruleUI.chosen.Keys() {
		i, ok := key.(int)
		if !ok {
			continue
		}
		if slices.ContainsFunc(rows, func(row ruleListRow) bool { return row.index == i }) {
			indices = append(indices, i)
		}
	}
	slices.Sort(indices)
	return indices
}

// ruleBulkBar switches or deletes every chosen rule at once, once two are
// chosen, as the capture table's selection bar does.
func (a *app) ruleBulkBar() {
	e := &a.ruleUI
	ui.Show(derive(func() bool { return len(a.selectedRuleIndexes()) >= 2 }), func() {
		indices := a.selectedRuleIndexes()
		uikit.TextActionRow(uikit.SpaceS, func() ui.Element {
			return uikit.Caption(locales.RulesChosen(len(indices)))
		}, func() {
			uikit.CompactButton(locales.EnableSelectedRules()).OnClick(act(func() { a.setSelectedRulesDisabled(indices, false) }))
			uikit.CompactButton(locales.DisableSelectedRules()).OnClick(act(func() { a.setSelectedRulesDisabled(indices, true) }))
			uikit.CompactButton(locales.DeleteSelectedRules()).OnClick(act(func() { e.deletingSelected = true }))
		})
	})
}

// setSelectedRulesDisabled writes the chosen rules through the same save path
// a single switch uses, keeping unsaved editor content.
func (a *app) setSelectedRulesDisabled(indices []int, disabled bool) {
	next := slices.Clone(a.rules)
	for _, i := range indices {
		next[i].Disabled = disabled
	}
	if !a.applyRuleChanges(next) {
		return
	}
	e := &a.ruleUI
	if e.index >= 0 && slices.Contains(indices, e.index) {
		e.draft.Disabled = disabled
	}
}

// deleteSelectedRules removes the chosen rules after confirmation, closing an
// editor that showed one of them.
func (a *app) deleteSelectedRules(indices []int) {
	next := slices.Clone(a.rules)
	for _, indice := range slices.Backward(indices) {
		next = slices.Delete(next, indice, indice+1)
	}
	if !a.applyRuleChanges(next) {
		return
	}
	e := &a.ruleUI
	e.chosen.Clear()
	e.deletingSelected = false
	if e.index >= 0 && slices.Contains(indices, e.index) {
		e.finishRewrite()
		if rows := a.ruleRows(); len(rows) > 0 {
			a.editRule(rows[0], a.rules[rows[0]])
		}
		return
	}
	if e.index >= 0 {
		for _, i := range indices {
			if i < e.index {
				e.index--
			}
		}
	}
}

// ruleScenario chooses the one scenario whose rules apply, if any.
func (a *app) ruleScenario() {
	// The menu is built as it opens, so it lists the scenarios the rules
	// name now, not the ones they named when the row was made.
	names := func() []string {
		var names []string
		for _, r := range a.rules {
			if r.Scenario != "" && !slices.Contains(names, r.Scenario) {
				names = append(names, r.Scenario)
			}
		}
		return names
	}
	if len(names()) == 0 {
		return
	}
	ui.DynamicOn(derive(func() string { return capture.ActiveScenario(a.rules) }).Get, func(active string) {
		current := locales.NoScenario()
		if active != "" {
			current = locales.ScenarioLabel(active)
		}
		uikit.Tip(uikit.MenuSelect(current, func(m *ui.Menu) {
			m.Item(locales.NoScenario()).Radio(active == "").OnClick(act(func() { a.selectRuleScenario("") }))
			m.Separator()
			for _, name := range names() {
				m.Item(name).Radio(active == name).OnClick(act(func() { a.selectRuleScenario(name) }))
			}
		}).Label(locales.ActiveScenario()), locales.OnlyTheActiveScenarioS()).Style(style.Width(style.Fill))
	})
}

// ruleListRow is one line of the rules list: a folder header or a rule.
type ruleListRow struct {
	folder string // the full path for a folder header
	depth  int
	index  int    // the rule's index in a.rules, or -1 for a folder
	key    string // what the rule is, so its row is made anew when it changes
}

type ruleFolder struct {
	name, path string
	depth      int
	rules      []int
	children   []*ruleFolder
}

// ruleListRows groups the rules under their folders in first-appearance order.
// A folder is created by naming it on a rule; it never changes a rule's index,
// so the order the proxy tries rules in is still the slice's order. A filter
// keeps matching rules and the folders that still hold one, and opens every
// folder so a match is never hidden behind a closed one.
func (a *app) ruleListRows() []ruleListRow {
	query := strings.ToLower(strings.TrimSpace(a.ruleUI.query))
	match := func(i int) bool {
		if query == "" {
			return true
		}
		r := a.rules[i]
		return strings.Contains(strings.ToLower(r.Name), query) ||
			strings.Contains(strings.ToLower(ruleLabel(r.Type)), query) ||
			strings.Contains(strings.ToLower(string(r.Type)), query) ||
			strings.Contains(strings.ToLower(r.Match), query)
	}
	root := &ruleFolder{}
	byPath := map[string]*ruleFolder{"": root}
	var ensure func(string) *ruleFolder
	ensure = func(path string) *ruleFolder {
		if f, ok := byPath[path]; ok {
			return f
		}
		parentPath, name := "", path
		if i := strings.LastIndex(path, "/"); i >= 0 {
			parentPath, name = path[:i], path[i+1:]
		}
		parent := ensure(parentPath)
		f := &ruleFolder{name: name, path: path, depth: parent.depth + 1}
		parent.children = append(parent.children, f)
		byPath[path] = f
		return f
	}
	for _, i := range a.ruleRows() {
		if !match(i) {
			continue
		}
		f := ensure(a.rules[i].Folder)
		f.rules = append(f.rules, i)
	}
	var rows []ruleListRow
	var walk func(*ruleFolder)
	walk = func(f *ruleFolder) {
		for _, i := range f.rules {
			rows = append(rows, ruleListRow{depth: f.depth, index: i, key: ruleKey(a.rules[i])})
		}
		for _, child := range f.children {
			if len(child.rules) == 0 && len(child.children) == 0 {
				continue
			}
			rows = append(rows, ruleListRow{folder: child.path, depth: child.depth, index: -1})
			if query != "" || !a.ruleUI.collapsed[child.path] {
				walk(child)
			}
		}
	}
	walk(root)
	return rows
}

// folderCount counts the rules at and below a folder.
func (a *app) folderCount(path string) int {
	n := 0
	for _, r := range a.rules {
		if r.Folder == path || strings.HasPrefix(r.Folder, path+"/") {
			n++
		}
	}
	return n
}

// ruleList is the rules with their switches, in the order they are tried.
// A rule's row follows its switch and the test request's preview without
// being made again; a rule that changed is made anew.
func (a *app) ruleList(t *ui.Theme, preview *ui.Memo[[]capture.RulePreview], testing *ui.Memo[bool]) {
	e := &a.ruleUI
	stepAt := func(i int) int {
		p := preview.Get()
		if i < len(p) {
			return p[i].Step
		}
		return 0
	}
	uikit.DataList(collectionValues(func() []ruleListRow { return a.ruleListRows() }), func(row ruleListRow) any {
		if row.index < 0 {
			return "folder:" + row.folder
		}
		return row.index
	}, func(row ruleListRow, _ ui.ListRow) {
		if row.index < 0 {
			collapsed := a.ruleUI.collapsed[row.folder]
			line := ui.Row().Style(style.MinHeight(uikit.HeightTabs), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			line.Children(func() {
				ui.Box().Style(style.Width(float32(row.depth-1) * 16))
				icon, label := chevronIcon, locales.CollapseFolder(row.folder)
				if collapsed {
					icon, label = statusMoreIcon, locales.ExpandFolder(row.folder)
				}
				uikit.RowIconButton(label, label, icon).OnClick(act(func() {
					a.ruleUI.collapsed[row.folder] = !collapsed
				}))
				uikit.Glyph(lucide.Folder()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
				name := row.folder[strings.LastIndex(row.folder, "/")+1:]
				uikit.Tip(uikit.BodyStrong(name).Style(style.Grow(1), style.SingleLine(true)), row.folder)
				uikit.Meta(derive(func() string { return strconv.Itoa(a.folderCount(row.folder)) }).Get).Style(style.FontFeatures("tnum"))
			})
			return
		}
		i := row.index
		r := a.rules[i]
		title := cmp.Or(r.Name, r.Match)
		if r.Type == capture.RuleRewrite && title == "" {
			var fields []string
			for _, row := range newRewriteDraft(r).rows {
				fields = append(fields, cmp.Or(row.path, locales.Delay()))
			}
			title = strings.Join(fields, ", ")
		}
		line := ui.Row().Label(locales.RuleIndexName(i+1, title)).Style(
			style.MinHeight(uikit.HeightControl+12), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)),
			style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl),
			style.Opacity(derive(func() float32 {
				if testing.Get() {
					if stepAt(i) == 0 {
						return 0.45
					}
				}
				return 1
			}).Get),
		)
		step := derive(func() rulePreviewKey {
			return rulePreviewKey{step: stepAt(i), testing: testing.Get()}
		})

		line.Children(func() {
			if row.depth > 0 {
				ui.Box().Style(style.Width(float32(row.depth) * 16))
			}
			a.ruleSwitch(i, locales.EnableRule(i+1))
			icon, kind := ruleIcons[max(slices.Index(ruleTypes, r.Type), 0)], ruleLabel(r.Type)
			switch r.Block {
			case capture.BlockHide:
				icon, kind = hideIcon, locales.BlockHide()
			case capture.BlockRefuseHide:
				icon, kind = hideIcon, locales.BlockRefuseHide()
			case capture.BlockDrop:
				kind = locales.BlockDropConnection()
			}
			uikit.Tip(uikit.Glyph(icon), kind)
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Body(title).Style(style.Grow(1), style.SingleLine(true))
					if r.Scenario != "" {
						uikit.Tip(uikit.Meta(r.Scenario).Style(style.MaxWidth(96), style.SingleLine(true)), locales.InScenario(r.Scenario))
					}
					ui.DynamicOn(step.Get, func(key rulePreviewKey) {
						if key.step > 0 {
							pal := uikit.P
							ui.Box().Style(style.Width(16), style.Height(16), style.Radius(8), style.Background(pal.Primary), style.Align(style.Center), style.Justify(style.Center)).
								Label(locales.ActsOrdinal(ordinal(key.step))).Children(func() {
								uikit.Caption(strconv.Itoa(key.step)).Style(style.FontWeight(uikit.WeightMedium), style.TextColor(pal.PrimaryForeground), style.FontFeatures("tnum"))
							})
							return
						}
						if key.testing || a.srv == nil {
							return
						}
						ui.Show(derive(func() bool { return a.srv.RuleHits(r) > 0 }).Get, func() {
							uikit.Tip(uikit.Meta(derive(func() string { return strconv.Itoa(a.srv.RuleHits(r)) }).Get).Style(style.Font(uikit.FontMono), style.FontFeatures("tnum")),
								derive(func() string { return locales.RulesChangedSinceLaunch(a.srv.RuleHits(r)) }).Get)
						})
					})
				})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					summary := ruleSummary(r)
					uikit.Tip(uikit.Meta(summary).Style(style.Font(uikit.FontMono), style.Grow(1), style.MaxLines(2)), summary)
				})
			})
		})
		uikit.Tip(line, ruleSummary(r))
	}).SelectMany(e.chosen).Label(locales.Rules()).Style(style.Grow(1), style.MinHeight(0))
	// A click chooses the row and, alone, shows it: a handler on the row's
	// own content would take the press the list chooses with.
	ui.Watch(func() int {
		keys := e.chosen.Keys()
		if len(keys) != 1 {
			return -1
		}
		i, ok := keys[0].(int)
		if !ok {
			return -1
		}
		return i
	}, func(i, _ int) {
		if i >= 0 && i < len(a.rules) && (i != e.index || !e.open) {
			a.editRule(i, a.rules[i])
			changed()
		}
	})
}

func ordinal(n int) string {
	switch n {
	case 1:
		return locales.OrdinalFirst()
	case 2:
		return locales.OrdinalSecond()
	case 3:
		return locales.OrdinalThird()
	}
	return locales.OrdinalNth(n)
}

// ruleDetail edits the chosen rule: what it matches, what it does, Save.
func (a *app) ruleDetail(t *ui.Theme) {
	e := &a.ruleUI
	breakpoint := e.kind == "Request breakpoint" || e.kind == "Response breakpoint" || e.kind == "WebSocket message breakpoint"
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		name := observeField(&e.draft.Name)
		ui.Watch(name.Get, func(value, _ string) { e.draft.Name = value })
		field := uikit.Input(name)
		field.Placeholder(cmp.Or(e.draft.Match, locales.UntitledRule())).Label(locales.RuleName())
		field.Style(style.Grow(1), style.MaxWidth(360), style.Height(uikit.HeightControl))
		on := ui.NewSignal(!e.draft.Disabled)
		ui.Watch(observeValue(func() bool { return !e.draft.Disabled }).Get, func(v, _ bool) { on.Set(v) })
		uikit.Switch(on).Label(locales.RuleEnabled()).OnChange(act(func() { e.draft.Disabled = !on.Peek() }))
		ui.Spacer()
		uikit.MoreMenu(locales.RuleActions(), func(m *ui.Menu) {
			i := e.index
			actionMenu(m, []action{
				do("rules.up", locales.MoveUp(), func() { a.moveRules([]int{i}, i-1) }).when(i > 0, locales.AlreadyTriedFirst()).in("order"),
				do("rules.down", locales.MoveDown(), func() { a.moveRules([]int{i}, i+2) }).when(i >= 0 && i < len(a.rules)-1, locales.AlreadyTriedLast()).in("order"),
				do("rules.delete", locales.DeleteRule(), func() { e.deleting = true }).when(i >= 0, locales.NotSavedYet()).in("danger"),
			})
		})
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		if e.kind == "Rewrite" {
			a.rewriteForm(t)
			return
		}
		ui.Form(func() {
			uikit.FormRow(locales.TypeText(), "", "", func() {
				labels := ruleLabels
				if a.toolsPage == "mocks" {
					labels = []string{"Map Local", "Code Mock"}
				}
				uikit.Select(bindField(&e.kind), labels).Label(locales.RuleType()).Style(style.Width(uikit.WidthFieldWide))
			})
			uikit.FormRow(locales.Method(), "", "", func() {
				uikit.Input(bindField(&e.draft.Method)).Placeholder(locales.Any()).Label(locales.MatchMethod()).Style(style.Width(95), style.Font(uikit.FontMono))
			})
			uikit.FormRow(locales.Url(), derive(func() string {
				return urlHelp()[max(slices.Index([]string{rules.URLContains, rules.URLWildcard, rules.URLRegex}, e.draft.MatchMode), 0)]
			}).Get,

				"", func() {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(style.Fill)).Children(func() {
						modes := []string{rules.URLContains, rules.URLWildcard, rules.URLRegex}
						mode := ui.NewSignal(max(slices.Index(modes, e.draft.MatchMode), 0))
						uikit.Segmented(mode, locales.Contains(), locales.Wildcard(), locales.Regex()).Label(locales.UrlMatch()).
							OnChange(act(func() { e.draft.MatchMode = modes[mode.Peek()] }))
						uikit.Input(bindField(&e.draft.Match)).Placeholder(urlPlaceholders[mode.Peek()]).Label(locales.MatchUrl()).Style(style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0))
					})
				})
			uikit.FormRow(locales.Apps(), locales.CommaSeparatedAppNamesMatches(), "", func() {
				uikit.Input(bindField(&e.apps)).Placeholder(locales.Any()).Label(locales.MatchApps()).Style(style.Width(style.Fill))
			})
			uikit.FormRow(locales.RequestHeadersLabel(), "", "", func() { a.ruleHeaderConditions(t) })
			switch e.kind {
			case "Network conditions":
				uikit.FormRow(locales.CopyPreset(), locales.CopiesValuesLaterPresetEdits(), "", func() {
					presets := a.networkPresets()
					names := make([]string, 0, len(presets))
					for _, p := range presets {
						names = append(names, p.Name)
					}
					preset := bindField(&e.networkPreset)
					// The handler reads the signal: the field it mirrors is written
					// on the next tick, after this choice has been acted on.
					uikit.Select(preset, names).Label(locales.NetworkRulePreset()).
						Style(style.Width(uikit.WidthWide)).OnChange(act(func() {
						for _, p := range a.networkPresets() {
							if p.Name == preset.Peek() {
								e.network = newNetworkDraft(p)
								break
							}
						}
					}))
				})
				uikit.FormRow(locales.Conditions(), locales.FirstMatchingNetworkRuleReplaces(), "", func() { e.network.fields() })
				uikit.FormRow(locales.Scope(), "", "", func() {
					uikit.Meta(locales.HttpInspectedHttpsAndSse2())
				})
			case "Map Local":
				a.loadRuleBody()
				uikit.FormRow(locales.ResponseFrom(), locales.AFileUpTo8(), "", func() {
					ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Width(style.Fill)).Children(func() {
						uikit.InputActionRow(bindField(&e.draft.Target), func(in *ui.TextInputElement) {
							in.Placeholder(locales.AFileOrAFolder()).Label(locales.ResponseFile()).
								Style(style.Font(uikit.FontMono)).OnChange(act(func() { a.loadRuleBody() }))
						}, func() {
							uikit.SecondaryButton(locales.File2()).OnClick(act(func() { a.browseRuleFile(false) }))
							uikit.SecondaryButton(locales.Folder()).OnClick(act(func() { a.browseRuleFile(true) }))
						})
						ui.Show(observeValue(func() bool { return e.draft.Target != "" }).Get, func() {
							uikit.Tip(uikit.Meta(observeField(&e.draft.Target).Get).Style(style.Font(uikit.FontMono), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle(), observeField(&e.draft.Target).Get)
						})
					})
				})
				uikit.FormRow(locales.DelayMs(), locales.DelayMapLocalHelp(), "", func() {
					uikit.Input(bindField(&e.delay)).Placeholder("0").Label(locales.DelayMs()).Style(style.Font(uikit.FontMono), style.Width(uikit.WidthFieldWide))
				})
				ui.DynamicOn(derive(func() string { return fmt.Sprintf("%s/%t", e.bodyFor, e.bodyDir) }).Get, func(string) {
					if e.bodyDir {
						return
					}
					uikit.FormRowTall(locales.Body(), derive(func() string { return cmp.Or(e.bodyNote, locales.SaveRuleWritesItTo()) }).Get, "", func() ui.Element {
						if e.body == nil {
							return uikit.Hint(observeField(&e.bodyNote).Get)
						}
						e.body.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
						e.body.Theme = uikit.EditorThemeFor(t, e.body.Focused())
						return ui.Box().Style(style.Height(180), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusControl)).Children(func() {
							view := editor.View(e.body).Style(style.Grow(1), style.Width(style.Fill)).FocusRing(true)
							view.OnFocus(func(on bool) {
								e.body.Theme = uikit.EditorThemeFor(t, on)
								e.body.Refresh()
							})
						})
					})
				})
				if e.bodyDir {
					uikit.FormRow(locales.StripPath(), locales.ApiUsers42JsonReads(), "", func() {
						uikit.Input(bindField(&e.draft.PathFrom)).Placeholder("/api").Label(locales.StripPathPrefix()).Style(style.Font(uikit.FontMono), style.Width(uikit.WidthFieldWide))
					})
					uikit.FormRow(locales.PageRoutes(), locales.PageRoutesHelp(), "", func() {
						fallback := ui.NewSignal(!e.draft.NoFallback)
						uikit.Checkbox(fallback, locales.PageRoutesFallback()).OnChange(act(func() { e.draft.NoFallback = !fallback.Peek() }))
					})
				}
				uikit.FormRow(locales.Status(), "", "", func() {
					uikit.NumberField(bindField(&e.status), bindField(&e.statusValue), 200, 599, 1, "", locales.ResponseStatus(), "", nil)
				})
				uikit.FormRow(locales.RequestHeadersLabel(), locales.ConnectionHeadersAreRemovedThe(), "", func() {
					uikit.TextArea(bindField(&e.headers),
						locales.ResponseHeaders()).Placeholder("Content-Type: application/json").
						Style(style.Height(76), style.Width(style.Fill), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				})
			case "Map Remote":
				uikit.FormRow(locales.SendTo(), locales.SchemeHostAndPortA(), "", func() {
					uikit.Input(bindField(&e.draft.Target)).Placeholder("http://127.0.0.1:8080").Label(locales.TargetBaseUrl()).Style(style.Font(uikit.FontMono), style.Width(style.Fill))
				})
				uikit.FormRow(locales.RewritePath(), locales.APathStartingWithThe(), "", func() {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
						uikit.Input(bindField(&e.draft.PathFrom)).Placeholder("/v1/").Label(locales.RewritePathFrom()).Style(style.Font(uikit.FontMono), style.Grow(1))
						uikit.Meta("→")
						uikit.Input(bindField(&e.draft.PathTo)).Placeholder("/api/v1/").Label(locales.RewritePathTo()).Style(style.Font(uikit.FontMono), style.Grow(1))
					})
				})
				uikit.FormRow(locales.HostHeader(), locales.ForAServerThatServes(), "", func() {
					uikit.Checkbox(bindField(&e.draft.KeepHost), locales.KeepOriginalHostHeader())
				})
			case "Block":
				uikit.FormRow(locales.Action(), derive(func() string {
					return blockHelp[max(slices.Index(capture.BlockActions, e.draft.Block), 0)]
				}).Get,

					"", func() {
						ui.Row().Children(func() {
							choice := ui.NewSignal(max(slices.Index(capture.BlockActions, e.draft.Block), 0))
							uikit.Segmented(choice, locales.Refuse(), locales.DropConnection(), locales.Hide(), locales.BlockAndHide()).Label(locales.BlockAction()).
								OnChange(act(func() { e.draft.Block = capture.BlockActions[choice.Peek()] }))
						})
					})
			case "Script":
				uikit.FormRow(locales.Script(), locales.OnrequestOnresponseEditHttpOnmessage(), "", func() { a.ruleScriptField(t) })
			case "Code Mock":
				uikit.FormRow(locales.Script(), locales.OnmockReadsPmRequestAnd(), "", func() { a.ruleScriptField(t) })
			case "WebSocket message breakpoint":
				uikit.FormRow(locales.Direction(), locales.WhileBreakpointsIsOnEdit(), "", func() {
					labels := []string{"Both", "Server → client", "Client → server"}
					values := []string{"", "in", "out"}
					choice := ui.NewSignal(max(0, slices.Index(values, e.draft.Direction)))
					uikit.Segmented(choice, labels...).Label(locales.WebsocketBreakpointDirection()).
						OnChange(act(func() { e.draft.Direction = values[choice.Peek()] }))
				})
			default:
				uikit.FormRow(locales.Pauses(), locales.ContinueOrAbortInThe(), "", func() { uikit.Body(locales.WhileBreakpointsIsOn()) })
			}
			if !breakpoint {
				uikit.FormRow(locales.MarkColor(), "", "", func() {
					uikit.Select(bindField(&e.color), append([]string{"None"}, capture.MarkColorNames...)).Label(locales.MarkColor()).Style(style.Width(uikit.WidthFieldWide))
				})
				uikit.FormRow(locales.Scenario(), locales.ARuleInAScenario(), "", func() {
					uikit.Input(bindField(&e.draft.Scenario)).Placeholder(locales.None()).Label(locales.RuleScenario()).Style(style.Width(uikit.WidthFieldWide))
				})
			}
			uikit.FormRow(locales.GraphqlOperation(), locales.ExactSelectedOperationNameCase(), "", func() {
				uikit.Input(bindField(&e.draft.Operation)).Placeholder(locales.Any()).Label(locales.MatchGraphqlOperation()).Style(style.Font(uikit.FontMono), style.Width(style.Fill))
			})
			uikit.FormRow(locales.FolderName(), locales.FolderHelp(), "", func() {
				uikit.Input(bindField(&e.draft.Folder)).Placeholder(locales.FolderPlaceholder()).Label(locales.FolderName()).Style(style.Width(260))
			})
		})
	})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		ui.Show(observeValue(func() bool { return e.problem != "" }).Get, func() {
			uikit.ErrorText(observeField(&e.problem).Get).Style(style.Grow(1), style.MaxLines(2))
		}, func() {
			uikit.Meta(locales.ChangesApplyToNewRequests()).Style(style.Grow(1), style.SingleLine(true))
		})
		uikit.TipKeys(uikit.PrimaryButton(locales.SaveRule()), locales.SaveRule(), saveKeys()...).OnClick(act(func() { a.saveRule() }))
	})
}

var urlPlaceholders = []string{"api.example.com/v1/", "*.example.com/v1/users/*", `^https://api\.example\.com/v1/users/\d+$`}

func urlHelp() []string {
	return []string{locales.UrlLiteralHelp(), locales.UrlWildcardHelp(), locales.UrlRegexHelp()}
}

// ruleSummary is what a rule matches, in one line.
func ruleSummary(r capture.Rule) string {
	if r.Type == capture.RuleRewrite {
		doc, _ := capture.ReadRewrite(r.Target)
		return strings.Join(doc.When, " · ")
	}
	match := r.Match
	if r.MatchMode == rules.URLRegex {
		match = "/" + match + "/"
	}
	parts := []string{r.Method, match}
	if r.Operation != "" {
		parts = append(parts, "operation:"+r.Operation)
	}
	if len(r.Apps) > 0 {
		parts = append(parts, "@"+strings.Join(r.Apps, ","))
	}
	if n := len(r.When); n > 0 {
		parts = append(parts, locales.HeaderCountAdded(n))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// ruleScriptField chooses the script a Script rule runs.
func (a *app) ruleScriptField(t *ui.Theme) {
	e := &a.ruleUI
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
		current := strings.TrimSuffix(e.draft.Target, ".js")
		label := cmp.Or(current, locales.ChooseAScript())
		if current != "" && !slices.Contains(a.scripts.names, current) {
			label = locales.MissingNamed(current)
		}
		uikit.MenuSelect(label, func(m *ui.Menu) {
			for _, name := range a.scripts.names {
				m.Item(name).Radio(name == current).OnClick(act(func() { e.draft.Target = scriptFile(name) }))
			}
			if len(a.scripts.names) > 0 {
				m.Separator()
			}
			m.Item(locales.NewScript()).OnClick(act(func() {
				text := newScriptText
				if e.kind == "Code Mock" {
					text = newMockScriptText
				}
				if name, ok := a.newScript(&a.scripts, cmp.Or(strings.TrimSpace(e.draft.Name), "Untitled"), text); ok {
					e.draft.Target = scriptFile(name)
				}
			}))
		}).Label(locales.RuleScript()).Style(style.Width(uikit.WidthWide))
		if current != "" && slices.Contains(a.scripts.names, current) {
			uikit.Tip(uikit.SecondaryButton(locales.EditScript()), locales.DefinesHooks(scriptHooks(&a.scripts, current))).OnClick(act(func() { a.openScript(current) }))
		}
	})
}

// ruleHeaderConditions edits the request headers the draft needs.
func (a *app) ruleHeaderConditions(t *ui.Theme) {
	e := &a.ruleUI
	ui.DynamicOn(observeValue(func() int { return len(e.draft.When) }).Get, func(int) {
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(style.Fill)).Children(func() {
			for i := range e.draft.When {
				h := &e.draft.When[i]
				ui.Row().Key(fmt.Sprint("when", i)).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					uikit.Input(bindField(&h.Name)).Placeholder(locales.Name()).Label(locales.HeaderName(i+1)).Style(style.Font(uikit.FontMono), style.Width(150))
					op := bindField(&h.Op)
					uikit.SelectLabels(op, rules.HeaderOps, optionLabel).Label(locales.HeaderComparison(i + 1)).Style(style.Width(100))
					ui.Show(observeValue(func() bool { return h.Op != rules.HeaderPresent }).Get, func() {
						uikit.Input(bindField(&h.Value)).Placeholder(locales.Value()).Label(locales.HeaderValue(i+1)).Style(style.Font(uikit.FontMono), style.Grow(1))
					}, func() {
						ui.Spacer()
					})
					uikit.RowIconButton(locales.RemoveHeader(i+1), locales.RemoveCondition(), closeIcon).OnClick(act(func() {
						e.draft.When = slices.Delete(e.draft.When, i, i+1)
					}))
				})
			}
			ui.Row().Children(func() {
				uikit.CompactButton(locales.AddHeaderCondition()).OnClick(act(func() {
					e.draft.When = append(e.draft.When, rules.HeaderCondition{Op: rules.HeaderEquals})
				}))
			})
		})
	})
}

var blockHelp = []string{
	"Answers 403 without contacting the server.",
	"Closes the client’s connection without an answer, as a network failure would. Clients may retry GET.",
	"Proxies it as usual but keeps it out of the table. Rules below it do not act on it.",
	"Answers 403 without contacting the server and keeps the blocked request out of the table.",
}
