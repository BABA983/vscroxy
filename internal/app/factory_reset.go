package app

import (
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// factoryResetConfirm asks before a factory reset. The reset itself is a quit
// and a relaunch: the normal shutdown releases the system proxy and saves
// everything, then the next launch moves the data folder aside, so nothing is
// deleted and the old folder can be moved back.
func (a *app) factoryResetConfirm(c *ui.Context) {
	result := uikit.ConfirmDialog(c, &a.factoryResetOpen, uikit.ConfirmOptions{
		Title:         locales.FactoryResetTitle(),
		Message:       locales.FactoryResetMessage(shortenHome(a.dataDir)),
		Detail:        locales.FactoryResetDetail(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.FactoryResetAndRestart(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	})
	if result == uikit.ConfirmNone {
		return
	}
	a.factoryResetOpen = false
	if result == uikit.ConfirmPrimary {
		a.startFactoryReset()
	}
}

func (a *app) startFactoryReset() {
	if a.dataDir == "" {
		a.warn(locales.FactoryResetNoDataFolder())
		return
	}
	a.relaunchAfterQuit, a.resetAfterQuit = true, true
	a.beginQuit()
}

// reportFactoryReset says where the previous data went on the launch that
// moved it aside.
func (a *app) reportFactoryReset() {
	moved := datadir.MovedAside()
	if moved == "" {
		return
	}
	a.notify(notice{
		level:  noticeSuccess,
		text:   locales.FactoryResetDone(),
		detail: locales.FactoryResetPreviousData(shortenHome(moved)),
	})
}
