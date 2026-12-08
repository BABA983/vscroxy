package app

// Kept regressions for the 0.1.0 keyboard, screen reader and zoom gates: the
// Settings search is one focus stop with its results, Escape on an empty query
// leaves Settings, the collection's Run command has a palette entry, and the
// zoom commands persist and leave the request editor usable at 200%.

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestSettingsTabClosesWithCloseNotEscape: Settings is a tab, so Cmd/Ctrl+W
// closes it as it closes any tab, while Escape on an empty search leaves it
// open, as VS Code's settings editor does.
func TestSettingsTabClosesWithCloseNotEscape(t *testing.T) {
	a := settingsTestApp()
	tt := newTester(t, a.view, 900, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	a.openSettings(0)
	step(tt)
	if a.page != pageSettings || a.tabsGroup().indexOf(settingsTabID()) < 0 {
		t.Fatalf("Settings did not open as a tab: page %v", a.page)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.settingsOpen || a.page != pageSettings {
		t.Fatal("Escape on an empty search closed the Settings tab")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if a.settingsOpen || a.tabsGroup().indexOf(settingsTabID()) >= 0 || a.page == pageSettings {
		t.Fatalf("Cmd/Ctrl+W left the Settings tab open: page %v", a.page)
	}
}

// TestSettingsSearchResultEnterRevealsSetting covers row 9: Down moves from
// the search field into its results, and Enter reveals the setting they name.
func TestSettingsSearchResultEnterRevealsSetting(t *testing.T) {
	a := settingsTestApp()
	tt := newTester(t, a.view, 900, 900)
	setLocale(t, tt, "en-US")
	tt.Frame()
	a.openSettings(0) // focuses the search
	a.settingsQuery = "proxy.port"
	step(tt)
	if !tt.HasText(locales.SettingsSettingID("proxy.port")) {
		t.Fatalf("the proxy.port result is missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if focusedName(tt) != locales.ProxyPort() {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.settingsQuery != "" {
		t.Fatalf("Enter on the result left the search query %q", a.settingsQuery)
	}
	if a.settingsChoice != "1" {
		t.Fatalf("Enter on the result chose %q, want the Proxy category", a.settingsChoice)
	}
}

// TestCollectionRunCommandOpensRunnerForSelectedCollection covers row 9: the
// collection tree's Run… has a command, so the Runner is reachable from the
// palette without tabbing to the tree.
func TestCollectionRunCommandOpensRunnerForSelectedCollection(t *testing.T) {
	a := workspaceApp()
	a.openSaved(a.requests[0].key()) // Workspace/API
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type(locales.RunCollection())
	tt.Frame()
	if !tt.HasText(locales.RunCollection()) {
		t.Fatalf("the palette has no %q command: %v", locales.RunCollection(), tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.runner.open {
		t.Fatal("collection.run did not open the Runner")
	}
	if a.runner.collection != "Workspace" {
		t.Fatalf("the Runner opened on %q, want the selected collection Workspace", a.runner.collection)
	}
}

// TestZoomCommandsPersist covers row 11: Zoom In steps a level and writes it to
// the settings file, and Actual Size returns to 100%.
func TestZoomCommandsPersist(t *testing.T) {
	a := workspaceApp()
	dir := t.TempDir()
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.backupDir = dir
	a.saved = a.currentSettings()
	// The window's zoom is read from the window after each command: the view
	// runs once, so a value read in it would keep the level it opened at.
	var ctx *ui.Context
	tt := newTester(t, func() { ctx = ui.Current(); a.view() }, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	if got := ctx.Zoom(); got != 1.1 {
		t.Fatalf("Ctrl+= left zoom at %v, want 1.1", got)
	}
	data, err := os.ReadFile(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("settings are not JSON: %v\n%s", err, data)
	}
	if saved["zoom"] != 1.1 {
		t.Fatalf("settings kept zoom %v, want 1.1: %s", saved["zoom"], data)
	}
	loaded, err := loadSettings(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Zoom != 1.1 {
		t.Fatalf("reloaded zoom = %v, want 1.1", loaded.Zoom)
	}
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if got := ctx.Zoom(); got != 1 {
		t.Fatalf("Ctrl+0 left zoom at %v, want 1", got)
	}
}

// TestRequestEditorKeepsItsHeightAt200Percent covers row 11: at 200% in a
// 1280x800 window a captured request's detail scrolls, and the request editor
// keeps a table's worth of height instead of collapsing to its tab row.
func TestRequestEditorKeepsItsHeightAt200Percent(t *testing.T) {
	a := workspaceApp()
	if d := a.editCapture(a.flows[0]); d == nil {
		t.Fatal("the captured request did not open")
	}
	a.inspect.tab[0] = composeTabHeaders
	var ctx *ui.Context
	tt := newTester(t, func() { ctx = ui.Current(); a.view() }, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.SetZoom(2)
	tt.Frame()
	tt.Frame()
	if got := ctx.Zoom(); got != 2 {
		t.Fatalf("the tester is at zoom %v, want 2", got)
	}
	if h := a.editorReqPane.Bounds().H; h < requestPaneMinHeight {
		t.Fatalf("the request editor is %.0f DIPs high at 200%%, want at least %d", h, requestPaneMinHeight)
	}
}
