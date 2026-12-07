package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type socketIODocument struct {
	session *socketIOSession
	// recorded is the session whose summary History already holds.
	recorded                             *socketIOSession
	tab, selected                        int
	problem, ackID, query, readerKey     string
	fuzzyGen                             uint64 // bumped on reconnect
	authEditor, attachmentEditor, reader *editor.State
	authFor, attachmentsFor              string
	split                                float32
	list                                 ui.ListState
}

func (d *requestDocument) socketIOState() *socketIODocument {
	if d.socketIOUI == nil {
		d.socketIOUI = &socketIODocument{split: 240}
	}
	return d.socketIOUI
}

func (u *socketIODocument) stop() {
	if u.session != nil {
		u.session.stop()
	}
}

func (a *app) drainSocketIO() {
	for _, d := range a.documents {
		if u := d.socketIOUI; d.protocol == "Socket.IO" && u != nil && u.session != nil && u.session.snapshot().finished {
			d.composeWaiting, d.sendCancel, d.sendCancelling = false, nil, false
		}
	}
}

func (a *app) connectSocketIO(d *requestDocument) {
	u := d.socketIOState()
	if a.srv == nil || !a.srv.Running() {
		u.problem = locales.StartCaptureBeforeSocketIO()
		return
	}
	r := d.value().Request
	in, vars := a.sendContext(r), a.activeVars()
	prepared, cfg, err := r.PrepareSocketIO(in, vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	cfg.Namespace = cmp.Or(cfg.Namespace, "/")
	u.session = openSocketIOSession(a.srv.Addr(), a.srv.CACertificate(), a.certificates, a.requestCookies(), r, in, vars, prepared, cfg, a.invalidate)
	u.fuzzyGen++
	u.problem, u.query, u.readerKey, u.reader, u.selected = "", "", "", nil, 0
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	u.list = ui.ListState{}
	d.composeWaiting, d.sendCancel, d.sendCancelling = true, u.session.cancel, false
	d.historyPick, d.comparing = 0, false
}

func (a *app) sendSocketIOMessage(d *requestDocument, reply bool) {
	u := d.socketIOState()
	s := u.session
	if s == nil {
		return
	}
	// Messages use the connection's original endpoint and scope. Changing the
	// active environment cannot redirect a running session or its Vault reads.
	r := s.input
	r.Body = cmp.Or(strings.TrimSpace(d.composeBody), "[]")
	r.SocketIO.Event, r.SocketIO.Attachments, r.SocketIO.WantACK = d.socketIOConfig.Event, d.socketIOConfig.Attachments, d.socketIOConfig.WantACK
	p, cfg, err := r.PrepareSocketIO(s.scope, s.vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	attachments, err := request.SocketIOAttachments(cfg.Attachments)
	if err != nil {
		u.problem = err.Error()
		return
	}
	var id *uint64
	if reply {
		n, err := strconv.ParseUint(u.ackID, 10, 64)
		if err != nil {
			u.problem = locales.SelectPendingACK()
			return
		}
		id = new(n)
	}
	u.problem = ""
	s.send(cfg.Event, p.Body, attachments, cfg.WantACK, id, request.SocketIOMessageDoc{
		Event: d.socketIOConfig.Event, Args: d.composeBody,
		Attachments: d.socketIOConfig.Attachments, WantACK: d.socketIOConfig.WantACK,
	})
}

func (a *app) socketIOActions(d *requestDocument, editing bool) []action {
	ready, ack := false, false
	if editing && d.protocol == "Socket.IO" {
		u := d.socketIOState()
		s := u.session.snapshot()
		ready = s.ready && !s.busy && !d.sendCancelling
		ack = ready && slices.Contains(s.owed, u.ackID)
	}
	return []action{
		do("request.socketio-emit", locales.EmitSocketIoEvent(), func() { a.sendSocketIOMessage(d, false) }).when(ready, locales.ConnectASocketIoDocument2()),
		do("request.socketio-ack", locales.ReplySocketIoAck(), func() { a.sendSocketIOMessage(d, true) }).when(ack, locales.ChooseAPendingServerAck()),
		do("request.socketio-emit-saved", locales.EmitSaved(), func() { a.emitSocketIOSaved(d) }).
			when(ready && len(d.socketIOConfig.Messages) > 0, locales.ConnectASocketIoDocument()),
	}
}

func (a *app) socketIOEditor(t *ui.Theme, d *requestDocument) {
	u := d.socketIOState()
	s := u.session.snapshot()
	sent := u.session.sentMessages()
	width := a.editorPaneWidthAt(&a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&u.tab, locales.SocketIOEditorTabPrefix(), []string{
			locales.Event(), locales.Attachments(), locales.Connection(), locales.RequestHeadersLabel(), locales.HttpAuth(), locales.Saved(),
		}, width)
		if u.problem != "" {
			uikit.ErrorText(u.problem).MaxHeight(55).Padding(0, t.Space(uikit.SpaceL))
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch u.tab {
			case 0:
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Input(&d.socketIOConfig.Event).Label(locales.SocketIoEventName()).Placeholder(locales.EventNameEGEcho()).Grow(1).MinWidth(0)
					uikit.Checkbox(&d.socketIOConfig.WantACK, locales.RequestAck())
					a.primaryActionButton("request.socketio-emit", locales.EmitEvent())
				})
				if len(s.owed) > 0 {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.Label(locales.SocketIoAckRequest())
						if !slices.Contains(s.owed, u.ackID) {
							u.ackID = s.owed[0]
						}
						uikit.Select(&u.ackID, s.owed).Label(locales.SocketIoAckRequest()).Width(88).Disabled(!s.ready || s.busy)
						a.actionButton("request.socketio-ack", locales.ReplyAck())
					})
				}
				uikit.Panel().Grow(1).MinHeight(0).Padding(t.Space(uikit.SpaceM)).Children(func() {
					authoredText(&d.composeBody, &d.bodyEditor, &d.bodyFor, locales.SocketIoArgumentsJson(), "json")
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					namespace := cmp.Or(d.socketIOConfig.Namespace, "/")
					uikit.Meta(locales.SocketIoSessionLine(stateLabel(s.state), namespace)).Grow(1).SingleLine()
					if len(s.owed) > 0 {
						uikit.Meta(locales.SocketIoPendingAck(fmt.Sprint(len(s.owed)))).SingleLine()
					}
				})
			case 1:
				uikit.Tip(uikit.Meta(locales.AttachmentsHelp()), locales.BinaryAttachmentsJsonArrayOf())
				authoredText(&d.socketIOConfig.Attachments, &u.attachmentEditor, &u.attachmentsFor, locales.SocketIoAttachmentsJson(), "json")
			case 2:
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).Disabled(d.composeWaiting).Children(func() {
					uikit.SettingsGroup(locales.Handshake(), func() {
						uikit.SettingsRow(locales.Namespace(), func() ui.Element {
							in := uikit.Input(&d.socketIOConfig.Namespace).Label(locales.SocketIoNamespace()).Placeholder(locales.DefaultText())
							uikit.Tip(in, locales.SocketIoNamespaceHelp())
							return in
						}, "")
						uikit.SettingsRowMultiline(locales.NamespaceAuth(), func() ui.Element {
							return ui.Box().Style(style.Height(180), style.Width(style.Fill)).Children(func() {
								authoredText(&d.socketIOConfig.Auth, &u.authEditor, &u.authFor, locales.SocketIoNamespaceAuthJson(), "json")
							})
						}, locales.NamespaceAuthJsonObjectVariables())
					})
				})
			case 3:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.headerEditor(d, t) })
			case 4:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.authEditor(d, t) })
			case 5:
				a.socketIOSavedEditor(t, d, sent)
			}
		})
	})
}

func (a *app) socketIOResponse(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	u := d.socketIOState()
	s := u.session.snapshot()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Body(locales.SocketIoMessages()).Grow(1)
			if u.session != nil {
				uikit.Meta(stateLabel(s.state)).SingleLine()
			}
		})
		if u.session == nil {
			uikit.EmptyState(locales.NoSocketIoConnectionYet(), locales.ConnectToEmitAndReceive(), nil)
			return
		}
		if s.problem != "" {
			uikit.ErrorText(s.problem).MaxHeight(55).Padding(0, t.Space(uikit.SpaceL))
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Input(&u.query).Label(locales.SearchSocketIoMessages()).Placeholder(locales.SearchEventOrPayload()).Grow(1).MinWidth(0)
			uikit.Meta(locales.RetainedPreview2(len(s.events), s.evicted)).SingleLine()
		})
		events, _ := filterSocketIOEvents(a, u, s.events, u.query)
		if len(events) == 0 {
			if strings.TrimSpace(u.query) != "" {
				uikit.EmptyState(locales.NoMatchingSocketIoMessages(), locales.ChangeTheSearchOrWait3(), nil)
			} else {
				uikit.EmptyState(locales.NoSocketIoEventsYet(), locales.EmitOrWaitForTheServer(), nil)
			}
			return
		}
		uikit.Split(&u.split, func() {
			u.list.Selected = &u.selected
			u.list.Key = func(i int) any { return events[i].seq }
			u.list.Label = func(i int) string { return fmt.Sprintf("Socket.IO message %d %s", events[i].seq, events[i].name) }
			uikit.DataListIndexed(&u.list, len(events), func(i int) {
				e := events[i]
				direction := eventLifecycle
				switch {
				case e.failed:
					direction = eventError
				case e.direction == "In":
					direction = eventIn
				case e.direction == "Out":
					direction = eventOut
				}
				payload, fallback := e.text, e.name
				if e.direction == "System" {
					payload = ""
					if e.text != "" {
						fallback += " · " + e.text
					}
				}
				meta := locales.EventLineSize(e.seq, e.at.Format("15:04:05.000"), e.size)
				if e.direction != "System" && e.name != "" {
					meta = locales.EventLineNameSize(e.seq, e.name, e.at.Format("15:04:05.000"), e.size)
				}
				eventRow(direction, payload, fallback, meta, u.query)
			}).Grow(1)
		}, func() {
			// A selected key the list no longer has comes back as -1: the event
			// went away, and the detail says nothing is selected rather than
			// showing the oldest one left.
			settleEvent(&u.selected, len(events))
			e := events[u.selected]
			key := fmt.Sprint(e.seq)
			if u.readerKey != key {
				u.readerKey = key
				u.reader = &editor.State{Buffer: editor.NewBuffer(e.text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.SocketIoMessagePayload()}
			}
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(e.direction + " · " + e.name).Grow(1).SingleLine()
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					services, text := c.Services(), e.text
					uikit.SecondaryButton(locales.CopyShownMessage()).OnClick(func() { services.WriteClipboard(text) })
				})
				if e.note != "" {
					// Attachments and other payload notes describe the message
					// above its editor; Copy keeps only the payload.
					uikit.Meta(e.note).Padding(0, t.Space(uikit.SpaceM)).SingleLine()
				}
				requestCodeEditor(u.reader)
			})
		}).Grow(1)
	})
}

// emitSocketIOSaved sends the document's saved messages in order on the live
// session. The session keeps one busy period and records each emit.
func (a *app) emitSocketIOSaved(d *requestDocument) {
	u := d.socketIOState()
	if u.session == nil {
		return
	}
	messages := slices.Clone(d.socketIOConfig.Messages)
	u.problem = ""
	session := u.session
	go guarded(func() {
		_ = session.emitAll(messages) // the session shows a failure in its problem
		a.invalidate()
	})
}

// socketIOSavedEditor is the Saved tab: the request's emit list, which the
// session replays in order.
func (a *app) socketIOSavedEditor(t *ui.Theme, d *requestDocument, sent []request.SocketIOMessageDoc) {
	remove := -1
	uikit.Meta(locales.SocketIOSavedMessagesHelp())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		if uikit.SecondaryButton(locales.AddCurrentEvent()).Clicked() {
			d.socketIOConfig.Messages = append(d.socketIOConfig.Messages, request.SocketIOMessageDoc{
				Event: d.socketIOConfig.Event, Args: d.composeBody,
				Attachments: d.socketIOConfig.Attachments, WantACK: d.socketIOConfig.WantACK,
			})
		}
		a.actionButton("request.socketio-emit-saved", locales.EmitSaved())
		if uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(len(sent) == 0).Clicked() {
			d.socketIOConfig.Messages = slices.Clone(sent)
			a.done(locales.SavedTheSessionMessages(len(sent)))
		}
		uikit.Meta(locales.SavedMessagesCount(len(d.socketIOConfig.Messages)))
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := range d.socketIOConfig.Messages {
			message := &d.socketIOConfig.Messages[i]
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			row := ui.Row().Key(i).Style(style.Align(style.Start), style.Gap(t.Space(uikit.SpaceM)))
			row.Children(func() {
				uikit.Caption(strconv.Itoa(i+1)).
					TextColor(t.TextMuted).Width(t.Space(uikit.SpaceL)).Padding(t.Space(uikit.SpaceM), 0)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Input(&message.Event).Label(locales.SocketIoEventName()).
						Placeholder(locales.EventNameEGEcho()).Font(uikit.FontMono)
					uikit.TextArea(&message.Args).Label(locales.SocketIoArgumentsOf(i + 1)).
						Placeholder("[]").Height(54).Font(uikit.FontMono).
						Grow(1).MinWidth(0)
				})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(uikit.WidthPicker), style.Padding(t.Space(uikit.SpaceM), 0)).Children(func() {
					uikit.Checkbox(&message.WantACK, locales.RequestAck())
				})
				label := locales.RemoveMessage(i + 1)
				if uikit.RowIconButton(label, label, closeIcon).Clicked() {
					remove = i
				}
			})
		}
	})
	if remove >= 0 {
		d.socketIOConfig.Messages = slices.Delete(d.socketIOConfig.Messages, remove, remove+1)
	}
}
