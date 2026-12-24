package app

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Connection diagnostics is the one place that answers "why don't I see this
// traffic": every other surface (a failed row's Explain, client and device
// setup, empty states) links here instead of keeping its own checks.
type captureDiagnostics struct {
	target           string
	client           int    // diagnoseMac, diagnoseDevice or diagnoseProcess
	flowID           int    // the exchange Explain was opened from; 0 uses the latest match
	open             int    // the step whose failure evidence is open; diagnoseAuto follows the first failing one
	reveal, revealed uint64 // scroll once per request, even when Explain reopens the same step
	// demoRunning and demoAddr let the gallery draw the all-pass plate
	// without starting a listener. The app always uses a.srv.
	demoRunning bool
	demoAddr    string
}

// open values besides a step index.
const (
	diagnoseAuto    = -1
	diagnoseNone    = -2
	diagnoseTraffic = 4 // the Actual traffic step, where Explain lands
)

const (
	diagnoseMac = iota
	diagnoseDevice
	diagnoseProcess
)

var (
	checkPassIcon = lucide.CircleCheck()
	checkFailIcon = lucide.CircleX()
	checkWarnIcon = lucide.TriangleAlert()
	checkWaitIcon = lucide.CircleMinus()
)

type checkState int

const (
	checkWait checkState = iota // not checked, not reached, or not verifiable here
	checkPass
	checkWarn // a real problem that is not a plain failure, such as a stale system proxy
	checkFail
)

// diagnosticCheck is one step. fix runs only when its button is pressed:
// building the page never changes the proxy, trust store or rules.
type diagnosticCheck struct {
	title, result string
	// report is the result for the diagnostics bundle when result names
	// request content, such as a URL path. Empty uses result.
	report  string
	state   checkState
	detail  []string
	fix     string
	run     func()
	failure *flow // a recorded connection failure, explained in place
}

// openDiagnostics shows the page. Explain passes the failed exchange so the
// target and its evidence are that exchange's, not the latest for the host.
func (a *app) openDiagnostics(f *flow, client int) {
	d := &a.diagnostics
	d.client, d.flowID, d.open = client, 0, diagnoseAuto
	switch {
	case f != nil:
		d.target, d.flowID, d.open = cmp.Or(f.url, f.scheme+"://"+f.host+f.path), f.id, diagnoseTraffic
		d.reveal++
	case d.target == "":
		d.target = "https://example.com/"
		if cur, ok := a.current(); ok && cur.url != "" {
			d.target = cur.url
		}
	}
	a.openPageTab(pageDiagnostics, tabOpen{})
	a.sidebarChoice = "diagnostics"
	a.refreshDiagnostics()
}

func (a *app) refreshDiagnostics() {
	a.checkSystemProxy(false)
	a.checkCertificate(false)
}

// A CONNECT authority with an explicit :443 and a decrypted HTTPS URL without
// it describe the same origin; :8443 and a different scheme do not.
func diagnosticOrigin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (a *app) diagnosticChecks(t *ui.Theme, target *url.URL) []diagnosticCheck {
	d := &a.diagnostics
	running := a.diagnostics.demoRunning || a.srv != nil && a.srv.Running()
	addr := a.diagnostics.demoAddr
	if addr == "" && a.srv != nil {
		addr = a.srv.Addr()
	}
	checks := make([]diagnosticCheck, 0, 5)

	listener := diagnosticCheck{title: locales.DiagListener(), fix: "Proxy settings…", run: func() { a.openSettings(1) }}
	switch {
	case running:
		listener.state, listener.result, listener.fix = checkPass, locales.ListeningAddr(cmp.Or(addr, locales.ThisApp())), ""
	case a.errText != "":
		listener.state, listener.result = checkFail, a.errText
		listener.detail = []string{"A fixed port that another program holds keeps capture stopped; choose another port or clear it."}
	default:
		listener.state, listener.result = checkFail, locales.CaptureIsStopped()
		listener.fix = "Start capture"
		listener.run = func() { go a.startCapture() }
		listener.detail = []string{"Start capture to listen again, or open Proxy settings to change the port."}
	}
	checks = append(checks, listener)

	proxy := diagnosticCheck{title: locales.DiagClientProxy()}
	switch d.client {
	case diagnoseMac:
		proxy.title = locales.DiagSystemProxy()
		status, _ := a.systemProxyStatus(t)
		line, _ := a.systemProxyDetail(a.systemProxyTarget())
		proxy.result, proxy.detail = status, []string{line, "Apps may ignore the system proxy or use their own; a matching OS setting does not prove their traffic reaches this app."}
		switch s := &a.systemProxy; {
		case s.checking || s.applying || !s.checked:
			proxy.state = checkWait
		case !running:
			// The OS setting can outlive the listener after a crash. Do
			// not call that a pass: traffic would go to a closed port.
			if s.check.Status == system.ProxyMatches {
				proxy.state = checkWarn
				proxy.result = locales.PointsAtThisAppBut()
				proxy.detail = append([]string{"Traffic is sent to a closed port until capture starts or the system proxy is turned off."}, proxy.detail...)
				proxy.fix = "Turn off system proxy"
				proxy.run = func() { a.setSystemProxy(false) }
			} else {
				proxy.state = checkWait
				proxy.detail = append(proxy.detail, "The system proxy is not changed while capture is stopped.")
			}
		case s.check.Status == system.ProxyMatches:
			proxy.state = checkPass
		default:
			proxy.state, proxy.fix = checkFail, "Turn on system proxy"
			proxy.run = func() { a.setSystemProxy(true) }
		}
	case diagnoseDevice:
		proxy.title, proxy.fix, proxy.run = locales.DiagDeviceAccess(), "Device setup…", func() { a.openDevices() }
		if !running {
			proxy.state = checkWait
			proxy.result = locales.WaitingForCaptureToStart()
			proxy.detail = []string{"Device access is checked while capture is running."}
		} else if g := a.deviceUI.gateway; g == nil {
			proxy.state, proxy.result = checkFail, locales.DeviceAccessIsOff()
		} else {
			status := g.Status()
			proxy.result = locales.DevicesConnectTo(g.Addr())
			proxy.detail = []string{"Last proxy client: " + cmp.Or(status.LastProxyClient, "not seen yet"),
				"Last certificate download: " + cmp.Or(status.LastCertificateClient, "not seen yet")}
			if status.LastProxyClient != "" {
				proxy.state, proxy.fix = checkPass, ""
			} else {
				proxy.detail = append(proxy.detail, "No device seen? Check the device's IP in the allow list, VPNs, the firewall and Wi-Fi client isolation.")
			}
		}
	default:
		proxy.title, proxy.fix, proxy.run = locales.DiagProcessProxy(), "Client setup…", func() { a.openClientSetup() }
		proxy.result = locales.SetByTheProcessItself()
		proxy.detail = []string{"Client setup has an example for cURL, Node.js, Python and Go that sets the proxy and CA for one process only."}
	}
	checks = append(checks, proxy)

	https := target.Scheme == "https"
	cert := diagnosticCheck{title: locales.DiagCertificate()}
	switch {
	case !https:
		cert.result = locales.NotNeededForHttp()
	case d.client == diagnoseMac && !a.certificate.checked && !a.certificate.checking:
		// certificateStatus would start the check here. Leave that to the
		// mounted view, not a memo read or a diagnostics export.
		cert.result = locales.CheckingSystemTrust()
	case d.client == diagnoseMac:
		status, _ := a.certificateStatus(t)
		cert.result = status
		switch s := &a.certificate; {
		case s.checking || s.installing:
		case s.cert != nil && s.err == nil:
			cert.state = checkPass
		default:
			cert.state, cert.fix = checkFail, "Install and trust CA…"
			cert.run = func() { a.checkCertificate(true) }
			cert.detail = []string{"Clients with their own trust store (Firefox, Java, Node.js, Python) need the CA added separately."}
		}
	default:
		cert.result = locales.TrustOnTheClientCan()
		if a.srv != nil {
			fingerprint := fmt.Sprintf("%X", sha256.Sum256(a.srv.CACertificate()))
			cert.detail = []string{"CA SHA-256 " + fingerprint}
			cert.fix = "Copy CA fingerprint"
			cert.run = func() {
				ui.Current().Clipboard().SetText(fingerprint)
				a.done(locales.CopiedCaFingerprint())
			}
		}
	}
	checks = append(checks, cert)

	decrypt := diagnosticCheck{title: locales.HttpsDecryption()}
	switch {
	case !https:
		decrypt.result = locales.NotNeededForHttp()
	case a.inspectionConfig().Decrypts(target.Hostname()):
		decrypt.state, decrypt.result = checkPass, locales.IsDecryptedOnNewConnections(target.Hostname())
	default:
		decrypt.state, decrypt.result = checkFail, locales.IsNotInDecryptionList(target.Hostname())
		decrypt.fix = "Decrypt this host"
		host := target.Hostname()
		decrypt.run = func() { a.decryptHost(host) }
	}
	checks = append(checks, decrypt)

	checks = append(checks, a.trafficCheck(target, https))
	return checks
}

// trafficCheck is what this live session recorded for the target's origin:
// the exchange Explain came from, or the latest one.
func (a *app) trafficCheck(target *url.URL, https bool) diagnosticCheck {
	check := diagnosticCheck{title: locales.DiagActualTraffic()}
	running := a.diagnostics.demoRunning || a.srv != nil && a.srv.Running()
	var latest, decrypted *flow
	matched := 0
	origin := diagnosticOrigin(target)
	for i := range a.flows {
		f := &a.flows[i]
		if f.id == a.diagnostics.flowID {
			latest = f // the exchange Explain came from, live or not
		}
		if !f.live {
			continue
		}
		captured, err := url.Parse(f.url)
		if err != nil || diagnosticOrigin(captured) != origin {
			continue
		}
		matched++
		if a.diagnostics.flowID == 0 {
			latest = f
		}
		if f.kind != "connect" && f.reqHeaders != "" {
			decrypted = f
		}
	}
	if a.diagnostics.flowID != 0 && latest == nil {
		check.result = locales.NoLongerInLiveCapture(a.diagnostics.flowID)
		return check
	}
	inspect := func(f *flow) {
		id := f.id
		check.fix, check.run = fmt.Sprintf("Inspect #%d", id), func() { a.inspectCapture(id) }
	}
	if !running {
		// The count belongs to this run, but a failure that Explain was
		// opened from is still the recorded evidence for the target.
		check.state = checkWait
		check.result = locales.WaitingForCaptureToStart()
		check.detail = []string{"Actual traffic is counted only while capture is running in this session; imported and cleared records do not count."}
		if latest != nil && latest.conn.error != "" {
			check.failure = latest
			inspect(latest)
		}
		return check
	}
	switch {
	case latest == nil:
		check.result = locales.WaitingForRequestTo(target.Host)
		check.detail = []string{"Nothing recorded does not prove a failure: the client may not have sent a request, bypassed the proxy, or matched an ignored host or app."}
		if a.srv != nil {
			check.detail = append(check.detail, fmt.Sprintf("Ignored hosts: %d · ignored apps: %d", len(a.srv.Ignore()), len(a.srv.IgnoreApps())))
		}
	case latest.conn.error != "":
		check.state, check.failure = checkFail, latest
		check.result = locales.DiagnosticStageFailed(latest.id, cmp.Or(latest.conn.errorStage, locales.ConnectionLabel()))
		inspect(latest)
	case https && latest.kind == "connect" && decrypted == nil:
		check.state = checkFail
		check.result = locales.EncryptedTunnelOnly(latest.id)
		check.detail = []string{"Reconnect the client after enabling decryption; open connections keep their old policy."}
		inspect(latest)
	default:
		f := latest
		if decrypted != nil && a.diagnostics.flowID == 0 {
			f = decrypted
		}
		check.state = checkPass
		check.result = fmt.Sprintf("#%d · %s %s · %d", f.id, f.method, f.path, f.status)
		check.report = fmt.Sprintf("#%d · %s · %d", f.id, f.method, f.status)
		inspect(f)
	}
	if matched > 1 {
		check.detail = append(check.detail, fmt.Sprintf("%d live records for this origin, from any client.", matched))
	}
	return check
}

type diagnosticInputs struct {
	checks          []diagnosticCheck
	open            int
	reveal          uint64
	startTrustCheck bool
}

func (a *app) diagnosticInputs(t *ui.Theme) diagnosticInputs {
	d := &a.diagnostics
	u, err := url.Parse(strings.TrimSpace(d.target))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return diagnosticInputs{}
	}
	checks := a.diagnosticChecks(t, u)
	// A flow can change in place or leave the capture. Keep the evidence
	// seen by the row (including Copy diagnostics) independent of its slot.
	if f := checks[diagnoseTraffic].failure; f != nil {
		failure := *f
		checks[diagnoseTraffic].failure = &failure
	}
	return diagnosticInputs{
		checks: checks, open: d.open, reveal: d.reveal,
		startTrustCheck: d.client == diagnoseMac && u.Scheme == "https" && !a.certificate.checked && !a.certificate.checking,
	}
}

func (x diagnosticInputs) equal(y diagnosticInputs) bool {
	if x.open != y.open || x.reveal != y.reveal || x.startTrustCheck != y.startTrustCheck {
		return false
	}
	// Fix closures capture only what the row identifies: host, fingerprint
	// or exchange ID. Compare that content, not freshly allocated closures.
	return slices.EqualFunc(x.checks, y.checks, func(a, b diagnosticCheck) bool {
		if a.title != b.title || a.result != b.result || a.state != b.state || a.fix != b.fix || !slices.Equal(a.detail, b.detail) {
			return false
		}
		if a.failure == nil || b.failure == nil {
			return a.failure == b.failure
		}
		// Compare the inputs to connectionDiagnostics without formatting
		// potentially long connection logs on every action.
		f, g := a.failure, b.failure
		return f.method == g.method && f.url == g.url && f.scheme == g.scheme && f.host == g.host && f.path == g.path &&
			f.status == g.status && f.kind == g.kind && f.process == g.process && f.conn.error == g.conn.error &&
			f.conn.errorStage == g.conn.errorStage && f.conn.log == g.conn.log
	})
}

func (a *app) diagnosticsView(t *ui.Theme) {
	d := &a.diagnostics
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.Space2XL))).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(uikit.SettingsWidth), style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Display(locales.ConnectionDiagnostics())
				uikit.Hint(locales.ChecksWhatLiesBetweenA())
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.Wrap(true)).Children(func() {
				client := bindField(&d.client)
				ui.Watch(client.Get, func(v, prev int) {
					// The first run is the signal's own value, not a choice:
					// resetting there would close the step Explain opened.
					if v == prev {
						return
					}
					d.open = diagnoseAuto
					changed()
				})
				uikit.Segmented(client, locales.ThisMac(), locales.PhoneOrTablet(), locales.OneProcess())
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				target := observeField(&d.target)
				uikit.Input(target).Placeholder("https://api.example.com/").Label(locales.TargetUrl()).
					Style(style.Grow(1), style.MinWidth(uikit.WidthFieldWide)).
					OnChange(act(func() {
						d.target, d.flowID, d.open = target.Peek(), 0, diagnoseAuto
					}))
				uikit.SecondaryButtonBusy(locales.CheckAgain(), observeValue(func() bool {
					return a.systemProxy.checking || a.systemProxy.applying || a.certificate.checking
				}).Get).OnClick(act(a.refreshDiagnostics))
				uikit.SecondaryButton(locales.ExportDiagnostics()).OnClick(act(func() {
					if u, err := url.Parse(strings.TrimSpace(d.target)); err == nil {
						a.chooseDiagnosticsExport(t, u)
					}
				}))
			})
			inputs := projection(func() diagnosticInputs { return a.diagnosticInputs(t) }, diagnosticInputs.equal)
			ui.Dynamic(func() {
				in := inputs.Get()
				if in.checks == nil {
					uikit.Body(locales.EnterAnHttpOrHttps()).Style(style.TextColor(uikit.P.Warning))
					return
				}
				if in.startTrustCheck {
					a.checkCertificate(false)
				}
				checks := in.checks
				first := -1 // the first problem step: its fix is the one to press
				for i, check := range checks {
					if check.state == checkFail || check.state == checkWarn {
						first = i
						break
					}
				}
				open := in.open
				if open == diagnoseAuto {
					open = first
				}
				for i, check := range checks {
					a.diagnosticRow(t, i, check, i == first, i == open)
				}
			})
		})
	})
}

func (a *app) diagnosticRow(t *ui.Theme, i int, check diagnosticCheck, primary, expanded bool) {
	c := ui.Current()
	d := &a.diagnostics
	icon, color := checkWaitIcon, style.Palette.TextMuted
	switch check.state {
	case checkPass:
		icon, color = checkPassIcon, uikit.P.Success
	case checkWarn:
		icon, color = checkWarnIcon, uikit.P.Warning
	case checkFail:
		icon, color = checkFailIcon, uikit.P.Danger
	}
	var tipParts []string
	if len(check.detail) > 0 {
		tipParts = append(tipParts, strings.Join(check.detail, "\n"))
	}
	if f := check.failure; f != nil {
		e := f.conn.explanation()
		tipParts = append(tipParts, e.title, e.summary, "Possible causes: "+e.causes, "What to try: "+e.steps, f.conn.error)
	}
	tip := strings.Join(tipParts, "\n\n")
	expandable := check.failure != nil || len(check.detail) > 0
	uikit.SettingsCard("", func() {
		// One child, so the card draws no line between a check and its details.
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			row := uikit.RowButton(check.title).Style(style.Width(style.Fill), style.Height(uikit.SettingsRowHeight), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)))
			row.Children(func() {
				// A row that does not expand keeps the disclosure's slot empty, so
				// its status mark and title sit where the other rows' do.
				if expandable {
					arrow := statusMoreIcon
					if expanded {
						arrow = chevronIcon
					}
					ui.Icon(arrow).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
				} else {
					ui.Box().Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
				}
				ui.Icon(icon).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.TextColor(color))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
					uikit.Body(strconv.Itoa(i+1) + ".  " + check.title).Style(style.FontWeight(style.Weight(500)))
					status := uikit.Small(check.result).Style(style.TextColor(color), style.SingleLine(true))
					if tip != "" {
						uikit.Tip(status, tip)
					}
				})
				if check.fix != "" {
					button := uikit.SecondaryButton
					if primary {
						button = uikit.PrimaryButton
					}
					button(check.fix).OnClick(act(func() {
						if check.run != nil {
							check.run()
						}
					}))
				}
			})
			if expandable {
				row.OnClick(act(func() {
					if expanded {
						d.open = diagnoseNone
					} else {
						d.open = i
						d.reveal++
					}
				}))
			}
			if !expanded || !expandable {
				return
			}
			// The details take the row's disclosure and status slots, so their
			// column starts where the title's does.
			details := ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)))
			if d.revealed != d.reveal {
				c.CloseToast("") // an earlier toast would cover the fix buttons
				details.ScrollIntoView(ui.ScrollIntoViewOptions{})
				d.revealed = d.reveal
			}
			details.Children(func() {
				ui.Box().Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.NoShrink(true))
				ui.Box().Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.NoShrink(true))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					if check.failure != nil {
						a.explainFailure(t, *check.failure)
						return
					}
					for _, line := range check.detail {
						uikit.Body(line)
					}
				})
			})
		})
	})
}

// explainFailure is a recorded connection failure in words. Causes are
// possibilities; the observed error is the only fact.
func (a *app) explainFailure(t *ui.Theme, f flow) {
	c := ui.Current()
	e := f.conn.explanation()
	ui.Column().Style(style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusPanel), style.Background(uikit.WashNote(uikit.P.Danger)), style.BorderWidth(1), style.BorderColor(uikit.EdgeStatus(uikit.P.Danger))).Children(func() {
		uikit.Label(locales.ObservedFailure(cmp.Or(f.conn.errorStage, locales.UnknownStage())))
		uikit.Body(e.title).Style(style.FontWeight(style.Weight(500)))
		uikit.DataMeta(f.conn.error).Style(style.TextColor(uikit.P.Danger)).Selectable()
		uikit.Hint(e.summary)
		uikit.Body(locales.PossibleCausesNotConfirmed()).Style(style.FontWeight(style.Weight(500)))
		uikit.Hint(e.causes)
		uikit.Body(locales.WhatToTry()).Style(style.FontWeight(style.Weight(500)))
		uikit.Body(e.steps)
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.ReviewUrlsAddressesAndRaw()).Style(style.Grow(1))
			uikit.SecondaryButton(locales.CopyDiagnostics()).OnClick(act(func() {
				c.Clipboard().SetText(f.connectionDiagnostics())
				a.done(locales.CopiedConnectionDiagnostics())
			}))
		})
	})
}
