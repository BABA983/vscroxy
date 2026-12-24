package app

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/gorilla/websocket"
)

type websocketWorkbench struct {
	open                                             bool
	url, headers, message, query, direction, problem string
	fuzzyGen                                         uint64 // bumped on reconnect, shared by WS and SSE
	subprotocols, encoding                           string
	session                                          *wsSession
	// document is the draft the session was opened from. Its saved message
	// list is what Send saved replays and what Save sent writes back.
	document   *requestDocument
	saved      []request.WebSocketMessage
	wait       time.Duration
	sendingAll bool
	picked     int
	choice     int
	viewMode   int
	protobuf   protoInspector
	reader     *editor.State
	sending    bool
	// recorded is the session whose summary History already holds.
	recorded *wsSession
}

func (a *app) openSocket() {
	s := &a.socket
	state, _, _ := s.session.snapshot()
	if state == "Not connected" || state == "Disconnected" {
		s.document, s.saved = nil, nil
		if d := a.requestDocument; a.isWebSocket(d) {
			r, err := d.value().Prepare(a.activeVars())
			if err != nil {
				s.problem = err.Error()
			} else {
				s.subprotocols = r.Header.Get("Sec-WebSocket-Protocol")
				r.Header.Del("Sec-WebSocket-Protocol")
				s.url, s.headers, s.message = r.URL, request.HeaderBlock(r.Header), r.Body
			}
		}
	}
	if s.url == "" {
		s.url = "ws://127.0.0.1:8080/socket"
	}
	if s.encoding == "" {
		s.encoding = "Text"
	}
	if s.direction == "" {
		s.direction = "All"
	}
	s.document, s.saved = nil, nil
	if d := a.requestDocument; a.isWebSocket(d) {
		s.document = d
		s.saved, s.wait = slices.Clone(d.wsMessages), d.webSocketConfig().Wait()
	}
	s.open = true
}

// wsListEvent is a message with the query that highlights its row: the row
// keeps its key, the message's sequence, and is made anew as the query
// changes.
type wsListEvent struct {
	wsSessionEvent
	query string
}

func (a *app) socketModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.socket
	size := c.Size()
	snapshot := func() (string, []wsSessionEvent, int) {
		if s.session == nil {
			return "Not connected", nil, 0
		}
		return s.session.snapshot()
	}
	state := func() string { st, _, _ := snapshot(); return st }
	active := func() bool {
		st := state()
		return st == "Connected" || st == "Connecting" || st == "Disconnecting"
	}
	eventFor := func(seq int) (wsSessionEvent, bool) {
		_, events, _ := snapshot()
		for _, e := range events {
			if e.Sequence == seq {
				return e, true
			}
		}
		return wsSessionEvent{}, false
	}
	open := bindField(&s.open)
	// Closing the dialog closes the connection it was watching.
	ui.Watch(open.Get, func(v, prev bool) {
		if prev && !v {
			s.session.disconnect()
			s.protobuf.stop()
			changed()
		}
	})
	connect := func() {
		header := request.ParseHeaderBlock(s.headers)
		if s.subprotocols != "" && header.Get("Sec-WebSocket-Protocol") != "" {
			s.problem = locales.SubprotocolsNotBoth()
			return
		}
		if s.subprotocols != "" {
			header.Set("Sec-WebSocket-Protocol", s.subprotocols)
		}
		s.session = openWSSession(a.srv.Addr(), &request.Prepared{Method: "GET", URL: s.url, Header: header}, a.srv.CACertificate(), a.certificates, a.requestCookies(), a.invalidate)
		s.fuzzyGen++
		s.problem = ""
		s.picked, s.choice = 0, 0
		s.reader = nil
	}
	canConnect := func() bool { return a.srv != nil && a.srv.Running() && request.IsWebSocket(s.url) }
	uikit.Modal(open, derive(func() string { return locales.WebsocketSessionState(stateLabel(state())) }).Get, func() {
		uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 { return size.Get().Height - 100 })).Children(func() {
			uikit.Heading(derive(func() string { return locales.WebsocketSessionState(stateLabel(state())) }).Get).Style(style.TextColor(style.Palette.Text))
			body := uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0))
			room := body.Size()
			body.Children(func() {
				// At least the room there is, so the messages fill a tall window.
				ui.Column().Style(style.MinHeight(func() float32 { return room.Get().Height }), style.Shrink(0), style.Gap(uikit.DialogGap)).Children(func() {
					ui.Show(derive(active).Get, func() {
						// The handshake is fixed while it is open; keep one line for
						// the endpoint instead of three disabled fields, so the
						// messages and the footer keep the dialog's height.
						ui.Form(func() {
							uikit.FormRow(locales.Connection(), "", "", func() {
								uikit.Tip(uikit.Meta(s.url).Style(style.Font(uikit.FontMono), style.SingleLine(true)), s.url)
							})
						})
					}, func() {
						ui.Form(func() {
							uikit.FormGroup(locales.Connection(), func() {
								uikit.FormRow(locales.Url(), "", "", func() {
									in := uikit.Input(bindField(&s.url)).Placeholder("ws://127.0.0.1:8080/socket").Label(locales.WebsocketUrl()).
										Style(style.Font(uikit.FontMono))
									uikit.Tip(in, locales.WebsocketUrlHelp())
								})
								uikit.FormRow(locales.Subprotocols(), "", "", func() {
									in := uikit.Input(bindField(&s.subprotocols)).Placeholder(locales.SubprotocolsInPreferenceOrderE()).Label(locales.WebsocketSubprotocols())
									uikit.Tip(in, locales.WebsocketSubprotocolsHelp())
								})
								uikit.FormRow(locales.Headers(), locales.WebsocketHeadersHelp(), "", func() {
									uikit.TextArea(bindField(&s.headers), locales.WebsocketHandshakeHeaders()).Placeholder("Authorization: Bearer …").
										Style(style.Height(54), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
								})
							})
						})
					})
					ui.Show(observeValue(func() bool { return s.problem != "" }).Get, func() {
						uikit.Callout(uikit.CalloutDanger, observeField(&s.problem).Get, nil)
					})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.Tip(uikit.SecondaryButton(locales.SendSavedMessages()).Disabled(derive(func() bool {
							return state() != "Connected" || len(s.saved) == 0 || s.sendingAll || s.sending
						}).Get), locales.SavedMessagesHelp()).OnClick(act(func() {
							s.sendingAll, s.problem = true, ""
							session, saved, wait := s.session, slices.Clone(s.saved), s.wait
							go guarded(func() {
								err := session.sendAll(saved, wait)
								a.publishProgress(func() {
									s.sendingAll = false
									if err != nil {
										s.problem = err.Error()
									}
									// A worker: the tick is posted to the window.
									a.invalidate()
								})
							})
						}))
						sent := s.session.sentMessages()
						uikit.Tip(uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(len(sent) == 0 || s.document == nil), locales.SavedMessagesHelp()).OnClick(act(func() {
							if sent := s.session.sentMessages(); len(sent) > 0 {
								s.saved = savedWebSocketMessages(sent)
								a.markWebSocketSaved(s.document, s.saved)
								a.done(locales.SavedTheSessionMessages(len(s.saved)))
							}
						}))
						uikit.Meta(derive(func() string { return locales.SavedMessagesCount(len(s.saved)) }).Get)
						ui.Spacer()
						ui.Show(derive(active).Get, func() {
							uikit.SecondaryButton(locales.Disconnect()).OnClick(act(func() { s.session.disconnect() }))
						}, func() {
							uikit.Tip(uikit.PrimaryButton(locales.Connect()).Disabled(derive(func() bool { return !canConnect() }).Get), locales.SocketConnectTip()).
								OnClick(act(connect))
						})
					})
					ui.Show(derive(func() bool {
						_, events, _ := snapshot()
						return active() || len(events) > 0
					}).Get,

						func() {
							ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
								uikit.SelectLabels(bindField(&s.encoding), []string{"Text", "Hex", "Base64"}, optionLabel).Label(locales.WebsocketMessageEncoding()).Style(style.Width(110))
								uikit.Input(bindField(&s.message)).Placeholder(locales.TextHexBytesOrPadded()).Label(locales.WebsocketMessage()).
									Style(style.Grow(1), style.MinWidth(0), style.Font(uikit.FontMono))
								send := uikit.PrimaryButton(locales.SendText()).Disabled(derive(func() bool { return state() != "Connected" || s.sending }).Get)
								send.Label(derive(func() string {
									if s.encoding != "Text" {
										return locales.SendBinary()
									}
									return locales.SendText()
								}).Get).OnClick(act(func() {
									kind, data, err := websocket.TextMessage, []byte(s.message), error(nil)
									switch s.encoding {
									case "Hex":
										kind = websocket.BinaryMessage
										data, err = hex.DecodeString(strings.Join(strings.Fields(s.message), ""))
									case "Base64":
										kind = websocket.BinaryMessage
										data, err = base64.StdEncoding.DecodeString(s.message)
									}
									if err != nil {
										s.problem = locales.InvalidMessageNothingSent(optionLabel(s.encoding))
										return
									}
									s.problem = ""
									s.sending = true
									session := s.session
									go guarded(func() {
										err := session.send(kind, data)
										a.publishProgress(func() {
											s.sending = false
											if err != nil {
												s.problem = err.Error()
											}
											// A worker: the tick is posted to the window.
											a.invalidate()
										})
									})
								}))
							})
							var list *ui.ListElement[wsListEvent, int]
							ui.DynamicOn(derive(func() streamStats {
								_, events, _ := snapshot()
								return wsStats(events)
							}).Get, func(stats streamStats) { streamChart(stats, false) })
							ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
								uikit.Input(bindField(&s.query)).Placeholder(locales.SearchRetainedPayloadsAndEvents()).Label(locales.SearchSessionMessages()).
									Style(style.Grow(1), style.MinWidth(uikit.WidthField))
								uikit.SelectLabels(bindField(&s.direction), directions, optionLabel).Label(locales.SessionDirection()).Style(style.Width(100))
								uikit.Tip(uikit.Meta(derive(func() string {
									_, events, evicted := snapshot()
									return locales.RetainedEvicted(len(events), evicted)
								}).Get), locales.Latest200Events64Kib2())
								uikit.SecondaryButton(locales.LatestMessage()).OnClick(act(func() {
									if list != nil {
										list.ScrollToEnd()
									}
								}))
							})
							ui.Show(derive(func() bool { _, events, _ := snapshot(); return len(events) == 0 }).Get, func() {
								uikit.EmptyState(locales.Connected(), locales.WaitingForMessages(), nil)
							}, func() {
								shown := collectionValues(func() []wsListEvent {
									_, events, _ := snapshot()
									found, _ := filterWSSessionEvents(a, s, events, s.query)
									out := make([]wsListEvent, 0, len(found))
									for _, e := range found {
										// A session opened from the app sets All; one made
										// without a choice shows every direction.
										if s.direction != "" && s.direction != "All" && !(s.direction == e.Direction || s.direction == "Events" && e.Direction == "") {
											continue
										}
										out = append(out, wsListEvent{e, s.query})
									}
									return out
								})
								ui.Row().Style(style.Grow(1), style.Shrink(0), style.Height(200), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Stretch)).Children(func() {
									ui.Box().Style(style.Width(280), style.MinWidth(0), style.Shrink(1), style.MinHeight(0)).Children(func() {
										ui.Show(derive(func() bool { return len(shown()) == 0 }).Get, func() {
											uikit.Hint(locales.NoMatchingWebSocketMessages()).Style(style.Padding(t.Space(uikit.SpaceM)))
										}, func() {
											choice := following(func() int { return s.picked }, func(seq int) {
												s.picked = seq
												s.reader = nil
												s.viewMode = 0
												if e, ok := eventFor(seq); ok && (e.Kind == websocket.BinaryMessage || !utf8.Valid(e.Data)) {
													s.viewMode = 1
												}
											})
											list = uikit.DataList(shown, func(e wsListEvent) int { return e.Sequence }, func(e wsListEvent, row ui.ListRow) {
												direction := eventLifecycle
												switch {
												case e.Failed:
													direction = eventError
												case e.Direction == "In":
													direction = eventIn
												case e.Direction == "Out":
													direction = eventOut
												}
												kind := "Text"
												if e.Kind == websocket.BinaryMessage {
													kind = "Binary"
												}
												fallback := e.Detail
												if fallback == "" {
													fallback = e.Direction
												}
												meta := fmt.Sprintf("#%d · %s", e.Sequence, locales.TimeKindSize(e.At.Format("15:04:05.000"), kind, e.Size))
												eventRow(direction, eventText(e.Data), fallback, meta, e.query)
											}).Style(style.Grow(1), style.MinHeight(0))
											list.Select(choice).RowLabel(func(e wsListEvent) string { return locales.SessionMessageLabel(e.Sequence) })
										})
									})
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
										ui.Show(derive(func() bool { _, ok := eventFor(s.picked); return !ok }).Get, func() {
											uikit.Hint(locales.SelectAMessage())
										}, func() {
											uikit.Segmented(bindField(&s.viewMode), locales.Text(), locales.Hex(), locales.Protobuf()).Label(locales.SessionPayloadFormat())
											ui.DynamicOn(derive(func() wsPayloadKey {
												e, _ := eventFor(s.picked)
												return wsPayloadKey{s.picked, s.viewMode, len(e.Data), e.Size}
											}).Get, func(k wsPayloadKey) {
												e, ok := eventFor(k.seq)
												if !ok || e.Direction == "" {
													s.reader = nil
													return
												}
												if k.mode == 2 {
													s.reader = nil
													s.protobuf.message(a, fmt.Sprintf("socket:%p:%d", s.session, e.Sequence), messageView{data: string(e.Data), size: e.Size})
													return
												}
												text := string(e.Data)
												if k.mode == 1 {
													text = hex.Dump(e.Data)
												}
												if len(e.Data) < e.Size {
													text += fmt.Sprintf("\nRetained %d of %d bytes", len(e.Data), e.Size)
												}
												s.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, Label: locales.SessionPayload()}
												requestCodeEditor(s.reader)
											})
										})
									})
								})
							})
						}, func() {
							uikit.EmptyState(locales.NotConnected(), locales.ConnectToStartAFreshTimeline(), nil)
						})
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.CopyShownPayload()).Disabled(observeValue(func() bool { return s.reader == nil || s.viewMode == 2 }).Get).OnClick(func() {
					if s.reader != nil {
						ui.Current().WriteClipboard(s.reader.Buffer.String())
					}
				})
				uikit.SecondaryButton(locales.DisconnectClose()).Label(derive(func() string {
					if !active() {
						return locales.Close()
					}
					return locales.DisconnectClose()
				}).Get).OnClick(act(func() {
					s.session.disconnect()
					s.open = false
				}))
			})
		})
	})
}

// wsPayloadKey is the message and format whose payload the editor shows: the
// editor is made anew as either changes.
type wsPayloadKey struct {
	seq, mode  int
	data, size int
}

// savedWebSocketMessages turns what a session sent into the request's saved
// list. Binary frames are kept as base64, the encoding that round-trips them.
func savedWebSocketMessages(sent []wsSessionSent) []request.WebSocketMessage {
	messages := make([]request.WebSocketMessage, 0, len(sent))
	for _, message := range sent {
		if message.Kind == websocket.BinaryMessage {
			messages = append(messages, request.WebSocketMessage{Encoding: "Base64", Payload: base64.StdEncoding.EncodeToString(message.Data)})
			continue
		}
		messages = append(messages, request.WebSocketMessage{Payload: string(message.Data)})
	}
	return messages
}

// markWebSocketSaved writes a session's messages into the draft. The Body tab
// shows them and the request's save action stores them; nothing is sent.
func (a *app) markWebSocketSaved(d *requestDocument, messages []request.WebSocketMessage) {
	if d == nil || !slices.Contains(a.documents, d) {
		return
	}
	d.wsMessages = slices.Clone(messages)
	a.invalidate()
}
