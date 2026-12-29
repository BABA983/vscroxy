package app

import (
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"unicode/utf8"
	"uuid"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// newExample keeps the response on screen with the request that got it, as
// authored: the draft that was sent, not its expanded values.
func newExample(sent savedRequest, res *capture.Flow, names []request.Example) (request.Example, error) {
	if res.ResponseBodyError != "" {
		return request.Example{}, errors.New(locales.ProblemResponseBodyReason(res.ResponseBodyError))
	}
	body := res.ResponseBody
	if res.ResponseBodySize > len(body) {
		if res.ResponseBodySize > request.MaxExampleBody || res.ResponseBodyFile == "" {
			return request.Example{}, errors.New(locales.ProblemExampleSize(humanBytes(request.MaxExampleBody)))
		}
		data, err := os.ReadFile(res.ResponseBodyFile)
		if err != nil {
			return request.Example{}, fmt.Errorf("%s: %w", locales.ProblemExampleBodyUnavailable(), err)
		}
		body = string(data)
	}
	if len(body) > request.MaxExampleBody {
		return request.Example{}, errors.New(locales.ProblemExampleSize(humanBytes(request.MaxExampleBody)))
	}
	if !utf8.ValidString(body) || res.ResponseBodyBinary {
		return request.Example{}, errors.New(locales.ProblemExampleBinary())
	}
	// Capture keeps the decoded body under the wire headers.
	header := res.ResponseHeader.Clone()
	header.Del("Content-Encoding")
	header.Del("Content-Length")
	capture.StripHopHeaders(header)
	name := uniqueExampleName(names, strconv.Itoa(res.Status)+" "+http.StatusText(res.Status))
	return request.Example{
		ID: uuid.New().String(), Name: name, Status: res.Status,
		Headers: request.HeaderBlock(header), Body: body,
		Request: exampleRequest(sent),
	}, nil
}

// uniqueExampleName is base, or base with the first free number after it.
func uniqueExampleName(examples []request.Example, base string) string {
	name := base
	for n := 2; slices.ContainsFunc(examples, func(e request.Example) bool { return e.Name == name }); n++ {
		name = fmt.Sprintf("%s %d", base, n)
	}
	return name
}

// exampleRequest is the request an example keeps: as authored, and with its
// body only when the body is raw text.
func exampleRequest(sent savedRequest) request.ExampleRequest {
	sentBody := ""
	if sent.BodyMode == "" || sent.BodyMode == "Raw" {
		sentBody = sent.Body
	}
	return request.ExampleRequest{Method: cmp.Or(sent.Method, "GET"), URL: sent.URL, Headers: sent.Headers, Body: sentBody}
}

// blankExample is a new example with no response: status 200 and an empty
// body, under the request's Content-Type.
func (d *requestDocument) blankExample() request.Example {
	sent := d.value()
	header := http.Header{}
	if ct := request.ParseHeaderBlock(sent.Headers).Get("Content-Type"); ct != "" {
		header.Set("Content-Type", ct)
	}
	return request.Example{
		ID: uuid.New().String(), Name: uniqueExampleName(d.examples, "200 OK"), Status: 200,
		Headers: request.HeaderBlock(header), Request: exampleRequest(sent),
	}
}

// addExample puts e after the chosen example, or last, and chooses it.
func (d *requestDocument) addExample(e request.Example) {
	at := len(d.examples)
	if len(d.examples) > 0 {
		at = d.example + 1
	}
	d.examples = slices.Insert(d.examples, at, e)
	d.example, d.exampleEditor = at, nil
}

// saveExample adds the response on screen to the draft's examples. A saved
// request with no other changes is saved with it at once, as Postman does;
// otherwise it is kept by the next Save, with the rest of the draft.
func (a *app) saveExample(d *requestDocument) {
	if d.response == nil {
		return
	}
	clean := d.savedKey != "" && !d.dirty()
	example, err := newExample(d.sent, d.response, d.examples)
	if err != nil {
		a.fail(locales.SaveAsExample(), err)
		return
	}
	d.examples = append(d.examples, example)
	d.example, d.exampleEditor = len(d.examples)-1, nil
	if clean && d == a.requestDocument && a.saveComposed() {
		a.done(locales.SavedExample(example.Name))
		return
	}
	a.done(locales.AddedExample(example.Name))
}

// openSavedExample opens a saved request on one of its Examples, as choosing
// it from the tree or the sidebar's Examples panel does.
func (a *app) openSavedExample(r savedRequest, index int) {
	a.openSaved(r.key())
	d := a.requestDocument
	if d == nil || index < 0 || index >= len(d.examples) {
		return
	}
	d.composeTab, d.example, d.exampleEditor = composeTabExamples, index, nil
}

// examplesEditor lists the request's examples and shows the chosen one.
func (a *app) examplesEditor(d *requestDocument) {
	ui.Show(observeValue(func() bool { return len(d.examples) == 0 }), func() {
		uikit.EmptyState(locales.NoExamplesYet(), locales.SendTheRequestThenChoose(), func() {
			uikit.SecondaryButton(locales.NewExample(), plusIcon).OnClick(act(func() {
				d.addExample(d.blankExample())
			}))
		})
	}, func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceM)).Children(func() {
			ui.Column().Style(s.Height(derive(func() float32 { return uikit.HeightRow * float32(1+min(3, len(d.examples))) }).Get), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Height(uikit.HeightRow), s.NoShrink(true), s.Padding(0, uikit.SpaceM, 0, 0), s.Align(s.Center)).Children(func() {
					uikit.Label(locales.Examples()).Style(s.Grow(1))
					uikit.RowIconButton(locales.NewExample(), locales.NewExample(), plusIcon).OnClick(act(func() {
						d.addExample(d.blankExample())
					}))
				})
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, uikit.SpaceM, 0, 0)).Children(func() {
					examples := collectionValues(func() []request.Example { return d.examples })
					ui.For(examples, func(e request.Example) string { return e.ID }, func(e request.Example) {
						uikit.ToolbarButton(locales.ExampleNamed(e.Name), e.Name, derive(func() bool { return a.chosenExampleID(d) == e.ID }).Get).
							Style(s.Width(s.Fill)).
							Children(func() {
								uikit.DataMeta(derive(func() string { return strconv.Itoa(a.exampleStatus(d, e.ID)) }).Get).
									Style(s.FontWeight(s.Weight(500)), s.TextColor(derive(func() s.Color { return uikit.P.StatusColor(a.exampleStatus(d, e.ID)) }).Get), s.Width(28))
								uikit.Body(derive(func() string { return a.exampleName(d, e.ID) }).Get).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
							}).
							OnClick(act(func() {
								if i := exampleIndex(d, e.ID); i >= 0 {
									d.example, d.exampleEditor = i, nil
								}
							}))
					})
				})
			})
			// Where the window is too low for the fields and a readable editor,
			// the column scrolls.
			uikit.FillScroll(uikit.PaneScroll().Style(s.MinWidth(0)), uikit.SpaceM, func() {
				ui.DynamicOn(derive(func() string {
					return a.chosenExampleID(d) + "\x00" + strconv.Itoa(d.exampleView)
				}).Get, func(string) {
					d.example = min(max(d.example, 0), len(d.examples)-1)
					if len(d.examples) == 0 {
						return
					}
					e := &d.examples[d.example]
					id := e.ID
					ui.Form(func() {
						ui.Field(locales.ExampleName(), func() {
							uikit.Input(bindField(&e.Name)).Label(locales.ExampleName())
						})
					})
					ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
						// The status is typed; NumberField keeps values outside 100 to 599 out.
						exampleNumber(locales.Status(), &d.exampleStatusText, e.Status, 100, 599, 1, func(v int) {
							if i := exampleIndex(d, id); i >= 0 {
								d.examples[i].Status = v
							}
						})
						exampleNumber(locales.DelayMs(), &d.exampleDelayText, e.DelayMS, 0, 60000, 100, func(v int) {
							if i := exampleIndex(d, id); i >= 0 {
								d.examples[i].DelayMS = v
							}
						})
					})
					ui.Row().Style(s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
						view := bindField(&d.exampleView)
						ui.Watch(view.Get, func(v, _ int) {
							d.exampleEditor = nil
						})
						uikit.Tabs(view, locales.Examples(), locales.Body(), locales.ResponseHeadersLabel(), locales.Request())
						uikit.Meta(derive(func() string {
							text := humanBytes(a.exampleBodySize(d, id))
							if status := http.StatusText(a.exampleStatus(d, id)); status != "" {
								text = status + " · " + text
							}
							return text
						}).Get).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextAlign(s.End))
					})
					ui.Row().Style(s.Gap(uikit.SpaceXS), s.Align(s.Center)).Children(func() {
						uikit.Tip(uikit.Meta(e.Request.Method+" "+e.Request.URL).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Selectable(), e.Request.URL)
						uikit.Tip(uikit.CompactButton(locales.Mock(), resumeIcon).Label(locales.MockThisExample()), locales.AnswerMatchingRequestsWithThis()).
							OnClick(act(func() {
								if i := exampleIndex(d, id); i >= 0 {
									a.mockExample(d.value().Request, d.examples[i])
								}
							}))
						uikit.CompactButton(locales.Snapshot(), lucide.Camera()).Label(locales.UseAsSnapshot()).OnClick(act(func() {
							i := exampleIndex(d, id)
							if i < 0 {
								return
							}
							d.checks.Status = strconv.Itoa(d.examples[i].Status)
							d.checks.Headers = snapshotHeaders(d.examples[i].Headers)
							d.checks.Snapshot = &request.Snapshot{Body: d.examples[i].Body}
						}))
						uikit.MoreMenu(locales.ExampleActions(), func(m *ui.Menu) {
							actionMenu(m, []action{
								do("example.duplicate", locales.DuplicateExample(), func() {
									i := exampleIndex(d, id)
									if i < 0 {
										return
									}
									dup := d.examples[i]
									dup.ID, dup.Name = uuid.New().String(), uniqueExampleName(d.examples, dup.Name)
									d.addExample(dup)
								}),
								do("example.delete", locales.DeleteExample(), func() {
									i := exampleIndex(d, id)
									if i < 0 {
										return
									}
									d.examples = slices.Delete(d.examples, i, i+1)
									d.exampleEditor = nil
								}).in("danger"),
							})
						})
					})
					a.exampleEditorBody(d, id)
				})
			})
		})
	})
}

// exampleNumber is one of an example's numbers under its name, at half the
// editor's width.
func exampleNumber(label string, text *string, value int, lo, hi, step float64, set func(int)) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(uikit.SpaceXS)).Children(func() {
		uikit.Small(label)
		number := ui.NewSignal(float64(value))
		uikit.NumberField(bindField(text), number, lo, hi, step, "", label, "", act(func() { set(int(number.Peek())) })).Style(s.Width(s.Fill))
	})
}

// exampleEditorBody is the example's body, headers or sent request in the
// code editor, written back into the example as the draft changes.
func (a *app) exampleEditorBody(d *requestDocument, id string) {
	if d.exampleEditor == nil {
		i := exampleIndex(d, id)
		if i < 0 {
			return
		}
		e := d.examples[i]
		text, language := e.Body, ""
		switch d.exampleView {
		case 1:
			text = e.Headers
		case 2:
			text = e.Request.Method + " " + e.Request.URL + "\n" + e.Request.Headers
			if e.Request.Body != "" {
				text += "\n" + e.Request.Body
			}
		default:
			if value := jsontext.Value(text); value.Indent(jsontext.WithIndent("  ")) == nil {
				text, language = string(value), "json"
			}
		}
		buf := editor.NewBuffer(text)
		if language != "" {
			buf.SetLanguage(editor.LanguageNamed(language))
		}
		d.exampleEditor = &editor.State{Buffer: buf, NoScrollPastEnd: true, SoftWrap: true, Label: locales.ExampleEditorName(e.Name)}
		d.exampleShown = text
	}
	// The body and headers are edited in place, and an edit is written back to
	// the example, so the draft is dirty and Save keeps it. The request view is
	// what was sent, so it stays read-only.
	d.exampleEditor.ReadOnly = d.exampleView == 2
	requestCodeEditor(d.exampleEditor).Style(uikit.FillHeight(fillTextHeight))
	st, view := d.exampleEditor, d.exampleView
	ui.Watch(st.Version, func(uint64, uint64) {
		if d.exampleEditor != st || st.ReadOnly {
			return
		}
		current := documentText(st.Buffer)
		if current == d.exampleShown {
			return
		}
		d.exampleShown = current
		i := exampleIndex(d, id)
		if i < 0 {
			return
		}
		if view == 1 {
			d.examples[i].Headers = current
		} else {
			d.examples[i].Body = current
		}
		changed()
	})
}

// chosenExampleID names the example the editor shows, or "" when the request
// has none.
func (a *app) chosenExampleID(d *requestDocument) string {
	if d.example < 0 || d.example >= len(d.examples) {
		return ""
	}
	return d.examples[d.example].ID
}

// exampleIndex is the row of the example with id, or -1 once it is gone.
func exampleIndex(d *requestDocument, id string) int {
	return slices.IndexFunc(d.examples, func(e request.Example) bool { return e.ID == id })
}

// exampleName is the name the example with id has now, or "".
func (a *app) exampleName(d *requestDocument, id string) string {
	if i := exampleIndex(d, id); i >= 0 {
		return d.examples[i].Name
	}
	return ""
}

func (a *app) exampleStatus(d *requestDocument, id string) int {
	if i := exampleIndex(d, id); i >= 0 {
		return d.examples[i].Status
	}
	return 0
}

func (a *app) exampleBodySize(d *requestDocument, id string) int {
	if i := exampleIndex(d, id); i >= 0 {
		return len(d.examples[i].Body)
	}
	return 0
}
