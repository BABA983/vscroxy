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

func (a *app) setupGuide() {
	c := ui.Current()
	t := c.Theme()
	a.guideChecks()
	done, current := a.guideCurrentStep()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.Space3XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(t.Space(uikit.Space3XL), t.Space(uikit.SpaceXL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(520), style.MaxWidth(520), style.AlignSelf(style.Center), style.Gap(t.Space(uikit.SpaceL))).Label(locales.SetupGuide()).Children(func() {
			a.guideRequestCard(t)
			ui.Column().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(uikit.RadiusPanel), style.Background(style.Palette.Background)).Children(func() {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL))).Children(func() {
					uikit.BodyStrong(locales.CaptureThisComputersTraffic())
				})
				ui.Divider()
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					if n := len(a.flows); n > 0 {
						uikit.Meta(locales.CapturedSoFar(n))
					}
					ui.Spacer()
					if uikit.LinkButton(locales.SkipGuide()).Clicked() {
						a.closeGuide()
					}
				})
			})
		})
	})
}

// guideRequestCard is the request track of the first screen: one click opens
// the built-in Playground, with no proxy or certificate setup.
func (a *app) guideRequestCard(t *ui.Theme) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusPanel), style.Background(t.Background)).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			uikit.BodyStrong(locales.SendYourFirstRequest())
			uikit.Hint(locales.OpenPlaygroundNoSetup())
		})
		if uikit.PrimaryButton(locales.OpenPlayground()).Clicked() {
			a.openPlayground()
		}
	})
}

// guideBanner is the guide once traffic exists: the current step, its main
// action, the full list on demand, and Skip. Completion is advanceGuide's job,
// so this function only draws.
func (a *app) guideBanner(t *ui.Theme) {
	if !a.guide {
		return
	}
	a.guideChecks()
	done, current := a.guideCurrentStep()
	steps := guideStepTexts()
	ui.Column().Style(style.NoShrink(true), style.Width(style.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(uikit.Colors(t).Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Background(uikit.Colors(t).Accent)).Children(func() {
			// TODO(mygo 1.0): .Background(uikit.Colors(t).Primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(uikit.Colors(t).PrimaryForeground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			mark := ui.Row().Size(20, 20).Style(style.NoShrink(true), style.Radius(10), style.Justify(style.Center), style.Align(style.Center), style.Background(uikit.Colors(t).Primary), style.TextColor(uikit.Colors(t).PrimaryForeground))
			mark.Children(func() {
				uikit.Caption(fmt.Sprint(current + 1)).FontWeight(500)
			})
			uikit.BodyStrong(locales.StepTitle(current+1, steps[current].title)).Grow(1).MinWidth(0).SingleLine()
			a.guidePrimary(current)
			label := locales.ShowSteps()
			if a.guideExpanded {
				label = locales.HideSteps()
			}
			if uikit.LinkButton(label).Clicked() {
				a.guideExpanded = !a.guideExpanded
			}
			if uikit.LinkButton(locales.SkipGuide()).Clicked() {
				a.closeGuide()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.guideExpanded {
			ui.Divider()
			// The bottom padding is scrollable content, so the last step can be
			// scrolled clear of the viewport's edge and the table header below
			// it instead of being cut in half there.
			// TODO(mygo 1.0): .PaddingBottom(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingBottom(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
}

// guidePrimary draws the one main action a step has. The full step and the
// banner both use it, so they cannot drift apart.
func (a *app) guidePrimary(step int) {
	switch step {
	case 0:
		if a.srv == nil || !a.srv.Running() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it in the full step.
			if uikit.PrimaryButton(locales.StartCapture()).Disabled(a.srv == nil).Clicked() {
				go guarded(func() { a.startCapture() })
			}
			return
		}
		s := &a.systemProxy
		if uikit.PrimaryButtonBusy(locales.TurnOnSystemProxy(), s.applying).Disabled(s.applying || s.checking).Clicked() {
			a.setSystemProxy(true)
		}
	case 1:
		s := &a.certificate
		if uikit.PrimaryButton(locales.InstallAndTrust()).Disabled(s.checking).Clicked() {
			a.checkCertificate(true)
		}
	}
}

// guideStep is one row of the checklist: its mark, title and summary, and
// what it asks for while open.
func (a *app) guideStep(t *ui.Theme, i int, title, summary string, done, current, open bool) {
	p := uikit.Colors(t)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key(fmt.Sprintf("guide-step-%d", i)).Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Align(style.Start))
	if current {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(p.Accent)
	}
	row.Label(locales.StepTitle(i+1, title)).Children(func() {
		mark := ui.Row().Size(20, 20).Style(style.NoShrink(true), style.Radius(10), style.Justify(style.Center), style.Align(style.Center))
		switch {
		case done:
			// A step that is behind you passed: green is that, and nothing
			// else in the checklist is.
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			mark.Background(p.Success).TextColor(p.PrimaryForeground).Label(locales.Done()).Children(func() {
				ui.Icon(checkIcon).Size(uikit.IconInline, uikit.IconInline)
			})
		case current:
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			mark.Background(p.Primary).TextColor(p.PrimaryForeground).Children(func() {
				uikit.Caption(fmt.Sprint(i + 1)).FontWeight(500)
			})
		default:
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			mark.Background(t.Text.Alpha(0.08)).TextColor(t.TextMuted).Children(func() {
				uikit.Caption(fmt.Sprint(i + 1))
			})
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			heading := uikit.Body(title).TextColor(t.Text)
			if current {
				heading.FontWeight(500)
			}
			uikit.Meta(summary)
			if open {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.srv == nil || !a.srv.Running() {
		uikit.Callout(uikit.CalloutWarning, locales.CaptureIsStopped(), nil)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			// The step is called Start capturing, so its main action starts
			// capture; Diagnostics stays available beside it.
			a.guidePrimary(0)
			if uikit.SecondaryButton(locales.DiagnoseCapture()).Clicked() {
				a.openDiagnostics(nil, diagnoseMac)
			}
		})
		return
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Meta(locales.ListeningAt())
		uikit.Meta(a.srv.Addr()).Font(uikit.FontMono).Selectable()
	})
	s := &a.systemProxy
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		a.guidePrimary(0)
		if uikit.SecondaryButton(locales.CaptureOneAppOnly()).Clicked() {
			a.openClientSetup()
		}
	})
	if s.checked || s.applying {
		status, color := a.systemProxyStatus(t)
		uikit.Caption(status).TextColor(color)
	}
}

func (a *app) guideCertificate(t *ui.Theme) {
	s := &a.certificate
	status, color := a.certificateStatus(t)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.BodyStrong(locales.ThisComputer()).Grow(1)
			a.guidePrimary(1)
			// Until the check verifies trust, the Diagnostics page shows why
			// and offers the same install fix.
			if s.checked && (s.cert == nil || s.err != nil) {
				if uikit.SecondaryButton(locales.Diagnose()).Clicked() {
					a.openDiagnostics(nil, diagnoseMac)
				}
			}
		})
		uikit.Caption(status).TextColor(color)
		a.guideCertificateRow(t, locales.Ios(), func() {
			simulator := uikit.LinkButton(locales.Simulator())
			if runtime.GOOS != "darwin" {
				simulator.Disabled(true)
				uikit.Tip(simulator, locales.IosSimulatorsOnlyOnMacOS())
			} else if simulator.Clicked() {
				a.openClientSetupTarget(clientTargetIOS)
			}
			if uikit.LinkButton(locales.DeviceEllipsis()).Clicked() {
				a.deviceUI.platform = 0
				a.openDevices()
			}
		})
		a.guideCertificateRow(t, locales.Android(), func() {
			// The Android target lists every adb device, including the emulator,
			// so one action covers both.
			if uikit.LinkButton(locales.DeviceOrEmulatorEllipsis()).Clicked() {
				a.openClientSetupTarget(clientTargetAndroid)
			}
		})
		a.guideCertificateRow(t, locales.Firefox(), func() {
			if uikit.LinkButton(locales.SetUpEllipsis()).Clicked() {
				a.openClientSetupTarget(clientTargetFirefox)
			}
		})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Meta(locales.DeveloperTools())
			for _, tool := range []struct{ label, runtime string }{
				{locales.NodeJs(), "Node.js"},
				{locales.Python(), "Python"},
				{locales.Curl(), "cURL"},
				{locales.Java(), "Java"},
			} {
				if uikit.LinkButton(tool.label).Clicked() {
					if tool.runtime == clientTargetJava {
						a.openClientSetupTarget(clientTargetJava)
					} else {
						a.openClientSetupExamples(tool.runtime)
					}
				}
			}
		})
	})
	uikit.Meta(locales.SomeAppsKeepTheirOwn())
}

// guideCertificateRow is one certificate target in step 2: its name and the
// one or two ways the existing setup flows install or trust the CA.
func (a *app) guideCertificateRow(t *ui.Theme, name string, actions func()) {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Body(name).Grow(1)
		actions()
	})
}

// guideDecrypt lists the apps and domains seen so far, each a check box
// that adds or removes its decryption rule at once.
func (a *app) guideDecrypt(t *ui.Theme) {
	c := ui.Current()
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
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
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
	uikit.Meta(locales.HeadersCookiesAndBodiesOf())
}
