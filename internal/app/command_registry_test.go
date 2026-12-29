package app

import (
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestCommandRegistryHasItsKeys pins the command surface itself: menus,
// the palette and the shortcut dispatcher all read these ids and keys.
func TestCommandRegistryHasItsKeys(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "capturing", setup: func(t *testing.T, a *app) {
		captureTestState(t, a, startedTestCapture(t))
	}})
	actions := a.actions()
	want := map[string]shortcut{
		"capture.clear":        {ui.Cmd | ui.Shift, ui.KeyK},
		"capture.recording":    {ui.Cmd | ui.Shift, ui.KeyR},
		"capture.break":        {ui.Cmd | ui.Shift, ui.KeyB},
		"flow.copy-url":        {ui.Cmd | ui.Alt, ui.KeyU},
		"flow.pin":             {ui.Cmd | ui.Shift, ui.KeyP},
		"flow.replay":          {ui.Cmd, ui.KeyR},
		"flow.replay-advanced": {ui.Cmd | ui.Alt, ui.KeyR},
		"request.next-tab":     {ui.Cmd | ui.Shift, ui.KeyBracketRight},
		"request.previous-tab": {ui.Cmd | ui.Shift, ui.KeyBracketLeft},
	}
	for id, key := range want {
		x := pick(actions, id)
		if x.id == "" {
			t.Errorf("%s is not in the registry", id)
			continue
		}
		if x.shortcut != key {
			t.Errorf("%s shortcut = %+v, want %+v", id, x.shortcut, key)
		}
	}
	for _, id := range []string{"flow.copy-response", "capture.export-har", "capture.import-har", "app.shortcuts"} {
		if x := pick(actions, id); x.id == "" {
			t.Errorf("%s is not in the registry", id)
		}
	}
	del := flowDeleteShortcut()
	if del.key != ui.KeyBackspace && del.key != ui.KeyDelete {
		t.Errorf("tree delete key = %v, want Backspace or Delete", del.key)
	}
	if runtime.GOOS == "darwin" && del != (shortcut{ui.Cmd, ui.KeyBackspace}) {
		t.Errorf("macOS delete shortcut = %+v, want Cmd+Backspace", del)
	}
}

func TestPinAndMarkActOnTheWholeSelection(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "capturing", setup: func(t *testing.T, a *app) {
		captureTestState(t, a, startedTestCapture(t))
	}})
	if !pick(a.actions(), "flow.copy-url").enabled {
		t.Fatal("one selected row should allow copying its URL")
	}
	a.chosen.Add(a.flows[1].id)
	actions := a.pickActions("flow.pin", "flow.copy-url")
	if got := pick(actions, "flow.pin"); !got.enabled || got.label != "Pin selected" {
		t.Fatalf("pin action = %q enabled=%t, want Pin selected", got.label, got.enabled)
	}
	if got := pick(actions, "flow.copy-url"); got.enabled {
		t.Fatal("Copy URL should require one row, not a bulk selection")
	}
	pick(actions, "flow.pin").run()
	for _, f := range a.flows {
		if !f.pinned {
			t.Fatalf("flow %d was not pinned with the selection", f.id)
		}
	}
	actions = a.actions()
	if got := pick(actions, "flow.pin"); got.label != "Unpin selected" {
		t.Fatalf("pin action after pinning = %q, want Unpin selected", got.label)
	}
	pick(actions, "flow.pin").run()
	for _, f := range a.flows {
		if f.pinned {
			t.Fatalf("flow %d stayed pinned after unpinning the selection", f.id)
		}
	}

	a.updates.publish()
	actions = a.actions()
	pick(actions, "flow.mark-red").run()
	for _, f := range a.flows {
		if f.color != "Red" {
			t.Fatalf("flow %d color = %q, want Red on the whole selection", f.id, f.color)
		}
	}
	pick(actions, "flow.mark-strike").run()
	for _, f := range a.flows {
		if !f.strike {
			t.Fatalf("flow %d was not struck with the selection", f.id)
		}
	}
	pick(actions, "flow.mark-none").run()
	for _, f := range a.flows {
		if f.color != "" {
			t.Fatalf("flow %d kept color %q after None", f.id, f.color)
		}
	}
	pick(actions, "flow.mark-note").run()
	if !a.markOpen || len(a.markIDs) != 2 {
		t.Fatalf("note dialog opened=%t ids=%v, want both selected flows", a.markOpen, a.markIDs)
	}
	a.markNote = "investigate"
	a.saveMark()
	for _, f := range a.flows {
		if f.note != "investigate" || !f.strike {
			t.Fatalf("flow %d mark = note %q strike %t, want investigate/struck", f.id, f.note, f.strike)
		}
	}
}

func TestSimpleReplaySkipsTheDialogAndAdvancedOpensIt(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "capturing", setup: func(t *testing.T, a *app) {
		captureTestState(t, a, startedTestCapture(t))
	}})
	a.srv = nil
	a.updates.publish()
	actions := a.actions()
	simple := pick(actions, "flow.replay")
	if !simple.enabled || simple.shortcut != (shortcut{ui.Cmd, ui.KeyR}) {
		t.Fatalf("simple replay = enabled=%t key=%+v", simple.enabled, simple.shortcut)
	}
	simple.run()
	if a.replayUI.open {
		t.Fatal("simple replay opened the advanced dialog")
	}
	advanced := pick(a.actions(), "flow.replay-advanced")
	advanced.run()
	if !a.replayUI.open {
		t.Fatal("advanced replay did not open its dialog")
	}
}

func TestSimpleReplaySendsEachTargetOnce(t *testing.T) {
	var hits atomic.Int32
	a, flows := replayTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	a.replayOnce(flows)
	waitAppSignal(t, a, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.replayResults) == len(flows)
	}, nil, func() string { return "simple replay did not record both sends" })
	if got := hits.Load(); got != int32(len(flows)) {
		t.Fatalf("upstream saw %d requests, want %d", got, len(flows))
	}
	if a.replayUI.open {
		t.Fatal("simple replay opened the advanced dialog")
	}
}

func TestKeyboardShortcutsListEveryKeyedCommand(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "capturing", setup: func(t *testing.T, a *app) {
		captureTestState(t, a, startedTestCapture(t))
	}})
	actions := a.actions()
	sections := shortcutSections(actions)
	if len(sections) < 3 {
		t.Fatalf("shortcut sections = %d, want several categories", len(sections))
	}
	seen := make(map[string]bool)
	groupFor := make(map[string]string)
	byLabel := make(map[string]shortcutRow)
	keyOwner := make(map[shortcut]string)
	for _, section := range sections {
		if section.title == "" {
			t.Fatal("a shortcut section has no category")
		}
		rows := make(map[string]bool)
		for _, row := range section.rows {
			if len(row.ids) == 0 || row.label == "" || len(row.keys) == 0 {
				t.Fatalf("incomplete shortcut row: %+v", row)
			}
			for _, id := range row.ids {
				if rows[id] {
					t.Fatalf("%s appears twice in %s", id, section.title)
				}
				rows[id] = true
				if old, ok := groupFor[id]; ok {
					t.Fatalf("%s is in both %s and %s", id, old, section.title)
				}
				groupFor[id] = section.title
				seen[id] = true
			}
			for _, key := range row.keys {
				if old, ok := keyOwner[key]; ok {
					t.Fatalf("%v is listed by both %q and %q", key, old, row.label)
				}
				keyOwner[key] = row.label
			}
			byLabel[row.label] = row
		}
	}
	for _, x := range actions {
		if x.shortcut.key == 0 && x.altShortcut.key == 0 {
			continue
		}
		if !seen[x.id] {
			t.Errorf("%s has a key but is missing from Keyboard Shortcuts", x.id)
		}
	}
	toggle := byLabel["Start/stop capture"]
	if !slices.Contains(toggle.ids, "capture.start") || !slices.Contains(toggle.ids, "capture.stop") {
		t.Fatalf("Start/stop capture row = %+v, want both capture commands", toggle)
	}
	if len(toggle.keys) != 1 || toggle.keys[0] != (shortcut{ui.Cmd, ui.KeyPeriod}) {
		t.Fatalf("Start/stop capture keys = %+v, want Cmd+Period once", toggle.keys)
	}
	inspector := byLabel["Detach/dock inspector"]
	if !slices.Contains(inspector.ids, "inspector.detach") || !slices.Contains(inspector.ids, "inspector.dock") {
		t.Fatalf("Detach/dock inspector row = %+v, want both inspector commands", inspector)
	}
	if len(inspector.keys) != 1 || inspector.keys[0] != (shortcut{ui.Cmd | ui.Shift, ui.KeyI}) {
		t.Fatalf("Detach/dock inspector keys = %+v, want Cmd+Shift+I once", inspector.keys)
	}
	del := byLabel["Delete selected requests"]
	if !slices.Contains(del.ids, "flow.delete") || len(del.keys) != 1 || del.keys[0] != flowDeleteShortcut() {
		t.Fatalf("Delete selected requests row = %+v, want flow.delete with its key", del)
	}
	help := byLabel[locales.KeyboardShortcuts()]
	if !slices.Contains(help.ids, "app.shortcuts") || len(help.keys) != 1 || help.keys[0] != (shortcut{ui.Cmd, ui.KeySlash}) {
		t.Fatalf("Keyboard Shortcuts row = %+v, want app.shortcuts with Cmd+/", help)
	}
	picker := byLabel[locales.SelectEnvironment()]
	if !slices.Contains(picker.ids, "environment.pick") || len(picker.keys) != 1 || picker.keys[0] != (shortcut{ui.Alt, ui.KeyE}) {
		t.Fatalf("Select environment row = %+v, want environment.pick with Alt+E", picker)
	}
	imp := byLabel[locales.ImportText()]
	if !slices.Contains(imp.ids, "collection.import") || len(imp.keys) != 1 || imp.keys[0] != (shortcut{ui.Cmd, ui.KeyO}) {
		t.Fatalf("Import row = %+v, want collection.import with Cmd+O", imp)
	}
	for label := range byLabel {
		if strings.Contains(label, "GET /projects") {
			t.Fatalf("selection-dependent shortcut label %q", label)
		}
	}
	pick(actions, "app.shortcuts").run()
	if !a.shortcutsOpen {
		t.Fatal("the Keyboard Shortcuts command did not open its view")
	}
}

// shortcutHelpApp opens a request tab with its body editor built, and frames
// once. takesText reports whether the focused control takes text, as the
// window's context knows it whenever the test asks.
func shortcutHelpApp(t *testing.T) (*app, *requestDocument, *ui.Tester, func() bool) {
	t.Helper()
	a := workspaceApp()
	d := openCleanTab(a, "Request", "https://example.test/")
	d.composeTab, d.bodyMode, d.composeBody = composeTabBody, "Raw", `{"a":1}`
	// The window's context outlives the mount: the focus it holds is what
	// takesText reads, whenever the test asks.
	var c *ui.Context
	tt := newTester(t, func() {
		c = ui.Current()
		a.view()
	}, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	return a, d, tt, func() bool { return c.FocusTakesText() }
}

// TestShortcutHelpYieldsToTextFocus checks Cmd+/ where a field or code editor
// owns the keyboard: a text field types nothing for it, and MyGo's editor
// toggles a comment, so the sheet must stay closed. The native menu's
// accelerator must go too: the system claims it before the editor sees the key.
func TestShortcutHelpYieldsToTextFocus(t *testing.T) {
	cases := []struct {
		name  string
		focus func(*app, *requestDocument, *ui.Tester)
	}{
		{"text field", func(_ *app, d *requestDocument, tt *ui.Tester) {
			d.urlInput.Focus()
			// The menu bar follows the model's clock: the next tick
			// clears the accelerator the focus now makes wrong.
			step(tt)
		}},
		{"code editor", func(_ *app, d *requestDocument, tt *ui.Tester) {
			d.unicodeHandle("body").Focus()
			step(tt)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, d, tt, takesText := shortcutHelpApp(t)
			a.menu()
			tc.focus(a, d, tt)
			if !takesText() {
				t.Fatalf("the focused %s does not take text", tc.name)
			}
			if item := a.workbench.menuItems["app.shortcuts"]; item == nil || item.Accelerator != "" {
				t.Fatalf("Help › Keyboard Shortcuts kept its menu accelerator while the %s has focus: %+v", tc.name, item)
			}
			tt.Key(ui.Cmd, ui.KeySlash)
			tt.Frame()
			if a.shortcutsOpen || tt.HasText(locales.KeyboardShortcutsHint()) {
				t.Fatalf("Cmd+/ opened Keyboard Shortcuts while the %s has focus", tc.name)
			}
		})
	}

	t.Run("nothing editable", func(t *testing.T) {
		a, _, tt, takesText := shortcutHelpApp(t)
		a.menu()
		if takesText() {
			t.Fatal("the fresh window starts with text focus")
		}
		if item := a.workbench.menuItems["app.shortcuts"]; item == nil || item.Accelerator != "CmdOrCtrl+/" {
			t.Fatalf("Help › Keyboard Shortcuts lost its menu accelerator without text focus: %+v", item)
		}
		tt.Key(ui.Cmd, ui.KeySlash)
		tt.Frame()
		if !a.shortcutsOpen || !tt.HasText(locales.KeyboardShortcutsHint()) {
			t.Fatal("Cmd+/ did not open Keyboard Shortcuts with nothing editable focused")
		}
	})
}

// TestNativeAcceleratorYieldsToText pins the menu bar's share of the guard:
// the same action keeps its accelerator where nothing takes text and loses it
// where a field or editor does.
func TestNativeAcceleratorYieldsToText(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "editing", setup: func(t *testing.T, a *app) { openTestDraft(a) }})
	x := pick(a.actions(), "app.shortcuts")
	if got := nativeAccelerator(x, false); got != "CmdOrCtrl+/" {
		t.Fatalf("accelerator without text focus = %q, want CmdOrCtrl+/", got)
	}
	if got := nativeAccelerator(x, true); got != "" {
		t.Fatalf("accelerator with text focus = %q, want none", got)
	}
}

func TestCollectionTreeRowKeysActOnTheFocusedRow(t *testing.T) {
	a := workspaceApp()
	a.requests = append(a.requests, savedRequest{Name: "Next project", Collection: "Workspace/API", Method: "GET", URL: "https://api.example.com/next"})
	a.page = pageRequest
	a.sidebarMode = sidebarCollections
	a.showRequestWorkspace()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("List projects"); err != nil {
		t.Fatalf("focus the request row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.Focused("List projects") {
		t.Fatal("the request row did not keep the keyboard after opening its preview")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	step(tt)
	if !tt.HasText(locales.NoProxyRunningStartCapture()) {
		t.Fatal("the focused request row swallowed the Send shortcut")
	}
	del := flowDeleteShortcut()
	tt.Key(del.mods, del.key)
	tt.Frame()
	tt.Frame()
	if a.deleting.open || len(a.requests) != 1 {
		t.Fatalf("Delete left %d requests, confirmation open: %v", len(a.requests), a.deleting.open)
	}
	if !tt.Focused("Next project") {
		t.Fatal("Delete did not leave the keyboard on the next request")
	}
	tt.KeyRepeat(del.mods, del.key)
	tt.Frame()
	if len(a.requests) != 1 {
		t.Fatal("holding Delete went on to the next request")
	}
	a.undo()
	step(tt)
	if err := tt.Click("List projects"); err != nil {
		t.Fatalf("focus the request row again: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.Focused("List projects") {
		t.Fatal("the request row lost the keyboard before F2")
	}
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	tt.Frame()
	if a.titleEdit.id == 0 {
		t.Fatal("F2 on the focused request row did not start the inline rename")
	}
}

// The empty palette lists recent commands first, then groups the rest by
// category; a query keeps the fuzzy ranking.
func TestEmptyPaletteListsRecentThenCategories(t *testing.T) {
	a := paletteTestApp()
	actions := []action{
		{id: "capture.z", label: "Zulu", enabled: true},
		{id: "capture.a", label: "Another", enabled: true},
		{id: "capture.b", label: "Boom", enabled: true},
		{id: "request.a", label: "Alpha", enabled: true},
		{id: "view.m", label: "Mid", enabled: true},
		{id: "collection.c", label: "Collect", enabled: true},
		{id: "settings.s", label: "Set", enabled: true},
	}
	a.workbench.rememberPalette("command:capture.z")
	got := paletteLabels(a.paletteRankedResults("", actions).entries)
	want := []string{
		"Recent", "Zulu",
		"Capture", "Another", "Boom",
		"Request", "Alpha",
		"View", "Mid",
		"Collection", "Collect",
		"Settings", "Set",
	}
	if len(got) != len(want) {
		t.Fatalf("empty palette rows = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("empty palette rows = %v, want %v", got, want)
		}
	}
	entries := a.paletteRankedResults("", actions).entries
	if entries[0].header != true || entries[1].header {
		t.Fatalf("empty palette headers = %v, want a Recent header then Zulu", entries)
	}
	if next := paletteInitialSelection(entries, 0); next != 1 {
		t.Fatalf("initial palette selection = %d, want the first command", next)
	}
	if next := paletteStep(entries, 1, 1); next != 3 {
		t.Fatalf("next palette selection = %d, want Another after the Capture header", next)
	}
	if got := paletteLabels(a.paletteRankedResults("zu", actions).entries); len(got) != 1 || got[0] != "Zulu" {
		t.Fatalf("nonempty palette result = %v, want Zulu", got)
	}
}

// A Delete in the palette says what it would remove, so an empty query is
// not a row of anonymous destructive verbs.
func TestPaletteDeleteNamesItsTarget(t *testing.T) {
	a, _ := commandTestApp(t, commandTestState{name: "capturing", setup: func(t *testing.T, a *app) {
		captureTestState(t, a, startedTestCapture(t))
	}})
	if got := pick(a.actions(), "flow.delete").label; got != "Delete “GET /projects”" {
		t.Fatalf("captured delete label = %q", got)
	}

	a.addDocument(a.requests[0], a.requests[0].key())
	a.updates.publish()
	if got := pick(a.actions(), "request.delete").label; got != "Delete “List projects”" {
		t.Fatalf("saved request delete label = %q", got)
	}
}
