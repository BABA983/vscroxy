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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Selection is gone: a multiple selection is a *ui.Set[K] (ui.NewSet[K]()) given to the collection's .SelectMany, one row a *ui.Signal[K] given to .Select
// ruleEditor is the Rules page of Tools: the rule being edited and the
// request the rules are tested against.
type ruleEditor struct {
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
	testFor        [2]string
	testOperations []string
	testProblem    string
	apps           string // the draft's Apps, comma-separated
	network        networkDraft
	networkPreset  string // copies values, never links a saved rule to a preset
	// body edits a Map Local file's response, read from bodyFor as bodyText;
	// nil for a folder or a file it cannot edit, as bodyNote says.
	body               *editor.State
	bodyFor, bodyText  string
	bodyNote           string
	bodyDir, bodyFresh bool // bodyFresh: the file does not exist yet
	list               ui.ListState
	collapsed          map[string]bool // folder paths closed in the list
	query              string
	focusSearch        uint64
	chosen             ui.Selection[any] // rule indices; folders are names
	deletingSelected   bool
}

var ruleTypes = []capture.RuleType{capture.RuleMapLocal, capture.RuleMapRemote, capture.RuleBlock, capture.RuleScript, capture.RuleCodeMock, capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage, capture.RuleNetwork}
var ruleLabels = []string{"Map Local", "Map Remote", "Block", "Script", "Code Mock", "Request breakpoint", "Response breakpoint", "WebSocket message breakpoint", "Network conditions"}
var ruleIcons = []*ui.SVG{fileInputIcon, lucide.ArrowRightLeft(), lucide.Ban(), scriptsIcon, scriptsIcon, breakIcon, breakIcon, breakIcon, networkIcon}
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
	if e.body != nil && (e.bodyFor == target || e.body.Buffer.String() != e.bodyText) {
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
	return e.body != nil && e.body.Buffer.String() != e.bodyText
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
	if !a.ruleUI.open {
		if rows := a.ruleRows(); len(rows) > 0 {
			a.editRule(rows[0], a.rules[rows[0]])
		}
	}
	a.openTools("rules")
}

func (a *app) ruleFromFlow(f flow, kind capture.RuleType) {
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
			if jsontext.Value(e.body.Buffer.String()).IsValid() {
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
		if err := store.WriteFile(r.Target, []byte(e.body.Buffer.String())); err != nil {
			e.problem = locales.WriteResponseFile(err.Error())
			return
		}
		if r.Target != strings.TrimSpace(e.draft.Target) { // a new file in mocks
			// The draft owns it from now on, and loses it unless saved.
			e.draft.Target, e.unsavedMock = r.Target, r.Target
		}
		e.bodyText, e.bodyFresh = e.body.Buffer.String(), false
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

// rulesPage is the rules in the order they are tried beside the one being
// edited. Testing a request numbers the rules that act on it in the order
// they act, and fades the others. Mocks is the same page for the Map Local
// rules alone.
func (a *app) rulesPage(t *ui.Theme, top float32, active bool) {
	c := ui.Current()
	e := &a.ruleUI
	mocks := a.toolsPage == "mocks"
	if active {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyF, func() {
			e.focusSearch++
			a.invalidate()
		})
	}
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
	if !e.open && len(rows) > 0 {
		a.editRule(rows[0], a.rules[rows[0]])
	}
	title, kind := locales.Rules(), e.filter.kind()
	if mocks {
		title, kind = locales.Mocks(), capture.RuleMapLocal
	}
	var preview []capture.RulePreview
	req, testing := ruleTest(e.test)
	if testing {
		source := [2]string{e.test, e.testBody}
		if source != e.testFor {
			e.testFor, e.testOperations, e.testProblem = source, nil, ""
			ops, err := graphql.RequestOperations(req.Method, req.URL, cmp.Or(req.Header.Get("Content-Type"), "application/json"), e.testBody)
			if err != nil {
				e.testProblem = err.Error()
			} else {
				for _, op := range ops {
					if op.Name != "" {
						e.testOperations = append(e.testOperations, op.Name)
					}
				}
			}
		}
		req.Operations = e.testOperations
	}
	if testing {
		preview = capture.PreviewRules(a.rules, req, a.breakOn)
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(300), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			uikit.Heading(title).TextColor(t.Text).Grow(1)
			if uikit.RowIconButton(locales.NewRule(), locales.NewRule(), plusIcon).Clicked() {
				a.editRule(-1, capture.Rule{Type: kind})
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !mocks && e.filter != ruleFilterAll {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(locales.RulesShowingOnly(e.filter.label())).Grow(1).SingleLine()
				if uikit.LinkButton(locales.Clear()).Clicked() {
					e.filter, e.open = ruleFilterAll, false
					// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
					c.Invalidate()
				}
			})
		}
		uikit.Tip(uikit.Input(&e.test).Label(locales.TestARequest()).Placeholder(locales.TestUrlPlaceholder()), locales.MethodUrlAppHeaderValue()+"\n"+locales.TestGetHttpsApiExample()).Font(uikit.FontMono).FillWidth()
		if e.draft.Operation != "" || slices.ContainsFunc(a.rules, func(r capture.Rule) bool { return r.Operation != "" }) {
			uikit.Tip(uikit.TextArea(&e.testBody).Label(locales.TestGraphqlBody()).Placeholder(`{"query":"query Search { items { id } }"}`).Height(80).FillWidth().Font(uikit.FontMono),
				locales.PostUsesJsonByDefault())
			if testing && e.testProblem != "" {
				uikit.Hint(locales.GraphqlNotVerified(e.testProblem))
			}
		}
		switch {
		case strings.TrimSpace(e.test) == "" && mocks:
			uikit.Meta(locales.LocalFilesAndCodeMocks())
		case strings.TrimSpace(e.test) == "":
			uikit.Meta(locales.RulesAreTriedFromThe())
		case !testing:
			uikit.Meta(locales.EnterAUrlThenApp())
		default:
			acting := 0
			for _, p := range preview {
				acting += min(p.Step, 1)
			}
			summary := locales.NoRuleActs()
			if acting > 0 {
				summary = locales.RulesActInOrder(acting)
			}
			uikit.Meta(summary).SingleLine()
			for _, p := range preview {
				if p.Step > 0 && p.Reason != "" {
					uikit.Meta(p.Reason)
				}
			}
		}
		a.ruleScenario()
		a.ruleSearch(t)
		a.ruleBulkBar(t)
		listed := a.ruleListRows()
		if strings.TrimSpace(e.query) != "" && !slices.ContainsFunc(listed, func(row ruleListRow) bool { return row.index >= 0 }) {
			uikit.EmptyState(locales.NoMatchingRules(), locales.NoRulesMatch(strings.TrimSpace(e.query)), func() {
				if uikit.PrimaryButton(locales.ClearRuleFilter()).Clicked() {
					e.query = ""
					e.chosen.Clear()
					e.focusSearch++
					a.invalidate()
				}
			})
			return
		}
		a.ruleList(t, listed, preview, active)
	})
	ui.Divider()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		if !e.open {
			empty, hint := locales.NoRules(), locales.RulesEmptyHint()
			if mocks {
				empty, hint = locales.NoMocks(), locales.MocksEmptyHint()
			}
			uikit.EmptyState(empty, hint, func() {
				if uikit.PrimaryButton(locales.NewRule()).Clicked() {
					a.editRule(-1, capture.Rule{Type: kind})
				}
			})
			return
		}
		a.ruleDetail(t)
	})
	switch uikit.ConfirmDialog(&e.deleting, uikit.ConfirmOptions{
		Title:         locales.DeleteRuleTitle(),
		Message:       locales.DeleteRuleMessage(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.Delete(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	}) {
	case uikit.ConfirmPrimary:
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
	case uikit.ConfirmCancel:
		e.deleting = false
	}
	indices := a.selectedRuleIndexes()
	switch uikit.ConfirmDialog(&e.deletingSelected, uikit.ConfirmOptions{
		Title:         locales.DeleteSelectedRulesTitle(len(indices)),
		Message:       locales.DeleteSelectedRulesMessage(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.Delete(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	}) {
	case uikit.ConfirmPrimary:
		if len(indices) > 0 {
			a.deleteSelectedRules(indices)
			return
		}
		e.deletingSelected = false
	case uikit.ConfirmCancel:
		e.deletingSelected = false
	}
}

// ruleSearch filters the list by name, type or match URL. It is above the
// list, so Ctrl/Cmd+F in this page reaches it without a global shortcut.
func (a *app) ruleSearch(t *ui.Theme) {
	e := &a.ruleUI
	ui.Row().Children(func() {
		field, input := uikit.SearchFieldInput(&e.query, locales.SearchRules(), locales.SearchRules(), false)
		field.FillWidth()
		input.FocusBind(&e.focusSearch, e.focusSearch)
		if input.Changed() {
			e.chosen.Clear()
		}
		if e.query != "" {
			input.OnShortcut(0, ui.KeyEscape, func() {
				e.query = ""
				e.chosen.Clear()
			})
		}
	})
}

// selectedRuleIndexes are the chosen rule rows, with folder keys and rules
// the filter hides left out.
func (a *app) selectedRuleIndexes() []int {
	rows := a.ruleListRows()
	var indices []int
	for key := range a.ruleUI.chosen.All() {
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
func (a *app) ruleBulkBar(t *ui.Theme) {
	e := &a.ruleUI
	indices := a.selectedRuleIndexes()
	if len(indices) < 2 {
		return
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
		uikit.Caption(locales.RulesChosen(len(indices))).Grow(1).SingleLine()
		if uikit.CompactButton(locales.EnableSelectedRules()).Clicked() {
			a.setSelectedRulesDisabled(indices, false)
		}
		if uikit.CompactButton(locales.DisableSelectedRules()).Clicked() {
			a.setSelectedRulesDisabled(indices, true)
		}
		if uikit.CompactButton(locales.DeleteSelectedRules()).Clicked() {
			e.deletingSelected = true
		}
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
		e.open, e.index = false, -1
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
	var names []string
	for _, r := range a.rules {
		if r.Scenario != "" && !slices.Contains(names, r.Scenario) {
			names = append(names, r.Scenario)
		}
	}
	if len(names) == 0 {
		return
	}
	active := capture.ActiveScenario(a.rules)
	current := locales.NoScenario()
	if active != "" {
		current = locales.ScenarioLabel(active)
	}
	uikit.Tip(uikit.MenuSelect(current, func(m *ui.Menu) {
		if m.Item(locales.NoScenario()).Radio(active == "").Chosen() {
			a.selectRuleScenario("")
		}
		m.Separator()
		for _, name := range names {
			if m.Item(name).Radio(active == name).Chosen() {
				a.selectRuleScenario(name)
			}
		}
	}).Label(locales.ActiveScenario()), locales.OnlyTheActiveScenarioS()).FillWidth()
}

// ruleListRow is one line of the rules list: a folder header or a rule.
type ruleListRow struct {
	folder string // the full path for a folder header
	depth  int
	index  int // the rule's index in a.rules, or -1 for a folder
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
			rows = append(rows, ruleListRow{depth: f.depth, index: i})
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

// ruleList is the rules with their switches, in the order they are tried;
// dragging a row moves it.
func (a *app) ruleList(t *ui.Theme, rows []ruleListRow, preview []capture.RulePreview, active bool) {
	c := ui.Current()
	e := &a.ruleUI
	choice := -1
	for i, row := range rows {
		if row.index == e.index && row.index >= 0 {
			choice = i
		}
	}
	e.list.Selected = &choice
	e.list.Selection = &e.chosen
	e.list.Key = func(row int) any {
		if rows[row].index < 0 {
			return "folder:" + rows[row].folder
		}
		return rows[row].index
	}
	e.list.Label = func(row int) string {
		if rows[row].index < 0 {
			return "Folder " + rows[row].folder
		}
		i := rows[row].index
		return fmt.Sprintf("Rule %d: %s", i+1, cmp.Or(a.rules[i].Name, a.rules[i].Match))
	}
	// A filtered row is a view of a longer order, so a drag would say
	// nothing about where the hidden rules go.
	e.list.Reorder = nil
	if strings.TrimSpace(e.query) == "" {
		e.list.Reorder = func(moved []int, to int) {
			var indices []int
			for _, row := range moved {
				if rows[row].index >= 0 {
					indices = append(indices, rows[row].index)
				}
			}
			if len(indices) == 0 {
				return
			}
			at := len(a.rules)
			for ; to < len(rows); to++ {
				if rows[to].index >= 0 {
					at = rows[to].index
					break
				}
			}
			a.moveRules(indices, at)
		}
	}
	// A pick list, as the Host profiles: the rows draw the rounded selection.
	pick := *t
	pick.Accent, pick.AccentText = style.Color{}, t.Text
	c.SetTheme(&pick)
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
	ui.List(&e.list, len(rows)).Label(locales.Rules()).Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceHair))).Rows(func(row ui.ListRow) {
		c := row.Context
		c.SetTheme(t)
		entry := rows[row.Index]
		if entry.index < 0 {
			collapsed := a.ruleUI.collapsed[entry.folder]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			line := ui.Row(c).Style(style.MinHeight(uikit.HeightTabs), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			line.Children(func() {
				// TODO(mygo 1.0): .Width(float32(entry.depth-1) * 16) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box(c).Style(style.Width(float32(entry.depth-1) * 16))
				icon, label := chevronIcon, locales.CollapseFolder(entry.folder)
				if collapsed {
					icon, label = statusMoreIcon, locales.ExpandFolder(entry.folder)
				}
				if uikit.RowIconButton(c, label, label, icon).Clicked() {
					a.ruleUI.collapsed[entry.folder] = !collapsed
				}
				uikit.Glyph(c, lucide.Folder()).Size(uikit.IconInline, uikit.IconInline)
				name := entry.folder[strings.LastIndex(entry.folder, "/")+1:]
				uikit.Tip(c, uikit.BodyStrong(c, name).TextColor(t.Text).Grow(1).SingleLine(), entry.folder)
				uikit.Meta(c, strconv.Itoa(a.folderCount(entry.folder))).FontFeatures("tnum")
			})
			return
		}
		i := entry.index
		r := a.rules[i]
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		line := ui.Row(c).Style(style.MinHeight(uikit.HeightControl+12), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
		if row.Selected() || entry.index == e.index {
			uikit.Selected(c, line, active)
		}
		var p capture.RulePreview
		if preview != nil {
			p = preview[i]
			if p.Reason != "" {
				uikit.Tip(c, line, p.Reason)
			}
			if p.Step == 0 {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				line.Style(ui.LiveOpacity(0.45))
			}
		}
		line.Children(func() {
			if entry.depth > 0 {
				// TODO(mygo 1.0): .Width(float32(entry.depth) * 16) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box(c).Style(style.Width(float32(entry.depth) * 16))
			}
			on := !r.Disabled
			if uikit.Switch(c, &on).Label(locales.EnableRule(i + 1)).Changed() {
				a.switchRule(i, on)
			}
			icon, kind := ruleIcons[max(slices.Index(ruleTypes, r.Type), 0)], ruleLabel(r.Type)
			switch r.Block {
			case capture.BlockHide:
				icon, kind = hideIcon, locales.BlockHide()
			case capture.BlockRefuseHide:
				icon, kind = hideIcon, locales.BlockRefuseHide()
			case capture.BlockDrop:
				kind = locales.BlockDropConnection()
			}
			uikit.Tip(c, uikit.Glyph(c, icon), kind)
			ui.Column(c).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row(c).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Body(c, cmp.Or(r.Name, r.Match)).TextColor(t.Text).Grow(1).SingleLine()
					if r.Scenario != "" {
						uikit.Tip(c, uikit.Meta(c, r.Scenario).MaxWidth(96).SingleLine(), locales.InScenario(r.Scenario))
					}
					// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					switch {
					case p.Step > 0:
						pal := uikit.Colors(t)
						// TODO(mygo 1.0): .Background(pal.Primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box(c).Size(16, 16).Style(style.Radius(8), style.Background(pal.Primary), style.Align(style.Center), style.Justify(style.Center)).
							Label(locales.ActsOrdinal(ordinal(p.Step))).Children(func() {
							uikit.Caption(c, strconv.Itoa(p.Step)).FontWeight(500).TextColor(pal.PrimaryForeground).FontFeatures("tnum")
						})
					case preview == nil && a.srv != nil:
						if n := a.srv.RuleHits(r); n > 0 {
							uikit.Tip(c, uikit.Meta(c, strconv.Itoa(n)).Font(uikit.FontMono).FontFeatures("tnum"),
								locales.RulesChangedSinceLaunch(n))
						}
					}
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row(c).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					summary := ruleSummary(r)
					uikit.Tip(c, uikit.Meta(c, summary).Font(uikit.FontMono).Grow(1).MaxLines(2), summary)
				})
			})
		})
	})
	c.SetTheme(t)
	if choice >= 0 && choice < len(rows) && rows[choice].index >= 0 && rows[choice].index != e.index {
		i := rows[choice].index
		a.editRule(i, a.rules[i])
	}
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
	c := ui.Current()
	e := &a.ruleUI
	breakpoint := e.kind == "Request breakpoint" || e.kind == "Response breakpoint" || e.kind == "WebSocket message breakpoint"
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Input(&e.draft.Name).Label(locales.RuleName()).Placeholder(cmp.Or(e.draft.Match, locales.UntitledRule())).Grow(1).MaxWidth(360).Height(uikit.HeightControl)
		on := !e.draft.Disabled
		if uikit.Switch(&on).Label(locales.RuleEnabled()).Changed() {
			e.draft.Disabled = !on
		}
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
	// Each rule's form starts at its top, not where the last one was scrolled.
	ui.ScrollView().Key(fmt.Sprint("rule-form", e.index)).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Form(func() {
			uikit.FormRow(locales.TypeText(), "", "", func() {
				labels := ruleLabels
				if a.toolsPage == "mocks" {
					labels = []string{"Map Local", "Code Mock"}
				}
				uikit.Select(&e.kind, labels).Label(locales.RuleType()).Width(uikit.WidthFieldWide)
			})
			uikit.FormRow(locales.Method(), "", "", func() {
				uikit.Input(&e.draft.Method).Width(95).Label(locales.MatchMethod()).Placeholder(locales.Any()).Font(uikit.FontMono)
			})
			uikit.FormRow(locales.Url(), urlHelp()[max(slices.Index([]string{rules.URLContains, rules.URLWildcard, rules.URLRegex}, e.draft.MatchMode), 0)], "", func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(style.Fill)).Children(func() {
					modes := []string{rules.URLContains, rules.URLWildcard, rules.URLRegex}
					mode := max(slices.Index(modes, e.draft.MatchMode), 0)
					uikit.Segmented(&mode, locales.Contains(), locales.Wildcard(), locales.Regex()).Label(locales.UrlMatch())
					e.draft.MatchMode = modes[mode]
					uikit.Input(&e.draft.Match).Label(locales.MatchUrl()).Placeholder(urlPlaceholders[mode]).Font(uikit.FontMono).Grow(1).MinWidth(0)
				})
			})
			uikit.FormRow(locales.Apps(), locales.CommaSeparatedAppNamesMatches(), "", func() {
				uikit.Input(&e.apps).Label(locales.MatchApps()).Placeholder(locales.Any()).FillWidth()
			})
			uikit.FormRow(locales.RequestHeadersLabel(), "", "", func() { a.ruleHeaderConditions(t) })
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch e.kind {
			case "Network conditions":
				uikit.FormRow(locales.CopyPreset(), locales.CopiesValuesLaterPresetEdits(), "", func() {
					presets := a.networkPresets()
					names := make([]string, 0, len(presets))
					for _, p := range presets {
						names = append(names, p.Name)
					}
					uikit.Select(&e.networkPreset, names).Label(locales.NetworkRulePreset()).Placeholder(locales.ChooseAPreset()).Width(uikit.WidthWide).OnChange(func() {
						for _, p := range a.networkPresets() {
							if p.Name == e.networkPreset {
								e.network = newNetworkDraft(p)
								break
							}
						}
					})
				})
				uikit.FormRow(locales.Conditions(), locales.FirstMatchingNetworkRuleReplaces(), "", func() { e.network.fields() })
				uikit.FormRow(locales.Scope(), "", "", func() {
					uikit.Meta(locales.HttpInspectedHttpsAndSse2())
				})
			case "Map Local":
				a.loadRuleBody()
				uikit.FormRow(locales.ResponseFrom(), locales.AFileUpTo8(), "", func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Width(style.Fill)).Children(func() {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(style.Fill)).Children(func() {
							uikit.Input(&e.draft.Target).Label(locales.ResponseFile()).Placeholder(locales.AFileOrAFolder()).Font(uikit.FontMono).Grow(1)
							if uikit.SecondaryButton(locales.File2()).Clicked() {
								a.browseRuleFile(false)
							}
							if uikit.SecondaryButton(locales.Folder()).Clicked() {
								a.browseRuleFile(true)
							}
						})
						if e.draft.Target != "" {
							uikit.Tip(uikit.Meta(e.draft.Target).Font(uikit.FontMono).SingleLine().TruncateMiddle().MinWidth(0), e.draft.Target)
						}
					})
				})
				uikit.FormRow(locales.DelayMs(), locales.DelayMapLocalHelp(), "", func() {
					uikit.Input(&e.delay).Label(locales.DelayMs()).Placeholder("0").Font(uikit.FontMono).Width(uikit.WidthFieldWide)
				})
				if !e.bodyDir {
					uikit.FormRowTall(locales.Body(), cmp.Or(e.bodyNote, locales.SaveRuleWritesItTo()), "", func() ui.Element {
						if e.body == nil {
							return uikit.Hint(e.bodyNote)
						}
						e.body.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
						e.body.Theme = uikit.EditorThemeFor(t, e.body.Focused())
						// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						return ui.Box().Style(style.Height(180), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusControl)).Children(func() {
							editor.View(e.body).Grow(1).FillWidth().FocusRing(true)
						})
					})
				}
				if e.bodyDir {
					uikit.FormRow(locales.StripPath(), locales.ApiUsers42JsonReads(), "", func() {
						uikit.Input(&e.draft.PathFrom).Label(locales.StripPathPrefix()).Placeholder("/api").Font(uikit.FontMono).Width(uikit.WidthFieldWide)
					})
				}
				uikit.FormRow(locales.Status(), "", "", func() {
					uikit.NumberField(&e.status, &e.statusValue, 200, 599, 1, "", locales.ResponseStatus(), "", nil)
				})
				uikit.FormRow(locales.RequestHeadersLabel(), locales.ConnectionHeadersAreRemovedThe(), "", func() {
					uikit.TextArea(&e.headers).Height(76).FillWidth().Font(uikit.FontMono).Radius(uikit.RadiusControl).Label(locales.ResponseHeaders()).Placeholder("Content-Type: application/json")
				})
			case "Map Remote":
				uikit.FormRow(locales.SendTo(), locales.SchemeHostAndPortA(), "", func() {
					uikit.Input(&e.draft.Target).Label(locales.TargetBaseUrl()).Placeholder("http://127.0.0.1:8080").Font(uikit.FontMono).FillWidth()
				})
				uikit.FormRow(locales.RewritePath(), locales.APathStartingWithThe(), "", func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
						uikit.Input(&e.draft.PathFrom).Label(locales.RewritePathFrom()).Placeholder("/v1/").Font(uikit.FontMono).Grow(1)
						uikit.Meta("→")
						uikit.Input(&e.draft.PathTo).Label(locales.RewritePathTo()).Placeholder("/api/v1/").Font(uikit.FontMono).Grow(1)
					})
				})
				uikit.FormRow(locales.HostHeader(), locales.ForAServerThatServes(), "", func() {
					uikit.Checkbox(&e.draft.KeepHost, locales.KeepOriginalHostHeader())
				})
			case "Block":
				uikit.FormRow(locales.Action(), blockHelp[max(slices.Index(capture.BlockActions, e.draft.Block), 0)], "", func() {
					ui.Row().Children(func() {
						choice := max(slices.Index(capture.BlockActions, e.draft.Block), 0)
						uikit.Segmented(&choice, locales.Refuse(), locales.DropConnection(), locales.Hide(), locales.BlockAndHide()).Label(locales.BlockAction())
						e.draft.Block = capture.BlockActions[choice]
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
					choice := max(0, slices.Index(values, e.draft.Direction))
					uikit.Segmented(&choice, labels...).Label(locales.WebsocketBreakpointDirection())
					e.draft.Direction = values[choice]
				})
			default:
				uikit.FormRow(locales.Pauses(), locales.ContinueOrAbortInThe(), "", func() { uikit.Body(locales.WhileBreakpointsIsOn()) })
			}
			if !breakpoint {
				uikit.FormRow(locales.MarkColor(), "", "", func() {
					uikit.Select(&e.color, append([]string{"None"}, capture.MarkColorNames...)).Label(locales.MarkColor()).Width(uikit.WidthFieldWide)
				})
				uikit.FormRow(locales.Scenario(), locales.ARuleInAScenario(), "", func() {
					uikit.Input(&e.draft.Scenario).Label(locales.RuleScenario()).Placeholder(locales.None()).Width(uikit.WidthFieldWide)
				})
			}
			uikit.FormRow(locales.GraphqlOperation(), locales.ExactSelectedOperationNameCase(), "", func() {
				uikit.Input(&e.draft.Operation).Label(locales.MatchGraphqlOperation()).Placeholder(locales.Any()).Font(uikit.FontMono).FillWidth()
			})
			uikit.FormRow(locales.FolderName(), locales.FolderHelp(), "", func() {
				uikit.Input(&e.draft.Folder).Label(locales.FolderName()).Placeholder(locales.FolderPlaceholder()).Width(260)
			})
		})
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		if e.problem != "" {
			uikit.ErrorText(e.problem).Grow(1).MaxLines(2)
		} else {
			uikit.Meta(locales.ChangesApplyToNewRequests()).Grow(1).SingleLine()
		}
		if uikit.TipKeys(uikit.PrimaryButton(locales.SaveRule()), locales.SaveRule(), saveKeys()...).Clicked() {
			a.saveRule()
		}
	})
	// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
	c.OnShortcut(ui.Cmd, ui.KeyS, a.saveRule) // the Tools window's menu takes it first
}

var urlPlaceholders = []string{"api.example.com/v1/", "*.example.com/v1/users/*", `^https://api\.example\.com/v1/users/\d+$`}

func urlHelp() []string {
	return []string{locales.UrlLiteralHelp(), locales.UrlWildcardHelp(), locales.UrlRegexHelp()}
}

// ruleSummary is what a rule matches, in one line.
func ruleSummary(r capture.Rule) string {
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
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
		current := strings.TrimSuffix(e.draft.Target, ".js")
		label := cmp.Or(current, locales.ChooseAScript())
		if current != "" && !slices.Contains(a.scripts.names, current) {
			label = locales.MissingNamed(current)
		}
		uikit.MenuSelect(label, func(m *ui.Menu) {
			for _, name := range a.scripts.names {
				if m.Item(name).Radio(name == current).Chosen() {
					e.draft.Target = scriptFile(name)
				}
			}
			if len(a.scripts.names) > 0 {
				m.Separator()
			}
			if m.Item(locales.NewScript()).Chosen() {
				text := newScriptText
				if e.kind == "Code Mock" {
					text = newMockScriptText
				}
				if name, ok := a.newScript(&a.scripts, cmp.Or(strings.TrimSpace(e.draft.Name), "Untitled"), text); ok {
					e.draft.Target = scriptFile(name)
				}
			}
		}).Label(locales.RuleScript()).Width(uikit.WidthWide)
		if current != "" && slices.Contains(a.scripts.names, current) {
			if uikit.Tip(uikit.SecondaryButton(locales.EditScript()), locales.DefinesHooks(scriptHooks(&a.scripts, current))).Clicked() {
				a.openScript(current)
			}
		}
	})
}

// ruleHeaderConditions edits the request headers the draft needs.
func (a *app) ruleHeaderConditions(t *ui.Theme) {
	e := &a.ruleUI
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(style.Fill)).Children(func() {
		remove := -1
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := range e.draft.When {
			h := &e.draft.When[i]
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key(fmt.Sprint("when", i)).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
				uikit.Input(&h.Name).Label(locales.HeaderName(i + 1)).Placeholder(locales.Name()).Font(uikit.FontMono).Width(150)
				op := cmp.Or(h.Op, rules.HeaderEquals)
				uikit.SelectLabels(&op, rules.HeaderOps, optionLabel).Label(locales.HeaderComparison(i + 1)).Width(100)
				h.Op = op
				if op != rules.HeaderPresent {
					uikit.Input(&h.Value).Label(locales.HeaderValue(i + 1)).Placeholder(locales.Value()).Font(uikit.FontMono).Grow(1)
				} else {
					ui.Spacer()
				}
				if uikit.RowIconButton(locales.RemoveHeader(i+1), locales.RemoveCondition(), closeIcon).Clicked() {
					remove = i
				}
			})
		}
		if remove >= 0 {
			e.draft.When = slices.Delete(e.draft.When, remove, remove+1)
		}
		ui.Row().Children(func() {
			if uikit.CompactButton(locales.AddHeaderCondition()).Clicked() {
				e.draft.When = append(e.draft.When, rules.HeaderCondition{Op: rules.HeaderEquals})
			}
		})
	})
}

var blockHelp = []string{
	"Answers 403 without contacting the server.",
	"Closes the client’s connection without an answer, as a network failure would. Clients may retry GET.",
	"Proxies it as usual but keeps it out of the table. Rules below it do not act on it.",
	"Answers 403 without contacting the server and keeps the blocked request out of the table.",
}
