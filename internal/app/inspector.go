package app

import (
	"cmp"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// inspectorState is what the inspector itself remembers: the tab of each
// side, and which of the exchange-wide views is showing instead of them.
type inspectorState struct {
	tab     [2]int // request, response
	pane    int
	percent float32 // width share of the request side
	// protobufPercent is the request side's share when a protobuf response
	// has no request body: one header does not need half the pane, and the
	// decoded message needs the room.
	protobufPercent float32
	ready           bool    // the response tab has taken its first default
	focus           int     // side that owns shared readers: 0 response, 1 request
	reveal          [2]bool // credentials are masked until the reader asks
}

// splitShare is where the request side ends when the two panes sit side by
// side: the design's 5:6, so the response gets the wider half.
const splitShare = 45

// requestPaneMinHeight is the least the request side takes when the inspector
// is stacked: the capture's title and saved-request rows, the URL line, the
// request tabs, and a table's header and one row. Below it the response's
// header cuts the table off at its top edge.
const requestPaneMinHeight = 2*uikit.HeightTabs + uikit.HeightBar + 2*uikit.HeightRow + uikit.HeightControl + 2*uikit.HeightControlSmall

// fillListHeight is the least a list with its detail beside it keeps in a
// uikit.FillScroll: four rows. fillTextHeight is a log's or an editor's.
const (
	fillListHeight = 200
	fillTextHeight = 120
)

// draftDetailMinHeight is the least the detail keeps under the list while a
// capture is edited there. The draft adds a saved-request row, the URL bar and
// the last send to the rows a capture has, and the response body still shows
// two lines below them.
const draftDetailMinHeight = 2*uikit.HeightPageRow + 5*uikit.HeightRow + uikit.HeightControl + 2*uikit.HeightControlSmall

// responsePaneMinHeight is the least the response keeps when stacked: its tab
// row and one row of the table or body beneath it.
const responsePaneMinHeight = uikit.HeightPageRow + uikit.HeightRow

const (
	inspectorSplit = iota
	inspectorDiff
	inspectorConnection
	inspectorMessages
)

// A pane shows one view at a time. A request's views live with its document
// (composeTab*); a response's are here.
const (
	resViewBody = iota
	resViewHeaders
	resViewCookies
	resViewTiming
	resViewRaw
	resViewTests
	resViewConsole
	resViewContract
	resViewMessages
	resViewInsights
)

// detail is the inspector under the traffic list: one compact summary, then
// the request and the response beside each other, each with its own tabs.
func (a *app) detail() { a.detailWith(false) }

// detailInWindow is detail in the detached inspector window. It has no
// traffic list of its own, so Escape docks it rather than moving focus to a
// list that is not there.
func (a *app) detailInWindow() { a.detailWith(true) }

// inspectorDetailMinHeight is the least height the detail pane keeps before
// it scrolls: a captured request's title and URL rows, then the request and
// response panes with a table's header and a row each. At 200% in a 1280×800
// window the pane is shorter than this, and the page scrolls instead of
// squeezing the request editor to its tab row.
const inspectorDetailMinHeight = 600

func (a *app) detailWith(detached bool) {
	// The tick syncs the detail before anything draws; the detached window
	// draws on its own pass, so it syncs again before its widgets are made.
	c := ui.Current()
	a.syncDetail()
	if !a.inspect.ready {
		// A captured exchange is read by its response body first; the request
		// side opens its body when it has one, its headers otherwise.
		a.inspect.tab[1] = resViewBody
		if f, ok := a.current(); ok && (f.reqBody != "" || f.reqFile != "" || f.reqSize > 0) {
			a.inspect.tab[0] = composeTabBody
		}
		a.inspect.ready = true
	}
	// The pane fills the split it sits in: a column takes its content's
	// height otherwise, and the panes below would run past the window.
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Focusable().Label(locales.RequestInspector())
	if detached {
		// The main window's shortcuts don't run here. Dock even when the
		// header has focus or no control has taken focus yet.
		dock := keybindingOf("inspector.dock")
		ui.Shortcut(dock.mods, dock.key, act(a.closeInspectorWindow))
		ui.Shortcut(0, ui.KeyEscape, act(a.closeInspectorWindow))
	} else {
		col.Ref(&a.workbench.inspector)
		col.OnShortcut(0, ui.KeyEscape, act(a.focusTraffic))
	}
	col.Style(s.Background(s.Palette.Background))
	// A zoomed window too short for the detail's panes scrolls the page rather
	// than cutting the request editor off; at 100% a small window keeps the
	// layout it always had.
	size := a.workbench.layoutSize(col.Size())
	scroll := derive(func() bool {
		h := size.Get().Height
		return c.Zoom() > 1 && h > 0 && h < inspectorDetailMinHeight
	})

	col.Children(func() {
		ui.DynamicOn(scroll.Get, func(scroll bool) {
			if scroll {
				ui.ScrollView().Key("inspector-detail-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).
					Label(locales.RequestInspector()).Children(func() {
					ui.Column().Key("inspector-detail-page").Style(s.Width(s.Fill), s.Height(inspectorDetailMinHeight)).Children(func() {
						a.detailBody()
					})
				})
				return
			}
			a.detailBody()
		})
	})
}

// detailBody is what the inspector shows under its title: the chosen
// exchange's panes, or the note that none is chosen. Its shape is keyed on
// the choice and the pane, so a capture's own updates keep their place.
func (a *app) detailBody() {
	type detailShape struct {
		chosen  int
		multi   string
		flow    int
		millis  int
		ok      bool
		connect bool
		pane    int
		doc     *requestDocument
	}
	// Only inspect membership when the active set changes, not on every
	// model tick while a large selection is open.
	selection := observeValue(func() *ui.Set[int] { return a.chosen })
	multi := ui.NewMemo(func() string {
		set := selection.Get()
		if set.Len() < 2 {
			return ""
		}
		ids := set.Keys()
		slices.Sort(ids)
		return fmt.Sprint(ids)
	})
	shape := derive(func() detailShape {

		shape := detailShape{chosen: a.chosen.Len(), multi: multi.Get(), pane: a.inspect.pane}
		if f, ok := a.current(); ok {
			shape.ok, shape.flow, shape.connect = true, f.id, f.kind == "connect"
			shape.millis = f.millis // SSE duration settles when the stream closes.
			shape.doc = a.draftFor(f)
		}
		return shape
	})

	ui.DynamicOn(shape.Get, func(shape detailShape) {
		// One chosen row is the ordinary case and reads through current();
		// only a real multi-selection needs the scan of the whole table.
		if shape.multi != "" {
			if selected := ui.Untrack(a.selectedFlows); len(selected) > 1 {
				a.analysisDetail(selected)
				return
			}
		}
		f, ok := a.current()
		if !ok {
			ui.Row().Style(s.Height(uikit.HeightControl), s.Padding(0, uikit.SpaceL), s.Align(s.Center)).Children(func() {
				uikit.Hint(locales.NoRequestChosen())
			})
			ui.Divider()
			uikit.Hint(locales.CaptureARequestToInspect()).Style(s.Padding(uikit.SpaceXL))
			return
		}
		if shape.connect {
			a.connectDetail(f)
			return
		}
		d := shape.doc
		// The first keystroke promotes the live document in place. Only the
		// header changes; rebuilding the editor here would drop its focus.
		var bar *ui.Memo[captureBar]
		if d == nil && shape.pane == inspectorSplit && a.inspectorBelowList() {
			bar = a.captureBarLayout(f)
			ui.DynamicOn(bar.Get, func(layout captureBar) { a.capturedHeader(f, nil, layout) })
		} else {
			ui.DynamicOn(derive(func() *requestDocument { return a.flowDrafts[f.id] }).Get, func(*requestDocument) {
				a.capturedHeader(f, d, captureBar{})
			})
		}
		a.replayLinks(f)
		if len(f.actions) > 0 {
			a.ruleChain(f)
		}
		switch shape.pane {
		case inspectorDiff:
			a.inspectorPaneBar(locales.GitDiff(), locales.PreviousAndCurrentResponseFor())
			a.diffPane(f)
		case inspectorConnection:
			a.inspectorPaneBar(locales.Connection(), locales.RecordedConnectionEvidenceAtCapture())
			a.connectionView(f)
		case inspectorMessages:
			a.inspectorPaneBar(locales.MessagesTab(), locales.WebsocketMessagesOrSseEvents())
			a.messages(f)
		default:
			if d != nil {
				a.capturedDocument(f, d)
				return
			}
			a.splitInspector(f, bar)
		}
	})
}

// connectDetail keeps the tunnel's own two views: what the client must do to
// decrypt it, and what the proxy recorded while opening it.
func (a *app) connectDetail(f flow) {
	if a.tab > 1 {
		a.tab = 0
	}
	tab := bindField(&a.tab)
	// One row, as every other pane header: the tunnel's name, its views, and
	// what the exchange says on the right. Nothing here is the page's main
	// action, so nothing wears the primary button.
	bar := ui.Row().Style(s.Height(uikit.HeightPageRow), s.NoShrink(true), s.Padding(0, uikit.PageIconInset), s.Gap(uikit.SpaceM), s.Align(s.Center))
	size := a.workbench.layoutSize(bar.Size())
	bar.Children(func() {
		ui.Show(func() bool { return size.Get().Width >= uikit.Scaled(300) }, func() { a.captureStepper() })
		// The client that opened the tunnel, if the capture knows it: a name
		// with no icon was the placeholder this row used to spell out.
		ui.Show(func() bool { return f.process != "" && size.Get().Width >= uikit.Scaled(560) }, func() {
			if src, ok := a.clientIcon(f.process, f.processPath); ok {
				ui.Image(func() ui.ImageSource { return src }).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
			} else {
				clientBadge(f.process)
			}
			uikit.Tip(uikit.Body(f.process).Style(s.FontWeight(s.Weight(500)), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…")), strings.TrimSpace(f.process+"\n"+f.processPath))
		})
		uikit.Tabs(tab, "", locales.HttpsSetup(), locales.Connection()).Style(s.NoShrink(true))
		ui.Spacer()
		if f.conn.error != "" {
			uikit.Tip(uikit.ErrorText(locales.StageFailed(cmp.Or(stateLabel(f.conn.errorStage), locales.Connection()))).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…")), f.conn.error)
		}
		ui.Row().Style(s.Gap(uikit.SpaceXS), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
			uikit.Tip(uikit.Meta(f.host).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)), f.url)
			a.unicodeMarker("connect-host", f.host, false)
		})
		// The pane's own commands, where every other pane keeps them: a
		// text button here was cut to half a word in a narrow inspector.
		uikit.MoreMenu(locales.InspectorOptions(), func(m *ui.Menu) {
			items := []action{
				do("connect.diagnose", locales.DiagnoseThisConnection(), func() { a.openDiagnostics(&f, diagnoseMac) }),
				pick(a.actions(), "view.focus-inspector"),
			}
			// Decrypting everything this app opens is the wider permission
			// the panel used to offer as a link below the actions.
			if f.processPath != "" && !a.sslAll {
				items = append(items, a.appInspectionActions(capture.SSLApp{Name: f.process, Path: f.processPath})...)
			}
			actionMenu(m, items)
		})
	})
	ui.DynamicOn(observeField(&a.tab).Get, func(tab int) {
		if tab == 1 {
			a.connectionView(f)
			return
		}
		a.connectPanel(f)
	})
}

// exchangeResult spells the status as a person reads it, then the two numbers
// that say how much work the exchange took and carried.
func (a *app) exchangeResult(f flow, compact bool) {
	status := strconv.Itoa(f.status) + " " + http.StatusText(f.status)
	if compact && f.conn.error == "" {
		status = strconv.Itoa(f.status)
	}
	color := f.statusColor()
	if f.kind == "connect" {
		status, color = locales.Tunnel(), s.Palette.TextMuted
	}
	if f.conn.error != "" {
		status, color = locales.Failed(), s.Palette.Danger
		if f.kind == "connect" && f.status == 200 {
			status = locales.Connect200Failed()
		}
	}
	chip := uikit.StatusPill(status, color).Style(s.NoShrink(true))
	if f.conn.error != "" {
		uikit.Tip(chip, cmp.Or(stateLabel(f.conn.errorStage), locales.ConnectionLabel())+": "+f.conn.error)
	} else if doc := statusDoc(f.status); doc != "" {
		uikit.Tip(chip, doc)
	}
	if !compact {
		uikit.Body("·").Style(s.TextColor(s.Palette.Border))
		uikit.Hint(fmt.Sprintf("%d ms", f.millis)).Style(s.FontFeatures("tnum"), s.SingleLine(true))
		uikit.Body("·").Style(s.TextColor(s.Palette.Border))
		uikit.Hint(humanBytes(f.bytes)).Style(s.FontFeatures("tnum"), s.SingleLine(true))
	}
}

// inspectorMenu holds the exchange-wide views and the layout choices, so the
// default screen stays request beside response.
func (a *app) inspectorMenu(f flow) {
	uikit.MoreMenu(locales.InspectorOptions(), func(m *ui.Menu) { actionMenu(m, a.inspectorActions(f)) })
}

// paneWidth is how wide one pane of the inspector is: the whole inspector
// while the two sides stack, its request share beside the response.
func (a *app) paneWidth() float32 {
	width := a.inspectorWidth()
	if a.sidesStacked() {
		return width
	}
	return width * splitShare / 100
}

// paneWidthAt is how wide a pane was laid out, from the frame before, or the
// share it expects before the first layout.
func (a *app) paneWidthAt(h *ui.Element) float32 {
	if r := h.Bounds(); r.W > 0 {
		return r.W
	}
	return a.paneWidth()
}

// inspectorWidth is the main pane's width beneath the list, its share beside
// the list, or the full window while the inspector is focused.
func (a *app) inspectorWidth() float32 {
	width := a.contentWidth()
	if a.inspectorInWindow {
		return width
	}
	switch {
	case a.workbench.focused:
		width = a.windowWidth
	case a.page.capture() && a.workbench.sideBySide:
		// The share belongs to the traffic list, which only Capture shows
		// beside the inspector.
		share := a.workbench.sidePercent
		if share == 0 {
			share = 64
		}
		width = width * (100 - share) / 100
	}
	return width
}

// Below the traffic list, height is scarce. The shared URL bar spans both
// panes, so the request and response can sit alongside each other sooner.
func (a *app) inspectorBelowList() bool {
	return a.page.capture() && !a.workbench.sideBySide && !a.inspectorInWindow
}

func (a *app) sidesStacked() bool {
	if a.inspectorBelowList() {
		return a.inspectorWidth() < 680
	}
	return a.inspectorWidth() <= 760
}

// splitInspector puts the request beside the response, or above it in a
// column beside the list.
func (a *app) splitInspector(f flow, bar *ui.Memo[captureBar]) {
	if a.inspect.percent == 0 {
		a.inspect.percent = splitShare
	}
	request := func() { a.requestPane(f) }
	response := func() { a.responsePane(f, bar) }
	// The split is named for the exchange too: its panes are made when they
	// are created, so another flow needs its own split to read the new one.
	key := "inspector-sides" + a.detailKeySuffix + ":" + strconv.Itoa(f.id)
	percent, reset := &a.inspect.percent, float32(splitShare)
	if a.currentShowsProtobuf() && a.inspect.tab[0] != composeTabBody {
		if a.inspect.protobufPercent == 0 {
			a.inspect.protobufPercent = 25
		}
		percent, reset = &a.inspect.protobufPercent, 25
	}
	a.exchangePanes(key, percent, reset, request, response, false)
}

// Measure the space left after the URL, saved link and capture tools. A short
// inspector shows one side at a time without writing back a cramped split.
func (a *app) exchangePanes(key string, percent *float32, reset float32, request, response func(), editing bool) {
	area := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	size := a.workbench.layoutSize(area.Size())
	area.Children(func() {
		ui.DynamicOn(derive(a.sidesStacked).Get, func(stacked bool) {
			if !stacked {
				a.panelSplit(bindField(percent), reset, request, response, false).Style(s.Grow(1), s.MinHeight(0)).Key(key)
				return
			}
			ui.DynamicOn(func() bool {
				h := size.Get().Height
				// Allow for the format toolbar and two lines of body text.
				return h > 0 && h < requestPaneMinHeight+responsePaneMinHeight+2*uikit.HeightRow
			}, func(compact bool) {
				if !compact {
					split := uikit.SplitVerticalPercent(bindField(percent), request, response).Reset(reset)
					split.Element.Style(s.Grow(1), s.MinHeight(0)).Key(key)
					split.Limits(ui.SplitLimits{FirstMin: requestPaneMinHeight, SecondMin: responsePaneMinHeight})
					return
				}
				// Read the response first, but expose the request fields on Edit.
				initial := 1
				if editing {
					initial = 0
				}
				side := ui.NewSignal(initial)
				ui.Row().Style(s.Height(uikit.HeightPageRow), s.Align(s.Center), s.Padding(0, uikit.PanelPadding), s.NoShrink(true)).Children(func() {
					uikit.Segmented(side, locales.Request(), locales.Response()).Label(locales.RequestAndResponse())
					ui.Spacer()
					if !a.workbench.focused && !a.inspectorDetached {
						a.actionButton("view.focus-inspector", locales.FocusInspector())
					}
				})
				ui.TabPanels(side, request, response).Style(s.Overflow(s.Clip))
			})
		})
	})
}

// inspectorPaneKey names what one inspector pane shows: its tab, the exchange
// it belongs to, and how its body is read.
type inspectorPaneKey struct {
	tab, flow, mode int
	hasBody         bool
	noWrap          bool
	resultAbove     bool
	// shown is the body format the pane's header names.
	shown string
	notes resultNotes
}

// shownFormat is the body format side shows, for the keys of the panes.
func shownFormat(a *app, side int) string {
	shown, _ := a.bodyFormatShown(side)
	return shown
}

// requestPane reads the recorded request, independent of any edits.
func (a *app) requestPane(f flow) {
	pane := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(requestPaneMinHeight), s.Background(s.Palette.Background), s.Overflow(s.Clip)).Ref(&a.inspectorReqPane)
	paneSize, estimate := a.workbench.layoutSize(pane.Size()), a.paneWidthAt(&pane)
	pane.Children(func() {
		// The first frame measures the pane; a drag refits it on release.
		key, measured := paneWidth(paneSize, estimate)
		ui.DynamicOn(key, func(int) {
			width := measured()
			// The pane follows the exchange it shows as well as its tab:
			// another flow reads another body.
			ui.DynamicOn(derive(func() inspectorPaneKey {
				return inspectorPaneKey{tab: a.inspect.tab[0], flow: f.id, mode: a.bodyMode[1], shown: shownFormat(a, 1), noWrap: a.bodyNoWrap[1]}
			}).Get, func(pane inspectorPaneKey) {
				tab := pane.tab
				tools := paneTools{format: -1, width: width}
				if tab == composeTabBody {
					tools.format = 1
				}
				a.requestPaneHeader(&a.inspect.tab[0], nil, a.requestPaneViews(nil, f), tools)
				switch tab {
				case composeTabParams:
					a.paramsSide(f)
				case composeTabBody:
					a.bodySideView(f, 1)
				case composeTabRaw:
					a.rawSide(f, 1)
				case composeTabCookies:
					a.cookieView(f.reqHeader, false, &a.inspect.reveal[1], func() { a.saveFlowCookies(f) }, width)
				default:
					a.headersSide(f, 1, nil, true)
				}
			})
		})
	})
}

func (a *app) responsePane(f flow, bar *ui.Memo[captureBar]) {
	var jump insightJump
	r := &capture.Flow{
		Method: f.method, URL: f.url, Status: f.status, RequestHeader: f.reqHeader, ResponseHeader: f.respHeader,
		Conn:          capture.ConnInfo{Proto: f.conn.proto, Flows: f.conn.flows, Reused: f.conn.reused, TLS: f.conn.tls, Security: f.conn.security},
		ResponseProto: f.resProto, Timing: f.timing,
		At: f.at, RequestBody: f.reqBody, RequestBodyFile: f.reqFile, RequestBodySize: f.reqSize, RequestBodyError: f.reqError,
		ResponseBody: f.resBody, ResponseBodyFile: f.resFile,
		Bytes: f.bytes, ResponseBodySize: f.resSize, ResponseBodyBinary: f.resBinary, ResponseBodyError: f.resError,
	}
	pane := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(s.Palette.Background), s.Overflow(s.Clip)).Ref(&a.inspectorRespPane)
	paneSize, estimate := a.workbench.layoutSize(pane.Size()), a.paneWidthAt(&pane)
	pane.Children(func() {
		// The row and its view fit the pane they are laid out in, as the
		// request side does.
		key, measured := paneWidth(paneSize, estimate)
		ui.DynamicOn(key, func(int) {
			width := measured()
			ui.DynamicOn(derive(func() inspectorPaneKey {
				return inspectorPaneKey{tab: a.inspect.tab[1], flow: f.id, mode: a.bodyMode[0], shown: shownFormat(a, 0), noWrap: a.bodyNoWrap[0],
					resultAbove: bar != nil && bar.Get().result, hasBody: a.detailFor == f.id && a.body != "", notes: a.resultNotes(f)}
			}).Get, func(pane inspectorPaneKey) {
				tab := pane.tab
				more := a.responseViews(&a.inspect.tab[1], true, false)
				tools := paneTools{format: -1, width: width, reading: bar != nil}
				if tab == resViewBody && pane.hasBody {
					more = append(more, a.bodyPaneActions(0)...)
					alternate := ""
					mode := bodyModeJSON
					if jsonFamilyType(f.contentType(true)) && !f.bodyBinary(0, a.body) {
						alternate = locales.JsonTreeView()
						if pane.shown == "JSON" {
							alternate, mode = locales.Pretty(), bodyModePretty
						}
					}
					tools.view = func(compact bool) {
						a.bodyFormatView(0, compact)
						if !compact && alternate != "" {
							change := func() {
								a.bodyMode[0], a.bodyQuery[0] = mode, ""
							}
							icon := formatIcon
							if mode == bodyModeJSON {
								icon = lucide.ListTree()
							}
							bodyToolButton(alternate, alternate, icon, false, false, change)
						}
					}
					tools.body = func() { a.capturedResponseBodyTools(f, pane.shown == "JSON") }
					// Only the panes below the list need to reclaim a row. In a
					// side inspector keep the tabs mounted through first layout.
					if tools.reading {
						tools.bodyWidth = capturedToolsWidth(pane.shown, alternate)
					}
				}
				sum := responseSummaryOf(f)
				sum.capture, sum.notes = &f, pane.notes
				if pane.resultAbove {
					sum.title, sum.duration, sum.detail = "", "", ""
				}
				if tools.bodyWidth > 0 {
					// The tools can cross the fit boundary within a single paneWidth
					// step. Refit just the strip, leaving the body reader in place.
					ui.DynamicOn(func() float32 { return cmp.Or(paneSize.Get().Width, width) }, func(w float32) {
						tools.width = w
						a.responsePaneHeader(&a.inspect.tab[1], sum, slices.Clone(more), tools)
					})
				} else {
					a.responsePaneHeader(&a.inspect.tab[1], sum, more, tools)
				}
				if tab != resViewInsights {
					jump = insightJump{}
				}
				switch tab {
				case resViewBody:
					if key, lesson := responseLesson(r); lesson != "" && !a.hideInsightHints {
						responseHint(lesson, func() {
							jump = insightJump{topic: key, back: func() { a.inspect.tab[1] = resViewBody }}
							a.inspect.tab[1] = resViewInsights
						}, "", nil)
					}
					a.bodySideView(f, 0)
				case resViewRaw:
					a.rawSide(f, 0)
				case resViewTiming:
					a.timingView(f)
				case resViewInsights:
					a.captureInsights(f, r, width, jump)
				case resViewCookies:
					a.cookieView(f.respHeader, true, &a.inspect.reveal[0], func() { a.saveFlowCookies(f) }, width)
				case resViewContract:
					a.contractView(fmt.Sprintf("capture:%d:%s:%d", f.id, f.url, f.status), a.flowExchange(f))
				case resViewMessages:
					a.messages(f)
				default:
					a.headersSide(f, 0, responseLinks(r, func(target insightJump) {
						jump = target
						jump.back = func() { a.inspect.tab[1] = resViewHeaders }
						a.inspect.tab[1] = resViewInsights
					}), tools.reading)
				}
			})
		})
	})
}

// paneView is one view a pane can show: its constant, the label the row or
// the More menu prints, and a quiet count after it. A row may color a count
// that reports a state, as Checks does.
type paneView struct {
	view  int
	label string
	count string
	// dot lights the tab with Success: the view has content, as Postman
	// marks Body and Scripts. A count says how much; a dot only says there
	// is something to read.
	dot bool
}

// paneTools are what a pane's row offers past its tabs: the controls the
// caller draws at the row's end, the body side whose format menu the row
// holds, what the row leaves out when it runs out of room, and the response's
// own body view switcher and tools. The tabs and the status always keep their
// room; everything else yields, numbers first.
type paneTools struct {
	reading   bool // read-only capture, not the original response beside a draft
	bodyWidth float32
	// width is how wide the pane was laid out, from the last frame. Zero
	// falls back to the pane's share of the window.
	width float32
	// draw paints the caller's own controls in the room the row has left
	// for them. What it does not draw it adds through overflow.
	draw func(room *paneRoom)
	// format is the body side whose format menu the request pane's row holds.
	format int
	// view draws the response body's view switcher in its own row under the
	// tabs: its current representation with its icon, and the menu that
	// changes it. compact drops the label and keeps the icon when narrow.
	view func(compact bool)
	// body draws the response body's compact tools at that row's end.
	body func()
	// saveResponse are the editor response's save actions, drawn as the Save
	// Response menu before the pane's ⋯ when the row has room. A narrow row
	// keeps them in ⋯ instead. saveResponseBuild computes them as the menu
	// opens, so a save that happens while it is closed reaches the menu.
	saveResponse      []action
	saveResponseBuild func() []action
	// overflow adds to the pane's menu what the row left out.
	overflow func([]action) []action
}

// paneRoom is the width a row has left for what it reports past its tabs.
// Pieces take it in the order of the row, and one that does not fit goes to
// the pane's menu instead of pushing a tab off the row.
type paneRoom struct{ left float32 }

// fits takes width, and the gap after it, when the room has them.
func (r *paneRoom) fits(width float32) bool {
	if r.left < width {
		return false
	}
	r.left -= width + 8
	return true
}

// paneTextWidth measures text as a pane's row prints it: in the window's own
// font, at the given size and weight.
func paneTextWidth(text string, size float32, weight int) float32 {
	return ui.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight)), s.Font(paneFont())), 0).Width
}

// paneFont is the theme's font, the same in light and dark. It is read from
// uikit's theme rather than the window's, so a binding may measure while a
// tick runs outside the window, as a test's does.
var paneFont = sync.OnceValue(func() string { return uikit.Theme(false).Font })

// paneCountWidth measures a tab's count as tabs draw it: Meta sets tabular
// figures, and a plain measurement calls "1" 1.8 points narrower than it
// prints, which is room a full row does not have.
func paneCountWidth(count string) float32 {
	return ui.ShapeText(count, s.Of(s.FontSize(uikit.Scaled(uikit.TextMeta)), s.FontWeight(400), s.FontFeatures("tnum"), s.Font(paneFont())), 0).Width
}

// paneTitleWidth is the room a pane's title takes: its status dot when it has
// one, the gap after it and the name.
func paneTitleWidth(title string, dot bool) float32 {
	if !dot {
		return paneTextWidth(title, uikit.TextBody, 500)
	}
	return 6 + uikit.SpaceS + paneTextWidth(title, uikit.TextBody, 500)
}

// Fitting both panes measures the same fixed tab labels many times per
// selection. Cache only the localized labels, never exchange data or counts.
var paneTabWidths sync.Map

// paneTabsWidth is the room the tabs take, as uikit lays them out: each tab's
// padding, its label, its dot or count and the gaps between them. sub measures
// the underlined second-level row, whose tabs are inset and spaced wider than
// the chip row's.
func paneTabsWidth(labels, counts []string, dots []bool, sub bool) float32 {
	gap, inset := uikit.SpaceHair, uikit.SpaceS
	if sub {
		gap, inset = uikit.SpaceS, uikit.SpaceS
	}
	var w float32
	for i, label := range labels {
		if i > 0 {
			w += gap
		}
		key := struct {
			label string
			size  float32
		}{label, uikit.Scaled(uikit.TextSmall)}
		measured, ok := paneTabWidths.Load(key)
		if !ok {
			measured = paneTextWidth(label, key.size, 400)
			paneTabWidths.Store(key, measured)
		}
		w += 2*inset + measured.(float32)
		if i < len(dots) && dots[i] {
			w += uikit.SpaceXS + uikit.DotSize
		}
		if i < len(counts) && counts[i] != "" && counts[i] != "0" {
			w += uikit.SpaceXS + paneCountWidth(counts[i])
		}
	}
	return w
}

// saveResponseWidth is the room the response header's Save Response menu
// takes: its label, chevron and padding, and the gap the actions row keeps
// before the pane's ⋯.
func saveResponseWidth() float32 {
	return paneTextWidth(locales.SaveResponse(), uikit.TextMeta, 500) +
		12 + uikit.SpaceHair + 2*uikit.SpaceXS +
		uikit.SpaceXS
}

// saveResponseCompactWidth is the same menu with only the save icon and the
// chevron, for a row that has room for the action but not its name.
func saveResponseCompactWidth() float32 {
	return 2*uikit.IconInline + uikit.SpaceXS + 2*uikit.SpaceXS +
		uikit.SpaceM
}

// paneRoomFor is what a row has left once its title, its tabs, its trailing
// link and its menu have theirs.
func paneRoomFor(width float32, title string, dot bool, labels, counts []string, dots []bool, menu float32) paneRoom {
	return paneRoom{left: width - 2*uikit.SpaceL - paneTitleWidth(title, dot) - paneTabsWidth(labels, counts, dots, true) - 2*uikit.SpaceM - menu}
}

// Reserve the dot even when empty so editing a field can't displace a tab.
func paneMoreWidth() float32 {
	return paneTextWidth(locales.More(), uikit.Scaled(uikit.TextBody), 400) + 2*uikit.Scaled(uikit.ControlPaddingXSmall) + uikit.SpaceXS + uikit.DotSize
}

// paneMenuWidth is the room the pane's own ⋯ takes at the row's end.
const paneMenuWidth = 45

// paneFormatWidth is the room a body's format menu takes: its label, the
// control's padding and its chevron.
func (a *app) paneFormatWidth(side int) float32 {
	label, ok := a.bodyFormatShown(side)
	if !ok {
		return 0
	}
	return paneTextWidth(label, uikit.TextBody, 400) + 2*uikit.SpaceM + 14
}

// requestPaneTabs are the views the request pane's row starts with: Params
// first, as Postman's request editor has it, then Headers, Body and Auth.
func requestPaneTabs(d *requestDocument, f flow) []paneView {
	params := requestParamCount(d, f)
	views := []paneView{
		{composeTabParams, locales.Params(), params, false},
		{composeTabHeaders, locales.RequestHeadersLabel(), requestHeaderCount(d, f), false},
		{composeTabBody, locales.Body(), "", requestBodyHasContent(d)},
	}
	if d != nil {
		views = append(views, paneView{composeTabAuth, locales.Auth(), "", d.auth.Type != "" && d.auth.Type != "None" && d.auth.Type != request.AuthInherit})
	}
	return views
}

// requestBodyHasContent reports whether the Body tab has anything to show.
func requestBodyHasContent(d *requestDocument) bool {
	if d == nil {
		return false
	}
	switch d.bodyMode {
	case "URL encoded", "Multipart":
		return slices.ContainsFunc(d.formFields, func(f request.Field) bool {
			return !f.Disabled && (f.Name != "" || f.Value != "")
		})
	case "None":
		return false
	case "Binary":
		return d.bodyFile != ""
	case "GraphQL":
		return strings.TrimSpace(d.graphql.Query) != ""
	default:
		return strings.TrimSpace(d.composeBody) != ""
	}
}

// requestPaneViews is the full row order: the start above, then Scripts and
// Settings, then the quieter views. The row keeps as many as fit and puts the
// rest in More.
func (a *app) requestPaneViews(d *requestDocument, f flow) []paneView {
	views := requestPaneTabs(d, f)
	return append(views, a.requestMoreViews(d, f)...)
}

func paneLabelsAndCounts(views []paneView) ([]string, []string, []bool) {
	labels, counts, dots := make([]string, len(views)), make([]string, len(views)), make([]bool, len(views))
	for i, v := range views {
		labels[i], counts[i], dots[i] = v.label, v.count, v.dot
	}
	return labels, counts, dots
}

// A direction label uses only spare room. It must never move a tab into More.
func capturePaneLabel(title string, icon *ui.SVG, spare float32) {
	gap := uikit.SpaceXS
	if spare < uikit.IconInline+gap+paneTitleWidth(title, false)+uikit.SpaceM {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(gap), s.NoShrink(true), s.MarginStart(uikit.SpaceS)).Children(func() {
		uikit.Glyph(icon)
		uikit.BodyStrong(title).Style(s.SingleLine(true))
	})
}

// requestPaneHeader draws the request pane's one row and settles the view it
// shows. It starts with the full ordered row, keeps as many views as fit, and
// puts the rest in More; the selected view always stays in the row. More is
// hidden when nothing overflows, unless extra actions need it.
func (a *app) requestPaneHeader(selected *int, d *requestDocument, everything []paneView, tools paneTools) {
	before := *selected
	all := everything
	var baseExtra []action
	if before == composeTabBody && (d == nil || d.bodyMode != "None") {
		baseExtra = a.bodyPaneActions(1)
	}
	width := tools.width
	if width <= 0 {
		width = a.paneWidth()
	}
	formatWidth := float32(0)
	if tools.format >= 0 {
		formatWidth = a.paneFormatWidth(tools.format)
	}
	core := 3 // Params, Headers, Body
	if d != nil {
		core++ // Auth
	}
	coreLabels, coreCounts, coreDots := paneLabelsAndCounts(all[:core])
	// A row that cannot hold its first four views as whole words, or that is
	// too narrow for a row of tabs to be useful, becomes one select naming the
	// view on screen. The old partial More left the reader with some tabs and
	// a menu whose contents moved with the pane's width; this replaces it at
	// the narrow end instead of cutting the row into pieces.
	narrow := !a.inspectorBelowList() && width < uikit.WidthWide+uikit.WidthPicker-uikit.HeightControl &&
		a.contentWidth() < 3*uikit.WidthWide+uikit.WidthField/2
	if width > 0 && (narrow || paneRoomFor(width, "", false, coreLabels, coreCounts, coreDots, 0).left < 0) {
		a.collapsedRequestTabs(selected, all, baseExtra, tools.format)
		return
	}
	// The manager has its own entry at the row's end. Its words fit only
	// when the whole row leaves room for them; otherwise the 24-point cookie
	// button keeps the action without repeating the Cookies tab's name.
	manageLabel := locales.ManageCookies()
	manageText := paneTextWidth(manageLabel, uikit.Scaled(uikit.TextMeta), 400) + 2*uikit.Scaled(uikit.ControlPaddingXSmall) + uikit.IconInline + uikit.SpaceXS
	manageWidth := float32(24)
	allLabels, allCounts, allDots := paneLabelsAndCounts(all)
	showManageText := paneRoomFor(width, "", false, allLabels, allCounts, allDots, 0).left >= manageText
	if showManageText {
		manageWidth = manageText
	}
	roomFor := func(views []paneView, menu float32) paneRoom {
		labels, counts, dots := paneLabelsAndCounts(views)
		room := paneRoomFor(width, "", false, labels, counts, dots, menu)
		room.left -= manageWidth
		return room
	}
	// Raw joins the row only when the row can still hold every view whole:
	// the room a narrower pane has goes to the views a request is edited in,
	// and Raw waits in More. The read-only request pane is the one with Raw.
	rawHidden := false
	if d == nil {
		menu := float32(0)
		if len(baseExtra) > 0 {
			menu = paneMoreWidth()
		}
		if before != composeTabRaw && roomFor(all, menu).left < 0 {
			all = slices.DeleteFunc(slices.Clone(all), func(v paneView) bool { return v.view == composeTabRaw })
			rawHidden = true
		}
	}
	labels, counts, dots := paneLabelsAndCounts(all)
	room := roomFor(all, 0)
	showFormat := tools.format >= 0 && room.fits(formatWidth)
	extra := baseExtra
	if !showFormat && tools.format >= 0 {
		extra = append([]action{submenu(bodyFormatLabel(tools.format), a.bodyFormatActions(tools.format)...)}, extra...)
	}
	views := all
	var more []paneView
	showMore := false
	if len(extra) > 0 || room.left < 0 || rawHidden {
		// The row needs More, for overflow, its own actions, or a view it
		// keeps out of the row. Reserve its room, then drop whole views from
		// the right until the rest fit.
		showMore = true
		menu := paneMoreWidth()
		views = slices.Clone(all)
		for len(views) > 1 {
			labels, counts, dots = paneLabelsAndCounts(views)
			room = roomFor(views, menu)
			if room.left >= 0 {
				break
			}
			at := -1
			for i, view := range slices.Backward(views) {
				if view.view != before {
					at = i
					break
				}
			}
			if at < 0 {
				break
			}
			views = slices.Delete(views, at, at+1)
		}
		more = slices.DeleteFunc(slices.Clone(everything), func(v paneView) bool {
			return slices.Contains(views, v)
		})
		labels, counts, dots = paneLabelsAndCounts(views)
		room = roomFor(views, menu)
		showFormat = tools.format >= 0 && room.fits(formatWidth)
		extra = baseExtra
		if !showFormat && tools.format >= 0 {
			extra = append([]action{submenu(bodyFormatLabel(tools.format), a.bodyFormatActions(tools.format)...)}, extra...)
		}
	}
	shown := slices.IndexFunc(views, func(v paneView) bool { return v.view == before })
	tab := ui.NewSignal(shown)
	ui.Watch(tab.Get, func(index, previous int) {
		if index == previous || index < 0 || index >= len(views) || views[index].view == *selected {
			return
		}
		*selected = views[index].view
		a.inspect.focus = 1
		changed()
	})
	uikit.PaneHeader(func() {
		ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
			if selected == &a.inspect.tab[0] {
				capturePaneLabel(locales.Request(), lucide.ArrowUpRight(), room.left)
			}
			uikit.TabStrip(func() {
				tabs := make([]uikit.Tab, len(labels))
				for i, label := range labels {
					tabs[i] = uikit.Tab{Label: label, Count: counts[i], Dot: dots[i]}
				}
				uikit.Tabs(tab, locales.RequestPaneName(), tabs...)
			}).Style(s.Grow(1), s.Height(s.Fill)).Label(locales.RequestPaneName()).OnClick(act(func() { a.inspect.focus = 1 }))
		})
	}, func() {
		// Manage cookies and the row's menus are one unit at its end: the
		// header's own 8-point gap is what separates that unit from the
		// tabs, and 4 points is all there is inside it.
		ui.Row().Style(s.NoShrink(true), s.Gap(uikit.SpaceXS), s.Align(s.Center)).Children(func() {
			// One control, made once: the row's words or the 24-point icon,
			// whichever the row has room for. Making one and then the other
			// would leave both in the row, and only the second with a click.
			var manage ui.Element
			if showManageText {
				manage = uikit.LinkButton(manageLabel, cookieIcon).Label(manageLabel).Style(s.Height(uikit.HeightControlSmall))
			} else {
				manage = uikit.RowIconButton(manageLabel, manageLabel, cookieIcon).Style(s.Width(24), s.Height(24))
			}
			manage.OnClick(act(func() {
				a.openCookies()
				a.inspect.focus = 1
			}))
			if showMore {
				a.requestMoreMenu(selected, more, extra)
			}
			if showFormat {
				a.bodyFormatMenu(tools.format)
			}
		})
	})
}

// protocolTabRow is the one row above a protocol editor: its tabs, in the
// same underlined style as the HTTP request's. When the whole row does not
// fit, it becomes one select naming the tab on screen, so no protocol's
// tabs are cut into a partial More.
func protocolTabRow(selected *int, prefix string, labels []string, width float32) {
	fit := width <= 0 || paneTabsWidth(labels, nil, nil, true)+2*uikit.SpaceL <= width
	tab := bindField(selected)
	start := uikit.SpaceS
	if !fit {
		start = uikit.SpaceXS
	}
	ui.Row().Style(s.Height(uikit.HeightPageRow), s.NoShrink(true), s.Padding(0, uikit.PanelPadding, 0, start), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
		if fit {
			uikit.Tabs(tab, prefix, labels...).Style(s.Grow(1))
			return
		}
		current := labels[max(0, min(*selected, len(labels)-1))]
		uikit.ToolbarSelect(current, func(m *ui.Menu) {
			for i, label := range labels {
				m.Item(label).Checked(i == *selected).OnClick(func() {
					tab.Set(i)
				})
			}
		}).Label(prefix)
	})
}

// paneMenuLabel is a view's label in a collapsed row's menu: its count and
// its content dot travel with it, as the tab keeps them when the row fits.
func paneMenuLabel(v paneView) string {
	label := v.label
	if v.count != "" {
		label += " " + v.count
	}
	if v.dot {
		label += " •"
	}
	return label
}

// collapsedRequestTabs is the request row when its tabs do not fit: one select
// naming the view on screen, with every view, its count and its content marker
// in the menu. It replaces the partial More that used to cut the row.
func (a *app) collapsedRequestTabs(selected *int, views []paneView, extra []action, format int) {
	current := locales.Request()
	for _, v := range views {
		if v.view == *selected {
			current = paneMenuLabel(v)
			break
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightPageRow), s.Padding(0, uikit.PageIconInset, 0, uikit.SpaceXS), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
		uikit.ToolbarSelect(current, func(m *ui.Menu) {
			for _, v := range views {
				m.Item(paneMenuLabel(v)).Checked(v.view == *selected).OnClick(func() {
					*selected = v.view
					changed()
				})
			}
		}).Label(locales.RequestPaneName())
		ui.Spacer()
		if format >= 0 {
			a.bodyFormatMenu(format)
		}
		if len(extra) > 0 {
			uikit.MoreMenu(locales.RequestPaneOptions(), func(m *ui.Menu) { actionMenu(m, extra) })
		}
	})
}

// paneLabels are a row's labels, for measuring it.
func paneLabels(views []paneView) []string {
	labels := make([]string, len(views))
	for i, v := range views {
		labels[i] = v.label
	}
	return labels
}

// paneCounts are a row's counts, for measuring the same tabs the row draws.
func paneCounts(views []paneView) []string {
	counts := make([]string, len(views))
	for i, v := range views {
		counts[i] = v.count
	}
	return counts
}

// requestMoreViews are the request views after the row's start, in the order
// the row tries to keep them: the parts of a document read or edited one at a
// time, and the capture a draft came from.
func (a *app) requestMoreViews(d *requestDocument, f flow) []paneView {
	cookies := paneView{composeTabCookies, locales.Cookies2(), requestCookieCount(f.reqHeader), false}
	if d == nil {
		return []paneView{{composeTabRaw, locales.Raw(), "", false}, cookies}
	}
	examples := ""
	if n := len(d.examples); n > 0 {
		examples = strconv.Itoa(n)
	}
	more := []paneView{
		{composeTabScripts, locales.Scripts(), "", strings.TrimSpace(d.composePre) != "" || strings.TrimSpace(d.composePost) != ""},
		{composeTabSettings, locales.Settings(), "", !d.settings.IsZero()},
		{composeTabChecks, locales.Checks(), checkCount(d), false},
		{composeTabExamples, locales.Examples(), examples, false},
		{composeTabDocs, locales.Docs(), "", strings.TrimSpace(d.description) != ""},
	}
	// The capture is only somewhere else to go once the draft differs from
	// it: until then the tabs are the capture.
	if a.edited(f.id) {
		more = append(more, paneView{composeTabOriginal, locales.OriginalTab(), "", false})
	}
	return append(more, cookies)
}

// requestCookieCount is how many cookies the request's Cookie header carries,
// as the request Cookies tab says. Invalid lines are left for the view to
// report.
func requestCookieCount(header http.Header) string {
	n := 0
	for _, line := range header.Values("Cookie") {
		cookies, err := http.ParseCookie(line)
		if err == nil {
			n += len(cookies)
		}
	}
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// requestHeaderCount is how many headers the request sends, as its tab says.
func requestHeaderCount(d *requestDocument, f flow) string {
	if d == nil {
		if len(f.reqHeader) == 0 {
			return ""
		}
		return fmt.Sprint(len(f.reqHeader))
	}
	headers := d.headerRows
	if d.headerBulk || headers == nil {
		headers = parseHeaderRows(d.composeHeaders)
	}
	n := 0
	for _, row := range headers {
		if !row.Disabled && row.Name != "" {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// requestParamCount is how many query values the URL carries.
func requestParamCount(d *requestDocument, f flow) string {
	raw := f.url
	if d != nil {
		raw = d.composeURL
	}
	rows, err := parseQueryRows(raw)
	if err != nil || len(rows) == 0 {
		return ""
	}
	return strconv.Itoa(len(rows))
}

// checkCount is how many checks the request's scripts assert.
func checkCount(d *requestDocument) string {
	n := 0
	if strings.TrimSpace(d.checks.Status) != "" {
		n++
	}
	for _, block := range []string{d.checks.Headers, d.checks.JSON} {
		for line := range strings.SplitSeq(block, "\n") {
			if strings.TrimSpace(line) != "" {
				n++
			}
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func (a *app) requestMoreMenu(selected *int, more []paneView, extra []action) {
	var marked []string
	for _, v := range more {
		if v.dot || v.count != "" {
			marked = append(marked, v.label)
		}
	}
	name := locales.RequestPaneOptions()
	if len(marked) > 0 {
		name = locales.RequestTabsWithContent(strings.Join(marked, ", "))
	}
	button := uikit.TabMenu(locales.More(), name, func(m *ui.Menu) {
		var items []action
		for _, v := range more {
			label := v.label
			if v.count != "" {
				label += " " + v.count
			} else if v.dot {
				label = locales.RequestTabWithContent(v.label)
			}
			items = append(items, do("request.view", label, func() { *selected = v.view; changed() }).
				checked(checkbox(*selected == v.view)).in("views"))
		}
		actionMenu(m, append(items, extra...))
	})
	if len(marked) > 0 {
		button.Label(locales.RequestPaneOptions()).Children(uikit.TabDot)
	}
}

// responseSummary is what a response pane's header says about what it shows.
type responseSummary struct {
	title, duration, detail string
	status                  int
	timing                  uikit.Timing
	size                    uikit.SizeFacts
	network                 uikit.NetworkFacts
	stream                  bool  // the messages are a view of their own
	capture                 *flow // whose status and time a rule can change
	notes                   resultNotes
	limited                 bool // the body shown is a preview of a larger one
	// headers and cookies are the counts their tabs report; checks is the
	// passing count of a send that ran checks, and checksFailed and
	// checksPassed choose the count's danger or success role.
	headers, cookies string
	checks           string
	checksFailed     bool
	checksPassed     bool
}

// responseSummaryOf reads a capture's result.
func responseSummaryOf(f flow) responseSummary {
	title := locales.NoResponse()
	if f.status != 0 {
		title = strings.TrimSpace(strconv.Itoa(f.status) + " " + http.StatusText(f.status))
	}
	if f.conn.error != "" {
		// The exchange failed at the transport, so any status here is the
		// proxy's own error page, not the server's answer. The response pane
		// explains the failure instead of leaving a status row where one
		// would be.
		title = ""
	}
	uncompressed := max(f.resSize, len(f.resBody))
	return responseSummary{title: title, status: f.status, duration: responseDuration(f.millis), detail: uikit.ByteSize(len(f.resHeaders) + f.bytes),
		timing: headlineTiming(f), stream: f.kind == "ws" || f.kind == "sse",
		size: uikit.SizeFacts{
			ResponseHeaders: len(f.resHeaders), ResponseBody: f.bytes, ResponseUncompressed: uncompressed,
			RequestHeaders: len(f.reqHeaders), RequestBody: f.wireSize(),
		},
		network: uikit.NetworkFacts{
			Version: httpVersionLabel(cmp.Or(f.resProto, f.conn.proto)), Local: f.conn.proxy, Remote: f.conn.remote,
			TLSProtocol: f.conn.tls, Cipher: f.conn.cipher,
			CertCN: f.conn.certCN, Issuer: f.conn.issuer, ValidUntil: f.conn.certUntil,
			Warning: certificateWarning(f.conn.log, f.conn.certCN, f.conn.issuer),
		},
		headers: responseHeaderCount(f.respHeader), cookies: responseCookieCount(f.respHeader)}
}

// headerLineCount is how many header lines a block carries: one per value,
// which is the row count the Headers tab prints.
func headerLineCount(header http.Header) int {
	n := 0
	for _, values := range header {
		n += len(values)
	}
	return n
}

// responseHeaderCount is how many header lines the Headers tab prints.
func responseHeaderCount(header http.Header) string {
	if n := headerLineCount(header); n > 0 {
		return strconv.Itoa(n)
	}
	return ""
}

// responseCookieCount is how many Set-Cookie lines the Cookies tab reads.
func responseCookieCount(header http.Header) string {
	cookies, _ := parseResponseCookies(header)
	if len(cookies) == 0 {
		return ""
	}
	return strconv.Itoa(len(cookies))
}

// responseDuration prints a response's time the way the bar reads it: whole
// milliseconds under a second, then seconds with two decimals.
func responseDuration(millis int) string {
	if millis >= 1000 {
		return fmt.Sprintf("%.2f s", float64(millis)/1000)
	}
	return fmt.Sprintf("%d ms", millis)
}

// sentSummaryOf reads what the last send got back.
func sentSummaryOf(r *capture.Flow, outcome string) responseSummary {
	sum := responseSummary{title: locales.NoResponse(), status: r.Status,
		duration: responseDuration(r.Millis), detail: uikit.ByteSize(len(r.ResponseHeaders) + r.Bytes),
		headers: responseHeaderCount(r.ResponseHeader), cookies: responseCookieCount(r.ResponseHeader)}
	if r.Status != 0 {
		sum.title = strings.TrimSpace(strconv.Itoa(r.Status) + " " + http.StatusText(r.Status))
	}
	if outcome == "Network error" {
		// The send failed before a response existed. Postman keeps the row
		// clear and lets the error explanation speak; a status here would be
		// an empty or stale one.
		sum.title, sum.duration, sum.detail = "", "", ""
	}
	requestBody := max(r.RequestBodyWireSize, r.RequestBodySize)
	uncompressed := max(r.ResponseBodySize, len(r.ResponseBody))
	sum.size = uikit.SizeFacts{
		ResponseHeaders: len(r.ResponseHeaders), ResponseBody: r.Bytes, ResponseUncompressed: uncompressed,
		RequestHeaders: len(r.RequestHeaders), RequestBody: requestBody,
	}
	sum.network = uikit.NetworkFacts{
		Version: httpVersionLabel(cmp.Or(r.ResponseProto, r.Conn.Proto)), Local: r.Conn.Proxy, Remote: r.Conn.Remote,
		TLSProtocol: r.Conn.TLS, Cipher: r.Conn.Cipher,
		CertCN: r.Conn.CertCN, Issuer: r.Conn.Issuer, ValidUntil: r.Conn.CertUntil,
		Warning: certificateWarning(r.Conn.Log, r.Conn.CertCN, r.Conn.Issuer),
	}
	sum.timing = headlineTiming(flow{wait: r.Wait, download: r.Download, timing: r.Timing, conn: conn{
		resolved: r.Conn.Resolved, lookupMs: r.Conn.LookupMs, dnsFresh: r.Conn.DNSFresh, flows: r.Conn.Flows, tls: r.Conn.TLS,
	}})

	return sum
}

// httpVersionLabel prints a protocol the way a status row does: HTTP/2.0 is
// HTTP/2, while HTTP/1.1 keeps its minor version.
func httpVersionLabel(proto string) string {
	switch proto = strings.TrimSpace(proto); proto {
	case "HTTP/2.0":
		return "HTTP/2"
	case "HTTP/3.0":
		return "HTTP/3"
	default:
		return proto
	}
}

// certificateWarning is why a kept upstream certificate is not trusted. The
// capture already records the verification outcome in its connection log, so
// the status card reads that line rather than recording the same fact twice;
// an issuer that names the certificate itself is a self-signed one.
func certificateWarning(log, certCN, issuer string) string {
	if !strings.Contains(log, "Upstream certificate verification: skipped") {
		return ""
	}
	if certCN != "" && certCN == issuer {
		return locales.SelfSignedCertificate()
	}
	return locales.CertificateNotTrustedAllowed()
}

// statusMeaning is the one sentence a status card says about a code. A code
// with a meaning of its own takes it; the rest speak for their class.
func statusMeaning(status int) string {
	switch status {
	case 200:
		return locales.StatusMeaningOK()
	case 201:
		return locales.StatusMeaningCreated()
	case 204:
		return locales.StatusMeaningNoContent()
	case 304:
		return locales.StatusMeaningNotModified()
	case 400:
		return locales.StatusMeaningBadRequest()
	case 401:
		return locales.StatusMeaningUnauthorized()
	case 403:
		return locales.StatusMeaningForbidden()
	case 404:
		return locales.StatusMeaningNotFound()
	case 409:
		return locales.StatusMeaningConflict()
	case 415:
		return locales.StatusMeaningUnsupportedType()
	case 422:
		return locales.StatusMeaningUnprocessable()
	case 429:
		return locales.StatusMeaningTooManyRequests()
	case 500:
		return locales.StatusMeaningInternalError()
	case 502:
		return locales.StatusMeaningBadGateway()
	case 503:
		return locales.StatusMeaningUnavailable()
	case 504:
		return locales.StatusMeaningGatewayTimeout()
	}
	switch {
	case status >= 100 && status < 200:
		return locales.StatusMeaningInformational()
	case status >= 200 && status < 300:
		return locales.StatusMeaningSuccess()
	case status >= 300 && status < 400:
		return locales.StatusMeaningRedirect()
	case status >= 400 && status < 500:
		return locales.StatusMeaningClientError()
	case status >= 500 && status < 600:
		return locales.StatusMeaningServerError()
	default:
		return locales.StatusMeaningOther()
	}
}

// responseStatus draws the status between what the server sent and what new
// requests get. label is what the pill prints.
func (a *app) responseStatus(sum responseSummary, label string) {
	meaning := ""
	if sum.status != 0 {
		meaning = statusMeaning(sum.status)
	}
	sum.notes.status.before(uikit.Small[string])
	a.resultMenu(uikit.ResponseStatus(sum.status, label, sum.title, meaning), sum.capture, "response.status")
	if sum.notes.status.next != "" {
		sum.notes.status.arrow(uikit.Small[string]).Style(s.NoShrink(true))
	}
}

func (a *app) responseTime(sum responseSummary, selected *int) {
	time := uikit.ResponseTime(sum.duration, sum.timing)
	if sum.notes.delay.changed() {
		time.Style(s.Background(changedFill()))
	}
	a.resultMenu(time, sum.capture, delayPath)
	time.Focusable().Role(ui.RoleLink).Style(s.Cursor(s.CursorPointer)).OnClick(act(func() {
		*selected = resViewTiming
		a.inspect.focus = 0
	}))
	if sum.notes.delay.next != "" {
		sum.notes.delay.arrow(uikit.Small[string]).Style(s.NoShrink(true))
	}
}

// Include the gap to More. The tree omits wrap and find.
func capturedToolsWidth(shown, alternate string) float32 {
	gap := uikit.SpaceHair
	width := paneTextWidth(shown, uikit.Scaled(uikit.TextBody), 400) + uikit.IconInline + uikit.SpaceCompact + 2*uikit.SpaceS + 2*uikit.SpaceXS
	if alternate != "" {
		width += gap + uikit.HeightControlSmall
	}
	buttons := 5
	if shown == "JSON" {
		buttons = 3
	}
	return width + float32(buttons)*(gap+uikit.HeightControlSmall) + uikit.SpaceXS
}

// responsePaneHeader draws the response pane's top bar: the body's view
// switcher and the response tabs, then the status, duration and size, the
// history action and the pane's ⋯. The body's own tools sit on a compact row
// under it when the Body view is showing.
func (a *app) responsePaneHeader(selected *int, sum responseSummary, more []action, tools paneTools) {
	views := []paneView{{resViewBody, locales.Body(), "", false}}
	if sum.checks != "" {
		views = append(views, paneView{resViewTests, locales.Checks(), sum.checks, false})
	}
	views = append(views,
		paneView{resViewHeaders, locales.ResponseHeadersLabel(), sum.headers, false},
		paneView{resViewInsights, locales.ProtocolInsights(), "", false},
		paneView{resViewCookies, locales.Cookies2(), sum.cookies, false},
		paneView{resViewTiming, locales.TimingTab(), "", false},
	)
	if sum.stream {
		views = append(views, paneView{resViewMessages, locales.MessagesTab(), "", false})
	}
	if !slices.ContainsFunc(views, func(v paneView) bool { return v.view == *selected }) {
		extras := []paneView{
			{resViewRaw, locales.Raw(), "", false},
			// A problem that names a failed check opens this view even when
			// the send that produced it is no longer on screen.
			{resViewTests, locales.Checks(), "", false},
			{resViewConsole, locales.Console(), "", false},
			{resViewContract, locales.Contract(), "", false},
		}
		if i := slices.IndexFunc(extras, func(v paneView) bool { return v.view == *selected }); i >= 0 {
			views = append(views, extras[i])
		}
	}
	before := *selected
	width := tools.width
	if width <= 0 {
		width = a.paneWidth()
	}
	compactView := width < 360
	// Postman's status row: the status, the time, the size and a small network
	// item, each with its own hover card. A narrow pane drops them from the
	// end, so the status never loses its place and the tabs never run under
	// it. The slot also keeps the row's gap to the ⋯.
	hasStatus := sum.title != ""
	// Captures keep Timing visible beside the duration in the side inspector.
	compactTime := width >= 320 && width < 420 && sum.status != 0 && len(sum.timing.Phases) > 0
	if selected == &a.inspect.tab[1] && width >= 420 && width < 520 && sum.status != 0 {
		compactTime = true
	}
	showTime := hasStatus && (width >= 420 || compactTime) && sum.duration != ""
	showSize := hasStatus && width >= 520 && sum.detail != ""
	showNetwork := hasStatus && width >= 620 && sum.network.HasAny()
	statusSlot := float32(0)
	if hasStatus {
		statusSlot = float32(84 + uikit.SpaceM)
	}
	if showTime && compactTime {
		// Trade the reason phrase for the duration without displacing a tab.
		statusSlot = uikit.ResponseStatusWidth(strconv.Itoa(sum.status)) + paneTextWidth(sum.duration, uikit.Scaled(uikit.TextSmall), 400) + uikit.SpaceM + uikit.SpaceS
	} else if showTime {
		statusSlot += 72
	}
	noteWidth := func(n valueNote) float32 {
		width := float32(0)
		if n.was != "" {
			width += paneTextWidth(n.was, uikit.TextSmall, 400) + uikit.SpaceS
		}
		if n.next != "" {
			width += paneTextWidth("→ "+n.next, uikit.TextSmall, 400) + uikit.SpaceS
		}
		return width
	}
	if hasStatus {
		statusSlot += noteWidth(sum.notes.status)
	}
	if showTime {
		statusSlot += noteWidth(sum.notes.delay)
	}
	if showSize {
		statusSlot += 80
	}
	if showNetwork {
		statusSlot += 72
	}
	// Fit the tools before considering optional Raw. Never evict a regular
	// tab or count to save the second row.
	if tools.bodyWidth > 0 {
		need := paneTabsWidth(paneLabels(views), paneCounts(views), nil, true) + tools.bodyWidth + statusSlot + uikit.HeightRowAction + 2*uikit.SpaceL + uikit.SpaceM
		if hasStatus {
			need += uikit.SpaceM
		}
		if need > width {
			tools.bodyWidth = 0
		}
	}
	inline := tools.bodyWidth > 0
	// Raw is a first-row tab only when every tab still fits whole beside the
	// status and the row's actions; a narrower row keeps it in More, where it
	// has always been. The save action's room is taken at its widest, so a
	// compact Save never turns the decision.
	if width > 0 && !slices.ContainsFunc(views, func(v paneView) bool { return v.view == resViewRaw }) {
		labels, counts := paneLabels(views), paneCounts(views)
		labels, counts = append(labels, locales.Raw()), append(counts, "")
		reserve := statusSlot + paneMenuWidth + tools.bodyWidth
		if tools.draw != nil {
			reserve += uikit.HeightControlSmall + uikit.SpaceM
		}
		if len(tools.saveResponse) > 0 {
			reserve += saveResponseWidth()
		}
		limit := width - 2*uikit.SpaceL - reserve - 2*uikit.SpaceM
		if paneTabsWidth(labels, counts, nil, true) <= limit {
			views = append(views, paneView{resViewRaw, locales.Raw(), "", false})
		}
	}
	// A row showing Raw, whether it fit or was chosen from More, must not
	// offer it in More as well.
	if slices.ContainsFunc(views, func(v paneView) bool { return v.view == resViewRaw }) {
		more = slices.DeleteFunc(more, func(x action) bool {
			return x.id == "response.view" && x.label == locales.Raw()
		})
	}
	extraTrailing := tools.bodyWidth
	saveCompact := false
	var saveOverflow []action
	if len(tools.saveResponse) > 0 {
		// Save Response must not take a tab, the status row or the history
		// action away. A narrow row drops its label to the save icon first,
		// and the very narrowest keep the actions in ⋯.
		labels, counts := paneLabels(views), paneCounts(views)
		history := float32(0)
		if tools.draw != nil {
			history = uikit.HeightControlSmall + uikit.SpaceM
		}
		fits := func(save float32, counts []string) bool {
			need := 2*uikit.SpaceL + paneTabsWidth(labels, counts, nil, true) +
				statusSlot + save + history + paneMenuWidth + 2*uikit.SpaceM
			return width <= 0 || need <= width
		}
		switch {
		case fits(saveResponseWidth(), counts):
			extraTrailing = saveResponseWidth()
		case fits(saveResponseCompactWidth(), counts), sum.checks == "" && fits(saveResponseCompactWidth(), nil):
			extraTrailing, saveCompact = saveResponseCompactWidth(), true
		default:
			saveOverflow = tools.saveResponse
		}
	}
	// What the row keeps at its end: the pane's ⋯ and, in the editor, the
	// history and Save Response beside it, with the actions row's 4-point
	// gaps. MoreMenu is a HeightRowAction square, so the fit used to call
	// the strip two points narrower than the row that holds it.
	trailing := uikit.HeightRowAction + extraTrailing
	if inline && !hasStatus {
		// The status has moved up: there is only one gap after the strip.
		trailing -= uikit.SpaceM
	}
	if tools.draw != nil {
		trailing += uikit.HeightControlSmall + uikit.SpaceXS
	}
	captured := selected == &a.inspect.tab[1]
	insightButton := false
	toolRow := !inline && before == resViewBody && (tools.view != nil || tools.body != nil)
	if width > 0 {
		// A failed check is a result, not a size. Reserve its count before
		// deciding which views need to move into the overflow menu.
		limit := width - 2*uikit.SpaceL - statusSlot - trailing - 2*uikit.SpaceM
		for len(views) > 1 {
			minimum := paneTabsWidth(paneLabels(views), nil, nil, true)
			if sum.checks != "" && slices.ContainsFunc(views, func(v paneView) bool { return v.view == resViewTests }) {
				minimum += uikit.SpaceXS + paneCountWidth(sum.checks)
			}
			if minimum <= limit {
				break
			}
			at := -1
			// With Checks, make room for the Insights tab by moving Cookies
			// first, then Timing. Otherwise Insights has a tools-row shortcut.
			prefer := resViewInsights
			if !captured && sum.checks != "" {
				prefer = resViewCookies
			}
			for i, view := range slices.Backward(views) {
				if view.view == *selected {
					continue
				}
				if at < 0 {
					at = i
				}
				if view.view == prefer {
					at = i
					break
				}
			}
			if at < 0 {
				break
			}
			dropped := views[at]
			views = slices.Delete(views, at, at+1)
			if dropped.view == resViewInsights && sum.status != 0 {
				// Headers already has a direct Insights control beside search.
				if before == resViewHeaders {
					continue
				}
				insightButton = true
				if toolRow {
					continue
				}
				reserve := uikit.HeightRowAction + uikit.SpaceXS
				if hasStatus && !showTime {
					compact := uikit.ResponseStatusWidth(strconv.Itoa(sum.status)) + uikit.SpaceM + noteWidth(sum.notes.status)
					limit += statusSlot - compact
					statusSlot = compact
				}
				extraTrailing += reserve
				trailing += reserve
				limit -= reserve
				continue
			}
			more = append([]action{do("response.view", paneMenuLabel(dropped), func() { *selected = dropped.view; changed() }).
				checked(checkbox(*selected == dropped.view)).in("views")}, more...)
		}
	}
	shown := slices.IndexFunc(views, func(v paneView) bool { return v.view == before })
	labels := paneLabels(views)
	counts := paneCounts(views)
	limit := width - 2*uikit.SpaceL - statusSlot - trailing - 2*uikit.SpaceM
	if width > 0 && paneTabsWidth(labels, counts, nil, true) > limit {
		for i, view := range views {
			if view.view != resViewTests {
				counts[i] = ""
			}
		}
		if paneTabsWidth(labels, counts, nil, true) > limit {
			counts = make([]string, len(views))
		}
	}
	inks := make([]s.Color, len(views))
	for i, view := range views {
		if view.view != resViewTests {
			continue
		}
		switch {
		case sum.checksFailed:
			inks[i] = s.Palette.Danger
		case sum.checksPassed:
			inks[i] = s.Palette.Success
		}
	}
	room := paneRoomFor(width, "", false, labels, counts, nil, paneMenuWidth+statusSlot+extraTrailing)
	// The pill never cuts a word. A full reason that fits the slack the tabs
	// leave grows the slot; without that room the code alone says the same
	// thing, as the hover card still carries the whole sentence.
	statusTitle := sum.title
	if sum.title != "" && sum.status != 0 {
		fullSlot := uikit.ResponseStatusWidth(sum.title) + uikit.SpaceM + noteWidth(sum.notes.status)
		if compactTime && showTime {
			fullSlot += statusSlot - uikit.ResponseStatusWidth(strconv.Itoa(sum.status)) - uikit.SpaceM - noteWidth(sum.notes.status)
		}
		switch {
		case fullSlot <= statusSlot:
		case room.left >= fullSlot-statusSlot:
			limit -= fullSlot - statusSlot
			statusSlot = fullSlot
		default:
			statusTitle = strconv.Itoa(sum.status)
		}
	}
	tab := ui.NewSignal(shown)
	ui.Watch(tab.Get, func(index, previous int) {
		if index == previous || index < 0 || index >= len(views) || views[index].view == *selected {
			return
		}
		*selected = views[index].view
		a.inspect.focus = 0
		changed()
	})
	uikit.PaneHeader(func() {
		if captured && !sum.limited {
			spare := limit - paneTabsWidth(labels, counts, nil, true)
			capturePaneLabel(locales.Response(), lucide.ArrowDownLeft(), spare)
		}
		uikit.TabStrip(func() {
			tabs := make([]uikit.Tab, len(labels))
			for i, label := range labels {
				tabs[i] = uikit.Tab{Label: label, Count: counts[i], Ink: inks[i]}
			}
			uikit.Tabs(tab, locales.ResponsePaneName(), tabs...)
		}).Style(s.Grow(1), s.Height(s.Fill)).Label(locales.ResponsePaneName()).OnClick(act(func() { a.inspect.focus = 0 }))
	}, func() {
		if sum.title != "" {
			// The status keeps one fixed slot at the row's end, as Postman's
			// response bar does: the status, the time, the size and the network
			// are one group, and each says more on hover. The slot includes
			// the air before the pane's ⋯, so the status never touches it.
			status := ui.Row().Style(s.Width(statusSlot), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.PaddingEnd(uikit.SpaceM), s.Gap(uikit.SpaceS)).Label(locales.ResponseResult())
			status.Children(func() {
				a.responseStatus(sum, statusTitle)
				sep := func() {
					ui.Text("·").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
				if showTime {
					if !compactTime {
						sep()
					}
					a.responseTime(sum, selected)
				}
				if showSize {
					sep()
					uikit.ResponseSize(sum.detail, sum.size)
				}
				if showNetwork {
					sep()
					label := cmp.Or(sum.network.Version, locales.Network())
					uikit.ResponseNetwork(label, sum.network)
				}
			})
		}
		if sum.limited {
			uikit.Tip(uikit.Caption(locales.PreviewLimited()).Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true)),
				locales.PreviewLimitedTo8Mib())
		}
		// The row's own actions close the header: 16 from the response group
		// (the pane header's 8 and the group's 8 of trailing air), and 4
		// between the actions themselves.
		ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(uikit.SpaceXS)).Children(func() {
			if insightButton && !toolRow {
				uikit.RowIconButton(locales.ProtocolInsights(), locales.ProtocolInsights(), layersIcon).OnClick(act(func() { *selected = resViewInsights }))
			}
			if inline {
				ui.Row().Style(s.Gap(uikit.SpaceHair), s.Align(s.Center)).Children(func() {
					tools.view(false)
					tools.body()
				})
			}
			if tools.draw != nil {
				tools.draw(&room)
			}
			items := more
			var head []action
			// Whatever the row could not show, the menu reports, so a narrow
			// pane still says how long the response took and how large it was.
			var hidden []string
			if !showTime && sum.duration != "" {
				hidden = append(hidden, sum.duration)
			}
			if !showSize && sum.detail != "" {
				hidden = append(hidden, sum.detail)
			}
			if len(hidden) > 0 {
				head = append(head, note(strings.Join(hidden, " · ")))
			}
			if tools.overflow != nil {
				head = tools.overflow(head)
			}
			items = append(head, items...)
			if len(tools.saveResponse) > 0 && len(saveOverflow) == 0 {
				saveResponseButton(tools.saveResponseBuild, saveCompact)
			}
			items = append(saveOverflow, items...)
			if len(items) > 0 {
				uikit.MoreMenu(locales.ResponsePaneOptions(), func(m *ui.Menu) { actionMenu(m, items) })
			}
		})
	})
	// The body's tools belong to the body view alone.
	if toolRow {
		// The code starts level with the request's beside it.
		bottom := uikit.SpaceM
		if tools.reading {
			bottom = 0
		}
		ui.Row().Style(s.Height(uikit.HeightTabs), s.NoShrink(true), s.Width(s.Fill), s.Margin(0, 0, bottom, 0), s.Padding(0, uikit.SpaceM, 0, uikit.SpaceS), s.Gap(uikit.SpaceS), s.Align(s.Center)).Children(func() {
			if tools.view != nil {
				tools.view(compactView)
			}
			if insightButton {
				open := act(func() { *selected = resViewInsights })
				if captured && !compactView && width >= uikit.Scaled(360) {
					uikit.LinkButton(locales.ProtocolInsights(), layersIcon).OnClick(open)
				} else {
					uikit.RowIconButton(locales.ProtocolInsights(), locales.ProtocolInsights(), layersIcon).OnClick(open)
				}
			}
			ui.Spacer()
			if tools.body != nil {
				tools.body()
			}
		})
	}
}

// responseViews are the response views the row does not start with, as menu
// actions. Checks is not here: a send that ran checks draws it as a tab, and
// one that ran none has no such view.
func (a *app) responseViews(selected *int, raw bool, console bool) []action {
	var items []action
	if raw {
		items = append(items, do("response.view", locales.Raw(), func() { *selected = resViewRaw; changed() }).
			checked(checkbox(*selected == resViewRaw)).in("views"))
	}
	if console {
		items = append(items, do("response.view", locales.Console(), func() { *selected = resViewConsole; changed() }).
			checked(checkbox(*selected == resViewConsole)).in("views"))
	}
	items = append(items, do("response.view", locales.Contract(), func() { *selected = resViewContract; changed() }).
		checked(checkbox(*selected == resViewContract)).in("views"))
	return items
}

// bodyToolsRow are the five actions a response body's own row offers. A
// caller supplies only what its body can do; a nil one leaves its button out.
type bodyToolsRow struct {
	find, filter, copy, save func()
	tree                     bool
}

// responseBodyTools draws the response body's tools at the end of its row:
// wrap, filter, find, copy and save, as borderless 22-point icons. A tool
// whose closure is nil stays in place, disabled, so the row keeps its shape.
func (a *app) responseBodyTools(tools bodyToolsRow) {
	if !tools.tree {
		bodyToolButton(locales.WrapBodyLines(), locales.WrapBodyLines(), lucide.TextWrap(), !a.bodyNoWrap[0], false, func() {
			a.bodyNoWrap[0] = !a.bodyNoWrap[0]
		})
	}
	bodyToolButton(locales.QueryJson(), locales.QueryJson(), lucide.ListFilter(), false, tools.filter == nil, tools.filter)
	if !tools.tree {
		bodyToolButton(locales.FindInText(), locales.FindInText(), searchIcon, false, tools.find == nil, tools.find)
	}
	bodyToolButton(locales.CopyShownBody(), locales.CopyShownBody(), copyIcon, false, tools.copy == nil, tools.copy)
	bodyToolButton(locales.SaveBody(), locales.SaveBody(), saveIcon, false, tools.save == nil, tools.save)
}

// bodyToolButton is one 22-point icon in the response body's tool row. An
// active toggle keeps a quiet wash; the rest show a face only under the
// pointer, as every toolbar button does.
func bodyToolButton[A ui.BoolValue](label, tip string, icon *ui.SVG, active A, disabled bool, run func()) {
	b := uikit.ToolbarButton(label, tip, active).
		Style(s.Width(uikit.HeightControlSmall), s.Height(uikit.HeightControlSmall), s.Padding(0), s.Radius(uikit.RadiusInner), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
	if disabled {
		b.Disabled(true)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
	})
	b.OnClick(func() {
		if disabled || run == nil {
			return
		}
		run()
		changed()
	})
}

// capturedResponseBodyTools are the body tools of a captured response.
func (a *app) capturedResponseBodyTools(f flow, tree bool) {
	body := a.body
	tools := bodyToolsRow{tree: tree, filter: func() { a.openJSONQuery(capturedInspectionBody(f, 0)) }}
	if a.bodyText[0] != nil {
		tools.find = func() { a.bodyText[0].Run(editor.Find) }
	}
	if !f.resBinary && utf8.ValidString(body) && !strings.ContainsRune(body, 0) {
		tools.copy = func() { a.copyPaneBody(0) }
	}
	if f.status != 0 {
		tools.save = func() {
			a.saveResponseBody(capture.Flow{Status: f.status, ResponseBody: f.resBody,
				ResponseBodyFile: f.resFile, ResponseBodySize: f.resSize, ResponseBodyError: f.resError})
		}
	}
	a.responseBodyTools(tools)
}

// responseViewMenu is the editor response's view switcher: the format its body
// is read as, with the menu that changes it and opens Query JSON.
func (a *app) responseViewMenu(d *requestDocument, compact bool) {
	formats, detected := responseFormatsOf(d)
	shown := formats[min(max(d.responseView, 0), len(formats)-1)]
	if d.responseView == 0 {
		shown = cmp.Or(detected, locales.Pretty())
	}
	if d.responseAutoPreview() {
		shown = locales.Preview()
	}
	if d.responseBinary() && !d.responseStructured() && !d.responseAutoPreview() && d.responseFormat() != "Preview" {
		switch d.responseFormat() {
		case "Auto", "Raw", "Pretty":
			if hex := slices.Index(formats, "Hex"); hex >= 0 {
				shown = formats[hex]
			}
		}
	}
	current := shown
	if compact {
		current = ""
	}
	format := uikit.CompactToolbarSelect(current, bodyViewIcon(shown), func(m *ui.Menu) {
		actionMenu(m, a.responseFormatActions(d))
	}).Label(locales.ResponseBodyFormatLabel())
	if compact {
		uikit.Tip(format, shown)
	}
}

// editorResponseBodyTools are the body tools of a request's last response.
func (a *app) editorResponseBodyTools(d *requestDocument) {
	c := ui.Current()
	r := d.response
	if r == nil {
		return
	}
	tools := bodyToolsRow{
		filter: func() {
			a.openJSONQuery(inspectionBody{r.ResponseBody, r.ResponseBodyFile, r.ResponseBodyError, r.ResponseBodySize})
		},
	}
	// The toolbar mounts before the editor. Resolve the reader on click.
	reader := func() *editor.State {
		if d.responseStructured() {
			return d.structured.job.result
		}
		return d.responseEditor
	}
	format := d.responseFormat()
	if d.responseStructured() || !d.responseBinary() && !d.responseAutoPreview() && format != "Hex" && format != "Base64" && format != "Preview" {
		tools.find = func() {
			if state := reader(); state != nil {
				state.Run(editor.Find)
			}
		}
	}
	if !d.responseBinary() && utf8.ValidString(r.ResponseBody) && !strings.ContainsRune(r.ResponseBody, 0) {
		tools.copy = func() {
			text := r.ResponseBody
			if state := reader(); state != nil {
				text = state.Buffer.String()
			}
			c.WriteClipboard(text)
			a.done(locales.CopiedShownBodyReviewCredentials())
		}
	}
	if r.Status != 0 {
		tools.save = func() { a.saveResponseBody(*r) }
	}
	a.responseBodyTools(tools)
}

// saveResponseActions are the response header's save commands: the raw
// decoded body under the name its headers imply, or the response added to the
// request's examples. An unsaved draft keeps Save as example disabled: there
// is no saved request for the example to belong to.
func (a *app) saveResponseActions(d *requestDocument, outcome string) []action {
	r := d.response
	if r == nil {
		return nil
	}
	save := do("response.save", locales.SaveToFileEllipsis(), func() {
		a.saveResponseDownload(*r)
	}).when(r.Status != 0 && !d.composeWaiting, locales.NoResponseReceived())
	example := do("response.example", locales.SaveAsExample(), func() { a.saveExample(d) }).
		when(d.savedKey != "", locales.SaveTheRequestFirst()).
		when(!d.composeWaiting && outcome != "Network error" && d.sentSet, locales.NoResponseReceived())
	return []action{save, example}
}

// saveResponseButton is the response header's Save Response ▾: the two save
// commands behind one menu, before the pane's ⋯.
func saveResponseButton(items func() []action, compact bool) {
	b := uikit.ToolbarButton(locales.SaveResponse(), locales.SaveResponse(), false).
		Style(s.Height(uikit.HeightControlSmall), s.Padding(0, uikit.SpaceXS), s.Gap(uikit.SpaceHair), s.Radius(uikit.RadiusInner), s.NoShrink(true))
	b.Children(func() {
		if compact {
			ui.Icon(saveIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
		} else {
			uikit.Caption(locales.SaveResponse()).Style(s.SingleLine(true))
		}
		ui.Icon(chevronIcon).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
	})
	uikit.PopoverMenuButton(b, func(m *ui.Menu) {
		actionMenu(m, items())
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: s.End}})
}

// bodyPaneActions are what a pane offers about the body it is showing: find,
// decode, query, copy, and — for a response — save. They read the bytes the
// pane shows, so they live in its header.
func (a *app) bodyPaneActions(side int) []action {
	items := []action{
		do("body.find", locales.FindInText(), func() {
			if reader := a.bodyText[side]; reader != nil {
				reader.Run(editor.Find)
			}
		}),
		do("body.decode", locales.DecodeText(), func() {
			body := a.body
			if side == 1 {
				body = a.reqBody
			}
			a.openDecoder(a.bodyText[side], body)
		}),
		do("body.query", locales.QueryJson(), func() {
			if f, ok := a.current(); ok {
				a.openJSONQuery(capturedInspectionBody(f, side))
			}
		}),
		do("body.copy", locales.CopyShownBody(), func() { a.copyPaneBody(side) }),
	}
	if side == 0 {
		f, ok := a.current()
		items = append(items, do("body.save", locales.SaveBody(), func() {
			a.saveResponseBody(capture.Flow{Status: f.status, ResponseBody: f.resBody,
				ResponseBodyFile: f.resFile, ResponseBodySize: f.resSize, ResponseBodyError: f.resError})
		}).when(ok && f.status != 0, locales.NoResponseReceived()))
	}
	return items
}

// bodyFormatShown is what the format menu names for one side's body: the
// resolved mode while the choice is Auto.
func (a *app) bodyFormatShown(side int) (string, bool) {
	f, ok := a.current()
	if !ok {
		return "", false
	}
	modes := a.bodyModes(f, side)
	mode := a.bodyMode[side]
	if mode >= len(modes) {
		mode = 0
	}
	shown := modes[mode]
	if mode == 0 {
		body := a.body
		if side == 1 {
			body = a.reqBody
		}
		if resolved := a.autoBodyMode(f, side, body); resolved < len(modes) {
			shown = modes[resolved]
		}
	}
	return shown, true
}

// bodyFormatMenu shows and chooses the representation of one side's body.
func (a *app) bodyFormatMenu(side int) {
	a.bodyFormatView(side, false)
}

// bodyFormatView is the body's view switcher. Compact keeps only its icon and
// chevron, for a narrow row where the label would push the tabs off.
func (a *app) bodyFormatView(side int, compact bool) {
	shown, ok := a.bodyFormatShown(side)
	if !ok {
		return
	}
	current := shown
	if compact {
		current = ""
	}
	format := uikit.CompactToolbarSelect(current, bodyViewIcon(shown), func(m *ui.Menu) { actionMenu(m, a.bodyFormatActions(side)) }).
		Label(bodyFormatLabel(side))
	if compact {
		uikit.Tip(format, shown)
	}
}

// bodyViewIcon marks a body's representation in its view switcher: the shape
// of the content rather than a generic icon for every choice.
func bodyViewIcon(label string) *ui.SVG {
	switch {
	case strings.Contains(label, "JSON"), label == locales.Pretty(), label == locales.Auto():
		return lucide.Braces()
	case label == locales.Preview(), label == "HTML":
		return lucide.Eye()
	case strings.Contains(label, "Hex"):
		return lucide.Binary()
	case strings.Contains(label, "Base64"):
		return lucide.FileDigit()
	case strings.Contains(label, "Markdown"):
		return lucide.FileText()
	case strings.Contains(label, "JavaScript"), label == "CSS", strings.Contains(label, "GraphQL"):
		return lucide.FileCode()
	default:
		return lucide.Code()
	}
}

// bodyFormatActions are the representations one side's body can take, with the
// chosen one checked, for a menu the pane's row already has: a narrow pane
// moves the format menu there rather than lose a tab to it.
func (a *app) bodyFormatActions(side int) []action {
	f, ok := a.current()
	if !ok {
		return nil
	}
	modes := a.bodyModes(f, side)
	mode := a.bodyMode[side]
	if mode >= len(modes) {
		mode = 0
	}
	items := make([]action, 0, len(modes))
	for i, name := range modes {
		items = append(items, do("body.format", name, func() {
			a.bodyMode[side] = i
			a.bodyQuery[side] = ""
			if name != "Auto" {
				if a.bodyFormatByType == nil {
					a.bodyFormatByType = map[string]string{}
				}
				a.bodyFormatByType[f.contentType(side == 0)] = name
			}
		}).checked(checkbox(i == mode)))
	}
	return items
}

// copyPaneBody puts readable text on the clipboard: the decoded form when
// the pane decoded one, otherwise the captured text. Binary bytes are never
// written to a text clipboard.
func (a *app) copyPaneBody(side int) {
	c := ui.Current()
	body := a.body
	if side == 1 {
		body = a.reqBody
	}
	if text, ok := a.displayedBodyText(side, body); ok {
		c.WriteClipboard(text)
		a.done(locales.CopiedShownBodyReviewCredentials())
		return
	}
	if f, ok := a.current(); ok && f.bodyBinary(side, body) || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		a.warn(locales.BinaryBytesCannotBeCopied())
		return
	}
	c.WriteClipboard(body)
	a.done(locales.CopiedShownBodyReviewCredentials())
}

func bodyFormatLabel(side int) string {
	if side == 1 {
		return locales.RequestBodyFormatLabel()
	}
	return locales.ResponseBodyFormatLabel()
}

// inspectorPaneBar names an exchange-wide view and gives the way back.
func (a *app) inspectorPaneBar(title, note string) {
	ui.Row().Style(s.Height(uikit.HeightTabs), s.NoShrink(true), s.Padding(0, uikit.PanelPadding, 0, pageControlInset), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
		uikit.IconButton(locales.BackToRequestAndResponse(), locales.RequestAndResponse(), backIcon).OnClick(act(func() {
			a.inspect.pane = inspectorSplit
		}))
		uikit.BodyStrong(title).Style(s.TextColor(s.Palette.Text))
		uikit.Tip(uikit.Meta(note).Style(s.SingleLine(true)), note)
		ui.Spacer()
	})
}

// headersSide lists one side's start line and headers.
func (a *app) headersSide(f flow, side int, links func(string, string, int, *ui.Menu), reading bool) {
	revealed := ui.NewSignal(a.inspect.reveal[side])
	ui.Watch(revealed.Get, func(value, before bool) {
		if value == before {
			return
		}
		a.inspect.reveal[side] = value
		changed()
	})
	headers, raw, trailers := f.reqHeader, f.reqHeaders, f.reqTrailer
	line := strings.TrimSpace(f.conn.proto + " " + f.method + " " + f.path)
	note := ""
	if side == 0 {
		headers, raw, trailers = f.respHeader, f.resHeaders, f.resTrailer
		line = locales.NoResponse()
		if f.status != 0 {
			line = strconv.Itoa(f.status) + " " + http.StatusText(f.status)
			if f.resProto != "" {
				line = f.resProto + " " + line
			}
		}
		note = statusDoc(f.status)
	}
	// Revealing is the pane's own state: the label and the reader's values
	// follow the eye, so the body is made again when it flips.
	ui.DynamicOn(derive(func() bool { return a.inspect.reveal[side] }).Get, func(shown bool) {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			row := ui.Row().Style(s.Padding(uikit.SpaceM, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center))
			if reading {
				row.Style(s.Height(uikit.HeightControl), s.Padding(0, uikit.SpaceL), s.NoShrink(true))
			}
			row.Children(func() {
				// The response pane names its status already; the request's start
				// line is the one thing the row adds.
				if side == 1 {
					ui.Row().Style(s.Gap(uikit.SpaceXS), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
						label := uikit.Mono(line).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1)).Selectable()
						uikit.Tip(label, strings.TrimSpace(line+"\n"+note))
						a.unicodeMarker("request-line", f.path, false)
					})
				}
				if len(headers) > 0 {
					if !reading {
						count := locales.RequestHeadersCount(headerLineCount(headers))
						if side == 0 {
							count = locales.ResponseHeadersCount(headerLineCount(headers))
						}
						uikit.Meta(count).Style(s.FontFeatures("tnum"))
					}
				}
				if side == 0 {
					ui.Spacer()
					uikit.LinkButton(locales.ProtocolInsights(), layersIcon).OnClick(act(func() { a.inspect.tab[1] = resViewInsights }))
				}
				if hasSensitiveHeader(headers) {
					label, name, icon := locales.Reveal(), locales.RevealCredentials(), eyeIcon
					if shown {
						label, name, icon = locales.Hide(), locales.HideCredentials(), hideIcon
					}
					uikit.Tip(uikit.CompactButton(label, icon).Label(name), locales.CredentialsAreMaskedSoA()).OnClick(act(func() {
						revealed.Set(!revealed.Peek())
					}))
				}
			})
			ui.ScrollView().TrackScroll(a.headerScroll[side]).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				if len(headers) == 0 {
					if raw == "" {
						uikit.Hint(locales.NoHeadersRecorded()).Style(s.Padding(uikit.SpaceL))
					} else {
						ui.Row().Style(s.Gap(uikit.SpaceXS), s.Padding(uikit.SpaceL), s.Align(s.Start)).Children(func() {
							uikit.DataBody(raw).Style(s.TextColor(s.Palette.Text), s.Shrink(1)).Selectable()
							a.unicodeMarker(fmt.Sprintf("raw-block-%d", side), raw, false)
						})
					}
				}
				context := f.headerContext(side == 1)
				context.capture = &f
				a.headerTable(headers, context, shown, fmt.Sprintf("capture-%d", side), []string{sourceResponseHeader, sourceRequestHeader}[side], links)
				if len(trailers) > 0 {
					uikit.Label(locales.Trailers()).Style(s.Padding(uikit.SpaceM, uikit.SpaceL, uikit.SpaceXS), s.Width(s.Fill))
					for _, key := range slices.Sorted(maps.Keys(trailers)) {
						value := strings.Join(trailers[key], "\n")
						uikit.KVRow(func() {
							ui.Row().Style(s.Width(124), s.Gap(uikit.SpaceXS), s.Align(s.Start)).Children(func() {
								uikit.Hint(key).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.Shrink(1))
								a.unicodeMarker(fmt.Sprintf("trailer-%d-key-%s", side, key), key, false)
							})
							ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(uikit.SpaceXS), s.Align(s.Start)).Children(func() {
								uikit.DataBody(value).Style(s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0)).Selectable()
								a.unicodeMarker(fmt.Sprintf("trailer-%d-value-%s", side, key), value, false)
							})
						})
					}
				}
			})
		})
	})
}

// Match individual lines, never using a masked value to decide which rows appear.
func matchingHeaders(headers http.Header, query string, reveal bool) http.Header {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return headers
	}
	filtered := make(http.Header)
	for name, values := range headers {
		if strings.Contains(strings.ToLower(name), q) {
			filtered[name] = values
		} else if reveal || !sensitiveHeader(name) {
			for _, value := range values {
				if strings.Contains(strings.ToLower(value), q) {
					filtered[name] = append(filtered[name], value)
				}
			}
		}
	}
	return filtered
}

type capturedHeader struct {
	key, raw, value string
	index           int
	masked          bool
}

// unmasked is the value a rule may copy: none while the table hides it.
func (h capturedHeader) unmasked() string {
	if h.masked {
		return ""
	}
	return h.raw
}

// headerTable is the two-column grid Postman shows for headers: one row per
// value, a muted Key and Value head, one-line cells that end in an ellipsis,
// and the whole value on hover and on the clipboard. reveal unmasks the
// credential headers. A source enables the filter menu; only captured
// values open a rewrite draft. The caller owns the scroll around it.
func (a *app) headerTable(headers http.Header, context headerContext, reveal bool, prefix, source string, links func(string, string, int, *ui.Menu)) {
	rows := make([]capturedHeader, 0, len(headers))
	menu := func(el ui.Element, r capturedHeader) {
		if source == "" {
			return
		}
		uikit.ContextMenu(el, func(m *ui.Menu) {
			if context.capture != nil {
				a.valueEditItems(m, *context.capture, context.rewritePath(r.key), r.unmasked(), el.Bounds)
				m.Separator()
			}
			a.headerFilterMenu(m, customColumn{Source: source, Name: r.key}, r.raw, headers[r.key])
			if links != nil {
				links(r.key, r.raw, r.index, m)
			}
		})
	}
	for _, key := range slices.Sorted(maps.Keys(headers)) {
		masked := sensitiveHeader(key) && !reveal
		// One row per value, as Postman shows repeated Set-Cookie lines: a
		// row stays one line high, and every value keeps its own rule and
		// its own tip.
		var repeats map[string]int
		if links != nil && len(headers[key]) > 1 {
			repeats = make(map[string]int)
		}
		for _, rawValue := range headers[key] {
			value := rawValue
			if masked {
				value = locales.MaskedValue()
			}
			rows = append(rows, capturedHeader{key: key, raw: rawValue, value: value, masked: masked, index: repeats[rawValue]})
			if repeats != nil {
				repeats[rawValue]++
			}
		}
	}
	if len(rows) == 0 {
		return
	}
	var notes map[string]valueNote
	noted := func() string { return "" }
	if context.capture != nil {
		noted = derive(func() string {
			notes = a.valueNotes(*context.capture, context.request, headerReader(headers), func(path, value string) string {
				if _, name, _ := strings.Cut(path, ".header."); sensitiveHeader(name) && !reveal {
					return locales.MaskedValue()
				}
				return clamp(value, 60)
			})
			return fmt.Sprint(notes)
		}).Get
	}
	uikit.KeyValueTable(uikit.KeyValueTableOptions{
		Key:      prefix + "-headers",
		Rows:     func() int { return len(rows) },
		NoScroll: true,
		HeaderEnd: func() {
			info := ui.Icon(lucide.Info()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
			if links != nil {
				info.Style(s.MarginEnd((uikit.HeightRowAction - uikit.IconInline) / 2))
			}
			uikit.Tip(info, locales.FieldHint())
		},
		Columns: []uikit.KeyValueColumn{
			{
				Title: locales.Key(), Grow: 1,
				Cell: func(row int, _, _ ui.Element) {
					r := rows[row]
					ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceXS), s.Align(s.Start)).Children(func() {
						key := uikit.Body(r.key).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1)).Selectable()
						key = context.tip(key, r.key, r.value)
						menu(key, r)
						a.unicodeMarker(fmt.Sprintf("%s-key-%s-%d", prefix, r.key, row+1), r.key, false)
					})
				},
			},
			{
				Title: locales.Value(), Grow: 2,
				Cell: func(row int, _, _ ui.Element) {
					r := rows[row]
					ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(uikit.SpaceM), s.Align(s.Start)).Children(func() {
						ui.DynamicOn(noted, func(string) {
							note := notes[context.rewritePath(r.key)]
							note.before(uikit.Body[string])
							value := uikit.Body(r.value).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1)).Selectable()
							if !r.masked {
								value = uikit.Tip(value, r.raw)
							}
							menu(value, r)
							if note == (valueNote{}) {
								value.Style(s.Grow(1))
								return
							}
							if note.changed() {
								value.Style(s.Background(changedFill()))
							}
							note.after(uikit.Body[string])
							ui.Spacer()
						})
						a.unicodeMarker(fmt.Sprintf("%s-value-%s-%d", prefix, r.key, row+1), r.raw, r.masked)
						if links != nil {
							links(r.key, r.raw, r.index, nil)
						}
					})
				},
			},
		},
	}).Style(s.Padding(0, uikit.SpaceL))
}

// paramsSide shows the query the request carried, which the URL keeps
// verbatim, so nobody has to read percent escapes by eye.
func (a *app) paramsSide(f flow) {
	parsed, err := url.Parse(cmp.Or(f.url, f.scheme+"://"+f.host+f.path))
	if err != nil || len(parsed.Query()) == 0 {
		uikit.Hint(locales.NoQueryParametersInThis()).Style(s.Padding(uikit.SpaceXL))
		return
	}
	query := parsed.Query()
	var notes map[string]valueNote
	noted := derive(func() string {
		notes = a.valueNotes(f, true, func(path string) (string, bool) {
			name, ok := strings.CutPrefix(path, "request.query.")
			return query.Get(name), ok && query.Has(name)
		}, func(_, value string) string { return clamp(value, 60) })
		return fmt.Sprint(notes)
	}).Get
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		for _, key := range slices.Sorted(maps.Keys(query)) {
			for i, value := range query[key] {
				path := queryRulePath(key)
				if len(query[key]) > 1 {
					path = "" // a rule would leave one of the values
				}
				menu := func(el ui.Element) {
					uikit.ContextMenu(el, func(m *ui.Menu) {
						a.valueEditItems(m, f, path, value, el.Bounds)
						m.Separator()
						m.EditItems()
					})
				}
				uikit.KVRow(func() {
					ui.Row().Style(s.Width(uikit.WidthPicker), s.Gap(uikit.SpaceXS), s.Align(s.Start)).Children(func() {
						menu(uikit.Hint(key).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.Shrink(1)).Selectable())
						a.unicodeMarker(fmt.Sprintf("query-%s-key-%d", key, i), key, false)
					})
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(uikit.SpaceM), s.Align(s.Start)).Children(func() {
						ui.DynamicOn(noted, func(string) {
							note := notes[path]
							note.before(uikit.DataBody[string])
							text := uikit.DataBody(value).Style(s.TextColor(s.Palette.Text), s.MinWidth(0), s.Shrink(1)).Selectable()
							menu(text)
							if note == (valueNote{}) {
								text.Style(s.Grow(1))
								return
							}
							if note.changed() {
								text.Style(s.Background(changedFill()))
							}
							note.after(uikit.DataBody[string])
							ui.Spacer()
						})
						a.unicodeMarker(fmt.Sprintf("query-%s-value-%d", key, i), value, false)
					})
				})
				ui.Divider().Style(s.Background(uikit.EdgeQuiet))
			}
		}
	})
}

// rawSide shows the message as it went over the wire, without the tabs'
// interpretation.
func (a *app) rawSide(f flow, side int) {
	c := ui.Current()
	if a.rawEditor[side] == nil {
		buf := editor.NewBuffer(a.rawText[side])
		a.rawEditor[side] = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.RawMessage()}
	}
	ui.Row().Style(s.Padding(uikit.SpaceM, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
		uikit.Meta(locales.AsSentAndReceivedCapture()).Style(s.Grow(1))
		uikit.IconButton(locales.CopyRaw(), locales.CopyRaw(), copyIcon).Disabled(a.rawText[side] == "").OnClick(act(func() {
			c.WriteClipboard(a.rawText[side])
			a.done(locales.CopiedRawMessageReviewCredentials())
		}))
	})
	a.rawEditor[side].Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	a.rawEditor[side].Theme = uikit.EditorThemeFor(a.rawEditor[side].Focused())
	uikit.CodeView(a.rawEditor[side]).Style(s.Grow(1))
}

// diffPane compares the previous response for the same method and URL with
// the one captured now.
func (a *app) diffPane(f flow) {
	if !a.diffBaseline {
		uikit.Hint(locales.NoPreviousResponseForThis()).Style(s.Padding(uikit.SpaceXL))
		return
	}
	ui.Row().Style(s.Padding(uikit.SpaceM, uikit.SpaceL)).Children(func() {
		uikit.Meta(locales.PreviousResponseLeft()).Style(s.Grow(1))
		uikit.Meta(locales.CurrentResponseRight()).Style(s.Grow(1))
	})
	if a.diff != nil {
		// The reader's divider position is kept for the next comparison.
		a.diff.OnView = func() { a.diffSplit = a.diff.SplitPercent }
		uikit.DiffView(a.diff).Style(s.Grow(1), s.Width(s.Fill))
	}
}

// sensitiveHeader marks the headers whose values are credentials. They are
// masked until the reader reveals them, so a shared screen does not leak a
// session or a token by default.
func sensitiveHeader(name string) bool {
	n := strings.ToLower(name)
	switch n {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key":
		return true
	}
	return strings.Contains(n, "token") || strings.Contains(n, "secret") ||
		strings.Contains(n, "password") || strings.Contains(n, "api-key")
}

func hasSensitiveHeader(headers http.Header) bool {
	for name := range headers {
		if sensitiveHeader(name) {
			return true
		}
	}
	return false
}

// rawMessage writes one side of the exchange as it went over the wire.
func rawMessage(f flow, side int) string {
	var b strings.Builder
	if side == 1 {
		fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\n", cmp.Or(f.method, "GET"), cmp.Or(f.path, "/"), f.host)
		b.WriteString(request.HeaderBlock(f.reqHeader))
		b.WriteString("\r\n\r\n")
		b.WriteString(f.body(false))
		return b.String()
	}
	proto := cmp.Or(f.resProto, "HTTP/1.1")
	status := "no response"
	if f.status != 0 {
		status = strconv.Itoa(f.status) + " " + http.StatusText(f.status)
	}
	fmt.Fprintf(&b, "%s %s\r\n", proto, status)
	b.WriteString(request.HeaderBlock(f.respHeader))
	b.WriteString("\r\n\r\n")
	b.WriteString(f.body(true))
	return b.String()
}

func (a *app) inspectorActions(f flow) []action {
	pane := func(id, label string, p int) action {
		return do(id, label, func() { a.inspect.pane = p }).checked(checkbox(a.inspect.pane == p))
	}
	actions := []action{
		pane("inspector.split", locales.ShowRequestAndResponse(), inspectorSplit),
		pane("inspector.diff", locales.ShowResponseDiff(), inspectorDiff).when(a.diffBaseline, locales.ChooseABaselineResponseFirst()),
		pane("inspector.connection", locales.Connection(), inspectorConnection),
	}
	if f.kind == "ws" || f.kind == "sse" {
		actions = append(actions, pane("inspector.messages", locales.MessagesTab(), inspectorMessages))
	}
	for _, x := range a.pickActions("view.focus-inspector", "view.layout-right", "view.layout-bottom") {
		actions = append(actions, x.in("view"))
	}
	global := a.actions()
	actions = append(actions,
		pick(global, "inspector.detach").in("view"),
		pick(global, "inspector.dock").in("view"),
	)
	// The exchange's own commands are the row's menu, so the inspector's
	// actions and the table's right-click cannot drift apart.
	actions = append(actions,
		do("flow.connection-details", locales.ConnectionDetails(), func() { a.connOpen = !a.connOpen }).in("open"),
		do("flow.history", locales.History(), func() { a.openDebugHistory(newDebugSource(f)) }).in("open"),
		do("flow.discard-edits", locales.DiscardEdits(), func() {
			if d := a.flowDrafts[f.id]; d != nil {
				a.closeDocument(d)
			}
			a.removeFlowDraft(f.id)
			a.liveFor = 0 // The capture opens unchanged again.
		}).when(a.flowDrafts[f.id] != nil, locales.RequestHasNoEdits()).in("edit"),
	)
	return append(actions, a.flowActions(f)...)
}
