package app

// The update dialog: Install and restart opens it over the window, and the
// cat on it fills with ink as the update downloads, as Amp's logo fills.
// The download can be cancelled; once the files are in, the install runs to
// the end, the cat flashes and the app quits and starts again.

import (
	"context"
	"errors"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// updateRun is the install the dialog shows. Its fields change on the UI
// thread only.
type updateRun struct {
	open        bool
	version     string
	done, total int64
	restarting  bool
	cancel      context.CancelFunc
}

// updateRestartDelay lets the finished cat's flourish play out before the
// window goes.
const updateRestartDelay = uikit.InkFinish + 100*time.Millisecond

// installUpdate downloads and installs found on a worker under the update
// dialog. A successful install clears the offer, then quits through the
// normal lifecycle: the system proxy is released first and a release failure
// still refuses to quit. Only after that does the app start again.
func (a *app) installUpdate(found *appUpdate) {
	if found == nil || found.install == nil || a.quitting() || a.updateInstalling {
		return
	}
	a.updateInstalling = true
	ctx, cancel := context.WithCancel(context.Background())
	a.updateRun = updateRun{open: true, version: found.version, cancel: cancel}
	go guarded(func() {
		err := found.install(ctx, func(done, total int64) {
			a.publishProgress(func() {
				if a.updateRun.open && !a.updateRun.restarting {
					a.updateRun.done, a.updateRun.total = done, total
					a.invalidate()
				}
			})
		})
		a.publishProgress(func() {
			a.updateInstalling = false
			cancel()
			switch {
			case err == nil:
				a.foundUpdate = nil
				a.syncTray(true)
				a.updateRun.restarting = true
				a.updateRun.done = max(a.updateRun.done, a.updateRun.total)
				a.invalidate()
				time.AfterFunc(updateRestartDelay, func() {
					a.publishProgress(func() {
						a.relaunchAfterQuit = true
						a.beginQuit()
					})
				})
			case errors.Is(err, context.Canceled):
				a.updateRun = updateRun{}
			default:
				a.updateRun = updateRun{}
				a.fail(locales.InstallingUpdate(found.version), err)
			}
		})
	})
}

// downloaded says whether every byte is in: from then on the install
// finishes rather than leave a half-replaced app.
func (r updateRun) downloaded() bool {
	return r.restarting || r.total > 0 && r.done >= r.total
}

func (r updateRun) status() string {
	switch {
	case r.restarting:
		return locales.UpdateRestarting()
	case r.downloaded():
		return locales.UpdateInstallingStep()
	case r.total <= 0:
		return locales.UpdateStartingDownload()
	}
	return locales.UpdateDownloading(request.FormatBytes(r.done), request.FormatBytes(r.total))
}

// updateDialog shows the install in progress: the cat, the version and what
// the install is doing, and Cancel while the download can still stop.
func (a *app) updateDialog(c *ui.Context) {
	r := &a.updateRun
	if !r.open {
		return
	}
	open := true
	title := locales.InstallingUpdate(r.version)
	uikit.Modal(c, &open, title, func() {
		t := c.Theme()
		content := ui.Column(c).Width(uikit.DialogConfirm - 2*uikit.DialogPadding).Gap(t.Space(uikit.SpaceXL))
		uikit.Iridescence(c, content, r.restarting).Children(func() {
			ui.Row(c).FillWidth().Justify(ui.Center).Padding(t.Space(uikit.SpaceL), 0, 0, 0).Children(func() {
				level := float32(0)
				if r.total > 0 {
					level = float32(r.done) / float32(r.total)
				}
				if r.downloaded() {
					level = 1
				}
				uikit.InkCat(c, 168, level, r.restarting).Label(title)
			})
			ui.Row(c).FillWidth().Gap(t.Space(uikit.SpaceM)).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS)).Children(func() {
					uikit.BodyStrong(c, title)
					uikit.Hint(c, r.status()).Role(ui.RoleStatus)
				})
				cancel := uikit.SecondaryButton(c, locales.Cancel()).Disabled(r.downloaded())
				if cancel.Clicked() && r.cancel != nil {
					r.cancel()
				}
			})
		})
	})
	// Escape cancels while the download can stop; afterwards the dialog
	// stays, as the install finishes either way.
	if !open && !r.downloaded() && r.cancel != nil {
		r.cancel()
	}
}
