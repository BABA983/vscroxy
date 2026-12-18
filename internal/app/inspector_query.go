package app

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// An immutable source: workers never read app state, and never interpret a
// retained preview as a complete document. File access is also off-thread.
type inspectionBody struct {
	text, file, problem string
	size                int
}

func capturedInspectionBody(f flow, side int) inspectionBody {
	if side == 1 {
		return inspectionBody{f.reqBody, f.reqFile, f.reqError, f.reqSize}
	}
	return inspectionBody{f.resBody, f.resFile, f.resError, f.resSize}
}

func (b inspectionBody) read(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if b.problem != "" {
		return "", errors.New("body is incomplete; inspect Raw for the capture error")
	}
	if b.size > 1<<20 || len(b.text) > 1<<20 {
		return "", errors.New("body inspection is limited to 1 MiB")
	}
	text := b.text
	if b.file != "" {
		f, err := os.Open(b.file)
		if err != nil {
			return "", errors.New("retained body is unavailable")
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
		if err != nil {
			return "", errors.New("cannot read retained body")
		}
		text = string(data)
	}
	if len(text) > 1<<20 {
		return "", errors.New("body inspection is limited to 1 MiB")
	}
	if len(text) < b.size {
		return "", errors.New("body is incomplete; a preview cannot be queried as a full document")
	}
	return text, ctx.Err()
}

type inspectionResult struct {
	text string
	err  error
	body *inspect.BodyView
}

// Each run owns its answer channel. Replacing/closing a reader drops the old
// channel as well as canceling its work, so even an already queued answer
// cannot overwrite a later source or expression.
type bodyInspection struct {
	cancel  context.CancelFunc
	answers chan inspectionResult
	result  *editor.State
	problem string
	body    *inspect.BodyView
}

func (j *bodyInspection) stop() {
	if j.cancel != nil {
		j.cancel()
	}
	j.cancel, j.answers = nil, nil
}

// start runs read off the UI thread and calls notify, which ticks the model,
// when the answer is in.
func (j *bodyInspection) start(notify func(), read func(context.Context) inspectionResult) {
	j.stop()
	j.result, j.problem, j.body = nil, "", nil
	ctx, cancel := context.WithCancel(context.Background())
	answers := make(chan inspectionResult, 1)
	j.cancel, j.answers = cancel, answers
	go guarded(func() {
		result := read(ctx)
		select {
		case answers <- result:
			notify()
		case <-ctx.Done():
		}
	})
}

// poll takes an answer that has arrived, and reports whether it did.
func (j *bodyInspection) poll() bool {
	if j.answers == nil {
		return false
	}
	select {
	case result := <-j.answers:
		j.stop()
		if result.err != nil {
			j.problem = result.err.Error()
		} else {
			j.body = result.body
			j.result = &editor.State{Buffer: editor.NewBuffer(result.text), ReadOnly: true, SoftWrap: true, NoScrollPastEnd: true, Label: locales.InspectionResult()}
		}
		return true
	default:
		return false
	}
}

// inspectProgress follows a bodyInspection from a view: each tick takes an
// answer's arrival, and the signal it returns changes then, for a DynamicOn
// to rebuild what the answer shows.
func inspectProgress(j *bodyInspection) *ui.Signal[uint64] {
	progress := ui.NewSignal(uint64(0))
	ui.Watch(currentUpdates().revision.Get, func(_, _ uint64) {
		if j.poll() {
			progress.Set(progress.Peek() + 1)
		}
	})
	return progress
}

type jsonQueryInspector struct {
	open                      bool
	dialect, expression, seen string
	expressionEditor          *editor.State
	source                    inspectionBody
	job                       bodyInspection
	saved, name               string
}

func (a *app) openJSONQuery(source inspectionBody) {
	a.jsonQuery.job.stop()
	a.jsonQuery = jsonQueryInspector{open: true, dialect: "JSONPath", expression: "$", source: source}
	a.invalidate()
}

func (a *app) jsonQueryModal() {
	c := ui.Current()
	u := &a.jsonQuery
	open := bound(&u.open)
	ui.Watch(open.Get, func(on, before bool) {
		if !on && before {
			u.job.stop()
		}
	})
	size := c.Size()
	t := ui.Untrack(c.Theme)
	title := locales.QueryJson2()
	uikit.Modal(open, title, func() {
		// The query's answer arrives on a tick; the expression and its editor
		// stay outside what the answer remakes, so the caret keeps its place.
		state := ui.NewSignal(uint64(0))
		ui.Watch(currentUpdates().revision.Get, func(_, _ uint64) {
			if u.job.poll() {
				state.Set(state.Peek() + 1)
			}
		})
		dialect := bound(&u.dialect)
		ui.Watch(dialect.Get, func(value, before string) {
			if value == before {
				return
			}
			u.job.stop()
			u.job.result, u.job.problem = nil, ""
			state.Set(state.Peek() + 1)
			changed()
		})
		uikit.DialogColumn(uikit.DialogLarge).Style(s.Height(see(func() float32 { return min(570, size.Get().Height-70) }))).Children(func() {
			uikit.DialogTitle(title)
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.Select(dialect, []string{"JSONPath", "jq"}).Label(locales.QueryDialect()).Style(s.Width(uikit.WidthPicker))
				uikit.Meta(locales.ReadOnlySnapshot1Mib()).Style(s.Grow(1))
			})
			uikit.Meta(locales.JsonpathItemsPrice10Jq()).Style(s.Width(s.Fill))
			ui.Column().Style(s.Height(76)).Children(func() {
				authoredText(&u.expression, &u.expressionEditor, &u.seen, locales.JsonQueryExpression(), "")
			})
			ui.DynamicOn(state.Get, func(uint64) {
				if u.job.problem != "" {
					uikit.ErrorText(u.job.problem).Style(s.Width(s.Fill))
				}
				if u.job.result != nil {
					if u.job.result.Buffer.Len() == 0 {
						uikit.Hint(locales.NoResultsEmptyJqStream())
					}
					requestCodeEditor(u.job.result)
				} else {
					hint := locales.QueryPreviewHint()
					if u.job.answers != nil {
						hint = locales.RunningQuery()
					}
					uikit.Hint(hint).Style(s.Grow(1), s.Width(s.Fill))
				}
			})
			uikit.Meta(locales.SafeSubsetNoModulesExternal()).Style(s.Width(s.Fill))
			uikit.DialogFooter().Children(func() {
				ui.Row().Disabled(see(func() bool { return u.job.result == nil })).Children(func() {
					uikit.SecondaryButton(locales.CopyResults()).OnClick(act(func() {
						if u.job.result != nil {
							c.WriteClipboard(u.job.result.Buffer.String())
						}
					}))
				})
				ui.Spacer()
				ui.Show(seeing(func() bool { return u.job.answers != nil }), func() {
					uikit.SecondaryButton(locales.CancelQuery()).OnClick(act(func() {
						u.job.stop()
						u.job.problem = locales.QueryCancelled()
						state.Set(state.Peek() + 1)
					}))
				})
				uikit.SecondaryButton(locales.Close()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.RunQuery()).OnClick(act(func() {
					source, dialect, expression := u.source, u.dialect, u.expression
					u.job.start(a.invalidate, func(ctx context.Context) inspectionResult {
						input, err := source.read(ctx)
						if err != nil {
							return inspectionResult{err: err}
						}
						text, err := inspect.Query(ctx, dialect, expression, input)
						return inspectionResult{text: text, err: err}
					})
				}))
			})
		})
	})
}

// jsonQueryPanel is the query bar beside the JSON tree: the expression, its
// results and saved queries, without leaving the tree.
func (a *app) jsonQueryPanel(side int, narrow func() bool) {
	c := ui.Current()
	f, ok := a.current()
	if !ok {
		return
	}
	u := &a.treeQuery[side]
	ui.OnCleanup(u.job.stop)
	if u.dialect == "" {
		u.dialect, u.expression = "JSONPath", "$"
	}
	source := capturedInspectionBody(f, side)
	if u.source != source {
		u.job.stop()
		u.source = source
		u.job.result, u.job.problem = nil, ""
	}
	state := inspectProgress(&u.job)
	t := ui.Untrack(c.Theme)
	panel := ui.ScrollView().Style(s.MinHeight(0), s.Gap(t.Space(uikit.SpaceXS)), s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), s.Background(uikit.P.Window),
		s.Width(func() s.Length {
			if !narrow() {
				return 300
			}
			return s.Fill
		}))
	panel.Children(func() {
		dialect := bound(&u.dialect)
		expression := bound(&u.expression)
		// Mounting the panel after a resize is not an edit.
		previous := [2]string{u.dialect, u.expression}
		ui.Watch(func() [2]string { return [2]string{dialect.Get(), expression.Get()} }, func(value, _ [2]string) {
			if value != previous {
				previous = value
				u.job.stop()
				u.job.result, u.job.problem = nil, ""
				state.Set(state.Peek() + 1)
				changed()
			}
		})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
			uikit.Select(dialect, []string{"JSONPath", "jq"}).Label(locales.QueryDialect()).Style(s.Width(uikit.WidthNarrow))
			ui.Spacer()
			uikit.PrimaryButton(locales.RunQuery()).OnClick(act(func() {
				a.runTreeQuery(u)
				state.Set(state.Peek() + 1)
			}))
		})
		uikit.Input(expression).Placeholder(locales.QueryPlaceholder()).Label(locales.Query()).Style(s.Font(uikit.FontMono), s.Width(s.Fill))
		ui.DynamicOn(state.Get, func(uint64) {
			switch {
			case u.job.problem != "":
				uikit.ErrorText(u.job.problem).Style(s.MaxLines(3))
			case u.job.result != nil:
				ui.Box().Style(s.Grow(1), s.MinHeight(3*uikit.HeightControl), s.Width(s.Fill)).Children(func() { requestCodeEditor(u.job.result) })
			case u.job.answers != nil:
				uikit.Hint(locales.RunningQuery())
			default:
				uikit.Hint(locales.RunToPreviewResults())
			}
		})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
			uikit.MenuSelect(cmp.Or(u.saved, locales.SavedQuery()), func(m *ui.Menu) {
				for _, q := range a.queries {
					m.Item(q.Name).Radio(q.Name == u.saved).OnClick(act(func() {
						u.saved, u.dialect, u.expression = q.Name, q.Dialect, q.Expression
						u.job.stop()
						u.job.result, u.job.problem = nil, ""
						state.Set(state.Peek() + 1)
					}))
				}
			}).Style(s.Grow(1))
			uikit.SecondaryButton(locales.Delete()).Disabled(see(func() bool { return u.saved == "" })).OnClick(act(func() {
				a.deleteQuery(u.saved)
				u.saved = ""
			}))
		})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
			uikit.Input(bound(&u.name)).Placeholder(locales.Name()).Label(locales.QueryName()).Style(s.Width(uikit.WidthPicker))
			uikit.SecondaryButton(locales.Save()).Disabled(see(func() bool { return u.name == "" || u.expression == "" })).OnClick(act(func() {
				if a.saveQuery(u.name, u.dialect, u.expression) {
					u.saved, u.name = strings.TrimSpace(u.name), ""
				}
			}))
		})
		ui.Show(see(func() bool { return a.queriesProblem != "" }), func() {
			uikit.ErrorText(see(func() string { return a.queriesProblem })).Style(s.MaxLines(3))
		})
	})
}

// runTreeQuery runs the inline panel's expression on its immutable body.
func (a *app) runTreeQuery(u *jsonQueryInspector) {
	if u.source.text == "" && u.source.file == "" && u.source.size == 0 {
		return
	}
	source, dialect, expression := u.source, u.dialect, u.expression
	u.job.start(a.invalidate, func(ctx context.Context) inspectionResult {
		input, err := source.read(ctx)
		if err != nil {
			return inspectionResult{err: err}
		}
		text, err := inspect.Query(ctx, dialect, expression, input)
		return inspectionResult{text: text, err: err}
	})
}
