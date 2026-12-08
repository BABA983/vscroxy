package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/update"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

type testConnectionMeter bool

func (m testConnectionMeter) metered() bool { return bool(m) }

type testLatestRelease struct {
	calls   int
	release update.Release
	err     error
}

func (l *testLatestRelease) get(context.Context) (update.Release, error) {
	l.calls++
	return l.release, l.err
}

func TestOfferUpdateOnlyForANewerRelease(t *testing.T) {
	a := workspaceApp()
	a.offerUpdate(update.Release{Tag: "v" + version.Number, URL: "https://example.com/old"}, true)
	if len(a.notices) != 0 {
		t.Fatalf("the running version was offered: %+v", a.notices)
	}
	a.offerUpdate(update.Release{Tag: "v0.2.0", URL: "https://example.com/new"}, true)
	if len(a.notices) != 1 {
		t.Fatalf("notices = %+v", a.notices)
	}
	n := a.notices[0]
	if !n.sticky || !strings.Contains(n.text, "0.2.0") || n.action != "" {
		t.Fatalf("notice = %+v", n)
	}
}

func TestUpdateCheckSettingPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := writeSettings(path, settings{DisableUpdateCheck: true}, ""); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(path)
	if err != nil || !got.DisableUpdateCheck {
		t.Fatalf("settings = %+v, %v", got, err)
	}
}

func TestBackgroundUpdateCheckSkipsMeteredConnections(t *testing.T) {
	a := workspaceApp()
	latest := &testLatestRelease{release: update.Release{Tag: "v999.0.0", URL: "https://example.com/new"}}
	a.checkForUpdateWith(false, testConnectionMeter(true), latest.get)
	if latest.calls != 0 {
		t.Fatalf("the background check ran %d times on a metered connection", latest.calls)
	}
	if len(a.notices) != 0 || a.message != "" {
		t.Fatalf("a skipped check showed feedback: %+v, %q", a.notices, a.message)
	}
}

func TestBackgroundUpdateCheckIsSilentWithoutAnUpdate(t *testing.T) {
	for _, tt := range []struct {
		name    string
		release update.Release
		err     error
	}{
		{"up to date", update.Release{Tag: "v" + version.Number}, nil},
		{"failure", update.Release{}, errors.New("network down")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := workspaceApp()
			latest := &testLatestRelease{release: tt.release, err: tt.err}
			a.checkForUpdateWith(false, testConnectionMeter(false), latest.get)
			if latest.calls != 1 {
				t.Fatalf("latest calls = %d, want 1", latest.calls)
			}
			if len(a.notices) != 0 || a.message != "" {
				t.Fatalf("background feedback = %+v, %q", a.notices, a.message)
			}
		})
	}
}

func TestBackgroundUpdateCheckShowsOnlyANewerRelease(t *testing.T) {
	a := workspaceApp()
	latest := &testLatestRelease{release: update.Release{Tag: "v999.0.0", URL: "https://example.com/new"}}
	a.checkForUpdateWith(false, testConnectionMeter(false), latest.get)
	if latest.calls != 1 || len(a.notices) != 1 {
		t.Fatalf("calls = %d, notices = %+v", latest.calls, a.notices)
	}
	if n := a.notices[0]; n.level != noticeInfo || !n.sticky || !strings.Contains(n.text, "999.0.0") {
		t.Fatalf("notice = %+v", n)
	}
}

func TestManualUpdateCheckRunsWhenMeteredAndReportsTheOutcome(t *testing.T) {
	for _, tt := range []struct {
		name       string
		release    update.Release
		err        error
		wantLevel  noticeLevel
		wantText   string
		wantDetail string
	}{
		{"up to date", update.Release{Tag: "v" + version.Number}, nil,
			noticeSuccess, locales.UpToDate(), ""},
		{"available", update.Release{Tag: "v999.0.0", URL: "https://example.com/new"}, nil,
			noticeInfo, locales.UpdateAvailable("999.0.0"), locales.UpdateAvailableHint()},
		{"failure", update.Release{}, errors.New("network down"),
			noticeError, locales.UpdateCheckFailed(), "network down"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := workspaceApp()
			a.updateCheck = false // the setting only turns off background checks
			latest := &testLatestRelease{release: tt.release, err: tt.err}
			a.checkForUpdateWith(true, testConnectionMeter(true), latest.get)
			if latest.calls != 1 {
				t.Fatalf("latest calls = %d, want 1", latest.calls)
			}
			if len(a.notices) != 1 {
				t.Fatalf("notices = %+v", a.notices)
			}
			n := a.notices[0]
			if n.level != tt.wantLevel || n.text != tt.wantText || n.detail != tt.wantDetail {
				t.Fatalf("notice = %+v, want level %d, text %q, detail %q", n, tt.wantLevel, tt.wantText, tt.wantDetail)
			}
			if a.message != n.line() {
				t.Fatalf("message = %q, notice = %q", a.message, n.line())
			}
		})
	}
}

func TestDismissedUpdateNoticeStillAppearsForManualCheck(t *testing.T) {
	release := update.Release{Tag: "v999.0.0", URL: "https://example.com/new"}

	background := workspaceApp()
	background.dismissedNotices = []string{updateNoticeID}
	latest := &testLatestRelease{release: release}
	background.checkForUpdateWith(false, testConnectionMeter(false), latest.get)
	if len(background.notices) != 0 {
		t.Fatalf("a suppressed background notice returned: %+v", background.notices)
	}

	manual := workspaceApp()
	manual.dismissedNotices = []string{updateNoticeID}
	latest = &testLatestRelease{release: release}
	manual.checkForUpdateWith(true, testConnectionMeter(true), latest.get)
	if len(manual.notices) != 1 {
		t.Fatalf("a manual check withheld its result: %+v", manual.notices)
	}
	n := manual.notices[0]
	if n.neverShowAgain != "" || n.text != locales.UpdateAvailable("999.0.0") {
		t.Fatalf("manual result = %+v, want a plain available notice", n)
	}
}

func TestManualUpdateCheckHasAStableCommand(t *testing.T) {
	a := workspaceApp()
	// The commands are built in the window, as its menus and shortcuts read
	// them; a window is made so the same list can be asked here.
	newTester(t, a.view, 1280, 800)
	x := pick(a.actions(), "app.checkForUpdates")
	if x.id != "app.checkForUpdates" || !x.enabled || x.label != locales.CheckForUpdatesNow() {
		t.Fatalf("command = %+v", x)
	}
	if a.menu().ItemByID("app.checkForUpdates") == nil {
		t.Fatal("the native menu has no update check entry")
	}
}

func whatsNewApp(t *testing.T, previous string) (*app, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if previous != "" {
		if err := writeSettings(path, settings{LastRunVersion: previous}, ""); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	return &app{chosen: ui.NewSet[int](), settingsPath: path, saved: saved, lastRunVersion: saved.LastRunVersion, settingsReadable: true}, path
}

func TestWhatsNewShowsOnceAndRecordsTheRunningVersion(t *testing.T) {
	a, path := whatsNewApp(t, "0.0.9")
	a.offerWhatsNew()
	if len(a.notices) != 1 {
		t.Fatalf("notices = %+v, want one", a.notices)
	}
	n := a.notices[0]
	wantURL := "https://github.com/BABA983/vscroxy/releases/tag/v" + version.Number
	if n.level != noticeInfo || !n.sticky || n.text != locales.WhatsNew(version.Number) ||
		n.action != locales.ViewReleaseNotes() || n.openURL != wantURL {
		t.Fatalf("notice = %+v", n)
	}
	saved, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.LastRunVersion != version.Number {
		t.Fatalf("saved version = %q, want %q", saved.LastRunVersion, version.Number)
	}

	// The next launch has this version as its last known one: the notice
	// does not come back, and the file keeps the same value.
	next := &app{chosen: ui.NewSet[int](), settingsPath: path, saved: saved, lastRunVersion: saved.LastRunVersion, settingsReadable: true}
	next.offerWhatsNew()
	if len(next.notices) != 0 {
		t.Fatalf("the same version showed a notice: %+v", next.notices)
	}
	again, err := loadSettings(path)
	if err != nil || again.LastRunVersion != version.Number {
		t.Fatalf("saved after the second launch = %+v, %v", again, err)
	}
}

func TestWhatsNewStaysSilentForFirstInstallSameVersionAndDowngrade(t *testing.T) {
	for _, tc := range []struct {
		name     string
		previous string
	}{
		{"first install", ""},
		{"same version", version.Number},
		{"downgrade", "999.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, path := whatsNewApp(t, tc.previous)
			a.offerWhatsNew()
			if len(a.notices) != 0 {
				t.Fatalf("notice for %s: %+v", tc.name, a.notices)
			}
			saved, err := loadSettings(path)
			if err != nil || saved.LastRunVersion != version.Number {
				t.Fatalf("saved version = %q, %v; want %q", saved.LastRunVersion, err, version.Number)
			}
		})
	}
}

func TestWhatsNewDoesNotRecordAVersionBeforeItsNoticeIsPosted(t *testing.T) {
	a, path := whatsNewApp(t, "0.0.9")
	a.offerWhatsNewWith(func(notice) bool { return false })
	if len(a.notices) != 0 || a.lastRunVersion != "0.0.9" {
		t.Fatalf("notices = %+v, last run = %q", a.notices, a.lastRunVersion)
	}
	saved, err := loadSettings(path)
	if err != nil || saved.LastRunVersion != "0.0.9" {
		t.Fatalf("saved version = %q, %v; want the old one", saved.LastRunVersion, err)
	}
}

func TestWhatsNewLeavesUnreadableSettingsUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	damaged := "{damaged"
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{chosen: ui.NewSet[int](), settingsPath: path}
	a.offerWhatsNew()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != damaged {
		t.Fatalf("settings = %q, %v; want the file left as it was", data, err)
	}
	if len(a.notices) != 0 {
		t.Fatalf("notice from unreadable settings: %+v", a.notices)
	}
}

func TestWhatsNewActionOpensTheReleasePageThroughTheWindow(t *testing.T) {
	a := workspaceApp()
	a.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	a.settingsReadable = true
	a.lastRunVersion = "0.0.9"
	a.offerWhatsNew()
	label := locales.In("en-US").ViewReleaseNotes()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts %v)", label, err, tt.Texts())
	}
	if urls := tt.OpenedURLs(); !slices.Contains(urls, releasePage(version.Number)) {
		t.Fatalf("opened URLs = %v, want %q", urls, releasePage(version.Number))
	}
}

func TestLastRunVersionIsNotSharedThroughConfigurationBundles(t *testing.T) {
	a := workspaceApp()
	a.lastRunVersion, a.saved.LastRunVersion = "0.0.9", "0.0.9"
	a.updateCheck = false // the other local choice stripped on export
	bundle, _ := a.exportConfig()
	if bundle.Settings == nil || bundle.Settings.LastRunVersion != "" || bundle.Settings.DisableUpdateCheck {
		t.Fatalf("export carried local settings: %+v", bundle.Settings)
	}

	// Even a bundle that does carry a version must not change this computer's
	// last known version when its settings are imported.
	bundle.Settings.LastRunVersion = "999.0.0"
	if err := a.applySettings(*bundle.Settings); err != nil {
		t.Fatal(err)
	}
	if a.lastRunVersion != "0.0.9" || a.saved.LastRunVersion != "0.0.9" {
		t.Fatalf("import changed the last run: live %q, saved %q", a.lastRunVersion, a.saved.LastRunVersion)
	}
}

type testUpdateSource struct {
	enabled bool
	found   *appUpdate
}

func (s testUpdateSource) Enabled() bool { return s.enabled }

func (s testUpdateSource) Check(context.Context) (*appUpdate, error) { return s.found, nil }

func TestEnabledUpdaterOffersInstallAndRestart(t *testing.T) {
	a := workspaceApp()
	found := &appUpdate{version: "999.0.0", install: func(context.Context, func(int64, int64)) error {
		return nil
	}}
	a.updater = testUpdateSource{enabled: true, found: found}
	// The Enabled build takes MyGo's updater path even for a manual check.
	a.checkForUpdate(true)
	if len(a.notices) != 1 {
		t.Fatalf("notices = %+v", a.notices)
	}
	n := a.notices[0]
	if !n.sticky || n.text != locales.UpdateAvailable("999.0.0") || n.action != locales.InstallAndRestart() {
		t.Fatalf("notice = %+v", n)
	}
	if a.foundUpdate != found {
		t.Fatalf("tray offer = %+v, want the found update", a.foundUpdate)
	}
	items := a.trayMenu().Items()
	if len(items) < 2 || items[0].ID != "tray.show" || items[1].ID != "tray.update" {
		t.Fatalf("tray items = %+v, want the update right after Show", items)
	}
}

func TestInstalledUpdateRelaunchesOnlyAfterTheQuitSucceeds(t *testing.T) {
	t.Run("shutdown succeeded", func(t *testing.T) {
		a := workspaceApp()
		a.relaunchAfterQuit = true
		relaunches, quits := 0, 0
		a.relaunchApp = func() { relaunches++ }
		a.quitApp = func() { quits++ }
		a.finishQuit(nil)
		if relaunches != 1 || quits != 0 || a.relaunchAfterQuit {
			t.Fatalf("relaunches = %d, quits = %d, pending = %v", relaunches, quits, a.relaunchAfterQuit)
		}
	})

	t.Run("quit refused", func(t *testing.T) {
		a := workspaceApp()
		a.relaunchAfterQuit = true
		a.quitError = func(error) {}
		relaunches, quits := 0, 0
		a.relaunchApp = func() { relaunches++ }
		a.quitApp = func() { quits++ }
		a.finishQuit(errors.Join(lifecycle.ErrShutdownAborted, errors.New("authorization denied")))
		if relaunches != 0 || quits != 0 || a.relaunchAfterQuit {
			t.Fatalf("relaunches = %d, quits = %d, pending = %v", relaunches, quits, a.relaunchAfterQuit)
		}
		if len(a.notices) == 0 || a.notices[len(a.notices)-1].text != locales.UpdateRunsAtNextLaunch() {
			t.Fatalf("notices = %+v, want the next-launch message", a.notices)
		}
	})
}

func TestManualCheckIgnoresARequestWhileOneIsInFlight(t *testing.T) {
	a := workspaceApp()
	started, release := make(chan struct{}), make(chan struct{})
	finished := make(chan struct{}, 2)
	var calls atomic.Int32
	latest := func(context.Context) (update.Release, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release // hold the first lookup in flight
		}
		return update.Release{Tag: "v" + version.Number}, nil
	}
	done := func() { finished <- struct{}{} }

	waitSignal := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}

	a.manualUpdateCheckWith(latest, done)
	waitSignal(started, "the first lookup never started")
	a.manualUpdateCheckWith(latest, done)
	if got := calls.Load(); got != 1 {
		t.Fatalf("overlapping request called the lookup %d times, want 1", got)
	}
	close(release)
	waitSignal(finished, "the first check did not finish and clear the guard")

	a.manualUpdateCheckWith(latest, done)
	waitSignal(finished, "the next check did not finish")
	if got := calls.Load(); got != 2 {
		t.Fatalf("lookup calls = %d after a completed check, want 2", got)
	}
}

// The update dialog shows the download as it goes. Cancel stops a download
// and closes the dialog; once every byte is in, Cancel is disabled and a
// finished install restarts the app.
func TestUpdateDialogCancelsTheDownloadOnly(t *testing.T) {
	a := workspaceApp()
	a.visible, a.picked = nil, -1
	// The worker's updates reach this goroutine as they reach the UI thread.
	main := make(chan func(), 64)
	a.quitOnMain = func(fn func()) { main <- fn }
	tt := newTester(t, a.view, 1280, 800)
	until := func(what string, done func() bool) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for !done() {
			select {
			case fn := <-main:
				fn()
			case <-timeout:
				t.Fatal(what)
			}
		}
		tt.Frame()
	}
	progress := make(chan func(int64, int64), 1)
	finish := make(chan error)
	found := &appUpdate{version: "999.0.0", install: func(ctx context.Context, report func(int64, int64)) error {
		progress <- report
		select {
		case err := <-finish:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}}

	a.installUpdate(found)
	(<-progress)(400<<10, 1100<<10)
	until("the download status never arrived", func() bool { return a.updateRun.done > 0 })
	if !tt.HasText(locales.UpdateDownloading("400.0 KB", "1.1 MB")) {
		t.Fatalf("the dialog lacks the download status: %q", tt.Texts())
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	until("Cancel did not stop the download", func() bool { return !a.updateInstalling })
	tt.Advance(300 * time.Millisecond) // the dialog's exit
	if a.updateRun.open || tt.HasText(locales.InstallingUpdate("999.0.0")) || a.relaunchAfterQuit {
		t.Fatalf("a cancelled download left %+v; texts %v", a.updateRun, tt.Texts())
	}

	a.installUpdate(found)
	(<-progress)(1100<<10, 1100<<10)
	until("the finished download never arrived", func() bool { return a.updateRun.downloaded() })
	_ = tt.Click(locales.Cancel())
	tt.Frame()
	if !tt.HasText(locales.UpdateInstallingStep()) || !a.updateInstalling {
		t.Fatalf("Cancel stopped a finished download: %q", tt.Texts())
	}
	finish <- nil
	until("the install did not finish", func() bool { return a.updateRun.restarting })
	if !tt.HasText(locales.UpdateRestarting()) {
		t.Fatalf("the dialog lacks Restarting: %q", tt.Texts())
	}
	// The quit and relaunch that follow are TestInstalledUpdateRelaunches….
	until("the install did not ask for a relaunch", func() bool { return a.relaunchAfterQuit })
}
