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
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// guideChoices bounds the apps and domains step 3 lists: the busiest first.
const guideChoices = 6

// guideSteps reports which steps are done, in order, and the first decrypted
// request once one arrived. The facts are kept by the tally as flows arrive
// and leave, so this stays O(1) on a capture of any size.
func (a *app) guideSteps() (done [4]bool, decrypted int) {
	decrypted = -1
	captured := a.tally.live > 0
	for _, id := range a.tally.decrypted[a.tally.decryptedAt:] {
		if _, live := a.tally.known[id]; live {
			decrypted = id
			break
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

type guideInputs struct {
	done                                               [4]bool
	current, count                                     int
	expanded                                           bool
	available, running                                 bool
	addr                                               string
	proxyStatus                                        system.ProxyStatus
	proxyChecked, proxyChecking, applying, writeFailed bool
	certChecked, certChecking, installing, hasCert     bool
}

// Only the open step supplies controls. In particular, incoming traffic
// does not rebuild the collapsed banner while waiting for decryption.
func (a *app) guideInputs(banner bool) (g guideInputs) {
	g.done, _ = a.guideSteps()
	for g.current < 3 && g.done[g.current] {
		g.current++
	}
	g.expanded = !banner || a.guideExpanded
	if !banner {
		g.count = len(a.flows)
	}
	if !g.expanded {
		g.done = [4]bool{}
	}
	switch g.current {
	case 0:
		g.available = a.srv != nil
		g.running = g.available && a.srv.Running()
		if g.expanded && g.running {
			g.addr = a.srv.Addr()
			s := &a.systemProxy
			g.proxyStatus, g.proxyChecked, g.proxyChecking = s.check.Status, s.checked, s.checking
			g.applying, g.writeFailed = s.applying, s.writeErr != nil
		}
	case 1:
		s := &a.certificate
		g.certChecking = s.checking
		if g.expanded {
			g.certChecked, g.installing, g.hasCert = s.checked, s.installing, s.cert != nil
		}
	}
	return g
}

// advanceGuide is the guide's one completion check per tick, on the Live
// page. The first decrypted request closes the guide and selects that row,
// whether the full page or the banner was on screen.
func (a *app) advanceGuide() {
	if a.tallyStale() {
		a.recount()
	}
	done, decrypted := a.guideSteps()
	if !done[3] {
		// All earlier candidates have left the capture. Keep this cursor
		// mutation here, not in the reactive read of guideSteps.
		a.tally.decryptedAt = len(a.tally.decrypted)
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
	a.guideChecks()
	inputs := derive(func() guideInputs { return a.guideInputs(false) })
	ui.DynamicOn(inputs.Get, func(g guideInputs) {
		done, current := g.done, g.current
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(uikit.Space3XL, uikit.SpaceXL)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(uikit.SettingsWidth), style.AlignSelf(style.Center), style.Gap(uikit.SpaceL)).Label(locales.SetupGuide()).Children(func() {
				a.guideRequestCard()
				ui.Column().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel), style.Background(uikit.P.Background)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Padding(uikit.SpaceL, uikit.SpaceXL)).Children(func() {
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
						a.guideStep(i, step.title, step.summary, done[i], i == current, open)
					}
					ui.Divider()
					ui.Row().Style(style.Width(style.Fill), style.Padding(uikit.SpaceXS, uikit.SpaceM), style.Align(style.Center)).Children(func() {
						if n := g.count; n > 0 {
							uikit.Meta(locales.CapturedSoFar(n))
						}
						ui.Spacer()
						uikit.LinkButton(locales.SkipGuide(), closeIcon).OnClick(act(a.closeGuide))
					})
				})
			})
		})
	})
}

// Both paths open the editor without changing the computer's proxy or trust.
func (a *app) guideRequestCard() {
	ui.Column().Style(style.Width(style.Fill), style.Padding(uikit.SpaceL, uikit.SpaceXL), style.Gap(uikit.SpaceS), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel), style.Background(uikit.P.Background)).Children(func() {
		uikit.BodyStrong(locales.SendYourFirstRequest())
		uikit.Hint(locales.OpenPlaygroundNoSetup())
		ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true)).Children(func() {
			uikit.SecondaryButton(locales.NewRequest(), plusIcon).OnClick(act(a.openCompose))
			uikit.SecondaryButton(locales.OpenPlayground(), playgroundIcon).OnClick(act(a.openPlayground))
		})
	})
}

// guideBanner is the guide once traffic exists: the current step, its main
// action, the full list on demand, and Skip. Completion is advanceGuide's job,
// so this function only draws.
func (a *app) guideBanner() {
	ui.Show(observeValue(func() bool { return a.guide && len(a.flows) > 0 }), func() {
		a.guideChecks()
		inputs := derive(func() guideInputs { return a.guideInputs(true) })
		ui.DynamicOn(inputs.Get, func(g guideInputs) {
			done, current := g.done, g.current
			steps := guideStepTexts()
			ui.Column().Style(style.NoShrink(true), style.Width(style.Fill)).Children(func() {
				ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Background(uikit.P.Accent)).Children(func() {
					mark := ui.Row().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Radius(uikit.RadiusRound), style.Justify(style.Center), style.Align(style.Center), style.Background(uikit.P.Primary), style.TextColor(uikit.P.PrimaryForeground))
					mark.Children(func() {
						uikit.Caption(fmt.Sprint(current + 1)).Style(style.FontWeight(style.Weight(500)))
					})
					uikit.BodyStrong(locales.StepTitle(current+1, steps[current].title)).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					label, icon := locales.ShowSteps(), chevronIcon
					if g.expanded {
						label, icon = locales.HideSteps(), lucide.ChevronUp()
					} else {
						a.guidePrimary(current)
					}
					uikit.LinkButton(label, icon).OnClick(func() {
						a.guideExpanded = !a.guideExpanded
						changed()
					})
					uikit.LinkButton(locales.SkipGuide(), closeIcon).OnClick(act(a.closeGuide))
				})
				if g.expanded {
					ui.Divider()
					// The bottom padding is scrollable content, so the last step can be
					// scrolled clear of the viewport's edge and the table header below
					// it instead of being cut in half there.
					ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.MaxHeight(12*uikit.HeightControl), style.Padding(0, 0, uikit.SpaceM, 0)).Label(locales.SetupGuide()).Children(func() {
						for i, step := range steps {
							if i > 0 {
								ui.Divider()
							}
							open := i == current || i == 2 && current == 3
							a.guideStep(i, step.title, step.summary, done[i], i == current, open)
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
			uikit.PrimaryButton(locales.StartCapture(), captureIcon).Disabled(a.srv == nil).OnClick(act(func() {
				go guarded(func() { a.startCapture() })
			}))
			return
		}
		uikit.PrimaryButton(locales.CaptureOneAppOnly(), clientIcon).OnClick(act(a.openClientSetup))
	case 1:
		s := &a.certificate
		uikit.PrimaryButton(locales.InstallAndTrust(), trustIcon).Disabled(s.checking).OnClick(act(func() {
			a.checkCertificate(true)
		}))
	}
}

// guideStep is one row of the checklist: its mark, title and summary, and
// what it asks for while open.
func (a *app) guideStep(i int, title, summary string, done, current, open bool) {
	row := ui.Row().Key(fmt.Sprintf("guide-step-%d", i)).Style(style.Width(style.Fill), style.Gap(uikit.SpaceL), style.Padding(uikit.SpaceL, uikit.SpaceXL), style.Align(style.Start))
	if current {
		row.Style(style.Background(uikit.P.Accent))
	}
	row.Label(locales.StepTitle(i+1, title)).Children(func() {
		mark := ui.Row().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Radius(uikit.RadiusRound), style.Justify(style.Center), style.Align(style.Center))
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
			mark.Style(style.Background(uikit.P.Muted), style.TextColor(uikit.P.MutedForeground)).Children(func() {
				uikit.Caption(fmt.Sprint(i + 1))
			})
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(uikit.SpaceXS)).Children(func() {
			heading := uikit.Body(title).Style(style.TextColor(uikit.P.Foreground))
			if current {
				heading.Style(style.FontWeight(style.Weight(500)))
			}
			uikit.Meta(summary)
			if open {
				ui.Column().Style(style.Width(style.Fill), style.Gap(uikit.SpaceM), style.Padding(uikit.SpaceXS, 0, 0, 0)).Children(func() {
					switch i {
					case 0:
						a.guideCapture()
					case 1:
						a.guideCertificate()
					case 2:
						a.guideDecrypt()
					case 3:
						uikit.Meta(locales.RulesApplyToNewConnections())
					}
				})
			}
		})
	})
}

func (a *app) guideCapture() {
	if a.srv == nil || !a.srv.Running() {
		uikit.Callout(uikit.CalloutWarning, derive(func() string {
			if a.errText != "" {
				return a.errText
			}
			return locales.CaptureIsStopped()
		}).Get, nil)
		ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it.
			a.guidePrimary(0)
			uikit.SecondaryButton(locales.DiagFixProxySettings(), settingsIcon).OnClick(act(func() { a.openSettings(1) }))
			uikit.SecondaryButton(locales.DiagnoseCapture(), diagnoseIcon).OnClick(act(func() {
				a.openDiagnostics(nil, diagnoseMac)
			}))
		})
		return
	}
	ui.Row().Style(style.Gap(uikit.SpaceXS)).Children(func() {
		uikit.Meta(locales.ListeningAt())
		uikit.Meta(a.srv.Addr()).Style(style.Font(uikit.FontMono)).Selectable()
	})
	s := &a.systemProxy
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
		a.guidePrimary(0)
		uikit.SecondaryButtonBusy(locales.TurnOnSystemProxy(), s.applying, upstreamIcon).Disabled(s.applying || s.checking).OnClick(act(func() {
			a.setSystemProxy(true)
		}))
		uikit.SecondaryButton(locales.DiagnoseCapture(), diagnoseIcon).OnClick(act(func() { a.openDiagnostics(nil, diagnoseMac) }))
	})
	if s.checked || s.applying {
		status, color := a.systemProxyStatus()
		uikit.Caption(status).Style(style.TextColor(color))
	}
}

func (a *app) guideCertificate() {
	s := &a.certificate
	status, color := a.certificateStatus()
	ui.Column().Style(style.Width(style.Fill), style.Gap(uikit.SpaceXS)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			uikit.BodyStrong(locales.ThisComputer()).Style(style.Grow(1))
			a.guidePrimary(1)
			// Until the check verifies trust, the Diagnostics page shows why
			// and offers the same install fix.
			if s.checked && (s.cert == nil || s.err != nil) {
				uikit.SecondaryButton(locales.Diagnose(), diagnoseIcon).OnClick(act(func() {
					a.openDiagnostics(nil, diagnoseMac)
				}))
			}
		})
		uikit.Caption(status).Style(style.TextColor(color))
		a.guideCertificateRow(locales.Ios(), func() {
			if runtime.GOOS == "darwin" {
				uikit.LinkButton(locales.Simulator(), deviceIcon).OnClick(act(func() {
					a.openClientSetupTarget(clientTargetIOS)
				}))
			}
			uikit.LinkButton(locales.DeviceEllipsis(), deviceIcon).OnClick(act(func() {
				a.deviceUI.platform = 0
				a.openDevices()
			}))
		})
		a.guideCertificateRow(locales.Android(), func() {
			// The Android target lists every adb device, including the emulator,
			// so one action covers both.
			uikit.LinkButton(locales.DeviceOrEmulatorEllipsis(), deviceIcon).OnClick(act(func() {
				a.openClientSetupTarget(clientTargetAndroid)
			}))
		})
		a.guideCertificateRow(locales.Firefox(), func() {
			uikit.LinkButton(locales.SetUpEllipsis(), clientIcon).OnClick(act(func() {
				a.openClientSetupTarget(clientTargetFirefox)
			}))
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Meta(locales.DeveloperTools())
			for _, tool := range []struct{ label, runtime string }{
				{locales.NodeJs(), "Node.js"},
				{locales.Python(), "Python"},
				{locales.Curl(), "cURL"},
				{locales.Java(), "Java"},
			} {
				runtime := tool.runtime
				uikit.LinkButton(tool.label, terminalIcon).OnClick(act(func() {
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
func (a *app) guideCertificateRow(name string, actions func()) {
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.HeightRow), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
		uikit.Body(name).Style(style.Grow(1))
		actions()
	})
}

type guideRules struct {
	apps          [guideChoices]capture.SSLApp
	hosts         [guideChoices]string
	appOn, hostOn [guideChoices]bool
	nApps, nHosts int
}

func (a *app) guideRules() (r guideRules) {
	cfg := a.inspectionConfig()
	for _, client := range a.clients {
		r.nApps += copy(r.apps[r.nApps:], a.capturedApps(client.name))
		if r.nApps == guideChoices {
			break
		}
	}
	for i, app := range r.apps[:r.nApps] {
		r.appOn[i] = a.appInspectionEnabled(app.Path)
	}
	// One box per host: a host seen on two ports is still one rule, and two
	// check boxes sharing a key would share their state.
	for _, d := range a.domains {
		if host := hostOnly(d.name); !slices.Contains(r.hosts[:r.nHosts], host) {
			r.hosts[r.nHosts] = host
			r.hostOn[r.nHosts] = cfg.All || slices.Contains(cfg.Hosts, host)
			r.nHosts++
		}
		if r.nHosts == guideChoices {
			break
		}
	}
	return r
}

// guideDecrypt lists the apps and domains seen so far, each a check box
// that adds or removes its decryption rule at once.
func (a *app) guideDecrypt() {
	ui.DynamicOn(derive(a.guideRules).Get, func(r guideRules) {
		if r.nApps == 0 && r.nHosts == 0 {
			uikit.Meta(locales.AppsAndDomainsShowHere())
			return
		}
		box := func(key, label string, on bool, set func(bool)) {
			uikit.Checkbox(ui.NewSignal(on), label).Key(key).OnClick(act(func() { set(!on) }))
		}
		for i, app := range r.apps[:r.nApps] {
			box("guide-app:"+app.Path, app.Name, r.appOn[i], func(on bool) { a.setAppInspection(app, on) })
		}
		for i, host := range r.hosts[:r.nHosts] {
			box("guide-host:"+host, host, r.hostOn[i], func(on bool) {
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
	})
}
