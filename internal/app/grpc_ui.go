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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type grpcDocument struct {
	schema                 *protoSchema
	loaded                 bool
	source, roots, problem string
	loading                chan grpcSchemaResult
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
	list                       ui.ListState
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
	g.loading = answers
	source, data := strings.TrimSpace(g.source), d.grpcConfig.Schema
	var roots []string
	for line := range strings.SplitSeq(g.roots, "\n") {
		if root := strings.TrimSpace(line); root != "" {
			roots = append(roots, root)
		}
	}
	go guarded(func() {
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
		a.invalidate()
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
	g.session = openGRPCSession(ctx, cancel, r, in, vars, req, g.schema, method, proxy, tlsConfig, a.invalidate)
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
	width := a.editorPaneWidthAt(&a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&g.tab, locales.GrpcEditorTabPrefix(), []string{
			locales.Message(), locales.Metadata(), locales.Auth(), locales.Schema2(), locales.Checks(), locales.Examples(),
		}, width)
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
			uikit.SettingsGroup(locales.Call(), func() {
				uikit.SettingsRow(locales.Method(), func() ui.Element {
					var methods []string
					if g.schema != nil {
						methods = g.schema.methods
					}
					field := uikit.Combobox(&d.grpcConfig.Method, methods).Label(locales.GrpcMethod()).Placeholder(locales.SelectServiceMethod()).
						Grow(1).MinWidth(0).Disabled(d.composeWaiting || g.loading != nil)
					uikit.Tip(field, locales.GrpcTransportHelp())
					return field
				}, "")
				uikit.SettingsRow(locales.Deadline(), func() ui.Element {
					deadline := strconv.Itoa(cmp.Or(d.grpcConfig.TimeoutSeconds, 30))
					sel := uikit.SelectLabels(&deadline, []string{"10", "30", "60", "300", "3600"},
						func(value string) string { return value + " s" }).Label(locales.GrpcDeadlineSeconds()).Width(uikit.WidthNarrow).
						Height(uikit.HeightControl).Disabled(d.composeWaiting)
					uikit.Tip(sel, locales.CallDeadlineInSecondsCancelling())
					if sel.Changed() {
						d.grpcConfig.TimeoutSeconds, _ = strconv.Atoi(deadline)
					}
					return sel
				}, "")
				if method, err := g.schema.method(d.grpcConfig.Method); err == nil {
					kind := grpcMethodKind(method)
					uikit.Meta(kind + " · " + string(method.Input().FullName()) + " → " + string(method.Output().FullName())).SingleLine()
				}
			})
		})
		if g.problem != "" {
			uikit.ErrorText(g.problem).Padding(0, t.Space(uikit.SpaceL)).MaxHeight(55)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if g.loading != nil {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Meta(locales.LoadingSchema()).Grow(1)
				a.actionButton("request.grpc-cancel-discovery", locales.CancelDiscovery())
			})
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch g.tab {
			case 0:
				if d.composeWaiting {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Spacer().Style(style.Grow(1))
						a.actionButton("request.grpc-send-message", locales.SendMessage())
						a.actionButton("request.grpc-finish", locales.FinishSending())
					})
				}
				if method, err := g.schema.method(d.grpcConfig.Method); err == nil && method.IsStreamingClient() {
					a.grpcSavedMessages(t, d, g)
				}
				authoredText(&d.composeBody, &d.bodyEditor, &d.bodyFor, locales.GrpcRequestJson(), "json")
			case 1:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.headerEditor(d, t) })
			case 2:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.authEditor(d, t) })
			case 3:
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceXS))).Disabled(d.composeWaiting).Children(func() {
					uikit.Meta(locales.ImportProtoDescriptorSetOr())
					uikit.SettingsGroup(locales.Schema2(), func() {
						uikit.SettingsRow(locales.SchemaFile(), func() ui.Element {
							return uikit.Input(&g.source).Label(locales.GrpcSchemaFile()).Placeholder("/path/to/service.proto").Disabled(g.loading != nil)
						}, "")
						uikit.SettingsRowMultiline(locales.IncludeRoots(), func() ui.Element {
							return uikit.TextArea(&g.roots).Label(locales.GrpcIncludeRoots()).Placeholder(locales.IncludeRootsOnePerLine()).Height(50).Disabled(g.loading != nil)
						}, "")
					})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						a.actionButton("request.grpc-import", locales.ImportSchema())
						a.actionButton("request.grpc-reflect", locales.ReflectServices())
					})
					if g.schema != nil {
						n := len(g.schema.methods)
						uikit.Meta(locales.GrpcMethods(n))
					}
				})
			case 4:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.checksEditor(d, t, width) })
			case 5:
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.examplesEditor(d, t) })
			}
		})
	})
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
	s := g.session.snapshot()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			// The tabs scroll rather than clip when the pane is narrow: the
			// response pane's own row does the same.
			uikit.TabStrip(func() {
				uikit.Tabs(&g.responseTab, locales.GrpcResponse(), locales.MessagesTab(), locales.Metadata(), locales.Status())
			}).Grow(1).FillHeight()
			if d.response != nil {
				if uikit.SecondaryButton(locales.SaveAsExample()).Clicked() {
					a.saveExample(d)
				}
			}
			if g.session != nil {
				uikit.Meta(stateLabel(s.state)).SingleLine()
			}
		})
		if g.session == nil {
			uikit.EmptyState(locales.NoGrpcCallYet(), locales.LoadASchemaSelectA(), nil)
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if g.responseTab != 0 {
			text := stateLabel(s.state) + "\n" + s.problem + "\n\n" + s.details
			if g.responseTab == 1 {
				text = locales.GrpcMetadataSections(grpcMetadataText(s.header), grpcMetadataText(s.trailer))
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceL))).Children(func() { uikit.DataBody(text) })
			return
		}
		if s.problem != "" {
			uikit.ErrorText(s.problem).MaxHeight(55).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
		}
		uikit.Meta(locales.RetainedPreviewMethods(len(s.events), s.evicted)).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
		uikit.Split(&g.split, func() {
			g.list.Selected = &g.selected
			g.list.Key = func(i int) any { return s.events[i].seq }
			g.list.Label = func(i int) string { return fmt.Sprintf("gRPC message %d", s.events[i].seq) }
			uikit.DataListIndexed(&g.list, len(s.events), func(i int) {
				e := s.events[i]
				uikit.Caption(locales.GrpcEventLine(e.seq, e.at.Format("15:04:05.000"), e.direction, e.size)).TextColor(t.Text).Padding(t.Space(uikit.SpaceM)).SingleLine()
			}).Grow(1)
		}, func() {
			if len(s.events) == 0 {
				uikit.Hint(locales.WaitingForMessages()).Padding(t.Space(uikit.SpaceL))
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
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(locales.ProtobufJSONDirection(e.direction)).Grow(1)
					uikit.SecondaryButton(locales.CopyShownMessage()).OnClick(func() {
						// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
						c.Services().WriteClipboard(g.reader.Buffer.String())
					})
				})
				if len(e.text) < e.size {
					// The cap describes the payload above its editor; Copy and
					// the editor keep only the bytes that arrived.
					uikit.Meta(strings.TrimSpace(locales.RetainedOfBytes(len(e.text), e.size))).
						Padding(0, t.Space(uikit.SpaceM)).SingleLine()
				}
				requestCodeEditor(g.reader)
			})
		}).Grow(1)
	})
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
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	d.sendCancel = cancel
	g.problem, g.unary = "", true
	go guarded(func() {
		defer cancel()
		got := r.Execute(ctx, srv, in, vars, jar)
		result := requestResult{document: d, environment: env, summary: runSummary(got), outcome: executionOutcome(got), err: got.Err,
			response: got.Response, tests: got.Tests, console: got.Console, varsBefore: vars, vars: got.Vars, writes: got.Writes,
			grpc: grpcSessionFromExecution(got)}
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
		sections = append(sections, "Checks\n"+strings.TrimSpace(checks.String()))
	}
	s.details = strings.Join(sections, "\n\n")
	return s
}

// grpcSavedMessages is a client-streaming or bidirectional call's saved
// request messages, in order: Runner and the CLI replay them, and a session
// can save what it actually sent. The list is stored with the request, so it
// travels through Git and exports like the body.
func (a *app) grpcSavedMessages(t *ui.Theme, d *requestDocument, g *grpcDocument) {
	remove := -1
	sent := g.session.sentMessages()
	uikit.Meta(locales.GrpcSavedMessagesHelp())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		if uikit.SecondaryButton(locales.AddCurrentMessage()).Clicked() {
			d.grpcConfig.Messages = append(d.grpcConfig.Messages, d.composeBody)
		}
		if uikit.SecondaryButton(locales.SaveSentMessages()).Disabled(len(sent) == 0).Clicked() {
			d.grpcConfig.Messages = slices.Clone(sent)
			a.done(locales.SavedTheSessionMessages(len(sent)))
		}
		uikit.Meta(locales.SavedMessagesCount(len(d.grpcConfig.Messages)))
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.MinHeight(0), style.MaxHeight(140), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := range d.grpcConfig.Messages {
			message := &d.grpcConfig.Messages[i]
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			row := ui.Row().Key(i).Style(style.Align(style.Start), style.Gap(t.Space(uikit.SpaceM)))
			row.Children(func() {
				uikit.Caption(strconv.Itoa(i+1)).
					TextColor(t.TextMuted).Width(t.Space(uikit.SpaceL)).Padding(t.Space(uikit.SpaceM), 0)
				uikit.TextArea(message).Label(locales.GrpcMessagePayload()).
					Placeholder("{}").Height(48).Font(uikit.FontMono).
					Grow(1).MinWidth(0)
				label := locales.RemoveMessage(i + 1)
				if uikit.RowIconButton(label, label, closeIcon).Clicked() {
					remove = i
				}
			})
		}
	})
	if remove >= 0 {
		d.grpcConfig.Messages = slices.Delete(d.grpcConfig.Messages, remove, remove+1)
	}
}
