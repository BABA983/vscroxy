package app

// The setup guide: a request-first card and four steps from a fresh install
// to the first decrypted request. With no traffic at all it is the whole page;
// once any traffic arrives it shrinks to a banner above the table, so the
// steps never hide what was already captured. Each step completes from what
// the app observes, not from a button the user presses: the OS proxy read
// back, the certificate check, a decryption rule, a decrypted request. Skip
// guide closes it; the command palette opens it again.

import (
	"fmt"
	"runtime"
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
// request once one arrived. The facts are kept by the tally as flows arrive
// and leave, so this stays O(1) on a capture of any size.
func (a *app) guideSteps() (done [4]bool, decrypted int) {
	decrypted = -1
	if a.tallyStale() {
		a.recount()
	}
	captured := a.tally.live > 0
	for a.tally.decryptedAt < len(a.tally.decrypted) {
		id := a.tally.decrypted[a.tally.decryptedAt]
		if _, live := a.tally.known[id]; live {
			decrypted = id
			break
		}
		a.tally.decryptedAt++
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

// guideChecks starts the system proxy and certificate checks that a step
// reports; both are guarded so a frame cannot start a second check.
func (a *app) guideChecks() {
	if s := &a.certificate; !s.checked && !s.checking {
		a.checkCertificate(false)
	}
	if s := &a.systemProxy; !s.checked && !s.checking && !s.applying {
		a.checkSystemProxy(false)
	}
}

// guideStepTexts are the four steps in the reader's language.
func guideStepTexts() []struct{ title, summary string } {
	return []struct{ title, summary string }{
		{locales.SetupGuideStartCapturing(), locales.SetupGuideStartCapturingHint()},
		{locales.SetupGuideTrustTheCertificate(), locales.SetupGuideTrustTheCertificateHint()},
		{locales.SetupGuideChooseWhatToDecrypt(), locales.SetupGuideChooseWhatToDecryptHint()},
		{locales.SetupGuideDone(), locales.SetupGuideDoneHint()},
	}
}

// guideCurrentStep is the first step not done yet, up to the request itself.
func (a *app) guideCurrentStep() (done [4]bool, current int) {
	done, _ = a.guideSteps()
	for current < 3 && done[current] {
		current++
	}
	return done, current
}

// advanceGuide is the guide's one completion check per frame, on the Live
// page. The first decrypted request closes the guide and selects that row,
// whether the full page or the banner was on screen.
func (a *app) advanceGuide() {
	done, decrypted := a.guideSteps()
	if !done[3] {
		return
	}
	a.closeGuide()
	a.pickedID = decrypted
	a.restoreSelection()
	if view := a.views.activeView(); view != nil {
		view.list.ScrollIntoView(a.picked)
	}
	a.done(locales.SetupCompleteTheFirstDecrypted())
}

func (a *app) setupGuide(c *ui.Context) {
	t := c.Theme()
	a.guideChecks()
	done, current := a.guideCurrentStep()
	ui.Scroll(c).Fill().Padding(t.Space(uikit.Space3XL), t.Space(uikit.SpaceXL)).Children(func() {
		ui.Column(c).Width(520).MaxWidth(520).AlignSelf(ui.Center).Gap(t.Space(uikit.SpaceL)).Label(locales.SetupGuide()).Children(func() {
			a.guideRequestCard(c, t)
			ui.Column(c).FillWidth().Border(1, t.Border).Radius(uikit.RadiusPanel).Background(t.Background).Children(func() {
				ui.Row(c).FillWidth().Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)).Children(func() {
					uikit.BodyStrong(c, locales.CaptureThisComputersTraffic())
				})
				ui.Divider(c)
				for i, step := range guideStepTexts() {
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

// guideRequestCard is the request track of the first screen: one click opens
// the built-in Playground, with no proxy or certificate setup.
func (a *app) guideRequestCard(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)).Gap(t.Space(uikit.SpaceL)).
		AlignItems(ui.Center).Border(1, t.Border).Radius(uikit.RadiusPanel).Background(t.Background).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS)).Children(func() {
			uikit.BodyStrong(c, locales.SendYourFirstRequest())
			uikit.Hint(c, locales.OpenPlaygroundNoSetup())
		})
		if uikit.PrimaryButton(c, locales.OpenPlayground()).Clicked() {
			a.openPlayground()
		}
	})
}

// guideBanner is the guide once traffic exists: the current step, its main
// action, the full list on demand, and Skip. Completion is advanceGuide's job,
// so this function only draws.
func (a *app) guideBanner(c *ui.Context, t *ui.Theme) {
	if !a.guide {
		return
	}
	a.guideChecks()
	done, current := a.guideCurrentStep()
	steps := guideStepTexts()
	ui.Column(c).Shrink(0).FillWidth().Children(func() {
		ui.Row(c).MinHeight(uikit.HeightControl).Padding(0, t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).
			AlignItems(ui.Center).Background(uikit.Colors(t).Accent).Children(func() {
			mark := ui.Row(c).Size(20, 20).Shrink(0).Radius(10).Justify(ui.Center).AlignItems(ui.Center).
				Background(uikit.Colors(t).Primary).TextColor(uikit.Colors(t).PrimaryForeground)
			mark.Children(func() {
				uikit.Caption(c, fmt.Sprint(current+1)).FontWeight(500)
			})
			uikit.BodyStrong(c, locales.StepTitle(current+1, steps[current].title)).Grow(1).MinWidth(0).SingleLine()
			a.guidePrimary(c, current)
			label := locales.ShowSteps()
			if a.guideExpanded {
				label = locales.HideSteps()
			}
			if uikit.LinkButton(c, label).Clicked() {
				a.guideExpanded = !a.guideExpanded
			}
			if uikit.LinkButton(c, locales.SkipGuide()).Clicked() {
				a.closeGuide()
			}
		})
		if a.guideExpanded {
			ui.Divider(c)
			// The bottom padding is scrollable content, so the last step can be
			// scrolled clear of the viewport's edge and the table header below
			// it instead of being cut in half there.
			ui.Scroll(c).MaxHeight(12 * uikit.HeightControl).
				PaddingBottom(t.Space(uikit.SpaceM)).Label(locales.SetupGuide()).Children(func() {
				for i, step := range steps {
					if i > 0 {
						ui.Divider(c)
					}
					open := i == current || i == 2 && current == 3
					a.guideStep(c, t, i, step.title, step.summary, done[i], i == current, open)
				}
			})
		}
	})
}

// guidePrimary draws the one main action a step has. The full step and the
// banner both use it, so they cannot drift apart.
func (a *app) guidePrimary(c *ui.Context, step int) {
	switch step {
	case 0:
		if a.srv == nil || !a.srv.Running() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it in the full step.
			if uikit.PrimaryButton(c, locales.StartCapture()).Disabled(a.srv == nil).Clicked() {
				go guarded(func() { a.startCapture() })
			}
			return
		}
		s := &a.systemProxy
		if uikit.PrimaryButtonBusy(c, locales.TurnOnSystemProxy(), s.applying).Disabled(s.applying || s.checking).Clicked() {
			a.setSystemProxy(true)
		}
	case 1:
		s := &a.certificate
		if uikit.PrimaryButton(c, locales.InstallAndTrust()).Disabled(s.checking).Clicked() {
			a.checkCertificate(true)
		}
	}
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
			a.guidePrimary(c, 0)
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
		a.guidePrimary(c, 0)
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
	ui.Column(c).FillWidth().Gap(t.Space(uikit.SpaceXS)).Children(func() {
		ui.Row(c).FillWidth().Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
			uikit.BodyStrong(c, locales.ThisComputer()).Grow(1)
			a.guidePrimary(c, 1)
			// Until the check verifies trust, the Diagnostics page shows why
			// and offers the same install fix.
			if s.checked && (s.cert == nil || s.err != nil) {
				if uikit.SecondaryButton(c, locales.Diagnose()).Clicked() {
					a.openDiagnostics(nil, diagnoseMac)
				}
			}
		})
		uikit.Caption(c, status).TextColor(color)
		a.guideCertificateRow(c, t, locales.Ios(), func() {
			simulator := uikit.LinkButton(c, locales.Simulator())
			if runtime.GOOS != "darwin" {
				simulator.Disabled(true)
				uikit.Tip(c, simulator, locales.IosSimulatorsOnlyOnMacOS())
			} else if simulator.Clicked() {
				a.openClientSetupTarget(clientTargetIOS)
			}
			if uikit.LinkButton(c, locales.DeviceEllipsis()).Clicked() {
				a.deviceUI.platform = 0
				a.openDevices()
			}
		})
		a.guideCertificateRow(c, t, locales.Android(), func() {
			// The Android target lists every adb device, including the emulator,
			// so one action covers both.
			if uikit.LinkButton(c, locales.DeviceOrEmulatorEllipsis()).Clicked() {
				a.openClientSetupTarget(clientTargetAndroid)
			}
		})
		a.guideCertificateRow(c, t, locales.Firefox(), func() {
			if uikit.LinkButton(c, locales.SetUpEllipsis()).Clicked() {
				a.openClientSetupTarget(clientTargetFirefox)
			}
		})
		ui.Row(c).FillWidth().Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Wrap().Children(func() {
			uikit.Meta(c, locales.DeveloperTools())
			for _, tool := range []struct{ label, runtime string }{
				{locales.NodeJs(), "Node.js"},
				{locales.Python(), "Python"},
				{locales.Curl(), "cURL"},
				{locales.Java(), "Java"},
			} {
				if uikit.LinkButton(c, tool.label).Clicked() {
					if tool.runtime == clientTargetJava {
						a.openClientSetupTarget(clientTargetJava)
					} else {
						a.openClientSetupExamples(tool.runtime)
					}
				}
			}
		})
	})
	uikit.Meta(c, locales.SomeAppsKeepTheirOwn())
}

// guideCertificateRow is one certificate target in step 2: its name and the
// one or two ways the existing setup flows install or trust the CA.
func (a *app) guideCertificateRow(c *ui.Context, t *ui.Theme, name string, actions func()) {
	ui.Row(c).FillWidth().MinHeight(uikit.HeightRow).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
		uikit.Body(c, name).Grow(1)
		actions()
	})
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
