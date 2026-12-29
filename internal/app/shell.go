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
func (a *app) shell() {
	c := ui.Current()
	bar := c.TitleBar()
	// The bar is the shell's own surface. On macOS the window's root is clear
	// so the sidebar's material can show, and without this the bar would show
	// the desktop behind it instead of chrome.
	ui.Row().Style(style.Height(func() float32 { return max(bar.Get().Height, uikit.HeightBar) }), style.Background(uikit.P.Window), style.Align(style.Center)).DragWindow().Children(func() {
		// The two ends share the room left by the search equally, so the
		// search sits on the window's center line, not between the groups.
		a.barLeading()
		a.commandButton()
		end := func() float32 {
			if right := bar.Get().Right; right > 0 {
				return right + uikit.SpaceM
			}
			return uikit.SpaceL
		}
		ui.Row().Style(style.Grow(1), style.Basis(0), style.Justify(style.End), style.Gap(uikit.SpaceHair), style.Align(style.Center), style.PaddingEnd(end)).Children(func() {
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
func (a *app) barLeading() {
	c := ui.Current()
	bar := c.TitleBar()
	start := func() float32 {
		if left := bar.Get().Left; left > 0 {
			return left + uikit.SpaceM
		}
		return uikit.SpaceL
	}
	ui.Row().Style(style.Grow(1), style.Basis(0), style.Height(func() float32 { return max(bar.Get().Height, uikit.HeightBar) }), style.PaddingStart(start), style.Gap(uikit.SpaceXS), style.Align(style.Center)).
		DragWindow().Children(func() {
		a.sidebarToggle()
	})
}

// commandButton is the title bar's way to every command, request and flow:
// a field-shaped button in the middle of the bar, as Postman's search is,
// that opens the palette. It gives way before the tools do.
func (a *app) commandButton() {
	p := &uikit.P
	b := uikit.ChipButton(locales.SearchRequestsTrafficAndCommands(), locales.SearchEveryActionCtrlCmd()).
		Style(style.Width(320), style.Shrink(1), style.MinWidth(uikit.SpaceXXL*3), style.Gap(uikit.SpaceS),
			style.Background(p.Background), style.Shadow(style.BoxShadow{Spread: uikit.HairlineWidth, Color: p.Border, Inset: true}),
			style.Hover(style.Background(p.MutedHover)))
	b.Children(func() {
		ui.Icon(searchIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		uikit.Meta(locales.SearchRequestsTrafficAndCommands()).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1))
		uikit.Meta(commandShortcut()).Style(style.NoWrap(true), style.Shrink(0))
	})
	b.OnClick(act(a.workbench.openPalette))
}

// sidebarToggle hides the sidebar or brings it back: the same choice Cmd+B
// makes and the command palette offers, with its own room in the bar. It names
// the choice, not what the window has room for: a window too narrow for the
// sidebar puts it aside by itself, and says so.
func (a *app) sidebarToggle() {
	ui.DynamicOn(observeValue(func() bool { return a.workbench.sidebarHidden }).Get, func(hidden bool) {
		label, icon := locales.HideSidebar(), sidebarCloseIcon
		if hidden {
			label, icon = locales.ShowSidebar(), sidebarOpenIcon
		}
		b := uikit.IconButton(label, label, icon, sidebarKeys()...)
		if a.windowWidth < sidebarMinWidth {
			uikit.Tip(b.Disabled(true), locales.WindowTooNarrowForTheSidebar(int(sidebarMinWidth)))
			return
		}
		b.OnClick(act(func() { a.workbench.sidebarHidden = !a.workbench.sidebarHidden }))
	})
}

// rightSidebarToggle opens or closes the request workspace's third column.
// It keeps its place on every screen; the column itself belongs to requests.
func (a *app) rightSidebarToggle() {
	ui.DynamicOn(observeValue(func() bool { return a.rightSidebar.open }).Get, func(open bool) {
		label, icon := locales.ShowRightSidebar(), rightOpenIcon
		if open {
			label, icon = locales.HideRightSidebar(), rightCloseIcon
		}
		uikit.IconButton(label, label, icon).OnClick(act(a.toggleRightSidebar))
	})
}

func (a *app) toggleRightSidebar() {
	a.rightSidebar.open = !a.rightSidebar.open
}

// layoutToggle switches the current screen's split: the inspector beside the
// traffic list or under it, and on a request the editor beside its response or
// above it. One button shows the layout it switches to, so the footer carries
// one control rather than a pair that has to be read to tell which is on.
func (a *app) layoutToggle() {
	w := &a.workbench
	state := func() string {
		if a.page == pageRequest {
			if a.requestDocument == nil {
				return "none"
			}
			if a.requestSidesStacked() {
				return "request-stacked"
			}
			return "request-side"
		}
		// The switch names the layout it turns on: side by side while the
		// panes are stacked, stacked while they sit side by side.
		if w.layout == "right" {
			return "side"
		}
		return "stacked"
	}
	ui.DynamicOn(derive(state).Get, func(state string) {
		switch state {
		case "none":
			return
		case "request-stacked", "request-side":
			// The switch names the layout it turns on.
			side := state == "request-side"
			label, icon := locales.SideBySideLayout(), sideLayoutIcon
			if side {
				label, icon = locales.StackedLayout(), stackedLayoutIcon
			}
			uikit.IconButton(label, label, icon).OnClick(act(func() {
				if d := a.requestDocument; d != nil {
					next := !side
					d.split = &next
				}
			}))
		default:
			next, label, icon := "bottom", locales.StackedLayout(), stackedLayoutIcon
			if state == "stacked" {
				next, label, icon = "right", locales.SideBySideLayout(), sideLayoutIcon
			}
			uikit.IconButton(label, label, icon).OnClick(act(func() {
				w.layout, w.focused = next, false
			}))
		}
	})
}

// proxyIndicator is the footer's lamp: a dot and one word for whether traffic
// is being kept. Where the proxy listens, this computer's addresses and
// device access are details a reader asks for, so they wait in a hover card
// instead of taking the footer's width. Listening is never presented as proof
// of HTTPS inspection, and a stopped proxy has no green dot to mistake for one.
func (a *app) proxyIndicator() {
	// The lamp follows capture as it starts, stops and pauses: its word, dot
	// and menu are made anew as that state changes, never on a tick.
	state := func() string {
		switch {
		case a.srv != nil && a.srv.Running() && a.recordingPaused:
			return "paused"
		case a.srv != nil && a.srv.Running() || a.diagnostics.demoRunning:
			return "recording"
		}
		return "stopped"
	}
	ui.DynamicOn(derive(state).Get, func(state string) {
		a.proxyIndicatorNow(state)
	})
}

// proxyIndicatorNow draws the lamp in one of its states.
func (a *app) proxyIndicatorNow(stateName string) {
	pal := &uikit.P
	running := stateName != "stopped"
	// Red is a signal, not a resting state: a stopped capture keeps a muted
	// dot, and only a capture that is recording takes a live one. The word
	// says what stopped, and the address says where clients send traffic.
	state, dot := locales.ProxyStopped(), pal.Faint
	switch stateName {
	case "paused":
		state, dot = locales.RecordingPaused(), style.Palette.Warning
	case "recording":
		state, dot = locales.RecordingState(), style.Palette.Success
	}
	addr := ""
	if running {
		addr = a.diagnostics.demoAddr
		if addr == "" && a.srv != nil {
			addr = a.srv.Addr()
		}
	}
	// Put the switch first so a longer paused label cannot move Resume
	// away from the pointer. The diagnostics preview has no live switch.
	canRecord := running && a.srv != nil && a.srv.Running()
	if canRecord {
		label, icon := locales.PauseCapture(), pauseIcon
		if stateName == "paused" {
			label, icon = locales.ResumeCapture(), resumeIcon
		}
		uikit.IconButton(label, label, icon, keybindingOf("capture.recording").String()).
			OnClick(func() { a.runAction("capture.recording") })
	}
	b := uikit.ToolbarButton(locales.ProxyStatus(), "", false).
		Style(style.Height(uikit.HeightControlSmall), style.Padding(0, uikit.SpaceCompact),
			style.Gap(uikit.SpaceS), style.Radius(uikit.RadiusInner), style.FontSize(uikit.Scaled(uikit.TextSmall)),
			style.TextColor(style.Palette.TextMuted))
	card := uikit.HoverCard{Title: state, Meta: locales.ProxyTipOff()}
	if running {
		card.Meta = locales.ProxyTipOn()
		if stateName == "paused" {
			card.Meta = locales.PausedCaptureHint()
		}
		// The addresses are read when the card is made, for the state it
		// shows; a stopped proxy has none to list.
		card.Rows = a.proxyCardRows()
	}
	uikit.CardTip(b, card)
	b.Children(func() {
		// The lamp is a static dot: its state is the word beside it, and a
		// pulse would ask the window for frames while it records. A drawing
		// that animates with p.AnimationFrameRate also lowers the display's
		// own refresh rate on macOS, which paced every scroll at 30 fps.
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(uikit.RadiusRound), style.Background(dot), style.NoShrink(true))
		uikit.Small(state).Style(style.TextColor(style.Palette.Text), style.SingleLine(true))
		if addr != "" {
			uikit.Small("· "+addr).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
	})
	uikit.PopoverMenuButton(b, func(m *ui.Menu) {
		global := a.actions()
		listener := pick(global, "capture.start")
		var items []action
		if running {
			listener = pick(global, "capture.stop")
			items = append(items, note(locales.CaptureListeningAt(addr)))
			if canRecord {
				items = append(items, pick(global, "capture.recording"))
			}
		}
		proxy, _ := a.systemProxyStatus()
		https := locales.CaptureHttpsUnseen()
		if a.decryptedHTTPS() {
			https = locales.CaptureHttpsSeen()
		}
		actionMenu(m, append(items,
			do("capture.proxy-settings", locales.SystemProxy()+" · "+proxy, func() { a.openSettings(1) }),
			pick(global, "settings.https").as(https),
			pick(global, "network.diagnostics"),
			listener.in("controls"), pick(global, "app.settings").in("controls")))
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
	toggle := do("network.upstream-off", locales.UpstreamOff(), a.clearUpstream).when(a.upstream != "" || a.upstreamProblem != "" || a.upstreamCfg.Enabled(), locales.NoUpstreamProxy())
	if a.upstreamCfg.Disabled {
		toggle = do("network.upstream-on", locales.EnableUpstream(), a.enableUpstream)
	}
	return append(actions,
		do("network.custom", locales.CustomPresets(), a.openNetwork).in("throttle"),
		do("network.rules", locales.NetworkRules(), a.openNetworkRules).in("throttle"),
		do("network.upstream", locales.Upstream(), a.openUpstream).in("upstream"),
		toggle.in("upstream"),
	)
}

// footer is the window's status bar, as VS Code's: at its start the state
// that holds everywhere -- the proxy, its pause switch and the tools that
// are on -- and at its end what the current screen counts, with the
// notifications. Commands on one screen's list live in that screen's
// toolbar, not here.
func (a *app) footer() {
	p := &uikit.P
	// The footer has no window controls, so both ends keep SpaceL whatever
	// the title bar reports: its first item shares the sidebar's column and
	// its last stays clear of the window edge.
	ui.Row().Style(style.Height(uikit.HeightFooter), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Background(p.Window)).Children(func() {
		ui.Row().Style(style.NoShrink(true), style.Gap(uikit.SpaceXS), style.Align(style.Center)).Children(func() {
			a.proxyIndicator()
		})
		// The tools that are on follow the window, not one screen: a
		// breakpoint or a throttle is on everywhere.
		a.footerTools()
		tab := a.bottomPanel().tab
		uikit.FooterButton(locales.Console(), locales.ToggleConsoleTip(), func() bool { return tab.Get() == bottomConsole }, terminalIcon).
			OnClick(a.toggleConsole)
		ui.Spacer()
		// A Window progress task takes its place in the status bar, before
		// the counts, so its Cancel stays reachable.
		a.progressStatus()
		ui.Show(observeValue(func() bool { return len(a.flows) > 0 }).Get, func() {
			traffic := uikit.Small(derive(a.footerTrafficText).Get).Style(style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"), style.SingleLine(true))
			uikit.Tip(traffic, derive(a.footerTrafficTip).Get)
		})
		ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			ui.Show(derive(func() bool { return a.footerCountsText() != "" }).Get, func() {
				counts := uikit.Small(derive(a.footerCountsText).Get).Style(style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"), style.SingleLine(true))
				uikit.Tip(counts, derive(a.footerCountsTip).Get)
			})
			ui.Show(observeValue(func() bool { return a.dropped > 0 }).Get, func() {
				uikit.Small(derive(func() string { return locales.DroppedCount(int(a.dropped)) }).Get).
					Style(style.FontFeatures("tnum"), style.TextColor(style.Palette.Warning), style.SingleLine(true))
			})
			ui.Show(observeValue(func() bool { return a.scriptErrs > 0 }).Get, func() {
				uikit.Small(derive(func() string { return locales.ScriptErrors(int(a.scriptErrs)) }).Get).
					Style(style.FontFeatures("tnum"), style.TextColor(style.Palette.Warning), style.SingleLine(true))
			})
		})
		a.notificationButton()
	})
}

// trafficWindow is the span the footer's rates are read over: long
// enough that a burst does not spike the numbers, short enough that
// they fall back to zero soon after traffic stops.
const trafficWindow = 10 * time.Second

// trafficTotals sums the flows' bytes and the rates over the trailing
// window, sent up and received down.
func (a *app) trafficTotals(now time.Time) (sent, received, sentRate, receivedRate int64) {
	cutoff := now.Add(-trafficWindow)
	for _, f := range a.flows {
		up := int64(max(f.reqSize, len(f.reqBody)))
		down := int64(max(f.bytes, f.resSize))
		sent += up
		received += down
		if f.at.After(cutoff) {
			sentRate += up
			receivedRate += down
		}
	}
	secs := trafficWindow.Seconds()
	return sent, received, int64(float64(sentRate) / secs), int64(float64(receivedRate) / secs)
}

// footerTrafficText is the session traffic the footer reports: the
// recent rates and the total carried, as Proxyman's status bar does.
func (a *app) footerTrafficText() string {
	sent, received, sentRate, receivedRate := a.trafficTotals(time.Now())
	return fmt.Sprintf("↓ %s/s ↑ %s/s · %s", humanBytes(int(receivedRate)), humanBytes(int(sentRate)), humanBytes(int(sent+received)))
}

func (a *app) footerTrafficTip() string {
	sent, received, _, _ := a.trafficTotals(time.Now())
	return fmt.Sprintf("%s: ↓ %s · ↑ %s", locales.Traffic(), humanBytes(int(received)), humanBytes(int(sent)))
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
	case pageRunReport:
		return locales.RunnerResults(a.runner.completed, a.runner.failures)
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
			if d.protocol == "gRPC" && d.grpcUI != nil && d.grpcUI.session != nil {
				status = stateLabel(d.grpcUI.session.snapshot().state)
			} else if text := http.StatusText(r.Status); text != "" {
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
	case pageSettings:
		return ""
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
	view.scrollToEnd()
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
	panel func(anchor ui.Element)
	// menu opens a menu under the label. A folded chip uses open instead.
	menu   func(m *ui.Menu)
	danger bool
}

// footerChips are the tools that are on and the Host profiles, in the order
// the footer shows them. A tool is in this list exactly when it is doing
// something, so the bar says what is on rather than what exists.
func (a *app) footerChips() []footerChip {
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
	if chip, ok := a.scenarioChip(); ok {
		chips = append(chips, chip)
	}
	// A Host profile that is on says which one, and nothing is said while none
	// is: a chip that reads "Off" is a switch for a feature nobody turned on.
	if hostsLabel := a.hostsLabel(); hostsLabel != "" {
		hosts := footerChip{id: "hosts", label: hostsLabel, openLabel: locales.HostProfiles(),
			tip: locales.SwitchHostProfiles(), keys: hostsKeys(), icon: hostsIcon, off: a.hostsOff}
		hosts.open = func() { a.profiles.menuOpen = !a.profiles.menuOpen }
		hosts.panel = func(anchor ui.Element) {
			ui.PopoverBase(anchor, bindField(&a.profiles.menuOpen), func(panel ui.Element) {
				uikit.PopoverPanel(panel).Style(style.Width(320), style.Padding(uikit.SpaceM), style.Gap(uikit.SpaceXS),
					style.Margin(uikit.SpaceS, 0, 0, 0))
				a.hostsMenu()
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
			open: a.openUpstream, off: a.clearUpstream})
	} else if a.upstream != "" {
		chips = append(chips, footerChip{id: "upstream", label: locales.ShellUpstream(), tip: locales.EditUpstreamProxySettings(), icon: upstreamIcon,
			open: a.openUpstream, off: a.clearUpstream})
	}
	return chips
}

// footerTools draws the tools that are on at the footer's end. A chip that
// does not fit folds into a count, which opens the same chips as a menu: the
// bar never scrolls sideways or hides what is on behind a fade.
func (a *app) footerTools() {
	// The tools that are on change as the reader turns them on and off; the
	// strip is made anew when the set does, never on a clock tick.
	key := derive(func() string {
		var b strings.Builder
		for _, chip := range a.footerChips() {
			b.WriteString(chip.id)
			b.WriteByte(0)
			b.WriteString(chip.label)
			b.WriteByte(0)
			if chip.danger {
				b.WriteByte('!')
			}
		}
		return b.String()
	})

	ui.DynamicOn(key.Get, func(string) {
		a.footerToolsNow()
	})
}

// footerToolsNow draws the chips footerTools found in the room it has.
func (a *app) footerToolsNow() {
	chips := a.footerChips()
	if len(chips) == 0 {
		return
	}
	gap := uikit.SpaceXS
	room := a.footerRoom()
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
	ui.Row().Style(style.NoShrink(true), style.Gap(gap), style.Align(style.Center)).Children(func() {
		for _, chip := range chips[:show] {
			footerChipRow(chip)
		}
		if rest := chips[show:]; len(rest) > 0 {
			b := uikit.FooterButton(footerMoreLabel(len(rest)), locales.HiddenTools(), false).Style(style.Gap(uikit.SpaceXS)).Children(func() {
				ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			})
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
func (a *app) footerRoom() float32 {
	padding, gap := 2*uikit.SpaceL, uikit.SpaceM
	room := a.windowWidth - padding - 4*gap
	room -= paneTextWidth(a.footerCountsText(), uikit.TextSmall, 400)
	room -= uikit.IconInline + uikit.SpaceXS + paneTextWidth(locales.Console(), uikit.TextSmall, 400) + 2*uikit.Scaled(uikit.ControlPaddingXSmall)
	// The proxy state and its pause switch at the start, the notifications
	// at the end.
	room -= uikit.WidthPicker + uikit.HeightRowAction + uikit.HeightControl + 2*gap
	return max(room, 0)
}

// footerChipWidth is how wide one tool chip is: its icon, its label, the
// button that turns it off and the chip's own padding.
func footerChipWidth(chip footerChip) float32 {
	return 2*uikit.SpaceS + uikit.IconInline + uikit.SpaceXS + paneTextWidth(chip.label, uikit.TextSmall, 400) + 20
}

// footerMoreWidth is how wide the count of folded tools is.
func footerMoreWidth(n int) float32 {
	return paneTextWidth(footerMoreLabel(n), uikit.TextSmall, 400) + 2*uikit.Scaled(uikit.ControlPaddingXSmall) + uikit.IconInline + uikit.SpaceXS
}

func footerMoreLabel(n int) string { return fmt.Sprintf("+%d", n) }

// footerChipRow draws one tool that is on: its label opens the editor that
// changes it, and the close button turns it off. The bar stays quiet until the
// pointer reaches the chip.
func footerChipRow(chip footerChip) {
	p := &uikit.P
	ink := style.Palette.TextMuted
	if chip.danger {
		ink = style.Palette.Danger
	}
	row := ui.Row().Key(chip.id).Style(style.Height(uikit.HeightControlSmall), style.Align(style.Center), style.Radius(uikit.RadiusInner),
		style.Hover(style.Background(p.MutedHover)))
	row.Children(func() {
		open := chip.openLabel
		if open == "" {
			open = locales.ActiveTool(chip.label)
		}
		label := uikit.ToolbarButton(open, chip.tip, false, chip.keys...).
			Style(style.Height(uikit.HeightControlSmall),
				style.PaddingStart(uikit.SpaceS), style.PaddingEnd(uikit.SpaceHair), style.FontSize(uikit.Scaled(uikit.TextSmall))).
			Children(func() {
				ui.Icon(chip.icon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
				uikit.Small(chip.label).Style(style.MaxWidth(260), style.SingleLine(true))
				if chip.panel != nil || chip.menu != nil {
					ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
				}
			})
		label.Style(style.TextColor(ink)).Value(chip.label)
		if chip.panel != nil {
			if chip.open != nil {
				label.OnClick(act(chip.open))
			}
			chip.panel(label)
		} else if chip.menu != nil {
			uikit.PopoverMenuButton(label, chip.menu)
		} else if chip.open != nil {
			label.OnClick(act(chip.open))
		}
		if chip.off == nil {
			return
		}
		offLabel, offTip := chip.offLabel, chip.offTip
		if offLabel == "" {
			offLabel, offTip = locales.DisableTool(chip.label), locales.TurnOffTool(chip.label)
		}
		close := uikit.IconButton(offLabel, offTip, closeIcon).
			Style(style.Width(uikit.HeightControlSmall-4), style.Height(uikit.HeightControlSmall-4), style.Radius(uikit.RadiusInner))
		if chip.danger {
			close.Style(style.TextColor(ink))
		}
		close.OnClick(act(chip.off))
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
	}
	if runtime.GOOS == "darwin" {
		oneClick = append(oneClick, pick(global, "network.ios"))
	}
	oneClick = append(oneClick, pick(global, "network.java"), pick(global, "network.electron"))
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
		pick(global, "hosts.manage").as(locales.HostProfiles2()).in("lists"),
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
		do("capture.clear-choice", locales.ClearChoice(), func() { a.chosen.Clear() }).in("files"),
		do("session.save-as", locales.SaveSession(), func() { a.saveSession() }).in("files"),
		pick(global, "session.open").in("files"),
		pick(global, "capture.import-har").in("files"),
		pick(global, "capture.import-session").in("import"),
		pick(global, "capture.import-proxyman-folder").in("import"),
		pick(global, "rules.import-charles").in("import"),
		pick(global, "collection.import"),
		pick(global, "collection.export"),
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
