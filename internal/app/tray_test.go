package app

import (
	"runtime"
	"testing"

	"github.com/baba983/vscroxy/internal/system"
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

// TestDockMenuSwitchesFollowCaptureState keeps the Dock menu's two checkboxes
// on the same builder and the same sync pass as the tray: AppKit is not needed
// to see what the menu would show.
func TestDockMenuSwitchesFollowCaptureState(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.tray.buildDock = a.dockMenu
	a.tray.dock = a.tray.buildDock()
	a.syncTray(false)

	dock := a.tray.dock
	if dock == nil || len(dock.Items()) != 2 {
		t.Fatalf("dock menu = %+v, want only the two switches", dock)
	}
	record := dock.ItemByID("tray.record")
	systemProxy := dock.ItemByID("tray.system-proxy")
	if record == nil || systemProxy == nil {
		t.Fatalf("dock menu items = %+v", dock.Items())
	}
	tray := a.trayMenu()
	if want := tray.ItemByID("tray.record"); record.Label != want.Label || record.Accelerator != want.Accelerator {
		t.Fatalf("dock record = %+v, want the tray's %+v", record, want)
	}
	if want := tray.ItemByID("tray.system-proxy"); systemProxy.Label != want.Label {
		t.Fatalf("dock system proxy = %+v, want the tray's %+v", systemProxy, want)
	}
	if !record.Checked {
		t.Fatal("recording is running, but the Dock menu is unchecked")
	}
	a.setRecordingPaused(true)
	if a.tray.dock.ItemByID("tray.record").Checked {
		t.Fatal("recording is paused, but the Dock menu is checked")
	}
	a.setRecordingPaused(false)
	if !a.tray.dock.ItemByID("tray.record").Checked {
		t.Fatal("recording resumed, but the Dock menu is unchecked")
	}

	a.systemProxy.mu.Lock()
	a.systemProxy.ownedTarget = a.systemProxyTarget()
	a.systemProxy.ownedNow.Store(true)
	a.systemProxy.mu.Unlock()
	a.systemProxy.checked = true
	a.systemProxy.check = system.ProxyCheck{Status: system.ProxyMatches}
	a.syncTray(false)
	if !a.tray.dock.ItemByID("tray.system-proxy").Checked {
		t.Fatal("the system proxy is on, but the Dock menu is unchecked")
	}
	a.systemProxy.checked = false
	a.syncTray(false)
	if a.tray.dock.ItemByID("tray.system-proxy").Checked {
		t.Fatal("the system proxy is off, but the Dock menu is checked")
	}
}
