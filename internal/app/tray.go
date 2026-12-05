package app

import (
	"net"
	"runtime"
	"slices"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/traycat"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// trayUI is the icon in the menu bar (macOS), the notification area (Windows)
// or the AppIndicator (Linux), and the menu it shows. A platform without the
// tray library keeps tray nil: the app goes on with its window.
type trayUI struct {
	tray *mygo.Tray
	menu *mygo.Menu
	// build makes the menu. It is a field rather than a method call from
	// syncTray so that the app's settings registry, which reaches the system
	// proxy state, does not depend on the tray's Settings action.
	build func() *mygo.Menu
	// listen is the address the menu listed and lan the local addresses it
	// offered, so the menu is rebuilt only when one of them changes.
	listen string
	lan    []string
	// dock is the macOS Dock menu, the same two switches above the standard
	// items. buildDock is a field for the same reason build is: syncTray must
	// not reach keybindingOf through the menu's items. setDockMenu is nil
	// until the app is ready, so tests can refresh the menu without AppKit.
	dock        *mygo.Menu
	buildDock   func() *mygo.Menu
	setDockMenu func(*mygo.Menu)
}

// installTray adds the icon and its menu once the app is ready. On Linux,
// NewTray fails without libayatana-appindicator3; that costs the icon, never
// the app.
func (a *app) installTray() {
	a.installDockMenu()
	t := &a.tray
	t.build = a.trayMenu
	t.listen, t.lan = a.trayListen()
	t.menu = t.build()
	a.startTrayAnimation()
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             brand.Name,
		Icon:           a.trayIcon(traycat.Frame{Closed: true}),
		IconIsTemplate: true,
		ToolTip:        brand.DisplayName,
		Menu:           t.menu,
	})
	if err != nil {
		applog.For("app").Warn("tray icon unavailable", "err", err)
		return
	}
	t.tray = tray
	// macOS tints a template anyway; Windows and Linux keep stills in ink
	// that follows the bar.
	tray.OnAppearanceChange(func() { a.tickTray(a.trayNow()) })
	a.syncTray(false)
}

// trayMenu is the icon's menu: the window, the two switches this app owns, the
// address each client and device can use, and leaving.
func (a *app) trayMenu() *mygo.Menu {
	addr, lan := a.trayListen()
	// The accelerators are the ones the app menu shows for the same commands:
	// nothing here spells a shortcut itself.
	settingsKey := keybindingOf("app.settings").accelerator()
	quitKey := ""
	if a.workbench.menuQuit != nil {
		quitKey = a.workbench.menuQuit.Accelerator
	}
	record, systemProxy := a.switchItems()
	items := []*mygo.MenuItem{
		{ID: "tray.show", Label: locales.TrayShow(), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showWindow()
		}},
	}
	if found := a.foundUpdate; found != nil {
		items = append(items, &mygo.MenuItem{ID: "tray.update", Label: locales.TrayUpdateAvailable(found.version), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.chooseUpdate()
		}})
	}
	items = append(items,
		mygo.Separator(),
		record,
		systemProxy,
		mygo.Separator(),
		&mygo.MenuItem{ID: "tray.listen", Label: trayListenLabel(addr), Disabled: addr == "", Submenu: trayAddresses(addr, lan)},
		mygo.Separator(),
		&mygo.MenuItem{ID: "tray.settings", Label: locales.Settings2(), Accelerator: settingsKey, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.openSettings(-1)
		}},
		&mygo.MenuItem{ID: "tray.quit", Label: locales.TrayQuit(), Accelerator: quitKey, Click: func(*mygo.MenuItem, *mygo.Window) {
			// The native quit: OnBeforeQuit still runs the lifecycle, so a
			// system proxy that cannot be released still refuses to quit.
			a.quit()
		}},
	)
	return mygo.NewMenu(items)
}

// switchItems builds the two switches the tray and the macOS Dock menu share.
// Each menu needs items of its own, but one function owns their labels,
// accelerators and handlers, so the two menus cannot drift apart.
func (a *app) switchItems() (record, systemProxy *mygo.MenuItem) {
	recordKey := keybindingOf("capture.recording").accelerator()
	record = &mygo.MenuItem{ID: "tray.record", Type: mygo.MenuItemCheckbox, Label: locales.TrayRecordTraffic(), Accelerator: recordKey, Click: func(item *mygo.MenuItem, _ *mygo.Window) {
		// A checkbox toggles Checked before Click: the item carries the
		// choice.
		a.setRecordingPaused(!item.Checked)
	}}
	systemProxy = &mygo.MenuItem{ID: "tray.system-proxy", Type: mygo.MenuItemCheckbox, Label: locales.SystemProxy(), Click: func(item *mygo.MenuItem, _ *mygo.Window) {
		a.setSystemProxy(item.Checked)
	}}
	return record, systemProxy
}

// dockMenu is the Dock icon's menu on macOS: the same two switches, nothing
// else. macOS adds Show, Quit and the window list itself.
func (a *app) dockMenu() *mygo.Menu {
	record, systemProxy := a.switchItems()
	return mygo.NewMenu([]*mygo.MenuItem{record, systemProxy})
}

// installDockMenu gives the Dock icon its menu once the app is ready on macOS.
// Later syncs update its switches with the tray's, and rebuild it when the
// tray's labels change.
func (a *app) installDockMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	t := &a.tray
	t.buildDock = a.dockMenu
	t.setDockMenu = func(m *mygo.Menu) { mygo.App.Dock.SetMenu(m) }
	t.dock = t.buildDock()
	a.syncSwitches(t.dock, a.captureRunning())
	t.setDockMenu(t.dock)
}

// captureRunning reports whether the listener accepts traffic.
func (a *app) captureRunning() bool {
	return a.srv != nil && a.srv.Running()
}

// trayListen is the address the proxy listens on and this computer's LAN
// addresses, which a device or another app may use.
func (a *app) trayListen() (string, []string) {
	return a.systemProxyTarget(), deviceIPs()
}

// trayListenLabel names the address, or says there is none when capture could
// not be set up.
func trayListenLabel(addr string) string {
	if addr == "" {
		return locales.TrayNotListening()
	}
	return locales.ListeningOnAddress(addr)
}

// trayAddresses copies the loopback address clients on this computer use, and
// the address one per LAN interface for devices. Each item carries its own
// address: nothing reads the app's state after the menu was built.
func trayAddresses(addr string, lan []string) []*mygo.MenuItem {
	copyText := func(value string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { mygo.Clipboard.WriteText(value) }
	}
	items := []*mygo.MenuItem{{
		ID: "tray.copy-address", Label: locales.TrayCopyAddress(), Disabled: addr == "", Click: copyText(addr),
	}}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || len(lan) == 0 {
		return items
	}
	items = append(items, mygo.Separator())
	for _, ip := range lan {
		address := net.JoinHostPort(ip, port)
		items = append(items, &mygo.MenuItem{ID: "tray.lan." + address, Label: address, Click: copyText(address)})
	}
	return items
}

// syncTray makes the menu show the app as it is: recording, the system proxy
// and the address it listens on. It runs from the functions that own that
// state, not from each caller, so a new way to change it cannot leave the menu
// stale. rebuild makes a menu again, as a different address or network needs.
func (a *app) syncTray(rebuild bool) {
	t := &a.tray
	running := a.captureRunning()
	// The Dock menu is the same two switches in another place. It is rebuilt
	// when the tray's labels are, and its items take the same state in this
	// one pass, so the Dock and the tray never disagree.
	if t.dock != nil {
		if rebuild {
			t.dock = t.buildDock()
			if t.setDockMenu != nil {
				t.setDockMenu(t.dock)
			}
		}
		a.syncSwitches(t.dock, running)
	}
	if t.tray == nil {
		return
	}
	if addr, lan := a.trayListen(); rebuild || addr != t.listen || !slices.Equal(lan, t.lan) {
		t.listen, t.lan = addr, lan
		t.menu = t.build()
		t.tray.SetMenu(t.menu)
	}
	a.syncSwitches(t.menu, running)
	if item := t.menu.ItemByID("tray.listen"); item != nil {
		item.SetLabel(trayListenLabel(t.listen))
		item.SetEnabled(t.listen != "")
	}
	a.updateTrayAnimation()
}

// syncSwitches applies the recording and system proxy state to a menu's two
// switches. The tray and the Dock menu both come through here.
func (a *app) syncSwitches(menu *mygo.Menu, running bool) {
	if menu == nil {
		return
	}
	s := &a.systemProxy
	if item := menu.ItemByID("tray.record"); item != nil {
		item.SetChecked(running && !a.recordingPaused)
		item.SetEnabled(running)
		item.SetSubtitle(trayStoppedHint(running))
	}
	if item := menu.ItemByID("tray.system-proxy"); item != nil {
		checked, reason := a.traySystemProxy()
		if !running && reason == "" {
			reason = locales.StartCaptureFirst()
		}
		item.SetChecked(checked)
		item.SetSubtitle(reason)
		// As in Settings, a stopped capture has no live port to point the
		// machine at.
		item.SetEnabled(running && !s.checking && !s.applying && !a.quitting())
	}
}

// trayStoppedHint explains a switch that cannot be used while capture is stopped.
func trayStoppedHint(running bool) string {
	if running {
		return ""
	}
	return locales.StartCaptureFirst()
}

// traySystemProxy is the System proxy item's check and, when this app took the
// proxy over but the machine no longer uses it, why: another app, an automatic
// script, a failed write or a read that never finished.
func (a *app) traySystemProxy() (checked bool, reason string) {
	s := &a.systemProxy
	checked = s.owned() && s.checked && s.writeErr == nil && s.check.Status == system.ProxyMatches
	if checked || !s.owned() {
		return checked, ""
	}
	switch {
	case s.applying:
		reason = locales.ApplyingToTheOs()
	case s.writeErr != nil:
		reason = locales.ChangeFailed()
	case !s.checked:
		reason = locales.NotCheckedYet()
	case s.check.Status == system.ProxyAutomatic:
		reason = locales.AutomaticConfigurationTakesPrecedence()
	case s.check.Status == system.ProxyOff:
		reason = locales.NoSystemProxyIsSet()
	case s.check.Status == system.ProxyUnknown:
		reason = locales.CouldNotReadOsSettings()
	default:
		reason = locales.PointsAtAnotherProxy()
	}
	return false, reason
}

// showWindow brings the main window back from the Dock or the tray; capture
// and the system proxy never stopped while it was hidden.
func (a *app) showWindow() {
	if a.win == nil {
		return
	}
	a.win.Restore()
	a.win.Show()
	a.win.Focus()
	// The tray's verdict may have gone stale while the window was away.
	a.checkSystemProxy(false)
}

// hideWindow puts the window away on macOS, where closing it keeps the app
// capturing from the menu bar.
func (a *app) hideWindow() {
	if a.win == nil {
		return
	}
	a.win.Hide()
	// The tray is the only surface now; its verdict should be current.
	a.checkSystemProxy(false)
}
