package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Icons are outline glyphs from one set, always sized by the place that uses
// them, so the whole app shares one drawing weight.
var (
	// Icons come from the Lucide set pinned by onevra, so the whole app draws
	// one stroke family instead of hand-traced paths.
	captureIcon       = lucide.Activity()
	requestIcon       = lucide.SquarePen()
	plusIcon          = lucide.Plus()
	cookieIcon        = lucide.Cookie()
	sideLayoutIcon    = lucide.Columns2()
	stackedLayoutIcon = lucide.Rows2()
	detachIcon        = lucide.PanelRightOpen()
	lockIcon          = lucide.Lock()
	settingsIcon      = lucide.Settings()
	trafficIcon       = lucide.LayoutList()
	overviewIcon      = lucide.ChartColumn()
	pinIcon           = lucide.Pin()
	filterIcon        = lucide.Funnel()
	breakIcon         = lucide.CirclePause()
	followIcon        = lucide.ListEnd()
	clearIcon         = lucide.Trash()
	clockIcon         = lucide.Clock()
	backIcon          = lucide.ArrowLeft()
	searchIcon        = lucide.Search()
	collectionsIcon   = lucide.Library()
	sidebarOpenIcon   = lucide.PanelLeftOpen()
	sidebarCloseIcon  = lucide.PanelLeftClose()
	rightOpenIcon     = lucide.PanelRightOpen()
	rightCloseIcon    = lucide.PanelRightClose()
	layersIcon        = lucide.Layers()
	appIcon           = lucide.AppWindow()
	globeIcon         = lucide.Globe()
	closeIcon         = lucide.X()
	sendHistoryIcon   = lucide.RotateCcwClock()
	sendIcon          = lucide.Send()
	errorIcon         = lucide.CircleAlert()
	fileInputIcon     = lucide.FileInput()
	copyIcon          = lucide.Copy()
	formatIcon        = lucide.Braces()
	eyeIcon           = lucide.Eye()
	chevronIcon       = lucide.ChevronDown()
	statusMoreIcon    = lucide.ChevronRight()
	pauseIcon         = lucide.Pause()
	resumeIcon        = lucide.Play()
	exampleIcon       = lucide.BookmarkPlus()
	toolsIcon         = lucide.Wrench()
	networkIcon       = lucide.Gauge()
	cacheIcon         = lucide.ArchiveX()
	upstreamIcon      = lucide.Network()
	successIcon       = lucide.CircleCheck()
	checkIcon         = lucide.Check()
	warningIcon       = lucide.TriangleAlert()
	hintIcon          = lucide.Lightbulb()
	saveIcon          = lucide.Save()
	persistIcon       = lucide.ArrowUpToLine()
	resetIcon         = lucide.Undo2()
)

// openSettings shows Settings on a category, or the last one for a negative
// tab: as a tab of the main window, as VS Code opens its settings editor.
func (a *app) openSettings(tab int) {
	if tab >= 0 {
		a.settingsTab = tab
	}
	if a.toolsOpen {
		a.closeTools()
	}
	a.settingsChoice = strconv.Itoa(a.settingsTab)
	switch a.settingsTab {
	case 1:
		// Let the panel start the entry check, even when the tab is already
		// open. Starting here too races with its first build.
		a.systemProxy.shown = false
	case 2:
		a.checkCertificate(false)
	case 7:
		a.resetAgentSkill()
	}
	a.showSettings()
}

// showSettings opens or activates the Settings tab, which holds the settings
// and the debugging tools, on whatever settingsChoice names.
func (a *app) showSettings() {
	if !a.settingsOpen {
		a.upstreamUI.loaded = false
	}
	// Starting at login is the OS's own state, not ours: read it again each
	// time Settings opens so a change in System Settings shows here. A headless
	// tester has no main loop the OS call can return on.
	if a.win != nil {
		a.openAtLogin = mygo.App.OpenAtLogin()
	}
	a.refreshCLIInstall()
	if !a.toolsOpen && a.tabsGroup().indexOf(settingsTabID()) < 0 {
		// A new Settings tab starts in its search, as VS Code's does; a
		// tool opens on its own list and editor instead.
		a.settingsFocusSearch++
	}
	a.settingsOpen = true
	a.openPageTab(pageSettings, tabOpen{})
}

// settingsTabID is the one Settings tab's identity.
func settingsTabID() tabID { return tabID{kind: pageSettings, key: "settings"} }

// closeSettings closes the Settings tab; whatever Tools had unsaved is
// discarded on the way out (settingsClosed).
func (a *app) closeSettings() {
	if !a.closeTab(settingsTabID(), false) {
		a.settingsClosed()
	}
}

// settingsClosed forgets what the Settings tab held once it is gone.
func (a *app) settingsClosed() {
	a.settingsOpen = false
	a.systemProxy.shown = false
	if a.toolsOpen {
		a.closeTools()
	}
}

// settingsPage is the Settings tab: the search field above the categories
// and their content, as VS Code's settings editor.
func (a *app) settingsPage(t *ui.Theme) {
	// Window keys, as the tab is front wherever the focus is: Find goes to
	// the settings search, not the traffic search, and Close closes the tab.
	c := ui.Current()
	// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
	c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() { a.settingsFocusSearch++ })
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, a.closeSettings)
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(t.Background)).Label(locales.Settings()).Children(func() {
		a.settingsContent(t, !a.windowBehind, nil, true)
	})
	a.systemProxy.shown = !a.toolsOpen && a.settingsTab == 1
}

// chooseSettingsCategory shows a settings category ("0" to "7") or a tool's
// page by its id. Leaving a tool forgets its unsaved new-rule draft, as
// closing Tools did.
func (a *app) chooseSettingsCategory(id string) {
	a.settingsChoice = id
	if tab, err := strconv.Atoi(id); err == nil {
		if a.toolsOpen {
			a.closeTools()
		}
		a.settingsTab = tab
		switch tab {
		case 2:
			a.checkCertificate(false)
		case 7:
			a.resetAgentSkill()
		}
		return
	}
	a.profiles.menuOpen = false
	if id == "rules" {
		a.ruleUI.filter = ruleFilterAll
		if !a.ruleUI.open && len(a.rules) > 0 {
			a.editRule(0, a.rules[0])
		}
	}
	a.toolsOpen, a.toolsPage = true, id
}

// settingsContent is Settings itself: categories on the left, the chosen
// one on the right. active draws the chosen category as in a window in
// front; search says whether the search bar is drawn here, as in the dialog,
// or in the window's title bar. The editors it opens own their values and
// persistence.
func (a *app) settingsContent(t *ui.Theme, active bool, footer func(), search bool) {
	c := ui.Current()
	if a.settingsQuery != "" {
		// The window's Escape while a query shows: it clears the query
		// wherever the focus is on the Settings tab.
		// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
		c.OnWindowShortcut(0, ui.KeyEscape, func() { a.settingsQuery = "" })
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		if search {
			a.settingsSearchBar(t)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.settingsQuery != "" {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(0, t.Space(uikit.Space2XL))).Children(func() {
				a.settingsSearchResults(t)
			})
			return
		}
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			uikit.SidebarList("settings-categories", locales.Settings(), &a.settingsChoice, a.chooseSettingsCategory, func() {
				// Two groups in one list: what the app is set to, then the
				// debugging tools that change traffic, as VS Code keeps its
				// settings and its editors behind one gear.
				uikit.Label(locales.Settings()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceS))
				for _, item := range []struct {
					id    string
					icon  *ui.SVG
					label string
				}{
					{"0", settingsIcon, locales.General()},
					{"7", lucide.Bot(), locales.AiAgents()},
					{"3", lucide.SunMoon(), locales.Appearance()},
					{"1", upstreamIcon, locales.Proxy()},
					{"2", lockIcon, locales.HttpsDecryption()},
					{"4", captureIcon, locales.Capture()},
					{"5", lucide.MonitorSmartphone(), locales.Devices()},
					{"6", lucide.KeyRound(), locales.Certificates()},
				} {
					uikit.SidebarItem(item.id, item.icon, item.label, a.settingsChoice == item.id, active).Label(locales.SettingsCategory(item.label))
				}
				uikit.Label(locales.Tools()).Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceS), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceS))
				for _, page := range toolPages() {
					uikit.SidebarItem(page.id, page.icon, page.label, a.settingsChoice == page.id, active).Label(locales.ToolsCategory(page.label))
				}
			}).Width(188).Padding(t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceHair))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.toolsOpen {
				// A tool's page is a list beside its editor, each scrolling
				// on its own: no page scroll or padding around it.
				ui.Divider()
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
						a.toolsPageContent(t, active)
					})
					if footer != nil {
						footer()
					}
				})
				return
			}
			// The categories and the page are one surface: the chosen one's
			// wash and the space between the two columns say where each is.
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				// The search bar above replaces the page's old top inset.
				top := float32(0)
				bottom := t.Space(uikit.Space2XL)
				if a.settingsTab == 6 {
					// The certificates footer is fixed under the scroll: leave
					// its height as content padding so the last client card can
					// scroll clear of it.
					bottom += 64
				}
				// TODO(mygo 1.0): .Padding(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(top, t.Space(uikit.Space2XL), bottom, t.Space(uikit.Space2XL))).Children(func() {
					switch a.settingsTab {
					case 0:
						a.generalSettings(t)
					case 1:
						a.proxySettings(t)
					case 2:
						a.httpsSettings(t)
					case 3:
						a.appearanceSettings(t)
					case 4:
						a.captureSettings(t)
					case 5:
						a.deviceSettings(t)
					case 6:
						a.certificateSettings(t)
					case 7:
						a.agentsSettings(t)
					}
				})
				if a.settingsTab == 6 {
					a.certificateFooter(t)
				}
				// The dialog's actions belong to the page, not to the dialog:
				// the categories run to the window's bottom edge beside them.
				if footer != nil {
					footer()
				}
			})
		})
	})
}
