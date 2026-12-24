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

// drainSocketIO settles a session's sends and picks the reply target while it
// is still owed: the button and the action both read the settled id.
func (a *app) drainSocketIO() {
	for _, d := range a.documents {
		u := d.socketIOUI
		if d.protocol != "Socket.IO" || u == nil || u.session == nil {
			continue
		}
		s := u.session.snapshot()
		if s.finished {
			d.composeWaiting, d.sendCancel, d.sendCancelling = false, nil, false
		}
		if len(s.owed) > 0 && !slices.Contains(s.owed, u.ackID) {
			u.ackID = s.owed[0]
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
	u.session = openSocketIOSession(a.srv.Addr(), a.srv.CACertificate(), a.certificates, a.requestCookies(), r, in, vars, prepared, cfg, func() { a.workerReady(socketIOReady) })
	u.fuzzyGen++
	u.problem, u.query, u.readerKey, u.reader, u.selected = "", "", "", nil, 0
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
	snapshot := func() socketIOSnapshot { return u.session.snapshot() }
	width := a.editorPaneWidthAt(a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&u.tab, locales.SocketIOEditorTabPrefix(), []string{
			locales.Event(), locales.Attachments(), locales.Connection(), locales.RequestHeadersLabel(), locales.HttpAuth(), locales.Saved(),
		}, width)
		ui.Show(observeValue(func() bool { return u.problem != "" }).Get, func() {
			uikit.ErrorText(observeField(&u.problem).Get).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
		})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			ui.DynamicOn(observeField(&u.tab).Get, func(tab int) {
				switch tab {
				case 0:
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.Input(bindField(&d.socketIOConfig.Event)).Placeholder(locales.EventNameEGEcho()).Label(locales.SocketIoEventName()).
							Style(style.Grow(1), style.MinWidth(0))
						uikit.Checkbox(bindField(&d.socketIOConfig.WantACK), locales.RequestAck())
						a.primaryActionButton("request.socketio-emit", locales.EmitEvent())
					})
					ui.Show(derive(func() bool { return len(snapshot().owed) > 0 }).Get, func() {
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Label(locales.SocketIoAckRequest())
							owed := collectionValues(func() []string { return snapshot().owed })
							ack := following(func() string {
								ids := snapshot().owed
								if slices.Contains(ids, u.ackID) {
									return u.ackID
								}
								if len(ids) > 0 {
									return ids[0]
								}
								return ""
							}, func(id string) { u.ackID = id })
							uikit.Select(ack, owed).Label(locales.SocketIoAckRequest()).Style(style.Width(88)).
								Disabled(derive(func() bool { s := snapshot(); return !s.ready || s.busy }).Get)
							a.actionButton("request.socketio-ack", locales.ReplyAck())
						})
					})
					uikit.Panel().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM))).Children(func() {
						jsonPayloadEditor(d.bodyTextField().editor(locales.SocketIoArgumentsJson(), "json"))
					})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						namespace := cmp.Or(d.socketIOConfig.Namespace, "/")
						uikit.Meta(derive(func() string {
							s := snapshot()
							return locales.SocketIoSessionLine(stateLabel(s.state), namespace)
						}).Get).Style(style.Grow(1), style.SingleLine(true))
						ui.Show(derive(func() bool { return len(snapshot().owed) > 0 }).Get, func() {
							uikit.Meta(derive(func() string { return locales.SocketIoPendingAck(fmt.Sprint(len(snapshot().owed))) }).Get).
								Style(style.SingleLine(true))
						})
					})
				case 1:
					uikit.Tip(uikit.Meta(locales.AttachmentsHelp()), locales.BinaryAttachmentsJsonArrayOf())
					jsonPayload(&d.socketIOConfig.Attachments, &u.attachmentEditor, &u.attachmentsFor, locales.SocketIoAttachmentsJson())
				case 2:
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).
						Disabled(observeField(&d.composeWaiting).Get).Children(func() {
						ui.Form(func() {
							uikit.FormGroup(locales.Handshake(), func() {
								uikit.FormRow(locales.Namespace(), "", "", func() {
									in := uikit.Input(bindField(&d.socketIOConfig.Namespace)).Placeholder(locales.DefaultText()).Label(locales.SocketIoNamespace())
									uikit.Tip(in, locales.SocketIoNamespaceHelp())
								})
								uikit.FormRow(locales.NamespaceAuth(), locales.NamespaceAuthJsonObjectVariables(), "", func() {
									ui.Box().Style(style.Height(180), style.Width(style.Fill)).Children(func() {
										// A form levels a label with its control's first line, and
										// an editor has none it can read: this empty line, which
										// takes no room, stands for it.
										line := uikit.Scaled(uikit.TextBody) * uikit.LineBody
										ui.Box().Style(style.Height(line), style.MarginBottom(-line), style.NoShrink(true))
										jsonPayload(&d.socketIOConfig.Auth, &u.authEditor, &u.authFor, locales.SocketIoNamespaceAuthJson())
									})
								})
							})
						})
					})
				case 3:
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(observeField(&d.composeWaiting).Get).Children(func() { a.headerEditor(d, t) })
				case 4:
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(observeField(&d.composeWaiting).Get).Children(func() { a.authEditor(d, t) })
				case 5:
					a.socketIOSavedEditor(t, d)
				}
			})
		})
	})
}

// sioListEvent is a message with the query that highlights its row: the row
// keeps its key, the message's sequence, and is made anew as the query
// changes.
type sioListEvent struct {
	socketIOEvent
	query string
}

func (a *app) socketIOResponse(t *ui.Theme, d *requestDocument) {
	u := d.socketIOState()
	snapshot := func() socketIOSnapshot { return u.session.snapshot() }
	shown := collectionValues(func() []sioListEvent {
		s := snapshot()
		events, _ := filterSocketIOEvents(a, u, s.events, u.query)
		out := make([]sioListEvent, len(events))
		for i, e := range events {
			out[i] = sioListEvent{e, u.query}
		}
		return out
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Body(locales.SocketIoMessages()).Style(style.Grow(1))
			ui.Show(observeValue(func() bool { return u.session != nil }).Get, func() {
				uikit.Meta(derive(func() string { return stateLabel(snapshot().state) }).Get).Style(style.SingleLine(true))
			})
		})
		ui.Show(observeValue(func() bool { return u.session == nil }).Get, func() {
			uikit.EmptyState(locales.NoSocketIoConnectionYet(), locales.ConnectToEmitAndReceive(), nil)
		}, func() {
			ui.Show(derive(func() bool { return snapshot().problem != "" }).Get, func() {
				uikit.ErrorText(derive(func() string { return snapshot().problem }).Get).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
			})
			ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Input(bindField(&u.query)).Placeholder(locales.SearchEventOrPayload()).Label(locales.SearchSocketIoMessages()).
					Style(style.Grow(1), style.MinWidth(0))
				uikit.Meta(derive(func() string {
					s := snapshot()
					return locales.RetainedPreview2(len(s.events), s.evicted)
				}).Get).Style(style.SingleLine(true))
			})
			ui.Show(derive(func() bool { return len(shown()) == 0 }).Get, func() {
				ui.DynamicOn(derive(func() bool { return strings.TrimSpace(u.query) != "" }).Get, func(searching bool) {
					if searching {
						uikit.EmptyState(locales.NoMatchingSocketIoMessages(), locales.ChangeTheSearchOrWait3(), nil)
					} else {
						uikit.EmptyState(locales.NoSocketIoEventsYet(), locales.EmitOrWaitForTheServer(), nil)
					}
				})
			}, func() {
				// A selected key the list no longer has comes back as none: the
				// event went away, and the detail falls back to the newest one
				// still there rather than the oldest.
				choice := following(func() int {
					events := shown()
					if slices.ContainsFunc(events, func(e sioListEvent) bool { return e.seq == u.selected }) {
						return u.selected
					}
					if len(events) > 0 {
						return events[len(events)-1].seq
					}
					return 0
				}, func(seq int) {
					u.selected = seq
					u.readerKey = ""
				})
				uikit.Split(bindField(&u.split), func() {
					uikit.DataList(shown, func(e sioListEvent) int { return e.seq }, func(e sioListEvent, row ui.ListRow) {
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
						eventRow(direction, payload, fallback, meta, e.query)
					}).Style(style.Grow(1)).Select(choice).
						RowLabel(func(e sioListEvent) string { return fmt.Sprintf("Socket.IO message %d %s", e.seq, e.name) })
				}, func() {
					ui.DynamicOn(choice.Get, func(seq int) {
						var e socketIOEvent
						found := false
						for _, candidate := range ui.Untrack(shown) {
							if candidate.seq == seq {
								e, found = candidate.socketIOEvent, true
								break
							}
						}
						if !found {
							return
						}
						key := fmt.Sprint(e.seq)
						if u.readerKey != key {
							u.readerKey = key
							u.reader = &editor.State{Buffer: editor.NewBuffer(e.text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.SocketIoMessagePayload()}
						}
						ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
							ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
								uikit.Meta(e.direction+" · "+e.name).Style(style.Grow(1), style.SingleLine(true))
								text := e.text
								uikit.SecondaryButton(locales.CopyShownMessage()).OnClick(func() { ui.Current().WriteClipboard(text) })
							})
							if e.note != "" {
								// Attachments and other payload notes describe the
								// message above its editor; Copy keeps only the
								// payload.
								uikit.Meta(e.note).Style(style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true))
							}
							requestCodeEditor(u.reader)
						})
					})
				}).Style(style.Grow(1))
			})
		})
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
func (a *app) socketIOSavedEditor(t *ui.Theme, d *requestDocument) {
	sent := func() []request.SocketIOMessageDoc { return d.socketIOState().session.sentMessages() }
	uikit.Meta(locales.SocketIOSavedMessagesHelp())
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		uikit.SecondaryButton(locales.AddCurrentEvent()).OnClick(act(func() {
			d.socketIOConfig.Messages = append(d.socketIOConfig.Messages, request.SocketIOMessageDoc{
				Event: d.socketIOConfig.Event, Args: d.composeBody,
				Attachments: d.socketIOConfig.Attachments, WantACK: d.socketIOConfig.WantACK,
			})
		}))
		a.actionButton("request.socketio-emit-saved", locales.EmitSaved())
		uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(derive(func() bool { return len(sent()) == 0 }).Get).OnClick(act(func() {
			if sent := sent(); len(sent) > 0 {
				d.socketIOConfig.Messages = slices.Clone(sent)
				a.done(locales.SavedTheSessionMessages(len(sent)))
			}
		}))
		uikit.Meta(derive(func() string { return locales.SavedMessagesCount(len(d.socketIOConfig.Messages)) }).Get)
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.DynamicOn(observeValue(func() int { return len(d.socketIOConfig.Messages) }).Get, func(n int) {
			for i := range n {
				message := &d.socketIOConfig.Messages[i]
				row := ui.Row().Key(i).Style(style.Align(style.Start), style.Gap(t.Space(uikit.SpaceM)))
				row.Children(func() {
					uikit.Caption(strconv.Itoa(i+1)).
						Style(style.TextColor(t.TextMuted), style.Width(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM), 0))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						uikit.Input(bindField(&message.Event)).Placeholder(locales.EventNameEGEcho()).Label(locales.SocketIoEventName()).
							Style(style.Font(uikit.FontMono))
						payloadArea(bindField(&message.Args), locales.SocketIoArgumentsOf(i+1)).Placeholder("[]").
							Style(style.Height(54), style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0), style.Width(style.Fill))
					})
					ui.Box().Style(style.Width(uikit.WidthPicker), style.Padding(t.Space(uikit.SpaceM), 0)).Children(func() {
						uikit.Checkbox(bindField(&message.WantACK), locales.RequestAck())
					})
					label := locales.RemoveMessage(i + 1)
					uikit.RowIconButton(label, label, closeIcon).OnClick(act(func() {
						d.socketIOConfig.Messages = slices.Delete(d.socketIOConfig.Messages, i, i+1)
					}))
				})
			}
		})
	})
}
