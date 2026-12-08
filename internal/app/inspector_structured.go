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

// Each visible side/document owns its cache and its cancelable work. Nothing
// here formats or reads files during a frame, or writes to the source flow.
type structuredInspector struct {
	ready       bool
	source      inspectionBody
	contentType string
	job         bodyInspection
}

func (s *structuredInspector) stop() {
	s.job.stop()
	s.ready = false
}

func (s *structuredInspector) view(a *app, source inspectionBody, contentType string, softWrap bool) {
	c := ui.Current()
	if !s.ready || s.source != source || s.contentType != contentType {
		s.source, s.contentType, s.ready = source, contentType, true
		s.job.start(a.invalidate, func(ctx context.Context) inspectionResult {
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
	state := inspectProgress(&s.job)
	ui.DynamicOn(state.Get, func(uint64) {
		t := ui.Untrack(c.Theme)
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
			uikit.Tip(uikit.Meta(label).Style(style.Grow(1), style.SingleLine(true)), label)
			ui.Row().Disabled(see(func() bool { return s.job.result == nil })).Children(func() {
				uikit.SecondaryButton(locales.CopyView()).OnClick(act(func() {
					if s.job.result != nil {
						c.WriteClipboard(s.job.result.Buffer.String())
					}
				}))
			})
		})
		if s.job.problem != "" {
			uikit.Callout(uikit.CalloutWarning, s.job.problem, nil).Style(style.Padding(t.Space(uikit.SpaceL)))
			uikit.Hint(locales.ChoosePrettyRawOrHex()).Style(style.Padding(t.Space(uikit.SpaceL)))
			return
		}
		if s.job.body == nil {
			uikit.Hint(locales.InspectingRetainedBody()).Style(style.Padding(t.Space(uikit.SpaceL)))
			return
		}
		body := s.job.body
		switch body.Format {
		case "Form":
			cols := []ui.TableColumn{{Title: "#", Width: 36, Fixed: true}, {Title: locales.Name()}, {Title: locales.Value()}}
			// Bare: the kit has no table; this is MyGo's table for the form's fields.
			rows := make([]int, len(body.Fields))
			for i := range rows {
				rows[i] = i
			}
			ui.Table(rows, func(i int) int { return i }, cols, func(i, col int) {
				field := body.Fields[i]
				value := fmt.Sprint(i + 1)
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
				uikit.Tip(uikit.Mono(clamp(value, 256)).Style(style.SingleLine(true)), clamp(raw, 4096)).Selectable()
			}).Label(locales.FormFields()).Style(style.Grow(1), style.MinHeight(0))
			if len(body.Fields) == 0 {
				uikit.Hint(locales.NoFormFields())
			}
		case "Multipart":
			uikit.DataListIndexed(len(body.Parts), func(i int) {
				part := body.Parts[i]
				ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS)), style.Width(style.Fill)).Children(func() {
					uikit.Body(locales.PartInfo(i+1, fmt.Sprintf("%q", part.Name), part.Size)).Style(style.Width(style.Fill))
					if part.File {
						uikit.Meta(locales.FilePart(fmt.Sprintf("%q", part.Filename))).Style(style.Width(style.Fill))
					}
					uikit.Meta(clamp(request.HeaderBlock(http.Header(part.Headers)), 4096)).Selectable().Style(style.Width(style.Fill))
					if part.Preview != nil {
						uikit.Mono(*part.Preview).Selectable().Style(style.Width(style.Fill))
						if part.PreviewTruncated {
							uikit.Meta(locales.TextPreviewLimitedTo4())
						}
					} else if !part.File {
						uikit.Hint(locales.BinaryEncodedOrNonUtf()).Style(style.Width(style.Fill))
					}
					uikit.SecondaryButton(locales.SavePart()).OnClick(act(func() {
						a.saveMultipartPart(source, contentType, i)
					}))
				})
				ui.Divider()
			}).Label(locales.MultipartParts()).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
		default:
			s.job.result.SoftWrap = softWrap
			requestCodeEditor(s.job.result)
		}
	})
}
