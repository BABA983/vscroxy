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

func (a *app) checksEditor(d *requestDocument, t *ui.Theme) {
	row := func(title, description string, width float32, control func()) {
		uikit.PropertyRow(uikit.PropertyRowOptions{Title: title, Description: description, ControlWidth: width, Control: control})
	}
	ui.ScrollView().ScrollbarStyle(uikit.OverlayScrollbar(t)).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
			row(locales.ExpectedStatus(), locales.EmptyNoStatusAssertion(), 90, func() {
				field := uikit.Input(bindField(&d.checks.Status)).Placeholder("200").Ref(&d.checksStatus).Label(locales.ExpectedStatus()).Style(s.Width(s.Fill))
				ui.Watch(observeField(&d.checksFocus).Get, func(on, _ bool) {
					if on {
						d.checksFocus = false
						field.Focus()
					}
				})
			})
			row(locales.ResponseHeaders(), locales.ResponseHeadersExactValueAny(), uikit.WidthFieldWide, func() {
				uikit.TextArea(bindField(&d.checks.Headers), locales.ExpectedResponseHeaders()).Placeholder("Content-Type: application/json").
					Style(s.Font(uikit.FontMono), s.Height(72), s.Width(s.Fill), s.Radius(uikit.RadiusControl))
			})
			row(locales.JsonScalarFields(), locales.JsonScalarFieldsRfc6901(), uikit.WidthFieldWide, func() {
				uikit.TextArea(bindField(&d.checks.JSON), locales.JsonResponseChecks()).Placeholder("/data/id = 42\n/items/0/name = \"example\"\n/ok = true").
					Style(s.Font(uikit.FontMono), s.Height(96), s.Width(s.Fill), s.Radius(uikit.RadiusControl))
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
