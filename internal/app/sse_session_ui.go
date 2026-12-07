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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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
	list           ui.ListState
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
	if !s.open {
		return
	}
	state, finished, events, evicted := s.session.snapshot()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	start := func(reconnect bool) {
		u, err := url.Parse(s.url)
		if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
			s.problem = locales.EnterAbsoluteURLNoCredentials()
			return
		}
		s.stream.Clear()
		next := openSSESession(a.srv.Addr(), &request.Prepared{Method: "GET", URL: s.url, Header: request.ParseHeaderBlock(s.headers)}, a.srv.CACertificate(), a.certificates, a.requestCookies(), reconnect || s.reconnect, a.invalidate)
		s.session = next
		s.fuzzyGen++
		s.stream.Set(next)
		s.problem, s.query, s.picked, s.reader = "", "", 0, nil
		// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
		s.list, s.choice = ui.ListState{}, 0
	}
	stateColor := t.TextMuted
	switch state {
	case "Connected":
		stateColor = t.Success
	case "Connecting", "Reconnecting":
		stateColor = t.Warning
	case "Failed":
		stateColor = t.Danger
	}
	connected := !finished
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if uikit.Modal(&s.open, locales.SseSessionTitle(), func() {
		dialogWidth := max(0, min(float32(uikit.DialogLarge), w-64))
		uikit.DialogColumn(dialogWidth).Height(h - 100).Children(func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.DialogTitle(locales.SseSessionTitle())
				uikit.StatusPill(stateLabel(state), stateColor)
			})
			// The connection form is fixed above the stream: its URL, headers
			// and search stay in reach while the event list and payload take
			// the room the window has.
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				// The intro is prose: it takes the dialog's width and wraps
				// there, so a long sentence never widens the panel.
				ui.Row().Style(style.Width(style.Fill)).Children(func() {
					uikit.Hint(locales.GetEventStreamsThroughThe()).Grow(1).MinWidth(0)
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(&s.url).Label(locales.SseUrl()).Placeholder("https://api.example.com/events").Grow(1).MinWidth(0).Font(uikit.FontMono).Disabled(connected)
					if finished {
						if uikit.PrimaryButton(locales.ConnectSse()).Disabled(a.srv == nil || !a.srv.Running() || strings.TrimSpace(s.url) == "").Clicked() {
							start(false)
						}
					} else {
						// A live session has no primary action: Stop is the
						// way out, Reconnect is the exception. Only a finished
						// session offers Connect/Reconnect as the main action.
						if uikit.SecondaryButton(locales.Reconnect()).Clicked() {
							start(true)
						}
						if uikit.PrimaryButton(locales.StopSse()).Clicked() {
							s.session.stop()
						}
					}
				})
				uikit.TextArea(&s.headers).Label(locales.SseRequestHeaders()).Placeholder("Authorization: Bearer …\nLast-Event-ID: …").Height(54).Font(uikit.FontMono).Radius(uikit.RadiusControl).Disabled(connected)
				uikit.Checkbox(&s.reconnect, locales.ReconnectOnEofOrNetworkFailure()).Disabled(connected)
				if s.problem != "" {
					uikit.Callout(uikit.CalloutDanger, s.problem, nil)
				}
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(&s.query).Label(locales.SearchSseEvents()).Placeholder(locales.SearchTypeIdPayloadAnd()).Grow(1).MinWidth(0)
					uikit.Tip(uikit.Meta(locales.RetainedEvicted(len(events), evicted)).FontFeatures("tnum"), locales.Latest200Events64Kib())
					if uikit.SecondaryButton(locales.LatestEvent()).Clicked() {
						s.list.ScrollToEnd()
					}
				})
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Grow(1), style.MinHeight(84), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Stretch)).Children(func() {
				shown, _ := filterSSESessionEvents(a, s, events, s.query)
				uikit.Panel().Width(280).MinWidth(0).Shrink(1).Grow(1).MinHeight(0).Padding(t.Space(uikit.SpaceM)).Children(func() {
					if len(shown) == 0 {
						uikit.Hint(locales.NoMatchingEventsYet())
						return
					}
					// The events are data, not a column of buttons: the
					// selected row gets the list fill and its marker, and
					// every row starts at the leading edge.
					previous := s.picked
					s.choice = -1
					for i, e := range shown {
						if e.seq == s.picked {
							s.choice = i
							break
						}
					}
					s.list.Selected = &s.choice
					s.list.Key = func(i int) any { return shown[i].seq }
					s.list.Label = func(i int) string { return locales.SseEventLabel(shown[i].seq) }
					uikit.DataListIndexed(&s.list, len(shown), func(i int) {
						e := shown[i]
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
						eventRow(direction, e.data, fallback, meta, s.query)
					}).Grow(1).MinHeight(0)
					if s.choice >= 0 && s.choice < len(shown) && shown[s.choice].seq != previous {
						s.picked = shown[s.choice].seq
						s.reader = nil
					}
				})
				uikit.Panel().Grow(1).MinWidth(0).MinHeight(0).Padding(t.Space(uikit.SpaceM)).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						for _, e := range events {
							if e.seq != s.picked {
								continue
							}
							text := e.detail
							if e.detail == "" {
								text = e.data
								// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
									uikit.Meta(locales.TypeAndID(clamp(e.eventType, 80), clamp(e.id, 80))).Grow(1).MinWidth(0)
									if uikit.IconButton(locales.CopyEventId(), locales.CopyEventId(), copyIcon).Clicked() {
										// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
										c.Services().WriteClipboard(e.id)
									}
								})
							}
							if s.reader == nil {
								s.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, SoftWrap: true, NoScrollPastEnd: true, Label: locales.SseEventPayload()}
							}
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
			uikit.DialogFooter().Children(func() {
				// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				uikit.Tip(ui.Icon(infoIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted)), locales.Latest200Events64Kib())
				ui.Spacer()
				if uikit.SecondaryButton(locales.CopyShownSseData()).Disabled(s.reader == nil).Clicked() {
					c.Services().WriteClipboard(s.reader.Buffer.String())
				}
				if uikit.SecondaryButton(locales.StopClose()).Clicked() {
					s.session.stop()
					s.open = false
				}
			})
		})
	}).Dismissed() {
		s.session.stop()
	}
}
