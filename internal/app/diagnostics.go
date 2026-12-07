package app

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"net"
	"net/url"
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
	target string
	client int  // diagnoseMac, diagnoseDevice or diagnoseProcess
	flowID int  // the exchange Explain was opened from; 0 uses the latest match
	open   int  // the step whose failure evidence is open; diagnoseAuto follows the first failing one
	reveal bool // scroll the expanded step into view next frame, once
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
	run     func(c *ui.Context)
	failure *flow // a recorded connection failure, explained in place
}

// openDiagnostics shows the page. Explain passes the failed exchange so the
// target and its evidence are that exchange's, not the latest for the host.
func (a *app) openDiagnostics(f *flow, client int) {
	d := &a.diagnostics
	d.client, d.flowID, d.open = client, 0, diagnoseAuto
	switch {
	case f != nil:
		d.target, d.flowID, d.open, d.reveal = cmp.Or(f.url, f.scheme+"://"+f.host+f.path), f.id, diagnoseTraffic, true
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
				c := ui.Current()
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.Services().WriteClipboard(fingerprint)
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
	for i := range a.flows {
		f := &a.flows[i]
		if f.id == a.diagnostics.flowID {
			latest = f // the exchange Explain came from, live or not
		}
		captured, err := url.Parse(f.url)
		if !f.live || err != nil || diagnosticOrigin(captured) != diagnosticOrigin(target) {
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

func (a *app) diagnosticsView(t *ui.Theme) {
	d := &a.diagnostics
	// TODO(mygo 1.0): .Padding(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.Space2XL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(uikit.SettingsWidth), style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Display(locales.ConnectionDiagnostics())
				uikit.Hint(locales.ChecksWhatLiesBetweenA())
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.Wrap(true)).Children(func() {
				if uikit.Segmented(&d.client, locales.ThisMac(), locales.PhoneOrTablet(), locales.OneProcess()).Changed() {
					d.open = diagnoseAuto
				}
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				if uikit.Input(&d.target).Label(locales.TargetUrl()).Placeholder("https://api.example.com/").Grow(1).MinWidth(uikit.WidthFieldWide).Changed() {
					d.flowID, d.open = 0, diagnoseAuto
				}
				if uikit.SecondaryButtonBusy(locales.CheckAgain(), a.systemProxy.checking || a.systemProxy.applying || a.certificate.checking).Clicked() {
					a.refreshDiagnostics()
				}
				if uikit.SecondaryButton(locales.ExportDiagnostics()).Clicked() {
					if u, err := url.Parse(strings.TrimSpace(d.target)); err == nil {
						a.chooseDiagnosticsExport(t, u)
					}
				}
			})
			u, err := url.Parse(strings.TrimSpace(d.target))
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
				uikit.Body(locales.EnterAnHttpOrHttps()).TextColor(t.Warning)
				return
			}
			checks := a.diagnosticChecks(t, u)
			first := -1 // the first problem step: its fix is the one to press
			for i, check := range checks {
				if check.state == checkFail || check.state == checkWarn {
					first = i
					break
				}
			}
			open := d.open
			if open == diagnoseAuto {
				open = first
			}
			for i, check := range checks {
				a.diagnosticRow(t, i, check, i == first, i == open)
			}
		})
	})
}

func (a *app) diagnosticRow(t *ui.Theme, i int, check diagnosticCheck, primary, expanded bool) {
	c := ui.Current()
	d := &a.diagnostics
	icon, color := checkWaitIcon, t.TextMuted
	switch check.state {
	case checkPass:
		icon, color = checkPassIcon, t.Success
	case checkWarn:
		icon, color = checkWarnIcon, t.Warning
	case checkFail:
		icon, color = checkFailIcon, t.Danger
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
		row := uikit.RowButton(check.title).FillWidth().Height(uikit.SettingsRowHeight).Padding(0, t.Space(uikit.SpaceXL)).Gap(t.Space(uikit.SpaceL))
		row.Children(func() {
			// A row that does not expand keeps the disclosure's slot empty, so
			// its status mark and title sit where the other rows' do.
			if expandable {
				arrow := statusMoreIcon
				if expanded {
					arrow = chevronIcon
				}
				// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(arrow).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted))
			} else {
				ui.Box().Size(uikit.IconInline, uikit.IconInline)
			}
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon).Size(uikit.IconLarge, uikit.IconLarge).Style(style.TextColor(color))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
				uikit.Body(strconv.Itoa(i+1) + ".  " + check.title).FontWeight(500)
				status := uikit.Small(check.result).TextColor(color).SingleLine()
				if tip != "" {
					uikit.Tip(status, tip)
				}
			})
			if check.fix != "" {
				button := uikit.SecondaryButton
				if primary {
					button = uikit.PrimaryButton
				}
				if button(check.fix).Clicked() && check.run != nil {
					check.run()
				}
			}
		})
		if row.Clicked() && expandable {
			if expanded {
				d.open = diagnoseNone
			} else {
				d.open, d.reveal = i, true
			}
		}
		if !expanded || !expandable {
			return
		}
		// The details take the row's disclosure and status slots, so their
		// column starts where the title's does.
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		details := ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)))
		if d.reveal {
			c.CloseToast("") // an earlier toast would cover the fix buttons
			// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
			details.ScrollIntoView()
			d.reveal = false
		}
		details.Children(func() {
			ui.Box().Size(uikit.IconInline, uikit.IconInline).Style(style.NoShrink(true))
			ui.Box().Size(uikit.IconLarge, uikit.IconLarge).Style(style.NoShrink(true))
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
}

// explainFailure is a recorded connection failure in words. Causes are
// possibilities; the observed error is the only fact.
func (a *app) explainFailure(t *ui.Theme, f flow) {
	c := ui.Current()
	e := f.conn.explanation()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(t.Danger.Alpha(0.06)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.Danger.Alpha(0.2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusPanel), style.Background(t.Danger.Alpha(0.06)), style.BorderWidth(1), style.BorderColor(t.Danger.Alpha(0.2))).Children(func() {
		uikit.Label(locales.ObservedFailure(cmp.Or(f.conn.errorStage, locales.UnknownStage())))
		uikit.Body(e.title).FontWeight(500)
		uikit.DataMeta(f.conn.error).TextColor(t.Danger).Selectable()
		uikit.Hint(e.summary)
		uikit.Body(locales.PossibleCausesNotConfirmed()).FontWeight(500)
		uikit.Hint(e.causes)
		uikit.Body(locales.WhatToTry()).FontWeight(500)
		uikit.Body(e.steps)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.ReviewUrlsAddressesAndRaw()).Grow(1)
			if uikit.SecondaryButton(locales.CopyDiagnostics()).Clicked() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.Services().WriteClipboard(f.connectionDiagnostics())
				a.done(locales.CopiedConnectionDiagnostics())
			}
		})
	})
}
