package app

import (
	"context"
	"fmt"
	"net/http"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// Each visible side/document owns its cache and its cancelable work. Nothing
// here formats or reads files during a frame, or writes to the source flow.
type structuredInspector struct {
	ready       bool
	source      inspectionBody
	contentType string
	job         bodyInspection
	list        ui.ListState
}

func (s *structuredInspector) stop() {
	s.job.stop()
	s.ready = false
}

func (s *structuredInspector) view(a *app, source inspectionBody, contentType string, softWrap bool) {
	c := ui.Current()
	if !s.ready || s.source != source || s.contentType != contentType {
		// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
		s.source, s.contentType, s.ready, s.list = source, contentType, true, ui.ListState{}
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		s.job.start(c.Services(), func(ctx context.Context) inspectionResult {
			data, err := source.read(ctx)
			if err != nil {
				return inspectionResult{err: err}
			}
			body, err := inspect.InspectBody(contentType, []byte(data))
			if err == nil {
				err = ctx.Err()
			}
			return inspectionResult{text: body.Text, body: &body, err: err}
		})
	}
	s.job.poll()
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		label := locales.ReadOnlyInspection(inspect.BodyFormat(contentType))
		if s.job.body != nil {
			switch s.job.body.Format {
			case "Form":
				label = locales.FormFieldsOriginalOrder(len(s.job.body.Fields))
			case "Multipart":
				label = locales.PartsNotPreviewed(len(s.job.body.Parts))
			}
		}
		uikit.Tip(uikit.Meta(label).Grow(1).SingleLine(), label)
		ui.Row().Disabled(s.job.result == nil).Children(func() {
			if uikit.SecondaryButton(locales.CopyView()).Clicked() {
				c.Services().WriteClipboard(s.job.result.Buffer.String())
			}
		})
	})
	if s.job.problem != "" {
		uikit.Callout(uikit.CalloutWarning, s.job.problem, nil).Padding(t.Space(uikit.SpaceL))
		uikit.Hint(locales.ChoosePrettyRawOrHex()).Padding(t.Space(uikit.SpaceL))
		return
	}
	if s.job.body == nil {
		uikit.Hint(locales.InspectingRetainedBody()).Padding(t.Space(uikit.SpaceL))
		return
	}
	body := s.job.body
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch body.Format {
	case "Form":
		cols := []ui.TableColumn{{Title: "#", Width: 36, Fixed: true}, {Title: locales.Name()}, {Title: locales.Value()}}
		// Bare: the kit has no table; this is MyGo's table for the form's fields.
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		ui.Table(&s.list, cols, len(body.Fields), func(row, col int) {
			field := body.Fields[row]
			value := fmt.Sprint(row + 1)
			raw := locales.OriginalEntryOrderDuplicatesAre()
			if col == 1 {
				value, raw = field.Key, locales.RawName(field.RawKey)
			} else if col == 2 {
				value, raw = field.Value, locales.RawValue(field.RawValue)
				if value == "" {
					value = locales.EmptyPlaceholder()
					if !field.HasEquals {
						value = locales.NoEqualsSign()
					}
				}
			}
			uikit.Tip(uikit.Mono(clamp(value, 256)).SingleLine(), clamp(raw, 4096)).Selectable()
		}).Label(locales.FormFields()).Style(style.Grow(1), style.MinHeight(0))
		if len(body.Fields) == 0 {
			uikit.Hint(locales.NoFormFields())
		}
	case "Multipart":
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		ui.List(&s.list, len(body.Parts), func(i int) {
			part := body.Parts[i]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS)), style.Width(style.Fill)).Children(func() {
				uikit.Body(locales.PartInfo(i+1, fmt.Sprintf("%q", part.Name), part.Size)).FillWidth()
				if part.File {
					uikit.Meta(locales.FilePart(fmt.Sprintf("%q", part.Filename))).FillWidth()
				}
				uikit.Meta(clamp(request.HeaderBlock(http.Header(part.Headers)), 4096)).Selectable().FillWidth()
				if part.Preview != nil {
					uikit.Mono(*part.Preview).Selectable().FillWidth()
					if part.PreviewTruncated {
						uikit.Meta(locales.TextPreviewLimitedTo4())
					}
				} else if !part.File {
					uikit.Hint(locales.BinaryEncodedOrNonUtf()).FillWidth()
				}
				if uikit.SecondaryButton(locales.SavePart()).Clicked() {
					a.saveMultipartPart(source, contentType, i)
				}
			})
			ui.Divider()
		}).Label(locales.MultipartParts()).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	default:
		s.job.result.SoftWrap = softWrap
		requestCodeEditor(s.job.result)
	}
}
