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
	filter         ruleFilter
	shown          map[string]bool // the optional fields the form shows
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
	forward        string // a Map Remote draft's Target, as typed
	network        networkDraft
	networkPreset  string // copies values, never links a saved rule to a preset
	// body edits a Map Local file's response, read from bodyFile as bodyText;
	// nil for a folder or a file it cannot edit, as bodyNote says.
	body             *editor.State
	bodyFile         store.File
	bodyText         string
	bodyNote         string
	bodyDir          bool
	folded           map[string]bool // scenarios a person closed or opened in the list
	query            string
	chosen           *ui.Set[any] // rule indices
	deletingSelected bool
	deletingRule     int // the rule deleting asks about
	// draftRev counts the drafts seeded into the editor, so the form is
	// made anew when another rule (or the saved one) is shown.
	draftRev int
}

var ruleTypes = []capture.RuleType{capture.RuleMapLocal, capture.RuleMapRemote, capture.RuleBlock, capture.RuleScript, capture.RuleCodeMock, capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage, capture.RuleNetwork, capture.RuleRewrite}
var ruleLabels = []string{"Map Local", "Map Remote", "Block", "Script", "Code Mock", "Request breakpoint", "Response breakpoint", "WebSocket message breakpoint", "Network conditions", "Rewrite"}
var hideIcon = lucide.EyeOff()
var rulesIcon = lucide.SlidersHorizontal()

// ruleKind is one thing a rule is for, whatever types do it.
type ruleKind struct {
	kind        capture.RuleType // what a new one starts as
	icon        *ui.SVG
	title, hint func() string
}

// ruleKinds are in the order a person is likely to need them.
var ruleKinds = []ruleKind{
	{capture.RuleMapRemote, lucide.ArrowRightLeft(), locales.RuleForward, locales.RuleForwardHint},
	{capture.RuleRewrite, lucide.Replace(), locales.RuleChange, locales.RuleChangeHint},
	{capture.RuleMapLocal, fileInputIcon, locales.RuleFile, locales.RuleFileHint},
	{capture.RuleBlock, lucide.Ban(), locales.RuleRefuse, locales.RuleRefuseHint},
	{capture.RuleNetwork, lucide.Hourglass(), locales.RuleSlow, locales.RuleSlowHint},
	{capture.RuleBreak, breakIcon, locales.RulePause, locales.RulePauseHint},
	{capture.RuleScript, scriptsIcon, locales.RuleRun, locales.RuleRunHint},
}

func ruleKindOf(kind capture.RuleType) ruleKind {
	switch kind {
	case capture.RuleBreakResponse, capture.RuleBreakMessage:
		kind = capture.RuleBreak
	case capture.RuleCodeMock:
		kind = capture.RuleScript
	}
	return ruleKinds[max(slices.IndexFunc(ruleKinds, func(k ruleKind) bool { return k.kind == kind }), 0)]
}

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
	e.open, e.deleting, e.index, e.draft = true, false, index, r
	e.rewrite = newRewriteDraft(r)
	e.draftRev++
	if e.chosen == nil {
		e.chosen = ui.NewSet[any]()
	}
	if index < 0 {
		e.chosen.Clear()
	} else {
		e.chosen.Replace(index)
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
	e.body, e.bodyFile, e.bodyText, e.bodyNote, e.bodyDir = nil, store.File{}, "", "", false
	e.forward = shortTarget(r.Target)
	e.shown = map[string]bool{
		"mode": r.MatchMode != matchMode(r.Match), "method": r.Method != "", "apps": len(r.Apps) > 0, "headers": len(r.When) > 0,
		"operation": r.Operation != "", "path": r.PathFrom != "" || r.PathTo != "", "headers-out": len(r.Headers) > 0, "delay": r.DelayMS > 0,
		"color": r.Color != "", "name": r.Name != "",
	}
}

// matchMode reads how a URL typed as match is meant: a * stands for any text.
func matchMode(match string) string {
	if strings.Contains(match, "*") {
		return rules.URLWildcard
	}
	return rules.URLContains
}

// closeRule leaves the editor without saving.
func (a *app) closeRule() {
	a.discardRuleDraft()
	a.ruleUI.finishRewrite()
}

// loadRuleBody reads the draft's Map Local file into the body editor when
// the target changed, unless the body has edits the new target would lose.
func (a *app) loadRuleBody() {
	e := &a.ruleUI
	target := strings.TrimSpace(e.draft.Target)
	if e.bodyFile.Path == target && (e.body != nil || e.bodyDir || e.bodyNote != "") {
		return
	}
	if e.ruleBodyEdited() {
		e.draft.Target = e.bodyFile.Path
		e.problem = locales.RuleSaveBodyFirst()
		return
	}
	e.body, e.bodyFile, e.bodyText, e.bodyNote, e.bodyDir = nil, store.File{Path: target}, "", "", false
	var data []byte
	if target == "" {
		e.bodyNote = locales.SavingCreatesMock()
	} else if info, err := os.Stat(target); err == nil && info.IsDir() {
		e.bodyDir = true
		return
	} else if errors.Is(err, os.ErrNotExist) {
		e.bodyNote = locales.SavingCreatesFile()
	} else if err != nil {
		e.bodyNote = locales.CannotReadFile(err.Error())
		return
	} else if info.Size() > 8<<20 {
		e.bodyNote = locales.LargerThan8Mib()
		return
	} else if !info.Mode().IsRegular() {
		e.bodyNote = locales.BinaryContentEditOutside()
		return
	} else if data, err = e.bodyFile.Read(); err != nil {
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
	a.openTools("rules")
}

// openRulesFiltered shows Rules with one tool's kinds in front. The palette
// and the Tools menu call it; the filter is a view, not a saved setting.
func (a *app) openRulesFiltered(filter ruleFilter) {
	a.closeRule()
	a.ruleUI.filter = filter
	a.openTools("rules")
}

func (a *app) ruleFromFlow(f flow, kind capture.RuleType) {
	if kind == capture.RuleRewrite {
		a.rewriteFromValue(f, "request.header.", "")
		return
	}
	r := capture.Rule{Type: kind, Match: capture.CapturedPattern(f.url), MatchMode: rules.URLRegex, Method: f.method}
	if r.Method == "WS" {
		r.Method = "GET"
	}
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
		r.Name = "" // the list says what it matches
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
// cleanup for files that only the rules can still reach. The rules are kept
// in the order they are tried, and the editor follows the rule it shows.
func (a *app) applyRuleChangesWithDrop(next []capture.Rule, drop func()) bool {
	next = capture.GroupRules(next)
	if a.rulesPath == "" {
		a.ruleUI.problem = locales.RulesStorageUnavailable()
		return false
	}
	handle, err := a.writeRulesWithDrop(next, drop)
	if err != nil {
		a.ruleUI.problem = err.Error()
		return false
	}
	if e := &a.ruleUI; e.index >= 0 && e.index < len(a.rules) {
		same := func(r capture.Rule) bool { return reflect.DeepEqual(r, a.rules[e.index]) }
		if e.index >= len(next) || !same(next[e.index]) {
			if i := slices.IndexFunc(next, same); i >= 0 {
				e.index = i
			}
		}
	}
	previous := a.rules
	a.rules = next
	if a.srv != nil {
		a.srv.SetRules(next)
	}
	a.ruleUI.problem = ""
	if len(next) < len(previous) {
		a.undoNotice(locales.RulesDeleted(), handle)
		return true
	}
	if !a.breakOn {
		for _, r := range next {
			if r.Disabled || !ruleFilterBreakpoints.matches(r.Type) || slices.ContainsFunc(previous, func(old capture.Rule) bool { return reflect.DeepEqual(old, r) }) {
				continue
			}
			a.notify(notice{level: noticeInfo, text: locales.RuleBreakpointsOff(), action: locales.TurnOnBreakpoints(),
				valid: func() bool { return !a.breakOn && a.srv != nil },
				run:   func() { a.breakOn = true; a.srv.SetBreak(true) }})
			return true
		}
	}
	a.done(locales.RulesSavedApplyToNew())
	return true
}

// joinScenario settles the group of a rule being saved. One in a new scenario
// acts at once, unless another scenario is on.
func (a *app) joinScenario(r *capture.Rule) error {
	r.Scenario = strings.TrimSpace(r.Scenario)
	if r.Scenario == "" && a.ruleUI.shown["scenario"] {
		return errors.New(locales.EnterAScenarioNameWithout())
	}
	active := capture.ActiveScenario(a.rules)
	r.ScenarioActive = r.Scenario != "" && (r.Scenario == active || active == "" && !slices.Contains(a.scenarioNames(), r.Scenario))
	return nil
}

func (a *app) saveRule() {
	e := &a.ruleUI
	r := e.draft
	if r.Type == capture.RuleRewrite {
		a.saveRewrite()
		return
	}
	r.Match, r.Method = strings.TrimSpace(r.Match), strings.ToUpper(strings.TrimSpace(r.Method))
	if r.Match == "" {
		e.problem = locales.RuleMissingURL()
		return
	}
	if !e.shown["mode"] {
		r.MatchMode = matchMode(r.Match)
	}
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
	if r.Type == capture.RuleMapRemote {
		r.Target = strings.TrimSpace(e.forward)
		if u, err := forwardTarget(r.Target); err == nil {
			r.Target = u.String()
		}
	}
	if err := a.joinScenario(&r); err != nil {
		e.problem = err.Error()
		return
	}
	if r.Type == capture.RuleBreak || r.Type == capture.RuleBreakResponse || r.Type == capture.RuleBreakMessage {
		r.Scenario, r.ScenarioActive = "", false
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
		if e.ruleBodyEdited() && r.Target != e.bodyFile.Path {
			e.problem = locales.RuleSaveBodyFirst()
			return
		}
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
	if e.index < 0 {
		next = append(next, r)
	} else {
		next[e.index] = r
	}
	if r.Type == capture.RuleMapLocal && e.ruleBodyEdited() {
		// The rule must be valid before its file changes.
		if err := capture.ValidateRules(next); err != nil {
			e.problem = err.Error()
			return
		}
		body := documentText(e.body.Buffer)
		file := e.bodyFile
		file.Path = r.Target // a generated path when no file was selected
		if err := file.Write([]byte(body)); err != nil {
			e.problem = locales.WriteResponseFile(err.Error())
			return
		}
		if r.Target != strings.TrimSpace(e.draft.Target) { // a new file in mocks
			// The draft owns it from now on, and loses it unless saved.
			e.draft.Target, e.unsavedMock = r.Target, r.Target
		}
		e.bodyText, e.bodyFile, e.bodyNote = body, file, ""
	}
	if a.applyRuleChanges(next) {
		if e.unsavedMock == r.Target {
			e.unsavedMock = "" // the rule now owns this file
		}
		a.closeRule()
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
	if a.applyRuleChanges(next) {
		a.ruleUI.chosen.Clear() // it holds the old indexes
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
	win, rev := a.win, a.ruleUI.draftRev
	title := locales.ChooseLocalResponseFile()
	if folder {
		title = locales.ChooseResponseFolder()
	}
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: title, Directory: folder})
		if err != nil {
			a.fail(locales.ChooseResponse(), err)
			return
		}
		if len(paths) > 0 {
			win.Update(func() {
				if e := &a.ruleUI; e.open && e.draftRev == rev {
					e.draft.Target = paths[0]
					a.loadRuleBody()
					changed()
				}
			})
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
		clear(a.ruleUI.folded)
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

// rulesPage is every rule in one list, grouped by scenario in the order they
// are tried, with the one being edited beside it. Testing a request numbers
// the rules that act on it in the order they act, and fades the others.
func (a *app) rulesPage() {
	e := &a.ruleUI
	if e.index >= len(a.rules) { // the rules were reloaded from disk
		a.closeRule()
	}
	if e.chosen == nil {
		e.chosen = ui.NewSet[any]()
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

	testVisible := ui.NewSignal(e.test != "")
	// The editor stands beside the list, or over it where the list would be too
	// narrow to read; its × goes back.
	covered := derive(func() bool { return e.open && a.toolRoom() < ruleListMinWidth+ruleEditorWidth }).Get
	ui.Column().Hidden(covered).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(0, uikit.PanelPadding, uikit.PanelPadding, uikit.PanelPadding), style.Gap(uikit.SpaceM)).Children(func() {
		ui.Row().Style(style.Height(uikit.HeightPageRow), style.Gap(uikit.SpaceM), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			uikit.Heading(locales.Rules()).Style(style.Grow(1), style.SingleLine(true))
			ui.DynamicOn(testVisible.Get, func(shown bool) {
				label, icon := locales.TestARequest(), testIcon
				if shown {
					label, icon = locales.Close(), closeIcon
				}
				uikit.LinkButton(label, icon).OnClick(func() {
					testVisible.Set(!shown)
					if shown {
						requestText.Set("")
						body.Set("")
					}
				})
			})
			uikit.MoreMenu(locales.MoreRuleOptions(), func(m *ui.Menu) {
				m.Item(locales.Scripts()).Icon(menuIcon(scriptsIcon)).OnClick(act(func() { a.openTools("scripts") }))
				m.Separator()
				for _, filter := range []ruleFilter{ruleFilterAll, ruleFilterMapRemote, ruleFilterMapLocal, ruleFilterNetwork, ruleFilterBreakpoints} {
					m.Item(filter.label()).Radio(e.filter == filter).OnClick(act(func() { e.filter = filter }))
				}
			})
			ui.DynamicOn(observeField(&e.open).Get, func(editing bool) {
				if editing {
					uikit.PopoverMenuButton(uikit.SecondaryButton(locales.NewRule(), plusIcon), a.newRuleMenu)
				} else {
					uikit.PopoverMenuButton(uikit.PrimaryButton(locales.NewRule(), plusIcon), a.newRuleMenu)
				}
			})
		})
		ui.Show(observeValue(func() bool { return e.filter != ruleFilterAll }).Get, func() {
			uikit.TextActionRow(uikit.SpaceXS, func() ui.Element {
				return uikit.Meta(derive(func() string { return locales.RulesShowingOnly(e.filter.label()) }).Get)
			}, func() {
				uikit.LinkButton(locales.Clear(), closeIcon).OnClick(act(func() { e.filter = ruleFilterAll }))
			})
		})
		ui.Show(testVisible.Get, func() {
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
		ui.Show(derive(func() bool { return len(a.rules) >= manyRules || e.query != "" }).Get, func() { a.ruleSearch() })
		a.ruleBulkBar()
		ui.DynamicOn(derive(func() string {
			switch {
			case len(a.rules) == 0:
				return "empty"
			case strings.TrimSpace(e.query) != "" && len(a.ruleListRows()) == 0:
				return "unmatched"
			}
			return ""
		}).Get, func(empty string) {
			switch empty {
			case "empty":
				uikit.EmptyState(locales.RuleEmptyTitle(), locales.RuleEmptyHint(), func() {
					uikit.SecondaryButton(locales.RuleGoCapture(), captureIcon).OnClick(act(func() { a.openPageTab(pageLive, tabOpen{}) }))
				})
			case "unmatched":
				uikit.EmptyState(locales.NoMatchingRules(), locales.NoRulesMatch(strings.TrimSpace(e.query)), func() {
					uikit.SecondaryButton(locales.ClearRuleFilter(), closeIcon).OnClick(act(func() {
						e.query = ""
						e.chosen.Clear()
					}))
				})
			default:
				a.ruleList(preview, testing)
			}
		})
	})
	ui.DynamicOn(derive(e.detailKey).Get, func(string) {
		if !e.open {
			return
		}
		ui.Column().Style(style.Dynamic(func() style.Attr {
			if covered() {
				return style.Of(style.Grow(1), style.BorderWidth(0))
			}
			return style.Of(style.Width(ruleEditorWidth+uikit.HairlineWidth), style.NoShrink(true), style.BorderWidth(0, 0, 0, uikit.HairlineWidth))
		}), style.BorderColor(uikit.P.Border), style.MinWidth(0), style.MinHeight(0), style.Padding(0, uikit.PanelPadding, uikit.PanelPadding, uikit.PanelPadding), style.Gap(uikit.SpaceL)).Children(func() {
			a.ruleDetail()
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
				a.deleteSelectedRules([]int{e.deletingRule})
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
	a.scenarioDialogs()
	// The Tools window's menu takes the Save shortcut first.
	ui.Shortcut(ui.Cmd, ui.KeyS, act(func() {
		if e.open {
			a.saveRule()
		}
	}))
}

const (
	// manyRules is how many rules the list holds before it offers a filter.
	manyRules = 10
	// ruleEditorWidth is the rule editor beside the list, and ruleListMinWidth
	// the least the list keeps there.
	ruleEditorWidth  = 360
	ruleListMinWidth = 320
)

// newRuleMenu offers the kinds of rule by what they are for.
func (a *app) newRuleMenu(m *ui.Menu) {
	for _, k := range ruleKinds {
		m.Item(k.title() + "…").Icon(menuIcon(k.icon)).Trailing(k.hint()).OnClick(act(func() { a.newRule(k.kind) }))
	}
	m.Separator()
	scenario := m.Item(locales.ScenarioNew()).Icon(menuIcon(layersIcon)).Trailing(locales.ScenarioNewHint()).OnClick(act(a.openScenarioSave))
	if len(a.looseRules()) == 0 {
		// Bare: a menu item has no uikit tip, and actionMenu no room for its hint.
		scenario.Disabled(true).Tooltip(locales.ScenarioNeedsRules())
	}
}

// newRule opens the editor on a new rule of kind, in the scenario that is on.
func (a *app) newRule(kind capture.RuleType) {
	r := capture.Rule{Type: kind, KeepHost: kind == capture.RuleMapRemote}
	if capture.ScenarioRule(kind) {
		r.Scenario = capture.ActiveScenario(a.rules)
	}
	a.editRule(-1, r)
	a.ruleUI.rewrite.rows = nil
}

// detailKey names the draft the form edits: another rule, a kind other than
// the form's, or a draft seeded again makes the form anew.
func (e *ruleEditor) detailKey() string {
	return fmt.Sprintf("%t/%d/%d/%s", e.open, e.index, e.draftRev, e.draft.Type)
}

// ruleSearch filters the list by name, type or match URL. It is above the
// list, so Ctrl/Cmd+F in this page reaches it without a global shortcut.
func (a *app) ruleSearch() {
	e := &a.ruleUI
	ui.Row().Children(func() {
		field, input := uikit.SearchFieldInput(bindField(&e.query), locales.SearchRules(), locales.SearchRules())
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

// selectedRuleIndexes are the chosen rule rows, without those the filter
// hides.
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
			uikit.CompactButton(locales.EnableSelectedRules(), checkIcon).OnClick(act(func() { a.setSelectedRulesDisabled(indices, false) }))
			uikit.CompactButton(locales.DisableSelectedRules(), closeIcon).OnClick(act(func() { a.setSelectedRulesDisabled(indices, true) }))
			uikit.CompactButton(locales.DeleteSelectedRules(), clearIcon).OnClick(act(func() { e.deletingSelected = true }))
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

// deleteSelectedRules removes the rules at indices after confirmation, closing
// an editor that showed one of them.
func (a *app) deleteSelectedRules(indices []int) {
	e := &a.ruleUI
	shown := e.index >= 0 && slices.Contains(indices, e.index)
	next := slices.Clone(a.rules)
	for _, i := range slices.Backward(indices) {
		next = slices.Delete(next, i, i+1)
	}
	if !a.applyRuleChanges(next) {
		return
	}
	e.chosen.Clear()
	e.deletingSelected = false
	if shown {
		a.closeRule()
	}
}

// ruleListRow is one line of the rules list: a group's header or a rule.
type ruleListRow struct {
	scenario string // the group's, empty for the rules in none
	index    int    // the rule's index in a.rules, or -1 for a header
	key      string // what the rule is, so its row is made anew when it changes
}

// groupFolded reports whether a group shows its header alone. A scenario that
// is off does until a person opens it.
func (a *app) groupFolded(scenario string) bool {
	e := &a.ruleUI
	if e.query != "" || e.open && e.index >= 0 && e.index < len(a.rules) && a.rules[e.index].Scenario == scenario {
		return false
	}
	if folded, ok := e.folded[scenario]; ok {
		return folded
	}
	return scenario != "" && !a.scenarioActive(scenario)
}

// ruleListRows are the rules in the order they are tried, each scenario's
// under a header and the rules in none last. Without scenarios there is
// nothing to tell apart, so there is no header.
func (a *app) ruleListRows() []ruleListRow {
	query := strings.ToLower(strings.TrimSpace(a.ruleUI.query))
	grouped := slices.ContainsFunc(a.rules, func(r capture.Rule) bool { return r.Scenario != "" })
	var rows []ruleListRow
	group, started := "", false
	for _, i := range capture.RuleOrder(a.rules) {
		r := a.rules[i]
		if !a.ruleUI.filter.matches(r.Type) || query != "" && !slices.ContainsFunc(
			[]string{r.Name, ruleLabel(r.Type), ruleKindOf(r.Type).title(), string(r.Type), ruleSummary(r), a.ruleEffect(r), r.Scenario},
			func(text string) bool { return strings.Contains(strings.ToLower(text), query) }) {
			continue
		}
		if grouped && (!started || r.Scenario != group) {
			rows = append(rows, ruleListRow{scenario: r.Scenario, index: -1})
		}
		group, started = r.Scenario, true
		if !grouped || !a.groupFolded(group) {
			rows = append(rows, ruleListRow{scenario: group, index: i, key: ruleKey(r)})
		}
	}
	return rows
}

// ruleList is the rules with their check boxes, in the order they are tried.
// A rule's row follows its box and the test request's preview without being
// made again; a rule that changed is made anew.
func (a *app) ruleList(preview *ui.Memo[[]capture.RulePreview], testing *ui.Memo[bool]) {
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
			return "scenario:" + row.scenario
		}
		return row.index
	}, func(row ruleListRow, _ ui.ListRow) {
		if row.index < 0 {
			a.ruleGroupHeader(row.scenario)
			return
		}
		i := row.index
		r := a.rules[i]
		scope, effect := ruleSummary(r), a.ruleEffect(r)
		step := derive(func() rulePreviewKey {
			return rulePreviewKey{step: stepAt(i), testing: testing.Get()}
		})
		off := derive(func() bool {
			return a.ruleDisabled(i) || r.Scenario != "" && !a.scenarioActive(r.Scenario)
		})
		indent := uikit.SpaceM
		if slices.ContainsFunc(a.rules, func(r capture.Rule) bool { return r.Scenario != "" }) {
			indent += uikit.HeightRowAction
		}
		line := ui.Row().Label(locales.RuleIndexName(i+1, cmp.Or(r.Name, scope))).Style(
			style.Height(uikit.HeightTabs), style.PaddingStart(indent), style.PaddingEnd(uikit.SpaceM),
			style.Gap(uikit.SpaceM), style.Align(style.Center), style.Radius(uikit.RadiusControl),
			style.Opacity(func() float32 {
				if key := step.Get(); key.testing && key.step == 0 || !key.testing && off.Get() {
					return 0.45
				}
				return 1
			}),
		)
		line.Children(func() {
			a.ruleCheckbox(i)
			if ruleFilterBreakpoints.matches(r.Type) {
				ui.Show(derive(func() bool { return !a.breakOn }).Get, func() {
					uikit.Meta(locales.BreakpointsOff()).Style(style.NoShrink(true))
				})
			}
			icon := ruleIcon(r)
			uikit.Tip(uikit.Glyph(icon).Style(style.NoShrink(true)), ruleKindOf(r.Type).title())
			uikit.Tip(uikit.DataBody(strings.TrimPrefix(scope, "https://")).Style(style.Width(0), style.Grow(2), style.MinWidth(0), style.SingleLine(true)), scope)
			ui.Row().Style(style.Width(0), style.Grow(3), style.MinWidth(0), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
				uikit.Tip(uikit.Body(effect).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1)), effect)
				if r.Name != "" {
					uikit.Tip(uikit.Meta(r.Name).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(3)), r.Name)
				}
				ui.Spacer()
				ui.DynamicOn(step.Get, func(key rulePreviewKey) {
					if key.step > 0 {
						ui.Box().Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.Radius(uikit.IconLarge/2), style.Background(uikit.P.Primary), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
							Label(locales.ActsOrdinal(ordinal(key.step))).Children(func() {
							uikit.Caption(strconv.Itoa(key.step)).Style(style.FontWeight(uikit.WeightMedium), style.TextColor(uikit.P.PrimaryForeground), style.FontFeatures("tnum"))
						})
						return
					}
					if key.testing || a.srv == nil {
						return
					}
					// The editor says the same beside it, and the room is needed.
					ui.Show(derive(func() bool { return !e.open && a.srv.RuleHits(r) > 0 }).Get, func() {
						uikit.Tip(uikit.Meta(derive(func() string { return locales.RuleHits(a.srv.RuleHits(r)) }).Get).Style(style.FontFeatures("tnum"), style.NoShrink(true)),
							derive(func() string { return locales.RulesChangedSinceLaunch(a.srv.RuleHits(r)) }).Get)
					})
				})
			})
		})
		uikit.ContextMenu(line, func(m *ui.Menu) { actionMenu(m, a.ruleActions(i)) })
	}).SelectMany(e.chosen).Header(func(row ruleListRow) bool { return row.index < 0 }).
		Label(locales.Rules()).Style(style.Grow(1), style.MinHeight(0))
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

// ruleActions are what a rule's menu does to it as saved.
func (a *app) ruleActions(i int) []action {
	saved := i >= 0 && i < len(a.rules)
	// A rule moves within its group; the groups have their own order.
	beside := func(j int) bool {
		return saved && j >= 0 && j < len(a.rules) && a.rules[j].Scenario == a.rules[i].Scenario
	}
	return []action{
		do("rules.up", locales.MoveUp(), func() { a.moveRules([]int{i}, i-1) }).when(beside(i-1), locales.AlreadyTriedFirst()).in("order"),
		do("rules.down", locales.MoveDown(), func() { a.moveRules([]int{i}, i+2) }).when(beside(i+1), locales.AlreadyTriedLast()).in("order"),
		do("rules.delete", locales.DeleteRule(), func() { a.ruleUI.deleting, a.ruleUI.deletingRule = true, i }).when(saved, locales.NotSavedYet()).in("danger"),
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

// ruleSection is one question the rule editor asks, with its fields below.
func ruleSection(label string, fields func()) {
	ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(uikit.SpaceS)).Children(func() {
		uikit.Small(label).Style(style.TextColor(style.Palette.TextMuted))
		fields()
	})
}

// addButton is a quiet action under a section's fields, in line with them.
func addButton(label string, icon *ui.SVG) ui.Element {
	return uikit.LinkButton(label, icon).Style(style.PaddingStart(0))
}

// addField shows a field the rule can do without: its menu has those that
// are not shown yet.
func (a *app) addField(label string, fields [][2]string) {
	e := &a.ruleUI
	ui.Row().Children(func() {
		uikit.PopoverMenuButton(addButton(label, plusIcon), func(m *ui.Menu) {
			for _, field := range fields {
				m.Item(field[1]).Disabled(e.shown[field[0]]).OnClick(act(func() { e.shown[field[0]] = true }))
			}
		})
	})
}

// optional draws a field once the rule has it or a person added it.
func (a *app) optional(id string, draw func()) {
	ui.Show(observeValue(func() bool { return a.ruleUI.shown[id] }).Get, draw)
}

// ruleDetail edits the chosen rule: which requests, what happens to them, and
// proof that it does.
func (a *app) ruleDetail() {
	e := &a.ruleUI
	k := ruleKindOf(e.draft.Type)
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Height(uikit.HeightPageRow), style.NoShrink(true)).Children(func() {
		uikit.Glyph(k.icon).Style(style.TextColor(style.Palette.Text))
		uikit.BodyStrong(k.title()).Style(style.Grow(1), style.SingleLine(true))
		uikit.MoreMenu(locales.RuleActions(), func(m *ui.Menu) {
			extra := [][2]string{{"name", locales.RuleName()}, {"color", locales.MarkColor()}}
			switch e.draft.Type {
			case capture.RuleMapRemote:
				extra = append([][2]string{{"path", locales.RewritePath()}}, extra...)
			case capture.RuleMapLocal:
				extra = append([][2]string{{"headers-out", locales.ResponseHeaders()}, {"delay", locales.Delay()}}, extra...)
			case capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage:
				extra = extra[:1]
			case capture.RuleRewrite:
				label := "YAML"
				if e.rewrite.raw {
					label = locales.RewriteForm()
				}
				m.Item(label).OnClick(act(a.toggleRewriteYAML))
				m.Separator()
			}
			for _, field := range extra {
				m.Item(field[1]).Disabled(e.shown[field[0]]).OnClick(act(func() { e.shown[field[0]] = true }))
			}
			m.Separator()
			actionMenu(m, a.ruleActions(e.index))
		})
		uikit.RowIconButton(locales.Close(), locales.Close(), closeIcon).OnClick(act(a.closeRule))
	})
	uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0), style.Gap(uikit.SpaceXXL)).Children(func() {
		if e.draft.Type == capture.RuleRewrite {
			a.rewriteForm()
		} else {
			a.ruleRequests()
			a.ruleEffectFields()
		}
		a.optional("color", func() {
			ruleSection(locales.MarkColor(), func() {
				uikit.Select(bindField(&e.color), append([]string{"None"}, capture.MarkColorNames...)).Label(locales.MarkColor()).Style(style.Width(style.Fill))
			})
		})
		a.optional("name", func() {
			ruleSection(locales.Name(), func() {
				uikit.Input(bindField(&e.draft.Name)).Label(locales.RuleName()).Style(style.Width(style.Fill))
			})
		})
		if capture.ScenarioRule(e.draft.Type) {
			ruleSection(locales.Scenario(), func() { a.ruleScenarioField() })
		}
		a.ruleRecent()
	})
	ui.Show(observeValue(func() bool { return e.problem != "" }).Get, func() {
		uikit.ErrorText(observeField(&e.problem).Get).Style(style.MaxLines(3), style.NoShrink(true))
	})
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Justify(style.End), style.NoShrink(true)).Children(func() {
		uikit.SecondaryButton(locales.Cancel(), closeIcon).OnClick(act(a.closeRule))
		uikit.TipKeys(uikit.PrimaryButton(locales.Save(), saveIcon).Label(locales.SaveRule()), locales.SaveRule(), saveKeys()...).OnClick(act(func() { a.saveRule() }))
	})
}

// ruleRequests is which requests the draft acts on: a URL, and the conditions
// that were added.
func (a *app) ruleRequests() {
	e := &a.ruleUI
	ruleSection(locales.RuleRequests(), func() {
		modes := []string{rules.URLContains, rules.URLWildcard, rules.URLRegex}
		mode := ui.NewSignal(max(slices.Index(modes, e.draft.MatchMode), 0))
		in := uikit.Input(bindField(&e.draft.Match))
		in.Placeholder(urlPlaceholders[mode.Peek()]).Label(locales.MatchUrl()).Style(style.Font(uikit.FontMono), style.Width(style.Fill))
		if e.index < 0 && e.draft.Match == "" {
			in.AutoFocus()
		}
		a.optional("mode", func() {
			ui.Row().Children(func() {
				uikit.Segmented(mode, locales.Contains(), locales.Wildcard(), locales.Regex()).Label(locales.UrlMatch()).
					OnChange(act(func() { e.draft.MatchMode = modes[mode.Peek()] }))
			})
			uikit.Meta(func() string { return urlHelp()[mode.Get()] })
		})
		input := func(id, label string, value *string) {
			a.optional(id, func() {
				ruleSection(label, func() {
					uikit.Input(bindField(value)).Placeholder(locales.Any()).Label(map[string]string{"method": locales.MatchMethod(), "apps": locales.MatchApps(), "operation": locales.MatchGraphqlOperation()}[id]).
						Style(style.Width(style.Fill), style.Font(uikit.FontMono))
				})
			})
		}
		input("method", locales.Method(), &e.draft.Method)
		input("apps", locales.Apps(), &e.apps)
		input("operation", locales.GraphqlOperation(), &e.draft.Operation)
		a.optional("headers", func() { a.ruleHeaderConditions() })
		a.addField(locales.RewriteIf(), [][2]string{
			{"method", locales.Method()}, {"apps", locales.Apps()}, {"headers", locales.RequestHeadersLabel()},
			{"operation", locales.GraphqlOperation()}, {"mode", locales.UrlMatch()},
		})
	})
}

// ruleEffectFields is what the draft does, in the fields its kind needs.
func (a *app) ruleEffectFields() {
	e := &a.ruleUI
	mono := style.Of(style.Font(uikit.FontMono), style.Width(style.Fill))
	switch e.draft.Type {
	case capture.RuleMapRemote:
		ruleSection(locales.RuleForwardTo(), func() {
			in := uikit.Input(bindField(&e.forward))
			in.Placeholder(locales.ForwardHint()).Label(locales.TargetBaseUrl()).Style(mono)
			in.OnSubmit(act(a.saveRule))
			a.optional("path", func() {
				ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					uikit.Input(bindField(&e.draft.PathFrom)).Placeholder("/v1/").Label(locales.RewritePathFrom()).Style(style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0))
					uikit.Meta("→")
					uikit.Input(bindField(&e.draft.PathTo)).Placeholder("/api/v1/").Label(locales.RewritePathTo()).Style(style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0))
				})
			})
			uikit.Tip(uikit.Checkbox(bindField(&e.draft.KeepHost), locales.RuleKeepHost()), locales.ForwardKeepHostTip())
		})
	case capture.RuleMapLocal:
		a.ruleFileFields(mono)
	case capture.RuleBlock:
		ruleSection(locales.Action(), func() {
			choice := bindField(&e.draft.Block)
			names := []string{locales.Refuse(), locales.DropConnection(), locales.Hide(), locales.BlockAndHide()}
			help := []string{locales.BlockHelpRefuse(), locales.BlockHelpDrop(), locales.BlockHelpHide(), locales.BlockHelpRefuseHide()}
			at := func(action string) int { return max(slices.Index(capture.BlockActions, action), 0) }
			uikit.SelectLabels(choice, capture.BlockActions, func(action string) string { return names[at(action)] }).Label(locales.BlockAction()).Style(style.Width(style.Fill))
			uikit.Meta(func() string { return help[at(choice.Get())] })
		})
	case capture.RuleScript, capture.RuleCodeMock:
		ruleSection(locales.Script(), func() {
			a.ruleTypeChoice([]capture.RuleType{capture.RuleScript, capture.RuleCodeMock}, locales.ScriptHandles(), locales.ScriptAnswers())
			a.ruleScriptField()
			help := locales.OnrequestOnresponseEditHttpOnmessage()
			if e.draft.Type == capture.RuleCodeMock {
				help = locales.OnmockReadsPmRequestAnd()
			}
			uikit.Meta(help)
		})
	case capture.RuleNetwork:
		ruleSection(locales.Conditions(), func() {
			presets := a.networkPresets()
			names := make([]string, 0, len(presets))
			for _, p := range presets {
				names = append(names, p.Name)
			}
			preset := bindField(&e.networkPreset)
			// The handler reads the signal: the field it mirrors is written
			// on the next tick, after this choice has been acted on.
			uikit.SelectLabels(preset, names, func(name string) string { return cmp.Or(name, locales.CopyPreset()) }).Label(locales.NetworkRulePreset()).
				Style(style.Width(style.Fill)).OnChange(act(func() {
				for _, p := range a.networkPresets() {
					if p.Name == preset.Peek() {
						e.network = newNetworkDraft(p)
						break
					}
				}
			}))
			for _, field := range e.network.inputs() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					uikit.Body(field.label).Style(style.Grow(1), style.SingleLine(true))
					uikit.Input(bindField(field.value)).Label(field.label).Style(style.Width(uikit.WidthNarrow))
				})
			}
			uikit.Meta(locales.FirstMatchingNetworkRuleReplaces())
		})
	default:
		ruleSection(locales.Pauses(), func() {
			a.ruleTypeChoice([]capture.RuleType{capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage}, locales.Request(), locales.Response(), "WebSocket")
			if e.draft.Type == capture.RuleBreakMessage {
				labels := []string{locales.DirectionBoth(), locales.DirectionIn(), locales.DirectionOut()}
				values := []string{"", "in", "out"}
				choice := ui.NewSignal(max(0, slices.Index(values, e.draft.Direction)))
				ui.Row().Children(func() {
					uikit.Segmented(choice, labels...).Label(locales.WebsocketBreakpointDirection()).
						OnChange(act(func() { e.draft.Direction = values[choice.Peek()] }))
				})
				uikit.Meta(locales.WhileBreakpointsIsOnEdit())
				return
			}
			uikit.Meta(locales.RulePauseNote())
		})
	}
}

// ruleTypeChoice switches the draft between types that are one kind of rule.
func (a *app) ruleTypeChoice(types []capture.RuleType, labels ...string) {
	e := &a.ruleUI
	choice := ui.NewSignal(max(0, slices.Index(types, e.draft.Type)))
	ui.Row().Children(func() {
		uikit.Segmented(choice, labels...).Label(locales.RuleType()).OnChange(act(func() { e.draft.Type = types[choice.Peek()] }))
	})
}

// ruleFileFields is the file or folder a Map Local rule answers from, and
// the text of a file.
func (a *app) ruleFileFields(mono style.Attr) {
	e := &a.ruleUI
	a.loadRuleBody()
	ruleSection(locales.ResponseFrom(), func() {
		target := observeField(&e.draft.Target)
		in := uikit.Input(target)
		in.Placeholder(locales.AFileOrAFolder()).Label(locales.ResponseFile()).Style(mono).OnChange(act(func() {
			e.draft.Target = target.Peek()
			a.loadRuleBody()
			target.Set(e.draft.Target)
		}))
		uikit.Tip(in.Element, observeField(&e.draft.Target).Get)
		ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
			uikit.SecondaryButton(locales.File2(), fileInputIcon).OnClick(act(func() { a.browseRuleFile(false) }))
			uikit.SecondaryButton(locales.Folder(), folderIcon).OnClick(act(func() { a.browseRuleFile(true) }))
		})
	})
	ui.DynamicOn(observeField(&e.bodyFile.Path).Get, func(string) {
		if e.bodyDir {
			ruleSection(locales.StripPath(), func() {
				uikit.Input(bindField(&e.draft.PathFrom)).Placeholder("/api").Label(locales.StripPathPrefix()).Style(mono)
				uikit.Meta(locales.ApiUsers42JsonReads())
				fallback := ui.NewSignal(!e.draft.NoFallback)
				uikit.Tip(uikit.Checkbox(fallback, locales.PageRoutesFallback()).OnChange(act(func() { e.draft.NoFallback = !fallback.Peek() })), locales.PageRoutesHelp())
			})
			return
		}
		ruleSection(locales.Body(), func() {
			if e.body == nil {
				uikit.Hint(observeField(&e.bodyNote).Get)
				return
			}
			body := e.body
			body.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
			body.Theme = uikit.EditorThemeFor(body.Focused())
			uikit.CodeFrame(func() {
				view := editor.View(body).Style(style.Grow(1), style.Width(style.Fill))
				view.OnFocus(func(on bool) {
					body.Theme = uikit.EditorThemeFor(on)
					body.Refresh()
				})
			}).Style(style.Height(180))
			uikit.Meta(derive(func() string { return cmp.Or(e.bodyNote, locales.SaveRuleWritesItTo()) }).Get)
		})
	})
	ruleSection(locales.PlaceStatus(), func() {
		uikit.NumberField(bindField(&e.status), bindField(&e.statusValue), 200, 599, 1, "", locales.ResponseStatus(), "", nil)
	})
	a.optional("headers-out", func() {
		ruleSection(locales.ResponseHeaders(), func() {
			uikit.TextArea(bindField(&e.headers), locales.ResponseHeaders()).Placeholder("Content-Type: application/json").
				Style(mono, style.Height(76), style.Radius(uikit.RadiusControl))
			uikit.Meta(locales.ConnectionHeadersAreRemovedThe())
		})
	})
	a.optional("delay", func() {
		ruleSection(locales.DelayMs(), func() {
			uikit.Input(bindField(&e.delay)).Placeholder("0").Label(locales.DelayMs()).Style(mono)
		})
	})
}

// ruleScenarioField chooses the group the draft is in, or names a new one.
func (a *app) ruleScenarioField() {
	e := &a.ruleUI
	current := func() string {
		if e.shown["scenario"] {
			return strings.TrimSuffix(locales.ScenarioNew(), "…")
		}
		return cmp.Or(e.draft.Scenario, locales.RuleAlways())
	}
	uikit.MenuSelect(derive(current).Get, func(m *ui.Menu) {
		choose := func(name string) func() {
			return act(func() { e.draft.Scenario, e.shown["scenario"] = name, false })
		}
		naming := e.shown["scenario"]
		m.Item(locales.RuleAlways()).Radio(!naming && e.draft.Scenario == "").OnClick(choose(""))
		for _, name := range a.scenarioNames() {
			m.Item(name).Radio(!naming && e.draft.Scenario == name).OnClick(choose(name))
		}
		m.Separator()
		m.Item(locales.ScenarioNew()).OnClick(act(func() { e.draft.Scenario, e.shown["scenario"] = "", true }))
	}).Label(locales.RuleScenario()).Style(style.Width(style.Fill))
	a.optional("scenario", func() {
		in := uikit.Input(bindField(&e.draft.Scenario))
		in.Placeholder(locales.ScenarioSaveHint()).Label(locales.ScenarioName()).Style(style.Width(style.Fill))
		in.AutoFocus()
	})
}

// recentHits is how many of the requests a rule acted on its editor lists.
const recentHits = 3

// ruleRecent shows that the saved rule acts: how often, and on what.
func (a *app) ruleRecent() {
	e := &a.ruleUI
	if a.srv == nil || e.index < 0 || e.index >= len(a.rules) {
		return
	}
	i := e.index
	r := a.rules[i]
	ui.DynamicOn(derive(func() int { return a.srv.RuleHits(r) }).Get, func(hits int) {
		if hits == 0 {
			return
		}
		ruleSection(locales.RuleRecent(hits), func() {
			for _, f := range a.recentFlows(i) {
				ui.Row().Style(style.Height(uikit.HeightRow), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					uikit.MethodLabel(f.method)
					uikit.Tip(uikit.DataBody(f.path).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)), f.url)
					uikit.DataMeta(strconv.Itoa(f.status)).Style(style.NoShrink(true))
				})
			}
		})
	})
}

// recentFlows are the newest captures whose recorded actions name rule i.
// Recordings do not say which rewrite changed them, so those list none.
func (a *app) recentFlows(i int) []flow {
	var out []flow
	for _, f := range slices.Backward(a.flows[max(0, len(a.flows)-500):]) {
		if slices.ContainsFunc(f.actions, func(text string) bool { return a.linkedRule(text) == i }) {
			if out = append(out, f); len(out) == recentHits {
				break
			}
		}
	}
	return out
}

var urlPlaceholders = []string{"api.example.com/v1/", "*.example.com/v1/users/*", `^https://api\.example\.com/v1/users/\d+$`}

func urlHelp() []string {
	return []string{locales.UrlLiteralHelp(), locales.UrlWildcardHelp(), locales.UrlRegexHelp()}
}

// ruleSummary is what a rule matches, in one line.
func ruleSummary(r capture.Rule) string {
	if r.Type == capture.RuleRewrite {
		doc, _ := capture.ReadRewrite(r.Target)
		scope, rest := splitScope(doc.When)
		return strings.TrimPrefix(strings.Join(append([]string{scope}, rest...), " · "), " · ")
	}
	match := r.Match
	if r.MatchMode == rules.URLRegex {
		match = mockURL(match)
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

// ruleName is what a rule is called where its row is not in sight: its own
// name, or what it matches and does.
func (a *app) ruleName(r capture.Rule) string {
	return cmp.Or(r.Name, ruleSummary(r)+" · "+a.ruleEffect(r))
}

// mockURL is the address a capture.MockPattern was made for, with * for its
// open parts, or another regular expression between slashes.
func mockURL(pattern string) string {
	address, opened := strings.CutPrefix(pattern, "^")
	address, closed := strings.CutSuffix(address, `(\?.*)?$`)
	if !closed {
		address, closed = strings.CutSuffix(address, "$")
	}
	if !opened || !closed {
		return "/" + pattern + "/"
	}
	address = strings.TrimPrefix(address, "https?://")
	address = strings.NewReplacer("[^/?#]+", `\*`, "[^?#]*", `\*`).Replace(address)
	var plain strings.Builder
	for i := 0; i < len(address); i++ {
		c := address[i]
		if c == '\\' && i+1 < len(address) {
			i++
			c = address[i]
		} else if strings.IndexByte(`\.+*?()|[]{}^$`, c) >= 0 {
			return "/" + pattern + "/"
		}
		plain.WriteByte(c)
	}
	return plain.String()
}

// ruleIcon tells rules of one kind apart where their effects differ.
func ruleIcon(r capture.Rule) *ui.SVG {
	if r.Type == capture.RuleBlock && (r.Block == capture.BlockHide || r.Block == capture.BlockRefuseHide) {
		return hideIcon
	}
	if r.Type == capture.RuleRewrite {
		doc, _ := capture.ReadRewrite(r.Target)
		if len(doc.Then) > 0 && !slices.ContainsFunc(doc.Then, func(s capture.RewriteAction) bool { return s.Delay == "" }) {
			return ruleKindOf(capture.RuleNetwork).icon
		}
	}
	return ruleKindOf(r.Type).icon
}

// ruleEffect is what a rule does, in a few words.
func (a *app) ruleEffect(r capture.Rule) string {
	switch r.Type {
	case capture.RuleMapRemote:
		return locales.EffectForward(shortTarget(r.Target) + r.PathTo)
	case capture.RuleMapLocal:
		if a.rulesPath != "" && filepath.Dir(r.Target) == a.mocksDir() {
			return locales.EffectSaved(strconv.Itoa(cmp.Or(r.Status, 200)))
		}
		return locales.EffectFile(shortenHome(r.Target))
	case capture.RuleBlock:
		switch r.Block {
		case capture.BlockDrop:
			return locales.DropConnection()
		case capture.BlockHide:
			return locales.EffectHide()
		case capture.BlockRefuseHide:
			return locales.BlockAndHide()
		}
		return locales.RuleRefuse()
	case capture.RuleScript:
		return locales.EffectRun(strings.TrimSuffix(r.Target, ".js"))
	case capture.RuleCodeMock:
		return locales.EffectAnswer(strings.TrimSuffix(r.Target, ".js"))
	case capture.RuleBreak:
		return locales.EffectPauseRequest()
	case capture.RuleBreakResponse:
		return locales.EffectPauseResponse()
	case capture.RuleBreakMessage:
		return locales.EffectPauseMessage()
	case capture.RuleNetwork:
		return networkEffect(r.Network)
	case capture.RuleRewrite:
		return a.rewriteEffect(r)
	}
	return ""
}

// networkEffect names the conditions that are set.
func networkEffect(n *capture.Throttle) string {
	var parts []string
	if n != nil {
		if n.Latency > 0 {
			parts = append(parts, locales.EffectDelay(n.Latency.String()))
		}
		if n.DownPerSec > 0 {
			parts = append(parts, "↓ "+uikit.ByteSize(n.DownPerSec)+"/s")
		}
		if n.UpPerSec > 0 {
			parts = append(parts, "↑ "+uikit.ByteSize(n.UpPerSec)+"/s")
		}
		if n.FailurePercent > 0 {
			parts = append(parts, locales.EffectFail(n.FailurePercent))
		}
	}
	return cmp.Or(strings.Join(parts, " · "), locales.Off())
}

// ruleScriptField chooses the script a Script rule runs.
func (a *app) ruleScriptField() {
	e := &a.ruleUI
	ui.DynamicOn(observeField(&e.draft.Target).Get, func(target string) {
		ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			current := strings.TrimSuffix(target, ".js")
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
					if e.draft.Type == capture.RuleCodeMock {
						text = newMockScriptText
					}
					if name, ok := a.newScript(&a.scripts, cmp.Or(strings.TrimSpace(e.draft.Name), "Untitled"), text); ok {
						e.draft.Target = scriptFile(name)
					}
				}))
			}).Label(locales.RuleScript()).Style(style.Grow(1), style.MinWidth(0))
			if current != "" && slices.Contains(a.scripts.names, current) {
				uikit.Tip(uikit.SecondaryButton(locales.EditScript(), editIcon), locales.DefinesHooks(scriptHooks(&a.scripts, current))).OnClick(act(func() { a.openScript(current) }))
			}
		})
	})
}

// ruleHeaderConditions edits the request headers the draft needs.
func (a *app) ruleHeaderConditions() {
	e := &a.ruleUI
	ui.DynamicOn(observeValue(func() int { return len(e.draft.When) }).Get, func(int) {
		ui.Column().Style(style.Gap(uikit.SpaceM), style.Width(style.Fill)).Children(func() {
			for i := range e.draft.When {
				h := &e.draft.When[i]
				ui.Row().Key(fmt.Sprint("when", i)).Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					uikit.Input(bindField(&h.Name)).Placeholder(locales.Name()).Label(locales.HeaderName(i+1)).Style(style.Font(uikit.FontMono), style.Width(0), style.Grow(1), style.MinWidth(0))
					op := bindField(&h.Op)
					uikit.SelectLabels(op, rules.HeaderOps, optionLabel).Label(locales.HeaderComparison(i + 1)).Style(style.Width(100))
					ui.Show(observeValue(func() bool { return h.Op != rules.HeaderPresent }).Get, func() {
						uikit.Input(bindField(&h.Value)).Placeholder(locales.Value()).Label(locales.HeaderValue(i+1)).Style(style.Font(uikit.FontMono), style.Width(0), style.Grow(1), style.MinWidth(0))
					}, func() {
						ui.Spacer()
					})
					uikit.RowIconButton(locales.RemoveHeader(i+1), locales.RemoveCondition(), closeIcon).OnClick(act(func() {
						e.draft.When = slices.Delete(e.draft.When, i, i+1)
					}))
				})
			}
			ui.Row().Children(func() {
				addButton(locales.AddHeaderCondition(), plusIcon).OnClick(act(func() {
					e.draft.When = append(e.draft.When, rules.HeaderCondition{Op: rules.HeaderEquals})
				}))
			})
		})
	})
}
