package app

import (
	"fmt"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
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
	label := width - 2*t.Space(uikit.SpaceL) - 2*t.Space(uikit.SpaceXS) - uikit.WidthFieldWide - t.Space(uikit.SpaceXL)
	stacked := width > 0 && label < uikit.WidthField
	row := func(title, description string, control func()) {
		if !stacked {
			uikit.PropertyRow(title, description, control)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			uikit.BodyStrong(title)
			if description != "" {
				uikit.Hint(description)
			}
			control()
		})
	}
	// sized gives a control the room its row leaves: the whole width when
	// the label sits above it, the field's own width beside it.
	sized := func(field ui.Element, width float32) ui.Element {
		if stacked {
			return field.Style(s.Width(s.Fill))
		}
		return field.Style(s.Width(width))
	}
	ui.ScrollView().ScrollbarStyle(uikit.OverlayScrollbar(t)).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
			row(locales.ExpectedStatus(), locales.EmptyNoStatusAssertion(), func() {
				field := uikit.Input(bindField(&d.checks.Status)).Placeholder("200").Ref(&d.checksStatus).Label(locales.ExpectedStatus())
				sized(field, 90)
				ui.Watch(observeField(&d.checksFocus).Get, func(on, _ bool) {
					if on {
						d.checksFocus = false
						field.Focus()
					}
				})
			})
			row(locales.ResponseHeaders(), locales.ResponseHeadersExactValueAny(), func() {
				field := uikit.TextArea(bindField(&d.checks.Headers), locales.ExpectedResponseHeaders()).Placeholder("Content-Type: application/json")
				sized(field.Style(s.Font(uikit.FontMono), s.Height(72), s.Radius(uikit.RadiusControl)), uikit.WidthFieldWide)
			})
			row(locales.JsonScalarFields(), locales.JsonScalarFieldsRfc6901(), func() {
				field := uikit.TextArea(bindField(&d.checks.JSON), locales.JsonResponseChecks()).Placeholder("/data/id = 42\n/items/0/name = \"example\"\n/ok = true")
				sized(field.Style(s.Font(uikit.FontMono), s.Height(96), s.Radius(uikit.RadiusControl)), uikit.WidthFieldWide)
			})
		})
		// Preview belongs to this draft and response only, never to the run.
		type previewKey struct {
			checks   request.Checks
			response *capture.Flow
		}
		ui.DynamicOn(observeValue(func() previewKey { return previewKey{d.checks, d.response} }).Get, func(key previewKey) {
			if _, _, _, err := key.checks.Parse(); err != nil {
				uikit.ErrorText(err.Error())
				return
			}
			if key.response == nil || key.response.Status == 0 || key.checks == (request.Checks{}) {
				return
			}
			preview := ui.NewSignal(false)
			uikit.CompactButton(locales.PreviewLastResponse()).OnClick(func() { preview.Set(true) })
			ui.Show(preview, func() {
				uikit.Hint(locales.PreviewChecksOnly())
				for _, result := range key.checks.Evaluate(*key.response) {
					testResultRow(result, a.openTestDiff)
				}
			})
		})
		ui.Show(observeValue(func() bool { return d.checks.Snapshot != nil }), func() {
			a.checksSnapshot(d, t)
		})
		ui.Show(derive(func() bool { return len(d.value().Variables()) > 0 }), func() {
			uikit.Meta(derive(func() string {
				return locales.RequiredVariables(strings.Join(d.value().Variables(), ", "))
			}).Get)
		})
		uikit.Meta(locales.JsonTypesMatterMissingIs())
	})
}

// checksSnapshot is the captured response under the checks: its body, how
// its values vary, and what learns or removes it. It is made when a
// snapshot first exists and goes when it is removed.
func (a *app) checksSnapshot(d *requestDocument, t *ui.Theme) {
	ui.Divider()
	uikit.Label(locales.ResponseSnapshot())
	uikit.Mono(derive(func() string {
		s := d.checks.Snapshot
		if s == nil {
			return ""
		}
		preview := s.Body
		if len(preview) > 2000 {
			preview = preview[:2000] + "\n…"
		}
		return preview
	}).Get).Selectable()
	uikit.Hint(locales.SnapshotHint())
	ui.Show(derive(func() bool {
		s := d.checks.Snapshot
		return s != nil && len(s.Vary) > 0
	}),

		func() {
			uikit.Label(derive(func() string {
				return locales.SnapshotVaryCount(len(d.checks.Snapshot.Vary))
			}).Get)
			// The mode is stored as the snapshot's own value; the segmented
			// control works in indexes, so each side follows the other.
			mode := ui.NewSignal(0)
			ui.Watch(derive(func() int {
				if s := d.checks.Snapshot; s != nil && s.VaryMode == request.SnapshotVaryType {
					return 1
				}
				return 0
			}).Get,

				func(v, _ int) {
					if v != mode.Peek() {
						mode.Set(v)
					}
				})
			ui.Watch(mode.Get, func(v, _ int) {
				s := d.checks.Snapshot
				if s == nil {
					return
				}
				want := request.SnapshotVaryIgnore
				if v == 1 {
					want = request.SnapshotVaryType
				}
				if s.VaryMode != want {
					s.VaryMode = want
					changed()
				}
			})
			uikit.Segmented(mode, locales.SnapshotIgnoreValues(), locales.SnapshotTypesOnly())
			ui.For(collectionValues(func() []string {
				s := d.checks.Snapshot
				if s == nil {
					return nil
				}
				if len(s.Vary) > 40 {
					return s.Vary[:40]
				}
				return s.Vary
			}), func(path string) string { return path }, func(path string) {
				uikit.Mono(path).Selectable()
			})
			ui.Show(derive(func() bool {
				s := d.checks.Snapshot
				return s != nil && len(s.Vary) > 40
			}),

				func() {
					uikit.Meta(derive(func() string {
						return fmt.Sprintf("+%d", len(d.checks.Snapshot.Vary)-40)
					}).Get)
				})
		})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.SecondaryButton(locales.LearnSnapshotVary()).OnClick(act(func() { a.learnSnapshotVary(d) }))
		uikit.SecondaryButton(locales.RemoveSnapshot()).OnClick(act(func() { d.checks.Snapshot = nil }))
	})
}
