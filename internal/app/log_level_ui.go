package app

import (
	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
)

func logLevelHint() string {
	if applog.FlagLevelOverridden() {
		return locales.LogLevelFlagOverride()
	}
	return locales.LogLevelHint()
}

// logLevelModal is the palette's way to pick a level. Settings shows the same
// select inline; this dialog is for workbench.action.setLogLevel, which is
// reachable without opening Settings.
func (a *app) logLevelModal() {
	title := locales.SetLogLevel()
	open := bindField(&a.logLevelPickerOpen)
	uikit.Modal(open, title, func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(title)
			uikit.Hint(logLevelHint())
			selected := bindField(&a.logLevelPicker)
			uikit.SelectLabels(selected, applog.LevelNames(), logLevelLabel).
				Label(locales.LogLevel()).Style(s.Width(s.Fill)).Disabled(applog.FlagLevelOverridden())
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Done()).OnClick(act(func() {
					if applog.FlagLevelOverridden() {
						return
					}
					a.setLogLevel(selected.Get())
					open.Set(false)
				}))
			})
		})
	})
}
