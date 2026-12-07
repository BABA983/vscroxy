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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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
	sentAll    chan error
	picked     int
	choice     int
	list       ui.ListState
	viewMode   int
	protobuf   protoInspector
	reader     *editor.State
	sent       chan error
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
	s.document, s.saved = nil, nil
	if d := a.requestDocument; a.isWebSocket(d) {
		s.document = d
		s.saved, s.wait = slices.Clone(d.wsMessages), d.webSocketConfig().Wait()
	}
	s.open = true
}

func (a *app) socketModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.socket
	if !s.open {
		return
	}
	select {
	case err := <-s.sent:
		s.sending = false
		if err != nil {
			s.problem = err.Error()
		}
	case err := <-s.sentAll:
		s.sendingAll = false
		if err != nil {
			s.problem = err.Error()
		}
	default:
	}
	state, events, evicted := s.session.snapshot()
	active := state == "Connected" || state == "Connecting" || state == "Disconnecting"
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, h := c.Size()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if uikit.Modal(&s.open, locales.WebsocketSessionState(stateLabel(state)), func() {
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
			// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
			s.list = ui.ListState{}
			s.reader = nil
		}
		canConnect := a.srv != nil && a.srv.Running() && request.IsWebSocket(s.url)
		uikit.DialogColumn(uikit.DialogLarge).Height(h - 100).Children(func() {
			uikit.DialogTitle(locales.WebsocketSessionState(stateLabel(state)))
			if active {
				// The handshake is fixed while it is open; keep one line for
				// the endpoint instead of three disabled fields, so the
				// messages and the footer keep the dialog's height.
				uikit.SettingsCard("", func() {
					uikit.SettingsCardRow(locales.Connection(), "", func() {
						uikit.Tip(uikit.Meta(s.url).Font(uikit.FontMono).SingleLine(), s.url)
					}, s.url)
				})
			} else {
				uikit.SettingsGroup(locales.Connection(), func() {
					uikit.SettingsRow(locales.Url(), func() ui.Element {
						in := uikit.Input(&s.url).Label(locales.WebsocketUrl()).Placeholder("ws://127.0.0.1:8080/socket").
							Font(uikit.FontMono)
						uikit.Tip(in, locales.WebsocketUrlHelp())
						return in
					}, "")
					uikit.SettingsRow(locales.Subprotocols(), func() ui.Element {
						in := uikit.Input(&s.subprotocols).Label(locales.WebsocketSubprotocols()).
							Placeholder(locales.SubprotocolsInPreferenceOrderE())
						uikit.Tip(in, locales.WebsocketSubprotocolsHelp())
						return in
					}, "")
					uikit.SettingsRowMultiline(locales.Headers(), func() ui.Element {
						return uikit.TextArea(&s.headers).Label(locales.WebsocketHandshakeHeaders()).Placeholder("Authorization: Bearer …").
							Height(54).Font(uikit.FontMono).Radius(uikit.RadiusControl)
					}, locales.WebsocketHeadersHelp())
				})
			}
			if s.problem != "" {
				uikit.Callout(uikit.CalloutDanger, s.problem, nil)
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				if uikit.Tip(uikit.SecondaryButton(locales.SendSavedMessages()).Disabled(state != "Connected" || len(s.saved) == 0 || s.sendingAll || s.sending), locales.SavedMessagesHelp()).Clicked() {
					s.sendingAll, s.problem = true, ""
					s.sentAll = make(chan error, 1)
					session, saved, wait, done := s.session, slices.Clone(s.saved), s.wait, s.sentAll
					go guarded(func() {
						done <- session.sendAll(saved, wait)
						a.invalidate()
					})
				}
				sent := s.session.sentMessages()
				if uikit.Tip(uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(len(sent) == 0 || s.document == nil), locales.SavedMessagesHelp()).Clicked() {
					s.saved = savedWebSocketMessages(sent)
					a.markWebSocketSaved(s.document, s.saved)
					a.done(locales.SavedTheSessionMessages(len(s.saved)))
				}
				uikit.Meta(locales.SavedMessagesCount(len(s.saved)))
				ui.Spacer()
				if active {
					if uikit.SecondaryButton(locales.Disconnect()).Clicked() {
						s.session.disconnect()
					}
				} else {
					b := uikit.Tip(uikit.PrimaryButton(locales.Connect()).Disabled(!canConnect), locales.SocketConnectTip())
					if b.Clicked() {
						connect()
					}
				}
			})
			if active || len(events) > 0 {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					if s.encoding == "" {
						s.encoding = "Text"
					}
					uikit.SelectLabels(&s.encoding, []string{"Text", "Hex", "Base64"}, optionLabel).Label(locales.WebsocketMessageEncoding()).Width(110)
					uikit.Input(&s.message).Label(locales.WebsocketMessage()).Placeholder(locales.TextHexBytesOrPadded()).Grow(1).MinWidth(0).Font(uikit.FontMono)
					label := locales.SendText()
					if s.encoding != "Text" {
						label = locales.SendBinary()
					}
					var send ui.Element
					if state == "Connected" {
						send = uikit.PrimaryButton(label).Disabled(s.sending)
					} else {
						send = uikit.SecondaryButton(label).Disabled(true)
					}
					if send.Clicked() {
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
						} else {
							s.problem = ""
							s.sent = make(chan error, 1)
							s.sending = true
							session, done := s.session, s.sent
							go guarded(func() { done <- session.send(kind, data); a.invalidate() })
						}
					}
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
					uikit.Input(&s.query).Label(locales.SearchSessionMessages()).Placeholder(locales.SearchRetainedPayloadsAndEvents()).Grow(1).MinWidth(uikit.WidthField)
					if s.direction == "" {
						s.direction = "All"
					}
					uikit.SelectLabels(&s.direction, directions, optionLabel).Width(100).Label(locales.SessionDirection())
					retained := uikit.Meta(locales.RetainedEvicted(len(events), evicted))
					uikit.Tip(retained, locales.Latest200Events64Kib2())
					if uikit.SecondaryButton(locales.LatestMessage()).Clicked() {
						s.list.ScrollToEnd()
					}
				})
				if len(events) == 0 {
					uikit.EmptyState(locales.Connected(), locales.WaitingForMessages(), nil)
				} else {
					found, _ := filterWSSessionEvents(a, s, events, s.query)
					var shown []wsSessionEvent
					for _, e := range found {
						if s.direction != "All" && !(s.direction == e.Direction || s.direction == "Events" && e.Direction == "") {
							continue
						}
						shown = append(shown, e)
					}
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Grow(1), style.MinHeight(84), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Stretch)).Children(func() {
						ui.Box().Style(style.Width(280), style.MinWidth(0), style.Shrink(1), style.MinHeight(0)).Children(func() {
							if len(shown) == 0 {
								uikit.Hint(locales.NoMatchingWebSocketMessages()).Padding(t.Space(uikit.SpaceM))
								return
							}
							previous := s.picked
							s.choice = -1
							for i, e := range shown {
								if e.Sequence == s.picked {
									s.choice = i
									break
								}
							}
							s.list.Selected = &s.choice
							s.list.Key = func(i int) any { return shown[i].Sequence }
							s.list.Label = func(i int) string { return locales.SessionMessageLabel(shown[i].Sequence) }
							uikit.DataListIndexed(&s.list, len(shown), func(i int) {
								e := shown[i]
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
								eventRow(direction, eventText(e.Data), fallback, meta, s.query)
							}).Grow(1).MinHeight(0)
							if s.choice >= 0 && s.choice < len(shown) && shown[s.choice].Sequence != previous {
								e := shown[s.choice]
								s.picked = e.Sequence
								s.viewMode = 0
								if e.Kind == websocket.BinaryMessage || !utf8.Valid(e.Data) {
									s.viewMode = 1
								}
								s.reader = &editor.State{Buffer: editor.NewBuffer(e.Detail), ReadOnly: true, NoScrollPastEnd: true, Label: locales.SessionPayload()}
							}
						})
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
							if s.reader == nil {
								uikit.Hint(locales.SelectAMessage())
							} else {
								for _, e := range events {
									if e.Sequence != s.picked || e.Direction == "" {
										continue
									}
									uikit.Segmented(&s.viewMode, locales.Text(), locales.Hex(), locales.Protobuf()).Label(locales.SessionPayloadFormat())
									if s.viewMode == 2 {
										s.protobuf.message(a, fmt.Sprintf("socket:%p:%d", s.session, e.Sequence), messageView{data: string(e.Data), size: e.Size})
										return
									}
									text := string(e.Data)
									if s.viewMode == 1 {
										text = hex.Dump(e.Data)
									}
									if len(e.Data) < e.Size {
										text += fmt.Sprintf("\nRetained %d of %d bytes", len(e.Data), e.Size)
									}
									if s.reader.Buffer.String() != text {
										s.reader.Buffer = editor.NewBuffer(text)
									}
									break
								}
								requestCodeEditor(s.reader)
							}
						})
					})
				}
			} else {
				uikit.EmptyState(locales.NotConnected(), locales.ConnectToStartAFreshTimeline(), nil)
			}
			uikit.DialogFooter().Children(func() {
				if uikit.Tip(uikit.SecondaryButton(locales.CopyShownPayload()).Disabled(s.reader == nil || s.viewMode == 2), locales.CopiesDisplayedTextHexUse()).Clicked() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(s.reader.Buffer.String())
				}
				closeLabel := locales.DisconnectClose()
				if !active {
					closeLabel = locales.Close()
				}
				if uikit.SecondaryButton(closeLabel).Clicked() {
					s.session.disconnect()
					s.open = false
				}
			})
		})
	}).Dismissed() {
		s.session.disconnect()
	}
	if !s.open {
		s.protobuf.stop()
	}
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
