package app

import (
	"runtime"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// menu uses the platform menu bar, including standard text-editing commands.
func (a *app) menu() *mygo.Menu {
	a.workbench.menuItems = make(map[string]*mygo.MenuItem)
	command := func(id, label string) *mygo.MenuItem {
		item := &mygo.MenuItem{ID: id, Label: label, Disabled: true, Click: func(_ *mygo.MenuItem, w *mygo.Window) {
			// The menu's shortcuts come before the content's: a tool in the
			// Settings tab runs the commands it has itself.
			if a.page == pageSettings && a.toolsOpen {
				a.toolsMenuAction = id
				a.invalidateTools()
				return
			}
			a.workbench.menuAction = id
			a.invalidate()
		}}
		item.Accelerator = keybindingOf(id).accelerator()
		a.workbench.menuItems[id] = item
		return item
	}
	preferences := command("app.settings", locales.Settings2())
	checkUpdates := command("app.checkForUpdates", locales.CheckForUpdatesNow())
	// One Quit item for the app or File menu, prepared with the role's
	// platform accelerator; the tray reads it for its own Quit.
	quit := &mygo.MenuItem{Role: mygo.RoleQuit}
	file := &mygo.MenuItem{Label: locales.File(), Submenu: []*mygo.MenuItem{
		command("request.new", locales.NewRequest()),
		command("request.import-curl", locales.ImportCurl()),
		command("collection.import-folder", locales.ImportCollectionFolder()),
		command("capture.import-session", locales.ImportCaptureSession()),
		command("capture.import-proxyman-folder", locales.ImportProxymanLogFolder()),
		command("capture.import-har", locales.ImportHar()),
		command("capture.export-har", locales.ExportHar()),
		command("capture.stop", locales.StopCapture()),
		command("capture.start", locales.StartCapture()),
		mygo.Separator(),
		command("request.save", locales.SaveRequest()),
		command("library.move", locales.MoveToEllipsis()),
		command("request.close", locales.CloseRequest()),
		command("request.close-others", locales.CloseOtherRequests()),
		command("request.close-saved", locales.CloseSavedRequests()),
		command("request.reopen-closed", locales.ReopenClosedRequest()),
		mygo.Separator(),
		{Role: mygo.RoleClose, Label: locales.CloseWindow(), Accelerator: "CmdOrCtrl+Shift+W"},
	}}
	var items []*mygo.MenuItem
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout}, checkUpdates, mygo.Separator(), preferences, mygo.Separator(),
			{Role: mygo.RoleServices}, mygo.Separator(),
			{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide},
			mygo.Separator(), quit,
		}})
	} else {
		file.Submenu = append(file.Submenu, preferences, checkUpdates, mygo.Separator(), quit)
	}
	var copyFormats []*mygo.MenuItem
	for _, format := range requestCopyFormats[1:] {
		copyFormats = append(copyFormats, command(format.id, format.label()))
	}
	copyFormats = append(copyFormats, command("flow.copy-markdown", locales.MarkdownTable()), command("flow.copy-csv", "CSV"),
		command("flow.copy-raw", locales.RawHttp()), command("flow.copy-har", locales.HarSanitized()), command("flow.copy-har-raw", locales.HarWithSensitiveData()))
	var markItems []*mygo.MenuItem
	for _, swatch := range uikit.MarkColors {
		markItems = append(markItems, command("flow.mark-"+strings.ToLower(swatch.Name), optionLabel(swatch.Name)))
	}
	markItems = append(markItems, command("flow.mark-none", locales.None()), mygo.Separator(),
		command("flow.mark-strike", locales.Strikethrough()), command("flow.mark-note", locales.NoteEllipsis()))
	items = append(items, file, &mygo.MenuItem{Role: mygo.RoleEditMenu}, &mygo.MenuItem{Label: locales.Request(), Submenu: []*mygo.MenuItem{
		command("flow.edit", locales.EditRequest()),
		command("request.duplicate", locales.DuplicateAsNewRequest()),
		command("flow.replay", locales.Replay()),
		command("flow.replay-advanced", locales.AdvancedReplay()),
		command("flow.copy-url", locales.CopyUrl()),
		command("flow.copy-curl", locales.CopyAsCurl()),
		command("request.export-http", locales.ExportAsHttp()),
		{Label: locales.CopyAs(), Submenu: copyFormats},
		mygo.Separator(),
		command("flow.pin", locales.PinToTheTop()),
		{Label: locales.Mark(), Submenu: markItems},
		mygo.Separator(),
		command("request.send", locales.SendRequest()),
		command("request.send-download", locales.SendAndDownload()),
		command("request.compare-source", locales.CompareWithSource()),
		mygo.Separator(),
		command("compare.select", locales.SelectForCompare()),
		command("compare.with-selected", locales.CompareWithSelected()),
		command("compare.two", locales.Compare()),
	}}, &mygo.MenuItem{Label: locales.Tools(), Submenu: []*mygo.MenuItem{
		command("https.decryption", locales.HttpsDecryption()),
		mygo.Separator(),
		command("rules.map-local", locales.MapLocalRules()),
		command("rules.map-remote", locales.MapRemoteRules()),
		command("rules.breakpoints", locales.BreakpointRules()),
		command("rules.network-conditions", locales.NetworkConditionsRules()),
		mygo.Separator(),
		command("cookies.manage", locales.ManageCookies()),
		mygo.Separator(),
		command("tools.rules", locales.ManageDebuggingRules()),
	}}, &mygo.MenuItem{Label: locales.View(), Submenu: []*mygo.MenuItem{
		command("go.live", locales.LiveTraffic()),
		command("go.collections", locales.Collections()),
		command("go.sessions", locales.Sessions()),
		mygo.Separator(),
		command("navigation.back", locales.GoBack()),
		command("navigation.forward", locales.GoForward()),
		mygo.Separator(),
		command("view.layout-right", locales.SideBySideLayout()),
		command("view.layout-bottom", locales.StackedLayout()),
		command("view.sidebar", locales.ToggleSidebar()),
		mygo.Separator(),
		command("view.zoom-in", locales.ZoomIn()),
		command("view.zoom-out", locales.ZoomOut()),
		command("view.zoom-reset", locales.ActualSize()),
		mygo.Separator(),
		command("app.palette", locales.Commands()),
		command("search.focus", locales.SearchEverywhere()),
		command("view.console", locales.Console()),
		command("view.search", locales.FindSearchTraffic()),
		command("view.primary", locales.FocusRequestListUrl()),
		command("view.focus-inspector", locales.FocusInspectorBackToList()),
		command("request.next-tab", locales.NextOpenRequest()),
		command("request.previous-tab", locales.PreviousOpenRequest()),
		command("request.switch-mru-next", locales.NextRecentlyUsedRequest()),
		command("request.switch-mru-previous", locales.PreviousRecentlyUsedRequest()),
		mygo.Separator(), {Role: mygo.RoleToggleFullScreen},
	}}, &mygo.MenuItem{Label: locales.Help(), Submenu: []*mygo.MenuItem{
		command("app.shortcuts", locales.KeyboardShortcuts()),
		mygo.Separator(),
		command("help.report-issue", locales.ReportIssue()),
		mygo.Separator(),
		command("app.open-data-folder", locales.OpenDataFolder()),
		command("app.open-backup-folder", locales.OpenBackupFolder()),
		command("network.reset-system-proxy", locales.ResetSystemProxy()),
		command("app.factory-reset", locales.FactoryResetEllipsis()),
	}}, &mygo.MenuItem{Role: mygo.RoleWindowMenu})
	menu := mygo.NewMenu(items)
	a.workbench.menuQuit = quit
	return menu
}
