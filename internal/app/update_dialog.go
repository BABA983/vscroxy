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
	s "github.com/egoist/mygo/style"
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
				a.invalidate()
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
func (a *app) updateDialog() {
	c := ui.Current()
	open := bindField(&a.updateRun.open)
	// Escape cancels while the download can stop; afterwards the dialog
	// stays, as the install finishes either way.
	ui.Watch(open.Get, func(v, prev bool) {
		if prev && !v && !a.updateRun.downloaded() && a.updateRun.cancel != nil {
			a.updateRun.cancel()
		}
	})
	title := derive(func() string { return locales.InstallingUpdate(a.updateRun.version) }).Get
	uikit.Modal(open, title, func() {
		t := c.Theme()
		content := ui.Column().Style(s.Width(uikit.DialogConfirm-2*uikit.DialogPadding), s.Gap(t.Space(uikit.SpaceXL)))
		uikit.Iridescence(content, observeValue(func() bool { return a.updateRun.restarting }).Get).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(t.Space(uikit.SpaceL), 0, 0, 0)).Children(func() {
				uikit.InkCat(168, derive(func() float64 {
					r := a.updateRun
					if r.downloaded() {
						return 1
					}
					if r.total > 0 {
						return float64(r.done) / float64(r.total)
					}
					return 0
				}).Get,

					observeValue(func() bool { return a.updateRun.restarting }).Get).Label(title)
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.BodyStrong(title)
					uikit.Hint(derive(func() string { return a.updateRun.status() }).Get).Role(ui.RoleStatus)
				})
				uikit.SecondaryButton(locales.Cancel()).Disabled(derive(func() bool { return a.updateRun.downloaded() }).Get).
					OnClick(act(func() {
						if cancel := a.updateRun.cancel; cancel != nil {
							cancel()
						}
					}))
			})
		})
	})
}
