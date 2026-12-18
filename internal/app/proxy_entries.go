package app

// The extra proxy entries: a SOCKS5 listener for clients that cannot use an
// HTTP proxy, and reverse proxies that forward a loopback port to a remote
// base URL. Both feed the same capture engine. SOCKS5 is configured for the
// next launch like the HTTP port; reverse proxies apply as they are edited.

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// socksEntry is the SOCKS5 configuration as a comparable value, for the
// launch snapshot that decides whether a restart is pending.
type socksEntry struct {
	on       bool
	port     int
	auth     bool
	username string
	password string
}

func (a *app) socksEntry() socksEntry {
	return socksEntry{on: a.socksOn, port: a.socksPort, auth: a.socksAuth, username: a.socksUsername, password: a.socksPassword}
}

// socksDraft is the settings page's unsaved SOCKS5 values. An unparsable
// port reads as zero so it still counts as a change.
func (a *app) socksDraft() socksEntry {
	port := 0
	if n, err := strconv.Atoi(strings.TrimSpace(a.socksPortInput)); err == nil {
		port = n
	}
	user, pass := "", ""
	if a.socksAuthDraft {
		user, pass = a.socksUserDraft, a.socksPassDraft
	}
	return socksEntry{on: a.socksOnDraft, port: port, auth: a.socksAuthDraft, username: user, password: pass}
}

// resetSOCKSDrafts copies the persisted SOCKS5 configuration into the fields
// the settings page edits, discarding unsaved edits.
func (a *app) resetSOCKSDrafts() {
	a.socksOnDraft, a.socksAuthDraft = a.socksOn, a.socksAuth
	a.socksUserDraft, a.socksPassDraft = a.socksUsername, a.socksPassword
	a.socksPortInput = ""
	if a.socksPort != 0 {
		a.socksPortInput = strconv.Itoa(a.socksPort)
	}
}

// socksConfig turns the persisted SOCKS5 settings into what capture needs.
func (a *app) socksConfig() (capture.SOCKSConfig, error) {
	if !a.socksOn {
		return capture.SOCKSConfig{}, nil
	}
	addr := "127.0.0.1:0"
	if a.socksPort != 0 {
		if a.socksPort < 1024 || a.socksPort > 65535 {
			return capture.SOCKSConfig{}, fmt.Errorf("SOCKS5 port must be between 1024 and 65535, or empty for automatic selection")
		}
		addr = "127.0.0.1:" + strconv.Itoa(a.socksPort)
	}
	user, pass := "", ""
	if a.socksAuth {
		if a.socksUsername == "" {
			return capture.SOCKSConfig{}, fmt.Errorf("SOCKS5 authentication needs a username")
		}
		if a.socksPassword == "" {
			return capture.SOCKSConfig{}, fmt.Errorf("SOCKS5 authentication needs a password")
		}
		if len(a.socksUsername) > 255 || len(a.socksPassword) > 255 {
			return capture.SOCKSConfig{}, fmt.Errorf("SOCKS5 username and password must each be at most 255 bytes")
		}
		user, pass = a.socksUsername, a.socksPassword
	}
	return capture.SOCKSConfig{Enabled: true, Addr: addr, Username: user, Password: pass}, nil
}

// saveSOCKS validates the draft and saves it for the next launch. The running
// listener is not touched, like the HTTP port.
func (a *app) saveSOCKS() {
	a.socksProblem = ""
	port := 0
	if input := strings.TrimSpace(a.socksPortInput); input != "" {
		n, err := strconv.Atoi(input)
		if err != nil || n < 1024 || n > 65535 {
			a.socksProblem = locales.EnterPortRange()
			return
		}
		port = n
		if port == a.proxyPort {
			a.socksProblem = locales.PortUsedHTTPProxy(port)
			return
		}
		if a.srv != nil {
			if p, err := strconv.Atoi(portOfAddr(a.srv.Addr())); err == nil && p == port {
				a.socksProblem = locales.PortUsedHTTPProxy(port)
				return
			}
		}
		for _, r := range a.reverses {
			if r.Port == port {
				a.socksProblem = locales.PortUsedReverseProxy(port)
				return
			}
		}
	}
	user, pass := "", ""
	if a.socksAuthDraft {
		user = strings.TrimSpace(a.socksUserDraft)
		pass = a.socksPassDraft
		if user == "" {
			a.socksProblem = locales.EnterUsernameOrOff()
			return
		}
		if pass == "" {
			a.socksProblem = locales.EnterPasswordOrOff()
			return
		}
		if len(user) > 255 || len(pass) > 255 {
			a.socksProblem = locales.CredentialsMax255()
			return
		}
	}
	if a.settingsPath == "" {
		a.socksProblem = locales.SocksLocationUnavailable()
		return
	}
	previous := a.socksEntry()
	a.socksOn, a.socksPort, a.socksAuth, a.socksUsername, a.socksPassword = a.socksOnDraft, port, a.socksAuthDraft, user, pass
	a.lastSave = time.Time{}
	if err := a.persistSettings(); err != nil {
		a.socksOn, a.socksPort, a.socksAuth, a.socksUsername, a.socksPassword = previous.on, previous.port, previous.auth, previous.username, previous.password
		a.socksProblem = locales.SocksSettingsNotSaved(err.Error())
		return
	}
	a.resetSOCKSDrafts()
	a.done(locales.Socks5SettingsSavedRestartThe())
}

func (a *app) socksSettings(t *ui.Theme) {
	uikit.SettingsCard(locales.Socks5(), func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(uikit.SettingsRowHeight), s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceXL)), s.Align(s.Center), s.BorderColor(t.Border), s.BorderWidth(0, 0, 1, 0)).
			Children(func() {
				left := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceXS)))
				left.Children(func() {
					uikit.Body(locales.Enable())
					uikit.Small(locales.ASecondEntryForClients()).Style(s.TextColor(s.Palette.TextMuted))
					// The listener's state settles after the save and after a
					// restart, so the line follows it.
					ui.DynamicOn(derive(func() [2]string { return a.socksState() }).Get, func(state [2]string) {
						switch state[0] {
						case "listening":
							uikit.Mono(state[1]).Selectable().Style(s.TextColor(s.Palette.TextMuted))
						case "error":
							uikit.ErrorText(state[1])
						case "unsaved":
							uikit.Hint(locales.NotSaved())
						case "restart":
							uikit.Hint(locales.RestartToApply())
						default:
							uikit.Hint(locales.Off())
						}
					})
				})
				uikit.SettingsSwitch(bindField(&a.socksOnDraft), locales.EnableSocks5Proxy())
			})
		ui.Show(observeField(&a.socksOnDraft), func() {
			a.settingBlock("proxy.socks.port", locales.Port(), func() ui.Element {
				return ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Input(bindField(&a.socksPortInput)).Placeholder(locales.Automatic()).
						Label(locales.Socks5Port()).Style(s.Width(100)).Invalid(observeValue(func() bool { return a.socksProblem != "" }).Get)
					ui.Show(observeValue(func() bool { return a.socksProblem != "" }), func() {
						uikit.ErrorText(observeField(&a.socksProblem).Get)
					})
				})
			}, locales.BlankIsAutomaticAnOs())
			a.settingRow("proxy.socks.auth", locales.Authentication(), func() ui.Element {
				return uikit.SettingsSwitch(bindField(&a.socksAuthDraft), locales.RequireUsernameAndPassword())
			}, locales.Rfc1929WithoutItThe())
			ui.Show(observeField(&a.socksAuthDraft), func() {
				a.settingRow("proxy.socks.username", locales.Username(), func() ui.Element {
					return uikit.Input(bindField(&a.socksUserDraft)).Label(locales.Socks5Username()).Style(s.Width(220))
				}, "")
				a.settingRow("proxy.socks.password", locales.Password(), func() ui.Element {
					return uikit.Input(bindField(&a.socksPassDraft)).Password(true).Label(locales.Socks5Password()).Style(s.Width(220))
				}, "")
			})
		})
		settingsCardBlock("", func() ui.Element {
			return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.SecondaryButton(locales.SaveSocks5Settings()).OnClick(act(func() { a.saveSOCKS() }))
				ui.DynamicOn(derive(func() bool { return a.socksEntry() != a.launchSOCKS }).Get, restartPending)
			})
		}, "")
	})
}

// socksState says what the SOCKS5 section's line under the switch shows: the
// running address, the listener's error, or how the saved settings differ
// from what runs and launches.
func (a *app) socksState() [2]string {
	if a.srv != nil {
		if addr := a.srv.SOCKSAddr(); addr != "" {
			return [2]string{"listening", addr}
		}
	}
	if err := a.srvError(); err != nil {
		return [2]string{"error", err.Error()}
	}
	if a.socksDraft() != a.socksEntry() {
		return [2]string{"unsaved", ""}
	}
	if a.socksEntry() != a.launchSOCKS {
		return [2]string{"restart", ""}
	}
	return [2]string{"off", ""}
}

// srvError reports a configured SOCKS5 listener that could not start.
func (a *app) srvError() error {
	if a.srv == nil {
		return nil
	}
	return a.srv.SOCKSError()
}

// reverseProxyDraft is the add or edit dialog.
type reverseProxyDraft struct {
	open     bool
	editing  string // ID; empty for a new entry
	port     string
	target   string
	keepHost bool
	insecure bool
	problem  string
}

func (a *app) reverseConfigs() []capture.ReverseProxy {
	out := make([]capture.ReverseProxy, len(a.reverses))
	for i, r := range a.reverses {
		out[i] = capture.ReverseProxy{ID: r.ID, Port: r.Port, Target: r.Target, KeepHost: r.KeepHost, Enabled: r.Enabled, Insecure: r.Insecure}
	}
	return out
}

// applyReverseProxies hands the saved entries to capture and persists them.
// Editing one entry restarts the listeners, so a port that moved takes effect
// at once; a port that cannot be bound is shown on its row and in a toast.
func (a *app) applyReverseProxies() {
	a.reverseProblem = ""
	if a.srv != nil {
		if err := a.srv.SetReverseProxies(a.reverseConfigs()); err != nil {
			a.reverseProblem = err.Error()
			a.fail(locales.ReverseProxy(), err)
		}
	}
	a.lastSave = time.Time{}
	if err := a.persistSettings(); err != nil && a.reverseProblem == "" {
		a.reverseProblem = locales.SettingsNotSaved(err.Error())
	}
	a.invalidate()
}

func (a *app) openReverseProxy(id string) {
	d := reverseProxyDraft{open: true, editing: id}
	if id != "" {
		for _, r := range a.reverses {
			if r.ID == id {
				d.port, d.target, d.keepHost, d.insecure = strconv.Itoa(r.Port), r.Target, r.KeepHost, r.Insecure
				break
			}
		}
	}
	a.reverseDraft = d
}

func (a *app) saveReverseProxy() {
	d := &a.reverseDraft
	port, err := strconv.Atoi(strings.TrimSpace(d.port))
	if err != nil || port < 1024 || port > 65535 {
		d.problem = locales.EnterAPortFrom1024()
		return
	}
	if used, ok := a.reversePortOwner(port, d.editing); ok {
		d.problem = locales.PortAlreadyUsedBy(port, used)
		return
	}
	target := strings.TrimSpace(d.target)
	u, err := url.Parse(target)
	if err != nil || u.Scheme == "" || u.Host == "" {
		d.problem = locales.EnterAnHttpOrHttps2()
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		d.problem = locales.RemoteURLMustUseHTTP()
		return
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		d.problem = locales.TheRemoteUrlMustNot()
		return
	}
	entry := reverseProxySetting{ID: d.editing, Port: port, Target: target, KeepHost: d.keepHost, Enabled: true, Insecure: d.insecure}
	if entry.ID == "" {
		entry.ID = uuid.NewString()
		a.reverses = append(a.reverses, entry)
	} else {
		found := false
		for i := range a.reverses {
			if a.reverses[i].ID == entry.ID {
				entry.Enabled = a.reverses[i].Enabled
				a.reverses[i] = entry
				found = true
				break
			}
		}
		if !found {
			a.reverses = append(a.reverses, entry)
		}
	}
	d.open = false
	a.applyReverseProxies()
}

// reversePortOwner says what already uses port, excluding the entry being
// edited. It checks the saved entries, the running HTTP and SOCKS5 listeners,
// and the configured next-launch ports.
func (a *app) reversePortOwner(port int, except string) (string, bool) {
	for _, r := range a.reverses {
		if r.ID != except && r.Port == port {
			return locales.AnotherReverseProxy(), true
		}
	}
	if a.proxyPort == port {
		return "the HTTP proxy", true
	}
	if a.socksOn && a.socksPort == port {
		return "the SOCKS5 proxy", true
	}
	if a.srv != nil {
		if p, err := strconv.Atoi(portOfAddr(a.srv.Addr())); err == nil && p == port {
			return "the HTTP proxy", true
		}
		if p, err := strconv.Atoi(portOfAddr(a.srv.SOCKSAddr())); err == nil && p == port {
			return "the SOCKS5 proxy", true
		}
	}
	return "", false
}

func portOfAddr(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}

func (a *app) reverseProxySettings(t *ui.Theme) {
	uikit.SettingsCard(locales.ReverseProxies(), func() {
		ui.Show(observeValue(func() bool { return len(a.reverses) == 0 }), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Hint(locales.NoReverseProxiesALocal())
			}, "")
		})
		// The listener's status settles as the capture server starts and
		// stops, so a change in it makes the entries anew. Their rows hold
		// no field the reader types in.
		ui.DynamicOn(derive(func() string { return a.reverseProxySignature() }).Get, func(string) {
			status := map[string]capture.ReverseProxyStatus{}
			if a.srv != nil {
				status = a.srv.ReverseProxyStatus()
			}
			for _, r := range slices.Clone(a.reverses) {
				st := status[r.ID]
				mode := locales.RemoteHost()
				if r.KeepHost {
					mode = locales.KeepOriginalHost()
				}
				tlsMode := locales.VerifyTls()
				if r.Insecure {
					tlsMode = locales.SelfSignedAllowed()
				}
				state := "Off"
				if r.Enabled {
					switch {
					case st.Error != "":
						state = locales.NotListening()
					case st.Addr != "":
						state = locales.ListeningOnAddress(st.Addr)
					case a.srv == nil || !a.srv.Running():
						state = locales.CaptureIsNotRunning()
					default:
						state = "Starting…"
					}
				}
				settingsCardBlock(locales.PortNumber(r.Port), func() ui.Element {
					return ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true), s.Align(s.Center)).Children(func() {
							enabled := ui.NewSignal(r.Enabled)
							first := true
							ui.Watch(enabled.Get, func(v, _ bool) {
								if first {
									first = false
									return
								}
								a.setReverseEnabled(r.ID, v)
								changed()
							})
							uikit.SettingsSwitch(enabled, locales.ReverseProxyOnPort(strconv.Itoa(r.Port)))
							uikit.Tip(uikit.Mono(r.Target).Style(s.SingleLine(true), s.MaxWidth(280), s.TextColor(s.Palette.TextMuted)), r.Target)
							uikit.SecondaryButton(locales.Edit()).OnClick(act(func() { a.openReverseProxy(r.ID) }))
							uikit.MoreMenu(locales.ReverseProxyActions(), func(m *ui.Menu) {
								actionMenu(m, []action{do("proxy.reverse.remove", locales.Remove(), func() { a.removeReverseProxy(r.ID) }).in("danger")})
							})
						})
						if st.Error != "" && r.Enabled {
							uikit.ErrorText(st.Error)
						}
					})
				}, mode+" · "+tlsMode+" · "+state)
			}
		})
		settingsCardBlock("", func() ui.Element {
			return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.SecondaryButton(locales.AddReverseProxy()).OnClick(act(func() { a.openReverseProxy("") }))
				ui.Show(observeValue(func() bool { return a.reverseProblem != "" }), func() {
					uikit.ErrorText(observeField(&a.reverseProblem).Get)
				})
			})
		}, locales.TheLocalPathIsAppended())
	})
}

// reverseProxySignature changes whenever an entry or a listener's status
// does, so the entries are made again with it.
func (a *app) reverseProxySignature() string {
	var b strings.Builder
	status := map[string]capture.ReverseProxyStatus{}
	if a.srv != nil {
		status = a.srv.ReverseProxyStatus()
	}
	for _, r := range a.reverses {
		st := status[r.ID]
		fmt.Fprintf(&b, "%s\x00%d\x00%s\x00%t%t%t\x00%s\x00%s\x01", r.ID, r.Port, r.Target, r.KeepHost, r.Enabled, r.Insecure, st.Addr, st.Error)
	}
	return b.String()
}

func (a *app) setReverseEnabled(id string, on bool) {
	for i := range a.reverses {
		if a.reverses[i].ID == id {
			a.reverses[i].Enabled = on
			a.applyReverseProxies()
			return
		}
	}
}

func (a *app) removeReverseProxy(id string) {
	before := len(a.reverses)
	a.reverses = slices.DeleteFunc(a.reverses, func(r reverseProxySetting) bool { return r.ID == id })
	if len(a.reverses) != before {
		a.applyReverseProxies()
		a.inform(locales.ReverseProxyRemoved())
	}
}

func (a *app) reverseProxyModal(t *ui.Theme) {
	d := &a.reverseDraft
	open := bindField(&d.open)
	title := derive(func() string {
		if d.editing != "" {
			return locales.EditReverseProxy()
		}
		return locales.AddReverseProxyItem()
	}).Get

	initial := 0
	if d.keepHost {
		initial = 1
	}
	keep := ui.NewSignal(initial)
	ui.Watch(keep.Get, func(v, _ int) { d.keepHost = v == 1 })
	uikit.Modal(open, title, func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			ui.DynamicOn(title, func(name string) { uikit.DialogTitle(name) })
			ui.ScrollView().Style(s.MinHeight(0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.FormRow(locales.LocalPort(), locales.TheLoopbackPortClientsConnect(), observeField(&d.problem).Get, func() {
					uikit.InputState(bindField(&d.port), observeValue(func() bool { return d.problem != "" }).Get).Placeholder("9000").
						Label(locales.LocalPort()).Style(s.Width(uikit.WidthNarrow))
				})
				ui.Field(locales.RemoteUrl(), func() {
					uikit.Input(bindField(&d.target)).Placeholder("https://api.example.com").Label(locales.RemoteUrl())
				}).Description(locales.TheBaseUrlRequestsAre())
				ui.Field(locales.HostHeader(), func() {
					uikit.Segmented(keep, locales.RemoteHost(), locales.KeepOriginal()).Label(locales.HostHeader())
				})
				uikit.Meta(locales.RemoteHostSendsTheTarget())
				ui.Field(locales.RemoteCertificate(), func() {
					uikit.Switch(bindField(&d.insecure)).Label(locales.AllowSelfSignedCertificates())
				}).Description(locales.OffByDefaultTheApp())
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { d.open = false }))
				uikit.PrimaryButton(locales.Save()).OnClick(act(func() { a.saveReverseProxy() }))
			})
		})
	})
}
