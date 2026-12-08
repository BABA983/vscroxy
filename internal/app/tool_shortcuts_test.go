package app

// Kept regressions for the release gate's direct tools keys and for finding
// Settings' search from the Settings window itself.

import (
	"errors"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// toolShortcutKeys is the release gate's direct tool map. P, R, B and K
// already belong to Pin, Record, Break and Clear; E, L, V, G, N and C are the
// free letters in the same Cmd/Ctrl+Shift family.
var toolShortcutKeys = map[string]shortcut{
	"https.decryption":         {ui.Cmd | ui.Shift, ui.KeyE},
	"rules.map-local":          {ui.Cmd | ui.Shift | ui.Alt, ui.KeyL},
	"rules.map-remote":         {ui.Cmd | ui.Shift | ui.Alt, ui.KeyR},
	"rules.breakpoints":        {ui.Cmd | ui.Shift | ui.Alt, ui.KeyB},
	"rules.network-conditions": {ui.Cmd | ui.Shift, ui.KeyN},
	"cookies.manage":           {ui.Cmd | ui.Shift | ui.Alt, ui.KeyC},
	"diff.open":                {ui.Cmd | ui.Shift, ui.KeyY},
}

// TestToolShortcutsOpenTheirTargets presses each new shortcut from the main
// window and checks the tool it names is in front.
func TestToolShortcutsOpenTheirTargets(t *testing.T) {
	cases := []struct {
		name  string
		mods  ui.Modifiers
		key   ui.Key
		check func(*app, *ui.Tester) error
	}{
		{
			name: "HTTPS decryption", mods: ui.Cmd | ui.Shift, key: ui.KeyE,
			check: func(a *app, _ *ui.Tester) error {
				if !a.sslOpen {
					return errors.New("the HTTPS decryption domains dialog did not open")
				}
				return nil
			},
		},
		{
			name: "Map Local", mods: ui.Cmd | ui.Shift | ui.Alt, key: ui.KeyL,
			check: func(a *app, tt *ui.Tester) error {
				if !a.toolsOpen || a.toolsPage != "rules" {
					return errors.New("Map Local did not open Tools on Rules")
				}
				if !tt.HasText("Map Local") {
					return errors.New("the Rules page does not say it is filtered to Map Local")
				}
				return nil
			},
		},
		{
			name: "Map Remote", mods: ui.Cmd | ui.Shift | ui.Alt, key: ui.KeyR,
			check: func(a *app, tt *ui.Tester) error {
				if !a.toolsOpen || a.toolsPage != "rules" {
					return errors.New("Map Remote did not open Tools on Rules")
				}
				if !tt.HasText("Map Remote") {
					return errors.New("the Rules page does not say it is filtered to Map Remote")
				}
				return nil
			},
		},
		{
			name: "Breakpoints", mods: ui.Cmd | ui.Shift | ui.Alt, key: ui.KeyB,
			check: func(a *app, tt *ui.Tester) error {
				if !a.toolsOpen || a.toolsPage != "rules" {
					return errors.New("Breakpoints did not open Tools on Rules")
				}
				if !tt.HasText("Breakpoint") {
					return errors.New("the Rules page does not say it is filtered to Breakpoints")
				}
				return nil
			},
		},
		{
			name: "Network conditions", mods: ui.Cmd | ui.Shift, key: ui.KeyN,
			check: func(a *app, tt *ui.Tester) error {
				if !a.toolsOpen || a.toolsPage != "rules" {
					return errors.New("Network conditions did not open Tools on Rules")
				}
				if !tt.HasText("Network conditions") {
					return errors.New("the Rules page does not say it is filtered to Network conditions")
				}
				return nil
			},
		},
		{
			name: "Cookies", mods: ui.Cmd | ui.Shift | ui.Alt, key: ui.KeyC,
			check: func(a *app, _ *ui.Tester) error {
				if !a.cookieUI.open {
					return errors.New("the Cookies dialog did not open")
				}
				return nil
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			tt := newTester(t, a.view, 1280, 800)
			setLocale(t, tt, "en-US")
			tt.Frame()
			tt.Key(tc.mods, tc.key)
			tt.Frame()
			if err := tc.check(a, tt); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
		})
	}
}

// TestToolShortcutKeysAreUnique checks the keys the release gate adds and
// that every command's key, including an alternate, has one owner on this
// platform. On Linux and Windows Cmd and Ctrl are the same physical key, so
// the spellings are compared as the platform shows them.
func TestToolShortcutKeysAreUnique(t *testing.T) {
	for id, want := range toolShortcutKeys {
		if got := keybindingOf(id); got != want {
			t.Fatalf("%s has %q, want %q", id, got.String(), want.String())
		}
	}
	owners := make(map[string]string)
	check := func(id string, key shortcut) {
		if key.key == 0 {
			return
		}
		spelling := key.String()
		if previous, taken := owners[spelling]; taken && previous != id && !reciprocalShortcuts(previous, id) {
			t.Fatalf("%s and %s share %s", previous, id, spelling)
		}
		owners[spelling] = id
	}
	for _, cmd := range globalCommands().entries {
		check(cmd.id, cmd.key)
		check(cmd.id, cmd.altKey)
	}
	// Source actions carry keys of their own (Pin, Replay, Host profiles and
	// the selected-flow menu), so check the actions the window builds too.
	var walk func([]action)
	walk = func(actions []action) {
		for _, act := range actions {
			check(act.id, act.shortcut)
			check(act.id, act.altShortcut)
			walk(act.items)
		}
	}
	walk(workspaceApp().actions())
}

// reciprocalShortcuts are one control in two states: exactly one of the pair
// can run at a time, so they deliberately share a key.
func reciprocalShortcuts(a, b string) bool {
	return a == "capture.start" && b == "capture.stop" ||
		a == "capture.stop" && b == "capture.start" ||
		a == "inspector.detach" && b == "inspector.dock" ||
		a == "inspector.dock" && b == "inspector.detach"
}

// TestOpenDiffShortcutOpensTheSingleDiffTab covers Cmd/Ctrl+Shift+Y: it is
// the command palette's Open Diff, and opening it twice still leaves one tab.
func TestOpenDiffShortcutOpensTheSingleDiffTab(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	tt.Frame()
	if a.page != pageDiff || diffWorkspaceTabs(a.tabsGroup()) != 1 {
		t.Fatalf("page=%v tabs=%d, want one Diff workspace", a.page, diffWorkspaceTabs(a.tabsGroup()))
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	tt.Frame()
	if a.page != pageDiff || diffWorkspaceTabs(a.tabsGroup()) != 1 {
		t.Fatalf("second open: page=%v tabs=%d, want the same Diff workspace", a.page, diffWorkspaceTabs(a.tabsGroup()))
	}
}

// TestCompareInDiffPaletteCommandWithTwoRows covers the palette entry the
// Diff workspace's row menu already had: with two rows selected it runs the
// same openDiffTabPair path and opens the single Diff tab.
func TestCompareInDiffPaletteCommandWithTwoRows(t *testing.T) {
	a := workspaceApp()
	a.page = pageLive
	a.chosen.Add(a.flows[0].id)
	a.chosen.Add(a.flows[1].id)
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type(locales.CompareInDiff())
	tt.Frame()
	if !tt.HasText(locales.CompareInDiff()) {
		t.Fatalf("the palette has no Compare in Diff with two rows selected: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.page != pageDiff || diffWorkspaceTabs(a.tabsGroup()) != 1 {
		t.Fatalf("page=%v tabs=%d, want one Diff workspace", a.page, diffWorkspaceTabs(a.tabsGroup()))
	}
	if a.analysis.poolLeft == "" || a.analysis.poolRight == "" {
		t.Fatal("the Diff workspace has no pair to compare")
	}
}

// TestToolShortcutsShowInPaletteAndMenu keeps the visible key hints on the
// same bindings the window dispatches.
func TestToolShortcutsShowInPaletteAndMenu(t *testing.T) {
	a := workspaceApp()
	a.menu()
	actions := a.actions()
	for id, want := range toolShortcutKeys {
		if got := pick(actions, id).shortcut; got != want {
			t.Fatalf("palette %s has %q, want %q", id, got.String(), want.String())
		}
		// Open Diff is a palette entry, as requested; the six tools also
		// have a Tools menu item to show their keys.
		if id == "diff.open" {
			continue
		}
		item := a.workbench.menuItems[id]
		if item == nil {
			t.Fatalf("the Tools menu has no %s item", id)
		}
		if item.Accelerator != want.accelerator() {
			t.Fatalf("menu %s accelerator = %q, want %q", id, item.Accelerator, want.accelerator())
		}
	}
}

// TestSettingsCtrlFFocusesSearch checks the Settings tab owns the find key:
// it goes to the settings search, not the traffic search. The
// placeholder also keeps the existing @modified filter discoverable.
func TestSettingsCtrlFFocusesSearch(t *testing.T) {
	a := settingsTestApp()
	a.settingsOpen = true
	tt := newTester(t, a.view, 900, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if focusedName(tt) == locales.SettingsSearchLabel() {
		t.Fatal("the Settings search field already had the focus before the key")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if focusedName(tt) != locales.SettingsSearchLabel() {
		t.Fatalf("Cmd/Ctrl+F did not focus the Settings search: %v", tt.Texts())
	}
	if !strings.Contains(locales.SettingsSearchPlaceholder(), "@modified") {
		t.Fatalf("the Settings placeholder does not mention @modified: %q", locales.SettingsSearchPlaceholder())
	}
}

// focusedName is the accessible name of the element with the keyboard focus.
// Tester.Focused also matches anything inside the focused element, which the
// main window's own column is while nothing in it has asked for the focus.
func focusedName(tt *ui.Tester) string {
	for _, info := range tt.AccessAll() {
		if info.Focused {
			return info.Name
		}
	}
	return ""
}
