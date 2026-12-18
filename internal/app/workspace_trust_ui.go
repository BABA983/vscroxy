package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// trustListCard is one side of the Settings trust list: a path and the action
// that forgets its answer. Paths are data, so they keep the mono data role.
func (a *app) trustListCard(title string, paths func() []string, empty string) ui.Element {
	return uikit.SettingsCard(title, func() {
		uikit.SettingsCardBlock("", "", func() {
			ui.Show(derive(func() bool { return len(paths()) == 0 }).Get, func() {
				uikit.Hint(empty)
			}, func() {
				ui.For(collectionValues(paths), func(dir string) string { return dir }, func(dir string) {
					// One row per decision; a long path wraps instead of pushing
					// the revoke action out of the panel.
					ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.Scaled(uikit.SpaceM)), s.Wrap(true), s.Align(s.Center)).Children(func() {
						uikit.Mono(dir).Selectable().Style(s.Grow(1), s.MinWidth(0))
						uikit.CompactButton(locales.RevokeTrust()).OnClick(act(func() { a.revokeTrust(dir) }))
					})
				})
			})
		})
	})
}

// workspaceTrustModal is the list the Settings card and the palette command
// open. Revoking an answer leaves the project undecided; its next script run
// asks again.
func (a *app) workspaceTrustModal(t *ui.Theme) {
	c := ui.Current()
	height := c.Size()
	uikit.Modal(bindField(&a.trustManageOpen), locales.WorkspaceTrust(), func() {
		trusted, untrusted := a.trustLists()
		// The list is short until many projects have been decided; give the
		// dialog the room its rows need instead of a tall empty panel.
		panel := float32(250 + 24*(len(trusted)+len(untrusted)))
		uikit.DialogColumn(uikit.SettingsWidth).Style(s.Height(func() float32 { return min(panel, height.Get().Height-80) })).Children(func() {
			uikit.DialogTitle(locales.WorkspaceTrust())
			uikit.Hint(locales.WorkspaceTrustHint())
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
				a.trustListCard(locales.TrustedProjects(), func() []string {
					trusted, _ := a.trustLists()
					return trusted
				}, locales.NoTrustedProjects())
				a.trustListCard(locales.UntrustedProjects(), func() []string {
					_, untrusted := a.trustLists()
					return untrusted
				}, locales.NoUntrustedProjects())
			})
			uikit.DialogFooter().Children(func() {
				uikit.PrimaryButton(locales.Done()).OnClick(act(func() { a.trustManageOpen = false }))
			})
		})
	})
}
