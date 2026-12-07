package app

import (
	"cmp"
	"runtime"
	"strings"

	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) clientSetupModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.clientUI
	if !s.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&s.open, locales.SetUpALocalClient2(), func() {
		// The dialog is as tall as its content, up to the window: a short
		// panel does not leave a block of empty canvas under the last card.
		uikit.DialogColumn(uikit.SettingsWidth).MaxHeight(min(700, height-80)).Children(func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.DialogTitle(locales.SetUpALocalClient2())
				ui.Spacer()
				a.clientSetupBadge(t)
			})
			uikit.Tabs(&s.tab, "Client setup", locales.OneClick(), locales.Examples())
			if s.tab == 0 {
				a.clientSetupOneClick(t)
			} else {
				a.clientSetupExamples(t)
			}
			if s.problem != "" {
				uikit.Tip(uikit.ErrorText(s.problem).MaxLines(2), s.problem)
			}
			uikit.DialogFooter().Children(func() {
				if s.tab == 0 && s.target == clientTargetJava && s.javaConfirm {
					uikit.Hint(locales.ReplaceOnlyThisAppS()).Grow(1)
					if uikit.SecondaryButton(locales.Cancel()).Clicked() {
						s.javaConfirm = false
					}
					// TODO(mygo 1.0): this handler changes s.javaConfirm, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					clientActionButton(locales.ImportCa(), a.srv != nil && a.srv.Running()).OnClick(func() {
						s.javaConfirm = false
						a.importJavaCA()
					})
					return
				}
				if uikit.SecondaryButton(locales.PhoneTabletSetup()).Clicked() {
					s.open = false
					a.openDevices()
				}
				if uikit.SecondaryButton(locales.Diagnose()).Clicked() {
					s.open = false
					a.diagnostics.target = s.url
					a.openDiagnostics(nil, diagnoseProcess)
				}
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					s.open = false
				}
				if a.srv == nil || !a.srv.Running() {
					if uikit.PrimaryButton(locales.StartCapture()).Disabled(a.srv == nil).Clicked() {
						go guarded(func() { a.startCapture() })
					}
				}
			})
		})
	})
}

// clientActionButton is the one action a panel offers while capture runs. With
// capture stopped the footer's Start capture owns the primary face, so a
// panel action is secondary and disabled until the listener exists.
func clientActionButton(label string, running bool) ui.Element {
	// A panel action hugs its label: a column would otherwise stretch it to
	// the card's width, which reads as a second full-width field.
	if running {
		return uikit.PrimaryButton(label).AlignSelf(style.Start)
	}
	return uikit.SecondaryButton(label).AlignSelf(style.Start)
}

func (a *app) clientSetupBadge(t *ui.Theme) {
	p := a.clientProxy()
	if a.srv != nil && a.srv.Running() {
		uikit.Badge(locales.ProxyBadge(p.Addr), t.Accent)
		return
	}
	uikit.Badge(locales.CaptureStopped(), t.TextMuted)
}

func (a *app) clientSetupOneClick(t *ui.Theme) {
	s := &a.clientUI
	p := a.clientProxy()
	running := a.srv != nil && a.srv.Running()
	if s.target == clientTargetAndroid && !s.androidLoaded && !s.androidLoading {
		a.loadAndroidDevices()
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		uikit.SettingsCard("", func() {
			uikit.SettingsCardRow(locales.Client(), "", func() {
				uikit.Select(&s.target, clientTargets).Label(locales.Client()).Width(220)
			})
		})
		uikit.SettingsCard("", func() {
			uikit.SettingsCardBlock("", "", func() {
				switch s.target {
				case clientTargetChrome:
					a.clientChromePanel(t, p, running)
				case clientTargetFirefox:
					a.clientFirefoxPanel(t, p, running)
				case clientTargetAndroid:
					a.clientAndroidPanel(t, p, running)
				case clientTargetIOS:
					a.clientIOSPanel(t, p, running)
				case clientTargetJava:
					a.clientJavaPanel(t, p, running)
				case clientTargetElectron:
					a.clientElectronPanel(t, p, running)
				case clientTargetContainer:
					a.clientContainerPanel(t, p, running)
				default:
					a.clientTerminalPanel(t, p, running)
				}
			})
		})
		if s.last != "" {
			uikit.SettingsCard("", func() {
				uikit.SettingsCardBlock(locales.LastCommand(), "", func() {
					uikit.Code(s.last).Selectable().MaxLines(3)
				})
			})
		}
	})
}

func (a *app) clientTerminalPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	uikit.Hint(locales.OpensANewTerminalWindow())
	env, _ := clientsetup.Environment(p)
	var preview []string
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "NODE_USE_ENV_PROXY", "NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "REQUESTS_CA_BUNDLE":
			preview = append(preview, entry)
		}
	}
	uikit.Code(strings.Join(preview, "\n")).Selectable().MaxLines(7)
	if p.BundlePath == "" {
		uikit.Callout(uikit.CalloutWarning, locales.SystemCaBundleUnavailableOnly(), nil)
	} else {
		uikit.Meta(locales.SslCABundleNote(p.BundlePath))
	}
	clientActionButton(locales.OpenTerminal(), running).Disabled(!running).OnClick(func() {
		a.openProxiedTerminal()
	})
	uikit.Meta(locales.NodeExtraCaCertsAdds())
}

func (a *app) clientContainerPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	s := &a.clientUI
	uikit.Hint(locales.RunsANewContainerFrom())
	uikit.FormRow(locales.Container(), "", "", func() {
		uikit.Input(&s.container).Label(locales.Container()).Placeholder(locales.ContainerPlaceholder()).FillWidth()
	})
	host := "host.docker.internal"
	if runtime.GOOS == "linux" {
		host = "127.0.0.1 (host network)"
	}
	uikit.Meta(locales.ContainerProxyHint(host))
	if p.BundlePath == "" {
		uikit.Callout(uikit.CalloutWarning, locales.SystemCaBundleUnavailableOnly(), nil)
	} else {
		uikit.Meta(locales.ContainerCaMounted())
	}
	clientActionButton(locales.InterceptContainer(), running).
		Disabled(!running || strings.TrimSpace(s.container) == "").OnClick(func() {
		a.openInterceptContainer()
	})
	uikit.Meta(locales.ContainerLimitations())
}

func (a *app) clientChromePanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Hint(locales.OpensChromeWithATemporary())
	uikit.Code("--user-data-dir=<temporary profile>\n--proxy-server=http://" + addr).Selectable().MaxLines(2)
	clientActionButton(locales.OpenChrome(), running).Disabled(!running).OnClick(func() {
		a.openProxiedChrome()
	})
	switch runtime.GOOS {
	case "linux":
		uikit.Meta(locales.ChromeOnLinuxReadsNss())
	default:
		uikit.Meta(locales.ChromeUsesThisSystemS())
	}
}

func (a *app) clientFirefoxPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Hint(locales.OpensFirefoxWithATemporary())
	uikit.Code("network.proxy.type=1 · HTTP/SSL " + addr + "\nsecurity.enterprise_roots.enabled=true").Selectable().MaxLines(2)
	clientActionButton(locales.OpenFirefox(), running).Disabled(!running).OnClick(func() {
		a.openProxiedFirefox()
	})
	if runtime.GOOS == "windows" {
		uikit.Meta(locales.FirefoxUsesTheWindowsRoot())
	} else {
		uikit.Meta(locales.TheTemporaryProfileTrustsThe())
	}
}

func (a *app) clientAndroidPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	c := ui.Current()
	s := &a.clientUI
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if len(s.android) > 0 {
			choice := s.androidChoice()
			uikit.Select(&choice, s.androidLabels()).Label(locales.AndroidDevice()).Width(280)
			s.setAndroidChoice(choice)
		} else {
			uikit.Meta(locales.NoAndroidDeviceOrEmulator())
		}
		if uikit.SecondaryButton(locales.Refresh()).Clicked() {
			s.androidLoaded = false
			a.loadAndroidDevices()
		}
	})
	switch {
	case s.androidLoading:
		uikit.Meta(locales.LookingForAdbDevices())
	case s.androidProblem != "":
		uikit.Tip(uikit.ErrorText(s.androidProblem).MaxLines(2), s.androidProblem)
	case len(s.android) == 0:
		uikit.Meta(locales.StartAnEmulatorOrConnect())
	}
	_, applied := s.androidApplied[s.androidSerial]
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
		clientActionButton(locales.SetProxy(), running).Disabled(!running || s.androidSerial == "" || s.androidPending).OnClick(func() {
			a.applyAndroidProxy()
		})
		if uikit.SecondaryButton(locales.UndoProxy()).Disabled(s.androidSerial == "" || (!applied && p.Addr == "")).Clicked() {
			a.clearAndroidProxy()
		}
		if uikit.SecondaryButton(locales.ForgetSavedProxy()).Disabled(!applied).Clicked() {
			a.forgetAndroidProxy()
		}
		if uikit.SecondaryButton(locales.CopyCaToDevice()).Disabled(!running || s.androidSerial == "").Clicked() {
			a.pushAndroidCA()
		}
		if uikit.SecondaryButton(locales.InstallSystemCa()).Disabled(!running || s.androidSerial == "" || s.androidPending).Clicked() {
			a.installAndroidSystemCA()
		}
		if uikit.SecondaryButton(locales.NetworkSecurityConfig()).Clicked() {
			s.androidSnippet = !s.androidSnippet
		}
	})
	uikit.Meta(locales.UsesAdbReverseSo127())
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.androidSnippet {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			if uikit.SecondaryButton(locales.CopySnippet()).Clicked() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.Services().WriteClipboard(clientsetup.AndroidNetworkSecurityConfig())
				a.done(locales.CopiedTheNetworkSecurityConfig())
			}
		})
		uikit.Meta(locales.TheSnippetTrustsTheCaOnlyIn())
		uikit.Code(clientsetup.AndroidNetworkSecurityConfig()).Selectable().MaxLines(12)
	}
	uikit.Meta(locales.TheCaIsCopiedTo())
	uikit.Meta(locales.InstallingASystemCaRebootBehavior())
}

func (a *app) clientIOSPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	if runtime.GOOS != "darwin" {
		uikit.Meta(locales.IosSimulatorsRunOnlyOn())
		return
	}
	uikit.Hint(locales.AddsThePublicCaTo())
	uikit.Code("xcrun simctl keychain booted add-root-cert " + cmp.Or(p.CAPath, "<CA>")).Selectable().MaxLines(2)
	clientActionButton(locales.InstallCaInBootedSimulator(), running).Disabled(!running).OnClick(func() {
		a.installSimulatorCA()
	})
}

func (a *app) clientJavaPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	c := ui.Current()
	s := &a.clientUI
	keystore := a.javaTruststorePath()
	if keystore == "" {
		uikit.Meta(locales.TheSettingsDirectoryIsUnknown())
		return
	}
	if !s.javaChecked && s.javaCACerts == "" {
		s.javaChecked = true
		if plan, err := clientsetup.JavaTruststorePlan(p, keystore); err != nil {
			s.javaProblem = err.Error()
		} else {
			s.javaCACerts = plan.CACerts
		}
	}
	if s.javaCACerts == "" {
		uikit.Tip(uikit.ErrorText(cmp.Or(s.javaProblem, locales.JdkCacertsAreUnavailable())).MaxLines(3), s.javaProblem)
		return
	}
	commands, err := clientsetup.JavaTruststoreCommands(p, keystore, s.javaCACerts)
	if err != nil {
		uikit.Tip(uikit.ErrorText(err.Error()).MaxLines(3), err.Error())
		return
	}
	command := clientsetup.JoinCommands(commands, runtime.GOOS == "windows")
	uikit.Hint(locales.CopiesTheJdkSCacerts())
	uikit.Tip(uikit.Meta(locales.JdkCACerts(s.javaCACerts)).Font(uikit.FontMono).Selectable().MaxLines(2), s.javaCACerts)
	uikit.Tip(uikit.Meta(locales.Truststore(keystore)).Font(uikit.FontMono).Selectable().MaxLines(2), keystore)
	uikit.Code(command).Selectable().MaxLines(8)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
		if uikit.SecondaryButton(locales.CopyCommands()).Clicked() {
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			c.Services().WriteClipboard(command)
			a.done(locales.CopiedKeytoolCommands())
		}
		// TODO(mygo 1.0): this handler changes s.javaConfirm, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		clientActionButton(locales.ImportText(), running).Disabled(!running).OnClick(func() {
			s.javaConfirm = true
		})
	})
	uikit.Meta(locales.TheTruststoreStartsAsA())
	args, err := clientsetup.JVMArgs(p, keystore)
	if err == nil {
		argsText := clientsetup.POSIXCommandLine("java", args)
		if runtime.GOOS == "windows" {
			argsText = clientsetup.WindowsCommandLine("java", args)
		}
		uikit.Code(argsText).Selectable().MaxLines(3)
	}
}

func (a *app) clientElectronPanel(t *ui.Theme, p clientsetup.Proxy, running bool) {
	s := &a.clientUI
	uikit.FormRow(locales.App(), "", "", func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Input(&s.electronPath).Label(locales.ElectronApp()).Placeholder("/Applications/Slack.app or /usr/bin/app").Font(uikit.FontMono).Grow(1).MinWidth(uikit.WidthField)
			if uikit.SecondaryButton(locales.ChooseApp()).Clicked() && a.win != nil {
				win := a.win
				go guarded(func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Title:                      locales.ChooseAnElectronApp(),
						Directory:                  runtime.GOOS == "darwin",
						TreatPackagesAsDirectories: false,
					})
					win.Update(func() {
						if err != nil {
							a.fail(locales.ChooseElectronApp(), err)
						} else if len(paths) > 0 {
							s.electronPath = paths[0]
						}
					})
				})
			}
		})
	})
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Code("--proxy-server=http://" + addr).Selectable().MaxLines(1)
	clientActionButton(locales.LaunchWithProxy(), running).Disabled(!running || strings.TrimSpace(s.electronPath) == "").OnClick(func() {
		a.launchElectronApp()
	})
	uikit.Meta(locales.NeverDisablesCertificateVerificationCertificate())
}

func (a *app) clientSetupExamples(t *ui.Theme) {
	c := ui.Current()
	s := &a.clientUI
	p := a.clientProxy()
	running := a.srv != nil && a.srv.Running()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		uikit.SettingsCard("", func() {
			uikit.SettingsCardBlock("", "", func() {
				ui.Form(func() {
					uikit.FormRow(locales.ClientRuntime(), "", "", func() {
						uikit.Select(&s.runtime, []string{"cURL", "Node.js", "Python", "Go"}).Label(locales.ClientRuntime()).Width(uikit.WidthField)
					})
					uikit.FormRow(locales.SetupHttpsUrl(), "", "", func() {
						uikit.Input(&s.url).Label(locales.SetupHttpsUrl()).FillWidth()
					})
				})
			})
		})
		uikit.SettingsCard("", func() {
			uikit.SettingsCardBlock("", "", func() {
				addr := p.Addr
				uikit.Body(locales.ProxyListener(cmp.Or(addr, locales.NotRunning())))
				uikit.Meta(locales.TheExampleTrustsOnlyThe())
				example := clientExample(s.runtime, addr, p.CAPath, s.url)
				clientActionButton(locales.CopyClientExample(), running).Disabled(addr == "" || p.CAPath == "").OnClick(func() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(example)
					a.done(locales.CopiedClientSetup(s.runtime))
				})
				uikit.Code(example).Selectable()
				uikit.Meta(locales.RunItThenUseDiagnose())
			})
		})
	})
}
