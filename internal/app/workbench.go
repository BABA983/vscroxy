package app

import (
	"cmp"
	"runtime"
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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
// desktopWorkbench owns presentation, not the capture view's filters or choice.
// Focusing an inspector is temporary; only the normal layout is persisted.
type desktopWorkbench struct {
	layout        string
	sidePercent   float32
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
	commands            ui.ListState
	// paletteHistory is the in-memory quick-open recency list. LRUCache
	// keeps the oldest entries at the front, so ranking walks its keys in
	// reverse to put the most recently chosen row first.
	paletteHistory *linkedmap.LRUCache[string, struct{}]
	// paletteHistoryGen changes when a row is used so cached asset rankings
	// are re-sorted as recency changes.
	paletteHistoryGen uint64
	inspector         ui.Handle
	content           ui.Handle
	menuAction        string
	menuItems         map[string]*mygo.MenuItem
	// menuQuit is the app menu's Quit item. Its role gives it the platform's
	// accelerator, which the tray shows too.
	menuQuit *mygo.MenuItem
	// commandList holds the commands built in one view pass; commandFrame and
	// commandFor say which pass and window context it was built for.
	commandList  []action
	commandFrame int
	commandFor   ui.Services
	// listFocusAsked is set once the traffic list took the keys for this
	// visit to LIVE, so Tab can leave it again.
	listFocusAsked bool
	// navigation is the Go Back / Go Forward history. It is recorded once a
	// frame here, after the app has reconciled its documents and selection.
	navigation navigationStack
}

func (w *desktopWorkbench) openPalette() {
	w.paletteOpen, w.query, w.command = true, "", 0
	w.commands.ScrollTo(0, style.Start)
}

// workspaceWidth is the room the main column has beside the sidebar, before
// the request workspace's own right sidebar takes its share.
func (a *app) workspaceWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, _ := c.Size()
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
		a.windowWidth >= sidebarMinWidth && a.page != pageRuns && a.page != pageSettings
}

func (a *app) desktopContent() {
	c := ui.Current()
	w := &a.workbench
	available := a.contentWidth()
	// Even an explicitly requested side inspector yields on small windows.
	// It returns, with its own divider position, when there is room again.
	w.sideBySide = w.layout == "right" && available >= 1000
	if w.sidePercent == 0 {
		w.sidePercent = 64
	}
	content := func() {
		a.tabBar(c.Theme())
		switch a.page {
		case pageRuns:
			if !a.experiments.open {
				a.experimentsView(c.Theme(), true)
			}
		case pageAPI:
			a.apiView(c.Theme())
		case pageRequest:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				a.documentHeader(c.Theme())
				a.composeView(c.Theme())
			})
		case pageSession:
			a.sessionsView(c.Theme())
		case pageDiagnostics:
			a.diagnosticsView(c.Theme())
		case pageOverview:
			a.overviewView(c.Theme())
		case pageDiff:
			a.diffWorkspaceView(c.Theme())
		case pageSettings:
			a.settingsPage(c.Theme())
		default:
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				if w.focused && !a.inspectorDetached {
					// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, c.Theme().Space(uikit.SpaceL)), style.Gap(c.Theme().Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						a.actionButton("view.focus-inspector", locales.BackToList())
						uikit.Meta(locales.InspectorFocusCtrlCmdShift())
					})
					a.detail()
					return
				}
				if a.guide {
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
				chrome := func(width float32) {
					a.captureToolbar(c.Theme(), width)
					a.guideBanner(c.Theme())
					a.certificateBanner(c.Theme())
				}
				empty := len(a.visible) == 0 && !a.activity.active()
				// Keep the plot and its pointer capture in the same split while
				// a brush passes through an interval with no matching requests.
				if a.inspectorDetached {
					// The inspector has its own window; the table takes the
					// room the split would have given it.
					chrome(0)
					table()
				} else if empty && len(a.flows) == 0 {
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
					percent := &w.sidePercent
					split := uikit.SplitPercent
					if empty {
						// A filter hides every row: keep the split, so the
						// search field keeps its identity and its suggestions,
						// but let it collapse to its divider.
						a.syncDetail()
						listWidth = available
						percent = new(float32)
						*percent = 100
						split = uikit.SplitPercentCollapsed
					}
					list := func() { chrome(listWidth); table() }
					detail := func() {
						if !empty {
							a.detail()
						}
					}
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					split(c.Key("right-inspector"), percent, list, detail).SplitReset(64).Grow(1).FillWidth().MinHeight(0)
				} else {
					chrome(0)
					percent, reset := &a.tablePercent, float32(44)
					if a.currentShowsProtobuf() {
						if a.protobufTablePercent == 0 {
							a.protobufTablePercent = 34
						}
						percent, reset = &a.protobufTablePercent, 34
					}
					split := uikit.SplitVerticalPercent
					if empty {
						a.syncDetail()
						percent = new(float32)
						*percent = 100
						split = uikit.SplitVerticalPercentCollapsed
					}
					split(c.Key("bottom-inspector"), percent, table, func() {
						if !empty {
							a.detail()
						}
					}).SplitReset(reset).Grow(1).FillWidth().MinHeight(0)
				}
			})
		}
		// The panel shares this page's column: wrapping the page in another
		// Column would perturb committed focus between frames.
		a.bottomPanelView()
	}
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(content)
}

var captureKinds = []string{"All", "HTTP", "HTTPS", "WebSocket", "SSE", "JSON", "Images", "HTML", "Form", "XML", "JS", "CSS", "Media", "h1", "h2"}

// captureProtocols are the filters the toolbar shows as chips; the rest are
// in its type menu.
var captureProtocols = captureKinds[:6]

// protocolChipLabel is the short name a type chip shows: WS for WebSocket,
// the localized name otherwise.
func protocolChipLabel(name string) string {
	if name == "WebSocket" {
		return "WS"
	}
	return optionLabel(name)
}

// protocolChipsWidth is the room the six type chips need with every label
// whole: its text, the padding on both sides, and the gaps between.
func protocolChipsWidth() float32 {
	c := ui.Current()
	t := c.Theme()
	var width float32
	for i, name := range captureProtocols {
		if i > 0 {
			width += t.Space(uikit.SpaceHair)
		}
		width += 2*t.Space(uikit.SpaceS) + paneTextWidth(protocolChipLabel(name), uikit.TextMeta, 400)
	}
	return width
}

// searchPlaceholder is what the search field says it searches. The whole
// sentence names the operators the field takes; a field too narrow for it says
// only what it searches, because a cut-off word reads as a broken field.
func (a *app) searchPlaceholder() string {
	placeholder := locales.SearchPlaceholder()
	if w := a.search.Bounds().W; w > 0 && paneTextWidth(placeholder, uikit.TextBody, 400) > w-12 {
		placeholder = locales.SearchHostOrPath()
	}
	return placeholder
}

// captureConditionsBeyondTime reports whether the search field holds a chip
// other than the activity window. Those chips need the field's room, and the
// toolbar gives it to them before it keeps the sparkline.
func (a *app) captureConditionsBeyondTime() bool {
	return a.filter != "" && a.filter != "all" || a.chip != 0 ||
		a.filterStatus != "" || a.filterHeader != "" || a.views.bodyFilter() != "" ||
		a.filterTriage != (captureTriage{}) || a.filterAny
}

func (a *app) captureToolbar(t *ui.Theme, listWidth float32) {
	// Leaving the search field applies what was typed, just as Enter does.
	// Once the field is gone its text can still hold a filter that nothing
	// will commit, so remember it at the moment focus leaves.
	c := ui.Current()
	focused := a.search.Focused()
	if a.searchFocused && !focused {
		a.rememberFilterHistory(a.query)
	}
	a.searchFocused = focused
	width := a.contentWidth()
	// The list's own width, not the window's: with the inspector beside the
	// table, the toolbar ends at the table's edge.
	rowWidth := width
	if listWidth > 0 {
		rowWidth = listWidth - 2*t.Space(uikit.SpaceL)
	}
	// The search field keeps enough room for its whole placeholder, and for
	// the conditions' chips when there are any. Without conditions it gives
	// its spare room back before the type chips give up: the field shrinks
	// to its own minimum, and the strip takes only what its labels need.
	searchFloor := float32(uikit.WidthField)
	if a.captureConditionsBeyondTime() {
		searchFloor = 380
	}
	// Search, a type control and the table's actions need about 460 points,
	// and a field holding conditions needs the strip's room for them. A
	// narrower column, as a split group's list gets, leaves the protocols to
	// the More menu rather than cutting off the actions that belong to the
	// table.
	// An empty sparkline takes no room: the field keeps its width, rather than
	// leaving a gap before the actions.
	showActivity := rowWidth >= 760 && !a.captureConditionsBeyondTime() && a.activityDrawn()
	compactActivity := rowWidth < 1000
	activityWidth := float32(0)
	if showActivity {
		activityWidth = uikit.WidthWide
		if compactActivity {
			activityWidth = uikit.WidthWide - uikit.HeightControl*3
		}
	}
	protocolReserve := searchFloor
	if showActivity {
		protocolReserve += activityWidth
	}
	stripRoom := min(302, max(120, rowWidth-136-16-protocolReserve))
	chipsWidth := protocolChipsWidth()
	showChips := rowWidth >= 460 && (!a.captureConditionsBeyondTime() || rowWidth >= 900) && chipsWidth <= stripRoom
	// When the six chips cannot sit whole, one compact type control replaces
	// them and keeps every kind in its menu. Below 460 points, or while the
	// field holds conditions, the More menu carries the types instead.
	showTypeMenu := !showChips && rowWidth >= 460 && !a.captureConditionsBeyondTime()
	protocolWidth := stripRoom
	if showChips {
		protocolWidth = chipsWidth
	}
	a.captureChipsShown = showChips
	// A filter bar is the pane header's height: 32, with the controls at 24.
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border)).Children(func() {
		// The bar belongs to the table, not to the window: with the inspector
		// beside it, its search, protocol filters and actions end at the
		// table's own edge instead of reaching over the inspector.
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center))
		if listWidth > 0 {
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			row.Width(max(0, listWidth-2*t.Space(uikit.SpaceL))).MinWidth(0)
		} else {
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			row.Grow(1)
		}
		row.Children(func() {
			// The field's sides take SearchField's inset, so chips and the
			// placeholder clear its edge.
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Row().Style(style.Grow(1), style.MinWidth(uikit.WidthField), style.Height(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center))
			uikit.FieldFace(box, a.search.Focused()).Children(func() {
				// Chips first, then the input: a condition is narrowed one
				// token at a time and stays where it was put.
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.conditionsActive() {
					// The strip takes the room its chips need, down to what the
					// input leaves it; its thumb sits on the field's edge, under
					// the chips' text rather than over their buttons.
					ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill)).ScrollbarInsets(0, 0, -4).Children(func() {
						a.captureConditions()
					})
				}
				placeholder := a.searchPlaceholder()
				// The query field carries its own tokens and completion popup,
				// so it takes the combobox base rather than the ready-made field.
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				cb := uikit.ComboboxBase(c.Key("capture-search"+a.captureSearchKey), &a.query)
				search := uikit.Tip(cb.Input.Bind(&a.search).Label(locales.SearchHostOrPath()).Placeholder(placeholder),
					cmp.Or(a.queryProblem, a.searchProblem, locales.SearchHostAndPathIncluding())).
					Height(uikit.HeightRow).Padding(0, t.Space(uikit.SpaceXS)).Grow(1).MinWidth(min(120, width/6)).FocusRing(false).Border(0, style.Color{}).
					OnShortcut(0, ui.KeyEscape, func() { a.clearQuery() })
				if a.queryProblem != "" || a.searchProblem != "" {
					search.TextColor(t.Danger)
				}
				if a.queryCaret != nil {
					search.SetTextSelection(*a.queryCaret, *a.queryCaret)
					a.queryCaret = nil
				}
				caret, _ := search.TextSelection()
				// The suggestion list owns Up/Down while it is open. A closed
				// list leaves them to the field's filter history.
				searchCaret := [2]int{caret, caret}
				search.OnTextKey(func(k ui.TextKey) bool {
					if a.queryOpen {
						return false
					}
					return a.filterHistory.textKey(k, searchCaret)
				})
				_, _, prefix := queryTokenAt(a.query, caret)
				suggestions := a.querySuggestions(prefix, !cb.Filtering())
				first := false
				uikit.ComboboxPopup(cb, func(panel ui.Element) {
					panel.Padding(t.Space(uikit.SpaceXS)).Margin(t.Space(uikit.SpaceS), 0, 0, 0)
					for _, s := range suggestions[:min(len(suggestions), maxQuerySuggestions)] {
						item := cb.Item(s.text).Label(s.text).Height(uikit.HeightRow).Padding(0, t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceL)).Radius(uikit.RadiusInner).AlignItems(style.Center)
						if item.Highlighted() {
							item.Background(uikit.Colors(t).Accent).TextColor(t.Text)
							first = first || s == suggestions[0]
						}
						item.Children(func() {
							uikit.Mono(s.text).TextColor(t.Text).SingleLine().Grow(1)
							uikit.Meta(s.hint).SingleLine()
						})
					}
				})
				_, _, value := strings.Cut(prefix, ":")
				text, chosen := cb.Chosen()
				switch {
				case chosen:
					q, at := completeQuery(a.query, caret, text)
					a.query, a.queryCaret = q, new(at)
					if !a.commitQuery(false) {
						a.applyFilter()
					}
					if strings.HasSuffix(text, ":") {
						cb.SetOpen(true) // on to the values
					} else {
						a.queryCaret = new(utf8.RuneCountInString(a.query))
					}
				// Opened by Down, not a click or typing, on its first option or
				// none: meant for the requests, as before the field suggested
				// anything. Up opens it on its last option.
				case cb.Open() && !a.queryOpen && !cb.Filtering() && !search.Clicked() && (first || len(suggestions) == 0):
					cb.SetOpen(false)
					a.focusTraffic()
				// Closed rather than open with nothing in it, so that Down
				// opening it again can be told apart.
				case cb.Open() && len(suggestions) == 0:
					cb.SetOpen(false)
				// Typing highlights the first option for Enter to take. A key
				// is only highlighted once asked for (Down): Enter after free
				// text such as "st" searches it, not status:.
				case !value && cb.Filtering():
					cb.SetOpen(false)
					cb.SetOpen(true)
				}
				a.queryOpen = cb.Open()
				if search.Changed() && !a.commitQuery(false) {
					a.applyFilter()
				}
				if search.Submitted() {
					a.rememberFilterHistory(a.query)
					a.commitQuery(true)
					if a.queryProblem == "" && a.searchProblem == "" {
						a.focusTraffic()
					}
				}
				if a.filtersActive() {
					if uikit.RowIconButton(locales.ResetAll(), locales.ResetAllConditions(), closeIcon).Clicked() {
						a.views.resetFilters(a)
					}
				}
				// The conditions the field cannot spell -- the dialog's own
				// fields, the time range -- open from the field's end, so the
				// search is the one way to narrow the list.
				if uikit.RowIconButton(locales.Filters(), locales.StatusHeaderBodyMethodDuration(), filterIcon).Clicked() {
					a.openFilter()
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if showChips {
				// TODO(mygo 1.0): .Width(protocolWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(protocolWidth), style.Height(uikit.HeightRow)).Children(func() {
					// Images and HTML live in the menu but remain valid selections.
					// The kinds read as tabs over the list: the chosen one is the
					// tabs' tinted chip, with no track behind them.
					p := uikit.Colors(t)
					// Bare: each protocol chip has a count and a short label, which uikit.Segmented does not take.
					// TODO(mygo 1.0): ui.SegmentedBase takes a signal in 1.0, not a pointer: keep a.chip in a *ui.Signal and pass it
					segments := ui.SegmentedBase(&a.chip)
					segments.Track.Label(locales.ProtocolAndContentTypeLabel()).Height(uikit.HeightRow).Gap(t.Space(uikit.SpaceHair)).Children(func() {
						for i, name := range captureProtocols {
							label := protocolChipLabel(name)
							// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
							segment := segments.Segment().Label(locales.ProtocolAndContentType(name)).Height(uikit.HeightRow).
								Padding(0, t.Space(uikit.SpaceS)).Radius(uikit.RadiusControl).AlignItems(style.Center).TextColor(t.TextMuted)
							switch {
							case a.chip == i:
								// A filter's chosen tab is a neutral face: green is
								// only for what is selected as data, primary or on.
								segment.Background(p.Muted).TextColor(t.Text)
							case segment.Pressed():
								segment.Background(t.SurfacePressed)
							case segment.Hovered():
								segment.Background(t.SurfaceHover)
							}
							segment.Children(func() {
								uikit.Caption(label)
							})
						}
					})
					if segments.Track.Changed() {
						a.applyFilter()
					}
				})
			} else if showTypeMenu {
				// The strip cannot show six chips whole: one control carries
				// the chosen type and opens every kind, so none is lost.
				active := captureKinds[a.chip]
				ui.Row().Label(locales.ProtocolAndContentTypeLabel()).Style(style.NoShrink(true)).Children(func() {
					control := uikit.ToolbarSelect(protocolChipLabel(active), func(m *ui.Menu) {
						actionMenu(m, a.kindActions(0))
					})
					control.Label(locales.ProtocolAndContentType(active))
				})
			}
			// What the list does with itself sits with the list, as Proxyman's
			// toolbar keeps it, rather than in the window's status bar. The
			// timeline folds in here as the last thing that moved: a narrow
			// list hides the sparkline before it crowds the actions.
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if showActivity {
				ui.Row().Key("activity-toolbar").Style(style.Width(activityWidth), style.NoShrink(true)).Children(func() { a.activityInline(compactActivity) })
			}
			a.followButton(t)
			if uikit.IconButton(locales.Clear(), locales.ClearRecords(), clearIcon).Disabled(len(a.flows) == 0).Clicked() {
				a.clearOpen = true
			}
			breakTip := locales.BreakpointsOffTip()
			if a.breakOn {
				breakTip = locales.BreakpointsOnTip()
			}
			breakButton := uikit.ToolbarButton(locales.Breakpoints(), breakTip, a.breakOn).
				Size(uikit.HeightControl, uikit.HeightControl).Padding(0).Justify(style.Center)
			breakButton.Children(func() {
				ui.Icon(breakIcon).Size(uikit.IconInline, uikit.IconInline)
			})
			if breakButton.Clicked() && a.srv != nil {
				a.breakOn = !a.breakOn
				a.srv.SetBreak(a.breakOn)
			}
			uikit.MoreButton(locales.MoreCaptureOptions(), locales.MoreCaptureOptions(), func(m *ui.Menu) { actionMenu(m, a.captureActions()) })
		})
	})
	ui.Divider()
}

// followButton turns Auto-select on or off: while on, the newest request is
// chosen as it arrives. It is an icon toggle, as Breakpoints is, so the
// toolbar keeps its room for the traffic; the count of paused arrivals goes
// in the tip rather than on the button.
func (a *app) followButton(t *ui.Theme) {
	on := a.following()
	tip := locales.AutoSelectOnTip()
	if !on {
		tip = locales.AutoSelectOffTip()
	}
	if n := a.newRows; n > 0 {
		tip += " · " + locales.AutoSelectCount(n)
	}
	b := uikit.ToolbarButton(locales.AutoSelect(), tip, on).
		Size(uikit.HeightControl, uikit.HeightControl).Padding(0).Justify(style.Center)
	b.Children(func() {
		ui.Icon(followIcon).Size(uikit.IconInline, uikit.IconInline)
	})
	if b.Clicked() {
		a.autoSelect = !a.autoSelect
		if a.autoSelect {
			a.follow()
		}
	}
}

// Conditions are chips inside the search field; overflow scrolls rather
// than adding another toolbar row. Content fields use the view's AND/OR mode;
// scope conditions always narrow. A chip the query syntax can write turns back
// into text at the end of the field, so it can be changed and committed again.
func (a *app) captureConditions() {
	c := ui.Current()
	t := c.Theme()
	note := locales.ConditionsMatchAll()
	if a.filterAny {
		note = locales.ConditionsMatchAny()
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	uikit.Tip(ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)), note).Children(func() {
		changed := func() {
			a.views.capture(a)
			a.applyFilter()
		}
		chip := func(label string, clear func()) {
			uikit.QueryChip(label, nil, func() { clear(); changed() })
		}
		if a.filterAny {
			uikit.QueryChip(locales.ChipContentOr(), a.openFilter, func() { a.filterAny = false; changed() })
		}
		if a.filter != "all" {
			label := locales.ChipTraffic(a.filter)
			if host, ok := strings.CutPrefix(a.filter, "host:"); ok {
				label = locales.ChipHost(host)
			} else if client, ok := strings.CutPrefix(a.filter, "client:"); ok {
				label = locales.ChipApp(client)
			}
			chip(label, func() { a.filter = "all" })
		}
		if a.chip != 0 {
			chip(captureKinds[a.chip], func() { a.chip = 0 })
		}
		if a.activity.active() {
			chip(locales.ChipTime(a.activity.label()), func() { a.activity = activityRange{} })
		}
		for _, key := range queryKeys {
			field := key.field(a)
			if field == nil || *field == "" {
				continue
			}
			if key.text {
				// Each condition of a text field is its own chip, so one can be
				// removed or edited without the others.
				for _, t := range tokenizeQuery(*field) {
					text := key.name + ":" + t.raw
					uikit.QueryChip(text, func() {
						*field = removeTextCondition(*field, t.raw)
						a.query = strings.TrimSpace(strings.TrimSpace(a.query) + " " + text)
						a.queryCaret = new(utf8.RuneCountInString(a.query))
						changed()
						a.search.Focus()
					}, func() { *field = removeTextCondition(*field, t.raw); changed() })
				}
				continue
			}
			text := queryChip(key.name, *field)
			uikit.QueryChip(text, func() {
				*field = ""
				a.query = strings.TrimSpace(strings.TrimSpace(a.query) + " " + text)
				a.queryCaret = new(utf8.RuneCountInString(a.query))
				changed()
				a.search.Focus()
			}, func() { *field = ""; changed() })
		}
	})
}

// kindActions are the type filters from first on, for the strip's More menu
// and for the compact control that stands in for the strip.
func (a *app) kindActions(first int) []action {
	var actions []action
	for index := first; index < len(captureKinds); index++ {
		actions = append(actions, do("capture.kind", optionLabel(captureKinds[index]), func() {
			a.chip = index
			a.applyFilter()
		}).checked(checkbox(a.chip == index)).in("kinds"))
	}
	return actions
}

// captureActions are the capture toolbar's ⋯ menu. Commands already in the
// registry are looked up by id; only the toolbar's own view choices are built
// here. The menu keeps its shorter labels for the shared commands.
func (a *app) captureActions() []action {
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
	// The strip shows the first six kinds; the rest, and all of them while
	// the strip is folded away in a narrow column, are in this menu.
	first := 6
	if !a.captureChipsShown {
		first = 0
	}
	actions = append(actions, a.kindActions(first)...)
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
	c := ui.Current()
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
	// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	var services ui.Services
	if c != nil {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		services = c.Services()
	}
	actions := []action{
		do("collection.from-capture", locales.CreateCollection(), func() { a.openCollectionWizard(selected) }).
			when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()),
		do("tokens.from-capture", locales.RecognizeTokenLinks(), func() { a.openTokenLinks(selected) }).
			when(current && len(selected) > 1, locales.SelectASourceResponseAnd()),
		do("flow.edit", locales.EditRequest(), func() { a.editCapture(f) }).
			when(current && !bulk && f.kind == "", inspectOne()).keys(ui.Cmd|ui.Alt, ui.KeyEnter),
		do("flow.replay", locales.Replay(), func() { a.replayOnce(selected) }).
			when(replayable, locales.ChooseHttpRequestsOnlyTunnels()).keys(ui.Cmd, ui.KeyR),
		do("flow.replay-advanced", locales.AdvancedReplay(), func() { a.openReplay(selected) }).
			when(replayable, locales.ChooseHttpRequestsOnlyTunnels()).keys(ui.Cmd|ui.Alt, ui.KeyR),
		do("flow.copy-url", locales.CopyUrl(), func() {
			services.WriteClipboard(f.url)
			a.done(locales.CopiedUrl())
		}).when(current && !bulk && f.url != "", inspectOne()).keys(ui.Cmd|ui.Alt, ui.KeyU),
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
			when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()).in("keep").
			keys(ui.Cmd|ui.Shift, ui.KeyP),
	}
	marks := a.markActions(selected)
	for i := range marks {
		marks[i] = marks[i].when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst())
	}
	actions = append(actions, marks...)
	for _, item := range a.requestCopyActions(f, draft) {
		if item.id == "flow.copy-curl" {
			item = item.keys(ui.Cmd|ui.Alt, ui.KeyC)
		}
		actions = append(actions, item.when(copyable, inspectOne()))
	}
	for _, item := range a.captureCopyActions(selected) {
		actions = append(actions, item.when(current && a.page.capture(), locales.InspectCapturedRequestsFirst()))
	}
	del := flowDeleteShortcut()
	deleteLabel := locales.Delete()
	if len(selected) == 1 {
		deleteLabel = locales.DeleteTarget(cmp.Or(strings.TrimSpace(selected[0].method+" "+selected[0].path), selected[0].url))
	}
	actions = append(actions, do("flow.delete", deleteLabel, func() { a.queueDeleteFlows(selected) }).
		when(current && len(selected) > 0, locales.SelectCapturedRequestsFirst()).in("danger").keys(del.mods, del.key))
	return actions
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
		view.list.Handle.Focus()
	}
}

// clearQuery takes back what was typed in the search field, leaving its chips,
// the view and the focus where they are: Escape in the field clears the search.
func (a *app) clearQuery() {
	c := ui.Current()
	if a.query == "" && a.queryProblem == "" {
		return
	}
	a.query, a.queryProblem = "", ""
	a.views.capture(a)
	a.applyFilter()
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
}

func (a *app) commandPalette() {
	c := ui.Current()
	w := &a.workbench
	// The one place history is recorded: every screen change has already
	// been committed by this point in the frame. navigate() suppresses its
	// own frame so restoring a stop cannot clear the forward half.
	w.navigation.observe(a)
	if !w.paletteOpen {
		return
	}
	uikit.ModalFlush(&w.paletteOpen, locales.Commands2(), func() {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		t := c.Theme()
		// TODO(mygo 1.0): .Width(min(uikit.CommandPaletteWidth, width-32)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(min(uikit.CommandPaletteWidth, width-32)), style.Gap(0)).Children(func() {
			var input ui.Element
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				ui.Icon(searchIcon).Size(uikit.IconLarge, uikit.IconLarge).Style(style.TextColor(style.Palette.TextMuted))
				// Modal focuses its first input after remembering the opener.
				// An explicit AutoFocus here would replace that focus.
				// Bare: the palette's input is 48 points in its own row, taller than the kit's 28-point field.
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep w.query in a *ui.Signal and pass it
				input = ui.TextInput(&w.query).
					Placeholder(locales.SearchCommandsRequestsEnvironments()).Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0), style.FontSize(uikit.Scaled(uikit.CommandPaletteInputSize)), style.Grow(1), style.MinWidth(0), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).FocusRing(false).
					Label(locales.FindCommand())
				uikit.Kbd("esc")
			})
			ui.Divider()
			if input.Changed() {
				w.command = 0
				w.commands.ScrollTo(0, style.Start)
			}
			// Empty queries list what can run now. A search scores commands
			// and saved entries with VS Code's fuzzy scorer, puts recently
			// used rows first, and leaves unavailable commands at the end so
			// asking for one explains why it cannot run.
			results := a.paletteRankedResults(w.query, a.actions())
			matches := results.entries
			more := results.more
			w.command = paletteInitialSelection(matches, w.command)
			run := func() {
				if w.command >= 0 && w.command < len(matches) && !matches[w.command].header && matches[w.command].enabled {
					w.paletteOpen = false
					matches[w.command].run()
				}
			}
			for _, key := range []ui.Key{ui.KeyDown, ui.KeyUp} {
				// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
				c.OnShortcut(0, key, func() {
					step := 1
					if key == ui.KeyUp {
						step = -1
					}
					w.command = paletteStep(matches, w.command, step)
					w.commands.ScrollIntoView(w.command)
				})
			}
			if input.Submitted() {
				run()
			}
			w.commands.Selected = &w.command
			focused := w.commands.Handle.Focused()
			// The highlighted command is a menu highlight: the tint without a
			// marker, as menus have no selection to keep.
			c.SetTheme(uikit.ListTheme(t, focused))
			// The list grows with its results and stops at about half the
			// window, as VS Code's quick open: a single match is one row, not
			// a mostly empty panel, and a long list scrolls inside that bound.
			// The palette's input, footer and dividers take their share of
			// the half first.
			chrome := uikit.CommandPaletteInputRow + uikit.CommandPaletteRow + 2*uikit.HairlineWidth + 2*uikit.CommandPaletteRowInset
			if more > 0 {
				chrome += uikit.HeightRow // the overflow caption under the list
			}
			maxList := max(float32(uikit.CommandPaletteRow), height*0.5-float32(chrome))
			rows := min(len(matches), 9)
			listHeight := min(float32(rows)*uikit.CommandPaletteRow+2*uikit.CommandPaletteRowInset, maxList)
			var list ui.Element
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(matches) > 0 {
				ui.Column().Style(style.Padding(uikit.CommandPaletteRowInset), style.Gap(0)).Children(func() {
					// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
					// TODO(mygo 1.0): .Height(listHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					list = ui.List(&w.commands, len(matches), func(i int) {
						item := matches[i]
						if item.header {
							// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Height(uikit.CommandPaletteRow), style.Padding(0, t.Space(uikit.SpaceL)), style.Align(style.End)).Children(func() {
								uikit.Meta(item.label).SingleLine()
							})
							return
						}
						b := uikit.RowButton(item.label).Disabled(!item.enabled).
							Height(uikit.CommandPaletteRow).Padding(0, t.Space(uikit.SpaceL))
						if !item.enabled {
							b.Background(style.Transparent)
						}
						b.Children(func() {
							color := style.Palette.Text
							if !item.enabled {
								color = uikit.Colors(t).Faint
							}
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
								paletteLabel(item, color).
									Style(style.LineHeight(20.0/14.0), style.SingleLine(true), style.MinWidth(0))
								if item.detail != "" {
									paletteDetail(item).Style(style.SingleLine(true))
								}
							})
							if item.action && item.meta != "" {
								uikit.Kbd(item.meta)
							}
						})
						if b.Clicked() {
							w.command = i
							run()
						}
					}).Style(style.Height(listHeight), style.Width(style.Fill))
				})
			} else {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(t.Space(uikit.SpaceXL))).Children(func() {
					uikit.Hint(locales.NoMatchingCommandsRequestsOr())
				})
			}
			c.SetTheme(t)
			if len(matches) > 0 && list.Submitted() {
				run()
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if more > 0 {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceXL))).Children(func() {
					uikit.Meta(locales.MoreResults(more)).SingleLine()
				})
			}
			context := ""
			if w.command >= 0 && w.command < len(matches) {
				item := matches[w.command]
				switch {
				case !item.enabled:
					context = item.why
				case a.page.capture():
					if a.chosen.Len() > 1 {
						context = locales.CaptureSelected(a.chosen.Len())
					} else if f, ok := a.current(); ok {
						context = locales.CaptureNumberMethodURL(f.id, f.method, f.path)
					}
				case !a.page.capture() && a.requestDocument != nil:
					context = locales.DraftTitled(a.title())
				}
			}
			ui.Divider()
			enter := "Enter"
			if runtime.GOOS == "darwin" {
				enter = "↩"
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(40), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				if context != "" {
					uikit.Meta(context).SingleLine().MinWidth(0).Shrink(1)
				}
				ui.Spacer()
				uikit.Kbd("↑")
				uikit.Kbd("↓")
				uikit.Small(locales.SelectHint())
				uikit.Kbd(enter)
				uikit.Small(locales.Open())
				uikit.Kbd("esc")
				uikit.Small(locales.Close())
			})
		})
	})
}

// bottomPanelState is the window's one bottom panel: Problems and Console are
// its tabs, and closing it closes both. open and tab are memory only, like
// the Console's entries.
type bottomPanelState struct {
	open bool
	tab  int
}

const (
	bottomProblems = iota
	bottomConsole
)

// bottomPanelView is the panel under the workbench's content, as VS Code's
// panel: one tab row with the view's own actions at its end, then the chosen
// view. Problems and Console share the room, so only one of them is open.
func (a *app) bottomPanelView() {
	c := ui.Current()
	if !a.bottom.open {
		return
	}
	t := c.Theme()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, windowHeight := c.Size()
	height := min(max(windowHeight*0.36, 190), 300)
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("bottom-panel").Style(style.Height(height), style.Width(style.Fill), style.NoShrink(true), style.BorderWidth(1), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.
		Border)).Children(func() {
		// TODO(mygo 1.0): .Height(uikit.HeightTabs + t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(uikit.HeightTabs+t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			labels := []string{locales.Problems(), locales.Console()}
			counts := []string{strconv.Itoa(a.problemCount()), ""}
			uikit.TabStrip(func() {
				uikit.CountedSubTabsWithDotsAndLink(&a.bottom.tab, locales.BottomPanelName(), labels, counts, nil, -1)
			}).Grow(1).FillHeight()
			if a.bottom.tab == bottomProblems {
				a.problemsPanelActions(t)
			} else {
				a.consolePanelActions()
			}
			if uikit.RowIconButton(locales.Close(), locales.Close(), closeIcon).Clicked() {
				a.bottom.open = false
			}
		})
		if a.bottom.tab == bottomProblems {
			a.problemsView(t)
			return
		}
		a.consoleView(t)
	})
}
