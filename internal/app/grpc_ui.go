package app

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/grpcclient"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type grpcDocument struct {
	schema                 *protoSchema
	loaded                 bool
	source, roots, problem string
	loading                chan grpcSchemaResult
	loadingDone            chan struct{}
	cancelImport           context.CancelFunc
	session                *grpcSession
	// recorded is the session whose summary History already holds.
	recorded *grpcSession
	// unary marks a call running through Execute; its result clears
	// composeWaiting, not an older finished session.
	unary                      bool
	tab, responseTab, selected int
	reader                     *editor.State
	readerKey                  string
	split                      float32
	// event is the message list's chosen event, keyed by its sequence number
	// so the ring dropping older events keeps the reader on the same message.
	event *ui.Signal[int]
}

type grpcSchemaResult struct {
	schema *protoSchema
	data   []byte
	err    error
}

func (d *requestDocument) grpcState() *grpcDocument {
	if d.grpcUI == nil {
		d.grpcUI = &grpcDocument{split: 220}
	}
	return d.grpcUI
}

func (g *grpcDocument) stop() {
	if g.cancelImport != nil {
		g.cancelImport()
	}
	if g.session != nil {
		g.session.stop()
	}
	g.loading = nil
}

func (a *app) drainGRPC() {
	for _, d := range a.documents {
		g := d.grpcUI
		if g == nil {
			continue
		}
		select {
		case result := <-g.loading:
			g.loading, g.cancelImport = nil, nil
			if result.err != nil {
				g.problem = result.err.Error()
			} else {
				g.schema, d.grpcConfig.Schema, g.problem = result.schema, result.data, ""
				if d.grpcConfig.Method == "" && len(g.schema.methods) > 0 {
					d.grpcConfig.Method = g.schema.methods[0]
				}
			}
		default:
		}
		if !g.unary && g.session != nil && g.session.snapshot().finished {
			d.composeWaiting, d.sendCancel, d.sendCancelling = false, nil, false
		}
	}
}

func (a *app) loadGRPCSchema(d *requestDocument, reflect, saved bool) {
	g := d.grpcState()
	if g.loading != nil || d.composeWaiting {
		return
	}
	var prepared *request.Prepared
	if reflect {
		r := d.value().Request
		r.Body = "" // Discovery sends metadata, never a request message.
		var err error
		prepared, err = r.PrepareGRPC(a.sendContext(r), a.activeVars())
		if err != nil {
			g.problem = err.Error()
			return
		}
	}
	var proxy string
	var tlsConfig *tls.Config
	if reflect {
		var configErr error
		proxy, tlsConfig, configErr = a.grpcTLSConfig(prepared.URL)
		if configErr != nil {
			g.problem = configErr.Error()
			return
		}
	}
	g.loaded, g.problem = true, ""
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	g.cancelImport = cancel
	answers := make(chan grpcSchemaResult, 1)
	done := make(chan struct{})
	g.loading, g.loadingDone = answers, done
	source, data := strings.TrimSpace(g.source), d.grpcConfig.Schema
	var roots []string
	for line := range strings.SplitSeq(g.roots, "\n") {
		if root := strings.TrimSpace(line); root != "" {
			roots = append(roots, root)
		}
	}
	go guarded(func() {
		defer close(done)
		defer cancel()
		var schema *protoSchema
		var err error
		switch {
		case reflect:
			conn, dialErr := grpcclient.DialWithTLS(prepared.URL, proxy, tlsConfig)
			err = dialErr
			if err == nil {
				defer conn.Close()
				md, mdErr := grpcclient.Metadata(prepared.Header)
				err = mdErr
				if err == nil {
					data, err = grpcclient.Reflect(ctx, conn, md)
				}
			}
			if err == nil {
				schema, err = parseProtoSchema(data)
			}
		case saved:
			schema, err = parseProtoSchema(data)
		default:
			schema, data, err = importProtoSchema(ctx, source, roots)
		}
		if err == nil {
			err = ctx.Err()
		}
		answers <- grpcSchemaResult{schema: schema, data: data, err: err}
		a.workerReady(grpcReady)
	})
}

func (a *app) grpcTLSConfig(endpoint string) (string, *tls.Config, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", nil, err
	}
	proxy := ""
	var proxyCA []byte
	if a.srv != nil && a.srv.Running() {
		proxy, proxyCA = a.srv.Addr(), a.srv.CACertificate()
	}
	if u.Scheme != "https" {
		return proxy, nil, nil
	}
	config, err := a.certificates.TLSConfig(certs.Address(u), proxyCA, false)
	if err != nil {
		return "", nil, err
	}
	return proxy, config, nil
}

func (a *app) sendGRPC(d *requestDocument) {
	g := d.grpcState()
	if g.loading != nil {
		g.problem = locales.WaitSchemaDiscovery()
		return
	}
	method, err := g.schema.method(d.grpcConfig.Method)
	if err != nil {
		g.problem = err.Error()
		return
	}
	if !method.IsStreamingClient() && !method.IsStreamingServer() {
		a.sendUnaryGRPC(d)
		return
	}
	if d.composePre != "" || d.composePost != "" || d.checks != (request.Checks{}) {
		g.problem = locales.GrpcUnaryOnly()
		return
	}
	r := d.value().Request
	in, vars := a.sendContext(r), a.activeVars()
	req, err := r.PrepareGRPC(in, vars)
	if err != nil {
		g.problem = err.Error()
		return
	}
	seconds := cmp.Or(d.grpcConfig.TimeoutSeconds, 30)
	if seconds < 1 || seconds > 3600 {
		g.problem = locales.SetDeadlineRange()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	proxy, tlsConfig, err := a.grpcTLSConfig(req.URL)
	if err != nil {
		cancel()
		g.problem = err.Error()
		return
	}
	g.session = openGRPCSession(ctx, cancel, r, in, vars, req, g.schema, method, proxy, tlsConfig, func() { a.workerReady(grpcReady) })
	g.session.methodKind, g.session.budget = grpcMethodKind(method), seconds
	g.problem, g.readerKey, g.reader, g.selected = "", "", nil, 0
	d.composeWaiting, d.sendCancel, d.sendCancelling = true, cancel, false
	d.historyPick, d.comparing = 0, false
}

func (a *app) grpcActions(d *requestDocument, editing bool) []action {
	ready := editing && d.protocol == "gRPC"
	var g *grpcDocument
	if ready {
		g = d.grpcState()
	}
	idle := ready && !d.composeWaiting && g.loading == nil
	canWrite := ready && g.session != nil
	if canWrite {
		s := g.session.snapshot()
		canWrite = !s.finished && !s.sending && !s.halfClosed
	}
	return []action{
		do("request.grpc-import", locales.ImportGrpcSchema(), func() { a.loadGRPCSchema(d, false, false) }).when(idle && g.source != "", locales.EnterSchemaFileInTab()),
		do("request.grpc-reflect", locales.ReflectGrpcServices(), func() { a.loadGRPCSchema(d, true, false) }).when(idle, locales.OpenAnIdleGrpcDocument()),
		do("request.grpc-cancel-discovery", locales.CancelGrpcDiscovery(), func() { g.cancelImport() }).when(ready && g.loading != nil, ""),
		do("request.grpc-send-message", locales.SendGrpcMessage(), func() {
			r := g.session.input
			r.Body = d.composeBody
			req, err := r.PrepareGRPC(g.session.scope, g.session.vars)
			if err != nil {
				g.problem = err.Error()
				return
			}
			g.problem = ""
			g.session.write(req.Body, false)
		}).when(canWrite, locales.StartAClientOrBidirectional()),
		do("request.grpc-finish", locales.FinishGrpcSending(), func() { g.session.write("", true) }).when(canWrite, locales.StartAClientOrBidirectional()),
	}
}

func (a *app) grpcEditor(t *ui.Theme, d *requestDocument) {
	g := d.grpcState()
	if !g.loaded {
		g.loaded = true
		if len(d.grpcConfig.Schema) > 0 {
			a.loadGRPCSchema(d, false, true)
		}
	}
	width := a.editorPaneWidthAt(a.editorReqPane, draftPercent)
	tab := bindField(&g.tab)
	waiting := observeField(&d.composeWaiting).Get
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		grpcTabRow(tab, locales.GrpcEditorTabPrefix(), []string{
			locales.Message(), locales.Metadata(), locales.Auth(), locales.Schema2(), locales.Checks(), locales.Examples(),
		}, width)
		uikit.FillScroll(ui.ScrollView(), 0, func() {
			ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
				ui.Form(func() {
					uikit.FormGroup(locales.Call(), func() {
						uikit.FormRow(locales.Method(), "", "", func() {
							field := uikit.Combobox(bindField(&d.grpcConfig.Method), collectionValues(func() []string {
								if g := d.grpcState(); g.schema != nil {
									return g.schema.methods
								}
								return nil
							}))
							field.Placeholder(locales.SelectServiceMethod()).Label(locales.GrpcMethod())
							field.Style(style.Grow(1), style.MinWidth(0)).Disabled(derive(func() bool {
								g := d.grpcState()
								return d.composeWaiting || g.loading != nil
							}).Get)
							uikit.Tip(field.Element, locales.GrpcTransportHelp())
						})
						uikit.FormRow(locales.Deadline(), "", "", func() {
							seconds := ui.NewSignal(cmp.Or(d.grpcConfig.TimeoutSeconds, 30))
							ui.Watch(seconds.Get, func(v, _ int) {
								if s := cmp.Or(v, 30); d.grpcConfig.TimeoutSeconds != s {
									d.grpcConfig.TimeoutSeconds = s
									changed()
								}
							})
							sel := uikit.SelectLabels(uiLabelOf(seconds), []string{"10", "30", "60", "300", "3600"},
								func(value string) string { return value + " s" })
							sel.Label(locales.GrpcDeadlineSeconds()).Style(style.Width(uikit.WidthNarrow), style.Height(uikit.HeightControl)).
								Disabled(waiting)
							uikit.Tip(sel, locales.CallDeadlineInSecondsCancelling())
						})
						ui.Show(derive(func() bool {
							_, err := d.grpcState().schema.method(d.grpcConfig.Method)
							return err == nil
						}),

							func() {
								uikit.Meta(derive(func() string {
									g := d.grpcState()
									method, err := g.schema.method(d.grpcConfig.Method)
									if err != nil {
										return ""
									}
									return grpcMethodKind(method) + " · " + string(method.Input().FullName()) + " → " + string(method.Output().FullName())
								}).Get).Style(style.SingleLine(true))
							})
					})
				})
			})
			ui.Show(observeValue(func() bool { return g.problem != "" }), func() {
				uikit.ErrorText(derive(func() string { return d.grpcState().problem }).Get).
					Style(style.Padding(0, t.Space(uikit.SpaceL)), style.MaxHeight(55))
			})
			ui.Show(observeValue(func() bool { return g.loading != nil }), func() {
				ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(locales.LoadingSchema()).Style(style.Grow(1))
					a.actionButton("request.grpc-cancel-discovery", locales.CancelDiscovery())
				})
			})
			ui.Column().Style(style.Grow(1), style.Shrink(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				ui.DynamicOn(tab.Get, func(tab int) {
					switch tab {
					case 0:
						// A running call adds the message row: the waiting state
						// changes while the editor stays, so it is a binding, not
						// a read made once when the tab was made.
						ui.Show(observeField(&d.composeWaiting).Get, func() {
							ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
								ui.Spacer().Style(style.Grow(1))
								a.actionButton("request.grpc-send-message", locales.SendMessage())
								a.actionButton("request.grpc-finish", locales.FinishSending())
							})
						})
						if method, err := g.schema.method(d.grpcConfig.Method); err == nil && method.IsStreamingClient() {
							a.grpcSavedMessages(t, d, g)
						}
						ui.Column().Style(uikit.FillHeight(fillTextHeight), style.Width(style.Fill)).Children(func() { jsonPayloadEditor(d.bodyTextField().editor(locales.GrpcRequestJson(), "json")) })
					case 1:
						ui.Column().Style(style.Width(style.Fill), uikit.FillHeight(fillListHeight)).Disabled(waiting).Children(func() { a.headerEditor(d, t) })
					case 2:
						ui.Column().Style(style.Width(style.Fill), uikit.FillHeight(fillListHeight)).Disabled(waiting).Children(func() { a.authEditor(d, t) })
					case 3:
						ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Disabled(waiting).Children(func() {
							uikit.Meta(locales.ImportProtoDescriptorSetOr())
							ui.Form(func() {
								uikit.FormGroup(locales.Schema2(), func() {
									uikit.FormRow(locales.SchemaFile(), "", "", func() {
										field := uikit.Input(bindField(&g.source)).Placeholder("/path/to/service.proto").Label(locales.GrpcSchemaFile())
										field.Disabled(derive(func() bool { return d.grpcState().loading != nil }).Get)
									})
									uikit.FormRow(locales.IncludeRoots(), "", "", func() {
										area := uikit.TextArea(bindField(&g.roots), locales.GrpcIncludeRoots()).Placeholder(locales.IncludeRootsOnePerLine())
										area.Style(style.Height(50)).Disabled(derive(func() bool { return d.grpcState().loading != nil }).Get)
									})
								})
							})
							ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
								a.actionButton("request.grpc-import", locales.ImportSchema())
								a.actionButton("request.grpc-reflect", locales.ReflectServices())
							})
							ui.Show(derive(func() bool {
								g := d.grpcState()
								return g.schema != nil
							}),

								func() {
									uikit.Meta(derive(func() string {
										if g := d.grpcState(); g.schema != nil {
											return locales.GrpcMethods(len(g.schema.methods))
										}
										return ""
									}).Get)
								})
						})
					case 4:
						ui.Column().Style(style.Width(style.Fill), uikit.FillHeight(fillListHeight)).Disabled(waiting).Children(func() { a.checksEditor(d, t) })
					case 5:
						ui.Column().Style(style.Width(style.Fill), uikit.FillHeight(fillListHeight)).Disabled(waiting).Children(func() { a.examplesEditor(d, t) })
					}
				})
			})
		})
	})
}

// grpcTabRow is the editor's tab row: the tabs while they fit the pane, and
// a picker naming the chosen one when they do not.
func grpcTabRow(selected *ui.Signal[int], prefix string, labels []string, width float32) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	fit := width <= 0 || paneTabsWidth(labels, nil, nil, true)+2*t.Space(uikit.SpaceL) <= width
	start := t.Space(uikit.SpaceS)
	if !fit {
		start = t.Space(uikit.SpaceXS)
	}
	ui.Row().Style(style.Height(uikit.HeightPageRow), style.NoShrink(true), style.Padding(0, uikit.PanelPadding, 0, start), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		if fit {
			uikit.Tabs(selected, prefix, labels...).Style(style.Grow(1))
			return
		}
		ui.Column().Style(style.Grow(1)).Children(func() {
			uikit.ToolbarSelect(derive(func() string {
				return labels[max(0, min(selected.Get(), len(labels)-1))]
			}).Get,

				func(m *ui.Menu) {
					for i, label := range labels {
						m.Item(label).Radio(selected.Peek() == i).OnClick(func() { selected.Set(i) })
					}
				}).Label(prefix)
		})
	})
}

// uiLabelOf is the text a number field's picker shows: the number as typed,
// which the picker's own signal follows as the app writes it.
func uiLabelOf(v *ui.Signal[int]) *ui.Signal[string] {
	label := ui.NewSignal(strconv.Itoa(v.Peek()))
	ui.Watch(v.Get, func(n, _ int) {
		if text := strconv.Itoa(n); text != label.Peek() {
			label.Set(text)
		}
	})
	ui.Watch(label.Get, func(text, _ string) {
		if n, err := strconv.Atoi(text); err == nil && n != v.Peek() {
			v.Set(n)
		}
	})
	return label
}

func grpcMethodKind(m protoreflect.MethodDescriptor) string {
	switch {
	case m.IsStreamingClient() && m.IsStreamingServer():
		return locales.BidirectionalStream()
	case m.IsStreamingClient():
		return locales.ClientStream()
	case m.IsStreamingServer():
		return locales.ServerStream()
	default:
		return locales.Unary()
	}
}

func grpcMetadataText(md metadata.MD) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(md)) {
		for _, value := range md[key] {
			if strings.HasSuffix(key, "-bin") {
				value = base64.StdEncoding.EncodeToString([]byte(value))
			}
			fmt.Fprintf(&b, "%s: %s\n", key, value)
		}
	}
	return b.String()
}

func (a *app) grpcResponse(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	g := d.grpcState()
	tab := bindField(&g.responseTab)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Height(uikit.HeightPageRow), style.NoShrink(true), style.Padding(0, uikit.PanelPadding, 0, t.Space(uikit.SpaceS)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			// The tabs scroll rather than clip when the pane is narrow: the
			// response pane's own row does the same.
			uikit.TabStrip(func() {
				uikit.Tabs(tab, locales.GrpcResponse(), locales.MessagesTab(), locales.Metadata(), locales.Status())
			}).Style(style.Grow(1), style.Height(style.Fill))
			if d.response != nil {
				uikit.SecondaryButton(locales.SaveAsExample()).OnClick(act(func() {
					a.saveExample(d)
				}))
			}
			ui.Show(derive(func() bool { return d.grpcState().session != nil }), func() {
				uikit.Meta(derive(func() string { return stateLabel(d.grpcState().session.snapshot().state) }).Get).Style(style.SingleLine(true))
			})
		})
		ui.Show(derive(func() bool { return d.grpcState().session == nil }), func() {
			uikit.EmptyState(locales.NoGrpcCallYet(), locales.LoadASchemaSelectA(), nil)
		}, func() {
			// A new tab, a new message or a new session is a new pane; the
			// reader keeps its own state across ticks.
			ui.DynamicOn(derive(func() string {
				g := d.grpcState()
				s := g.session.snapshot()
				return fmt.Sprintf("%p|%d|%d|%d|%s|%t|%d", g.session, g.responseTab, g.selected, len(s.events), s.state, s.finished, len(s.header))
			}).Get, func(string) {
				g := d.grpcState()
				s := g.session.snapshot()
				if g.responseTab != 0 {
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceL))).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
							if g.responseTab == 1 {
								uikit.Hint(locales.RpcMetadata())
								uikit.DataBody(locales.GrpcMetadataSections(grpcMetadataText(s.header), grpcMetadataText(s.trailer)))
								return
							}
							uikit.DataBody(stateLabel(s.state) + "\n" + s.problem + "\n\n" + s.details)
							if g.session.budget > 0 {
								uikit.Body(fmt.Sprintf("%s · %s %d s", g.session.methodKind, locales.Deadline(), g.session.budget))
								uikit.Hint(locales.RpcBudget())
								uikit.Hint(locales.RpcShape())
								uikit.Hint(locales.RpcSessionSizes())
							}
						})
					})
					return
				}
				ui.Show(derive(func() bool { return d.grpcState().session.snapshot().problem != "" }), func() {
					uikit.ErrorText(derive(func() string { return d.grpcState().session.snapshot().problem }).Get).
						Style(style.MaxHeight(55), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
				})
				uikit.Meta("JSON · " + locales.RetainedPreviewMethods(len(s.events), s.evicted)).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
				events := collectionValues(func() []grpcEvent { return d.grpcState().session.snapshot().events })
				sel := g.eventSelection()
				uikit.Split(bindField(&g.split), func() {
					uikit.DataList(events, func(e grpcEvent) int { return e.seq }, func(e grpcEvent, r ui.ListRow) {
						uikit.Caption(locales.GrpcEventLine(e.seq, e.at.Format("15:04:05.000"), e.direction, e.size)).Style(style.TextColor(style.Palette.Text), style.Padding(t.Space(uikit.SpaceM)), style.SingleLine(true))
					}).Select(sel).Style(style.Grow(1))
				}, func() {
					if len(s.events) == 0 {
						uikit.Hint(locales.WaitingForMessages()).Style(style.Padding(t.Space(uikit.SpaceL)))
						return
					}
					// The list maps a selected key it no longer has to -1: the event
					// went away with the ring, and the detail says so rather than
					// jumping to the oldest one left.
					settleEvent(&g.selected, len(s.events))
					e := s.events[g.selected]
					key := fmt.Sprint(e.seq)
					if g.readerKey != key {
						text := e.text
						g.readerKey = key
						g.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.GrpcMessagePayload()}
					}
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
						ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))).Children(func() {
							uikit.Meta(locales.ProtobufJSONDirection(e.direction)).Style(style.Grow(1))
							uikit.SecondaryButton(locales.CopyShownMessage()).OnClick(func() {
								c.Clipboard().SetText(g.reader.Buffer.String())
							})
						})
						if len(e.text) < e.size {
							// The cap describes the payload above its editor; Copy and
							// the editor keep only the bytes that arrived.
							uikit.Meta(strings.TrimSpace(locales.RetainedOfBytes(len(e.text), e.size))).
								Style(style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true))
						}
						requestCodeEditor(g.reader)
					})
				}).Style(style.Grow(1))
				ui.Watch(sel.Get, func(seq, _ int) {
					if i := slices.IndexFunc(d.grpcState().session.snapshot().events, func(e grpcEvent) bool { return e.seq == seq }); i >= 0 && i != g.selected {
						g.selected = i
						changed()
					}
				})
			})
		})
	})
}

// eventSelection is the message list's choice, keyed by sequence number; it
// is made on first use and follows the ring as it drops old events.
func (g *grpcDocument) eventSelection() *ui.Signal[int] {
	if g.event == nil {
		g.event = ui.NewSignal(uiSeq(g))
	}
	return g.event
}

// uiSeq is the sequence number of the chosen event, or 0 when there is none.
func uiSeq(g *grpcDocument) int {
	if g.session == nil {
		return 0
	}
	events := g.session.snapshot().events
	if g.selected < 0 || g.selected >= len(events) {
		return 0
	}
	return events[g.selected].seq
}

// sendUnaryGRPC runs a unary method through Execute, so scripts, Checks,
// examples and the Runner all share one call path. The result is shown in the
// same Messages/Metadata/Status panes the streaming client uses.
func (a *app) sendUnaryGRPC(d *requestDocument) {
	g := d.grpcState()
	seconds := cmp.Or(d.grpcConfig.TimeoutSeconds, 30)
	if seconds < 1 || seconds > 3600 {
		g.problem = locales.SetDeadlineRange()
		return
	}
	d.composeTests, d.composeReplies, d.console, d.composeExchanges = nil, nil, nil, nil
	a.clearSendProblemMarkers(d)
	d.composeWaiting, d.composeResult, d.sendOutcome = true, locales.Sending(), ""
	d.sendFailure = nil
	r, env, vars, srv, jar := d.draft(), a.activeEnv, a.activeVars(), a.srv, a.requestCookies()
	in := a.sendContext(r.Request)
	d.sent, d.sentAt, d.sentSet = r, time.Now(), true
	runKey := uuid.New().String()
	d.sentRun = runKey
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	done := make(chan struct{})
	d.sendCancel, d.sendDone = cancel, done
	g.problem, g.unary = "", true
	go guarded(func() {
		defer close(done)
		defer cancel()
		got := r.Execute(ctx, srv, in, vars, jar)
		result := requestResult{document: d, run: runKey, environment: env, summary: runSummary(got), outcome: executionOutcome(got), err: got.Err,
			response: got.Response, tests: got.Tests, console: got.Console, varsBefore: vars, vars: got.Vars, writes: got.Writes,
			grpc: grpcSessionFromExecution(got)}
		result.grpc.methodKind, result.grpc.budget = locales.Unary(), seconds
		a.mu.Lock()
		a.requestResults = append(a.requestResults, result)
		a.mu.Unlock()
		a.invalidate()
	})
}

// grpcSessionFromExecution turns a unary Execution into the session snapshot
// the gRPC panes draw: the sent message, the reply, metadata, status details
// and Checks.
func grpcSessionFromExecution(got request.Execution) *grpcSession {
	s := &grpcSession{finished: true, state: "gRPC failed"}
	if got.GRPC != nil {
		s.state = "gRPC " + got.GRPC.Code.String()
		s.header, s.trailer = got.GRPC.Header, got.GRPC.Trailer
	}
	if got.Response != nil {
		at := time.Now()
		if body := got.Response.RequestBody; body != "" {
			s.events = append(s.events, grpcEvent{seq: 1, at: at, direction: "Out", text: body, size: len(body)})
		}
		if body := got.Response.ResponseBody; body != "" {
			s.events = append(s.events, grpcEvent{seq: len(s.events) + 1, at: at, direction: "In", text: body, size: len(body)})
		}
		s.seq = len(s.events)
	}
	if got.Err != nil {
		s.problem = got.Err.Error()
	}
	var sections []string
	if got.GRPC != nil && got.GRPC.Details != "" {
		sections = append(sections, got.GRPC.Details)
	}
	if len(got.Tests) > 0 {
		var checks strings.Builder
		for _, test := range got.Tests {
			status := "PASS"
			if !test.Pass {
				status = "FAIL"
			}
			fmt.Fprintf(&checks, "%s %s\n", status, test.Name)
		}
		sections = append(sections, locales.Checks()+"\n"+strings.TrimSpace(checks.String()))
	}
	s.details = strings.Join(sections, "\n\n")
	return s
}

// grpcSavedMessages is a client-streaming or bidirectional call's saved
// request messages, in order: Runner and the CLI replay them, and a session
// can save what it actually sent. The list is stored with the request, so it
// travels through Git and exports like the body.
func (a *app) grpcSavedMessages(t *ui.Theme, d *requestDocument, g *grpcDocument) {
	sent := g.session.sentMessages()
	uikit.Meta(locales.GrpcSavedMessagesHelp())
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		uikit.SecondaryButton(locales.AddCurrentMessage()).OnClick(act(func() {
			d.grpcConfig.Messages = append(d.grpcConfig.Messages, d.composeBody)
		}))
		uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(derive(func() bool {
			return len(d.grpcState().session.sentMessages()) == 0
		}).Get).OnClick(act(func() {
			sent := d.grpcState().session.sentMessages()
			d.grpcConfig.Messages = slices.Clone(sent)
			a.done(locales.SavedTheSessionMessages(len(sent)))
		}))
		uikit.Meta(derive(func() string { return locales.SavedMessagesCount(len(d.grpcConfig.Messages)) }).Get)
	})
	_ = sent
	ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.MinHeight(0), style.MaxHeight(140), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		messages := collectionValues(func() []int {
			indices := make([]int, len(d.grpcConfig.Messages))
			for i := range indices {
				indices[i] = i
			}
			return indices
		})
		ui.For(messages, func(i int) int { return i }, func(i int) {
			message := ui.NewSignal(grpcMessageAt(d, i))
			ui.Watch(message.Get, func(v, _ string) {
				if i < len(d.grpcConfig.Messages) && d.grpcConfig.Messages[i] != v {
					d.grpcConfig.Messages[i] = v
					changed()
				}
			})
			ui.Watch(derive(func() string { return grpcMessageAt(d, i) }).Get, func(v, _ string) {
				if v != message.Peek() {
					message.Set(v)
				}
			})
			row := ui.Row().Key(i).Style(style.Align(style.Start), style.Gap(t.Space(uikit.SpaceM)))
			row.Children(func() {
				uikit.Caption(strconv.Itoa(i+1)).Style(style.TextColor(style.Palette.TextMuted), style.Width(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM), 0))
				area := payloadArea(message, locales.GrpcMessagePayload()).Placeholder("{}")
				area.Style(style.Height(48), style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0))
				label := locales.RemoveMessage(i + 1)
				uikit.RowIconButton(label, label, closeIcon).OnClick(act(func() {
					if i < len(d.grpcConfig.Messages) {
						d.grpcConfig.Messages = slices.Delete(d.grpcConfig.Messages, i, i+1)
					}
				}))
			})
		})
	})
}

// grpcMessageAt is the saved message at index i, or "" once it is gone.
func grpcMessageAt(d *requestDocument, i int) string {
	if i < 0 || i >= len(d.grpcConfig.Messages) {
		return ""
	}
	return d.grpcConfig.Messages[i]
}
