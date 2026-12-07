package app

import (
	"fmt"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) checksEditor(d *requestDocument, t *ui.Theme, width float32) {
	// PropertyRow keeps its control at Shrink(0) and gives the label the
	// room left over. A narrow request pane would leave that label a column
	// too thin to read, so these rows put the control under its title
	// instead. The label keeps WidthField once the pane's padding, control
	// and gap are taken out.
	c := ui.Current()
	label := width - 2*t.Space(uikit.SpaceL) - 2*t.Space(uikit.SpaceXS) - uikit.WidthFieldWide - t.Space(uikit.SpaceXL)
	stacked := width > 0 && label < uikit.WidthField
	row := func(title, description string, control func()) {
		if !stacked {
			uikit.PropertyRow(title, description, control)
			return
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			uikit.BodyStrong(title)
			if description != "" {
				uikit.Hint(description)
			}
			control()
		})
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
			row(locales.ExpectedStatus(), locales.EmptyNoStatusAssertion(), func() {
				field := uikit.Input(&d.checks.Status).Label(locales.ExpectedStatus()).Placeholder("200").Bind(&d.checksStatus)
				if stacked {
					field.FillWidth()
				} else {
					field.Width(90)
				}
			})
			row(locales.ResponseHeaders(), locales.ResponseHeadersExactValueAny(), func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				field := uikit.TextArea(c.Key("check-headers"), &d.checks.Headers).Height(72).Font(uikit.FontMono).
					Radius(uikit.RadiusControl).Label(locales.ExpectedResponseHeaders()).Placeholder("Content-Type: application/json")
				if stacked {
					field.FillWidth()
				} else {
					field.Width(uikit.WidthFieldWide)
				}
			})
			row(locales.JsonScalarFields(), locales.JsonScalarFieldsRfc6901(), func() {
				field := uikit.TextArea(c.Key("check-json"), &d.checks.JSON).Height(96).Font(uikit.FontMono).
					Radius(uikit.RadiusControl).Label(locales.JsonResponseChecks()).Placeholder("/data/id = 42\n/items/0/name = \"example\"\n/ok = true")
				if stacked {
					field.FillWidth()
				} else {
					field.Width(uikit.WidthFieldWide)
				}
			})
		})
		if _, _, _, err := d.checks.Parse(); err != nil {
			uikit.ErrorText(err.Error())
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if snapshot := d.checks.Snapshot; snapshot != nil {
			ui.Divider()
			uikit.Label(locales.ResponseSnapshot())
			preview := snapshot.Body
			if len(preview) > 2000 {
				preview = preview[:2000] + "\n…"
			}
			uikit.Mono(preview).Selectable()
			uikit.Hint(locales.SnapshotHint())
			if len(snapshot.Vary) > 0 {
				uikit.Label(locales.SnapshotVaryCount(len(snapshot.Vary)))
				mode := 0
				if snapshot.VaryMode == request.SnapshotVaryType {
					mode = 1
				}
				if uikit.Segmented(&mode, locales.SnapshotIgnoreValues(), locales.SnapshotTypesOnly()).Changed() {
					snapshot.VaryMode = request.SnapshotVaryIgnore
					if mode == 1 {
						snapshot.VaryMode = request.SnapshotVaryType
					}
				}
				for i, path := range snapshot.Vary {
					if i >= 40 {
						uikit.Meta(fmt.Sprintf("+%d", len(snapshot.Vary)-40))
						break
					}
					uikit.Mono(path).Selectable()
				}
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				if uikit.SecondaryButton(locales.LearnSnapshotVary()).Clicked() {
					a.learnSnapshotVary(d)
				}
				if uikit.SecondaryButton(locales.RemoveSnapshot()).Clicked() {
					d.checks.Snapshot = nil
				}
			})
		}
		if names := d.value().Variables(); len(names) > 0 {
			uikit.Meta(locales.RequiredVariables(strings.Join(names, ", ")))
		}
		uikit.Meta(locales.JsonTypesMatterMissingIs())
	})
}
