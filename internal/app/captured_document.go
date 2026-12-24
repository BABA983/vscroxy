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
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Only explicit edits load a request document, including bodies kept on disk.
func (a *app) liveDocument(f flow) *requestDocument {
	a.keepLiveDraft()
	if f.kind != "" {
		a.warn(locales.ThisCaptureIsReadOnly())
		return nil
	}
	if d := a.flowDrafts[f.id]; d != nil {
		return d
	}
	r, err := f.requestDraft()
	if err != nil {
		a.warn(locales.NotEditableWith(err.Error()))
		return nil
	}
	// Reuse the untouched editor's MyGo handles across edit sessions.
	d := a.live
	if d == nil {
		d = a.newDocument(r, "")
	} else {
		d.load(a, r, "")
	}
	d.setDebugSource(newDebugSource(f))
	d.baseline = d.value()
	d.composeTab = composeTabFor(r)
	a.live, a.liveFor = d, f.id
	return d
}

// draftFor is the document the inspector shows for f, when it already has
// one: unlike liveDocument it makes none, so a tick can ask without loading a
// capture it is not showing.
func (a *app) draftFor(f flow) *requestDocument {
	if a.inlineFlow != f.id {
		return nil
	}
	if d := a.flowDrafts[f.id]; d != nil {
		return d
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
	if d == nil {
		return
	}
	dirty := d.dirty()
	if !dirty && !d.sentSet && !d.composeWaiting && d.response == nil {
		return
	}
	if a.flowDrafts == nil {
		a.flowDrafts = map[int]*requestDocument{}
	}
	a.flowDrafts[a.liveFor] = d
	a.publishDraftMarks(d, dirty)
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
			a.requestDocument = a.draftFor(f)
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
		d = a.liveDocument(f)
		if d == nil {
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

// Step in the table's current order, including pins and filters. In a split
// the active group owns the selection that the table reconciles next frame.
func (a *app) stepCapture(delta int) {
	row := a.picked + delta
	if row < 0 || row >= len(a.visible) {
		return
	}
	a.autoSelect = false
	a.picked, a.pickedID = row, a.flows[a.visible[row]].id
	a.choosePicked()
	if view := a.views.activeView(); view != nil {
		view.picked, view.pickedID = row, a.pickedID
		if view.rows != nil && view.rows.Valid() {
			if view.traffic.mode.group == trafficFlat {
				view.rows.Reveal(row, 0, uikit.HeightRow)
				return
			}
			view.traffic.expand(&a.flows[a.visible[row]])
			ui.Current().Post(func() {
				if view == a.views.activeView() && view.rows.Valid() {
					view.rows.Reveal(view.traffic.position(a.visible, a.picked), 0, uikit.HeightRow)
				}
			})
		}
	}
}

func (a *app) captureStepper(t *ui.Theme) {
	ui.Show(observeValue(func() bool { return len(a.visible) > 1 }).Get, func() {
		ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.MarginEnd(t.Space(uikit.SpaceXS))).Children(func() {
			prev, next := locales.PreviousCapture(), locales.NextCapture()
			uikit.RowIconButton(prev, prev, lucide.ChevronUp()).Disabled(observeValue(func() bool { return a.picked <= 0 }).Get).OnClick(act(func() { a.stepCapture(-1) }))
			uikit.RowIconButton(next, next, lucide.ChevronDown()).Disabled(observeValue(func() bool { return a.picked+1 >= len(a.visible) }).Get).OnClick(act(func() { a.stepCapture(1) }))
			ui.Show(derive(func() bool { return a.inspectorWidth() >= 480 }).Get, func() {
				uikit.Meta(derive(func() string { return strconv.Itoa(a.picked+1) + " / " + strconv.Itoa(len(a.visible)) }).Get).Style(s.MarginStart(t.Space(uikit.SpaceXS)), s.FontFeatures("tnum"), s.SingleLine(true))
			})
		})
	})
}

func (a *app) captureMarkButtons(id int) {
	i, ok := a.flowPosition(id)
	if !ok {
		return
	}
	ui.DynamicOn(a.observeCaptureRow(&a.flows[i]).Get, func(m captureRowState) {
		i, ok := a.flowPosition(id)
		if !ok {
			return
		}
		f := a.flows[i]
		pin := pinLabel([]flow{f})
		uikit.IconButton(pin, pin, pinIcon).Checked(m.pinned).Style(s.When(m.pinned, s.Background(uikit.WashChosen))).OnClick(act(func() { a.togglePin(f) }))
		label := locales.AddNote()
		if m.note != "" {
			label = locales.EditCaptureNote()
		}
		uikit.IconButton(label, cmp.Or(m.note, label), noteIcon).Style(s.When(m.note != "", s.Background(uikit.WashChosen))).OnClick(act(func() { a.openMark(f) }))
	})
}

func captureSource(f flow) string {
	source := locales.CapturedNumber(f.id)
	if !f.at.IsZero() {
		source += " · " + f.at.Local().Format("15:04:05")
	}
	if f.process != "" {
		source += " · " + f.process
	}
	return source
}

type captureBar struct {
	inline, short, result bool
}

// Measure the fixed content once per exchange. Keep the address on its own
// line rather than truncating it to make room for the record's actions.
func (a *app) captureBarLayout(t *ui.Theme, f flow) *ui.Memo[captureBar] {
	gap := t.Space(uikit.SpaceXS)
	address := ui.ShapeText(f.method+" "+f.url, s.Of(s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextData))), 0).Width
	edit := paneTextWidth(locales.EditRequest(), uikit.Scaled(uikit.TextSmall), 400) + 2*uikit.Scaled(uikit.ControlPaddingXSmall) + 2*uikit.HairlineWidth
	// Pin, note, search, copy, connection, detach and the overflow button.
	base := address + edit + 2*t.Space(uikit.SpaceL) + 6*uikit.HeightControl + uikit.HeightRowAction + 12*gap
	short := base + paneCountWidth("#"+strconv.Itoa(f.id))
	full := base + paneCountWidth(captureSource(f)) + paneTextWidth(locales.CopyAs(), uikit.Scaled(uikit.TextBody), 400) + uikit.IconInline + gap
	sum := responseSummaryOf(t, f)
	result := uikit.ResponseStatusWidth(sum.title) + paneTextWidth(sum.duration+sum.detail, uikit.Scaled(uikit.TextSmall), 400) + 2*t.Space(uikit.Space2XL)
	if sum.network.HasAny() {
		result += paneTextWidth(cmp.Or(sum.network.Version, locales.Network()), uikit.Scaled(uikit.TextSmall), 400) + t.Space(uikit.SpaceXL)
	}
	return derive(func() captureBar {
		if !a.inspectorBelowList() || a.sidesStacked() || a.flowDrafts[f.id] != nil || f.kind != "" || f.reqFile != "" || f.dns != "" || f.conn.error != "" {
			return captureBar{}
		}
		room := a.inspectorWidth()
		if len(a.visible) > 1 {
			room -= 2*uikit.HeightRowAction + 3*gap + paneCountWidth(strconv.Itoa(a.picked+1)+" / "+strconv.Itoa(len(a.visible)))
		}
		if room < short {
			return captureBar{}
		}

		showResult := room >= short+result && f.status != 0 && a.body != ""
		if showResult {
			room -= result
		}
		return captureBar{inline: true, short: room < full, result: showResult}
	})

}

// capturedHeader names where the document came from and what the capture
// produced, with the actions that read or copy it.
func (a *app) capturedHeader(t *ui.Theme, f flow, d *requestDocument, bar captureBar) {
	compact := a.inspectorWidth() < 600
	source := captureSource(f)
	search := ui.NewSignal(false)
	inline := func() bool { return bar.inline && !search.Get() }
	draft := a.flowDrafts[f.id]
	address := func() {
		uikit.MethodLabel(f.method).Style(s.NoShrink(true))
		uikit.Tip(uikit.Mono(f.url).Selectable().Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1)), f.url)
		if draft != nil {
			uikit.SecondaryButton(locales.ViewCaptureDraft()).Style(s.NoShrink(true)).OnClick(act(func() {
				draft.comparing = false
				a.inlineFlow = f.id
			}))
			return
		}
		uikit.SecondaryButton(locales.EditRequest()).Style(s.NoShrink(true)).OnClick(act(func() {
			if a.liveDocument(f) != nil {
				a.inlineFlow = f.id
			}
		}))
	}
	// The pane's header row is as tall as the list's toolbar beside it, so
	// both columns start their content at the same y under the tab bar. A
	// saved request that matches is a link of its own on the row below: the
	// source keeps its whole title whatever the saved request is called.
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		titleHeight := float32(uikit.HeightTabs)
		if !a.workbench.sideBySide && !bar.inline {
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
			if d == nil {
				a.captureStepper(t)
			}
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
			label := source
			if bar.short {
				label = "#" + strconv.Itoa(f.id)
			}
			if d != nil || a.flowDrafts[f.id] != nil {
				label = locales.CapturedNumber(f.id)
				if compact {
					label = "#" + strconv.Itoa(f.id)
				}
			}
			uikit.CardTip(uikit.Meta(label).Label(title).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0)), card)
			if f.kind != "" {
				// Streams and tunnels read as they were; the path names them.
				uikit.Tip(uikit.Mono(f.method+" "+cmp.Or(f.path, "/")).Style(s.SingleLine(true), s.MinWidth(48)), f.url)
			}
			if d != nil {
				original := locales.OriginalCapture()
				if f.status > 0 && a.inspect.pane == inspectorSplit {
					original += " · " + strconv.Itoa(f.status)
				}
				uikit.CompactButton(original).Label(locales.OriginalCapture()).Style(s.NoShrink(true)).OnClick(act(func() { a.inlineFlow = 0 }))
				badge := uikit.Badge(locales.CaptureDraftLabel(), s.Palette.Text).Style(s.MarginStart(t.Space(uikit.SpaceS)), s.NoShrink(true))
				if compact && a.edited(f.id) {
					uikit.Tip(badge.Label(locales.Edited()), locales.Edited())
				}
			} else if a.flowDrafts[f.id] != nil {
				uikit.Caption(locales.OriginalCapture()).Style(s.SingleLine(true), s.NoShrink(true))
			}
			if d != nil && !compact && a.edited(f.id) {
				uikit.Caption(derive(func() string {
					if !d.sentSet && !d.composeWaiting && d.response == nil {
						return locales.Edited() + " · " + locales.NotSentYet()
					}
					return locales.Edited()
				}).Get).Style(s.SingleLine(true), s.MinWidth(0))
			}
			if f.dns != "" {
				// Which Host profile sent it elsewhere, as the Remote IP says.
				uikit.Tip(uikit.Caption(mappedToLabel(f)).Style(s.TextColor(uikit.Colors(t).Primary),
					s.SingleLine(true), s.MinWidth(0)), mappedBy(f))
			}
			ui.Show(inline, address, func() { ui.Spacer() })
			if bar.result {
				sum := responseSummaryOf(t, f)
				sum.capture = &f
				ui.DynamicOn(derive(func() resultNotes { return a.resultNotes(f) }).Get, func(notes resultNotes) {
					sum.notes = notes
					ui.Row().Label(locales.ResponseResult()).Style(s.NoShrink(true), s.Gap(t.Space(uikit.SpaceM)), s.MarginStart(t.Space(uikit.SpaceM))).Children(func() {
						a.responseStatus(t, sum, sum.title)
						a.responseTime(t, sum, &a.inspect.tab[1])
						uikit.ResponseSize(sum.detail, sum.size)
						if sum.network.HasAny() {
							uikit.ResponseNetwork(cmp.Or(sum.network.Version, locales.Network()), sum.network)
						}
					})
				})
			}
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
				if d == nil && a.inspect.pane == inspectorSplit && !a.inspectorInWindow {
					ui.Show(derive(func() bool { return a.inspectorWidth() >= 600 }).Get, func() { a.captureMarkButtons(f.id) })
				}
				if len(f.reqHeader)+len(f.respHeader)+len(f.reqTrailer)+len(f.resTrailer) > 0 {
					a.capturedHeaderSearch(t, f, search)
				}
				copyLabel := locales.CopyAs()
				if d == nil && a.flowDrafts[f.id] != nil {
					copyLabel = locales.CopyOriginalAs()
				}
				tip := locales.CopyTheOriginalCapturedRequest()
				if d != nil {
					tip = locales.CopyOriginalAs() + " / " + locales.CopyCaptureDraft()
				}
				copy := uikit.ToolbarButton(copyLabel, tip, false)
				if bar.short {
					copy.Style(s.Width(uikit.HeightControl), s.Padding(0), s.Justify(s.Center))
				}
				uikit.PopoverMenuButton(copy, func(m *ui.Menu) {
					original := copyAsMenu(append(a.requestCopyActions(f, nil), a.captureCopyActions([]flow{f})...)).items
					if d == nil {
						actionMenu(m, original)
						return
					}
					actionMenu(m, []action{submenu(locales.CopyCaptureDraft(), copyAsMenu(a.requestCopyActions(f, d)).items...), submenu(locales.CopyOriginalAs(), original...)})
				})
				copy.Children(func() {
					ui.Icon(copyIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
					ui.Show(derive(func() bool { return !bar.short && a.inspectorWidth() >= 600 }), func() {
						uikit.Body(copyLabel)
					})
				})
				copy.Style(s.NoShrink(true))
				info := uikit.IconButton(locales.ConnectionDetails(), locales.ConnectionAddressesDnsAndTls(), infoIcon)
				connOpen := bindField(&a.connOpen)
				info.OnClick(act(func() { a.connOpen = !a.connOpen }))
				ui.Popover(info, connOpen, func(panel ui.Element) { a.connPanel(t, f) })
				if !a.inspectorDetached {
					uikit.IconButton(locales.DetachInspector(), locales.DetachInspectorHint(), detachIcon).
						OnClick(act(a.openInspectorWindow))
				}
				a.inspectorMenu(t, f)
			})
		})
		if f.kind == "" && a.inspect.pane == inspectorSplit && d == nil {
			ui.Show(func() bool { return !inline() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightTabs), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center), s.Background(uikit.P.Muted)).Children(func() {
					if f.reqFile != "" && draft == nil {
						uikit.Hint(locales.LargeRequestBodyKeptOn()).Style(s.Grow(1))
						uikit.Tip(uikit.SecondaryButton(locales.EditRequest()), locales.ReadTheBodyFromDisk()).OnClick(act(func() { a.editCapture(f) }))
						return
					}
					address()
				})
			})
		}
		a.capturedRequestLink(t, f, d)
		if draft != nil && d == nil {
			ui.DynamicOn(derive(func() string {
				if draft.response == nil || draft.composeWaiting {
					return ""
				}
				return locales.LastSent() + " " + strconv.Itoa(draft.response.Status)
			}).Get, func(label string) {
				if label == "" {
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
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

func (a *app) capturedHeaderSearch(t *ui.Theme, f flow, open *ui.Signal[bool]) {
	label := locales.SearchCapturedHeaders()
	button := uikit.IconButton(label, label, searchIcon).OnClick(func() { open.Set(!open.Peek()) })
	ui.Popover(button, open, func(panel ui.Element) {
		query := ui.NewSignal("")
		uikit.PopoverPanel(panel).Style(s.Width(min(2*uikit.WidthWide, a.windowWidth-2*t.Space(uikit.SpaceL))), s.Gap(t.Space(uikit.SpaceM)))
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			field, input := uikit.PaneSearchFieldInput(query, label, label)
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
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.MaxHeight(13*uikit.HeightGridRow), s.Width(s.Fill), s.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Children(func() {
				found := false
				for i, group := range groups {
					rows := matchingHeaders(group.rows, q, false)
					if len(rows) == 0 {
						continue
					}
					found = true
					uikit.BodyStrong(group.title + " · " + strconv.Itoa(headerLineCount(rows))).Style(s.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)))
					a.headerTable(rows, f.headerContext(i < 2), false, "header-search-"+strconv.Itoa(i), "", nil)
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
	ui.Box().Style(s.Height(derive(func() float32 {
		if a.matchUI.shown {
			return t.Space(uikit.SpaceM)
		}
		return t.Space(uikit.SpaceXS)
	}).Get), s.NoShrink(true))
	a.requestBar(t, d, func() {
		// A narrow inspector keeps its width for the URL.
		ui.DynamicOn(derive(func() bool { return a.inspectorWidth() < 600 }).Get, func(narrow bool) {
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
	ui.Show(observeField(&d.comparing), func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() { a.requestResponse(t, d) })
	}, func() {
		// The tab row under the URL starts 8 below it, as the response pane's
		// tabs do beside it.
		ui.Box().Style(s.Height(t.Space(uikit.SpaceM)), s.NoShrink(true))
		if a.inspect.percent == 0 {
			a.inspect.percent = splitShare
		}
		request := func() { a.requestEditor(t, d, f, &d.composeTab) }
		// Sent, the document's response is what it got back; until then it
		// is what the capture got. The pane follows the send: the split is
		// made once, so the shape reads the state rather than a value from
		// its first frame.
		sentState := observeValue(func() bool { return d.sentSet || d.composeWaiting || d.response != nil })
		percent, reset := &a.inspect.percent, float32(splitShare)
		if a.currentShowsProtobuf() && d.composeTab != composeTabBody {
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
				a.responsePane(f, nil)
			}
			a.exchangePanes(key, percent, reset, request, response, !sent)
		})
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
