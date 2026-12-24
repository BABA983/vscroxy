package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SettingsCardPage is the looser Settings skeleton: a page 760 points wide
// and left-aligned, a title and one sentence, then groups of SettingsCards.
// It is for the settings, first-run and wizard surfaces; the workspace keeps
// its own density.
func SettingsCardPage(title, about string, groups func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(SettingsPageWidth), s.Gap(t.Space(SpaceXL))).Children(func() {
		ui.Column().Style(s.Gap(t.Space(SpaceXS))).Children(func() {
			Display(title)
			if about != "" {
				Hint(about)
			}
		})
		ui.Form(groups).Style(s.Gap(t.Space(SpaceXL)))
	})
}
