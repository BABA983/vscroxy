package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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
	list     ui.ListState
	split    float32
	splitV   float32
	// readerHeight is the reader's viewport as the last frame laid it out:
	// the pane fills it, and scrolls only when its controls and messages
	// need more than it has.
	readerHeight float32
	readerAsked  bool

	open    bool
	source  string
	roots   string
	problem string
	loading bool
	imports chan protoImportResult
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
	p.cancel, p.answers = nil, nil
	p.key = ""
}

func (p *protoInspector) inspect(a *app, key string, read func(context.Context) protoResult) {
	c := ui.Current()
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
	if p.answers != nil {
		// The worker asks for a frame when it has the answer, but that needs a
		// window: without one, as in a test, the pane asks again while the read
		// is outstanding, and stops once the answer is in.
		select {
		case p.result = <-p.answers:
			p.answers = nil
		default:
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(50 * time.Millisecond)
		}
	}
}

func (p *protoInspector) view(a *app, f flow, side int) {
	// The read stops with the view that asked for it, rather than the window
	// working out from the inspector's state whether this pane is showing.
	c := ui.Current()
	// TODO(mygo 1.0): OnUnmount is gone: call ui.OnCleanup(fn) in the component
	defer ui.Column().OnUnmount(p.stop)
	response := side == 0
	p.applyURLRule(a, f.url)
	p.url = f.url
	p.controls(a, p)
	schema, name := p.schema, p.name
	p.inspect(a, fmt.Sprintf("%d:%t:%s:%p", f.id, response, name, schema), func(ctx context.Context) protoResult {
		return inspectProto(ctx, f, response, schema, name)
	})
	if grpcContentType(f.contentType(response)) {
		uikit.Meta(grpcStatus(f)).Padding(0, c.Theme().Space(uikit.SpaceL), c.Theme().Space(uikit.SpaceM), c.Theme().Space(uikit.SpaceL))
	}
	p.resultView(a)
}

func (p *protoInspector) message(a *app, key string, m messageView) {
	p.schema = a.protobuf.schema
	ui.ScrollView().Label(locales.MessageProtobufReader()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(320)).Children(func() {
			p.applyURLRule(a, p.url)
			p.controls(a, &a.protobuf)
			schema, name := p.schema, p.name
			p.inspect(a, fmt.Sprintf("message:%s:%s:%p", key, name, schema), func(ctx context.Context) protoResult {
				return inspectProtoMessage(ctx, m, schema, name)
			})
			p.resultView(a)
		})
	})
}

func (p *protoInspector) controls(a *app, registry *protoInspector) {
	c := ui.Current()
	t := c.Theme()
	// Keep the type and its schema together; only search wraps in a narrow
	// inspector. Both fields share the surrounding controls' density.
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// The tip is on the row, not the combobox: a tip wrapped round the
		// combobox clipped the decoded text below it (paint only, same bounds).
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		uikit.Tip(ui.Row().Style(s.Grow(1), s.Basis(280), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			options := []string{"Auto"}
			if p.schema != nil {
				options = append(options, p.schema.names...)
			}
			if p.name == "" {
				p.name = "Auto"
			}
			uikit.Combobox(&p.name, options).Label(locales.ProtobufMessageType()).Grow(1).MinWidth(0)
			if uikit.SecondaryButton(locales.Schema()).Shrink(0).Clicked() {
				registry.open = true
			}
		}), locales.AutoResolvesHttpGrpcMethods())
		uikit.SearchField(&p.query, locales.SearchProtobufMessages(), locales.SearchMessages2(), false).Grow(1).Basis(180).MinWidth(0)
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if p.url != "" && p.name != "" && p.name != "Auto" {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
			if uikit.SecondaryButton(locales.SaveForThisUrl()).Clicked() && a.saveProtoTypeRule(p.url, p.name) {
				a.done(locales.SavedProtobufTypeForUrl())
			}
			if a.protoTypeRuleFor(p.url) != "" {
				if uikit.SecondaryButton(locales.ForgetUrlRule()).Clicked() {
					a.forgetProtoTypeRule(p.url)
				}
			}
			uikit.Meta(p.url).Font(uikit.FontMono).SingleLine().MaxWidth(320)
		})
	}
}

func (p *protoInspector) resultView(a *app) {
	c := ui.Current()
	t := c.Theme()
	if p.answers != nil {
		uikit.Hint(locales.ReadingCompleteRetainedPayload()).Padding(t.Space(uikit.SpaceL))
		return
	}
	if p.result.problem != "" {
		uikit.ErrorText(p.result.problem).Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))
		if len(p.result.messages) == 0 {
			return
		}
	}
	note := locales.SchemaLess()
	if p.result.typeName != "" {
		note = locales.MessageTypeNamed(p.result.typeName)
	}
	uikit.Tip(uikit.Meta(note).SingleLine(), note).Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))
	visible := filterProtoMessages(a, p.result.messages, p.query, p.key)
	uikit.Meta(locales.ProtobufMessages(len(visible), len(p.result.messages))).Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))
	if len(visible) == 0 {
		note := locales.NoMessageMatches()
		if len(p.result.messages) == 0 && p.result.problem == "" {
			note = locales.NoMessagesInBody()
		}
		uikit.Hint(note).Padding(t.Space(uikit.SpaceL))
		return
	}
	if p.selected >= len(visible) {
		p.selected = len(visible) - 1
	}
	list := func() {
		p.list.Selected = &p.selected
		p.list.Key = func(i int) any { return visible[i] }
		p.list.Label = func(i int) string { return fmt.Sprintf("Message %d", visible[i]+1) }
		uikit.DataListIndexed(&p.list, len(visible), func(i int) {
			message := p.result.messages[visible[i]]
			note := fmt.Sprintf("#%d · %s", visible[i]+1, humanBytes(message.size))
			if message.compressed {
				note += " · gzip"
			}
			uikit.Caption(note).TextColor(s.Palette.Text).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)).SingleLine()
		}).Grow(1)
	}
	detail := func() {
		// List maps a selected key it no longer has to -1: the message went
		// away, and the detail says so rather than showing the oldest one.
		settleEvent(&p.selected, len(visible))
		message := p.result.messages[visible[p.selected]]
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			detail := locales.MessageIndexName(visible[p.selected]+1, humanBytes(message.size))
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Tip(uikit.Meta(detail).Grow(1).MinWidth(0).SingleLine(), detail)
				if uikit.IconButton(locales.CopyDecoded(), locales.CopyDecoded(), copyIcon).Clicked() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(message.text)
					a.done(locales.CopiedDecodedProtobufMessage())
				}
			})
			text := message.text
			if len(text) > maxMessageText {
				text = text[:maxMessageText] + locales.TextPreviewLimited64KiB()
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceL))).Children(func() {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Children(func() {
					uikit.DataBody(text).TextColor(s.Palette.Text)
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
		uikit.SplitVertical(&p.splitV, list, detail).SplitReset(96).Grow(1).MinHeight(0)
		return
	}
	if p.split == 0 {
		p.split = 180
	}
	uikit.Split(&p.split, list, detail).SplitReset(180).Grow(1).MinHeight(0)
}

// Schema loading is explicit and transactional: errors keep the previous
// registry, and only compiled descriptors (not paths to source trees) persist.
func (p *protoInspector) loadSchema(a *app) {
	if p.loading {
		return
	}
	p.loading, p.problem = true, ""
	p.imports = make(chan protoImportResult, 1)
	answers, source, store := p.imports, strings.TrimSpace(p.source), p.store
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
		answers <- protoImportResult{schema: schema, err: err}
		a.invalidate()
	})
}

func (p *protoInspector) modal(a *app) {
	c := ui.Current()
	if p.loading {
		select {
		case result := <-p.imports:
			p.loading, p.imports = false, nil
			if result.err != nil {
				p.problem = result.err.Error()
			} else {
				p.stop()
				p.schema, p.name = result.schema, "Auto"
				a.done(locales.LoadedProtobufSchema())
			}
		default:
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(50 * time.Millisecond)
		}
	}
	if !p.open {
		return
	}
	t := c.Theme()
	uikit.Modal(&p.open, locales.ProtobufSchema2(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ProtobufSchema2())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1), s.Gap(t.Space(uikit.SpaceXL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Hint(locales.ImportAProtoSourceOr())
				if p.schema != nil {
					uikit.Meta(locales.ProtobufLoaded(len(p.schema.names)))
				}
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(&p.source).Label(locales.SchemaFile()).Placeholder("/path/to/service.proto or descriptors.pb").Grow(1).MinWidth(0)
					if uikit.SecondaryButton(locales.Browse()).Disabled(p.loading).Clicked() && a.win != nil {
						go guarded(func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ImportProtobufSchema(), Filters: []mygo.FileFilter{{Name: "Protobuf", Extensions: []string{"proto", "pb", "protoset", "desc"}}}})
							if err == nil && len(paths) > 0 {
								a.win.Update(func() { p.source = paths[0] })
							}
						})
					}
				})
				uikit.Hint(locales.IncludeRootsOptionalOnePer())
				uikit.TextArea(&p.roots).Height(70).Font(uikit.FontMono).Radius(uikit.RadiusControl).Label(locales.ProtobufIncludeRoots())
				if p.problem != "" {
					uikit.Callout(uikit.CalloutDanger, p.problem, nil)
				}
				if p.loading {
					uikit.Meta(locales.CompilingAndLinkingSchema())
				}
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.ClearSchema()).Disabled(p.schema == nil || p.loading).Clicked() {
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
				}
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					p.open = false
				}
				if uikit.PrimaryButton(locales.LoadSchema2()).Disabled(p.loading || strings.TrimSpace(p.source) == "").Clicked() {
					p.loadSchema(a)
				}
			})
		})
	})
}
