package app

// Update checks run at launch and from the app's own check command. A build
// with signed updates asks MyGo's updater and can install a newer version;
// other builds ask GitHub for the latest release number and offer its page.

import (
	"context"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/update"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// updateNoticeID is the stable key of the update notice. It is saved instead
// of the text when someone chooses not to see the notice again.
const updateNoticeID = "notices.update.available"

// connectionMeter is the platform's own answer to whether the current
// network should be spared optional traffic. Tests inject it.
type connectionMeter interface {
	metered() bool
}

// systemConnectionMeter uses MyGo's Network.Status: NWPathMonitor's
// isExpensive/isConstrained on macOS, the network cost hints on Windows and
// GLib's network-metered flag (NetworkManager) on Linux. Where no cheap
// reliable signal exists, MyGo reports false and the network counts as
// unmetered.
type systemConnectionMeter struct{}

func (systemConnectionMeter) metered() bool {
	return mygo.Network.Status().Metered
}

type latestReleaseFunc func(context.Context) (update.Release, error)

// appUpdate is a newer version the app can offer: one MyGo can install, or
// GitHub's release page when this build cannot install updates itself.
type appUpdate struct {
	version string
	// install downloads and installs the version. Nil means the offer opens
	// pageURL instead.
	install func(context.Context, func(downloaded, total int64)) error
	pageURL string
}

// updateSource is the part of mygo.Updater the app uses. Tests stand in for
// the signed updater without a release or a writable app.
type updateSource interface {
	Enabled() bool
	Check(context.Context) (*appUpdate, error)
}

type mygoUpdateSource struct{}

func (mygoUpdateSource) Enabled() bool { return mygo.Updater.Enabled() }

func (mygoUpdateSource) Check(ctx context.Context) (*appUpdate, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return &appUpdate{version: strings.TrimPrefix(up.Version, "v"), install: up.Install}, nil
}

// updateSource returns the updater this build uses: MyGo's, unless a test
// supplied one.
func (a *app) updateSource() updateSource {
	if a.updater != nil {
		return a.updater
	}
	return mygoUpdateSource{}
}

// checkForUpdate runs off the UI thread. An explicit check always looks for a
// release and reports every outcome, even on a metered network or with
// background checks turned off. A background check stays silent unless a
// newer release turns up, and never spends a metered connection's data.
func (a *app) checkForUpdate(manual bool) {
	if a.updateSource().Enabled() {
		a.checkForUpdaterUpdate(manual)
		return
	}
	a.checkForUpdateWith(manual, systemConnectionMeter{}, func(ctx context.Context) (update.Release, error) {
		return update.Latest(ctx, nil)
	})
}

func (a *app) checkForUpdaterUpdate(manual bool) {
	a.checkForUpdaterUpdateWith(manual, systemConnectionMeter{}, a.updateSource())
}

// checkForUpdaterUpdateWith is the injectable form of the signed updater's
// check. MyGo's Check compares versions, but a source may offer anything, so
// the app keeps the same newer-version guard as the GitHub path.
func (a *app) checkForUpdaterUpdateWith(manual bool, connection connectionMeter, source updateSource) {
	if !manual && connection.metered() {
		applog.For("update").Info("background check skipped", "reason", "metered network")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found, err := source.Check(ctx)
	if err != nil {
		if manual {
			a.fail(locales.UpdateCheckFailed(), err)
		} else {
			applog.For("update").Warn("background check failed", "err", err)
		}
		return
	}
	newer := found != nil && update.Newer(version.Number, found.version)
	applog.For("update").Debug("check finished", "found", newer)
	if newer {
		// A manual check always reports its outcome. Only the background
		// announcement can be suppressed with neverShowAgain.
		a.offerAvailableUpdate(found, !manual)
	} else if manual {
		a.done(locales.UpToDate())
	}
}

func (a *app) checkForUpdateWith(manual bool, connection connectionMeter, latest latestReleaseFunc) {
	if !manual && connection.metered() {
		applog.For("update").Info("background check skipped", "reason", "metered network")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	release, err := latest(ctx)
	if err != nil {
		if manual {
			a.fail(locales.UpdateCheckFailed(), err)
		} else {
			applog.For("update").Warn("background check failed", "err", err)
		}
		return
	}
	found := update.Newer(version.Number, release.Tag)
	applog.For("update").Debug("check finished", "found", found)
	if found {
		// A manual check always reports its outcome. Only the background
		// announcement can be suppressed with neverShowAgain.
		a.offerUpdate(release, !manual)
	} else if manual {
		a.done(locales.UpToDate())
	}
}

// manualUpdateCheck starts the explicit check from a menu, command or button,
// so the release lookup never holds the UI thread.
func (a *app) manualUpdateCheck() {
	if a.updateSource().Enabled() {
		a.manualUpdaterCheck()
		return
	}
	a.manualUpdateCheckWith(func(ctx context.Context) (update.Release, error) {
		return update.Latest(ctx, nil)
	}, nil)
}

// manualCheck runs check off the UI thread, once at a time; finished, when
// set, runs after the in-flight guard has cleared. Repeat requests while a
// check is running do nothing.
func (a *app) manualCheck(check func(), finished func()) {
	if !a.manualCheckInFlight.CompareAndSwap(false, true) {
		return
	}
	go guarded(func() {
		defer func() {
			a.manualCheckInFlight.Store(false)
			if finished != nil {
				finished()
			}
		}()
		check()
	})
}

// manualUpdateCheckWith is the injectable form of the GitHub check: latest
// stands in for GitHub.
func (a *app) manualUpdateCheckWith(latest latestReleaseFunc, finished func()) {
	a.manualCheck(func() {
		// A manual check ignores the meter; the argument keeps one release
		// lookup path for both the background and explicit checks.
		a.checkForUpdateWith(true, systemConnectionMeter{}, latest)
	}, finished)
}

// manualUpdaterCheckWith is the injectable form of the signed updater's
// explicit check.
func (a *app) manualUpdaterCheckWith(source updateSource, finished func()) {
	a.manualCheck(func() {
		a.checkForUpdaterUpdateWith(true, systemConnectionMeter{}, source)
	}, finished)
}

func (a *app) manualUpdaterCheck() {
	a.manualUpdaterCheckWith(a.updateSource(), nil)
}

// releasePage is the release notes for number in this project's GitHub repo;
// version numbers in the file are plain numbers, without the tag's v.
func releasePage(number string) string {
	return "https://github.com/" + update.Repository + "/releases/tag/v" + strings.TrimPrefix(number, "v")
}

// noticePoster posts a notice and says whether it got out. Tests pass a poster
// that refuses, as a crash before the post would, to check that the version
// is not recorded early.
type noticePoster func(notice) bool

// offerWhatsNew compares the version this run started with against the last
// one the settings file saw, as VS Code compares its last known version. A
// first install, the same version and a downgrade show nothing.
func (a *app) offerWhatsNew() {
	a.offerWhatsNewWith(func(n notice) bool {
		a.notify(n)
		return true
	})
}

func (a *app) offerWhatsNewWith(post noticePoster) {
	if a.settingsPath != "" && !a.settingsReadable {
		return // never replace a settings file we could not read
	}
	newer := a.lastRunVersion != "" && update.Newer(a.lastRunVersion, version.Number)
	if newer && !post(notice{
		level:   noticeInfo,
		sticky:  true,
		text:    locales.WhatsNew(version.Number),
		action:  locales.ViewReleaseNotes(),
		openURL: releasePage(version.Number),
	}) {
		return
	}
	if !newer && a.lastRunVersion == version.Number {
		return
	}
	previous := a.lastRunVersion
	a.lastRunVersion = version.Number
	// An explicit write, not the debounced one: the version must survive an
	// exit right after the notice, and no older layout write may overwrite it.
	a.bypassSettingsSave()
	if err := a.persistSettings(); err != nil {
		a.lastRunVersion = previous // persistSettings has already reported it
	}
}

// offerUpdate turns GitHub's release into the same offer the tray shows.
func (a *app) offerUpdate(release update.Release, background bool) {
	a.offerAvailableUpdate(&appUpdate{
		version: strings.TrimPrefix(release.Tag, "v"),
		pageURL: release.URL,
	}, background)
}

// offerAvailableUpdate shows the notice when found is newer than this build
// and gives the tray the same offer. Only a background offer carries the
// suppressible id; a person who asked for a check must see what it found.
func (a *app) offerAvailableUpdate(found *appUpdate, background bool) {
	if found == nil || !update.Newer(version.Number, found.version) {
		return
	}
	// The check runs on a worker; the tray belongs to the UI thread. onMain
	// also reaches it while the window is hidden in the menu bar.
	a.onMain(func() {
		a.foundUpdate = found
		a.syncTray(true)
	})
	n := notice{
		level:  noticeInfo,
		sticky: true,
		text:   locales.UpdateAvailable(found.version),
	}
	if found.install != nil {
		n.action = locales.InstallAndRestart()
		n.run = func() { a.installUpdate(found) }
	} else {
		n.detail = locales.UpdateAvailableHint()
	}
	if background {
		n.neverShowAgain = updateNoticeID
	}
	a.notify(n)
}

// chooseUpdate is the tray item's action: install when this build can, else
// open the release page GitHub named.
func (a *app) chooseUpdate() {
	found := a.foundUpdate
	if found == nil {
		return
	}
	if found.install != nil {
		a.installUpdate(found)
		return
	}
	page := found.pageURL
	if page == "" {
		page = releasePage(found.version)
	}
	if err := mygo.Shell.OpenExternal(page); err != nil {
		a.fail(locales.Failed(), err)
	}
}

// installUpdate downloads and installs found on a worker, under the app's one
// progress notice. A successful install clears the offer, then quits through
// the normal lifecycle: the system proxy is released first and a release
// failure still refuses to quit. Only after that does the app start again.
func (a *app) installUpdate(found *appUpdate) {
	if found == nil || found.install == nil || a.quitting() || a.updateInstalling {
		return
	}
	a.updateInstalling = true
	title := locales.InstallingUpdate(found.version)
	a.withProgress(progressOptions{
		title:       title,
		location:    progressNotification,
		cancellable: true,
		settle:      func() { a.updateInstalling = false },
		finish: func() (string, error) {
			a.foundUpdate = nil
			a.syncTray(true)
			a.relaunchAfterQuit = true
			a.beginQuit()
			return "", nil
		},
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		return "", found.install(ctx, func(downloaded, total int64) {
			percent := -1
			if total > 0 {
				percent = int(downloaded * 100 / total)
			}
			report(progressReport{message: title, percentage: percent})
		})
	})
}
