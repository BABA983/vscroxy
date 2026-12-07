package app

import (
	"cmp"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shell draws the window's own title bar, across the whole window as VS Code
// and Postman draw theirs: the sidebar switch at its start, the search in the
// middle, and at its end the screen's layout and the gear. Live state
// (the proxy, the tools that are on, notifications) is the footer's.
func (a *app) shell(t *ui.Theme) {
	c := ui.Current()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	// The bar is the shell's own surface. On macOS the window's root is clear
	// so the sidebar's material can show, and without this the bar would show
	// the desktop behind it instead of chrome.
	// TODO(mygo 1.0): .Height(max(bar.Height, uikit.HeightBar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(uikit.Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(max(bar.Height, uikit.HeightBar)), style.Background(uikit.Colors(t).Window), style.Align(style.Center)).DragWindow().Children(func() {
		// The two ends share the room left by the search equally, so the
		// search sits on the window's center line, not between the groups.
		a.barLeading(t)
		a.commandButton(t)
		end := t.Space(uikit.SpaceL)
		if bar.Right > 0 {
			end = bar.Right + t.Space(uikit.SpaceM)
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingEnd(end) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Grow(1), style.Basis(0), style.Justify(style.End), style.Gap(t.Space(uikit.SpaceHair)), style.Align(style.Center), style.PaddingEnd(end)).Children(func() {
			// The layout switches pair across the bar: the sidebar's at the
			// start, the request workspace's third column and the screen's
			// split here, as VS Code keeps them.
			a.rightSidebarToggle()
			a.layoutToggle()
			// One gear, as VS Code's Manage: Settings and the debugging
			// tools share a window, and everything else is one menu.
			uikit.PopoverMenuButton(uikit.IconButton(locales.Manage(), locales.ManageTip(), settingsIcon), func(m *ui.Menu) {
				actionMenu(m, a.moreActions())
			})
		})
	})
}

// barLeading is the title bar's start: the sidebar switch, past any window
// controls on the left. It sits beside the window's controls, where macOS apps
// keep it, rather than at the far end of the bar with the tools.
func (a *app) barLeading(t *ui.Theme) {
	c := ui.Current()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	start := t.Space(uikit.SpaceL)
	if bar.Left > 0 {
		start = bar.Left + t.Space(uikit.SpaceM)
	}
	// TODO(mygo 1.0): .Height(max(bar.Height, uikit.HeightBar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingStart(start) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Grow(1), style.Basis(0), style.Height(max(bar.Height, uikit.HeightBar)), style.PaddingStart(start), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).
		DragWindow().Children(func() {
		a.sidebarToggle()
	})
}

// recordButton starts capture, or pauses what it keeps: the switch that sits
// beside the proxy state in the footer.
func (a *app) recordButton(t *ui.Theme) {
	running := a.srv != nil && a.srv.Running()
	if !running {
		return
	}
	label, icon := locales.PauseCapture(), pauseIcon
	switch {
	case a.recordingPaused:
		label, icon = locales.ResumeCapture(), resumeIcon
	}
	if uikit.IconButton(label, label, icon).Clicked() {
		switch {
		case !running:
			// The listener runs until it is closed, as it does from the
			// launch: never on the thread that draws.
			go guarded(func() { a.startCapture() })
		case a.recordingPaused:
			a.setRecordingPaused(false)
		default:
			a.setRecordingPaused(true)
		}
	}
}

// commandButton is the title bar's way to every command, request and flow:
// a field-shaped button in the middle of the bar, as Postman's search is,
// that opens the palette. It gives way before the tools do.
func (a *app) commandButton(t *ui.Theme) {
	p := uikit.Colors(t)
	b := uikit.ChipButton(locales.Commands2(), locales.SearchEveryActionCtrlCmd()).
		Width(320).Shrink(1).MinWidth(t.Space(uikit.SpaceXXL)*3).Gap(t.Space(uikit.SpaceS)).
		Background(p.Background).InsetShadow(0, 0, 0, uikit.HairlineWidth, p.Border)
	if b.Hovered() {
		b.Background(p.MutedHover)
	}
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(searchIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted), style.NoShrink(true))
		uikit.Meta(locales.SearchRequestsTrafficAndCommands()).SingleLine().MinWidth(0).Grow(1)
		uikit.Meta(commandShortcut()).NoWrap().Shrink(0)
	})
	if b.Clicked() {
		a.workbench.openPalette()
	}
}

// sidebarToggle hides the sidebar or brings it back: the same choice Cmd+B
// makes and the command palette offers, with its own room in the bar. It names
// the choice, not what the window has room for: a window too narrow for the
// sidebar puts it aside by itself, and says so.
func (a *app) sidebarToggle() {
	label, icon := locales.HideSidebar(), sidebarCloseIcon
	if a.workbench.sidebarHidden {
		label, icon = locales.ShowSidebar(), sidebarOpenIcon
	}
	b := uikit.IconButton(label, label, icon, sidebarKeys()...)
	if a.windowWidth < sidebarMinWidth {
		uikit.Tip(b.Disabled(true), locales.WindowTooNarrowForTheSidebar(int(sidebarMinWidth)))
		return
	}
	if b.Clicked() {
		a.workbench.sidebarHidden = !a.workbench.sidebarHidden
	}
}

// rightSidebarToggle opens or closes the request workspace's third column.
// It keeps its place on every screen; the column itself belongs to requests.
func (a *app) rightSidebarToggle() {
	label, icon := locales.ShowRightSidebar(), rightOpenIcon
	if a.rightSidebar.open {
		label, icon = locales.HideRightSidebar(), rightCloseIcon
	}
	b := uikit.IconButton(label, label, icon)
	if b.Clicked() {
		a.toggleRightSidebar()
	}
}

func (a *app) toggleRightSidebar() {
	a.rightSidebar.open = !a.rightSidebar.open
	a.rightSidebar.splitReady = false
}

// layoutToggle switches the current screen's split: the inspector beside the
// traffic list or under it, and on a request the editor beside its response or
// above it. One button shows the layout it switches to, so the footer carries
// one control rather than a pair that has to be read to tell which is on.
func (a *app) layoutToggle() {
	c := ui.Current()
	w := &a.workbench
	if a.page == pageRequest {
		d := a.requestDocument
		if d == nil {
			return
		}
		side := !a.requestSidesStacked()
		label, icon := locales.StackedLayout(), stackedLayoutIcon
		if !side {
			label, icon = locales.SideBySideLayout(), sideLayoutIcon
		}
		if uikit.IconButton(label, label, icon).Clicked() {
			next := !side
			d.split = &next
			// The split is a layout change, not a repaint of the old tree:
			// ask for the next frame here so the panes move on the click,
			// not on the next pointer move.
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
		return
	}
	next, label, icon := "bottom", locales.StackedLayout(), stackedLayoutIcon
	if w.layout != "right" {
		next, label, icon = "right", locales.SideBySideLayout(), sideLayoutIcon
	}
	b := uikit.IconButton(label, label, icon)
	if b.Clicked() {
		w.layout, w.focused = next, false
		c.Invalidate()
	}
}

// proxyIndicator is the footer's lamp: a dot and one word for whether traffic
// is being kept. Where the proxy listens, this computer's addresses and
// device access are details a reader asks for, so they wait in a hover card
// instead of taking the footer's width. Listening is never presented as proof
// of HTTPS inspection, and a stopped proxy has no green dot to mistake for one.
func (a *app) proxyIndicator(t *ui.Theme) {
	pal := uikit.Colors(t)
	running := a.srv != nil && a.srv.Running() || a.diagnostics.demoRunning
	// Red is a signal, not a resting state: a stopped capture keeps a muted
	// dot, and only a capture that is recording takes a live one. The word
	// says what stopped, and the address says where clients send traffic.
	state, dot := locales.ProxyStopped(), pal.Faint
	switch {
	case running && a.recordingPaused:
		state, dot = locales.PausedState(), pal.Faint
	case running:
		state, dot = locales.RecordingState(), t.Success
	}
	label := state
	if running {
		addr := a.diagnostics.demoAddr
		if addr == "" && a.srv != nil {
			addr = a.srv.Addr()
		}
		if addr != "" {
			label = state + " · " + addr
		}
	}
	b := uikit.ToolbarButton(locales.ProxyStatus(), "", false).
		Height(uikit.HeightControlSmall).Padding(0, t.Space(uikit.SpaceCompact)).
		Gap(t.Space(uikit.SpaceS)).Radius(uikit.RadiusInner).FontSize(uikit.Scaled(uikit.TextSmall)).
		TextColor(t.TextMuted)
	card := uikit.HoverCard{Title: state, Meta: locales.ProxyTipOff()}
	if running {
		card.Meta = locales.ProxyTipOn()
	}
	// The addresses are read only while the card can show: listing the
	// network interfaces every frame would cost the footer for nothing.
	if running && (b.Hovered() || b.Focused()) {
		card.Rows = a.proxyCardRows()
	}
	uikit.CardTip(b, card)
	b.Children(func() {
		// The lamp is a static dot: its state is the word beside it, and a
		// pulse would ask the window for frames while it records. A drawing
		// that animates with p.AnimationFrameRate also lowers the display's
		// own refresh rate on macOS, which paced every scroll at 30 fps.
		// TODO(mygo 1.0): .Background(dot) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Size(7, 7).Style(style.Radius(uikit.RadiusControl), style.Background(dot), style.NoShrink(true))
		uikit.Small(label).TextColor(t.TextMuted).SingleLine()
	})
	uikit.PopoverMenuButton(b, func(m *ui.Menu) {
		global := a.actions()
		start := pick(global, "capture.start")
		stop := pick(global, "capture.stop")
		settings := pick(global, "app.settings")
		if running {
			actionMenu(m, []action{stop, settings})
		} else {
			actionMenu(m, []action{start, settings})
		}
	})
}

// proxyCardRows are the proxy lamp's details: the address a client on this
// computer uses, its port, this computer's addresses on the network, and
// where other devices connect, or Off. The keys are single words: the card's
// key column is narrow.
func (a *app) proxyCardRows() []uikit.HoverCardRow {
	addr := a.diagnostics.demoAddr
	if addr == "" && a.srv != nil {
		addr = a.srv.Addr()
	}
	rows := []uikit.HoverCardRow{{Key: locales.Address(), Value: addr}}
	if _, port, err := net.SplitHostPort(addr); err == nil {
		rows = append(rows, uikit.HoverCardRow{Key: locales.Port(), Value: port})
	}
	if ips := deviceIPs(); len(ips) > 0 {
		rows = append(rows, uikit.HoverCardRow{Key: locales.Network(), Value: strings.Join(ips[:min(len(ips), 3)], ", ")})
	}
	access := locales.Off()
	if g := a.deviceUI.gateway; g != nil {
		access = g.Addr()
	}
	return append(rows, uikit.HoverCardRow{Key: locales.Devices(), Value: access})
}

// hostsKeys spells the Host profiles shortcut as keycaps for its tip.
func hostsKeys() []string {
	if runtime.GOOS == "darwin" {
		return []string{"⌘", "⇧", "H"}
	}
	return []string{"Ctrl", "Shift", "H"}
}

// sidebarKeys spells the sidebar toggle's shortcut as keycaps for its tip.
func sidebarKeys() []string {
	if runtime.GOOS == "darwin" {
		return []string{"⌘", "B"}
	}
	return []string{"Ctrl", "B"}
}

// saveKeys spells the Save shortcut as keycaps for its tip.
func saveKeys() []string {
	if runtime.GOOS == "darwin" {
		return []string{"⌘", "S"}
	}
	return []string{"Ctrl", "S"}
}

// commandShortcut spells the palette's shortcut as the title bar's field
// shows it.
func commandShortcut() string {
	if runtime.GOOS == "darwin" {
		return "⌘K"
	}
	return "Ctrl K"
}

// networkTools is shared by Tools, the enabled chips and More → Network.
func (a *app) networkTools() []action {
	actions := []action{
		do("network.no-caching", locales.NoCaching(), func() { a.srv.SetNoCaching(!a.srv.NoCaching()) }).
			when(a.srv != nil, locales.StartCaptureFirst()).checked(checkbox(a.srv != nil && a.srv.NoCaching())).in("caching"),
	}
	for _, preset := range a.networkPresets() {
		selected := a.throttle.Name == preset.Name || a.throttle.Name == "" && preset.Name == "Off"
		if preset.Name == "Off" {
			selected = selected && a.activeNetworkRules() == 0
		}
		actions = append(actions, do("network.throttle", preset.Name, func() {
			if preset.Name == "Off" {
				a.networkOff()
			} else {
				a.setThrottle(preset)
			}
		}).checked(radio(selected)).in("throttle"))
	}
	return append(actions,
		do("network.custom", locales.CustomPresets(), a.openNetwork).in("throttle"),
		do("network.rules", locales.NetworkRules(), a.openNetworkRules).in("throttle"),
		do("network.upstream", locales.Upstream(), func() { a.openSettings(1) }).in("upstream"),
		do("network.upstream-off", locales.UpstreamOff(), a.clearUpstream).when(a.upstream != "" || a.upstreamProblem != "" || a.upstreamCfg.Enabled(), locales.NoUpstreamProxy()).in("upstream"),
	)
}

// footer is the window's status bar, as VS Code's: at its start the state
// that holds everywhere -- the proxy, its pause switch and the tools that
// are on -- and at its end what the current screen counts, with the
// notifications. Commands on one screen's list live in that screen's
// toolbar, not here.
func (a *app) footer(t *ui.Theme) {
	p := uikit.Colors(t)
	// The footer has no window controls, so both ends keep SpaceL whatever
	// the title bar reports: its first item shares the sidebar's column and
	// its last stays clear of the window edge.
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightFooter), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Background(p.Window)).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			a.proxyIndicator(t)
			a.recordButton(t)
		})
		// The tools that are on follow the window, not one screen: a
		// breakpoint or a throttle is on everywhere.
		a.footerTools(t)
		if uikit.FooterButton(locales.Console(), locales.ToggleConsoleTip(),
			a.bottom.open && a.bottom.tab == bottomConsole).Clicked() {
			a.toggleConsole()
		}
		ui.Spacer()
		// A Window progress task takes its place in the status bar, before
		// the counts, so its Cancel stays reachable.
		a.progressStatus(t)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			if text := a.footerCountsText(); text != "" {
				counts := uikit.Small(text).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				if tip := a.footerCountsTip(); tip != "" {
					uikit.Tip(counts, tip)
				}
			}
			if a.dropped > 0 {
				uikit.Small(locales.DroppedCount(int(a.dropped))).FontFeatures("tnum").TextColor(t.Warning).SingleLine()
			}
			if a.scriptErrs > 0 {
				uikit.Small(locales.ScriptErrors(int(a.scriptErrs))).FontFeatures("tnum").TextColor(t.Warning).SingleLine()
			}
		})
		a.notificationButton(t)
	})
}

// footerCountsTip is what the counts' hover says beyond their number: the
// evidence a diagnostics session holds, or the capture's clock. The capture
// clock is the timeline's end, so it needs no row of its own above the table.
func (a *app) footerCountsTip() string {
	switch {
	case a.page == pageDiagnostics:
		return locales.EvidenceFromThisLiveSession()
	case a.page.capture():
		return locales.CapturedThrough(a.activityEnd(time.Now()).Local().Format("15:04:05"))
	}
	return ""
}

// footerCountsText is what the footer says about the screen it is under.
func (a *app) footerCountsText() string {
	switch a.page {
	case pageDiagnostics:
		return locales.ConnectionDiagnosticsReadOnly()
	case pageOverview:
		return locales.CapturesOverview(len(a.flows))
	case pageDiff:
		return locales.DiffPoolCount(len(a.poolFlows()))
	case pageSession:
		return locales.SavedSessionsEvidence(len(a.sessions.items))
	case pageRequest:
		// The editor's response pane's own row names what the last send got
		// back -- its status, time and size -- so the footer does not say it
		// again while that pane is on screen. A gRPC, MCP, MQTT or Socket.IO
		// document draws its own pane, which has no such row.
		if d := a.requestDocument; d != nil && d.response != nil && d.protocol != "" {
			r := d.response
			status := strconv.Itoa(r.Status)
			if text := http.StatusText(r.Status); text != "" {
				status += " " + text
			}
			return status + " · " + responseDuration(r.Millis) + " · " + humanBytes(r.Bytes)
		}
		return ""
	case pageRuns:
		n := 0
		for _, r := range a.experiments.log.Records {
			if a.experiments.includes(r) {
				n++
			}
		}
		word := locales.Runs()
		if n == 1 {
			word = locales.Run()
		}
		count := fmt.Sprintf("%d %s", n, word)
		if id := a.experiments.log.Baseline; id != 0 {
			count += " · " + locales.BaselineNumber(strconv.Itoa(id))
		}
		return count
	case pageAPI:
		if len(a.apis) == 1 {
			return locales.OneContract()
		}
		return locales.ContractsCount(len(a.apis))
	}
	if !a.page.capture() {
		// The environment is the tab strip's select; the footer only counts.
		return locales.RequestSummary(len(a.requests))
	}
	if n := a.chosen.Len(); n > 1 {
		return locales.SelectedOfTotal(n, len(a.visible))
	}
	// The sidebar already counts the capture: the footer says how much of it
	// the view hides, and nothing while it hides nothing.
	if shown, captured := len(a.visible), len(a.flows); shown != captured {
		return locales.ShownOfCaptured(shown, captured)
	}
	return ""
}

// selectNewest scrolls to the last row and chooses it, as Auto-select does
// when traffic arrives.
func (a *app) selectNewest() {
	view := a.views.activeView()
	if view == nil || len(a.visible) == 0 {
		return
	}
	a.autoSelecting = true
	a.picked = len(a.visible) - 1
	a.pickedID = a.flows[a.visible[a.picked]].id
	a.choosePicked()
	view.list.ScrollToEnd()
	a.lastPicked = a.picked
	a.newRows = 0
	a.autoSelecting = false
}

// following is whether the list is following new traffic.
func (a *app) following() bool {
	return a.autoSelect
}

// follow puts the list back on the newest request and follows again.
func (a *app) follow() {
	a.workbench.focused = false
	a.autoSelect = true
	a.selectNewest()
}

// footerChip is one tool that is on, as the footer shows it: what it says,
// what it opens, and how it turns off.
type footerChip struct {
	id, label, tip string
	// keys draws a shortcut as Kbd caps in the chip's tip.
	keys      []string
	icon      *ui.SVG
	open, off func()
	// openLabel names the button that opens the chip, when the chip's own
	// words are a status rather than a tool; offLabel and offTip name the
	// button that turns it off, when "disable" is not what it does. A menu
	// opens under the label instead of an editor, as a switch does.
	openLabel, offLabel, offTip string
	// panel opens a popover under the label instead of an editor or a menu,
	// as the Host switch's list of profiles does.
	panel  func(anchor ui.Element)
	danger bool
}

// footerChips are the tools that are on and the Host profiles, in the order
// the footer shows them. A tool is in this list exactly when it is doing
// something, so the bar says what is on rather than what exists.
func (a *app) footerChips() []footerChip {
	c := ui.Current()
	var chips []footerChip
	s := &a.systemProxy
	// A proxy this app took over can be changed behind its back. The tray and
	// this chip read the same verdict, so they never disagree; Take back
	// re-applies the proxy this app owns.
	if s.owned() && s.checked && !s.applying {
		if checked, reason := a.traySystemProxy(); !checked {
			if reason == "" {
				reason = locales.PointsAtAnotherProxy()
			}
			chips = append(chips, footerChip{id: "system-proxy-changed", label: locales.SystemProxyChangedTakeBack(),
				openLabel: locales.TakeBackSystemProxy(), tip: reason, icon: warningIcon, danger: true,
				open: func() { a.takeBackSystemProxy() }})
		}
	}
	scenario := capture.ActiveScenario(a.rules)
	throttled := a.throttle.Name != "" && a.throttle.Name != "Off"
	networkRules := a.activeNetworkRules()
	noCaching := a.srv != nil && a.srv.NoCaching()
	if s := a.collectionRecording; s != nil {
		state := locales.Stopped()
		if s.Active {
			state = locales.RecordingState()
		} else if s.Busy {
			state = locales.StoppingState()
		}
		chip := footerChip{id: "collection-recording", label: state + " → " + s.Collection,
			openLabel: locales.CollectionRecordingStatus(),
			tip:       locales.ViewRecordingScopeCountersAnd(), icon: captureIcon,
			open: func() { a.openCollectionRecording("", "", "") }}
		if s.Active {
			chip.off = func() { a.stopCollectionRecording("") }
			chip.offLabel, chip.offTip = locales.StopCollectionRecorder(), locales.StopAndDiscardQueuedWork()
		} else {
			chip.off = func() { a.collectionRecording = nil }
			chip.offLabel, chip.offTip = locales.DismissRecordingStatus(), locales.DismissStatusSavedRequestsStay()
		}
		chips = append(chips, chip)
	}
	if a.breakOn {
		chips = append(chips, footerChip{id: "breakpoints", label: locales.BreakpointsChip(), tip: locales.EditBreakpointRules(), icon: breakIcon,
			open: a.openRules, off: func() {
				a.breakOn = false
				if a.srv != nil {
					a.srv.SetBreak(false)
				}
			}})
	}
	if throttled {
		chips = append(chips, footerChip{id: "throttle", label: a.throttle.Name, tip: locales.ChangeNetworkConditions(), icon: networkIcon,
			open: func() { a.openNetwork() }, off: func() { a.setThrottle(capture.Presets[0]) }})
	}
	if networkRules > 0 {
		chips = append(chips, footerChip{id: "network-rules", label: locales.NetworkRuleCount(networkRules),
			tip: locales.EditScopedNetworkConditions(), icon: networkIcon, open: a.openNetworkRules, off: func() { a.disableNetworkRules() }})
	}
	if noCaching {
		chips = append(chips, footerChip{id: "no-caching", label: locales.NoCaching(), tip: locales.ChangeCachingAndNetworkConditions(), icon: cacheIcon,
			open: func() { a.openNetwork() }, off: func() { a.srv.SetNoCaching(false) }})
	}
	if a.allowOn {
		chips = append(chips, footerChip{id: "allow-list", label: locales.AllowListChip(), tip: locales.EditTheAllowList(), icon: filterIcon,
			open: func() { a.openSettings(4) }, off: func() {
				a.allowOn = false
				a.applyAllow()
			}})
	}
	if scenario != "" {
		chips = append(chips, footerChip{id: "scenario", label: locales.ScenarioLabel(scenario), tip: locales.ManageScenario(scenario), icon: layersIcon,
			open: a.openRules, off: func() {
				a.selectRuleScenario("")
				if a.ruleUI.problem != "" {
					a.warn(locales.CouldNotDisableScenario(a.ruleUI.problem))
				}
			}})
	}
	// A Host profile that is on says which one, and nothing is said while none
	// is: a chip that reads "Off" is a switch for a feature nobody turned on.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if hostsLabel := a.hostsLabel(); hostsLabel != "" {
		hosts := footerChip{id: "hosts", label: hostsLabel, openLabel: locales.HostProfiles(),
			tip: locales.SwitchHostProfiles(), keys: hostsKeys(), icon: hostsIcon, off: a.hostsOff}
		hosts.open = func() { a.profiles.menuOpen = !a.profiles.menuOpen }
		hosts.panel = func(anchor ui.Element) {
			// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.profiles.menuOpen in a *ui.Signal and pass it
			ui.PopoverBase(anchor, &a.profiles.menuOpen, func(panel ui.Element) {
				uikit.PopoverPanel(panel).Width(320).Padding(c.Theme().Space(uikit.SpaceM)).Gap(c.Theme().Space(uikit.SpaceXS)).
					Margin(c.Theme().Space(uikit.SpaceS), 0, 0, 0)
				a.hostsMenu(c.Theme())
			})
		}
		chips = append(chips, hosts)
	}
	if a.upstreamProblem != "" {
		label := locales.UpstreamError()
		if a.upstreamLoading {
			label = locales.UpstreamLoading()
		}
		chips = append(chips, footerChip{id: "upstream-error", label: label, tip: a.upstreamProblem, icon: upstreamIcon, danger: !a.upstreamLoading,
			open: func() { a.openSettings(1) }, off: a.clearUpstream})
	} else if a.upstream != "" {
		chips = append(chips, footerChip{id: "upstream", label: locales.ShellUpstream(), tip: locales.EditUpstreamProxySettings(), icon: upstreamIcon,
			open: func() { a.openSettings(1) }, off: a.clearUpstream})
	}
	return chips
}

// footerTools draws the tools that are on at the footer's end. A chip that
// does not fit folds into a count, which opens the same chips as a menu: the
// bar never scrolls sideways or hides what is on behind a fade.
func (a *app) footerTools(t *ui.Theme) {
	chips := a.footerChips()
	if len(chips) == 0 {
		return
	}
	gap := t.Space(uikit.SpaceXS)
	room := a.footerRoom(t)
	used, show := float32(0), len(chips)
	for i, chip := range chips {
		used += footerChipWidth(chip)
		if i > 0 {
			used += gap
		}
		// A chip that fits only by pushing the count of the rest past the
		// room folds too, so the bar never runs under the window's edge.
		rest := len(chips) - i - 1
		extra := float32(0)
		if rest > 0 {
			extra = gap + footerMoreWidth(rest)
		}
		if used+extra > room {
			show = i
			break
		}
	}
	// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.NoShrink(true), style.Gap(gap), style.Align(style.Center)).Children(func() {
		for _, chip := range chips[:show] {
			footerChipRow(t, chip)
		}
		if rest := chips[show:]; len(rest) > 0 {
			b := uikit.FooterButton(footerMoreLabel(len(rest)), locales.HiddenTools(), false)
			uikit.PopoverMenuButton(b, func(m *ui.Menu) {
				var items []action
				for _, chip := range rest {
					if chip.open != nil {
						items = append(items, do("footer.tool."+chip.id, chip.label, chip.open))
					}
				}
				actionMenu(m, items)
			})
		}
	})
}

// footerRoom is how much of the footer's end the tools may take: the window
// less its padding, the actions at the start and the counts in the middle.
func (a *app) footerRoom(t *ui.Theme) float32 {
	padding, gap := 2*t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)
	room := a.windowWidth - padding - 4*gap
	room -= paneTextWidth(a.footerCountsText(), uikit.TextSmall, 400)
	// The proxy state and its pause switch at the start, the notifications
	// at the end.
	room -= uikit.WidthPicker + uikit.HeightRowAction + uikit.HeightControl + 2*gap
	return max(room, 0)
}

// footerChipWidth is how wide one tool chip is: its icon, its label, the
// button that turns it off and the chip's own padding.
func footerChipWidth(chip footerChip) float32 {
	c := ui.Current()
	return 2*c.Theme().Space(uikit.SpaceS) + uikit.IconInline + c.Theme().Space(uikit.SpaceXS) + paneTextWidth(chip.label, uikit.TextSmall, 400) + 20
}

// footerMoreWidth is how wide the count of folded tools is.
func footerMoreWidth(n int) float32 {
	c := ui.Current()
	return paneTextWidth(footerMoreLabel(n), uikit.TextSmall, 400) + 2*c.Theme().Space(uikit.SpaceM)
}

func footerMoreLabel(n int) string { return fmt.Sprintf("+%d", n) }

// footerChipRow draws one tool that is on: its label opens the editor that
// changes it, and the close button turns it off. The bar stays quiet until the
// pointer reaches the chip.
func footerChipRow(t *ui.Theme, chip footerChip) {
	p := uikit.Colors(t)
	ink := t.TextMuted
	if chip.danger {
		ink = t.Danger
	}
	row := ui.Row().Key(chip.id).Style(style.Height(uikit.HeightControlSmall), style.Align(style.Center), style.Radius(uikit.RadiusInner))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(p.MutedHover)
	}
	row.Children(func() {
		open := chip.openLabel
		if open == "" {
			open = locales.ActiveTool(chip.label)
		}
		label := uikit.ToolbarButton(open, chip.tip, false, chip.keys...).Height(uikit.HeightControlSmall).
			PaddingStart(t.Space(uikit.SpaceS)).PaddingEnd(t.Space(uikit.SpaceHair)).FontSize(uikit.Scaled(uikit.TextSmall)).
			Children(func() {
				ui.Icon(chip.icon).Size(uikit.IconInline, uikit.IconInline)
				uikit.Small(chip.label).MaxWidth(260).SingleLine()
				if chip.panel != nil {
					ui.Icon(chevronIcon).Size(uikit.IconInline, uikit.IconInline)
				}
			})
		label.TextColor(ink)
		if chip.panel != nil {
			if chip.open != nil {
				label.OnClick(chip.open)
			}
			chip.panel(label)
		} else if chip.open != nil {
			label.OnClick(chip.open)
		}
		if chip.off == nil {
			return
		}
		offLabel, offTip := chip.offLabel, chip.offTip
		if offLabel == "" {
			offLabel, offTip = locales.DisableTool(chip.label), locales.TurnOffTool(chip.label)
		}
		close := uikit.IconButton(offLabel, offTip, closeIcon).
			Size(uikit.HeightControlSmall-4, uikit.HeightControlSmall-4).Radius(uikit.RadiusInner)
		if chip.danger {
			close.TextColor(ink)
		}
		close.OnClick(chip.off)
	})
}

// moreActions is the title bar's gear menu, ordered as VS Code's Manage:
// the command palette, Settings and the debugging tools that share its
// window, the stores and setup, then the less frequent menus one step away.
func (a *app) moreActions() []action {
	global := a.actions()
	oneClick := []action{
		pick(global, "network.terminal"),
		pick(global, "network.chrome"),
		pick(global, "network.firefox"),
		pick(global, "network.android"),
		pick(global, "network.ios"),
		pick(global, "network.java"),
		pick(global, "network.electron"),
	}
	// Network holds the throttles, caching and upstream with the client tools;
	// client setup, diagnostics and HTTPS decryption are the menu's top.
	network := []action{
		submenu(locales.OneClickSetup(), oneClick...).in("tools"),
		pick(global, "network.websocket").in("tools"),
		pick(global, "network.sse").in("tools"),
	}
	network = append(network, a.networkTools()...)
	network = append(network,
		pick(global, "network.devices").checked(checkbox(a.deviceUI.gateway != nil)).in("devices"),
		do("capture.ignored-hosts", locales.IgnoredHosts(), func() { a.ignoreOpen = true }).in("lists"),
		do("capture.ignored-apps", locales.IgnoredApps(), func() { a.ignoreAppsOpen = true }).in("lists"),
		pick(a.hostsActions(), "hosts.manage").as(locales.HostProfiles2()).in("lists"),
	)
	session := []action{
		pick(global, "collection.record"),
		pick(global, "flow.replay-advanced").as(locales.ReplayChosen()),
		pick(global, "capture.export-har").in("files"),
		pick(global, "capture.export-chosen").as(locales.ExportChosenHar()).in("files"),
		pick(global, "capture.export-csv").in("files"),
		pick(global, "capture.export-chosen-csv").as(locales.ExportChosenCsv()).in("files"),
		do("capture.choose-shown", locales.ChooseAllShown(), func() {
			for _, at := range a.visible {
				a.chosen.Add(a.flows[at].id)
			}
			a.inform(locales.ChosenCount(a.chosen.Len()))
		}).in("files"),
		do("capture.clear-choice", locales.ClearChoice(), a.chosen.Clear).in("files"),
		do("session.save-as", locales.SaveSession(), func() { a.saveSession() }).in("files"),
		pick(global, "session.open").in("files"),
		pick(global, "capture.import-har").in("files"),
		pick(global, "capture.import-session").in("import"),
		pick(global, "capture.import-proxyman-folder").in("import"),
		pick(global, "rules.import-charles").in("import"),
		pick(global, "collection.import"),
		pick(global, "collection.import-url").in("import"),
		pick(global, "collection.import-folder").in("import"),
		pick(global, "request.import-curl").in("import"),
		do("api.generate", locales.GenerateOpenapi(), a.openAPIGeneration).
			when(len(a.requests) > 0, locales.SaveARequestToA()).in("api"),
	}
	view := a.pickActions("view.focus-inspector", "view.layout-right", "view.layout-bottom", "view.sidebar", "view.json-path")
	view = append(view, pick(global, "capture.filter").as(locales.Filter()).in("filter"))
	if a.filtersActive() {
		view = append(view, do("capture.clear-filters", locales.ClearFilters(), a.clearFilters).in("filter"))
	}
	view = append(view,
		do("capture.add-column", locales.AddColumn(), a.openColumn).in("columns"),
		do("protobuf.schema", locales.ProtobufSchema(), func() { a.protobuf.open = true }).in("protobuf"),
	)
	tools := []action{
		pick(global, "app.palette").as(locales.CommandPalette()).in("palette"),
		pick(global, "app.settings").in("settings"),
		do("tools.open", locales.ToolsEllipsis(), func() { a.openTools(cmp.Or(a.toolsPage, "rules")) }).in("settings"),
		pick(global, "tools.rules").as(locales.DebuggingRules2()).in("settings"),
		pick(global, "cookies.manage").as(locales.Cookies()).in("stores"),
		do("tools.vault", locales.Vault(), a.openVault).in("stores"),
		do("setup.client", locales.ClientSetup(), a.openClientSetup).in("setup"),
		do("setup.https", locales.HttpsDecryption(), func() { a.sslOpen = true }).in("setup"),
		do("setup.diagnostics", locales.Diagnostics(), func() { a.goTo("diagnostics") }).in("setup"),
	}
	return append(tools,
		submenu(locales.Network(), network...).in("more"),
		submenu(locales.Session(), session...).in("more"),
		submenu(locales.View(), view...).in("more"),
	)
}

// syncSections keeps the sidebar's one choice and the content on screen in
// step when another part of the app changes them: a filter reset, a new
// investigation, a contract or a request opened from elsewhere.
func (a *app) syncSections() {
	if a.page == pageDiagnostics {
		a.sidebarChoice = "diagnostics"
		return
	}
	if a.page == pageOverview {
		a.sidebarChoice = "overview"
		return
	}
	if !a.page.capture() {
		if a.page == pageAPI {
			if a.apiChoice == "" && len(a.apis) > 0 {
				a.apiChoice = a.apis[0].spec.ID
			}
			if a.apiChoice != "" {
				a.sidebarChoice = "contract:" + a.apiChoice
				return
			}
			a.showRequestWorkspace()
		}
		// A request is a tree item with its own selection; no other item is
		// chosen meanwhile.
		a.sidebarChoice = ""
		return
	}
	if a.page == pageSession {
		a.sidebarChoice = "session:" + a.sessions.active
		return
	}
	if a.sidebarChoice != cmpOr(a.filter, "all") {
		a.sidebarChoice = cmpOr(a.filter, "all")
	}
}

func cmpOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
