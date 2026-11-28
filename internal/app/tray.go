package app

import (
	"net"
	"slices"

	"github.com/baba983/vscroxy/internal/applog"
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
}

// installTray adds the icon and its menu once the app is ready. On Linux,
// NewTray fails without libayatana-appindicator3; that costs the icon, never
// the app.
func (a *app) installTray() {
	t := &a.tray
	t.build = a.trayMenu
	t.listen, t.lan = a.trayListen()
	t.menu = t.build()
	a.startTrayAnimation()
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "vscroxy",
		Icon:           a.trayIcon(traycat.Frame{Closed: true}),
		IconIsTemplate: true,
		ToolTip:        "vscroxy",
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
	// nothing here spells a shortcut itself. Show and System proxy have no
	// command of their own, so they stay without one.
	recordKey := keybindingOf("capture.recording").accelerator()
	settingsKey := keybindingOf("app.settings").accelerator()
	quitKey := ""
	if a.workbench.menuQuit != nil {
		quitKey = a.workbench.menuQuit.Accelerator
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{ID: "tray.show", Label: locales.TrayShow(), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showWindow()
		}},
		mygo.Separator(),
		{ID: "tray.record", Type: mygo.MenuItemCheckbox, Label: locales.TrayRecordTraffic(), Accelerator: recordKey, Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			// A checkbox toggles Checked before Click: the item carries
			// the choice.
			a.setRecordingPaused(!item.Checked)
		}},
		{ID: "tray.system-proxy", Type: mygo.MenuItemCheckbox, Label: locales.SystemProxy(), Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			a.setSystemProxy(item.Checked)
		}},
		mygo.Separator(),
		{ID: "tray.listen", Label: trayListenLabel(addr), Disabled: addr == "", Submenu: trayAddresses(addr, lan)},
		mygo.Separator(),
		{ID: "tray.settings", Label: locales.Settings2(), Accelerator: settingsKey, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.openSettings(-1)
		}},
		{ID: "tray.quit", Label: locales.TrayQuit(), Accelerator: quitKey, Click: func(*mygo.MenuItem, *mygo.Window) {
			// The native quit: OnBeforeQuit still runs the lifecycle, so a
			// system proxy that cannot be released still refuses to quit.
			a.quit()
		}},
	})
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
	if t.tray == nil {
		return
	}
	if addr, lan := a.trayListen(); rebuild || addr != t.listen || !slices.Equal(lan, t.lan) {
		t.listen, t.lan = addr, lan
		t.menu = t.build()
		t.tray.SetMenu(t.menu)
	}
	running := a.srv != nil && a.srv.Running()
	s := &a.systemProxy
	if item := t.menu.ItemByID("tray.record"); item != nil {
		item.SetChecked(running && !a.recordingPaused)
		item.SetEnabled(running)
		item.SetSubtitle(trayStoppedHint(running))
	}
	if item := t.menu.ItemByID("tray.system-proxy"); item != nil {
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
	if item := t.menu.ItemByID("tray.listen"); item != nil {
		item.SetLabel(trayListenLabel(t.listen))
		item.SetEnabled(t.listen != "")
	}
	a.updateTrayAnimation()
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
