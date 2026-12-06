package app

import (
	"os"

	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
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

// openDataFolder opens a folder under the data root in the file manager, as
// Proxyman's Help → Advanced does: the root itself, or its backups, where the
// store keeps the copies a file had before each save replaced it. A folder no
// save has made yet is created rather than reported missing.
func (a *app) openDataFolder(path string) {
	if a.dataDir == "" || path == "" {
		a.warn(locales.FactoryResetNoDataFolder())
		return
	}
	go guarded(func() {
		err := os.MkdirAll(path, 0o700)
		if err == nil {
			err = mygo.Shell.OpenPath(path)
		}
		if err != nil {
			a.fail(locales.OpenFolder(), err)
		}
	})
}
