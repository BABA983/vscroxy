package app

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// fakeSystemProxy stands in for the OS: it records writes and answers readbacks
// from the configuration those writes would leave behind, so these tests never
// change this machine's settings.
type fakeSystemProxy struct {
	check    system.ProxyCheck
	writes   int
	lastOn   bool
	lastAddr string
	writeErr error
	block    chan struct{} // when set, a write waits for it to be closed
	reads    int
}

func (f *fakeSystemProxy) read(target string) system.ProxyCheck {
	f.reads++
	check := f.check
	check.Target = target
	return check
}

func (f *fakeSystemProxy) write(on bool, addr string) error {
	if f.block != nil {
		<-f.block
	}
	f.writes++
	f.lastOn, f.lastAddr = on, addr
	return f.writeErr
}

// proxyTestApp is an app with a live capture listener whose system proxy calls
// are faked.
func proxyTestApp(t *testing.T, fake *fakeSystemProxy) *app {
	t.Helper()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	if fake.block != nil {
		t.Cleanup(func() {
			select {
			case <-fake.block:
			default:
				close(fake.block)
			}
		})
	}
	a := workspaceApp()
	a.srv = srv
	a.systemProxy.read, a.systemProxy.write = fake.read, fake.write
	return a
}

// settleProxy waits for the panel's worker and lets the view apply its result.
// The worker reports through the channel the panel drains, so no test sleeps.
func settleProxy(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	s := &a.systemProxy
	if s.checking || s.applying {
		select {
		case result := <-s.pending:
			s.pending <- result
		case <-t.Context().Done():
			t.Fatal("system proxy operation did not finish")
		}
	}
	tt.Frame()
}

// openProxySettings opens the Settings window on the Proxy tab the way a user
// does, so the check that entering the tab starts is part of the test.
func openProxySettings(t *testing.T, tt *ui.Tester) {
	t.Helper()
	openSettingsFromBar(t, tt)
	if err := tt.Click("Proxy"); err != nil {
		t.Fatal(err)
	}
}

func manualProxy(t *testing.T, scope, addr string) system.ProxyConfig {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	ep := system.ProxyEndpoint{Enabled: true, Host: host, Port: n}
	return system.ProxyConfig{Scope: scope, Mode: system.ProxyModeManual, HTTP: ep, HTTPS: ep}
}

// The system proxy is one row: the name, the switch that changes the OS,
// what the OS says, and the check. A separate Status row above it only
// repeated the label.
func TestProxySettingsReadAsOneRow(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	toggle, ok := tt.Find(locales.UseThisAppsProxy())
	if !ok {
		t.Fatalf("no system proxy switch: %q", tt.Texts())
	}
	status, ok := tt.Find("No system proxy is set")
	if !ok {
		t.Fatalf("no status beside the switch: %q", tt.Texts())
	}
	if status.Y >= toggle.Y+toggle.H || toggle.Y >= status.Y+status.H {
		t.Fatalf("the status sits on its own row: switch %+v, status %+v", toggle, status)
	}
}

func TestProxySettingsCheckTheOSOnEntry(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{
		Status:  system.ProxyMatches,
		Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", "127.0.0.1:7890")},
	}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	if fake.reads != 1 {
		t.Fatalf("entering Proxy read the OS %d times, want once", fake.reads)
	}
	if !tt.HasText("HTTP and HTTPS point at this app") {
		t.Fatalf("a matching configuration was not reported: %q", tt.Texts())
	}
	if !tt.HasText("Wi-Fi points at 127.0.0.1:7890; the other 0 have no proxy") {
		t.Fatalf("the panel did not show what the OS holds: %q", tt.Texts())
	}
	if !tt.HasText("Read from this computer's OS settings") {
		t.Fatalf("the panel must separate OS verification from application behavior: %q", tt.Texts())
	}
}

func TestProxySettingsFastChecksReadOncePerVisit(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	view := a.view
	// Opening Settings again after closing its tab reopens it on Proxy.
	visits := [][]string{{"Settings", "Proxy"}, {"General", "Proxy"}, {"Close tab: Settings", "Settings"}}
	tt := ui.NewTester(func(c *ui.Context) {
		// Force the worker to finish before the next build drains its
		// result, even if the panel has not drawn for this visit yet.
		if a.systemProxy.checking {
			select {
			case result := <-a.systemProxy.pending:
				a.systemProxy.pending <- result
			case <-t.Context().Done():
				t.Fatal("system proxy check did not finish")
			}
		}
		view(c)
	}, 1280, 800)
	for visit, labels := range visits {
		for _, label := range labels {
			// The bar carries no settings button: opening Settings
			// starts at the ⋯ menu, where the window offers it.
			if label == "Settings" {
				openSettingsFromBar(t, tt)
				continue
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		settleProxy(t, a, tt)
		tt.Frame() // ordinary redraws must not start another check
		if fake.reads != visit+1 || fake.writes != 0 {
			t.Fatalf("visit %d: reads = %d, writes = %d; want one read per visit and no writes", visit+1, fake.reads, fake.writes)
		}
		if !tt.HasText("No system proxy is set") {
			t.Fatalf("the completed check was not shown: %q", tt.Texts())
		}
	}
	// Opening Settings on the active Proxy tab must still refresh it.
	a.openSettings(1)
	tt.Frame()
	settleProxy(t, a, tt)
	if fake.reads != len(visits)+1 || fake.writes != 0 {
		t.Fatalf("opening the active tab: reads = %d, writes = %d; want one additional read and no writes", fake.reads, fake.writes)
	}
}

func TestProxySettingsDistinguishEveryOSState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		check   system.ProxyCheck
		status  string
		details []string
	}{
		{
			name:    "off",
			check:   system.ProxyCheck{Status: system.ProxyOff, Configs: []system.ProxyConfig{{Scope: "Wi-Fi"}}},
			status:  "No system proxy is set",
			details: []string{"1 network service has no proxy"},
		},
		{
			name:    "elsewhere",
			check:   system.ProxyCheck{Status: system.ProxyMismatch, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", "10.0.0.2:8080")}},
			status:  "Points at another proxy",
			details: []string{"Wi-Fi points at 10.0.0.2:8080; the other 0 have no proxy"},
		},
		{
			name: "automatic",
			check: system.ProxyCheck{Status: system.ProxyAutomatic, Configs: []system.ProxyConfig{
				{Scope: "Wi-Fi", Mode: system.ProxyModeAutomatic, PAC: "http://pac.example/proxy.pac"},
			}},
			status:  "Automatic configuration takes precedence",
			details: []string{"1 network service has no proxy"},
		},
		{
			name:    "unreadable",
			check:   system.ProxyCheck{Status: system.ProxyUnknown, Err: errors.New("gsettings not found")},
			status:  "Could not read OS settings",
			details: []string{"Read failed: gsettings not found"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := proxyTestApp(t, &fakeSystemProxy{check: tc.check})
			tt := ui.NewTester(a.view, 1280, 800)
			openProxySettings(t, tt)
			settleProxy(t, a, tt)
			if !tt.HasText(tc.status) {
				t.Fatalf("status %q missing: %q", tc.status, tt.Texts())
			}
			for _, detail := range tc.details {
				if !tt.HasText(detail) {
					t.Fatalf("detail %q missing: %q", detail, tt.Texts())
				}
			}
		})
	}
}

func TestSystemProxyTakeBackChipFollowsTheInjectedCheck(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	// Not owned: the focus and timer path must not read the OS.
	a.monitorSystemProxy()
	if fake.reads != 0 {
		t.Fatalf("an unowned proxy was checked %d times, want none", fake.reads)
	}

	s := &a.systemProxy
	s.ownedTarget = a.srv.Addr()
	s.ownedNow.Store(true)
	s.checked = true
	s.check = system.ProxyCheck{Status: system.ProxyMatches, Target: a.srv.Addr()}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if tt.HasText(locales.SystemProxyChangedTakeBack()) {
		t.Fatal("a matching owned proxy showed the take-back chip")
	}

	// The machine changes the proxy behind the app's back.
	fake.check = system.ProxyCheck{Status: system.ProxyMismatch, Configs: []system.ProxyConfig{
		manualProxy(t, "Wi-Fi", "10.0.0.2:8080"),
	}}
	a.monitorSystemProxy()
	settleProxy(t, a, tt)
	if !tt.HasText(locales.SystemProxyChangedTakeBack()) {
		t.Fatalf("take-back chip missing after the check found %v: %q", s.check.Status, tt.Texts())
	}
	if _, reason := a.traySystemProxy(); reason == "" || chipTip(a) != reason {
		t.Fatalf("chip tip %q does not match the tray's reason %q", chipTip(a), reason)
	}

	fake.check = system.ProxyCheck{Status: system.ProxyMatches, Target: a.srv.Addr()}
	if err := tt.Click(locales.TakeBackSystemProxy()); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if fake.writes != 1 || !fake.lastOn || fake.lastAddr != a.srv.Addr() {
		t.Fatalf("writes = %d, on = %v, addr = %q; want one enable for %q", fake.writes, fake.lastOn, fake.lastAddr, a.srv.Addr())
	}
	if tt.HasText(locales.SystemProxyChangedTakeBack()) {
		t.Fatalf("the chip stayed after a successful take-back: %q", tt.Texts())
	}
}

// chipTip is the take-back chip's tooltip, the same reason the tray shows.
func chipTip(a *app) string {
	for _, chip := range a.footerChips(nil) {
		if chip.id == "system-proxy-changed" {
			return chip.tip
		}
	}
	return ""
}

func TestEnableSystemProxyWritesThenVerifies(t *testing.T) {
	fake := &fakeSystemProxy{
		check: system.ProxyCheck{Status: system.ProxyOff, Configs: []system.ProxyConfig{{Scope: "Wi-Fi"}}},
		block: make(chan struct{}),
	}
	a := proxyTestApp(t, fake)
	addr := a.srv.Addr()
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)

	if err := tt.Click("Use this app’s proxy"); err != nil {
		t.Fatal(err)
	}
	if !a.systemProxy.applying || !tt.HasText("Applying to the OS…") {
		t.Fatalf("a pending write must show that it is running: %q", tt.Texts())
	}
	// A second click, from the button or from elsewhere, must not write again
	// while the first write is in flight.
	if err := tt.Click("Use this app’s proxy"); err != nil {
		t.Fatal(err)
	}
	a.setSystemProxy(true)
	if fake.writes != 0 {
		t.Fatalf("a pending write ran %d times", fake.writes)
	}

	// The OS would hold the new address once the write finishes.
	fake.check = system.ProxyCheck{Status: system.ProxyMatches, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", addr)}}
	close(fake.block)
	settleProxy(t, a, tt)

	if fake.writes != 1 || !fake.lastOn || fake.lastAddr != addr {
		t.Fatalf("writes = %d, on = %v, addr = %q; want one enable for %q", fake.writes, fake.lastOn, fake.lastAddr, addr)
	}
	if fake.reads != 2 {
		t.Fatalf("read the OS %d times, want a check on entry and one after the change", fake.reads)
	}
	if a.systemProxy.writeErr != nil || a.systemProxy.check.Status != system.ProxyMatches {
		t.Fatalf("state = %+v, want the verified configuration", &a.systemProxy)
	}
	if !tt.HasText("HTTP and HTTPS point at this app") {
		t.Fatalf("the panel did not keep the verified result: %q", tt.Texts())
	}
	if a.message != "System proxy: HTTP and HTTPS now point at "+addr {
		t.Fatalf("message = %q, want the verified address", a.message)
	}
}

func TestEnableSystemProxyReportsWhatTheOSStillHolds(t *testing.T) {
	for _, tc := range []struct {
		name    string
		check   system.ProxyCheck
		message string
		status  string
	}{
		{
			name:    "automatic configuration wins",
			check:   system.ProxyCheck{Status: system.ProxyAutomatic, Configs: []system.ProxyConfig{{Scope: "Wi-Fi", Mode: system.ProxyModeAutomatic}}},
			message: "System proxy: automatic configuration still takes precedence",
			status:  "Automatic configuration takes precedence",
		},
		{
			name:    "another proxy is applied",
			check:   system.ProxyCheck{Status: system.ProxyMismatch, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", "10.0.0.2:8080")}},
			message: "System proxy: OS settings still point elsewhere",
			status:  "Points at another proxy",
		},
		{
			name:    "unreadable afterwards",
			check:   system.ProxyCheck{Status: system.ProxyUnknown, Err: errors.New("networksetup not found")},
			message: "System proxy: change sent; OS settings could not be read",
			status:  "Could not read OS settings",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
			a := proxyTestApp(t, fake)
			tt := ui.NewTester(a.view, 1280, 800)
			openProxySettings(t, tt)
			settleProxy(t, a, tt)
			fake.check = tc.check
			if err := tt.Click("Use this app’s proxy"); err != nil {
				t.Fatal(err)
			}
			settleProxy(t, a, tt)
			if a.message != tc.message {
				t.Fatalf("message = %q, want %q", a.message, tc.message)
			}
			if !tt.HasText(tc.status) {
				t.Fatalf("status %q missing: %q", tc.status, tt.Texts())
			}
		})
	}
}

func TestSystemProxyWriteFailureStaysVisible(t *testing.T) {
	fake := &fakeSystemProxy{
		check:    system.ProxyCheck{Status: system.ProxyOff},
		writeErr: errors.New("authorization denied"),
	}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	if err := tt.Click("Use this app’s proxy"); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if !tt.HasText("Change failed") || !tt.HasText("Change failed: authorization denied") {
		t.Fatalf("a failed change must stay in the panel: %q", tt.Texts())
	}
	if a.message != "System proxy: authorization denied" {
		t.Fatalf("message = %q", a.message)
	}
}

func TestDisableSystemProxyVerifiesThatItIsOff(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyMatches}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	fake.check = system.ProxyCheck{Status: system.ProxyOff, Configs: []system.ProxyConfig{{Scope: "Wi-Fi"}}}
	if err := tt.Click("Use this app’s proxy"); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if fake.writes != 1 || fake.lastOn || fake.lastAddr != "" {
		t.Fatalf("writes = %d, on = %v, addr = %q; want one clear", fake.writes, fake.lastOn, fake.lastAddr)
	}
	if a.message != "System proxy: off in OS settings" {
		t.Fatalf("message = %q, want the verified off state", a.message)
	}
	if !tt.HasText("No system proxy is set") {
		t.Fatalf("the panel did not keep the off state: %q", tt.Texts())
	}
}

func TestDisableSystemProxyReportsAnotherProxy(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyMatches}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	fake.check = system.ProxyCheck{Status: system.ProxyMismatch, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", "10.0.0.2:8080")}}
	if err := tt.Click("Use this app’s proxy"); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if a.message != "System proxy: another proxy is still configured" {
		t.Fatalf("message = %q; turning this app's proxy off must not claim the machine has none", a.message)
	}
}

func TestCheckAgainReadsTheOSWithoutChangingIt(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	fake.check = system.ProxyCheck{Status: system.ProxyMatches, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", a.srv.Addr())}}
	if err := tt.Click("Check again"); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if fake.reads != 2 || fake.writes != 0 {
		t.Fatalf("reads = %d, writes = %d; checking must read only", fake.reads, fake.writes)
	}
	if !tt.HasText("HTTP and HTTPS point at this app") {
		t.Fatalf("checking again did not refresh the verdict: %q", tt.Texts())
	}
}

func TestSystemProxyNeedsALiveListenerToEnable(t *testing.T) {
	a := workspaceApp()
	a.settingsOpen, a.settingsTab = true, 1
	a.setSystemProxy(true)
	if a.message != "System proxy: start capture successfully first" {
		t.Fatalf("message = %q; an unstarted proxy must not change system settings", a.message)
	}
	if a.systemProxy.applying || a.systemProxy.pending != nil {
		t.Fatal("a refused enable must not start a worker")
	}
}

func TestProxySettingsReadTheOSOnEveryVisit(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	if err := tt.Click("Close tab: Settings"); err != nil {
		t.Fatal(err)
	}
	// The machine may have changed while Settings was closed.
	fake.check = system.ProxyCheck{Status: system.ProxyMatches, Configs: []system.ProxyConfig{manualProxy(t, "Wi-Fi", a.srv.Addr())}}
	openSettingsFromBar(t, tt)
	settleProxy(t, a, tt)
	if fake.reads != 2 {
		t.Fatalf("read the OS %d times, want a check on each visit", fake.reads)
	}
	if !tt.HasText("HTTP and HTTPS point at this app") {
		t.Fatalf("reopening Settings did not refresh the verdict: %q", tt.Texts())
	}
}

func TestProxySettingsRecheckWhenTheAddressChanges(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	tt := ui.NewTester(a.view, 1280, 800)
	openProxySettings(t, tt)
	settleProxy(t, a, tt)
	// The listener's address is what a verdict is about: a restarted capture
	// on another port must not keep describing the old one.
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a.srv = srv
	tt.Frame()
	settleProxy(t, a, tt)
	if fake.reads != 2 {
		t.Fatalf("read the OS %d times, want a check for the new address", fake.reads)
	}
	if a.systemProxy.check.Target != srv.Addr() {
		t.Fatalf("target = %q, want %q", a.systemProxy.check.Target, srv.Addr())
	}
}

func TestProxyQuitWaitsForAnInFlightEnable(t *testing.T) {
	const target = "127.0.0.1:7890"
	started, release := make(chan struct{}), make(chan struct{})
	enabled := false
	s := &proxySetup{clear: func(addr string) error {
		if addr != target {
			t.Errorf("cleanup target = %q, want %q", addr, target)
		}
		enabled = false
		return nil
	}}
	written := make(chan error, 1)
	go func() {
		written <- s.change(true, target, func(bool, string) error {
			close(started)
			<-release
			enabled = true
			return nil
		})
	}()
	<-started
	closed := make(chan error, 1)
	go func() { closed <- s.close() }()
	select {
	case err := <-closed:
		close(release)
		t.Fatalf("quit completed before the enable finished: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("quit left the proxy enabled after its listener would have closed")
	}
	if err := s.change(true, target, func(bool, string) error {
		enabled = true
		return nil
	}); err == nil || enabled {
		t.Fatal("a late enable was allowed after quit cleanup")
	}
}

func TestProxyQuitCleansPartialWritesAndCanRetry(t *testing.T) {
	enabled := false
	denied := errors.New("authorization denied")
	cleanupErr := denied
	s := &proxySetup{clear: func(string) error {
		if cleanupErr != nil {
			return cleanupErr
		}
		enabled = false
		return nil
	}}
	if err := s.change(true, "127.0.0.1:7890", func(bool, string) error {
		enabled = true // one service changed before the next helper failed
		return denied
	}); !errors.Is(err, denied) {
		t.Fatalf("enable error = %v", err)
	}
	if err := s.close(); !errors.Is(err, denied) || !enabled {
		t.Fatalf("cleanup error = %v; failed cleanup must not claim success", err)
	}
	cleanupErr = nil
	if err := s.close(); err != nil || enabled {
		t.Fatalf("retry error = %v, enabled = %v", err, enabled)
	}
	s.clear = func(string) error { t.Fatal("completed cleanup must not run again"); return nil }
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
}

func TestProxyQuitWithoutOwnershipLeavesSystemSettingsAlone(t *testing.T) {
	s := &proxySetup{clear: func(string) error {
		t.Fatal("quitting without enabling the proxy must not change OS settings")
		return nil
	}}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
}

func TestMissingKDEHelperReachesTheUserInTheirLanguage(t *testing.T) {
	a := workspaceApp()
	a.reportSystemProxyError(fmt.Errorf("%w: kwriteconfig6 or kwriteconfig5 not found", system.ErrKDEHelpersMissing))
	if len(a.notices) != 1 {
		t.Fatalf("notices = %+v, want one explanation", a.notices)
	}
	if got := a.notices[0].text; got != locales.SystemProxyKdeToolsMissing() {
		t.Fatalf("notice = %q, want %q", got, locales.SystemProxyKdeToolsMissing())
	}
	if a.notices[0].level != noticeError {
		t.Fatalf("notice level = %v, want an error", a.notices[0].level)
	}
}

func TestLockedKDEKeyReachesTheUser(t *testing.T) {
	a := workspaceApp()
	a.reportSystemProxyError(&system.KDELockedError{Key: "NoProxyFor"})
	want := locales.SystemProxyKdeKeyLocked("NoProxyFor")
	if len(a.notices) != 1 || a.notices[0].text != want || a.notices[0].level != noticeError {
		t.Fatalf("notices = %+v, want one error saying %q", a.notices, want)
	}
	if !strings.Contains(a.notices[0].detail, "NoProxyFor") {
		t.Fatalf("error detail does not name the key: %q", a.notices[0].detail)
	}
}

func TestLockedKDEGroupReachesTheUserInChinese(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := workspaceApp()
	a.reportSystemProxyError(&system.KDELockedError{Key: "httpProxy", Group: "Proxy Settings"})
	want := locales.In("zh-Hans").SystemProxyKdeGroupLocked("Proxy Settings", "httpProxy")
	if len(a.notices) != 1 || a.notices[0].text != want || a.notices[0].level != noticeError {
		t.Fatalf("notices = %+v, want one error saying %q", a.notices, want)
	}
	if !strings.Contains(a.notices[0].text, "管理员") {
		t.Fatalf("Chinese notice does not say an administrator locked it: %q", a.notices[0].text)
	}
}

func TestLockedKDEWriteFromGuardIsReported(t *testing.T) {
	a := workspaceApp()
	locked := &system.KDELockedError{Key: "NoProxyFor"}
	a.systemProxy.applying = true
	a.systemProxy.pending = make(chan proxyResult, 1)
	a.systemProxy.pending <- proxyResult{wrote: true, applied: locked}
	a.drainSystemProxy()
	if a.systemProxy.applying || a.systemProxy.writeErr != locked {
		t.Fatalf("applying = %v, writeErr = %v; want the locked failure recorded", a.systemProxy.applying, a.systemProxy.writeErr)
	}
	want := locales.SystemProxyKdeKeyLocked("NoProxyFor")
	for _, notice := range a.notices {
		if notice.text == want && notice.level == noticeError {
			return
		}
	}
	t.Fatalf("notices = %+v, want an error saying %q", a.notices, want)
}

// Reset releases this session's proxy first, then clears whatever fixed proxy
// is left, even with the toggle already off. A release that fails stops there:
// clearing over a session still holding the OS would orphan its journal.
func TestResetSystemProxyReleasesThenClears(t *testing.T) {
	for _, releaseErr := range []error{nil, errors.New("authorization denied")} {
		fake := &fakeSystemProxy{writeErr: releaseErr, check: system.ProxyCheck{Status: system.ProxyOff}}
		a := proxyTestApp(t, fake)
		var order []string
		write := a.systemProxy.write
		a.systemProxy.write = func(on bool, addr string) error { order = append(order, "release"); return write(on, addr) }
		a.systemProxy.clearAll = func() error { order = append(order, "clear"); return nil }
		tt := ui.NewTester(a.view, 1280, 800)
		a.resetSystemProxy()
		settleProxy(t, a, tt)
		want := []string{"release", "clear"}
		if releaseErr != nil {
			want = want[:1]
		}
		if !slices.Equal(order, want) || fake.lastOn {
			t.Errorf("release error %v: calls %v (on=%v), want %v", releaseErr, order, fake.lastOn, want)
		}
	}
}

// A reset that arrives while a check holds the OS, as a menu click does when
// refocusing the window starts one, runs once the check answers.
func TestResetSystemProxyWaitsForACheckInFlight(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a := proxyTestApp(t, fake)
	cleared := false
	a.systemProxy.clearAll = func() error { cleared = true; return nil }
	tt := ui.NewTester(a.view, 1280, 800)
	a.checkSystemProxy(false)
	if !a.systemProxy.checking {
		t.Fatal("no check in flight")
	}
	a.resetSystemProxy()
	settleProxy(t, a, tt)
	settleProxy(t, a, tt)
	if !cleared {
		t.Fatal("the reset was dropped")
	}
}
