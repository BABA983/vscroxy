package app

// The setup guide: four steps from a fresh install to the first decrypted
// request, shown in place of the traffic list on the first launch (no
// settings file in the data root yet). Each step completes from what the app
// observes, not from a button the user presses: the OS proxy read back, the
// certificate check, a decryption rule, a decrypted request. Skip guide
// closes it; the command palette opens it again.

import (
	"fmt"
	"slices"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// guideChoices bounds the apps and domains step 3 lists: the busiest first.
const guideChoices = 6

// guideSteps reports which steps are done, in order, and the first decrypted
// request once one arrived.
func (a *app) guideSteps() (done [4]bool, decrypted int) {
	decrypted = -1
	captured := false
	for _, f := range a.flows {
		if !f.live {
			continue
		}
		captured = true
		if f.kind == "" && f.scheme == "https" && decrypted < 0 {
			decrypted = f.id
		}
	}
	cert := &a.certificate
	cfg := a.inspectionConfig()
	done[0] = captured || a.systemProxy.check.Status == system.ProxyMatches
	done[1] = cert.checked && cert.cert != nil && cert.err == nil
	done[2] = cfg.All || len(cfg.Hosts) > 0 || len(cfg.Apps) > 0
	done[3] = decrypted >= 0
	return done, decrypted
}

// openGuide shows the guide again over the traffic list.
func (a *app) openGuide() {
	a.guide = true
	a.openPageTab(pageLive, tabOpen{})
}

// closeGuide hides it, for good unless the palette opens it again.
func (a *app) closeGuide() {
	a.guide = false
	a.lastSave = time.Time{}
	a.persistSettings()
}

func (a *app) setupGuide(c *ui.Context) {
	t := c.Theme()
	if s := &a.certificate; !s.checked && !s.checking {
		a.checkCertificate(false)
	}
	if s := &a.systemProxy; !s.checked && !s.checking && !s.applying {
		a.checkSystemProxy(false)
	}
	done, decrypted := a.guideSteps()
	if done[3] {
		// The last step is the request itself: select it, so its details
		// show beside the list.
		a.closeGuide()
		a.pickedID = decrypted
		a.restoreSelection()
		if view := a.views.activeView(); view != nil {
			view.list.ScrollIntoView(a.picked)
		}
		a.done(locales.SetupCompleteTheFirstDecrypted())
		return
	}
	current := 0
	for current < 3 && done[current] {
		current++
	}
	ui.Scroll(c).Fill().Padding(t.Space(uikit.Space3XL), t.Space(uikit.SpaceXL)).Children(func() {
		ui.Column(c).Width(520).MaxWidth(520).AlignSelf(ui.Center).Gap(t.Space(uikit.SpaceL)).Label(locales.SetupGuide()).Children(func() {
			ui.Column(c).FillWidth().Border(1, t.Border).Radius(uikit.RadiusPanel).Background(t.Background).Children(func() {
				steps := []struct{ title, summary string }{
					{locales.SetupGuideStartCapturing(), locales.SetupGuideStartCapturingHint()},
					{locales.SetupGuideTrustTheCertificate(), locales.SetupGuideTrustTheCertificateHint()},
					{locales.SetupGuideChooseWhatToDecrypt(), locales.SetupGuideChooseWhatToDecryptHint()},
					{locales.SetupGuideDone(), locales.SetupGuideDoneHint()},
				}
				for i, step := range steps {
					if i > 0 {
						ui.Divider(c)
					}
					// Step 3 stays open while waiting for the first request, so
					// more apps and domains can still be ticked.
					open := i == current || i == 2 && current == 3
					a.guideStep(c, t, i, step.title, step.summary, done[i], i == current, open)
				}
				ui.Divider(c)
				ui.Row(c).FillWidth().Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
					if n := len(a.flows); n > 0 {
						uikit.Meta(c, locales.CapturedSoFar(n))
					}
					ui.Spacer(c)
					if uikit.LinkButton(c, locales.SkipGuide()).Clicked() {
						a.closeGuide()
					}
				})
			})
		})
	})
}

// guideStep is one row of the checklist: its mark, title and summary, and
// what it asks for while open.
func (a *app) guideStep(c *ui.Context, t *ui.Theme, i int, title, summary string, done, current, open bool) {
	p := uikit.Colors(t)
	row := ui.Row(c.Key(fmt.Sprintf("guide-step-%d", i))).FillWidth().Gap(t.Space(uikit.SpaceL)).Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)).AlignItems(ui.Start)
	if current {
		row.Background(p.Accent)
	}
	row.Label(locales.StepTitle(i+1, title)).Children(func() {
		mark := ui.Row(c).Size(20, 20).Shrink(0).Radius(10).Justify(ui.Center).AlignItems(ui.Center)
		switch {
		case done:
			// A step that is behind you passed: green is that, and nothing
			// else in the checklist is.
			mark.Background(p.Success).TextColor(p.PrimaryForeground).Label(locales.Done()).Children(func() {
				ui.Icon(c, checkIcon).Size(uikit.IconInline, uikit.IconInline)
			})
		case current:
			mark.Background(p.Primary).TextColor(p.PrimaryForeground).Children(func() {
				uikit.Caption(c, fmt.Sprint(i+1)).FontWeight(500)
			})
		default:
			mark.Background(t.Text.Alpha(0.08)).TextColor(t.TextMuted).Children(func() {
				uikit.Caption(c, fmt.Sprint(i+1))
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS)).Children(func() {
			heading := uikit.Body(c, title).TextColor(t.Text)
			if current {
				heading.FontWeight(500)
			}
			uikit.Meta(c, summary)
			if open {
				ui.Column(c).FillWidth().Gap(t.Space(uikit.SpaceM)).Padding(t.Space(uikit.SpaceXS), 0, 0, 0).Children(func() {
					switch i {
					case 0:
						a.guideCapture(c, t)
					case 1:
						a.guideCertificate(c, t)
					case 2:
						a.guideDecrypt(c, t)
					case 3:
						uikit.Meta(c, locales.RulesApplyToNewConnections())
					}
				})
			}
		})
	})
}

func (a *app) guideCapture(c *ui.Context, t *ui.Theme) {
	if a.srv == nil || !a.srv.Running() {
		uikit.Callout(c, uikit.CalloutWarning, locales.CaptureIsStopped(), nil)
		ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().AlignItems(ui.Center).Children(func() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it.
			if uikit.PrimaryButton(c, locales.StartCapture()).Disabled(a.srv == nil).Clicked() {
				go guarded(func() { a.startCapture() })
			}
			if uikit.SecondaryButton(c, locales.DiagnoseCapture()).Clicked() {
				a.openDiagnostics(nil, diagnoseMac)
			}
		})
		return
	}
	ui.Row(c).Gap(t.Space(uikit.SpaceXS)).Children(func() {
		uikit.Meta(c, locales.ListeningAt())
		uikit.Meta(c, a.srv.Addr()).Font(uikit.FontMono).Selectable()
	})
	s := &a.systemProxy
	ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().AlignItems(ui.Center).Children(func() {
		if uikit.PrimaryButtonBusy(c, locales.TurnOnSystemProxy(), s.applying).Disabled(s.applying || s.checking).Clicked() {
			a.setSystemProxy(true)
		}
		if uikit.SecondaryButton(c, locales.CaptureOneAppOnly()).Clicked() {
			a.openClientSetup()
		}
	})
	if s.checked || s.applying {
		status, color := a.systemProxyStatus(t)
		uikit.Caption(c, status).TextColor(color)
	}
}

func (a *app) guideCertificate(c *ui.Context, t *ui.Theme) {
	s := &a.certificate
	status, color := a.certificateStatus(t)
	ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().AlignItems(ui.Center).Children(func() {
		if uikit.PrimaryButton(c, locales.InstallAndTrust()).Disabled(s.checking).Clicked() {
			a.checkCertificate(true)
		}
		// Until the check verifies trust, the Diagnostics page shows why and
		// offers the same install fix.
		if s.checked && (s.cert == nil || s.err != nil) {
			if uikit.SecondaryButton(c, locales.Diagnose()).Clicked() {
				a.openDiagnostics(nil, diagnoseMac)
			}
		}
	})
	uikit.Caption(c, status).TextColor(color)
	uikit.Meta(c, locales.SomeAppsKeepTheirOwn())
}

// guideDecrypt lists the apps and domains seen so far, each a check box
// that adds or removes its decryption rule at once.
func (a *app) guideDecrypt(c *ui.Context, t *ui.Theme) {
	cfg := a.inspectionConfig()
	var apps []capture.SSLApp
	for _, client := range a.clients {
		apps = append(apps, a.capturedApps(client.name)...)
		if len(apps) >= guideChoices {
			break
		}
	}
	apps = apps[:min(len(apps), guideChoices)]
	// One box per host: a host seen on two ports is still one rule, and two
	// check boxes sharing a key would share their state.
	hosts := make([]string, 0, guideChoices)
	seen := map[string]bool{}
	for _, d := range a.domains {
		if host := hostOnly(d.name); !seen[host] {
			seen[host] = true
			hosts = append(hosts, host)
		}
		if len(hosts) == guideChoices {
			break
		}
	}
	if len(apps) == 0 && len(hosts) == 0 {
		uikit.Meta(c, locales.AppsAndDomainsShowHere())
		return
	}
	box := func(key, label string, on bool, set func(bool)) {
		uikit.Checkbox(c.Key(key), &on, label).OnClick(func() { set(on) })
	}
	for _, app := range apps {
		box("guide-app:"+app.Path, app.Name, a.appInspectionEnabled(app.Path), func(on bool) { a.setAppInspection(app, on) })
	}
	for _, host := range hosts {
		box("guide-host:"+host, host, cfg.All || slices.Contains(cfg.Hosts, host), func(on bool) {
			if on {
				a.decryptHost(host)
				return
			}
			next := a.inspectionConfig()
			next.Hosts = slices.DeleteFunc(next.Hosts, func(h string) bool { return h == host })
			a.saveSSL(next)
		})
	}
	uikit.Meta(c, locales.HeadersCookiesAndBodiesOf())
}
