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
	breakIcon         = lucide.OctagonPause()
	followIcon        = lucide.ArrowDownToLine()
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
		// The next tick starts the entry check: the panel may already be
		// open, and only the tick runs whether or not it builds again.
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
	if a.ruleUI.kind == "Rewrite" {
		a.ruleUI.finishRewrite()
	}
	if a.toolsOpen {
		a.closeTools()
	}
}

// settingsPage is the Settings tab: the search field above the categories
// and their content, as VS Code's settings editor.
func (a *app) settingsPage(t *ui.Theme) {
	// Window keys, as the tab is front wherever the focus is: Find goes to
	// the settings search, not the traffic search, and Close closes the tab.
	// Window keys, as the tab is front wherever the focus is: Find goes to
	// the settings search, not the traffic search, and Close closes the tab.
	// They last as long as the page the tab draws.
	ui.Shortcut(ui.Cmd, ui.KeyF, act(func() { a.settingsFocusSearch++ }))
	ui.Shortcut(ui.Cmd, ui.KeyW, act(a.closeSettings))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(t.Background)).Label(locales.Settings()).Children(func() {
		a.settingsContent(t, observeValue(func() bool { return !a.windowBehind }).Get, nil, true)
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
	}
	a.toolsOpen, a.toolsPage = true, id
}

// certificateSettingsTab is the Certificates category of Settings.
const certificateSettingsTab = 6

// settingsShape is what the Settings surface shows beside its categories:
// the search results, a tool's page, or one category's page. It is the key
// the surface is made anew for.
type settingsShape struct {
	search bool
	tools  bool
	tab    int
	page   string
}

func (a *app) settingsShape(query string) settingsShape {
	shape := settingsShape{search: query != "", tools: a.toolsOpen, tab: a.settingsTab}
	if a.toolsOpen {
		// A tool's page is one of several behind the same list: the surface
		// is made again when the page changes, as it is when a category does.
		shape.page = a.toolsPage
	}
	return shape
}

// settingsContent is Settings itself: categories on the left, the chosen
// one on the right. active draws the chosen category as in a window in
// front; search says whether the search bar is drawn here, as in the dialog,
// or in the window's title bar. The editors it opens own their values and
// persistence.
func (a *app) settingsContent(t *ui.Theme, active func() bool, footer func(), search bool) {
	// The window's Escape while a query shows clears it wherever the focus
	// is on the Settings tab; with no query it is left to the rest.
	ui.Shortcut(0, ui.KeyEscape, act(func() {
		if a.settingsQuery != "" {
			a.settingsQuery = ""
		}
	}))
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		query := ui.NewSignal(a.settingsQuery)
		onModelChange(func() { query.Set(a.settingsQuery) })
		ui.Watch(query.Get, func(value, _ string) { a.settingsQuery = value })
		if search {
			a.settingsSearchBar(t, query)
		}
		// The search results, a tool and a category are three shapes of one
		// surface: the shape is made anew as the choice changes, while the
		// search field above it keeps the focus.
		ui.DynamicOn(derive(func() settingsShape { return a.settingsShape(query.Get()) }).Get, func(shape settingsShape) {
			if shape.search {
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(0, t.Space(uikit.Space2XL))).Children(func() {
					a.settingsSearchResults(t, query)
				})
				return
			}
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				uikit.SidebarList("settings-categories", locales.Settings(), bindField(&a.settingsChoice), act1(a.chooseSettingsCategory), func() {
					// Two groups in one list: what the app is set to, then the
					// debugging tools that change traffic, as VS Code keeps its
					// settings and its editors behind one gear.
					uikit.Label(locales.Settings()).Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceS)))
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
						uikit.SidebarItem(item.id, item.icon, item.label, observeValue(func() bool { return a.settingsChoice == item.id }).Get, active).Label(locales.SettingsCategory(item.label))
					}
					uikit.Label(locales.Tools()).Style(s.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceS), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceS)))
					for _, page := range toolPages() {
						uikit.SidebarItem(page.id, page.icon, page.label, observeValue(func() bool {
							return a.settingsChoice == page.id || page.id == "rules" && (a.settingsChoice == "scripts" || a.settingsChoice == "scenarios" || a.settingsChoice == "mocks")
						}).Get, active).Label(locales.ToolsCategory(page.label))
					}
				}).Style(s.Width(188), s.Padding(t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceHair)))
				if shape.tools {
					// A tool's page is a list beside its editor, each scrolling
					// on its own: no page scroll or padding around it.
					ui.Divider()
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
						ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
							a.toolsPageContent(t, ui.Untrack(active))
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
					if shape.tab == certificateSettingsTab {
						// The certificates footer is fixed under the scroll: leave
						// its height as content padding so the last client card can
						// scroll clear of it.
						bottom += 64
					}
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Padding(top, t.Space(uikit.Space2XL), bottom, t.Space(uikit.Space2XL))).Children(func() {
						// Leaving the system proxy panel ends its visit, so
						// coming back reads the OS again as it did when every
						// frame asked.
						if shape.tab != 1 {
							a.systemProxy.shown = false
						}
						switch shape.tab {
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
					if shape.tab == certificateSettingsTab {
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
	})
}
