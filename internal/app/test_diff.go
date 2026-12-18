package app

import (
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// openTestDiff shows a Chai assertion's sides side by side. The buffers belong
// to this dialog, so another failure replaces them without touching the diff
// of a captured response.
func (a *app) openTestDiff(result request.TestResult) {
	if !result.HasDiff {
		return
	}
	a.testDiffName = result.Name
	a.testDiff = &editor.DiffState{
		Old:          editor.NewBuffer(result.Expected),
		New:          editor.NewBuffer(result.Actual),
		Layout:       editor.DiffSplit,
		SplitPercent: a.testDiffSplit,
	}
	a.testDiffOpen = true
}

// testDiffModal is a read-only comparison: expected on the left, actual on
// the right, as the script reported them.
func (a *app) testDiffModal(t *ui.Theme) {
	c := ui.Current()
	size := c.Size()
	open := bindField(&a.testDiffOpen)
	// Keep the share of the width the reader dragged the divider to, for
	// the next failure this session.
	ui.Watch(open.Get, func(v, prev bool) {
		if prev && !v && a.testDiff != nil {
			a.testDiffSplit = a.testDiff.SplitPercent
		}
	})
	title := derive(func() string { return locales.TestDiffNamed(a.testDiffName) }).Get
	uikit.Modal(open, title, func() {
		uikit.DialogColumn(uikit.DialogLarge).Style(s.Height(func() float32 { return min(620, size.Get().Height-80) })).Children(func() {
			uikit.Heading(title).Style(s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.Meta(locales.ExpectedValue()).Style(s.Grow(1))
				uikit.Meta(locales.ActualValue()).Style(s.Grow(1))
			})
			if diff := a.testDiff; diff != nil {
				diff.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
				diff.Theme = uikit.EditorThemeFor(t, false)
				editor.DiffView(diff).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
			}
			uikit.DialogFooter().Children(func() {
				uikit.PrimaryButton(locales.Close()).OnClick(act(func() { a.testDiffOpen = false }))
			})
		})
	})
}
