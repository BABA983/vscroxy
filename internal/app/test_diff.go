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
	if !a.testDiffOpen {
		return
	}
	title := locales.TestDiffNamed(a.testDiffName)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&a.testDiffOpen, title, func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(620, height-80)).Children(func() {
			uikit.DialogTitle(title)
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.Meta(locales.ExpectedValue()).Grow(1)
				uikit.Meta(locales.ActualValue()).Grow(1)
			})
			if a.testDiff != nil {
				a.testDiff.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
				a.testDiff.Theme = uikit.EditorThemeFor(t, false)
				editor.DiffView(a.testDiff).Grow(1).MinHeight(0).FillWidth()
				a.testDiffSplit = a.testDiff.SplitPercent
			}
			uikit.DialogFooter().Children(func() {
				if uikit.PrimaryButton(locales.Close()).Clicked() {
					a.testDiffOpen = false
				}
			})
		})
	})
}
