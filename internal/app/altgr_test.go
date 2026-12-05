package app

// AltGr is Control+Alt on Windows, so a Polish layout typing Ł with
// AltGr+Shift+L must not fire Map Local. The Tester uses the host platform; the
// pure test below pins the Windows decision where this Linux orb cannot.

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestAltGrChordBelongsToTextOnWindows is the Windows-only guard: Ctrl+Alt+
// Shift+L and C are typing when a field or editor takes text, while
// Linux/macOS keep their ordinary shortcut behavior.
func TestAltGrChordBelongsToTextOnWindows(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyL, ui.KeyC} {
		chord := shortcut{ui.Ctrl | ui.Alt | ui.Shift, key}
		if !textOwnsShortcut(action{}, chord, true, "windows") {
			t.Fatalf("Windows AltGr %v was not left to the focused text input", key)
		}
		if textOwnsShortcut(action{}, chord, false, "windows") {
			t.Fatalf("Windows AltGr %v was withheld without a text focus", key)
		}
		if textOwnsShortcut(action{}, chord, true, "linux") || textOwnsShortcut(action{}, chord, true, "darwin") {
			t.Fatalf("AltGr guard changed %v outside Windows", key)
		}
	}
	if textOwnsShortcut(action{}, shortcut{ui.Ctrl | ui.Shift, ui.KeyL}, true, "windows") {
		t.Fatal("a Ctrl+Shift chord was mistaken for AltGr")
	}
}

// TestAltGrChordWithURLFocusUsesTheHostPlatform checks the same key through
// the Tester. Linux keeps the shortcut; Windows must leave the key to the
// focused URL field instead of opening Rules.
func TestAltGrChordWithURLFocusUsesTheHostPlatform(t *testing.T) {
	a := workspaceApp()
	d := openCleanTab(a, "Request", "https://example.test/")
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	d.urlInput.Focus()
	tt.Frame()
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Alt|ui.Shift, ui.KeyL)
	tt.Frame()
	switch runtime.GOOS {
	case "windows":
		if a.toolsOpen && a.toolsPage == "rules" {
			t.Fatal("AltGr+Shift+L opened Map Local instead of typing in the URL field")
		}
	case "linux":
		if !a.toolsOpen || a.toolsPage != "rules" {
			t.Fatal("Ctrl+Alt+Shift+L stopped opening Map Local on Linux")
		}
	}
}
