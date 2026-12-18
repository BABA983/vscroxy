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
	"github.com/egoist/mygo/style"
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
	a.captureCleared = false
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
// reports; both are guarded so one build cannot start a second check.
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

// advanceGuide is the guide's one completion check per tick, on the Live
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
		view.list.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	a.done(locales.SetupCompleteTheFirstDecrypted())
}

func (a *app) setupGuide() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// The guide's steps are read from what the app observes — the proxy it
	// read back, the certificate, the rules, the first decrypted request — so
	// it is made anew as the model ticks, as the frame it replaced was. It
	// holds no field being typed in.
	ui.Dynamic(func() {
		currentUpdates().revision.Get()
		a.guideChecks()
		done, current := a.guideCurrentStep()
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(t.Space(uikit.Space3XL), t.Space(uikit.SpaceXL))).Children(func() {
			ui.Column().Style(style.Width(520), style.MaxWidth(520), style.AlignSelf(style.Center), style.Gap(t.Space(uikit.SpaceL))).Label(locales.SetupGuide()).Children(func() {
				a.guideRequestCard(t)
				ui.Column().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel), style.Background(uikit.P.Background)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL))).Children(func() {
						uikit.BodyStrong(locales.CaptureThisComputersTraffic())
					})
					ui.Divider()
					for i, step := range guideStepTexts() {
						if i > 0 {
							ui.Divider()
						}
						// Step 3 stays open while waiting for the first request, so
						// more apps and domains can still be ticked.
						open := i == current || i == 2 && current == 3
						a.guideStep(t, i, step.title, step.summary, done[i], i == current, open)
					}
					ui.Divider()
					ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						if n := len(a.flows); n > 0 {
							uikit.Meta(locales.CapturedSoFar(n))
						}
						ui.Spacer()
						uikit.LinkButton(locales.SkipGuide()).OnClick(act(a.closeGuide))
					})
				})
			})
		})
	})
}

// Both paths open the editor without changing the computer's proxy or trust.
func (a *app) guideRequestCard(t *ui.Theme) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceS)), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel), style.Background(uikit.P.Background)).Children(func() {
		uikit.BodyStrong(locales.SendYourFirstRequest())
		uikit.Hint(locales.OpenPlaygroundNoSetup())
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
			uikit.PrimaryButton(locales.NewRequest()).OnClick(act(a.openCompose))
			uikit.SecondaryButton(locales.OpenPlayground()).OnClick(act(a.openPlayground))
		})
	})
}

// guideBanner is the guide once traffic exists: the current step, its main
// action, the full list on demand, and Skip. Completion is advanceGuide's job,
// so this function only draws.
func (a *app) guideBanner(t *ui.Theme) {
	ui.Show(seeing(func() bool { return a.guide && len(a.flows) > 0 }), func() {
		ui.Dynamic(func() {
			currentUpdates().revision.Get()
			a.guideChecks()
			done, current := a.guideCurrentStep()
			steps := guideStepTexts()
			ui.Column().Style(style.NoShrink(true), style.Width(style.Fill)).Children(func() {
				ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Background(uikit.P.Accent)).Children(func() {
					mark := ui.Row().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Radius(10), style.Justify(style.Center), style.Align(style.Center), style.Background(uikit.P.Primary), style.TextColor(uikit.P.PrimaryForeground))
					mark.Children(func() {
						uikit.Caption(fmt.Sprint(current + 1)).Style(style.FontWeight(style.Weight(500)))
					})
					uikit.BodyStrong(locales.StepTitle(current+1, steps[current].title)).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					a.guidePrimary(current)
					label := locales.ShowSteps()
					if a.guideExpanded {
						label = locales.HideSteps()
					}
					uikit.LinkButton(label).OnClick(func() {
						a.guideExpanded = !a.guideExpanded
						changed()
					})
					uikit.LinkButton(locales.SkipGuide()).OnClick(func() { a.closeGuide() })
				})
				if a.guideExpanded {
					ui.Divider()
					// The bottom padding is scrollable content, so the last step can be
					// scrolled clear of the viewport's edge and the table header below
					// it instead of being cut in half there.
					ui.ScrollView().Style(style.MaxHeight(12*uikit.HeightControl), style.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Label(locales.SetupGuide()).Children(func() {
						for i, step := range steps {
							if i > 0 {
								ui.Divider()
							}
							open := i == current || i == 2 && current == 3
							a.guideStep(t, i, step.title, step.summary, done[i], i == current, open)
						}
					})
				}
			})
		})
	})
}

// guidePrimary draws the one main action a step has. The full step and the
// banner both use it, so they cannot drift apart.
func (a *app) guidePrimary(step int) {
	switch step {
	case 0:
		if a.srv == nil || !a.srv.Running() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it in the full step.
			uikit.PrimaryButton(locales.StartCapture()).Disabled(a.srv == nil).OnClick(act(func() {
				go guarded(func() { a.startCapture() })
			}))
			return
		}
		uikit.PrimaryButton(locales.CaptureOneAppOnly()).OnClick(act(a.openClientSetup))
	case 1:
		s := &a.certificate
		uikit.PrimaryButton(locales.InstallAndTrust()).Disabled(s.checking).OnClick(act(func() {
			a.checkCertificate(true)
		}))
	}
}

// guideStep is one row of the checklist: its mark, title and summary, and
// what it asks for while open.
func (a *app) guideStep(t *ui.Theme, i int, title, summary string, done, current, open bool) {
	row := ui.Row().Key(fmt.Sprintf("guide-step-%d", i)).Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Align(style.Start))
	if current {
		row.Style(style.Background(uikit.P.Accent))
	}
	row.Label(locales.StepTitle(i+1, title)).Children(func() {
		mark := ui.Row().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Radius(10), style.Justify(style.Center), style.Align(style.Center))
		switch {
		case done:
			// A step that is behind you passed: green is that, and nothing
			// else in the checklist is.
			mark.Style(style.Background(uikit.P.Success), style.TextColor(uikit.P.PrimaryForeground)).Label(locales.Done()).Children(func() {
				ui.Icon(checkIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			})
		case current:
			mark.Style(style.Background(uikit.P.Primary), style.TextColor(uikit.P.PrimaryForeground)).Children(func() {
				uikit.Caption(fmt.Sprint(i + 1)).Style(style.FontWeight(style.Weight(500)))
			})
		default:
			mark.Style(style.Background(uikit.P.Foreground.Alpha(0.08)), style.TextColor(uikit.P.MutedForeground)).Children(func() {
				uikit.Caption(fmt.Sprint(i + 1))
			})
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			heading := uikit.Body(title).Style(style.TextColor(uikit.P.Foreground))
			if current {
				heading.Style(style.FontWeight(style.Weight(500)))
			}
			uikit.Meta(summary)
			if open {
				ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceXS), 0, 0, 0)).Children(func() {
					switch i {
					case 0:
						a.guideCapture(t)
					case 1:
						a.guideCertificate(t)
					case 2:
						a.guideDecrypt(t)
					case 3:
						uikit.Meta(locales.RulesApplyToNewConnections())
					}
				})
			}
		})
	})
}

func (a *app) guideCapture(t *ui.Theme) {
	if a.srv == nil || !a.srv.Running() {
		uikit.Callout(uikit.CalloutWarning, locales.CaptureIsStopped(), nil)
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it.
			a.guidePrimary(0)
			uikit.SecondaryButton(locales.DiagnoseCapture()).OnClick(act(func() {
				a.openDiagnostics(nil, diagnoseMac)
			}))
		})
		return
	}
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Meta(locales.ListeningAt())
		uikit.Meta(a.srv.Addr()).Style(style.Font(uikit.FontMono)).Selectable()
	})
	s := &a.systemProxy
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		a.guidePrimary(0)
		uikit.SecondaryButtonBusy(locales.TurnOnSystemProxy(), s.applying).Disabled(s.applying || s.checking).OnClick(act(func() {
			a.setSystemProxy(true)
		}))
		uikit.LinkButton(locales.DiagnoseCapture()).OnClick(act(func() { a.openDiagnostics(nil, diagnoseMac) }))
	})
	if s.checked || s.applying {
		status, color := a.systemProxyStatus(t)
		uikit.Caption(status).Style(style.TextColor(color))
	}
}

func (a *app) guideCertificate(t *ui.Theme) {
	s := &a.certificate
	status, color := a.certificateStatus(t)
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.BodyStrong(locales.ThisComputer()).Style(style.Grow(1))
			a.guidePrimary(1)
			// Until the check verifies trust, the Diagnostics page shows why
			// and offers the same install fix.
			if s.checked && (s.cert == nil || s.err != nil) {
				uikit.SecondaryButton(locales.Diagnose()).OnClick(act(func() {
					a.openDiagnostics(nil, diagnoseMac)
				}))
			}
		})
		uikit.Caption(status).Style(style.TextColor(color))
		a.guideCertificateRow(t, locales.Ios(), func() {
			simulator := uikit.LinkButton(locales.Simulator())
			if runtime.GOOS != "darwin" {
				simulator.Disabled(true)
				uikit.Tip(simulator, locales.IosSimulatorsOnlyOnMacOS())
			} else {
				simulator.OnClick(act(func() {
					a.openClientSetupTarget(clientTargetIOS)
				}))
			}
			uikit.LinkButton(locales.DeviceEllipsis()).OnClick(act(func() {
				a.deviceUI.platform = 0
				a.openDevices()
			}))
		})
		a.guideCertificateRow(t, locales.Android(), func() {
			// The Android target lists every adb device, including the emulator,
			// so one action covers both.
			uikit.LinkButton(locales.DeviceOrEmulatorEllipsis()).OnClick(act(func() {
				a.openClientSetupTarget(clientTargetAndroid)
			}))
		})
		a.guideCertificateRow(t, locales.Firefox(), func() {
			uikit.LinkButton(locales.SetUpEllipsis()).OnClick(act(func() {
				a.openClientSetupTarget(clientTargetFirefox)
			}))
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Meta(locales.DeveloperTools())
			for _, tool := range []struct{ label, runtime string }{
				{locales.NodeJs(), "Node.js"},
				{locales.Python(), "Python"},
				{locales.Curl(), "cURL"},
				{locales.Java(), "Java"},
			} {
				runtime := tool.runtime
				uikit.LinkButton(tool.label).OnClick(act(func() {
					if runtime == clientTargetJava {
						a.openClientSetupTarget(clientTargetJava)
					} else {
						a.openClientSetupExamples(runtime)
					}
				}))
			}
		})
	})
	uikit.Meta(locales.SomeAppsKeepTheirOwn())
}

// guideCertificateRow is one certificate target in step 2: its name and the
// one or two ways the existing setup flows install or trust the CA.
func (a *app) guideCertificateRow(t *ui.Theme, name string, actions func()) {
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Body(name).Style(style.Grow(1))
		actions()
	})
}

// guideDecrypt lists the apps and domains seen so far, each a check box
// that adds or removes its decryption rule at once.
func (a *app) guideDecrypt(t *ui.Theme) {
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
		uikit.Meta(locales.AppsAndDomainsShowHere())
		return
	}
	box := func(key, label string, on bool, set func(bool)) {
		uikit.Checkbox(ui.NewSignal(on), label).Key(key).OnClick(func() { set(!on) })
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
	uikit.Meta(locales.HeadersCookiesAndBodiesOf())
}
