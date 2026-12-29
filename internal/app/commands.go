package app

import (
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Request commands share the same preconditions in the toolbar, menus and
// keyboard dispatcher. A target tab need not own the window's current focus.
type requestCommandState struct {
	d                                            *requestDocument
	editing, tab, waiting, canCancel, canCompare bool
	protocol, collection, savedKey, url          string
}

func (a *app) requestCommands(d *requestDocument) requestCommandState {
	s := requestCommandState{d: d}
	if d != nil {
		s.tab = a.page == pageRequest
		s.editing = s.tab || a.page == pageLive
		s.waiting = d.composeWaiting
		s.canCancel = s.waiting && d.sendCancel != nil && !d.sendCancelling
		s.canCompare = !s.waiting && d.source != nil && d.response != nil
		s.protocol, s.collection, s.savedKey = d.protocol, d.composeCollection, d.savedKey
		s.url = d.composeURL
	}
	return s
}

// commandContext is one build's view of the app: the current document and
// flow, focus targets bound to the current ui.Context, and the flags a
// command's precondition reads. VS Code uses context keys for this; here the
// snapshot is an ordinary value, made once per pass and shared by every
// command built in that pass. It holds no build-time UI value: only closures
// used within the pass.
type commandContext struct {
	requestCommandState
	needsHost  bool
	a          *app
	f          flow
	current    bool
	capturing  bool
	proxyReady bool
	// compareTarget is the exchange a global compare command acts on: the
	// captured row in focus. Row menus pass their own target directly.
	compareTarget compareTarget
	// Derived labels and targets are read from the snapshot, not recomputed
	// by each menu, button and shortcut subscription in the same frame.
	// variableTarget is the {{name}} under the caret, if any. Rename needs a
	// definition to resolve; references can list an undefined name too.
	variableTarget *variableTarget

	searchLabel string
	search      func()
	// copyJSONPath owns the frame's clipboard service: the palette steals
	// focus but keeps this action available.
	copyJSONPath func()
	// find is the focused find bar: the body's or the Search view's. Both
	// expose the same three options, so Alt+C/W/R has one owner.
	find           findTarget
	focusSearch    func()
	focusTraffic   func()
	focusInspector func()
	focusOutline   func()
	focusURL       func()
	focusLabel     string
	primaryLabel   string
	recordingLabel string
	breakLabel     string
	collectionRoot string
}

func commandSnapshot(a *app, state requestCommandState) *commandContext {
	// The window's context, not ui.Current: a test asks for the actions
	// between frames, and every use below allows a window not made yet.
	c := a.uiContext.Load()
	w := &a.workbench
	f, current := a.current()
	d := state.d
	capturing := a.page.capture()
	proxyReady := a.srv != nil && a.srv.Running()
	x := &commandContext{
		a: a, f: f, current: current, capturing: capturing, proxyReady: proxyReady,
		requestCommandState: state,
		needsHost:           state.protocol == "" && requestURLNeedsHost(state.url),
		focusSearch:         func() { a.focusSearch() },
		focusTraffic:        func() { a.focusTraffic() },
		focusInspector:      func() { a.workbench.inspector.Focus() },
		focusOutline: func() {
			if p := a.outline.active; p != nil {
				p.input.Focus()
			}
		},
		focusURL:       func() { d.urlInput.Focus() },
		searchLabel:    locales.SearchHostOrPath(),
		focusLabel:     locales.FocusInspector(),
		primaryLabel:   locales.FocusRequestList(),
		recordingLabel: locales.PauseCapture(),
		breakLabel:     a.breakActionLabel(),
	}
	if current {
		x.compareTarget = flowTarget(f)
	}
	if w.focused {
		x.focusLabel = locales.BackToList()
	}
	if a.recordingPaused {
		x.recordingLabel = locales.ResumeCapture()
	}
	if x.tab {
		x.primaryLabel = locales.FocusRequestURL()
	}
	x.search = func() { a.search.Focus() }
	if path := a.activeJSONPath.path; path != "" && c != nil {
		x.copyJSONPath = func() { a.copyJSONPath(path) }
	}
	for side := range 2 {
		if c != nil && capturing && a.bodyText[side] != nil && a.bodyReader[side].FocusWithin() {
			x.searchLabel = locales.FindInBodyLabel()
			x.search = func() { a.bodyText[side].Run(editor.Find) }
		}
		if c != nil {
			state := &a.bodyFind[side]
			if state.find != nil && state.handle.FocusWithin() {
				x.find = state
			}
		}
	}
	if x.find == nil && c != nil && a.sidebarMode == sidebarSearch &&
		(a.searchAll.handle != nil && a.searchAll.handle.FocusWithin() ||
			a.searchAll.replace.handle.FocusWithin()) {
		// The Search view's find bar owns the same three options once they
		// are signals, as the body's are: until then its own toggles work
		// and the shared Alt+C/W/R keys have no target here.
		if target, ok := any(&a.searchAll).(findTarget); ok {
			x.find = target
		}
	}
	if d != nil {
		x.collectionRoot = collectionRoot(d.composeCollection)
	}
	x.bindVariableTarget()
	return x
}

func (x *commandContext) bindVariableTarget() {
	if caret := x.a.problems.variableCaret; caret != nil && caret.doc != nil && caret.doc != x.d {
		return
	}
	if target, ok := x.a.variableTargetFromCaret(); ok {
		x.variableTarget = &target
	}
}

// command is a command definition. The registry is built once; a command's
// preconditions and title read the context snapshot supplied at build time,
// never a cached element or a captured widget. source contributes the actions
// of a group whose members are already built by a target-specific builder.
type command struct {
	id, group string
	// label is read as the command is shown: the registry outlives a change
	// of language, so a stored name would keep the old one.
	label        func() string
	reason       func(*commandContext) string
	title        func(*commandContext) string
	enabled      func(*commandContext) bool
	checked      func(*commandContext) check
	key, altKey  shortcut
	textOwned    bool
	run          func(*commandContext)
	source       func(*commandContext) []action
	sourceKeys   map[string]shortcut
	nativeSource bool
}

type commandRegistry struct {
	entries []*command
	byID    map[string]*command
	byKey   map[shortcut][]*command
}

// globalCommands is VS Code's CommandsRegistry, KeybindingsRegistry and
// MenuRegistry for the app's global commands in one table: an id is defined
// once here, and every menu, button and shortcut asks for that id. It is
// built on first use: the commands themselves reference views that read it.
var (
	commandsOnce  sync.Once
	commandsTable *commandRegistry
)

func globalCommands() *commandRegistry {
	commandsOnce.Do(func() { commandsTable = registerGlobalCommands() })
	return commandsTable
}

func newCommandRegistry() *commandRegistry {
	return &commandRegistry{byID: make(map[string]*command)}
}

func (r *commandRegistry) add(id string, label func() string, run func(*commandContext)) *command {
	if r.byID[id] != nil {
		panic("app: command registered twice: " + id)
	}
	c := &command{id: id, label: label, run: run}
	r.byID[id] = c
	r.entries = append(r.entries, c)
	return c
}

// source contributes a group whose ids belong to one target-specific
// builder, such as the open protocol's commands. They are still global
// commands: ids are checked for duplicates when the list is built.
func (r *commandRegistry) source(name string, build func(*commandContext) []action) *command {
	c := r.add("@"+name, nil, nil)
	c.source = build
	return c
}

// Index definitions only after the fluent registrations have assigned both
// keys. Never retain the window, selection or a resolved handler here.
func (r *commandRegistry) indexKeys() {
	r.byKey = make(map[shortcut][]*command)
	for _, def := range r.entries {
		add := func(key shortcut) {
			if key.key == 0 {
				return
			}
			defs := r.byKey[key]
			if len(defs) == 0 || defs[len(defs)-1] != def {
				r.byKey[key] = append(defs, def)
			}
		}
		add(def.key)
		add(def.altKey)
		for _, key := range def.sourceKeys {
			add(key)
		}
	}
}

// openSidebarRegion opens a sidebar region, whether the app keeps it as a
// flag or, as the ported app does, as a signal the sidebar follows.
func openSidebarRegion(region any, open bool) {
	switch v := region.(type) {
	case *bool:
		*v = open
	case *ui.Signal[bool]:
		v.Set(open)
	}
}

func (c *command) in(group string) *command { c.group = group; return c }

func (c *command) keys(mods ui.Modifiers, key ui.Key) *command {
	c.key = shortcut{mods, key}
	return c
}

// alt adds a second key to one command, so the palette still shows one row
// for keys such as Cmd/Ctrl+Shift+Z and Ctrl+Y on Windows.
func (c *command) alt(mods ui.Modifiers, key ui.Key) *command {
	c.altKey = shortcut{mods, key}
	return c
}

// ownedByText marks a key the focused field or editor owns while it takes
// text: undo/redo history, or a key the editor runs or types. The window
// withholds the shortcut then, and the menu bar its accelerator, while menus
// and the palette keep the command.
func (c *command) ownedByText() *command {
	c.textOwned = true
	return c
}

func (c *command) when(ok func(*commandContext) bool, reason func() string) *command {
	c.enabled = ok
	if reason != nil {
		c.reason = func(*commandContext) string { return reason() }
	}
	return c
}

func (c *command) whenSend(download bool) *command {
	c.enabled = func(x *commandContext) bool {
		return x.editing && !x.waiting && !x.needsHost && (!download || x.protocol == "")
	}
	c.reason = func(x *commandContext) string {
		if x.editing && x.needsHost && !x.waiting {
			return locales.SendNeedsHost()
		}
		return ""
	}
	return c
}

func (c *command) named(title func(*commandContext) string) *command {
	c.title = title
	return c
}

func (c *command) mark(mark func(*commandContext) check) *command {
	c.checked = mark
	return c
}

// keybindingOf is what the native menu bar needs: an accelerator belongs to
// an id, not to whichever action list the menu happens to be showing.
func keybindingOf(id string) shortcut {
	if c := globalCommands().byID[id]; c != nil {
		return c.key
	}
	return flowShortcuts[id]
}

// A source can supply several targets for the same binding. Keep their
// original order and closures, just as the full palette does.
func (a *app) shortcutActions(key shortcut) []action {
	defs := globalCommands().byKey[key]
	if len(defs) == 0 {
		return nil
	}
	return ui.Untrack(func() []action {
		x := commandSnapshot(a, a.requestCommands(a.requestDocument))
		out := make([]action, 0, len(defs))
		for _, def := range defs {
			if def.source == nil {
				out = append(out, def.resolve(x))
				continue
			}
			for _, item := range def.source(x) {
				if item.shortcut == key || item.altShortcut == key {
					out = append(out, item)
				}
			}
		}
		return out
	})
}

func (a *app) matchingActions(include func(*command) bool) []action {
	return ui.Untrack(func() []action {
		x := commandSnapshot(a, a.requestCommands(a.requestDocument))
		entries := globalCommands().entries
		var actions []action
		if include == nil {
			actions = make([]action, 0, len(entries))
		}
		for _, def := range entries {
			if include != nil && !include(def) {
				continue
			}
			if def.source != nil {
				// A grouped builder may repeat an id for different targets,
				// such as one per host profile. The ids themselves are each
				// defined in exactly one place.
				actions = append(actions, def.source(x)...)
				continue
			}
			actions = append(actions, def.resolve(x))
		}
		return actions
	})
}

func (def *command) resolve(x *commandContext) action {
	ok := true
	if def.enabled != nil {
		ok = def.enabled(x)
	}
	label := ""
	switch {
	case def.title != nil:
		label = def.title(x)
	case def.label != nil:
		label = def.label()
	}
	x0 := action{id: def.id, label: label, group: def.group, shortcut: def.key, altShortcut: def.altKey,
		textOwned: def.textOwned, enabled: ok, run: func() {
			// A quick-switch pick is provisional until the reader does
			// something else; every other command settles it first.
			if def.id != "request.switch-mru-next" && def.id != "request.switch-mru-previous" {
				x.a.commitMRUPick()
			}
			def.run(x)
		}}
	// Like action.when, the reason is only carried by a disabled
	// command; an enabled one has nothing to explain.
	if !ok && def.reason != nil {
		x0.reason = def.reason(x)
	}
	if def.checked != nil {
		x0.check = def.checked(x)
	}
	return x0
}

// Focus and selection can change between workspace publications. Keep a
// snapshot only for the duration of a single menu build or dispatch.
func (a *app) actions() []action {
	return a.matchingActions(nil)
}

func (a *app) globalAction(id string) action {
	return ui.Untrack(func() action {
		return commandSnapshot(a, a.requestCommands(a.requestDocument)).lookup(id)
	})
}

func (x *commandContext) lookup(id string) action {
	if def := globalCommands().byID[id]; def != nil && def.source == nil {
		return def.resolve(x)
	}
	for _, def := range globalCommands().entries {
		if def.source != nil {
			if found := pick(def.source(x), id); found.id != "" {
				return found
			}
		}
	}
	return action{}
}

// Request surfaces ask for named definitions only. Grouped sources, capture
// selection and other windows' focus targets are not inputs to these actions.
func (x *commandContext) action(id string) action {
	return globalCommands().byID[id].resolve(x)
}

// buttonIcon covers both named commands and the protocol sources. Menus opt
// into a column of icons separately with withIcon, one whole menu at a time.
func (x action) buttonIcon() *ui.SVG {
	switch x.id {
	case "request.save":
		return saveIcon
	case "view.focus-inspector":
		if x.label == locales.BackToList() {
			return backIcon
		}
		return lucide.Maximize2()
	case "request.mcp-refresh":
		return refreshIcon
	case "request.mcp-fill-args":
		return formatIcon
	case "request.mcp-call":
		return toolsIcon
	case "request.mcp-read":
		return lucide.BookOpen()
	case "request.mcp-prompt":
		return noteIcon
	case "request.mcp-cancel", "request.grpc-cancel-discovery":
		return closeIcon
	case "request.grpc-import":
		return importIcon
	case "request.grpc-reflect":
		return searchIcon
	case "request.grpc-finish":
		return checkIcon
	case "request.grpc-send-message", "request.mqtt-publish", "request.socketio-emit", "request.socketio-emit-saved":
		return sendIcon
	case "request.socketio-ack":
		return lucide.Reply()
	case "request.mqtt-subscribe":
		return lucide.BellPlus()
	case "request.mqtt-unsubscribe":
		return lucide.BellOff()
	}
	return x.icon
}

func registerGlobalCommands() *commandRegistry {
	r := newCommandRegistry()
	// The inspected capture's row actions precede the app-wide ones.
	flows := r.source("selected flows", func(x *commandContext) []action {
		return x.a.requestActions(x.f, x.capturing && x.current)
	})
	flows.sourceKeys = flowShortcuts
	flows.nativeSource = true

	r.add("app.palette", locales.Commands, func(x *commandContext) { x.a.workbench.openPalette() }).
		keys(ui.Cmd, ui.KeyK)
	r.add("app.shortcuts", locales.KeyboardShortcuts, func(x *commandContext) { x.a.shortcutsOpen = true }).in("help").
		keys(ui.Cmd, ui.KeySlash).ownedByText()
	r.add("json.copy-path", locales.JsonBreadcrumbCopyPath, func(x *commandContext) { x.copyJSONPath() }).
		when(func(x *commandContext) bool { return x.copyJSONPath != nil }, locales.JsonBreadcrumbNoPath)
	r.add("workbench.trust.manage", locales.ManageWorkspaceTrust, func(x *commandContext) { x.a.openWorkspaceTrust() }).
		in("workbench")
	r.add("cookies.manage", locales.ManageCookies, func(x *commandContext) { x.a.openCookies() }).
		keys(ui.Cmd|ui.Shift|ui.Alt, ui.KeyC).in("stores")
	r.add("notifications.show", locales.ShowNotifications, func(x *commandContext) { x.a.openNotifications() })
	r.add("notifications.clear", locales.ClearNotifications, func(x *commandContext) { x.a.clearNotifications() })
	r.add("history.clear-input", locales.ClearInputHistory, func(x *commandContext) {
		x.a.clearInputHistory()
		x.a.done(locales.InputHistoryCleared())
	}).when(func(x *commandContext) bool {
		return len(x.a.urlHistory.entries) > 0 || len(x.a.filterHistory.entries) > 0
	}, locales.NoInputHistoryToClear).in("history")
	r.add("problems.focus", locales.FocusProblems, func(x *commandContext) { x.a.focusProblems() }).
		keys(ui.Cmd|ui.Shift, ui.KeyM)
	r.add("problems.next", locales.NextProblem, func(x *commandContext) { x.a.navigateProblems(1) }).
		when(func(x *commandContext) bool { return len(x.a.visibleProblems()) > 0 }, locales.NoProblems).
		keys(0, ui.KeyF8)
	r.add("problems.previous", locales.PreviousProblem, func(x *commandContext) { x.a.navigateProblems(-1) }).
		when(func(x *commandContext) bool { return len(x.a.visibleProblems()) > 0 }, locales.NoProblems).
		keys(ui.Shift, ui.KeyF8)
	// The outline belongs to the body shown now. Its commands stay in the
	// palette and menus with the other view commands; only focus has a key.
	r.add("outline.toggle", locales.ToggleOutline, func(x *commandContext) {
		x.a.outline.open = !x.a.outline.open
		if x.a.outline.open {
			// A deliberate open in a narrow pane expands it for this visit.
			if p := x.a.outline.active; p != nil && p.collapsed {
				p.expandedNarrow, p.collapsed = true, false
			}
			x.focusOutline()
		}
	}).when(func(x *commandContext) bool { return x.capturing || x.editing }, locales.OpenABodyFirst).
		mark(func(x *commandContext) check { return checkbox(x.a.outline.open) }).in("view")
	r.add("outline.focus", locales.FocusOutline, func(x *commandContext) {
		if !x.a.outline.open {
			x.a.outline.open = true
		}
		if p := x.a.outline.active; p != nil && p.collapsed {
			p.expandedNarrow, p.collapsed = true, false
		}
		x.focusOutline()
	}).when(func(x *commandContext) bool { return x.a.outline.active != nil }, locales.OpenABodyFirst).
		in("view").keys(ui.Cmd|ui.Shift, ui.KeyO)
	// The editor's own fields bind Cmd/Ctrl+. within their focus scope,
	// so this key has no global owner to conflict with Start/Stop capture.
	r.add("problems.quickFix", locales.QuickFix, func(x *commandContext) {
		if target := x.a.problems.caret; target != nil {
			x.a.openQuickFixMenu(*target)
		}
	}).when(func(x *commandContext) bool {
		return x.a.problems.caret != nil && len(x.a.problems.caretFixes) > 0
	}, locales.NoQuickFixesAvailable)
	// Rename and References are the editor commands, not local field menu
	// items: F2 and Shift+F12 have one owner, decided by the caret's scope.
	r.add("editor.action.rename", locales.RenameVariable, func(x *commandContext) {
		if x.variableTarget != nil {
			x.a.openVariableRename(*x.variableTarget)
		}
	}).when(func(x *commandContext) bool {
		return x.variableTarget != nil && x.variableTarget.Defined
	}, locales.PlaceCaretInVariable).keys(0, ui.KeyF2)
	r.add("editor.action.goToReferences", locales.FindAllReferences, func(x *commandContext) {
		if x.variableTarget != nil {
			x.a.openVariableReferences(*x.variableTarget)
		}
	}).when(func(x *commandContext) bool {
		return x.variableTarget != nil
	}, locales.PlaceCaretInVariable).keys(ui.Shift, ui.KeyF12)
	r.add("view.search", nil, func(x *commandContext) { x.search() }).
		named(func(x *commandContext) string { return x.searchLabel }).
		when(func(x *commandContext) bool { return x.capturing }, nil).keys(ui.Cmd, ui.KeyF)
	r.add("search.focus", locales.SearchEverywhere, func(x *commandContext) { x.focusSearch() }).
		keys(ui.Cmd|ui.Shift, ui.KeyF)
	r.add("view.console", locales.Console, func(x *commandContext) { x.a.toggleConsole() }).
		keys(ui.Cmd|ui.Shift, ui.KeyJ)
	r.add("search.next-match", locales.NextSearchMatch, func(x *commandContext) { x.a.searchAll.step(1) }).
		keys(0, ui.KeyF4)
	r.add("search.previous-match", locales.PreviousSearchMatch, func(x *commandContext) { x.a.searchAll.step(-1) }).
		keys(ui.Shift, ui.KeyF4)
	// Replace uses the same registry as every other command, so the palette
	// shows it beside Next/Previous match and the key has one owner.
	r.add("search.action.toggleReplace", locales.ToggleReplace, func(x *commandContext) {
		s := &x.a.searchAll.replace
		s.open = !s.open
		x.a.invalidate()
	}).keys(ui.Cmd|ui.Shift, ui.KeyU)
	r.add("search.action.replaceAll", locales.ReplaceAll, func(x *commandContext) {
		x.a.openSearchReplace()
	}).when(func(x *commandContext) bool {
		return x.a.replaceableSearchCount() > 0
	}, locales.NoSearchMatchesToReplace)
	r.add("search.action.replace", locales.Replace, func(x *commandContext) {
		x.a.replaceOneSearchMatch(x.a.searchAll.current)
	}).when(func(x *commandContext) bool {
		s := x.a.searchAll
		return s.current >= 0 && s.current < len(s.results) && s.results[s.current].replaceable()
	}, locales.NoSearchMatchesToReplace)
	// The find bar's options take Alt+C/W/R only while that bar has the
	// focus; the commands own the keys so menus and the palette see one
	// owner, and the precondition keeps them off everywhere else.
	r.add("find.match-case", nil, func(x *commandContext) { toggleFindCase(x.find) }).
		named(func(*commandContext) string { return locales.FindMatchCase() }).
		when(func(x *commandContext) bool { return x.find != nil }, nil).keys(ui.Alt, ui.KeyC)
	r.add("find.match-whole-word", nil, func(x *commandContext) { toggleFindWord(x.find) }).
		named(func(*commandContext) string { return locales.FindMatchWholeWord() }).
		when(func(x *commandContext) bool { return x.find != nil }, nil).keys(ui.Alt, ui.KeyW)
	r.add("find.use-regexp", nil, func(x *commandContext) { toggleFindRegexp(x.find) }).
		named(func(*commandContext) string { return locales.FindUseRegexp() }).
		when(func(x *commandContext) bool { return x.find != nil }, nil).keys(ui.Alt, ui.KeyR)
	r.add("view.primary", nil, func(x *commandContext) {
		if x.tab {
			x.focusURL()
			if field := x.d.urlField; field != nil {
				field.SetTextSelection(0, math.MaxInt)
			}
		} else {
			x.focusTraffic()
		}
	}).named(func(x *commandContext) string { return x.primaryLabel }).
		when(func(x *commandContext) bool {
			return x.capturing && len(x.a.visible) > 0 || x.editing
		}, nil).keys(ui.Cmd, ui.KeyL)
	// Send looks and acts like the screen's one action whether or not the
	// capture is listening: a stopped proxy is a reason to start it, not a
	// reason to take the button away. sendComposed says why a click did not
	// send and offers to start the capture. A missing HTTP host blocks all
	// entry points, including a shortcut pressed before leaving the URL field.
	r.add("request.send", locales.SendRequest, func(x *commandContext) {
		if x.d == x.a.requestDocument && x.d.protocol == x.protocol {
			x.a.sendComposed()
		}
	}).whenSend(false).keys(ui.Cmd, ui.KeyEnter)
	r.add("request.send-download", locales.SendAndDownload, func(x *commandContext) {
		if x.d == x.a.requestDocument && x.d.protocol == "" {
			x.a.sendComposedDownload()
		}
	}).whenSend(true).keys(ui.Cmd|ui.Alt|ui.Shift, ui.KeyEnter)
	r.add("request.cancel-send", locales.CancelSend, func(x *commandContext) { x.d.cancelSend() }).
		when(func(x *commandContext) bool {
			return x.editing && x.canCancel
		}, nil)
	r.add("request.duplicate", locales.DuplicateAsNewRequest, func(x *commandContext) {
		x.a.duplicateDocument(x.d)
	}).when(func(x *commandContext) bool {
		return x.editing && !x.waiting
	}, locales.OpenARequestDraftFirst).keys(ui.Cmd, ui.KeyD)
	r.add("request.save", locales.SaveRequest, func(x *commandContext) {
		x.a.saveRequestSoon(x.d)
	}).when(func(x *commandContext) bool { return x.editing }, locales.OpenARequestDraftFirst).keys(ui.Cmd, ui.KeyS)
	r.add("request.compare-source", locales.CompareWithSource, func(x *commandContext) {
		x.d.comparing = true
		if !x.tab {
			// The comparison replaces the editor that had the focus; keep
			// it in the inspector, where Escape returns to the list.
			x.focusInspector()
		}
	}).when(func(x *commandContext) bool {
		return x.editing && x.canCompare
	}, locales.SendDraftBeforeCompare).keys(ui.Cmd|ui.Shift, ui.KeyD)
	// The two-step compare follows VS Code's compareActions: one side is
	// held, then a second target opens the diff. The two-row form skips the
	// held side when both rows were chosen together.
	r.add("compare.select", locales.SelectForCompare, func(x *commandContext) {
		x.a.selectForCompare(x.compareTarget)
	}).when(func(x *commandContext) bool {
		return x.capturing && x.current && x.compareTarget.valid()
	}, locales.SelectCapturedRequestsFirst)
	r.add("compare.with-selected", locales.CompareWithSelected, func(x *commandContext) {
		x.a.compareWithSelected(x.compareTarget)
	}).when(func(x *commandContext) bool {
		return x.capturing && x.current && x.compareTarget.valid() &&
			x.a.compare.selected.valid() && !x.a.compare.selected.same(x.compareTarget)
	}, locales.SelectFirstExchangeForCompare)
	r.add("compare.two", locales.Compare, func(x *commandContext) {
		selected := x.a.selectedFlows()
		if len(selected) == 2 {
			x.a.compareTwo(flowTarget(selected[0]), flowTarget(selected[1]))
		}
	}).when(func(x *commandContext) bool {
		return x.capturing && x.a.chosen.Len() == 2 && len(x.a.selectedFlows()) == 2
	}, locales.CompareNeedTwoRows)
	r.add("compare.clear-selection", locales.ClearCompareSelection, func(x *commandContext) {
		x.a.compare.selected = compareTarget{}
	}).when(func(x *commandContext) bool { return x.a.compare.selected.valid() }, nil)
	// The Diff workspace's row menu and its Open in Diff button, from the
	// palette. Open Diff always has the one tab to show, even when the pool
	// is still empty.
	r.add("diff.open", locales.OpenDiff, func(x *commandContext) {
		x.a.openDiffTabPool()
	}).keys(ui.Cmd|ui.Shift, ui.KeyY)
	r.add("compare.in-diff", locales.CompareInDiff, func(x *commandContext) {
		chosen := x.a.selectedFlows()
		if len(chosen) == 2 {
			x.a.openDiffTabPair(chosen[0], chosen[1])
		}
	}).when(func(x *commandContext) bool {
		return x.capturing && x.a.chosen.Len() == 2 && len(x.a.selectedFlows()) == 2
	}, locales.CompareNeedTwoRows)
	r.add("diff.add-pool", locales.AddToDiffPool, func(x *commandContext) {
		x.a.analysis.addToPool(x.a.selectedFlows())
	}).when(func(x *commandContext) bool {
		return x.capturing && x.a.chosen.Len() > 0 && len(x.a.selectedFlows()) > 0
	}, locales.SelectCapturedRequestsFirst)
	// The palette's host decryption toggle reads the flow in focus; a row
	// menu and the sidebar build the same action for their own host.
	r.add("https.decrypt-host", nil, func(x *commandContext) { x.a.toggleDecryptHost(x.f.host) }).
		named(func(x *commandContext) string { return x.a.decryptHostAction(x.f.host).label }).
		when(func(x *commandContext) bool { return x.current && x.f.host != "" }, locales.SelectCapturedRequestsFirst).
		mark(func(x *commandContext) check { return x.a.decryptHostAction(x.f.host).check })
	r.add("request.close", locales.CloseRequest, func(x *commandContext) { x.a.closeActiveTab() }).
		when(func(x *commandContext) bool { return x.tab && !x.waiting }, locales.OpenARequestDraftWait).keys(ui.Cmd, ui.KeyW)
	r.add("request.close-others", locales.CloseOtherRequests, func(x *commandContext) { x.a.closeOtherDocuments(x.d) }).
		when(func(x *commandContext) bool { return x.tab && len(x.a.documents) > 1 }, nil)
	r.add("request.delete", nil, func(x *commandContext) {
		if x.d != nil && x.d.savedKey != "" {
			x.a.deleteRequest(x.d.savedKey, x.d.title())
		}
	}).named(func(x *commandContext) string {
		if x.d == nil {
			return locales.Delete()
		}
		return locales.DeleteTarget(x.d.title())
	}).when(func(x *commandContext) bool {
		return x.editing && x.savedKey != ""
	}, locales.OpenARequestDraftFirst).in("danger")
	r.add("request.close-saved", locales.CloseSavedRequests, func(x *commandContext) { x.a.closeSavedDocuments() }).
		when(func(x *commandContext) bool {
			return slices.ContainsFunc(x.a.tabsGroup().tabs(), func(e tabEntry) bool {
				return e.saved && !e.dirty && !e.fixed && !e.pinned && !e.busy
			})
		}, nil)
	r.add("request.reopen-closed", locales.ReopenClosedRequest, func(x *commandContext) { x.a.reopenClosedDocument() }).
		when(func(x *commandContext) bool { return x.a.tabsGroup().canReopen() }, nil).
		keys(ui.Cmd|ui.Shift, ui.KeyT)
	// The positional commands keep their order in menus and the palette;
	// Ctrl/Cmd+Tab belongs to VS Code's MRU quick switch instead.
	r.add("request.next-tab", locales.NextOpenRequest, func(x *commandContext) { x.a.cycleDocument(1) }).
		when(func(x *commandContext) bool { return len(x.a.documents) > 0 }, locales.OpenARequestFirst).
		keys(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	// The strip's searchable list: the same picker its ⌄ opens, from the
	// keyboard as VS Code's Open Editor.
	r.add("tabs.search", locales.SearchOpenTabs, func(x *commandContext) {
		x.a.tabPicker.open = true
		x.a.tabPicker.state.Query.Set("")
		x.a.tabPicker.state.Selected.Set(0)
		x.a.invalidate()
	}).when(func(x *commandContext) bool {
		g := x.a.tabsGroup()
		return g.canReopen() || slices.ContainsFunc(g.tabs(), func(e tabEntry) bool { return !e.fixed })
	}, locales.OpenARequestFirst).keys(ui.Cmd|ui.Shift, ui.KeyA)
	r.add("request.previous-tab", locales.PreviousOpenRequest, func(x *commandContext) { x.a.cycleDocument(-1) }).
		when(func(x *commandContext) bool { return len(x.a.documents) > 0 }, locales.OpenARequestFirst).
		keys(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	r.add("request.switch-mru-next", locales.NextRecentlyUsedRequest, func(x *commandContext) { x.a.cycleDocumentMRU(1) }).
		when(func(x *commandContext) bool { return len(x.a.documents) > 0 }, locales.OpenARequestFirst).keys(ui.Ctrl, ui.KeyTab)
	r.add("request.switch-mru-previous", locales.PreviousRecentlyUsedRequest, func(x *commandContext) { x.a.cycleDocumentMRU(-1) }).
		when(func(x *commandContext) bool { return len(x.a.documents) > 0 }, locales.OpenARequestFirst).keys(ui.Ctrl|ui.Shift, ui.KeyTab)
	r.add("capture.clear", locales.ClearUnpinnedRequests2, func(x *commandContext) { x.a.clearOpen = true }).
		when(func(x *commandContext) bool { return x.capturing }, locales.CaptureIsNotRunning).
		keys(ui.Cmd|ui.Shift, ui.KeyK).in("capture")
	r.add("capture.export-har", locales.ExportHar, func(x *commandContext) { x.a.exportHAR() }).
		when(func(x *commandContext) bool { return len(x.a.flows) > 0 }, locales.NoVisibleRequestsToExport).in("capture")
	r.add("capture.import-har", locales.ImportHar, func(x *commandContext) { x.a.importHAR() }).in("capture")
	r.add("capture.export-chosen", locales.ExportSelectedHar, func(x *commandContext) { x.a.exportChosen() }).
		when(func(x *commandContext) bool { return x.capturing && x.a.chosen.Len() > 0 }, nil)
	r.add("capture.export-csv", locales.ExportCsv, func(x *commandContext) { x.a.exportCSV() }).
		when(func(x *commandContext) bool { return x.capturing && len(x.a.visible) > 0 }, locales.NoVisibleRequestsToExport)
	r.add("capture.export-chosen-csv", locales.ExportChosenCsv, func(x *commandContext) { x.a.exportChosenCSV() }).
		when(func(x *commandContext) bool { return x.capturing && x.a.chosen.Len() > 0 }, locales.ChooseRequestsFirst)
	r.add("view.focus-inspector", nil, func(x *commandContext) {
		w := &x.a.workbench
		w.focused = !w.focused
		if w.focused {
			x.focusInspector()
		} else {
			x.focusTraffic()
		}
	}).named(func(x *commandContext) string { return x.focusLabel }).
		when(func(x *commandContext) bool { return x.capturing && x.current && !x.a.inspectorDetached }, nil).
		keys(ui.Cmd|ui.Shift, ui.KeyEnter)
	r.add("inspector.detach", locales.DetachInspector, func(x *commandContext) { x.a.openInspectorWindow() }).
		when(func(x *commandContext) bool { return x.capturing && x.current && !x.a.inspectorDetached }, nil).
		keys(ui.Cmd|ui.Shift, ui.KeyI)
	r.add("inspector.dock", locales.DockInspector, func(x *commandContext) { x.a.closeInspectorWindow() }).
		when(func(x *commandContext) bool { return x.a.inspectorDetached }, nil).keys(ui.Cmd|ui.Shift, ui.KeyI)
	r.add("view.follow-end", locales.FollowListEnd, func(x *commandContext) {
		x.a.workbench.focused = false
		x.a.views.activeView().scrollToEnd()
	}).when(func(x *commandContext) bool { return x.capturing && len(x.a.visible) > 0 }, nil)
	r.add("capture.filter", locales.EditCaptureFilters, func(x *commandContext) { x.a.openFilter() }).
		when(func(x *commandContext) bool { return x.capturing }, nil)
	r.add("capture.saved-filters", locales.ManageSavedFilters, func(x *commandContext) { x.a.views.openSaved(x.a) }).
		when(func(x *commandContext) bool { return x.capturing }, nil)
	r.add("capture.new-view", locales.NewCaptureView, func(x *commandContext) {
		x.a.views.capture(x.a)
		x.a.views.newView(x.a)
	}).when(func(x *commandContext) bool { return x.capturing }, nil)
	// The capture groups follow VS Code's editor-group commands: split right,
	// close the group, and focus one by number or by going left and right.
	r.add("capture.split-right", locales.SplitCaptureRight, func(x *commandContext) {
		x.a.views.splitRight(x.a)
	}).when(func(x *commandContext) bool {
		return x.capturing && !x.a.views.split && !(x.a.guide && len(x.a.flows) == 0)
	}, nil).
		keys(ui.Cmd, ui.KeyBackslash)
	r.add("capture.close-group", locales.CloseCaptureGroup, func(x *commandContext) {
		x.a.views.closeGroup(x.a)
	}).when(func(x *commandContext) bool { return x.a.views.split }, nil)
	r.add("capture.focus-group-1", func() string { return locales.FocusCaptureGroup(1) }, func(x *commandContext) {
		x.a.moveCaptureFocus(0)
	}).when(func(x *commandContext) bool { return x.a.views.split }, nil).
		keys(ui.Cmd|ui.Alt, ui.Key1)
	r.add("capture.focus-group-2", func() string { return locales.FocusCaptureGroup(2) }, func(x *commandContext) {
		x.a.moveCaptureFocus(1)
	}).when(func(x *commandContext) bool { return x.a.views.split }, nil).
		keys(ui.Cmd|ui.Alt, ui.Key2)
	r.add("capture.focus-next-group", locales.FocusNextCaptureGroup, func(x *commandContext) {
		x.a.moveCaptureFocus(1)
	}).when(func(x *commandContext) bool { return x.a.views.split && x.a.views.focus == 0 }, nil).
		keys(ui.Cmd|ui.Alt, ui.KeyRight)
	r.add("capture.focus-previous-group", locales.FocusPreviousCaptureGroup, func(x *commandContext) {
		x.a.moveCaptureFocus(0)
	}).when(func(x *commandContext) bool { return x.a.views.split && x.a.views.focus == 1 }, nil).
		keys(ui.Cmd|ui.Alt, ui.KeyLeft)
	r.add("capture.reset-filters", locales.ResetAllCaptureConditions, func(x *commandContext) {
		x.a.views.resetFilters(x.a)
	}).when(func(x *commandContext) bool { return x.capturing }, nil)
	r.add("capture.break", nil, func(x *commandContext) {
		x.a.breakOn = !x.a.breakOn
		x.a.srv.SetBreak(x.a.breakOn)
	}).named(func(x *commandContext) string { return x.breakLabel }).
		when(func(x *commandContext) bool { return x.a.srv != nil }, nil).
		keys(ui.Cmd|ui.Shift, ui.KeyB)
	r.add("capture.stop", locales.StopCapture, func(x *commandContext) { x.a.stopCapture() }).
		when(func(x *commandContext) bool { return x.proxyReady }, locales.CaptureIsNotRunning).keys(ui.Cmd, ui.KeyPeriod)
	r.add("capture.start", locales.StartCapture, func(x *commandContext) {
		go guarded(func() { x.a.startCapture() })
	}).when(func(x *commandContext) bool { return x.a.srv != nil && !x.proxyReady }, locales.CaptureIsAlreadyRunning).
		keys(ui.Cmd, ui.KeyPeriod)
	r.add("capture.recording", nil, func(x *commandContext) {
		x.a.setRecordingPaused(!x.a.recordingPaused)
	}).named(func(x *commandContext) string { return x.recordingLabel }).
		when(func(x *commandContext) bool { return x.proxyReady }, nil).
		keys(ui.Cmd|ui.Shift, ui.KeyR)
	r.add("collection.record", locales.RecordIntoCollection, func(x *commandContext) {
		x.a.openCollectionRecording("", "", "")
	})
	// The collection tree's Run… from the palette and the menu bar: the
	// request in front names its collection, else the tree's chosen one, else
	// the Runner's last choice.
	r.add("collection.run", locales.RunCollection, func(x *commandContext) {
		path := x.collectionRoot
		if path == "" {
			if r, ok := x.a.savedRequest(x.a.requestChoice); ok {
				path = collectionRoot(r.Collection)
			}
		}
		if path == "" {
			path = collectionRoot(x.a.runner.collection)
		}
		x.a.openRunnerFor(path)
	}).in("run")
	r.add("view.layout-right", locales.LayoutSideBySide, func(x *commandContext) {
		w := &x.a.workbench
		w.layout, w.focused = "right", false
	}).mark(func(x *commandContext) check { return checkbox(x.a.workbench.layout == "right") })
	r.add("view.layout-bottom", locales.LayoutStacked, func(x *commandContext) {
		w := &x.a.workbench
		w.layout, w.focused = "bottom", false
	}).mark(func(x *commandContext) check { return checkbox(x.a.workbench.layout == "bottom") })
	// The release gate's zoom sizes: 80% to 200% in one step each, with the
	// actual size back at 100%. The choices are saved with the other layout.
	r.add("view.zoom-in", locales.ZoomIn, func(x *commandContext) { x.a.stepZoom(1) }).
		keys(ui.Cmd, ui.KeyEqual).in("view")
	r.add("view.zoom-out", locales.ZoomOut, func(x *commandContext) { x.a.stepZoom(-1) }).
		keys(ui.Cmd, ui.KeyMinus).in("view")
	r.add("view.zoom-reset", locales.ActualSize, func(x *commandContext) { x.a.setZoom(1) }).
		keys(ui.Cmd, ui.Key0).in("view")
	r.add("view.sidebar", locales.ToggleSidebar, func(x *commandContext) {
		x.a.workbench.sidebarHidden = !x.a.workbench.sidebarHidden
	}).keys(ui.Cmd, ui.KeyB)
	r.add("view.right-sidebar", locales.ToggleRightSidebar, func(x *commandContext) {
		x.a.toggleRightSidebar()
	}).mark(func(x *commandContext) check { return checkbox(x.a.rightSidebar.open) }).
		keys(ui.Cmd|ui.Alt, ui.KeyB)
	r.add("view.json-path", locales.ShowJsonPath, func(x *commandContext) {
		x.a.showJSONPath = !x.a.showJSONPath
	}).mark(func(x *commandContext) check { return checkbox(x.a.showJSONPath) })
	// Undo and Redo are the two owners of the history keys. The keys stay
	// with a focused text field or editor (ownedByText), but the commands
	// stay available in menus and the palette.
	r.add("edit.undo", locales.Undo, func(x *commandContext) { x.a.undo() }).
		when(func(x *commandContext) bool { return x.a.undoHistory().CanUndo() }, locales.NothingToUndo).
		keys(ui.Cmd, ui.KeyZ).ownedByText()
	redo := r.add("edit.redo", locales.Redo, func(x *commandContext) { x.a.redo() }).
		when(func(x *commandContext) bool { return x.a.undoHistory().CanRedo() }, locales.NothingToRedo).
		keys(ui.Cmd|ui.Shift, ui.KeyZ).ownedByText()
	// Windows also uses Ctrl+Y for Redo, as VS Code does. Both keys are owned
	// by the one command, so the palette shows one Redo row.
	if runtime.GOOS != "darwin" {
		redo.alt(ui.Ctrl, ui.KeyY)
	}
	r.add("view.layout-reset", locales.ResetDesktopLayout, func(x *commandContext) {
		a, w := x.a, &x.a.workbench
		w.layout, w.sidebarHidden, w.focused, w.sidePercent = "right", false, false, 64
		a.sidebarWidth, a.tablePercent = leftColumn.usual, 44
		a.rightSidebar.width = 280
		a.restorePanelLayout(settings{})
		for _, seam := range a.bottom.seams {
			seam.reset()
		}
		a.setColumns(ui.TableLayout{})
	})
	r.add("settings.https", locales.HttpsCertificateDecryptionSetup, func(x *commandContext) { x.a.openSettings(2) })
	r.add("settings.certificates", locales.ClientCertificatesRoots, func(x *commandContext) { x.a.openSettings(6) })
	r.add("network.diagnostics", locales.ConnectionDiagnostics, func(x *commandContext) {
		x.a.openDiagnostics(nil, diagnoseMac)
	})
	r.add("app.setup-guide", locales.ShowSetupGuide, func(x *commandContext) { x.a.openGuide() }).
		when(func(x *commandContext) bool { return !x.a.guide }, nil)
	r.add("history.open", locales.History2, func(x *commandContext) {
		a := x.a
		a.experiments.scope, a.experiments.draftKey, a.experiments.open = nil, "", true
		a.experiments.assetID = ""
		a.experiments.resetFilters()
	})
	r.add("network.websocket", locales.WebsocketSession, func(x *commandContext) { x.a.openSocket() })
	r.add("network.sse", locales.SseSession, func(x *commandContext) { x.a.openSSE() })
	r.add("session.open", locales.OpenSession, func(x *commandContext) { x.a.openSession() })
	r.add("session.save", locales.SaveCaptureToSessions, func(x *commandContext) { x.a.saveSession() }).
		when(func(x *commandContext) bool { return x.capturing }, nil)
	r.add("network.client", locales.SetUpALocalClient, func(x *commandContext) { x.a.openClientSetup() }).
		when(func(x *commandContext) bool { return x.a.srv != nil }, locales.StartCaptureFirst)
	r.add("network.terminal", locales.OpenAProxiedTerminal, func(x *commandContext) { x.a.openProxiedTerminal() }).
		when(func(x *commandContext) bool { return x.proxyReady }, locales.StartCaptureFirst)
	r.add("network.chrome", locales.OpenProxiedChrome, func(x *commandContext) { x.a.openProxiedChrome() }).
		when(func(x *commandContext) bool { return x.proxyReady }, locales.StartCaptureFirst)
	r.add("network.firefox", locales.OpenProxiedFirefox, func(x *commandContext) { x.a.openProxiedFirefox() }).
		when(func(x *commandContext) bool { return x.proxyReady }, locales.StartCaptureFirst)
	r.add("network.android", locales.SetUpAnAndroidEmulator, func(x *commandContext) {
		x.a.openClientSetupTarget(clientTargetAndroid)
	})
	if runtime.GOOS == "darwin" {
		r.add("network.ios", locales.InstallCaInIosSimulator, func(x *commandContext) {
			x.a.openClientSetupTarget(clientTargetIOS)
		})
	}
	r.add("network.java", locales.ImportCaIntoJavaTruststore, func(x *commandContext) {
		x.a.openClientSetupTarget(clientTargetJava)
	})
	r.add("network.electron", locales.LaunchAnElectronApp, func(x *commandContext) {
		x.a.openClientSetupTarget(clientTargetElectron)
	})
	r.add("network.devices", locales.ConnectADevice, func(x *commandContext) { x.a.openDevices() }).
		when(func(x *commandContext) bool { return x.a.srv != nil }, locales.StartCaptureFirst)
	r.add("tools.rules", locales.ManageDebuggingRules, func(x *commandContext) { x.a.openRules() })
	// The tools the release gate uses most, on keys the menu bar and the
	// palette show. P, R, B and K are already Pin, Record, Break and Clear,
	// and the text editor owns Shift+L, Shift+G and Shift+C (Select All
	// Matches, Find Previous, copy as Markdown), so the tools keep their
	// mnemonic letters with Alt. Shift+E, Shift+N and Shift+Y are free.
	r.add("https.decryption", locales.HttpsDecryption, func(x *commandContext) {
		x.a.sslOpen = true
	}).keys(ui.Cmd|ui.Shift, ui.KeyE).in("tools")
	r.add("rules.map-local", locales.MapLocalRules, func(x *commandContext) {
		x.a.openRulesFiltered(ruleFilterMapLocal)
	}).keys(ui.Cmd|ui.Shift|ui.Alt, ui.KeyL).in("tools")
	r.add("rules.map-remote", locales.MapRemoteRules, func(x *commandContext) {
		x.a.openRulesFiltered(ruleFilterMapRemote)
	}).keys(ui.Cmd|ui.Shift|ui.Alt, ui.KeyR).in("tools")
	r.add("rules.breakpoints", locales.BreakpointRules, func(x *commandContext) {
		x.a.openRulesFiltered(ruleFilterBreakpoints)
	}).keys(ui.Cmd|ui.Shift|ui.Alt, ui.KeyB).in("tools")
	r.add("rules.network-conditions", locales.NetworkConditionsRules, func(x *commandContext) {
		x.a.openRulesFiltered(ruleFilterNetwork)
	}).keys(ui.Cmd|ui.Shift, ui.KeyN).in("tools")

	r.add("hosts.manage", locales.ManageHostProfiles, func(x *commandContext) { x.a.openTools("hosts") }).keys(ui.Cmd|ui.Shift, ui.KeyH).in("hosts")
	r.source("hosts", func(x *commandContext) []action { return x.a.hostsActions() })

	r.add("vault.open", locales.Vault, func(x *commandContext) { x.a.openVault() })
	r.add("environment.manage", locales.ManageEnvironments, func(x *commandContext) { x.a.openVars() })
	// Postman's Environment Selector, ⌥E. It opens the tab bar's picker while
	// a request tab is active; a request with no environment yet opens the
	// environment editor the empty control shows.
	r.add("environment.pick", locales.SelectEnvironment, func(x *commandContext) {
		if len(x.a.envNames()) == 0 {
			x.a.openVars()
			return
		}
		x.a.envSelectOpen = true
	}).when(func(x *commandContext) bool {
		return x.a.page == pageRequest
	}, locales.OpenARequestDraftFirst).keys(ui.Alt, ui.KeyE).ownedByText()
	r.add("request.code", locales.GenerateCode, func(x *commandContext) { x.a.openCodeFor(x.d) }).
		when(func(x *commandContext) bool {
			return x.editing || x.capturing && x.current && x.a.chosen.Len() <= 1 && x.f.kind == "" && x.f.url != ""
		}, locales.OpenARequestDraftFirst)
	r.add("request.export-http", locales.ExportAsHttp, func(x *commandContext) {
		x.a.exportHTTPDocument(x.d)
	}).when(func(x *commandContext) bool { return x.editing }, locales.OpenARequestDraftFirst)
	r.add("collection.settings", locales.CollectionSettings, func(x *commandContext) {
		x.a.openFolder(x.collection)
	}).when(func(x *commandContext) bool { return x.editing && x.collection != "" }, locales.SaveRequestToCollectionFirst)
	r.add("library.move", locales.MoveToEllipsis, func(x *commandContext) {
		x.a.openMoveTo(x.a.libraryMoveTarget())
	}).when(func(x *commandContext) bool { return x.a.libraryMoveTarget().valid() }, locales.MoveNoSelection).
		in("collection")
	r.add("request.new", locales.NewRequest, func(x *commandContext) { x.a.openCompose() }).keys(ui.Cmd, ui.KeyN)
	r.add("collection.new", locales.NewCollectionMenu, func(x *commandContext) { x.a.newFolderIn("") }).in("collection")
	r.add("playground.open", locales.OpenPlayground, func(x *commandContext) { x.a.openPlayground() }).in("collection")
	r.add("request.import-curl", locales.ImportCurl, func(x *commandContext) { x.a.openCurlImport() })
	r.add("collection.paste", locales.PasteCollection, func(x *commandContext) { x.a.openImportSource(importCollectionText) }).in("collection")
	r.add("collection.reload", locales.ReloadCollectionsFromDisk, func(x *commandContext) {
		x.a.loadRequestAssets()
		x.a.done(locales.ReloadedRequests(len(x.a.requests), x.a.library.root))
	})
	r.add("capture.import-session", locales.ImportCaptureSession, func(x *commandContext) { x.a.importCaptureSession() })
	r.add("capture.import-proxyman-folder", locales.ImportProxymanLogFolder, func(x *commandContext) { x.a.importCaptureFolder() })
	r.add("rules.import-charles", locales.ImportCharlesSettings, func(x *commandContext) { x.a.importCharlesSettings() })
	r.add("collection.import", locales.ImportText, func(x *commandContext) { x.a.openImportCenter() }).
		keys(ui.Cmd, ui.KeyO)
	r.add("collection.export", locales.ExportCenter, func(x *commandContext) { x.a.exportCenterOpen = true })
	r.add("collection.import-url", locales.ImportFromUrl, func(x *commandContext) { x.a.openImportSource(importRemote) })
	r.add("collection.import-folder", locales.ImportCollectionFolder, func(x *commandContext) { x.a.openImportSource(importFolder) })
	r.add("collection.export-postman", locales.ExportCollectionAsPostman, func(x *commandContext) {
		x.a.exportPostman(x.collectionRoot)
	}).when(func(x *commandContext) bool { return x.editing && x.collection != "" }, nil)
	r.add("collection.export-http", nil, func(x *commandContext) {
		x.a.exportHTTPCollection(x.collectionRoot)
	}).named(func(x *commandContext) string { return locales.ExportCollectionAsHttp(x.collectionRoot) }).
		when(func(x *commandContext) bool { return x.editing && x.collection != "" }, nil)
	// VS Code's workbench.action.openSettings focuses the settings search.
	// Cmd+, is this id's keybinding, so no other control takes that shortcut.
	r.add("app.settings", locales.OpenSettings, func(x *commandContext) {
		x.a.openSettings(-1)
		x.a.settingsFocusSearch++
	}).keys(ui.Cmd, ui.KeyComma)
	// VS Code's update.checkForUpdate is an explicit check: it runs with
	// any network and always answers, whatever the background setting says.
	r.add("app.checkForUpdates", locales.CheckForUpdatesNow, func(x *commandContext) {
		x.a.manualUpdateCheck()
	})
	// Proxyman keeps both under Help → Advanced: the way out when a crashed
	// proxy leaves the machine offline, and the way back to a fresh install.
	r.add("network.reset-system-proxy", locales.ResetSystemProxy, func(x *commandContext) {
		x.a.resetSystemProxy()
	})
	r.add("app.factory-reset", locales.FactoryResetEllipsis, func(x *commandContext) {
		x.a.factoryResetOpen = true
	})
	r.add("app.open-data-folder", locales.OpenDataFolder, func(x *commandContext) {
		x.a.openDataFolder(x.a.dataDir)
	})
	r.add("app.open-backup-folder", locales.OpenBackupFolder, func(x *commandContext) {
		x.a.openDataFolder(x.a.backupDir)
	})
	// Opening the browser needs the window's context, which a command does
	// not receive; it reads the app's own.
	r.source("help", func(x *commandContext) []action {
		report := do("help.report-issue", locales.ReportIssue(), func() {
			x.a.reportIssue(func(u string) {
				if c := x.a.uiContext.Load(); c != nil {
					c.OpenURL(u)
				}
			})
		})
		// The palette shows an action's reason as its description; this
		// command is always available, so it describes what follows.
		report.reason = locales.ReportIssueHint()
		return []action{report}
	}).nativeSource = true
	r.add("workbench.action.setLogLevel", locales.SetLogLevel, func(x *commandContext) {
		x.a.logLevelPicker, x.a.logLevelPickerOpen = applog.EffectiveLevel(), true
	})
	r.add("go.live", locales.GoToLiveTraffic, func(x *commandContext) {
		a := x.a
		a.openPageTab(pageLive, tabOpen{})
		a.sidebarMode = sidebarTraffic
		openSidebarRegion(a.regionOpen("traffic"), true)
		x.focusTraffic()
	}).keys(ui.Cmd, ui.Key1)
	r.add("go.collections", locales.GoToCollections, func(x *commandContext) {
		a := x.a
		openSidebarRegion(a.regionOpen("collections"), true)
		a.sidebarMode = sidebarCollections
		a.showRequestWorkspace()
		if x.d != nil {
			x.focusURL()
		}
	}).keys(ui.Cmd, ui.Key2)
	r.add("go.sessions", locales.GoToSessions, func(x *commandContext) {
		a := x.a
		a.openPageTab(pageSession, tabOpen{})
		openSidebarRegion(a.regionOpen("sessions"), true)
	}).keys(ui.Cmd, ui.Key3)
	r.add("go.apis", locales.ApiContracts, func(x *commandContext) {
		a := x.a
		if len(a.apis) > 0 {
			a.openAPITab(a.apis[0].spec.ID)
			return
		}
		a.openPageTab(pageAPI, tabOpen{})
	}).
		when(func(x *commandContext) bool { return len(x.a.apis) > 0 }, locales.CreateOrImportAnApi)
	r.add("navigation.back", locales.GoBack, func(x *commandContext) {
		x.a.workbench.navigation.step(x.a, -1)
	}).when(func(x *commandContext) bool { return x.a.workbench.navigation.canGo(x.a, -1) }, nil).
		keys(navigationBackKey.mods, navigationBackKey.key)
	r.add("navigation.forward", locales.GoForward, func(x *commandContext) {
		x.a.workbench.navigation.step(x.a, 1)
	}).when(func(x *commandContext) bool { return x.a.workbench.navigation.canGo(x.a, 1) }, nil).
		keys(navigationForwardKey.mods, navigationForwardKey.key)
	r.add("api.new", locales.NewApiContract, func(x *commandContext) {
		x.a.newAPI()
	})
	r.add("api.import-openapi", locales.ImportOpenapi, func(x *commandContext) { x.a.importOpenAPI() })
	r.add("history.show", locales.ShowRuns, func(x *commandContext) { x.a.showRunRecords() })
	r.add("runner.report", locales.RunReport, func(x *commandContext) { x.a.openRunReport() })
	r.add("flow.save-evidence", locales.SaveEvidenceToSessions, func(x *commandContext) { x.a.saveEvidence(x.f) }).
		when(func(x *commandContext) bool { return x.capturing && x.current }, nil)

	r.source("gRPC", func(x *commandContext) []action { return x.a.grpcActions(x.d, x.editing) })
	r.source("Socket.IO", func(x *commandContext) []action { return x.a.socketIOActions(x.d, x.editing) })
	r.source("MQTT", func(x *commandContext) []action { return x.a.mqttActions(x.d, x.editing) })
	r.source("MCP", func(x *commandContext) []action { return x.a.mcpActions(x.d, x.editing) })
	r.indexKeys()
	return r
}
