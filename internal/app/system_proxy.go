package app

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"sync"
	"sync/atomic"
	"time"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// proxyResult is what a worker returns: the write it attempted, if any, and the
// OS configuration read back afterwards.
type proxyResult struct {
	wrote   bool
	on      bool
	applied error
	check   system.ProxyCheck
	// auto marks a write that takes the proxy back over from the intent a
	// previous run left on, so its failures are reported, not just shown.
	auto bool
}

// proxySetup is the System proxy section's state. Only the UI accesses these
// fields; a worker returns its result through pending. A check and a write
// never run at once, so the panel can say what the OS holds at every moment.
type proxySetup struct {
	check    system.ProxyCheck
	checked  bool
	checking bool
	applying bool
	writeErr error
	pending  chan proxyResult
	// shown records that the panel was drawn last frame, so entering it again
	// reads the OS again.
	shown bool
	// read and write stand in for the system package in tests, which must never
	// change the machine. Nil uses the real calls.
	read  func(target string) system.ProxyCheck
	write func(on bool, addr string) error
	clear func(addr string) error
	// clearAll stands in for system.ClearProxy in a reset.
	clearAll func() error

	// Protect the OS write and its ownership together, including writes whose
	// UI result has not been drained when the user quits.
	mu          sync.Mutex
	session     *system.ProxySession
	ownedTarget string
	ownedNow    atomic.Bool
	closing     bool
	// resumePending says the remembered system proxy waits for a check in
	// flight, whose readback a write would race. autoEnable marks the next
	// write as one that takes the proxy back over across launches.
	resumePending bool
	autoEnable    bool
	// takeBackPending says the footer's Take back was pressed while a check
	// or write held the OS; it runs once that operation finishes.
	takeBackPending bool
	// resetPending is the same for Reset System Proxy, which a menu click
	// sends just as refocusing the window starts a check of an owned proxy.
	resetPending bool
}

// systemProxyTarget is the address applications are pointed at: the capture
// listener's address, which the server keeps while it is stopped.
func (a *app) systemProxyTarget() string {
	if a.srv == nil {
		return ""
	}
	return a.srv.Addr()
}

// systemProxyCheckEvery is how often this app looks again at a system proxy
// it owns. The machine may change it outside the app: another app, a VPN, a
// network switch.
const systemProxyCheckEvery = 15 * time.Second

// watchSystemProxy rechecks an owned system proxy every 15 seconds. A check
// reads the OS off the UI thread and never overlaps another, so a slow
// networksetup cannot pile up behind its own timer. Nothing is scheduled when
// this app does not own the proxy, and the loop ends once quitting starts.
func (a *app) watchSystemProxy() {
	go guarded(func() {
		ticker := time.NewTicker(systemProxyCheckEvery)
		defer ticker.Stop()
		for range ticker.C {
			if a.quitting() {
				return
			}
			if a.win == nil {
				continue
			}
			a.win.Update(func() { a.monitorSystemProxy() })
		}
	})
}

// monitorSystemProxy is the focus and timer path: check only what this app
// owns, and never start a second check or a check during a write.
func (a *app) monitorSystemProxy() {
	s := &a.systemProxy
	if a.quitting() || !s.owned() || s.checking || s.applying {
		return
	}
	a.checkSystemProxy(false)
}

// takeBackSystemProxy is the footer chip's action. A check or a write already
// in flight owns the OS until it answers; the click is remembered and runs
// then, so a click can never be silently dropped.
func (a *app) takeBackSystemProxy() {
	s := &a.systemProxy
	if s.checking || s.applying {
		s.takeBackPending = true
		return
	}
	a.setSystemProxy(true)
}

// checkSystemProxy reads the machine's proxy configuration off the UI thread.
// Diagnostics pass false: observing settings must not restore a prior session.
func (a *app) checkSystemProxy(recoverInterrupted bool) {
	s := &a.systemProxy
	if s.checking || s.applying {
		return
	}
	if s.pending == nil {
		s.pending = make(chan proxyResult, 1)
	}
	target, read, pending := a.systemProxyTarget(), s.read, s.pending
	path := a.proxyRecoveryPath()
	recover := recoverInterrupted && read == nil
	if read == nil {
		read = system.CheckProxy
	}
	s.checking = true
	a.syncTray(false)
	go guarded(func() {
		var recoveryErr error
		if recover {
			s.mu.Lock()
			if s.session == nil {
				recoveryErr = system.RecoverProxy(path)
			}
			s.mu.Unlock()
		}
		pending <- proxyResult{check: read(target), applied: recoveryErr}
		// The window may be hidden, where no frame drains the result: the
		// tray and a remembered takeover still need what the read found.
		// Update posts, so the worker never waits on a hidden window.
		if a.win != nil {
			a.win.Update(func() { a.drainSystemProxy() })
		}
		a.invalidate()
	})
}

func (a *app) proxyRecoveryPath() string {
	if a.settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsPath), "proxy-recovery.json")
}

// Called under proxySetup.mu. Disabling a session restores what it replaced;
// an explicit Disable without ownership still lets the user turn a proxy off.
func (a *app) writeSystemProxy(on bool, addr string) error {
	s := &a.systemProxy
	if on {
		if s.session != nil {
			if err := s.session.Restore(); err != nil {
				return err
			}
			s.session = nil
		}
		var err error
		s.session, err = system.BeginProxy(a.proxyRecoveryPath(), addr, a.systemProxyBypass, a.systemProxyBypassSet)
		return err
	}
	if s.session != nil {
		if err := s.session.Restore(); err != nil {
			return err
		}
		s.session = nil
		return nil
	}
	path := a.proxyRecoveryPath()
	if _, err := os.Stat(path); err == nil {
		return system.RecoverProxy(path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return system.ClearProxy()
}

// owned reports whether this session replaced the OS proxy, so a bypass edit
// should reapply it.
func (s *proxySetup) owned() bool {
	return s.ownedNow.Load()
}

// saveSystemProxyBypass persists the list written on the next enable. When
// this session owns the proxy, it is re-enabled so the OS gets the new list.
func (a *app) saveSystemProxyBypass() {
	a.systemProxyBypass = parseSystemProxyBypass(a.systemProxyBypassText)
	a.lastSave = time.Time{}
	if err := a.persistSettings(); err != nil {
		a.fail(locales.SaveSystemProxyBypass(), err)
		return
	}
	if a.systemProxy.owned() {
		a.setSystemProxy(true)
	}
	a.done(locales.SystemProxyBypassSaved())
}

func parseSystemProxyBypass(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		for _, part := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' }) {
			if part = strings.TrimSpace(part); part != "" && !strings.HasPrefix(part, "#") {
				out = append(out, part)
			}
		}
	}
	return out
}

// setSystemProxy turns the machine's proxy on or off, then reads the OS back so
// the panel reports what the system actually holds. The platform helpers may
// block on an authorization prompt, so they run off the UI thread.
func (a *app) setSystemProxy(on bool) {
	a.changeSystemProxy(on, false)
}

// resetSystemProxy turns the machine's proxy off whoever set it, as
// Proxyman's Reset Network Proxy does: it releases this session's proxy, which
// puts back what was there before, then clears the fixed servers that remain,
// such as those a crashed tool left pointing at a port nobody listens on.
func (a *app) resetSystemProxy() {
	s := &a.systemProxy
	if s.checking || s.applying {
		s.resetPending, s.takeBackPending = true, false
		return
	}
	a.changeSystemProxy(false, true)
}

func (a *app) changeSystemProxy(on, reset bool) {
	s := &a.systemProxy
	auto := s.autoEnable
	s.autoEnable = false
	if s.checking || s.applying || a.quitting() {
		return
	}
	var addr string
	if on {
		if a.srv == nil || !a.srv.Running() {
			a.warn(locales.SystemProxyStartCaptureSuccessfully())
			return
		}
		addr = a.srv.Addr()
	}
	// The choice is the user's, whatever the OS then does with it: a quit
	// releases the proxy, this stays for the next launch.
	a.rememberSystemProxy(on)
	if s.pending == nil {
		s.pending = make(chan proxyResult, 1)
	}
	write, read, pending := s.write, s.read, s.pending
	if write == nil {
		write = a.writeSystemProxy
	}
	if reset {
		release, clearAll := write, s.clearAll
		if clearAll == nil {
			clearAll = system.ClearProxy
		}
		write = func(_ bool, addr string) error {
			if err := release(false, addr); err != nil {
				return err
			}
			return clearAll()
		}
	}
	if read == nil {
		read = system.CheckProxy
	}
	target := a.systemProxyTarget()
	s.applying, s.writeErr = true, nil
	a.syncTray(false)
	go guarded(func() {
		applied := s.change(on, addr, write)
		applog.For("system-proxy").Debug("system proxy change applied", "on", on, "succeeded", applied == nil)
		pending <- proxyResult{wrote: true, on: on, auto: auto, applied: applied, check: read(target)}
		// The window may be hidden, where no frame drains the result: the
		// tray must show what happened, and a failure must reach notify.
		if a.win != nil {
			a.win.Update(func() { a.drainSystemProxy() })
		}
		a.invalidate()
	})
}

// rememberSystemProxy keeps what the user asked for, not what the OS did. The
// choice is about this launch's system proxy, so it is written now rather than
// at the settings debounce.
func (a *app) rememberSystemProxy(on bool) {
	if a.systemProxyOn == on {
		return
	}
	a.systemProxyOn = on
	a.bypassSettingsSave()
	// persistSettings reports a failed write itself; the session keeps the
	// choice either way, so the user is not fought while using the app.
	_ = a.persistSettings()
}

// resumeSystemProxy takes the system proxy over after capture starts when the
// user left it on. It uses the address the listener actually took, including a
// port the OS assigned when the preferred one was busy. A check in flight
// finishes first: a write during a read would race the readback, and a failed
// takeover must reach notify, not be dropped.
func (a *app) resumeSystemProxy() {
	s := &a.systemProxy
	if a.quitting() || !a.systemProxyOn || a.srv == nil || !a.srv.Running() || s.owned() {
		s.resumePending = false
		return
	}
	if s.checking || s.applying {
		s.resumePending = true
		return
	}
	s.resumePending = false
	s.autoEnable = true
	a.setSystemProxy(true)
}

func (s *proxySetup) change(on bool, addr string, write func(bool, string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return errors.New("application is quitting")
	}
	if on {
		// A failed helper can still have changed one protocol or service.
		s.ownedTarget = addr
		s.ownedNow.Store(true)
	}
	err := write(on, addr)
	if !on && err == nil {
		s.ownedTarget = ""
		s.ownedNow.Store(false)
	}
	return err
}

// close waits for an in-flight write before releasing our proxy. It is the
// graceful shutdown joiner, and is also called from OnQuit and the main defer
// as an idempotent fallback for native termination.
func (s *proxySetup) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	if s.ownedTarget == "" {
		return nil
	}
	var err error
	if s.clear != nil {
		err = s.clear(s.ownedTarget)
	} else if s.session != nil {
		err = s.session.Restore()
	}
	if err != nil {
		s.closing = false // keep capture alive; let the user repair/retry
		return err
	}
	s.session = nil
	s.ownedTarget = ""
	s.ownedNow.Store(false)
	return nil
}

// drainSystemProxy applies a finished worker's result to the panel.
func (a *app) drainSystemProxy() {
	s := &a.systemProxy
	select {
	case result := <-s.pending:
		s.check, s.writeErr = result.check, result.applied
		s.checked, s.checking, s.applying = true, false, false
		if result.wrote {
			switch {
			case result.applied != nil && result.auto:
				// The user left the proxy on for the next launch; a
				// takeover that fails is an error, not a passing status.
				a.fail(locales.SystemProxyStartupFailed(), result.applied)
			case result.applied == nil && result.auto && result.on && result.check.Status != system.ProxyMatches:
				// The write went through but the machine still does not
				// use this proxy: a script, another app or a failure.
				a.warn(proxyOutcome(result))
			default:
				a.inform(proxyOutcome(result))
			}
			_, locked := errors.AsType[*system.KDELockedError](result.applied)
			if errors.Is(result.applied, system.ErrKDEHelpersMissing) || locked {
				a.reportSystemProxyError(result.applied)
			}
		} else if result.applied != nil {
			a.reportSystemProxyError(result.applied)
		}
		a.syncTray(false)
		if s.resumePending {
			a.resumeSystemProxy()
		}
		if s.takeBackPending {
			s.takeBackPending = false
			a.setSystemProxy(true)
		}
		if s.resetPending {
			s.resetPending = false
			a.resetSystemProxy()
		}
	default:
	}
}

// reportSystemProxyError explains a failed KDE write or recovery with a
// localized notice instead of leaving only the helper's name on screen.
func (a *app) reportSystemProxyError(err error) {
	if errors.Is(err, system.ErrKDEHelpersMissing) {
		a.notify(notice{level: noticeError, text: locales.SystemProxyKdeToolsMissing(), detail: err.Error()})
		return
	}
	if locked, ok := errors.AsType[*system.KDELockedError](err); ok {
		text := locales.SystemProxyKdeKeyLocked(locked.Key)
		if locked.Group != "" {
			text = locales.SystemProxyKdeGroupLocked(locked.Group, locked.Key)
		}
		a.notify(notice{level: noticeError, text: text, detail: err.Error()})
		return
	}
	a.fail(locales.SystemProxyRecovery(), err)
}

// proxyOutcome words a write and its readback for the status bar.
func proxyOutcome(result proxyResult) string {
	if result.applied != nil {
		return locales.SystemProxyError(result.applied.Error())
	}
	if !result.on {
		switch result.check.Status {
		case system.ProxyOff:
			return locales.SystemProxyOff()
		case system.ProxyAutomatic:
			return locales.SystemProxyAutoOn()
		case system.ProxyUnknown:
			return locales.SystemProxyChangeSent()
		default:
			return locales.SystemProxyOtherConfigured()
		}
	}
	switch result.check.Status {
	case system.ProxyMatches:
		return locales.SystemProxyPointsAt(result.check.Target)
	case system.ProxyAutomatic:
		return locales.SystemProxyAutoPrecedence()
	case system.ProxyOff:
		return locales.SystemProxyStillNone()
	case system.ProxyUnknown:
		return locales.SystemProxyChangeSent()
	default:
		return locales.SystemProxyStillElsewhere()
	}
}

// systemProxyStatus is the panel's verdict in words.
func (a *app) systemProxyStatus(t *ui.Theme) (string, style.Color) {
	s := &a.systemProxy
	switch {
	case s.applying:
		return locales.ApplyingToTheOs(), t.TextMuted
	case s.checking:
		return locales.CheckingOsSettings(), t.TextMuted
	case !s.checked:
		return locales.NotCheckedYet(), t.TextMuted
	case s.writeErr != nil:
		return locales.ChangeFailed(), t.Danger
	case s.check.Status == system.ProxyUnknown:
		return locales.CouldNotReadOsSettings(), t.Warning
	case s.check.Status == system.ProxyMatches:
		return locales.HttpAndHttpsPointAt(), t.Success
	case s.check.Status == system.ProxyAutomatic:
		return locales.AutomaticConfigurationTakesPrecedence(), t.Warning
	case s.check.Status == system.ProxyOff:
		return locales.NoSystemProxyIsSet(), t.TextMuted
	default:
		return locales.PointsAtAnotherProxy(), t.Warning
	}
}

// proxyScopeLine spells one scope's configuration as it was read.
func proxyScopeLine(cfg system.ProxyConfig) string {
	switch cfg.Mode {
	case system.ProxyModeAutomatic:
		if cfg.PAC != "" {
			return cfg.Scope + " · automatic script " + cfg.PAC
		}
		return cfg.Scope + " · automatic discovery"
	case system.ProxyModeManual:
		return cfg.Scope + " · manual · HTTP " + cfg.HTTP.String() + " · HTTPS " + cfg.HTTPS.String()
	default:
		return cfg.Scope + " · no proxy"
	}
}

// systemProxyDetail is the one line under the status: the failure that matters,
// or what the OS holds for the address this app listens on. It always returns a
// line, so a result cannot change the height of the section.
func (a *app) systemProxyDetail(target string) (line, tooltip string) {
	s := &a.systemProxy
	held := make([]string, 0, len(s.check.Configs))
	for _, cfg := range s.check.Configs {
		held = append(held, proxyScopeLine(cfg))
	}
	scopes := strings.Join(held, " · ")
	switch {
	case s.writeErr != nil:
		line = locales.ChangeFailedWith(s.writeErr.Error())
	case s.check.Err != nil:
		line = locales.ReadFailedWith(s.check.Err.Error())
	case len(s.check.Configs) > 0:
		line = proxySummary(s.check.Configs)
	case target != "":
		line = locales.ThisAppProxyAddress(target)
	default:
		line = locales.CaptureHasNoAddressYet()
	}
	if scopes != "" {
		return line, line + " · " + scopes
	}
	return line, line
}

// proxySummary says in one line how many network services point at a proxy:
// the full list belongs in the tip, not in the panel.
func proxySummary(configs []system.ProxyConfig) string {
	var pointed []string
	for _, cfg := range configs {
		ep := cfg.HTTP
		if !ep.Enabled {
			ep = cfg.HTTPS
		}
		if ep.Enabled {
			pointed = append(pointed, cfg.Scope+" points at "+net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port)))
		}
	}
	switch len(pointed) {
	case 0:
		if len(configs) == 1 {
			return locales.N1NetworkServiceHasNo()
		}
		return locales.NetworkServicesNoProxy(len(configs))
	case 1:
		return locales.OtherNetworkServicesNoProxy(pointed[0], len(configs)-1)
	default:
		return locales.NetworkServicesAtProxy(len(pointed), len(configs))
	}
}

// systemProxyHint says why the switch cannot be used while capture is
// stopped, and otherwise what the OS holds.
func systemProxyHint(detail string, running bool) string {
	if !running {
		return locales.StartCaptureFirst() + " · " + detail
	}
	return detail + " · " + locales.ReadFromThisComputerS()
}

// systemProxySettings reports the machine's proxy configuration and offers the
// actions that change it. It verifies the OS setting, not whether applications
// use the proxy.
func (a *app) systemProxySettings(t *ui.Theme) {
	s := &a.systemProxy
	target := a.systemProxyTarget()
	// Check on every visit to the panel and when the address this app listens
	// on changes, so a verdict never describes a stale address or a stale
	// machine.
	entered := !s.shown
	s.shown = true
	if !s.checking && !s.applying && (entered || !s.checked || s.check.Target != target) {
		a.checkSystemProxy(true)
	}
	running := a.srv != nil && a.srv.Running()
	busy := s.checking || s.applying || a.quitting()
	status, statusColor := a.systemProxyStatus(t)
	detail, detailTip := a.systemProxyDetail(target)
	uikit.SettingsCard(locales.SystemProxy(), func() {
		// The switch stays at the row's trailing edge like every other
		// card row. The status and its check share the second line; the
		// OS's own summary follows as the quiet third line. The lines keep
		// SettingsCardRow's own padding and no gap: the title and the first
		// description line sit as close here as in every other row.
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.SettingsRowHeight), style.Padding(uikit.CardRowPaddingY, uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Center), style.BorderColor(t.Border), style.BorderWidth(0, 0, 1, 0)).
			Children(func() {
				left := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0))
				left.Children(func() {
					uikit.Body(locales.UseSystemProxy())
					if !running {
						// Stopped, one sentence says why the switch cannot be
						// used: the status and the check would only repeat it.
						uikit.Small(locales.StartCaptureToChangeThis()).TextColor(t.TextMuted)
						return
					}
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
						uikit.Small(status).TextColor(statusColor)
						if busy {
							uikit.Spinner(locales.SystemProxy())
						}
						// The status keeps the one spinner while a check
						// runs; Check again waits until it answers.
						if !busy {
							if uikit.SecondaryButton(locales.CheckAgain()).Clicked() {
								a.checkSystemProxy(true)
							}
						}
					})
					detailLine := uikit.Small(systemProxyHint(detail, running)).TextColor(t.TextMuted)
					if detailTip != "" {
						uikit.Tip(detailLine, systemProxyHint(detailTip, running))
					}
				})
				// One switch, not a pair of buttons that has to be read
				// to tell which way is left: the switch shows what the OS
				// holds, and turning it over is the change.
				on := s.check.Status == system.ProxyMatches
				toggle := uikit.SettingsSwitch(&on, locales.UseThisAppsProxy()).Disabled(!running || busy)
				if !running {
					uikit.Tip(toggle, locales.StartCaptureFirst())
				}
				if toggle.Changed() {
					a.setSystemProxy(on)
				}
			})
		a.settingBlock("proxy.systemBypass", locales.BypassList(), func() ui.Element {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			return ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Checkbox(&a.systemProxyBypassSet, locales.ReplaceSystemBypassList())
				uikit.TextArea(&a.systemProxyBypassText).Label(locales.SystemProxyBypassList()).Placeholder("localhost, *.internal.test, 10.0.0.0/8").Height(64).Font(uikit.FontMono).Radius(uikit.RadiusControl).Disabled(!a.systemProxyBypassSet)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.SaveBypassList()).Clicked() {
						a.saveSystemProxyBypass()
					}
					uikit.Hint(locales.RestoredWhenTheSystemProxy())
				})
			})
		}, locales.OffKeepsTheOsList())
	})
}
