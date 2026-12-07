package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// trustListCard is one side of the Settings trust list: a path and the action
// that forgets its answer. Paths are data, so they keep the mono data role.
func (a *app) trustListCard(title string, paths []string, empty string) ui.Element {
	return uikit.SettingsCard(title, func() {
		uikit.SettingsCardBlock("", "", func() {
			if len(paths) == 0 {
				uikit.Hint(empty)
				return
			}
			for _, dir := range paths {
				// One row per decision; a long path wraps instead of pushing
				// the revoke action out of the panel.
				ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.Scaled(uikit.SpaceM)), s.Wrap(true), s.Align(s.Center)).Children(func() {
					uikit.Mono(dir).Selectable().Grow(1).MinWidth(0)
					if uikit.CompactButton(locales.RevokeTrust()).Clicked() {
						a.revokeTrust(dir)
					}
				})
			}
		})
	})
}

// workspaceTrustModal is the list the Settings card and the palette command
// open. Revoking an answer leaves the project undecided; its next script run
// asks again.
func (a *app) workspaceTrustModal(t *ui.Theme) {
	c := ui.Current()
	if !a.trustManageOpen {
		return
	}
	trusted, untrusted := a.trustLists()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// The list is short until many projects have been decided; give the
	// dialog the room its rows need instead of a tall empty panel.
	panel := float32(250 + 24*(len(trusted)+len(untrusted)))
	uikit.Modal(&a.trustManageOpen, locales.WorkspaceTrust(), func() {
		uikit.DialogColumn(uikit.SettingsWidth).Height(min(panel, height-80)).Children(func() {
			uikit.DialogTitle(locales.WorkspaceTrust())
			uikit.Hint(locales.WorkspaceTrustHint())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
				a.trustListCard(locales.TrustedProjects(), trusted, locales.NoTrustedProjects())
				a.trustListCard(locales.UntrustedProjects(), untrusted, locales.NoUntrustedProjects())
			})
			uikit.DialogFooter().Children(func() {
				if uikit.PrimaryButton(locales.Done()).Clicked() {
					a.trustManageOpen = false
				}
			})
		})
	})
}
