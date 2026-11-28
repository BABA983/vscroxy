package app

import (
	"runtime"
	"testing"
)

// TestTrayMenuShortcutsMatchTheAppMenu keeps one spelling of each shortcut:
// the tray reads the command's keybinding and the app menu's Quit role, so a
// rebound key or a platform's own quit accelerator changes both menus.
func TestTrayMenuShortcutsMatchTheAppMenu(t *testing.T) {
	a := workspaceApp()
	a.menu()
	tray := a.trayMenu()
	settings := keybindingOf("app.settings").accelerator()
	if settings == "" {
		t.Fatal("app.settings has no accelerator to show")
	}
	if item := a.workbench.menuItems["app.settings"]; item == nil || item.Accelerator != settings {
		t.Fatalf("app menu Settings accelerator = %+v, want %q", item, settings)
	}
	if a.workbench.menuQuit == nil {
		t.Fatal("app menu has no Quit item")
	}
	if runtime.GOOS != "windows" && a.workbench.menuQuit.Accelerator == "" {
		t.Fatal("the app menu's Quit role has no accelerator")
	}
	for _, want := range []struct {
		id, accelerator string
	}{
		{"tray.record", keybindingOf("capture.recording").accelerator()},
		{"tray.settings", settings},
		{"tray.quit", a.workbench.menuQuit.Accelerator},
		{"tray.show", ""},
		{"tray.system-proxy", ""},
	} {
		item := tray.ItemByID(want.id)
		if item == nil {
			t.Fatalf("tray has no %s item", want.id)
		}
		if item.Accelerator != want.accelerator {
			t.Fatalf("%s accelerator = %q, want %q", want.id, item.Accelerator, want.accelerator)
		}
	}
}
