package app

import (
	"net/url"
	"strings"

	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type sseWorkbench struct {
	open                         bool
	url, headers, query, problem string
	fuzzyGen                     uint64 // bumped on reconnect
	reconnect                    bool
	session                      *sseSession
	// stream owns the current stream. Reconnect stops the old one before a
	// new session's worker can publish into the workbench.
	stream         lifecycle.MutableDisposable
	picked, choice int
	reader         *editor.State
}

func (a *app) openSSE() {
	s := &a.sse
	_, finished, _, _ := s.session.snapshot()
	if finished {
		if d := a.requestDocument; d != nil && d.protocol != "gRPC" && !a.isWebSocket(d) {
			r, err := d.value().Prepare(a.activeVars())
			if err != nil {
				s.problem = err.Error()
			} else {
				s.url, s.headers, s.problem = r.URL, request.HeaderBlock(r.Header), ""
			}
		}
	}
	s.open = true
}

func (a *app) sseModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.sse
	size := c.Size()
	open := bindField(&s.open)
	// Dismissing the dialog stops the stream it was watching.
	ui.Watch(open.Get, func(v, prev bool) {
		if prev && !v && s.session != nil {
			s.session.stop()
		}
	})
	start := func(reconnect bool) {
		u, err := url.Parse(s.url)
		if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
			s.problem = locales.EnterAbsoluteURLNoCredentials()
			changed()
			return
		}
		s.stream.Clear()
		next := openSSESession(a.srv.Addr(), &request.Prepared{Method: "GET", URL: s.url, Header: request.ParseHeaderBlock(s.headers)}, a.srv.CACertificate(), a.certificates, a.requestCookies(), reconnect || s.reconnect, a.invalidate)
		s.session = next
		s.fuzzyGen++
		s.stream.Set(next)
		s.problem, s.query, s.picked, s.reader = "", "", 0, nil
		s.choice = 0
	}
	snapshot := func() (string, bool, []sseSessionEvent, int) {
		if s.session == nil {
			return "Not connected", true, nil, 0
		}
		return s.session.snapshot()
	}
	state := func() string { st, _, _, _ := snapshot(); return st }
	stateInk := func(st string) style.Color {
		switch st {
		case "Connected":
			return style.Palette.Success
		case "Connecting", "Reconnecting":
			return style.Palette.Warning
		case "Failed":
			return style.Palette.Danger
		}
		return style.Palette.TextMuted
	}
	uikit.Modal(open, locales.SseSessionTitle(), func() {
		uikit.DialogColumn(uikit.DialogLarge).
			Style(style.Height(func() float32 { return size.Get().Height - 100 })).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.DialogTitle(locales.SseSessionTitle())
				ui.DynamicOn(derive(state).Get, func(st string) {
					uikit.StatusPill(stateLabel(st), stateInk(st))
				})
			})
			finished := derive(func() bool { _, f, _, _ := snapshot(); return f }).Get
			var list *ui.ListElement[sseListEvent, int]
			// The connection form is fixed above the stream: its URL, headers
			// and search stay in reach while the event list and payload take
			// the room the window has.
			ui.Column().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				// The intro is prose: it takes the dialog's width and wraps
				// there, so a long sentence never widens the panel.
				ui.Row().Style(style.Width(style.Fill)).Children(func() {
					uikit.Hint(locales.GetEventStreamsThroughThe()).Style(style.Grow(1), style.MinWidth(0))
				})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(bindField(&s.url)).Placeholder("https://api.example.com/events").Label(locales.SseUrl()).
						Style(style.Grow(1), style.MinWidth(0), style.Font(uikit.FontMono)).
						Disabled(derive(func() bool { _, f, _, _ := snapshot(); return !f }).Get)
					ui.Show(finished, func() {
						uikit.PrimaryButton(locales.ConnectSse()).
							Disabled(derive(func() bool {
								return a.srv == nil || !a.srv.Running() || strings.TrimSpace(s.url) == ""
							}).Get).
							OnClick(act(func() { start(false) }))
					}, func() {
						// A live session has no primary action: Stop is the
						// way out, Reconnect is the exception. Only a finished
						// session offers Connect/Reconnect as the main action.
						uikit.SecondaryButton(locales.Reconnect()).OnClick(act(func() { start(true) }))
						uikit.PrimaryButton(locales.StopSse()).OnClick(act(func() {
							if s.session != nil {
								s.session.stop()
							}
						}))
					})
				})
				uikit.TextArea(bindField(&s.headers), locales.SseRequestHeaders()).Placeholder("Authorization: Bearer …\nLast-Event-ID: …").
					Style(style.Height(54), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl)).
					Disabled(derive(func() bool { _, f, _, _ := snapshot(); return !f }).Get)
				uikit.Checkbox(bindField(&s.reconnect), locales.ReconnectOnEofOrNetworkFailure()).
					Disabled(derive(func() bool { _, f, _, _ := snapshot(); return !f }).Get)
				ui.Show(observeValue(func() bool { return s.problem != "" }).Get, func() {
					uikit.Callout(uikit.CalloutDanger, observeField(&s.problem).Get, nil)
				})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(bindField(&s.query)).Placeholder(locales.SearchTypeIdPayloadAnd()).Label(locales.SearchSseEvents()).
						Style(style.Grow(1), style.MinWidth(0))
					uikit.Tip(uikit.Meta(derive(func() string {
						_, _, events, evicted := snapshot()
						return locales.RetainedEvicted(len(events), evicted)
					}).Get).Style(style.FontFeatures("tnum")), locales.Latest200Events64Kib())
					uikit.SecondaryButton(locales.LatestEvent()).OnClick(act(func() {
						if list != nil {
							list.ScrollToEnd()
						}
					}))
				})
			})
			ui.DynamicOn(derive(func() streamStats {
				_, _, events, _ := snapshot()
				return sseStats(events)
			}).Get, func(stats streamStats) { streamChart(stats, true) })
			ui.Row().Style(style.Grow(1), style.MinHeight(84), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Stretch)).Children(func() {
				shown := collectionValues(func() []sseListEvent {
					_, _, events, _ := snapshot()
					matches, _ := filterSSESessionEvents(a, s, events, s.query)
					out := make([]sseListEvent, len(matches))
					for i, e := range matches {
						out[i] = sseListEvent{e, s.query}
					}
					return out
				})
				uikit.Panel().Style(style.Width(280), style.MinWidth(0), style.Shrink(1), style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM))).Children(func() {
					ui.Show(derive(func() bool { return len(shown()) == 0 }).Get, func() {
						uikit.Hint(locales.NoMatchingEventsYet())
					}, func() {
						// The events are data, not a column of buttons: the
						// selected row gets the list fill and its marker, and
						// every row starts at the leading edge.
						choice := following(func() int { return s.picked }, func(seq int) {
							s.picked = seq
							s.reader = nil
						})
						list = uikit.DataList(shown, func(e sseListEvent) int { return e.seq }, func(e sseListEvent, row ui.ListRow) {
							direction := eventIn
							switch {
							case e.failed:
								direction = eventError
							case e.eventType == "" && e.data == "":
								direction = eventLifecycle
							}
							fallback := e.detail
							if fallback == "" {
								fallback = e.eventType
							}
							meta := locales.EventLineSize(e.seq, e.at.Format("15:04:05.000"), e.size)
							if e.eventType != "" && e.eventType != "message" {
								meta = locales.EventLineNameSize(e.seq, e.eventType, e.at.Format("15:04:05.000"), e.size)
							}
							eventRow(direction, e.data, fallback, meta, e.query)
						}).Style(style.Grow(1), style.MinHeight(0))
						list.Select(choice).RowLabel(func(e sseListEvent) string { return locales.SseEventLabel(e.seq) })
					})
				})
				uikit.Panel().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM))).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						// The pane is remade when the picked event leaves the
						// retained tail too, so its reader goes with it rather
						// than keeping a payload the session dropped.
						ui.DynamicOn(derive(func() int {
							_, _, events, _ := snapshot()
							for _, e := range events {
								if e.seq == s.picked {
									return s.picked
								}
							}
							return 0
						}).Get, func(seq int) {
							_, _, events, _ := snapshot()
							for _, e := range events {
								if e.seq != seq {
									continue
								}
								text := e.detail
								if e.detail == "" {
									text = e.data
									ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
										uikit.Meta(locales.TypeAndID(clamp(e.eventType, 80), clamp(e.id, 80))).Style(style.Grow(1), style.MinWidth(0))
										uikit.IconButton(locales.CopyEventId(), locales.CopyEventId(), copyIcon).OnClick(func() {
											ui.Current().WriteClipboard(e.id)
										})
									})
								}
								s.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, SoftWrap: true, NoScrollPastEnd: true, Label: locales.SseEventPayload()}
								requestCodeEditor(s.reader)
								return
							}
							s.reader = nil
							if s.picked != 0 {
								uikit.Hint(locales.SelectedEventWasEvictedSelect())
							} else {
								uikit.Hint(locales.SelectAnEventToInspect())
							}
						})
					})
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.Tip(ui.Icon(infoIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted)), locales.Latest200Events64Kib())
				ui.Spacer()
				// Enabled for the event the pane is about, not for the reader
				// the pane makes: that lands a binding after the choice, and
				// a click in between found the button still disabled.
				copyShown := uikit.SecondaryButton(locales.CopyShownSseData()).Disabled(derive(func() bool {
					if s.reader != nil {
						return false
					}
					_, _, events, _ := snapshot()
					for _, e := range events {
						if e.seq == s.picked {
							return false
						}
					}
					return true
				}).Get)
				copyShown.OnClick(func() {
					if s.reader != nil {
						ui.Current().WriteClipboard(s.reader.Buffer.String())
					}
				})
				uikit.SecondaryButton(locales.StopClose()).OnClick(act(func() {
					if s.session != nil {
						s.session.stop()
					}
					s.open = false
				}))
			})
		})
	})
}

// sseListEvent is an event with the query that highlights its row: the row
// keeps its key, the event's sequence, and is made anew as the query changes.
type sseListEvent struct {
	sseSessionEvent
	query string
}
