package app

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/linkedmap"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// desktopWorkbench owns presentation, not the capture view's filters or choice.
// Focusing an inspector is temporary; only the normal layout is persisted.
type desktopWorkbench struct {
	layout        string
	sidePercent   float32
	resizing      *ui.Signal[bool]
	leftSize      *uikit.DragSize
	rightSize     *ui.Signal[float32]
	sidebarHidden bool
	focused       bool
	sideBySide    bool
	// captureSplit is whether a second capture view sits beside the first;
	// captureGroups holds each group's saved conditions and captureFocus
	// which group has the keyboard. They mirror views.groups in settings.
	captureSplit        bool
	captureGroups       []savedCaptureFilter
	captureFocus        int
	captureGroupPercent float32
	paletteOpen         bool
	query               string
	command             int
	// paletteHistory is the in-memory quick-open recency list. LRUCache
	// keeps the oldest entries at the front, so ranking walks its keys in
	// reverse to put the most recently chosen row first.
	paletteHistory *linkedmap.LRUCache[string, struct{}]
	// paletteHistoryGen changes when a row is used so cached asset rankings
	// are re-sorted as recency changes.
	paletteHistoryGen uint64
	inspector         ui.Element
	content           ui.Element
	menuAction        string
	menuState         menuInputs
	menuItems         map[string]*mygo.MenuItem
	// menuQuit is the app menu's Quit item. Its role gives it the platform's
	// accelerator, which the tray shows too.
	menuQuit *mygo.MenuItem
	// commandList holds the commands built in one view pass.
	commandList []action
	// listFocusAsked is set once the traffic list took the keys for this
	// visit to LIVE, so Tab can leave it again.
	listFocusAsked bool
	// navigation is the Go Back / Go Forward history. It is recorded once a
	// frame here, after the app has reconciled its documents and selection.
	navigation navigationStack
}

func (w *desktopWorkbench) openPalette() {
	w.paletteOpen, w.query, w.command = true, "", 0
}

// workspaceWidth is the room the main column has beside the sidebar, before
// the request workspace's own right sidebar takes its share.
func (a *app) workspaceWidth() float32 {
	width := a.windowWidth
	if a.inspectorInWindow {
		return width
	}
	if a.sidebarShown() {
		width -= a.sidebarWidth + 6
	}
	return width
}

// contentWidth is the room the request editor itself has: the main column
// less the right sidebar when it is open.
func (a *app) contentWidth() float32 {
	width := a.workspaceWidth()
	if a.rightSidebarShown() {
		width -= clampRightSidebar(cmp.Or(a.rightSidebar.width, 280)) + 1
	}
	return width
}

// sidebarMinWidth is the narrowest window that keeps the sidebar beside the
// content: under it the sidebar steps aside on its own, and comes back with
// the choice it was left with when the window widens again.
const sidebarMinWidth = 860

// sidebarShown: the sidebar stays beside every screen, except while it is
// hidden, the inspector has the window, the run records (three columns of
// their own, closed with their Close button) need it, or the window is too
// narrow to hold it beside what it frames. Settings takes the window too:
// its categories are its own navigation.
func (a *app) sidebarShown() bool {
	return !a.workbench.sidebarHidden && !(a.workbench.focused && a.page.capture()) &&
		a.windowWidth >= sidebarMinWidth && a.page != pageRuns && a.page != pageRunReport && a.page != pageSettings
}

// Keep discrete layout choices stable during a drag. Flex sizing still follows
// the divider; on release each control reads its final measured width.
func (w *desktopWorkbench) layoutSize(size ui.Reader[ui.Size]) ui.Reader[ui.Size] {
	if w.resizing == nil {
		return size
	}
	var last ui.Size
	return ui.NewMemo(func() ui.Size {
		if !w.resizing.Get() || last.Width == 0 {
			last = size.Get()
		}
		return last
	})
}

func (a *app) desktopContent() {
	c := ui.Current()
	w := &a.workbench
	// Even an explicitly requested side inspector yields on small windows.
	// It returns, with its own divider position, when there is room again.
	if w.sidePercent == 0 {
		w.sidePercent = 64
	}
	// The screen is made again when what it is changes: the page, and for
	// the capture page the shape its list and inspector take. Everything
	// inside follows the model on its own.
	key := derive(func() contentKey {

		guide := a.guide && (len(a.flows) > 0 || !a.captureCleared && !a.recordingPaused)
		k := contentKey{
			page: a.page, focused: w.focused, detached: a.inspectorDetached,
			guide: guide, noFlows: len(a.flows) == 0, split: a.views.split,
			sideBySide: w.layout == "right" && a.contentWidth() >= 1000, protobuf: a.currentShowsProtobuf(),
		}
		if a.page == pageAPI {
			k.apiChoice = a.apiChoice
		}
		if k.split {
			// Each split toolbar and table is bound to its own view pointer.
			k.groups = a.views.groups
		}
		return k
	})

	var inspectorOnly bool
	screen := func(k contentKey) {
		// Switching out of inspector-only mode recreates the lists. Wait
		// for the active group's new rows rather than focusing the old ones.
		if inspectorOnly && k.page.capture() && !k.focused {
			c.Post(func() {
				view := a.views.activeView()
				if view != nil && view.list.Valid() && !c.FocusTakesText() && !a.dialogShown() {
					view.list.Focus()
					view.rows.ScrollTo(view.traffic.position(a.visible, a.picked), 0)
				}
			})
		}
		inspectorOnly = k.page.capture() && k.focused && !k.detached
		available := a.contentWidth()
		w.sideBySide = w.layout == "right" && available >= 1000
		switch a.page {
		case pageRunReport:
			a.runReportView(ui.Untrack(c.Theme))
		case pageRuns:
			if !a.experiments.open {
				a.experimentsView(ui.Untrack(c.Theme), true)
			}
		case pageAPI:
			a.apiView(ui.Untrack(c.Theme))
		case pageRequest:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				a.documentHeader(ui.Untrack(c.Theme))
				a.composeView(ui.Untrack(c.Theme))
			})
		case pageSession:
			a.sessionsView(ui.Untrack(c.Theme))
		case pageDiagnostics:
			a.diagnosticsView(ui.Untrack(c.Theme))
		case pageOverview:
			a.overviewView(ui.Untrack(c.Theme))
		case pageDiff:
			a.diffWorkspaceView(ui.Untrack(c.Theme))
		case pageSettings:
			a.settingsPage(ui.Untrack(c.Theme))
		default:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				ui.Shortcut(0, ui.KeyEscape, act(a.popFocus))
				if w.focused && !a.inspectorDetached {
					ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, ui.Untrack(c.Theme).Space(uikit.SpaceL)), style.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						a.actionButton("view.focus-inspector", locales.BackToList())
						uikit.Meta(locales.InspectorFocusCtrlCmdShift())
					})
					a.detail()
					w.inspector.AutoFocus()
					return
				}
				if k.guide {
					// Completion runs once, here, and whoever is drawn next
					// only displays the result: the full page while there is
					// no traffic, the banner once there is.
					a.advanceGuide()
					if a.guide && len(a.flows) == 0 {
						a.setupGuide()
						return
					}
				}
				if a.views.split && !w.focused && !a.inspectorDetached {
					a.captureSplitView(available)
					return
				}
				table := func() { a.captureTableRegion() }
				// A filter that hides every row takes the inspector away and
				// gives the empty state the room: the search field keeps the
				// keyboard because neither the toolbar nor the split is made
				// again.
				emptyList := func() bool { return len(a.visible) == 0 && !a.activity.active() }
				dynamicDetail := func() {
					ui.Show(derive(func() bool { return !emptyList() }), func() { a.detail() })
				}
				chrome := func(width float32) {
					a.captureToolbar(c.Theme(), width)
					a.guideBanner(c.Theme())
					a.certificateBanner(c.Theme())
				}
				// A filter that hides every row must not remake the screen: the
				// search field would lose the keyboard being typed into it, and
				// with it the suggestions. Only a capture that never had a row
				// turns the list empty on its own, and that is keyed above.
				// Keep the plot and its pointer capture in the same split while
				// a brush passes through an interval with no matching requests.
				if a.inspectorDetached {
					// The inspector has its own window; the table takes the
					// room the split would have given it.
					chrome(0)
					table()
				} else if len(a.flows) == 0 {
					// No capture at all: there is no inspector to show, and a
					// split keeps its second pane's minimum width beside the
					// table, which left the empty screen short of the window
					// with a divider in the blank column. Nothing can join the
					// list while the field is typed in, so the table takes the
					// window and the search keeps its place.
					a.syncDetail()
					chrome(0)
					table()
				} else if w.sideBySide {
					// The toolbar belongs to the list, so it ends at the list's
					// edge and the inspector's header starts in the same row
					// instead of under an empty band.
					listWidth := available * w.sidePercent / 100
					list := func() { chrome(listWidth); table() }
					split := a.panelSplit(bindField(&w.sidePercent), 64, list, dynamicDetail, false)
					split.Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
					// Request panes can collapse their tabs into a menu. The tunnel
					// keeps both tabs and its actions directly accessible.
					tunnel := derive(func() bool {
						f, ok := a.current()
						return ok && f.kind == "connect"
					})

					ui.Effect(func() {
						limits := ui.SplitLimits{FirstMin: 320}
						if tunnel.Get() {
							limits.SecondMin = uikit.Scaled(320)
						}
						split.Limits(limits)
					})
				} else {
					chrome(0)
					percent, reset := &a.tablePercent, float32(44)
					if a.currentShowsProtobuf() {
						if a.protobufTablePercent == 0 {
							a.protobufTablePercent = 34
						}
						percent, reset = &a.protobufTablePercent, 34
					}
					split := uikit.SplitVerticalPercent(bindField(percent), table, dynamicDetail)
					split.OnDragChange = w.resizing.Set
					split.Reset(reset).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
				}
			})
		}
	}
	content := func() {
		a.tabBar(ui.Untrack(c.Theme))
		ui.DynamicOn(key.Get, screen)
	}
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(content)
}

// contentKey is what the main screen's shape follows.
type contentKey struct {
	page                                     page
	groups                                   [2]int
	focused, detached, guide, noFlows, split bool
	sideBySide, protobuf                     bool
	// apiChoice is the contract the API screen shows: switching contracts
	// replaces the screen, as switching pages does.
	apiChoice string
}

var captureKinds = []string{"All", "HTTP", "HTTPS", "WebSocket", "SSE", "JSON", "Images", "HTML", "Form", "XML", "JS", "CSS", "Media", "h1", "h2"}

// captureProtocols are the filters the toolbar shows as chips; the rest are
// in its type menu.
var captureProtocols = captureKinds[:8]

// protocolChipLabel is the short name a type chip shows: WS for WebSocket,
// the localized name otherwise.
func protocolChipLabel(name string) string {
	if name == "WebSocket" {
		return "WS"
	}
	return optionLabel(name)
}

// protocolChipsWidth is the room the type chips need with every label
// whole: its text, the padding on both sides, and the gaps between.
func protocolChipsWidth(kinds []string) float32 {
	c := ui.Current()
	t := c.Theme()
	var width float32
	for i, name := range kinds {
		if i > 0 {
			width += t.Space(uikit.SpaceHair)
		}
		width += 2*t.Space(uikit.SpaceXS) + paneTextWidth(protocolChipLabel(name), uikit.TextMeta, 400)
	}
	return width
}

// searchPlaceholder is what the search field says it searches. The whole
// sentence names the operators the field takes; a field too narrow for it says
// only what it searches, because a cut-off word reads as a broken field.
func searchPlaceholder(w float32) string {
	placeholder := locales.SearchPlaceholder()
	if w > 0 && paneTextWidth(placeholder, uikit.TextBody, 400) > w-12 {
		placeholder = locales.SearchHostOrPath()
		if paneTextWidth(placeholder, uikit.TextBody, 400) > w-12 {
			return locales.Search()
		}
	}
	return placeholder
}

func (a *app) toolbarConditions(view *captureView) (captureConditions, string) {
	if a.views.split {
		return view.captureConditions, view.body
	}
	return conditionsOf(a), a.views.bodyFilter()
}

func (a *app) quickFilters(status, duration string) []action {
	toggle := func(label string, field *string, current, value string, allowed bool) action {
		return do("capture.quick", label, func() {
			if *field == value {
				*field = ""
			} else {
				*field = value
			}
			a.views.capture(a)
			a.applyFilter()
		}).checked(checkbox(current == value)).when(allowed, locales.CaptureCustomCondition()).in("quick")
	}
	// Never replace a more specific condition entered in the search field.
	family := status == "" || status == "4xx" || status == "5xx"
	return []action{
		toggle(locales.CaptureClientErrors(), &a.filterStatus, status, "4xx", family),
		toggle(locales.CaptureServerErrors(), &a.filterStatus, status, "5xx", family),
		toggle(locales.CaptureSlowFilter(), &a.filterTriage.Duration, duration, slowQuery, duration == "" || duration == slowQuery),
	}
}

var trafficShortcutLabels = [...]string{"4xx", "5xx", "≥1 s"}

func (a *app) trafficShortcuts(t *ui.Theme, view *captureView) {
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceHair)), style.NoShrink(true), style.Align(style.Center),
		style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceHair)), style.Radius(uikit.RadiusControl), style.Background(uikit.P.Muted)).Children(func() {
		ui.DynamicOn(derive(func() [2]string {
			c, _ := a.toolbarConditions(view)
			return [2]string{c.status, c.triage.Duration}
		}).Get,

			func(current [2]string) {
				for i, f := range a.quickFilters(current[0], current[1]) {
					label := trafficShortcutLabels[i]
					button := uikit.FilterChip(label, f.check == checkOn).Label(locales.QuickFilterNamed(label)).
						Style(style.Padding(0, t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusControl), style.Shadow(style.BoxShadow{})).Disabled(!f.enabled)
					if f.check == checkOn {
						button.Style(style.Background(t.Surface), style.TextColor(t.Text))
					}
					uikit.Tip(button, f.hint()).OnClick(a.groupAction(view, f.run))
				}
			})
	})
}

func shortcutChoices(text string, caret int) []queryChoice {
	if !strings.Contains(text, "@") || isExpression(text) {
		return nil
	}
	for _, token := range tokenizeQuery(text) {
		if !strings.HasPrefix(token.raw, "@") {
			continue
		}
		start := utf8.RuneCountInString(text[:token.start])
		if caret <= start || caret > start+utf8.RuneCountInString(token.raw) {
			continue
		}
		prefix := strings.ToLower(string([]rune(token.raw)[:caret-start]))
		var out []queryChoice
		for _, term := range shortcutTerms {
			if strings.HasPrefix(term.name, prefix) && term.name != token.raw {
				out = append(out, queryChoice{value: text[:token.start] + term.name + text[token.end:], caret: start + len(term.name), text: term.name, hint: term.hint()})
			}
		}
		return out
	}
	return nil
}

func (a *app) captureToolbar(t *ui.Theme, listWidth float32) {
	view := a.views.activeView()
	a.focusBar(t, view)
	// Both fields outlive the draw pass that lent their group the app's
	// fields. Only the single-pane toolbar follows the current view.
	readQuery := func() string {
		c, _ := a.toolbarConditions(view)
		return c.query
	}
	readKind := func() int {
		c, _ := a.toolbarConditions(view)
		return c.chip
	}
	conditionsActive := func() bool {
		c, body := a.toolbarConditions(view)
		return c.active(body)
	}
	// Only offer a handoff when the rule can represent the entire pane.
	ruleSource := func() string {
		group := view
		if !a.views.split {
			group = a.views.activeView()
		}
		if group != nil && len(group.focus) != 0 {
			return ""
		}
		c, body := a.toolbarConditions(view)
		return c.ruleExpression(body)
	}
	canCreate := derive(func() bool { return ruleSource() != "" })
	width := a.contentWidth()
	// The list's own width, not the window's: with the inspector beside the
	// table, the toolbar ends at the table's edge.
	rowWidth := width
	if listWidth > 0 {
		rowWidth = listWidth - 2*t.Space(uikit.SpaceL)
	}
	// The initial estimate gives way to the actual pane after layout, including
	// when a user drags either divider without remounting the search field.
	bar := ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border))
	size := a.workbench.layoutSize(bar.Size())
	toolbarWidth := func() float32 {
		if w := size.Get().Width; w > 0 {
			return w - 2*t.Space(uikit.SpaceL)
		}
		return rowWidth
	}
	inlineRule := func() bool { return toolbarWidth() >= 620 && canCreate.Get() }
	createRule := a.groupAction(view, func() {
		if source := ruleSource(); source != "" {
			a.ruleFromSearch(source)
		}
	})
	// Keep the stored indexes: the extended strip runs through Media, with
	// HTTP versions remaining in the menu. Only rebuild the type control.
	shortWidth, fullWidth := protocolChipsWidth(captureProtocols), protocolChipsWidth(captureKinds[:13])
	sizeMeta := uikit.Scaled(uikit.TextMeta)
	followLabel := max(paneTextWidth(locales.AutoSelectOn(), sizeMeta, 400), paneTextWidth(locales.AutoSelectOff(), sizeMeta, 400),
		paneTextWidth(locales.AutoSelectNew("+99"), sizeMeta, 400))
	// Budget the actual chips, divider and gaps. A field-sized placeholder
	// crowds the last-request time out on platforms with wider text.
	shortcutsWidth := uikit.HairlineWidth + 2*t.Space(uikit.SpaceM) + 4*t.Space(uikit.SpaceHair)
	for _, label := range trafficShortcutLabels {
		shortcutsWidth += paneTextWidth(label, sizeMeta, 400) + 2*t.Space(uikit.SpaceM)
	}
	// Keep the protocol shortcuts before expanding the follow icon to text.
	fixedWidth := 4*(uikit.HeightControl+t.Space(uikit.SpaceM)) + t.Space(uikit.SpaceM) + uikit.WidthField
	freeWidth := func() float32 {
		room := toolbarWidth() - fixedWidth
		if toolbarWidth() >= 900 {
			room -= shortcutsWidth
		}
		return room
	}
	// Choose from the pane's measured width. A brush adds a chip but must
	// never resize or remount the plot under the pointer.
	followWidth := followLabel + t.Space(uikit.SpaceXS)
	activityWidth := ui.NewMemo(derive(func() float32 {
		c, body := a.toolbarConditions(view)
		c.activity = activityRange{}
		if toolbarWidth() < 760 || c.active(body) || !a.activityDrawn() {
			return 0
		}
		if toolbarWidth() < 1000 || freeWidth() < shortWidth+followWidth+uikit.WidthWide {
			return uikit.WidthWide - uikit.HeightControl*3
		}
		return uikit.WidthWide
	}).Get)
	showFollowLabel := func() bool {
		return toolbarWidth() >= 620 && freeWidth()-activityWidth.Get() >= shortWidth+followWidth
	}
	stripCount := func() int {
		room := freeWidth()
		if showFollowLabel() {
			room -= followWidth
		}
		// The time range remains a chip even when another condition hides the plot.
		c, body := a.toolbarConditions(view)
		// Editing a chip moves it into the input. Reserve its trailing controls
		// before the type strip expands, rather than waiting for the next layout.
		if c.query != "" {
			room -= uikit.WidthWide - uikit.WidthField
		}
		if inlineRule() {
			room -= uikit.WidthField
		}
		if c.activity.active() {
			room -= uikit.WidthField
		}
		// A host-qualified path can fill the usual chip allowance on its own.
		if c.triage.Folder != "" || c.triage.Endpoint != "" {
			rest := c.triage
			rest.Folder, rest.Endpoint = "", ""
			if rest != (captureTriage{}) || c.status != "" || c.header != "" || body != "" {
				room -= uikit.WidthWide
			}
		}
		if width := activityWidth.Get(); width > 0 {
			room -= width
		} else if c.any || c.triage != (captureTriage{}) || c.status != "" || c.header != "" || body != "" {
			room -= uikit.WidthWide
		} else if c.active(body) {
			room -= uikit.HeightControl * 2
		}
		// Leave room for the longer search hint before extending the strip.
		if readKind() >= 13 {
			return 0
		}
		if room >= fullWidth && (toolbarWidth() >= 900 || room >= fullWidth+uikit.WidthWide/2) {
			return 13
		}
		if room >= shortWidth && readKind() < len(captureProtocols) {
			return len(captureProtocols)
		}
		return 0
	}
	bar.Children(func() {
		row := ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Grow(1), style.MinWidth(0))
		row.Children(func() {
			// The field's sides take SearchField's inset, so chips and the
			// placeholder clear its edge.
			box := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(uikit.HeightPaneSearch), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center))
			boxSize := box.Size()
			uikit.FieldFace(box).Children(func() {
				mode := derive(func() searchMode { c, _ := a.toolbarConditions(view); return c.mode })
				modes := []struct {
					id         searchMode
					name, hint string
				}{
					{"", locales.CaptureSearchAuto(), locales.CaptureSearchAutoHint()},
					{textSearch, locales.SearchText(), locales.SearchPlaceholder()},
					{wildcardSearch, locales.Wildcard(), locales.CaptureSearchWildcard()},
					{regexSearch, locales.Regex(), locales.CaptureSearchRegex()},
				}
				label := func() string {
					for _, item := range modes {
						if item.id == mode.Get() {
							return item.name
						}
					}
					return locales.CaptureSearchAuto()
				}
				selector := uikit.ToolbarSelect(label, func(m *ui.Menu) {
					for _, item := range modes {
						m.Item(item.name).Subtitle(item.hint).Checked(label() == item.name).OnClick(a.groupAction(view, func() {
							a.queryMode = item.id
							a.applyQuery()
							a.search.Focus()
						}))
					}
				}).Label(locales.CaptureSearchMode()).Style(style.NoShrink(true))
				modeSize := selector.Size()
				// Chips first, then the input: a condition is narrowed one
				// token at a time and stays where it was put.
				ui.Show(derive(conditionsActive).Get, func() {
					// The strip takes the room its chips need, down to what the
					// input leaves it; its thumb sits on the field's edge, under
					// the chips' text rather than over their buttons.
					ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill)).ScrollbarInsets(style.Edges{Top: 0, Right: 0, Bottom: -4, Left: 0}).Children(func() {
						a.captureConditions(view, func() float32 {
							room := boxSize.Get().Width - modeSize.Get().Width - uikit.HeightControl*4
							if boxSize.Get().Width >= uikit.WidthWide && len(a.flows) > 0 {
								room -= uikit.HeightControl * 2
							}
							return max(uikit.HeightChip*2, room)
						})
					})
				})
				if a.views.sourceCounts == nil {
					a.views.sourceCounts = ui.NewSignal(struct{}{})
				}
				// The query field carries its own tokens and completion popup,
				// so it takes the combobox base rather than the ready-made field.
				query := observeValue(readQuery)
				cb := uikit.ComboboxBase(query)
				// The long placeholder steps down to the short one once the
				// field is laid out too narrow for it.
				fieldSize := cb.Input.Element.Size()
				in := cb.Input.Placeholder(func() string {
					if fieldSize.Get().Width < uikit.HeightControl*2 {
						return ""
					}
					return searchPlaceholder(fieldSize.Get().Width)
				})
				// The chips mount before the input when a condition commits:
				// its key keeps the field, and the focus in it, across that.
				in.Element.Key("capture-search-input" + a.captureSearchKey)
				// The field is what the search shortcut focuses and what a
				// narrow window measures its placeholder against.
				in.Ref(&a.search)
				if a.views.split {
					focused := ui.NewSignal(false)
					in.FocusBind(focused, true)
					ui.Watch(focused.Get, func(on, _ bool) {
						if on && a.views.activeView() != view {
							a.focusCaptureView(view)
							changed()
						}
					})
				}
				in.Label(locales.SearchHostOrPath())
				inputMin := derive(func() float32 {
					// Keep the chip's remove button visible before reserving placeholder space.
					if conditionsActive() && readQuery() == "" {
						return uikit.HeightRowAction
					}
					return min(120, toolbarWidth()/6)
				}).Get

				problem := observeValue(func() string {
					if a.views.split {
						return cmp.Or(view.queryProblem, view.searchProblem)
					}
					return cmp.Or(a.queryProblem, a.searchProblem)
				})
				search := uikit.Tip(in.Element, func() string { return cmp.Or(problem.Get(), locales.SearchHostAndPathIncluding()) }).
					Style(style.Height(uikit.HeightPaneSearch), style.Padding(0, t.Space(uikit.SpaceXS)), style.Grow(1), style.MinWidth(inputMin), style.BorderWidth(0)).
					FocusRing(false)
				search.OnShortcut(0, ui.KeyEscape, a.groupAction(view, a.clearQuery))
				search.Style(style.When(func() bool { return problem.Get() != "" }, style.TextColor(t.Danger)))
				// A caret asked for by a chip or another view's handoff lands
				// here once the field shows. The field takes the model's text
				// after the bindings run, so the caret follows the text: set
				// from the tick, it would land in the old text and be
				// clamped to its length.
				ui.Watch(query.Get, func(text string, _ string) {
					if a.queryCaret == nil || a.views.split && a.views.activeView() != view {
						return
					}
					at := min(*a.queryCaret, utf8.RuneCountInString(text))
					in.SetTextSelection(at, at)
					a.queryCaret = nil
				})
				// A closed list leaves Up/Down to the field's filter history.
				searchCaret := func() [2]int {
					caret, _ := in.TextSelection()
					return [2]int{caret, caret}
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if a.filterHistory.textKey(k, searchCaret()) {
						return true
					}
					// Down past the history, with no suggestions open, goes
					// on to the requests, as it did before the field
					// suggested anything.
					if k.Key == ui.KeyDown && !cb.Open() {
						act(a.focusTraffic)()
						return true
					}
					return false
				})
				submit := a.groupAction(view, func() {
					a.query = query.Peek()
					a.rememberFilterHistory(a.query)
					a.commitQuery()
					query.Set(a.query)
					if a.queryProblem == "" && a.searchProblem == "" {
						a.focusTraffic()
					}
				})
				uikit.ComboboxPopup(cb, func(panel ui.Element) {
					panel.Style(style.Padding(t.Space(uikit.SpaceXS)), style.Margin(t.Space(uikit.SpaceS), 0, 0, 0))
					// The options follow the prefix under the caret as it is
					// typed; a choice completes the whole query in place.
					cursor := observeValue(func() int { at, _ := in.TextSelection(); return at })
					ui.For(func() []queryChoice {
						caret, text := cursor.Get(), query.Get()
						if choices := shortcutChoices(text, caret); len(choices) > 0 {
							return choices
						}
						if mode.Get() != "" || strings.HasPrefix(text, "@") {
							return nil
						}
						_, _, prefix := queryTokenAt(text, caret)
						suggestions := a.querySuggestions(prefix, !cb.Filtering())
						out := make([]queryChoice, 0, min(len(suggestions), maxQuerySuggestions))
						// The combobox chooses its first item on Enter. A literal
						// like "image" must remain searchable even with suggestions.
						if prefix != "" && !isExpression(text) && prefix == text {
							out = append(out, queryChoice{value: text, caret: caret, text: prefix, hint: locales.SearchEverywhere(), submit: true})
							body := "body:" + queryValue(text)
							suggestions = slices.Insert(suggestions, min(1, len(suggestions)), querySuggestion{body, locales.SearchBodyOnly()})
						} else if len(suggestions) > 0 && isExpression(text) && problem.Get() == "" {
							out = append(out, queryChoice{value: text, caret: caret, text: prefix, hint: locales.Apply(), submit: true})
						}
						for _, suggestion := range suggestions[:min(len(suggestions), maxQuerySuggestions-len(out))] {
							q, at := completeQuery(text, caret, suggestion.text)
							out = append(out, queryChoice{value: q, caret: at, text: suggestion.text, hint: suggestion.hint})
						}
						return out
					}, func(choice queryChoice) string { return choice.value }, func(choice queryChoice) {
						// The option reads as the whole query it completes
						// to: the keyboard and assistive technology name the
						// row by what choosing it writes.
						item := cb.Item(choice.value).Label(choice.value).Style(
							style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)),
							style.Gap(t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusInner), style.Align(style.Center),
							style.Checked(style.Background(uikit.P.Accent), style.TextColor(style.Palette.Text)),
							style.Hover(style.Background(style.Palette.SurfaceHover)))
						item.Children(func() {
							uikit.Mono(choice.text).Style(style.TextColor(t.Text), style.SingleLine(true), style.Grow(1))
							uikit.Meta(choice.hint).Style(style.SingleLine(true))
						})
						if choice.submit {
							item.OnClick(submit)
							return
						}
						item.OnClick(a.groupAction(view, func() {
							a.query = choice.value
							in.SetTextSelection(choice.caret, choice.caret)
							if queryNeedsValue(choice.text) || !a.commitQuery() {
								a.applyQuery()
							}
							if queryNeedsValue(choice.text) {
								cb.Suggest()
							}
						}))
					})
				})
				in.OnChange(a.groupAction(view, func() {
					if a.queryMode == legacySearch {
						a.queryMode = ""
					}
					a.query = query.Peek()
					a.applyQuery()
				}))
				in.OnSubmit(submit)
				// Leaving the field applies what was typed, as Enter does:
				// once it is gone its text could hold a filter nothing commits.
				in.OnFocusLeave(act(func() { a.rememberFilterHistory(readQuery()) }))
				// A condition typed or brushed after the field was made adds
				// the way out of all of them.
				ui.Show(derive(func() bool { return readQuery() != "" || conditionsActive() }).Get, func() {
					ui.Show(derive(func() bool { return boxSize.Get().Width >= uikit.WidthWide && len(a.flows) > 0 }).Get, func() {
						shown := func() int {
							if a.views.split {
								return len(view.visible)
							}
							return len(a.visible)
						}
						count := uikit.Meta(derive(func() string { return fmt.Sprintf("%d / %d", shown(), len(a.flows)) }).Get).Style(style.NoShrink(true))
						uikit.Tip(count, derive(func() string { return locales.ShownOfCaptured(shown(), len(a.flows)) }).Get)
					})
					uikit.RowIconButton(locales.ResetAll(), locales.ResetAllConditions(), closeIcon).OnClick(a.groupAction(view, func() { a.views.resetFilters(a) }))
				})
				// The conditions the field cannot spell -- the dialog's own
				// fields, the time range -- open from the field's end, so the
				// search is the one way to narrow the list.
				uikit.RowIconButton(locales.Filters(), locales.StatusHeaderBodyMethodDuration(), filterIcon).OnClick(a.groupAction(view, a.openFilter))
			})
			ui.Show(inlineRule, func() {
				button := uikit.ToolbarButton(locales.SearchCreateRule(), "", false).Style(style.NoShrink(true))
				button.Children(func() { uikit.Caption(locales.SearchCreateRule()) })
				button.OnClick(createRule)
			})
			// The strip and its type control are chosen from the bar's width
			// and the conditions the field holds: either one changes, and the
			// bar gives the field or the strip its room.
			ui.DynamicOn(derive(stripCount).Get, func(count int) {
				if count == 0 {
					return
				}
				ui.Row().Style(style.NoShrink(true), style.Height(uikit.HeightRow)).Children(func() {
					// The kinds read as tabs over the list: the chosen one is the
					// tabs' tinted chip, with no track behind them.
					// Bare: the strip uses compact names and full accessible labels.
					chip := following(readKind, func(index int) {
						a.focusCaptureView(view)
						a.chooseKind(index)
					})
					segments := ui.SegmentedBase(chip)
					segments.Group.Label(locales.ProtocolAndContentTypeLabel()).Style(style.Height(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
						for _, name := range captureKinds[:count] {
							label := protocolChipLabel(name)
							// A filter's chosen tab is a neutral face: green is
							// only for what is selected as data, primary or on.
							segment := segments.Segment().Label(locales.ProtocolAndContentType(name)).Style(
								style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceXS)),
								style.Radius(uikit.RadiusControl), style.Align(style.Center), style.TextColor(t.TextMuted),
								style.Checked(style.Background(uikit.WashChosen), style.TextColor(t.Text)),
								style.Pressed(style.Background(uikit.P.Muted)),
								style.Hover(style.Background(uikit.WashHover)))
							segment.Children(func() {
								uikit.Caption(label)
							})
						}
					})
				})
			})
			ui.Show(derive(func() bool { return stripCount() == 0 && toolbarWidth() >= 440 }).Get, func() {
				ui.Row().Label(locales.ProtocolAndContentTypeLabel()).Style(style.NoShrink(true)).Children(func() {
					control := uikit.ToolbarSelect(derive(func() string { return protocolChipLabel(captureKinds[readKind()]) }).Get, func(m *ui.Menu) {
						a.focusCaptureView(view)
						actionMenu(m, a.kindActions(0))
					})
					control.Label(derive(func() string { return locales.ProtocolAndContentType(captureKinds[readKind()]) }).Get)
				})
			})
			// What the list does with itself sits with the list, as Proxyman's
			// toolbar keeps it, rather than in the window's status bar. The
			// timeline folds in here as the last thing that moved: a narrow
			// list hides the sparkline before it crowds the actions.
			// The timeline yields to a condition the field holds, so it is
			// drawn or dropped as the conditions change: the field keeps
			// the room the chips need.
			ui.DynamicOn(activityWidth.Get, func(width float32) {
				if width > 0 {
					ui.Row().Key("activity-toolbar").Style(style.Width(width), style.NoShrink(true)).Children(func() { a.activityInline(width < uikit.WidthWide) })
				}
			})
			// Anchor the shortcuts to the actions: the activity strip disappears
			// on the first click, but the next shortcut must stay under the pointer.
			ui.Show(derive(func() bool { return toolbarWidth() >= 900 }).Get, func() {
				a.trafficShortcuts(t, view)
				ui.Box().Style(style.Width(uikit.HairlineWidth), style.Height(uikit.IconInline), style.Background(uikit.P.Border), style.NoShrink(true))
			})
			a.followButton(t, showFollowLabel, followLabel)
			uikit.IconButton(locales.Clear(), locales.ClearRecords(), clearIcon).
				Disabled(observeValue(func() bool { return len(a.flows) == 0 }).Get).
				OnClick(act(func() { a.clearOpen = true }))
			breakTip := locales.BreakpointsOffTip()
			if a.breakOn {
				breakTip = locales.BreakpointsOnTip()
			}
			breakButton := uikit.ToolbarButton(locales.Breakpoints(), breakTip, observeField(&a.breakOn).Get).
				Style(style.Width(uikit.HeightControl), style.Height(uikit.HeightControl), style.Padding(0), style.Justify(style.Center))
			breakButton.Children(func() {
				ui.Icon(breakIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			})
			breakButton.OnClick(act(func() {
				if a.srv != nil {
					a.breakOn = !a.breakOn
					a.srv.SetBreak(a.breakOn)
				}
			}))
			uikit.MoreButton(locales.MoreCaptureOptions(), locales.MoreCaptureOptions(), func(m *ui.Menu) {
				a.focusCaptureView(view)
				if !inlineRule() && ruleSource() != "" {
					m.Item(locales.SearchCreateRule()).OnClick(createRule)
				}
				actions := a.captureActions(stripCount())
				if toolbarWidth() < 900 {
					actions = append(a.quickFilters(a.filterStatus, a.filterTriage.Duration), actions...)
				}
				if current := a.views.activeView(); current != nil {
					actions = append(current.traffic.actions(), actions...)
				}
				actionMenu(m, actions)
			})
		})
	})
	// The bar draws its own bottom edge; a divider here would double it.
}

// Keep the same target under the pointer when following changes. A narrow
// list keeps the icon, which the on face tells apart, and leaves the
// explanation to the tip.
func (a *app) followButton(t *ui.Theme, wide func() bool, labelWidth float32) {
	tip := func() string {
		text := locales.AutoSelectOnTip()
		if !a.following() {
			text = locales.AutoSelectOffTip()
		}
		if n := a.newRows; n > 0 {
			text += " · " + locales.AutoSelectCount(n)
		}
		return text
	}
	on := derive(a.following).Get
	b := uikit.ToolbarButton(locales.AutoSelect(), "", on).Checked(on).
		Style(style.MinWidth(uikit.HeightControl), style.NoShrink(true), style.Padding(0, t.Space(uikit.SpaceS)),
			style.Gap(t.Space(uikit.SpaceXS)), style.Justify(style.Center))
	uikit.Tip(b, derive(tip).Get)
	b.Children(func() {
		ui.Icon(followIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
		ui.Show(wide, func() {
			uikit.Caption(derive(func() string {
				switch {
				case a.following():
					return locales.AutoSelectOn()
				case a.newRows > 99:
					return locales.AutoSelectNew("99+")
				case a.newRows > 0:
					return locales.AutoSelectNew("+" + strconv.Itoa(a.newRows))
				default:
					return locales.AutoSelectOff()
				}
			}).Get).Style(style.Width(labelWidth), style.NoWrap(true))
		})
	})
	b.OnClick(act(func() {
		a.autoSelect = !a.autoSelect
		if a.autoSelect {
			a.follow()
		}
	}))
}

// Conditions are chips inside the search field; overflow scrolls rather
// than adding another toolbar row. Content fields use the view's AND/OR mode;
// scope conditions always narrow. A chip the query syntax can write turns back
// into text at the end of the field, so it can be changed and committed again.
func (a *app) captureConditions(view *captureView, chipWidth func() float32) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	type chips struct {
		captureConditions
		body string
	}
	state := derive(func() chips {
		conditions, body := a.toolbarConditions(view)
		s := chips{conditions, body}
		s.query, s.sort = "", ui.SortOrder{}
		return s
	})

	note := derive(func() string {
		if state.Get().any {
			return locales.ConditionsMatchAny()
		}
		return locales.ConditionsMatchAll()
	}).Get

	uikit.Tip(ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)), note).Children(func() {
		// The chips change the filter and the clock: a condition removed
		// must remake the strip, which follows the model.
		commit := func(change func()) func() {
			return a.groupAction(view, func() {
				change()
				a.views.capture(a)
				a.applyFilter()
			})
		}
		chip := func(label string, clear func()) {
			uikit.QueryChip(label, nil, commit(clear))
		}
		// The chips are the conditions, so they are made again when one is
		// added, changed or removed, as they were drawn each frame before.
		ui.DynamicOn(state.Get, func(s chips) {
			if field := s.triage.Field; field.Name != "" {
				chip(field.label(), func() { a.filterTriage.Field = fieldMatch{} })
			}
			if s.any {
				uikit.QueryChip(locales.ChipContentOr(), a.groupAction(view, a.openFilter), commit(func() { a.filterAny = false }))
			}
			if s.filter != "all" {
				label := locales.ChipTraffic(trafficScopeName(s.filter))
				if host, ok := strings.CutPrefix(s.filter, "host:"); ok {
					label = locales.ChipHost(host)
				} else if client, ok := strings.CutPrefix(s.filter, "client:"); ok {
					label = locales.ChipApp(client)
				}
				chip(label, func() { a.filter = "all" })
			}
			if s.chip != 0 {
				chip(captureKinds[s.chip], func() { a.chip = 0 })
			}
			if s.activity.active() {
				chip(locales.ChipTime(s.activity.label()), func() { a.activity = activityRange{} })
			}
			fields := queryFields{&s.triage, &s.status, &s.header, &s.body}
			for _, key := range queryKeys {
				value := *key.field(fields)
				name := key.name
				if value == "" {
					continue
				}
				editable := func(text, token string) {
					clear := func() {
						field := key.field(a.queryFields())
						if key.text {
							*field = removeTextCondition(*field, token)
						} else {
							*field = ""
						}
					}
					uikit.QueryChip(text, commit(func() {
						if name != "expression" {
							a.openFilter()
							return
						}
						clear()
						a.queryMode = ""
						a.query = text
						a.queryCaret = new(utf8.RuneCountInString(a.query))
						a.search.Focus()
					}), commit(clear)).Style(style.MaxWidth(chipWidth))
				}
				if key.text {
					// Each condition of a text field is its own chip, so one can be
					// removed or edited without the others.
					for _, token := range tokenizeQuery(value) {
						editable(name+":"+token.raw, token.raw)
					}
					continue
				}
				if name == "expression" {
					editable(value, "")
				} else {
					editable(name+":"+value, "")
				}
			}
		})
	})
}

// conditionsKey says which chips the search field shows: the scope, the time
// range and each condition the query spells.
func (a *app) conditionsKey() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%t|%s|%d|%t|%s|", a.filterAny, a.filter, a.chip, a.activity.active(), a.activity.label())
	for _, key := range queryKeys {
		if field := key.field(a.queryFields()); field != nil {
			fmt.Fprintf(&b, "%s=%q;", key.name, *field)
		}
	}
	return b.String()
}

func (a *app) chooseKind(index int) {
	a.chip = index
	a.views.capture(a)
	a.applyFilter()
}

// kindActions are the type filters from first on, for the strip's More menu
// and for the compact control that stands in for the strip.
func (a *app) kindActions(first int) []action {
	var actions []action
	for index := first; index < len(captureKinds); index++ {
		actions = append(actions, do("capture.kind", optionLabel(captureKinds[index]), func() {
			a.chooseKind(index)
		}).checked(checkbox(a.chip == index)).in("kinds"))
	}
	return actions
}

// captureActions are the capture toolbar's ⋯ menu. Commands already in the
// registry are looked up by id; only the toolbar's own view choices are built
// here. The menu keeps its shorter labels for the shared commands.
func (a *app) captureActions(shown int) []action {
	global := a.actions()
	actions := []action{
		pick(global, "capture.stop"),
		pick(global, "capture.start"),
		pick(global, "tools.rules").as(locales.DebuggingRules2()),
		pick(global, "collection.record"),
		do("tokens.analyze", locales.RecognizeTokenLinks(), func() { a.openTokenLinks(a.tokenLinkScope()) }),
		pick(global, "capture.saved-filters").as(locales.SaveFilter()),
	}
	if a.views.split {
		actions = append(actions,
			pick(global, "capture.close-group"),
			pick(global, "capture.focus-group-1"),
			pick(global, "capture.focus-group-2"),
		)
	} else {
		actions = append(actions, pick(global, "capture.split-right").as(locales.OpenSecondCaptureView()))
	}
	// Keep the resource family together in More, even if some also fit
	// on the strip. In a split, only this group's width decides.
	actions = append(actions, a.kindActions(min(6, shown))...)
	actions = append(actions, pick(global, "capture.filter").as(locales.Filter()).in("filter"))
	if a.filtersActive() {
		actions = append(actions, pick(global, "capture.reset-filters").as(locales.ResetAllConditions()).in("filter"))
	}
	return append(actions,
		do("capture.add-column", locales.AddColumn(), a.openColumn).in("columns"),
		pick(global, "capture.clear").in("clear"),
		pick(global, "edit.undo"),
	)
}

// inspectOne() is the label of the single-request action; it is read at each
// use so that it follows the current language.
func inspectOne() string { return locales.InspectOneHttpRequestBulk() }

// Row menus and global commands share these target rules. Single-row actions
// use the inspected/clicked request; bulk actions use the same target set as
// Delete: the whole choice when the row is part of it, otherwise just the row.
func (a *app) requestActions(f flow, current bool) []action {
	selected := a.deleteTargets(f)
	if len(selected) == 0 {
		selected = []flow{f}
	}
	bulk := len(selected) > 1
	replayable := current && len(selected) > 0
	for _, flow := range selected {
		replayable = replayable && flow.kind == "" && flow.url != ""
	}
	copyable := current && !bulk && f.kind == "" && f.url != ""
	var draft *requestDocument
	if d := a.requestDocument; !a.page.capture() && d != nil {
		copyable = true
		draft = d
	}
	actions := []action{
		do("collection.from-capture", locales.CreateCollection(), func() { a.openCollectionWizard(selected) }).
			when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()),
		do("tokens.from-capture", locales.RecognizeTokenLinks(), func() { a.openTokenLinks(selected) }).
			when(current && len(selected) > 1, locales.SelectASourceResponseAnd()),
		do("flow.edit", locales.EditRequest(), func() { a.editCapture(f) }).
			when(current && !bulk && f.kind == "", inspectOne()),
		do("flow.replay", locales.Replay(), func() { a.replayOnce(selected) }).
			when(replayable, locales.ChooseHttpRequestsOnlyTunnels()),
		do("flow.replay-advanced", locales.AdvancedReplay(), func() { a.openReplay(selected) }).
			when(replayable, locales.ChooseHttpRequestsOnlyTunnels()),
		do("flow.copy-url", locales.CopyUrl(), func() {
			ui.Current().WriteClipboard(f.url)
			a.done(locales.CopiedUrl())
		}).when(current && !bulk && f.url != "", inspectOne()),
		do("flow.copy-request-body", locales.RequestBody(), func() {
			a.copyCaptureBody(f, false)
		}).when(current && !bulk && (f.reqBody != "" || f.reqFile != "" || f.reqSize > 0), locales.RequestHasNoBody()),
		do("flow.copy-request-headers", locales.RequestHeaders(), func() {
			a.copyCaptureHeaders(f, false)
		}).when(current && !bulk && captureHeaderText(f, false) != "", locales.RequestHasNoHeaders()),
		do("flow.copy-response", locales.CopyResponseBody(), func() {
			a.copyCaptureBody(f, true)
		}).when(current && !bulk && (f.resBody != "" || f.resFile != "" || f.resSize > 0), locales.ResponseHasNoBody()),
		do("flow.copy-response-headers", locales.ResponseHeaders(), func() {
			a.copyCaptureHeaders(f, true)
		}).when(current && !bulk && captureHeaderText(f, true) != "", locales.ResponseHasNoHeaders()),
		do("flow.pin", pinLabel(selected), func() { a.togglePinFlows(selected) }).
			when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()).in("keep"),
	}
	marks := a.markActions(selected)
	for i := range marks {
		marks[i] = marks[i].when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst())
	}
	actions = append(actions, marks...)
	for _, item := range a.requestCopyActions(f, draft) {
		actions = append(actions, item.when(copyable, inspectOne()))
	}
	for _, item := range a.captureCopyActions(selected) {
		actions = append(actions, item.when(current && a.page.capture(), locales.InspectCapturedRequestsFirst()))
	}
	deleteLabel := locales.Delete()
	if len(selected) == 1 {
		deleteLabel = locales.DeleteTarget(cmp.Or(strings.TrimSpace(selected[0].method+" "+selected[0].path), selected[0].url))
	}
	actions = append(actions, do("flow.delete", deleteLabel, func() { a.queueDeleteFlows(selected) }).
		when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()).in("danger"))
	for i := range actions {
		actions[i].shortcut = flowShortcuts[actions[i].id]
	}
	return actions
}

// The command registry can index these without constructing a selection.
var flowShortcuts = map[string]shortcut{
	"flow.edit":            {ui.Cmd | ui.Alt, ui.KeyEnter},
	"flow.replay":          {ui.Cmd, ui.KeyR},
	"flow.replay-advanced": {ui.Cmd | ui.Alt, ui.KeyR},
	"flow.copy-url":        {ui.Cmd | ui.Alt, ui.KeyU},
	"flow.pin":             {ui.Cmd | ui.Shift, ui.KeyP},
	"flow.mark-strike":     {ui.Cmd | ui.Shift, ui.KeyX},
	"flow.copy-curl":       {ui.Cmd | ui.Alt, ui.KeyC},
	"flow.delete":          flowDeleteShortcut(),
}

// breakActionLabel names what pressing the break command will do, not the
// current state: the palette and menus read as actions.
func (a *app) breakActionLabel() string {
	if a.breakOn {
		return locales.StopPausingRequests()
	}
	return locales.PauseOnMatchingRequests()
}

func (a *app) focusTraffic() {
	a.workbench.focused = false
	if view := a.views.activeView(); view != nil && len(a.visible) > 0 {
		view.list.Focus()
	}
}

// clearQuery takes back what was typed in the search field, leaving its chips,
// the view and the focus where they are: Escape in the field clears the search.
func (a *app) clearQuery() {
	if a.query == "" && a.queryProblem == "" {
		return
	}
	a.query, a.queryProblem = "", ""
	a.applyQuery()
}

// queryChoice is one completion row of the capture search: the whole query
// it completes to, and the caret it leaves.
type queryChoice struct {
	submit bool
	value  string
	caret  int
	text   string
	hint   string
}

// paletteRow is one palette entry with its place in the list.
type paletteRow struct {
	index int
	entry paletteEntry
}

func (row paletteRow) height() float32 {
	if row.entry.header {
		return uikit.MenuRowHeight
	}
	return uikit.CommandPaletteRow
}

// runPalette runs the chosen row, if it can run.
func (a *app) runPalette(matches []paletteEntry, at int) {
	if at < 0 || at >= len(matches) {
		return
	}
	item := matches[at]
	if item.header || !item.enabled {
		return
	}
	a.workbench.paletteOpen = false
	item.run()
}

func (a *app) commandPalette() {
	c := ui.Current()
	w := &a.workbench
	size := c.Size()
	// The one place history is recorded: every screen change has already
	// been committed by this point in the frame. navigate() suppresses its
	// own frame so restoring a stop cannot clear the forward half.
	w.navigation.observe(a)
	var matches []paletteEntry
	uikit.ModalFlush(bindField(&w.paletteOpen), locales.Commands2(), func() {
		t := ui.Untrack(c.Theme)
		ui.Column().Style(style.Width(func() float32 { return min(uikit.CommandPaletteWidth, size.Get().Width-32) }), style.Gap(0)).Children(func() {
			var input *ui.TextInputElement
			ui.Row().Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				ui.Icon(searchIcon).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.TextColor(style.Palette.TextMuted))
				// Modal focuses its first input after remembering the opener.
				// An explicit AutoFocus here would replace that focus.
				// Bare: the palette's input is 48 points in its own row, taller than the kit's 28-point field.
				input = ui.TextInput(bindField(&w.query))
				input.Placeholder(locales.SearchCommandsRequestsEnvironments())
				input.Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0), style.FontSize(uikit.Scaled(uikit.CommandPaletteInputSize)), style.Grow(1), style.MinWidth(0), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent))
				input.FocusRing(false).Label(locales.FindCommand())
				uikit.Kbd("esc")
			})
			ui.Divider()
			// Empty queries list what can run now. A search scores commands
			// and saved entries with VS Code's fuzzy scorer, puts recently
			// used rows first, and leaves unavailable commands at the end so
			// asking for one explains why it cannot run.
			ui.DynamicOn(observeField(&w.query).Get, func(query string) {
				results := a.paletteRankedResults(query, a.actions())
				matches = results.entries
				more := results.more
				w.command = paletteInitialSelection(matches, w.command)
				sel := bindField(&w.command)
				rows := make([]paletteRow, len(matches))
				for i, entry := range matches {
					rows[i] = paletteRow{index: i, entry: entry}
				}
				var list *ui.ListElement[paletteRow, int]
				bar := uikit.OverlayScrollbar(t)
				buildRow := func(row paletteRow, r ui.ListRow) {
					item := row.entry
					if item.header {
						ui.Row().Style(style.Height(row.height()), style.Background(style.Palette.Background),
							style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM), 0), style.Align(style.Center)).Children(func() {
							uikit.Label(item.label).Style(style.SingleLine(true))
						})
						return
					}
					b := uikit.RowButton(item.label).Style(style.Height(row.height()), style.Padding(0, t.Space(uikit.SpaceM)),
						style.PaddingEnd(bar.TrackWidth+t.Space(uikit.SpaceXS)),
						style.Radius(uikit.RadiusPanel), style.Hover(style.Background(uikit.WashHover)),
						style.When(r.Selected, style.Background(uikit.WashChosen)))
					b.Disabled(!item.enabled)
					color := style.Palette.Text
					if !item.enabled {
						color = uikit.Colors(t).Faint
					}
					b.Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
							paletteLabel(item, color).Style(style.LineHeight(20.0/14.0), style.SingleLine(true), style.MinWidth(0))
							if item.detail != "" {
								paletteDetail(item).Style(style.SingleLine(true))
							}
						})
						if item.action && item.meta != "" {
							uikit.Kbd(item.meta)
						}
					})
					at := row.index
					b.OnClick(act(func() {
						w.command = at
						a.runPalette(matches, at)
					}))

				}
				// The list grows with its results and stops at about half the
				// window, as VS Code's quick open: a single match is one row,
				// not a mostly empty panel, and a long list scrolls inside
				// that bound. The palette's input, footer and dividers take
				// their share of the half first.
				chrome := uikit.CommandPaletteInputRow + uikit.CommandPaletteRow + 2*uikit.HairlineWidth + 2*uikit.CommandPaletteRowInset
				if more > 0 {
					chrome += uikit.HeightRow // the overflow caption under the list
				}
				listHeight := func() float32 {
					available := size.Get().Height*0.5 - float32(chrome)
					var height float32
					for i, row := range rows[:min(len(rows), 9)] {
						if i > 0 && height+row.height() > available {
							break
						}
						height += row.height()
					}
					return height
				}
				ui.Show(observeValue(func() bool { return len(matches) > 0 }).Get, func() {
					ui.Column().Style(style.Padding(uikit.CommandPaletteRowInset, t.Space(uikit.SpaceM)), style.Gap(0)).Children(func() {
						// The command button owns the rounded highlight, not the full list row.
						list = ui.List(rows, func(row paletteRow) int { return row.index }, buildRow)
						list.SelectionColor(style.Transparent)
						list.ScrollbarStyle(bar)
						list.Style(style.Height(listHeight), style.Width(style.Fill))
						list.Header(func(row paletteRow) bool { return row.entry.header }).KeepFocus().Select(sel)
						list.RowLabel(func(row paletteRow) string { return row.entry.label })
						list.OnActivate(func(row paletteRow) {
							if !row.entry.header {
								w.command = row.index
								a.runPalette(matches, row.index)
								changed()
							}
						})
					})
				}, func() {
					ui.Row().Style(style.Padding(t.Space(uikit.SpaceXL))).Children(func() {
						uikit.Hint(locales.NoMatchingCommandsRequestsOr())
					})
				})
				// The keys belong to the query while it has the focus.
				ui.Shortcut(0, ui.KeyDown, act(func() {
					w.command = paletteStep(matches, w.command, 1)
					if len(matches) > 0 {
						list.ScrollTo(w.command, style.Center)
					}
				}))
				ui.Shortcut(0, ui.KeyUp, act(func() {
					w.command = paletteStep(matches, w.command, -1)
					if len(matches) > 0 {
						list.ScrollTo(w.command, style.Center)
					}
				}))
				ui.Show(observeValue(func() bool { return more > 0 }).Get, func() {
					ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceXL))).Children(func() {
						uikit.Meta(locales.MoreResults(more)).Style(style.SingleLine(true))
					})
				})
				ui.Divider()
				enter := "Enter"
				if runtime.GOOS == "darwin" {
					enter = "↩"
				}
				ui.Row().Style(style.Height(40), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(derive(func() string { return a.paletteContext(matches, w.command) }).Get).
						Style(style.SingleLine(true), style.MinWidth(0), style.Basis(0), style.Grow(1), style.Ellipsis("…"))
					uikit.Kbd("↑")
					uikit.Kbd("↓")
					uikit.Small(locales.SelectHint())
					uikit.Kbd(enter)
					uikit.Small(locales.Open())
					uikit.Kbd("esc")
					uikit.Small(locales.Close())
				})
			})
			input.OnChange(act(func() {
				w.command = 0
			}))
			input.OnSubmit(act(func() { a.runPalette(matches, w.command) }))
		})
	})
}

// paletteContext says what the highlighted row would act on.
func (a *app) paletteContext(matches []paletteEntry, at int) string {
	if at < 0 || at >= len(matches) {
		return ""
	}
	item := matches[at]
	switch {
	case !item.enabled:
		return item.why
	case a.page.capture():
		if a.chosen.Len() > 1 {
			return locales.CaptureSelected(a.chosen.Len())
		}
		if f, ok := a.current(); ok {
			return locales.CaptureNumberMethodURL(f.id, f.method, f.path)
		}
	case !a.page.capture() && a.requestDocument != nil:
		return locales.DraftTitled(a.title())
	}
	return ""
}

type bottomPanelState struct {
	tab             *ui.Signal[int]
	height          float32
	panelSize       *uikit.DragSize
	wide, maximized *ui.Signal[bool]
	space           ui.Reader[panelSpace]
	room            func() float32
	seams           []*panelSeam
	active          *ui.Signal[*panelSeam]
	scroll          [2]*ui.ScrollState
}

const (
	bottomProblems = iota
	bottomConsole
	bottomClosed = -1
)

// Commands and restored preferences can reach the panel before it mounts.
func (a *app) bottomPanel() *bottomPanelState {
	b := &a.bottom
	if b.tab == nil {
		b.tab = ui.NewSignal(bottomClosed)
		b.maximized = ui.NewSignal(false)
		b.wide = ui.NewSignal(false)
	}
	return b
}

func (b *bottomPanelState) close() {
	b.tab.Set(bottomClosed)
	b.maximized.Set(false)
}

// bottomPanelView is the panel under the workbench's content, as VS Code's
// panel: one tab row with the view's own actions at its end, then the chosen
// view. Problems and Console share the room, so only one of them is open.
func (a *app) bottomPanelView() {
	c := ui.Current()
	b := a.bottomPanel()
	tab := b.tab
	problems := func() bool { return tab.Get() == bottomProblems }
	ui.Show(func() bool { return tab.Get() != bottomClosed }, func() {
		t := ui.Untrack(c.Theme)
		ui.Column().Key("bottom-panel").Style(style.Position(style.Absolute), style.Bottom(0), style.Left(a.panelLeft), style.Right(a.panelRight), style.Height(a.panelHeight), style.Background(uikit.P.Background), style.BorderWidth(uikit.HairlineWidth, 0, 0, 0), style.BorderColor(uikit.P.Border)).Children(func() {
			ui.Row().Style(style.Height(uikit.HeightTabs+t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				labels := []string{locales.Problems(), locales.Console()}
				ui.DynamicOn(a.problemCount, func(count int) {
					counts := []string{strconv.Itoa(count), ""}
					uikit.CountedSubTabsWithDotsAndLink(tab, locales.BottomPanelName(), labels, counts, nil, -1).Style(style.NoShrink(true))
				})
				ui.Box().Key("panel-title").KeepFocus().Style(style.Grow(1), style.Height(style.Fill)).OnPointer(func(e ui.PointerEvent) {
					if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
						a.togglePanelSize()
					}
				})
				ui.Show(problems, func() {
					a.problemsPanelActions(t)
				}, func() {
					a.consolePanelActions()
				})
				a.panelLayoutActions()
				uikit.RowIconButton(locales.Close(), locales.Close(), closeIcon).KeepFocus().OnClick(b.close)
			})
			ui.Show(problems, func() {
				a.problemsView(t)
			}, func() {
				a.consoleView(t)
			})
		})
		ui.Show(func() bool { return !b.maximized.Get() }, a.panelGrip)
	})
}
