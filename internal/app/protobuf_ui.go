package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// protoInspector owns one off-thread inspection and the local schema registry.
// Changing a flow, side, type or schema cancels the old answer, so a late decode
// can never appear under another request.
type protoInspector struct {
	schema   *protoSchema
	store    string
	name     string
	key      string
	result   protoResult
	answers  chan protoResult
	cancel   context.CancelFunc
	selected int
	query    string
	url      string // the flow the type is being chosen for
	ruleFor  string // the URL whose saved rule was applied
	split    float32
	splitV   float32
	// readerHeight is the reader's viewport as the last frame laid it out:
	// the pane fills it, and scrolls only when its controls and messages
	// need more than it has.
	readerHeight float32
	readerAsked  bool

	// waiting says a poll for the pane's answer is scheduled.
	waiting bool
	// viewID names the view that asked for the read. A pane remade for a
	// measured width cleans up after the new view has started one: only the
	// view still on screen may stop it.
	viewID uint64

	open    bool
	source  string
	roots   string
	problem string
	loading bool
}

type protoImportResult struct {
	schema *protoSchema
	err    error
}

func (p *protoInspector) init(path string) {
	p.store = path
	data, err := readProtoFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		p.schema, err = parseProtoSchema(data)
	}
	if err != nil {
		p.problem = locales.SavedProtobufSchema(err.Error())
	}
}

func (p *protoInspector) stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.answers, p.waiting = nil, nil, false
	p.key = ""
}

// stopView stops the read only while id is still the view showing. A view
// remade with a new width is made before the old one is cleaned up, so the
// old cleanup must not cancel the read the new view started.
func (p *protoInspector) stopView(id uint64) {
	if p.viewID == id {
		p.stop()
	}
}

// inspect starts the read the pane shows, and starts it again when the key
// changes under the same pane: a schema loaded, or a type chosen, while the
// reader is on screen must decode what it now names.
func (p *protoInspector) inspect(a *app, key func() string, read func(context.Context) protoResult) {
	ui.Watch(see(key), func(string, string) {
		p.runInspect(a, key(), read)
	})
}

func (p *protoInspector) runInspect(a *app, key string, read func(context.Context) protoResult) {
	if key != p.key {
		p.stop()
		p.key, p.selected, p.query = key, 0, ""
		p.result = protoResult{}
		ctx, cancel := context.WithCancel(context.Background())
		answers := make(chan protoResult, 1)
		p.cancel, p.answers = cancel, answers
		go guarded(func() {
			result := read(ctx)
			select {
			case answers <- result:
				a.invalidate()
			case <-ctx.Done():
			}
		})
	}
	// The worker asks for a tick when it has the answer; a windowless test
	// asks every 30 ms until it arrives, so a run of builds never waits on a
	// goroutine that has nobody to tell.
	if p.answers != nil {
		p.waitForAnswer()
	}
}

// waitForAnswer takes the answer when it has arrived, or asks for a tick
// later until it has.
func (p *protoInspector) waitForAnswer() {
	if p.answers == nil || p.waiting {
		return
	}
	p.waiting = true
	c := ui.Current()
	var poll func()
	poll = func() {
		if p.answers == nil {
			p.waiting = false
			changed()
			return
		}
		select {
		case p.result = <-p.answers:
			p.answers, p.waiting = nil, false
			changed()
		default:
			c.After(30*time.Millisecond, poll)
		}
	}
	c.After(30*time.Millisecond, poll)
}

// resultKey changes when the pane's answer does, so the list and the reader
// are made again with it. The type field and the search field stay outside:
// they hold the reader's text and must not be made again while they type.
func (p *protoInspector) resultKey(a *app) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%t|%s|%s|", p.key, p.answers != nil, p.query, p.name)
	fmt.Fprintf(&b, "%s|%s|%d", p.result.problem, p.result.typeName, len(p.result.messages))
	for _, i := range filterProtoMessages(a, p.result.messages, p.query, p.key) {
		fmt.Fprintf(&b, "|%d:%d:%t", i, p.result.messages[i].size, p.result.messages[i].compressed)
	}
	return b.String()
}

func (p *protoInspector) view(a *app, f flow, side int) {
	// The read stops with the view that asked for it, rather than the window
	// working out from the inspector's state whether this pane is showing.
	p.viewID++
	viewID := p.viewID
	ui.OnCleanup(func() { p.stopView(viewID) })
	response := side == 0
	p.applyURLRule(a, f.url)
	p.url = f.url
	p.inspect(a, func() string { return fmt.Sprintf("%d:%t:%s:%p", f.id, response, p.name, p.schema) }, func(ctx context.Context) protoResult {
		return inspectProto(ctx, f, response, p.schema, p.name)
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		p.controls(a, p)
		if grpcContentType(f.contentType(response)) {
			t := ui.Untrack(ui.Current().Theme)
			uikit.Meta(grpcStatus(f)).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
		}
		ui.DynamicOn(see(func() string { return p.resultKey(a) }), func(string) { p.resultView(a) })
	})
}

func (p *protoInspector) message(a *app, key string, m messageView) {
	p.schema = a.protobuf.schema
	ui.ScrollView().Label(locales.MessageProtobufReader()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(320)).Children(func() {
			p.applyURLRule(a, p.url)
			p.controls(a, &a.protobuf)
			p.inspect(a, func() string { return fmt.Sprintf("message:%s:%s:%p", key, p.name, p.schema) }, func(ctx context.Context) protoResult {
				return inspectProtoMessage(ctx, m, p.schema, p.name)
			})
			ui.DynamicOn(see(func() string { return p.resultKey(a) }), func(string) { p.resultView(a) })
		})
	})
}

func (p *protoInspector) controls(a *app, registry *protoInspector) {
	t := ui.Untrack(ui.Current().Theme)
	// Keep the type and its schema together; only search wraps in a narrow
	// inspector. Both fields share the surrounding controls' density.
	ui.Row().Style(s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// The tip is on the row, not the combobox: a tip wrapped round the
		// combobox clipped the decoded text below it (paint only, same bounds).
		uikit.Tip(ui.Row().Style(s.Grow(1), s.Basis(280), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			// A loaded schema adds its types to the choices, so the field is
			// made again then; it holds the reader's text otherwise.
			ui.DynamicOn(see(func() string {
				if p.schema == nil {
					return ""
				}
				return strings.Join(p.schema.names, "\x00")
			}), func(names string) {
				options := []string{"Auto"}
				if p.schema != nil {
					options = append(options, p.schema.names...)
				}
				if p.name == "" {
					p.name = "Auto"
				}
				uikit.Combobox(bound(&p.name), options).Label(locales.ProtobufMessageType()).Style(s.Grow(1), s.MinWidth(0))
			})
			uikit.SecondaryButton(locales.Schema()).Style(s.Shrink(0)).OnClick(act(func() {
				registry.open = true
			}))
		}), locales.AutoResolvesHttpGrpcMethods())
		uikit.SearchField(bound(&p.query), locales.SearchProtobufMessages(), locales.SearchMessages2(), false).Style(s.Grow(1), s.Basis(180), s.MinWidth(0))
	})
	ui.Show(seeing(func() bool { return p.url != "" && p.name != "" && p.name != "Auto" }), func() {
		ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
			uikit.SecondaryButton(locales.SaveForThisUrl()).OnClick(act(func() {
				if a.saveProtoTypeRule(p.url, p.name) {
					a.done(locales.SavedProtobufTypeForUrl())
				}
			}))
			ui.Show(seeing(func() bool { return a.protoTypeRuleFor(p.url) != "" }), func() {
				uikit.SecondaryButton(locales.ForgetUrlRule()).OnClick(act(func() {
					a.forgetProtoTypeRule(p.url)
				}))
			})
			uikit.Meta(p.url).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.MaxWidth(320))
		})
	})
}

func (p *protoInspector) resultView(a *app) {
	t := ui.Untrack(ui.Current().Theme)
	if p.answers != nil {
		uikit.Hint(locales.ReadingCompleteRetainedPayload()).Style(s.Padding(t.Space(uikit.SpaceL)))
		return
	}
	if p.result.problem != "" {
		uikit.ErrorText(p.result.problem).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
		if len(p.result.messages) == 0 {
			return
		}
	}
	note := locales.SchemaLess()
	if p.result.typeName != "" {
		note = locales.MessageTypeNamed(p.result.typeName)
	}
	uikit.Tip(uikit.Meta(note).Style(s.SingleLine(true)), note).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
	visible := filterProtoMessages(a, p.result.messages, p.query, p.key)
	uikit.Meta(locales.ProtobufMessages(len(visible), len(p.result.messages))).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
	if len(visible) == 0 {
		note := locales.NoMessageMatches()
		if len(p.result.messages) == 0 && p.result.problem == "" {
			note = locales.NoMessagesInBody()
		}
		uikit.Hint(note).Style(s.Padding(t.Space(uikit.SpaceL)))
		return
	}
	selected := bound(&p.selected)
	list := func() {
		uikit.DataListIndexed(len(visible), func(i int) {
			message := p.result.messages[visible[i]]
			note := fmt.Sprintf("#%d · %s", visible[i]+1, humanBytes(message.size))
			if message.compressed {
				note += " · gzip"
			}
			uikit.Caption(note).Style(s.TextColor(s.Palette.Text), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.SingleLine(true)).
				Label(locales.MessageIndexName(visible[i]+1, humanBytes(message.size)))
		}).Select(selected).Style(s.Grow(1))
	}
	detail := func() {
		// A choice the list no longer has falls back to the last message: the
		// message went away, and the detail says so rather than showing the
		// oldest one.
		ui.DynamicOn(see(func() int {
			i := selected.Get()
			if i < 0 || i >= len(visible) {
				return len(visible) - 1
			}
			return i
		}), func(index int) {
			message := p.result.messages[visible[index]]
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
				detail := locales.MessageIndexName(visible[index]+1, humanBytes(message.size))
				ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Tip(uikit.Meta(detail).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)), detail)
					uikit.IconButton(locales.CopyDecoded(), locales.CopyDecoded(), copyIcon).OnClick(act(func() {
						ui.Current().Clipboard().SetText(message.text)
						a.done(locales.CopiedDecodedProtobufMessage())
					}))
				})
				text := message.text
				if len(text) > maxMessageText {
					text = text[:maxMessageText] + locales.TextPreviewLimited64KiB()
				}
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceL))).Children(func() {
					ui.Column().Style(s.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Children(func() {
						uikit.DataBody(text).Style(s.TextColor(s.Palette.Text))
					})
				})
			})
		})
	}
	// A narrow inspector gives the decoded text the full width: a long field
	// such as "Studio headphones" should not wrap into a second line. Wide
	// panes keep the list beside the reader.
	if a.inspectorWidth() < 560 {
		if p.splitV == 0 {
			p.splitV = 96
		}
		uikit.SplitVertical(bound(&p.splitV), list, detail).Reset(96).Style(s.Grow(1), s.MinHeight(0))
		return
	}
	if p.split == 0 {
		p.split = 180
	}
	uikit.Split(bound(&p.split), list, detail).Reset(180).Style(s.Grow(1), s.MinHeight(0))
}

// Schema loading is explicit and transactional: errors keep the previous
// registry, and only compiled descriptors (not paths to source trees) persist.
func (p *protoInspector) loadSchema(a *app) {
	if p.loading {
		return
	}
	p.loading, p.problem = true, ""
	source, store := strings.TrimSpace(p.source), p.store
	var roots []string
	for line := range strings.SplitSeq(p.roots, "\n") {
		if root := strings.TrimSpace(line); root != "" {
			roots = append(roots, root)
		}
	}
	go guarded(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		schema, data, err := importProtoSchema(ctx, source, roots)
		if err == nil && store != "" {
			err = os.MkdirAll(filepath.Dir(store), 0o700)
			if err == nil {
				var file *os.File
				file, err = os.CreateTemp(filepath.Dir(store), ".protobuf-*")
				if err == nil {
					defer os.Remove(file.Name())
					_, err = file.Write(data)
					err = errors.Join(err, file.Close())
					if err == nil {
						err = os.Rename(file.Name(), store)
					}
				}
			}
		}
		result := protoImportResult{schema: schema, err: err}
		apply := func() {
			p.loading = false
			if result.err != nil {
				p.problem = result.err.Error()
			} else {
				p.stop()
				p.schema, p.name = result.schema, "Auto"
				a.done(locales.LoadedProtobufSchema())
			}
			changed()
		}
		if a.win != nil {
			a.win.Update(apply)
			return
		}
		// A Tester has a window context but no native window: the apply must
		// reach the UI thread there too, or it ticks the graph from a worker.
		if c := a.uiContext.Load(); c != nil {
			c.Post(apply)
			return
		}
		apply()
	})
}

func (p *protoInspector) modal(a *app) {
	open := bound(&p.open)
	t := ui.Untrack(ui.Current().Theme)
	uikit.Modal(open, locales.ProtobufSchema2(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ProtobufSchema2())
			ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1), s.Gap(t.Space(uikit.SpaceXL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Hint(locales.ImportAProtoSourceOr())
				ui.Show(seeing(func() bool { return p.schema != nil }), func() {
					uikit.Meta(see(func() string { return locales.ProtobufLoaded(len(p.schema.names)) }))
				})
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(bound(&p.source)).Placeholder("/path/to/service.proto or descriptors.pb").
						Label(locales.SchemaFile()).Style(s.Grow(1), s.MinWidth(0))
					uikit.SecondaryButton(locales.Browse()).Disabled(see(func() bool { return p.loading })).OnClick(act(func() {
						if a.win == nil {
							return
						}
						go guarded(func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ImportProtobufSchema(), Filters: []mygo.FileFilter{{Name: "Protobuf", Extensions: []string{"proto", "pb", "protoset", "desc"}}}})
							if err == nil && len(paths) > 0 {
								a.win.Update(func() {
									p.source = paths[0]
									changed()
								})
							}
						})
					}))
				})
				uikit.Hint(locales.IncludeRootsOptionalOnePer())
				uikit.TextArea(bound(&p.roots)).Style(s.Height(70), s.Font(uikit.FontMono), s.Radius(uikit.RadiusControl)).Label(locales.ProtobufIncludeRoots())
				ui.Show(seeing(func() bool { return p.problem != "" }), func() {
					uikit.Callout(uikit.CalloutDanger, see(func() string { return p.problem }), nil)
				})
				ui.Show(seeing(func() bool { return p.loading }), func() {
					uikit.Meta(locales.CompilingAndLinkingSchema())
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.ClearSchema()).Disabled(see(func() bool { return p.schema == nil || p.loading })).OnClick(act(func() {
					err := error(nil)
					if p.store != "" {
						err = os.Remove(p.store)
					}
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						p.problem = err.Error()
					} else {
						p.stop()
						p.schema, p.name, p.problem = nil, "Auto", ""
					}
				}))
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() { p.open = false }))
				uikit.PrimaryButton(locales.LoadSchema2()).Disabled(see(func() bool {
					return p.loading || strings.TrimSpace(p.source) == ""
				})).OnClick(act(func() { p.loadSchema(a) }))
			})
		})
	})
}
