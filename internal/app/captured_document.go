package app

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A captured HTTP request opens as a request document in place: its method,
// URL and parts can be edited and sent from the inspector. Until something
// changes, the document is the capture as it was (live) and nothing holds
// it; the first edit or send makes it the capture's draft (flowDrafts),
// which stays with the row while the capture does.

// liveDocument is the document the inspector edits for f: its draft, or the
// unchanged capture. It is nil, with the reason, for a capture the editor
// cannot represent; and nil, without one, when showing the original readers.
func (a *app) liveDocument(f flow) (*requestDocument, string) {
	if d := a.flowDrafts[f.id]; d != nil {
		if a.inlineFlow == f.id {
			return d, ""
		}
		return nil, "" // Returning to Live reads both sides from the recorded exchange.
	}
	if a.liveFor == f.id && (a.live != nil || a.liveProblem != "") {
		return a.live, a.liveProblem
	}
	// A document that was edited since the last frame becomes its own draft
	// before this one is reused, so an edit is never overwritten.
	a.keepLiveDraft()
	if f.kind != "" {
		a.live, a.liveFor, a.liveProblem = nil, f.id, ""
		return nil, ""
	}
	// A body spilled to disk is read only when asked for, never as the
	// choice moves over its row.
	if f.reqFile != "" && !a.liveLoad {
		a.live, a.liveFor, a.liveProblem = nil, f.id, "spilled"
		return nil, a.liveProblem
	}
	a.liveLoad = false
	r, err := f.requestDraft()
	if err != nil {
		a.live, a.liveFor, a.liveProblem = nil, f.id, locales.NotEditableWith(err.Error())
		return nil, a.liveProblem
	}
	// One document serves every unchanged capture: a fresh document per
	// selected flow left a MyGo handle binding and a keyed editor state
	// behind on every auto-selection, so a live capture's heap grew with
	// traffic and no rows.
	d := a.live
	if d == nil {
		d = a.newDocument(r, "")
	} else {
		d.load(a, r, "")
	}
	d.setDebugSource(newDebugSource(f))
	d.baseline = d.value()
	// An unchanged capture is the document: its tabs open on the part a
	// request of this shape is usually edited in, and the capture itself is
	// only somewhere else to look once the draft differs from it.
	d.composeTab = composeTabFor(r)
	a.live, a.liveFor, a.liveProblem = d, f.id, ""
	return d, ""
}

// draftFor is the document the inspector shows for f, when it already has
// one: unlike liveDocument it makes none, so a tick can ask without loading a
// capture it is not showing.
func (a *app) draftFor(f flow) *requestDocument {
	if a.inlineFlow == f.id {
		return a.flowDrafts[f.id]
	}
	if a.liveFor == f.id {
		return a.live
	}
	return nil
}

// keepLiveDraft makes the unchanged capture's document its draft once it is
// edited or sent: copy on write. The draft also gets a tab, in the background,
// so the strip is the one place that says what is open.
func (a *app) keepLiveDraft() {
	d := a.live
	if d == nil || !d.dirty() && !d.sentSet && !d.composeWaiting && d.response == nil {
		return
	}
	if a.flowDrafts == nil {
		a.flowDrafts = map[int]*requestDocument{}
	}
	a.flowDrafts[a.liveFor] = d
	a.inlineFlow = a.liveFor
	a.live = nil
	if !slices.Contains(a.documents, d) {
		a.documents = append(a.documents, d)
	}
	g := a.tabsGroup()
	id := requestTabID(d)
	a.tabDocuments[id] = d
	if g.indexOf(id) < 0 {
		g.add(requestTabDescriptor(d))
	}
}

// edited reports whether the capture f has a draft that differs from it or
// was sent.
func (a *app) edited(id int) bool {
	d := a.flowDrafts[id]
	return d != nil && (d.dirty() || d.sentSet)
}

// syncDocument points the app's document at what the content area shows: the
// inspected capture's document in LIVE, the active request tab's document in
// a request tab, none elsewhere. The tab model already chose the tab; this
// only keeps the inspector's document and the flow-draft registry in step.
func (a *app) syncDocument() {
	a.keepLiveDraft()
	// The tally already indexes the live capture by flow ID. Asking it is O(1)
	// per open draft and captured document; walking every flow for each was
	// O(drafts × rows) every frame, which a screen reader's enumeration at
	// 100,000 rows turned into a frozen main thread.
	if a.tallyStale() {
		a.recount()
	}
	for id := range a.flowDrafts {
		if _, live := a.tally.known[id]; !live {
			delete(a.flowDrafts, id) // The capture is gone, and its draft with it.
		}
	}
	if a.inlineFlow != 0 {
		if f, ok := a.current(); !ok || f.id != a.inlineFlow || a.page != pageLive || a.chosen.Len() > 1 {
			a.inlineFlow = 0
		}
	}
	switch a.page {
	case pageLive:
		a.requestDocument = nil
		if f, ok := a.current(); ok && a.chosen.Len() <= 1 {
			a.requestDocument, _ = a.liveDocument(f)
		}
	case pageRequest:
		// syncTabs set this from the active tab. A page restored without one
		// falls back to the last open document, as it did before tabs.
		if a.requestDocument == nil && len(a.documents) > 0 {
			a.requestDocument = a.documents[len(a.documents)-1]
		}
	default:
		a.requestDocument = nil
	}
}

// Explicit edits go straight to the draft tab without changing Live's selection.
func (a *app) editCapture(f flow) *requestDocument {
	if !slices.ContainsFunc(a.flows, func(g flow) bool { return g.id == f.id }) {
		a.warn(locales.CaptureIsNoLongerIn())
		return nil
	}
	d := a.flowDrafts[f.id]
	if d == nil {
		if a.liveFor == f.id && a.liveProblem == "spilled" {
			a.liveFor = 0
		}
		a.liveLoad = true
		var problem string
		d, problem = a.liveDocument(f)
		a.liveLoad = false
		if d == nil {
			a.warn(cmp.Or(problem, locales.ThisCaptureIsReadOnly()))
			return nil
		}
		if a.flowDrafts == nil {
			a.flowDrafts = map[int]*requestDocument{}
		}
		a.flowDrafts[f.id] = d
		a.live = nil
	}
	d.comparing = false
	a.openRequestTab(d, tabOpen{})
	// The previous URL field may still be mounted in Live until the next frame.
	d.urlFocus = true
	return d
}

// capturedHeader names where the document came from and what the capture
// produced, with the actions that read or copy it.
func (a *app) capturedHeader(t *ui.Theme, f flow, d *requestDocument) {
	compact := a.inspectorWidth() < 600
	source := locales.CapturedNumber(f.id)
	if !f.at.IsZero() {
		source += " · " + f.at.Local().Format("15:04:05")
	}
	if f.process != "" {
		source += " · " + f.process
	}
	// The pane's header row is as tall as the list's toolbar beside it, so
	// both columns start their content at the same y under the tab bar. A
	// saved request that matches is a link of its own on the row below: the
	// source keeps its whole title whatever the saved request is called.
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		titleHeight := float32(uikit.HeightTabs)
		if !a.workbench.sideBySide {
			// Below the list, there is no table toolbar beside this row to
			// line up with, and the request table below needs the room. A
			// narrow inspector beside the list stacks its own request and
			// response, but the toolbar is still beside it.
			titleHeight = uikit.HeightControlSmall
		}
		// The row fills the pane: the icons after the spacer end at the
		// pane's own 12-point padding, on the response pane's ⋯. Within the
		// group they keep 4 apart, and the group starts 8 after the source.
		ui.Row().Style(s.Height(titleHeight), s.Width(s.Fill), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Ref(&a.capturedRowHandlesFor(d).headRow).Children(func() {
			// The capture's own line is the title. Its card carries the
			// whole exchange: the table's columns cut a long URL, and this
			// one does not.
			title := f.method + " " + cmp.Or(f.url, f.scheme+"://"+f.host+f.path)
			card := captureCard(f)
			if card.Meta != "" {
				card.Meta = source + " · " + card.Meta
			} else {
				card.Meta = source
			}
			uikit.CardTip(uikit.Meta(source).Label(title).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0)), card)
			if d == nil {
				// Streams and tunnels read as they were; the path names them.
				uikit.Tip(uikit.Mono(f.method+" "+cmp.Or(f.path, "/")).Style(s.SingleLine(true), s.MinWidth(48)), f.url)
			}
			if d != nil && a.edited(f.id) {
				// The source names give way first; the mark and the status stay.
				uikit.Caption(locales.Edited()).Style(s.TextColor(t.Accent), s.SingleLine(true), s.NoShrink(true))
			}
			if f.dns != "" {
				// Which Host profile sent it elsewhere, as the Remote IP says.
				uikit.Tip(uikit.Caption(mappedToLabel(f)).Style(s.TextColor(uikit.Colors(t).Primary),
					s.SingleLine(true), s.MinWidth(0)), mappedBy(f))
			}
			ui.Spacer()
			ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(uikit.SpaceXS)), s.MarginStart(t.Space(uikit.SpaceXS))).Children(func() {
				// In the split, the result belongs beside its response or the
				// original capture link, never above the draft URL on its own.
				if a.inspect.pane != inspectorSplit {
					a.exchangeResult(t, f, compact)
				}
				if f.conn.error != "" {
					uikit.Tip(uikit.SecondaryButton(locales.Explain()), locales.DiagnoseThisConnection()).
						OnClick(act(func() { a.openDiagnostics(&f, diagnoseMac) }))
				}
				if len(f.reqHeader)+len(f.respHeader)+len(f.reqTrailer)+len(f.resTrailer) > 0 {
					a.capturedHeaderSearch(t, f)
				}
				copyLabel := locales.CopyAs()
				if a.flowDrafts[f.id] != nil {
					copyLabel = locales.CopyOriginalAs()
				}
				copy := uikit.ToolbarButton(copyLabel, locales.CopyTheOriginalCapturedRequest(), false)
				uikit.PopoverMenuButton(copy, func(m *ui.Menu) {
					actionMenu(m, copyAsMenu(append(a.requestCopyActions(f, nil), a.captureCopyActions([]flow{f})...)).items)
				})
				copy.Children(func() {
					ui.Icon(copyIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
					ui.Show(seeing(func() bool { return a.inspectorWidth() >= 600 }), func() {
						uikit.Body(copyLabel)
					})
				})
				copy.Style(s.NoShrink(true))
				info := uikit.IconButton(locales.ConnectionDetails(), locales.ConnectionAddressesDnsAndTls(), infoIcon)
				connOpen := bound(&a.connOpen)
				info.OnClick(act(func() { a.connOpen = !a.connOpen }))
				ui.Popover(info, connOpen, func(panel ui.Element) { a.connPanel(t, f) })
				if !a.inspectorDetached {
					uikit.IconButton(locales.DetachInspector(), locales.DetachInspectorHint(), detachIcon).
						OnClick(act(a.openInspectorWindow))
				}
				a.inspectorMenu(t, f)
			})
		})
		a.capturedRequestLink(t, f, d)
		if draft := a.flowDrafts[f.id]; draft != nil {
			ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
				if d != nil {
					uikit.SecondaryButton(locales.OriginalCapture()).OnClick(act(func() { a.inlineFlow = 0 }))
					uikit.Tip(uikit.Mono(f.method+" "+cmp.Or(f.path, "/")).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1)), f.url)
					if a.inspect.pane == inspectorSplit && (f.status != 0 || f.conn.error != "") {
						a.exchangeResult(t, f, true)
					}
					ui.Spacer()
					ui.Show(seeing(func() bool { return !d.sentSet && !d.composeWaiting && d.response == nil }), func() {
						uikit.Meta(locales.NotSentYet()).Style(s.SingleLine(true))
					})
					return
				}
				uikit.Caption(locales.OriginalCapture()).Style(s.TextColor(t.Accent), s.SingleLine(true))
				ui.Spacer()
				uikit.SecondaryButton(locales.ViewCaptureDraft()).OnClick(act(func() { a.editCapture(f) }))
				ui.DynamicOn(seeing(func() string {
					if draft.response == nil || draft.composeWaiting {
						return ""
					}
					return locales.LastSent() + " " + strconv.Itoa(draft.response.Status)
				}).Get, func(label string) {
					if label == "" {
						return
					}
					uikit.SecondaryButton(label).OnClick(act(func() {
						draft.comparing, draft.responseTab = false, resViewBody
						a.openRequestTab(draft, tabOpen{})
					}))
					uikit.SecondaryButton(locales.Compare()).OnClick(act(func() {
						draft.comparing = true
						a.openRequestTab(draft, tabOpen{})
					}))
				})
			})
		}
	})
}

func (a *app) capturedHeaderSearch(t *ui.Theme, f flow) {
	open := ui.NewSignal(false)
	label := locales.SearchCapturedHeaders()
	button := uikit.IconButton(label, label, searchIcon).OnClick(func() { open.Set(!open.Peek()) })
	ui.Popover(button, open, func(panel ui.Element) {
		query := ui.NewSignal("")
		uikit.PopoverPanel(panel).Style(s.Width(min(2*uikit.WidthWide, a.windowWidth-2*t.Space(uikit.SpaceL))), s.Gap(t.Space(uikit.SpaceM)))
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			field, input := uikit.SearchFieldInput(query, label, label, false)
			field.Style(s.Grow(1), s.MinWidth(0))
			input.Focus()
			ui.Show(func() bool { return query.Get() != "" }, func() {
				uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).OnClick(func() {
					query.Set("")
					input.Focus()
				})
			})
		})
		ui.DynamicOn(query.Get, func(q string) {
			groups := []struct {
				title string
				rows  http.Header
			}{
				{locales.RequestHeaders(), f.reqHeader},
				{locales.RequestHeaders() + " · " + locales.Trailers(), f.reqTrailer},
				{locales.ResponseHeaders(), f.respHeader},
				{locales.ResponseHeaders() + " · " + locales.Trailers(), f.resTrailer},
			}
			ui.ScrollView().Style(s.MaxHeight(13*uikit.HeightGridRow), s.Width(s.Fill), s.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Children(func() {
				found := false
				for i, group := range groups {
					rows := matchingHeaders(group.rows, q, false)
					if len(rows) == 0 {
						continue
					}
					found = true
					uikit.BodyStrong(group.title + " · " + strconv.Itoa(headerLineCount(rows))).Style(s.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)))
					a.headerTable(rows, false, "header-search-"+strconv.Itoa(i), nil)
				}
				if !found {
					uikit.Hint(locales.NoMatches()).Style(s.Padding(t.Space(uikit.SpaceL)))
				}
			})
		})
	})
}

// capturedDocument is a captured HTTP request as an editable document: the
// request bar, the request's parts with the capture's own reader beside
// them, and the captured response until the document is sent.
func (a *app) capturedDocument(t *ui.Theme, f flow, d *requestDocument) {
	// The URL line is the mock's 40-point row: the saved request above it
	// already takes a row, and the request table below needs the room. The
	// row starts 8 under the Saved link, or 4 under the header when there is
	// no match, so the saved name never crowds the URL.
	ui.Box().Style(s.Height(see(func() float32 {
		if a.matchUI.shown {
			return t.Space(uikit.SpaceM)
		}
		return t.Space(uikit.SpaceXS)
	})), s.NoShrink(true))
	a.requestBar(t, d, func() {
		// A narrow inspector keeps its width for the URL.
		ui.DynamicOn(seeing(func() bool { return a.inspectorWidth() < 600 }).Get, func(narrow bool) {
			var save ui.Element
			if narrow {
				save = uikit.IconButton(locales.SaveToCollection(), locales.SaveThisRequestToA(), saveIcon)
			} else {
				save = uikit.SecondaryButton(locales.SaveToCollection())
				uikit.Tip(save, locales.SaveThisRequestToA())
			}
			save.Style(s.NoShrink(true))
			save.OnClick(act(func() {
				a.renameOpen, a.saveAfterRename = true, true
			}))
		})
	}, true).Ref(&a.capturedRowHandlesFor(d).urlRow)
	// A comparison takes the whole document, as in a request tab; the rest
	// is the capture's own reader beside the request's.
	ui.Show(seeing(func() bool { return d.comparing }), func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() { a.requestResponse(t, d) })
	}, func() {
		// The tab row under the URL starts 8 below it, as the response pane's
		// tabs do beside it.
		ui.Box().Style(s.Height(t.Space(uikit.SpaceM)), s.NoShrink(true))
		if a.inspect.percent == 0 {
			a.inspect.percent = splitShare
		}
		// The capture's panes keep their own tab: moving to another request and
		// back should land where the reader was.
		request := func() { a.requestEditor(t, d, f, &a.inspect.tab[0]) }
		// Sent, the document's response is what it got back; until then it
		// is what the capture got. The pane follows the send: the split is
		// made once, so the shape reads the state rather than a value from
		// its first frame.
		sentState := seeing(func() bool { return d.sentSet || d.composeWaiting || d.response != nil })
		percent, reset := &a.inspect.percent, float32(splitShare)
		if a.currentShowsProtobuf() && a.inspect.tab[0] != composeTabBody {
			// The request's headers need one table, not half the inspector; the
			// decoded protobuf message needs the room.
			if a.inspect.protobufPercent == 0 {
				a.inspect.protobufPercent = 25
			}
			percent, reset = &a.inspect.protobufPercent, 25
		}
		// The column's width decides side by side or stacked, and the width
		// arrives a frame after the pane is made: the shape follows it. The
		// split is named for the exchange too: its panes are made when the
		// split is, so another flow needs its own to read the new one.
		key := "inspector-sides" + a.detailKeySuffix + ":" + strconv.Itoa(f.id)
		ui.DynamicOn(sentState.Get, func(sent bool) {
			response := func() {
				if sent {
					a.requestResponse(t, d)
					return
				}
				a.responsePane(f)
			}
			a.exchangePanes(key, percent, reset, request, response)
		})
	})
}

// capturedReadOnly says why a captured HTTP request shows only its readers,
// with the way to edit it when there is one.
func (a *app) capturedReadOnly(t *ui.Theme, f flow, problem string) {
	if problem == "" {
		return
	}
	ui.Row().Style(s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		if problem == "spilled" {
			uikit.Hint(locales.LargeRequestBodyKeptOn()).Style(s.Grow(1))
			uikit.Tip(uikit.SecondaryButton(locales.EditRequest()), locales.ReadTheBodyFromDisk()).
				OnClick(act(func() { a.editCapture(f) }))
			return
		}
		uikit.Tip(uikit.Hint(problem).Style(s.SingleLine(true), s.Grow(1)), problem)
	})
}

// capturedRowHandles are the three rows of one captured document's header:
// its title, the Saved link under it and the URL row below that.
type capturedRowHandles struct {
	headRow, savedRow, urlRow ui.Element
}

// capturedRowHandlesFor is the handle set of one captured document. A split
// capture view draws several documents in one frame, so each document has its
// own set; a document drawn once binds each handle once. Streams and tunnels
// have no document and one set per pane suffix.
func (a *app) capturedRowHandlesFor(d *requestDocument) *capturedRowHandles {
	if a.capturedRows == nil {
		a.capturedRows = map[string]*capturedRowHandles{}
	}
	key := "read-only" + a.detailKeySuffix
	if d != nil {
		key = d.debugKey
	}
	h := a.capturedRows[key]
	if h == nil {
		h = &capturedRowHandles{}
		a.capturedRows[key] = h
	}
	return h
}
