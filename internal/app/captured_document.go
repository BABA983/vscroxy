package app

import (
	"cmp"
	"slices"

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
// cannot represent; and nil, without one, for streams and tunnels, which
// are read only.
func (a *app) liveDocument(f flow) (*requestDocument, string) {
	if d := a.flowDrafts[f.id]; d != nil {
		return d, ""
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

// editCapture gives the capture f a draft tab and shows it in the inspector,
// where editing already happens in place. The tab is the open document; LIVE
// stays the page, so the traffic list and the captured exchange stay beside
// the draft.
func (a *app) editCapture(f flow) *requestDocument {
	if !slices.ContainsFunc(a.flows, func(g flow) bool { return g.id == f.id }) {
		a.warn(locales.CaptureIsNoLongerIn())
		return nil
	}
	a.liveLoad = true
	if a.liveFor == f.id && a.live == nil {
		a.liveFor = 0 // Try again, now reading a spilled body.
	}
	d, problem := a.liveDocument(f)
	if d == nil {
		a.warn(cmp.Or(problem, locales.ThisCaptureIsReadOnly()))
		return nil
	}
	if a.flowDrafts == nil {
		a.flowDrafts = map[int]*requestDocument{}
	}
	a.flowDrafts[f.id] = d
	if a.live == d {
		a.live = nil
	}
	a.liveFor = f.id
	a.openRequestTab(d, tabOpen{})
	a.inspectCapture(f.id)
	a.workbench.focused = false
	a.requestDocument = d
	d.urlInput.Focus()
	return d
}

// capturedHeader names where the document came from and what the capture
// produced, with the actions that read or copy it.
func (a *app) capturedHeader(t *ui.Theme, f flow, d *requestDocument) {
	compact := a.inspectorWidth() < 600
	source := locales.CapturedAt(f.at.Local().Format("15:04:05"))
	if f.at.IsZero() {
		source = locales.CapturedNumber(f.id)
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
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.Row().Style(s.Height(titleHeight), s.Width(s.Fill), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Bind(&a.capturedRowHandlesFor(d).headRow).Children(func() {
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
			uikit.CardTip(uikit.Meta(source).Label(title).FontFeatures("tnum").SingleLine().MinWidth(0), card)
			if d == nil {
				// Streams and tunnels read as they were; the path names them.
				uikit.Tip(uikit.Mono(f.method+" "+cmp.Or(f.path, "/")).SingleLine().MinWidth(48), f.url)
			}
			if a.edited(f.id) {
				// The source names give way first; the mark and the status stay.
				uikit.Caption(locales.Edited()).TextColor(t.Accent).SingleLine().Shrink(0)
			}
			if f.dns != "" {
				// Which Host profile sent it elsewhere, as the Remote IP says.
				uikit.Tip(uikit.Caption(mappedToLabel(f)).TextColor(uikit.Colors(t).Primary).
					SingleLine().MinWidth(0), mappedBy(f))
			}
			ui.Spacer()
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .MarginStart(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(uikit.SpaceXS)), s.MarginStart(t.Space(uikit.SpaceXS))).Children(func() {
				// The original response names its result in the pane. Keep the
				// capture's summary when reading another view or a later send.
				if a.inspect.pane != inspectorSplit || d != nil && (d.sentSet || d.composeWaiting || d.response != nil) {
					a.exchangeResult(t, f, compact)
				}
				if f.conn.error != "" {
					if uikit.Tip(uikit.SecondaryButton(locales.Explain()), locales.DiagnoseThisConnection()).Clicked() {
						a.openDiagnostics(&f, diagnoseMac)
					}
				}
				copy := uikit.ToolbarButton(locales.CopyAs(), locales.CopyTheOriginalCapturedRequest(), false)
				uikit.PopoverMenuButton(copy, func(m *ui.Menu) {
					actionMenu(m, copyAsMenu(append(a.requestCopyActions(f, nil), a.captureCopyActions([]flow{f})...)).items)
				})
				copy.Children(func() {
					ui.Icon(copyIcon).Size(uikit.IconInline, uikit.IconInline)
					if !compact {
						uikit.Body(locales.CopyAs())
					}
				})
				copy.Shrink(0)
				info := uikit.IconButton(locales.ConnectionDetails(), locales.ConnectionAddressesDnsAndTls(), infoIcon)
				info.OnClick(func() { a.connOpen = !a.connOpen })
				// TODO(mygo 1.0): ui.Popover takes a signal in 1.0, not a pointer: keep a.connOpen in a *ui.Signal and pass it
				ui.Popover(info, &a.connOpen, func() { a.connPanel(t, f) })
				if !a.inspectorDetached {
					if uikit.IconButton(locales.DetachInspector(), locales.DetachInspectorHint(), detachIcon).Clicked() {
						a.openInspectorWindow()
					}
				}
				a.inspectorMenu(t, f)
			})
		})
		a.capturedRequestLink(t, f, d)
	})
}

// capturedDocument is a captured HTTP request as an editable document: the
// request bar, the request's parts with the capture's own reader beside
// them, and the captured response until the document is sent.
func (a *app) capturedDocument(t *ui.Theme, f flow, d *requestDocument) {
	c := ui.Current()
	a.protoOwner = a.protobufOwnerForDocument(f, d)
	// The URL line is the mock's 40-point row: the saved request above it
	// already takes a row, and the request table below needs the room. The
	// row starts 8 under the Saved link, or 4 under the header when there is
	// no match, so the saved name never crowds the URL.
	gap := float32(uikit.SpaceXS)
	if a.matchUI.shown {
		gap = uikit.SpaceM
	}
	// TODO(mygo 1.0): .Height(t.Space(gap)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(t.Space(gap)), s.NoShrink(true))
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	a.requestBar(t, d, func() {
		// A narrow inspector keeps its width for the URL.
		var save ui.Element
		if a.inspectorWidth() < 600 {
			save = uikit.IconButton(locales.SaveToCollection(), locales.SaveThisRequestToA(), saveIcon)
		} else {
			save = uikit.SecondaryButton(locales.SaveToCollection())
			uikit.Tip(save, locales.SaveThisRequestToA())
		}
		save.Shrink(0)
		if save.Clicked() {
			// A capture has no name or collection yet: ask for both.
			d.composeName = cmp.Or(d.composeName, d.composeMethod+" "+f.path)
			a.renameOpen, a.saveAfterRename = true, true
		}
	}, true).Bind(&a.capturedRowHandlesFor(d).urlRow)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d.comparing {
		// A comparison takes the whole document, as in a request tab.
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() { a.requestResponse(t, d) })
		return
	}
	// The tab row under the URL starts 8 below it, as the response pane's
	// tabs do beside it.
	// TODO(mygo 1.0): .Height(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(t.Space(uikit.SpaceM)), s.NoShrink(true))
	if a.inspect.percent == 0 {
		a.inspect.percent = splitShare
	}
	// The capture's panes keep their own tab: moving to another request and
	// back should land where the reader was.
	request := func() { a.requestEditor(t, d, f, &a.inspect.tab[0]) }
	sent := d.sentSet || d.composeWaiting || d.response != nil
	response := func() {
		// Sent, the document's response is what it got back; until then it
		// is what the capture got.
		if sent {
			a.requestResponse(t, d)
			return
		}
		a.responsePane(f)
	}
	percent, reset := &a.inspect.percent, float32(splitShare)
	if a.currentShowsProtobuf() && a.inspect.tab[0] != composeTabBody {
		// The request's headers need one table, not half the inspector; the
		// decoded protobuf message needs the room.
		if a.inspect.protobufPercent == 0 {
			a.inspect.protobufPercent = 25
		}
		percent, reset = &a.inspect.protobufPercent, 25
	}
	if a.sidesStacked() {
		resp := &a.inspectorRespPane
		if sent {
			resp = &a.editorRespPane
		}
		a.stackedSplit(percent, reset, &a.editorReqPane, resp, request, response)
		return
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	uikit.SplitPercent(c.Key("inspector-sides"+a.detailKeySuffix), percent, request, response).SplitReset(reset).Grow(1).MinHeight(0)
}

// capturedReadOnly says why a captured HTTP request shows only its readers,
// with the way to edit it when there is one.
func (a *app) capturedReadOnly(t *ui.Theme, f flow, problem string) {
	if problem == "" {
		return
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		if problem == "spilled" {
			uikit.Hint(locales.LargeRequestBodyKeptOn()).Grow(1)
			if uikit.Tip(uikit.SecondaryButton(locales.EditRequest()), locales.ReadTheBodyFromDisk()).Clicked() {
				a.editCapture(f)
			}
			return
		}
		uikit.Tip(uikit.Hint(problem).SingleLine().Grow(1), problem)
	})
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// capturedRowHandles are the three rows of one captured document's header:
// its title, the Saved link under it and the URL row below that.
type capturedRowHandles struct {
	headRow, savedRow, urlRow ui.Handle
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
