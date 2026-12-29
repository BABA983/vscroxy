package app

import (
	"cmp"
	"fmt"
	"runtime"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) clientSetupModal() {
	c := ui.Current()
	s := &a.clientUI
	size := c.Size()
	running := func() bool { return a.srv != nil && a.srv.Running() }
	uikit.Modal(bindField(&s.open), locales.SetUpALocalClient2(), func() {
		// The dialog is as tall as its content, up to the window: a short
		// panel does not leave a block of empty canvas under the last card.
		uikit.DialogColumn(uikit.SettingsWidth).Style(style.MaxHeight(func() float32 {
			return min(700, size.Get().Height-80)
		})).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
				uikit.DialogTitle(locales.SetUpALocalClient2())
				ui.Spacer()
				a.clientSetupBadge()
			})
			tab := bindField(&s.tab)
			uikit.Tabs(tab, "Client setup", locales.OneClick(), locales.Examples())
			// Each page is its own set of cards, made as the tab changes.
			ui.DynamicOn(tab.Get, func(tab int) {
				if tab == 0 {
					a.clientSetupOneClick()
					return
				}
				a.clientSetupExamples()
			})
			ui.Show(observeValue(func() bool { return s.problem != "" }), func() {
				uikit.Tip(uikit.ErrorText(observeField(&s.problem).Get).Style(style.MaxLines(2)), s.problem)
			})
			uikit.DialogFooter().Children(func() {
				// Importing into Java's truststore asks first, and says what
				// the import replaces.
				ui.Show(observeValue(func() bool { return s.tab == 0 && s.target == clientTargetJava && s.javaConfirm }), func() {
					uikit.Hint(locales.ReplaceOnlyThisAppS()).Style(style.Grow(1))
					uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { s.javaConfirm = false }))
					clientActionButton(locales.ImportCa(), importIcon, running()).
						Disabled(derive(func() bool { return a.srv == nil || !a.srv.Running() }).Get).
						OnClick(act(func() {
							s.javaConfirm = false
							a.importJavaCA()
						}))
				})
				ui.Show(observeValue(func() bool { return !(s.tab == 0 && s.target == clientTargetJava && s.javaConfirm) }), func() {
					uikit.SecondaryButton(locales.PhoneTabletSetup(), deviceIcon).OnClick(act(func() {
						s.open = false
						a.openDevices()
					}))
					uikit.SecondaryButton(locales.Diagnose(), diagnoseIcon).OnClick(act(func() {
						s.open = false
						a.diagnostics.target = s.url
						a.openDiagnostics(nil, diagnoseProcess)
					}))
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() { s.open = false }))
					ui.Show(derive(func() bool { return a.srv == nil || !a.srv.Running() }), func() {
						uikit.PrimaryButton(locales.StartCapture(), captureIcon).
							Disabled(observeValue(func() bool { return a.srv == nil }).Get).
							OnClick(act(func() { go guarded(func() { a.startCapture() }) }))
					})
				})
			})
		})
	})
}

// clientActionButton is the one action a panel offers while capture runs. With
// capture stopped the footer's Start capture owns the primary face, so a
// panel action is secondary and disabled until the listener exists.
func clientActionButton(label string, icon *ui.SVG, running bool) ui.Element {
	// A panel action hugs its label: a column would otherwise stretch it to
	// the card's width, which reads as a second full-width field.
	if running {
		return uikit.PrimaryButton(label, icon).Style(style.AlignSelf(style.Start))
	}
	return uikit.SecondaryButton(label, icon).Style(style.AlignSelf(style.Start))
}

func (a *app) clientSetupBadge() {
	p := a.clientProxy()
	if a.srv != nil && a.srv.Running() {
		uikit.Badge(locales.ProxyBadge(p.Addr), style.Palette.Accent)
		return
	}
	uikit.Badge(locales.CaptureStopped(), style.Palette.TextMuted)
}

func (a *app) clientSetupOneClick() {
	s := &a.clientUI
	p := a.clientProxy()
	running := a.srv != nil && a.srv.Running()
	if s.target == clientTargetAndroid && !s.androidLoaded && !s.androidLoading {
		a.loadAndroidDevices()
	}
	uikit.PaneScroll().Style(style.Shrink(1), style.MinHeight(0), style.Gap(uikit.SpaceL)).Children(func() {
		uikit.SettingsCard("", func() {
			uikit.SettingsCardRow(locales.Client(), "", func() {
				uikit.Select(bindField(&s.target), clientTargets).Label(locales.Client()).Style(style.Width(220))
			})
		})
		// The client's panel is what its own state makes of it: another
		// client, or a device list or truststore that arrived, makes it anew.
		type panelKey struct {
			target         string
			running        bool
			androidLoading bool
			androidCount   int
			androidSerial  string
			androidSnippet bool
			androidProblem string
			javaCACerts    string
			javaProblem    string
			javaConfirm    bool
		}
		key := func() panelKey {
			return panelKey{target: s.target, running: running,
				androidLoading: s.androidLoading, androidCount: len(s.android),
				androidSerial: s.androidSerial, androidSnippet: s.androidSnippet,
				androidProblem: s.androidProblem, javaCACerts: s.javaCACerts,
				javaProblem: s.javaProblem, javaConfirm: s.javaConfirm}
		}
		ui.DynamicOn(derive(key).Get, func(key panelKey) {
			uikit.SettingsCard("", func() {
				uikit.SettingsCardBlock("", "", func() {
					switch key.target {
					case clientTargetChrome:
						a.clientChromePanel(p, running)
					case clientTargetFirefox:
						a.clientFirefoxPanel(p, running)
					case clientTargetAndroid:
						a.clientAndroidPanel(p, running)
					case clientTargetIOS:
						a.clientIOSPanel(p, running)
					case clientTargetJava:
						a.clientJavaPanel(p, running)
					case clientTargetElectron:
						a.clientElectronPanel(p, running)
					case clientTargetContainer:
						a.clientContainerPanel(p, running)
					default:
						a.clientTerminalPanel(p, running)
					}
				})
			})
		})
		ui.Show(derive(func() bool { return s.last != "" && s.lastTarget == s.target }).Get, func() {
			uikit.SettingsCard("", func() {
				uikit.SettingsCardBlock(locales.LastCommand(), "", func() {
					uikit.Code(observeField(&s.last).Get).Style(style.MaxLines(3)).Selectable()
				})
			})
		})
	})
}

func (a *app) clientTerminalPanel(p clientsetup.Proxy, running bool) {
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
	uikit.Code(strings.Join(preview, "\n")).Style(style.MaxLines(7)).Selectable()
	if p.BundlePath == "" {
		uikit.Callout(uikit.CalloutWarning, locales.SystemCaBundleUnavailableOnly(), nil)
	} else {
		uikit.Meta(locales.SslCABundleNote(p.BundlePath))
	}
	clientActionButton(locales.OpenTerminal(), terminalIcon, running).Disabled(!running).OnClick(act(a.openProxiedTerminal))
	uikit.Meta(locales.NodeExtraCaCertsAdds())
}

func (a *app) clientContainerPanel(p clientsetup.Proxy, running bool) {
	s := &a.clientUI
	uikit.Hint(locales.RunsANewContainerFrom())
	uikit.FormRow(locales.Container(), "", "", func() {
		uikit.Input(bindField(&s.container)).Placeholder(locales.ContainerPlaceholder()).Style(style.Width(style.Fill)).Label(locales.Container())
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
	clientActionButton(locales.InterceptContainer(), captureIcon, running).
		Disabled(derive(func() bool { return !running || strings.TrimSpace(s.container) == "" }).Get).
		OnClick(act(a.openInterceptContainer))
	uikit.Meta(locales.ContainerLimitations())
}

func (a *app) clientChromePanel(p clientsetup.Proxy, running bool) {
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Hint(locales.OpensChromeWithATemporary())
	uikit.Code("--user-data-dir=<temporary profile>\n--proxy-server=http://" + addr).Style(style.MaxLines(2)).Selectable()
	clientActionButton(locales.OpenChrome(), openIcon, running).Disabled(!running).OnClick(act(a.openProxiedChrome))
	switch runtime.GOOS {
	case "linux":
		uikit.Meta(locales.ChromeOnLinuxReadsNss())
		if p.CAPath != "" {
			c := ui.Current()
			command := fmt.Sprintf(`certutil -A -d "sql:$HOME/.local/share/pki/nssdb" -n %s -t 'C,,' -i %s`, brand.Name, clientsetup.POSIXQuote(p.CAPath))
			uikit.Code(command).Selectable()
			uikit.SecondaryButton(locales.Copy(), copyIcon).OnClick(func() { c.WriteClipboard(command) })
		}
	default:
		uikit.Meta(locales.ChromeUsesThisSystemS())
	}
}

func (a *app) clientFirefoxPanel(p clientsetup.Proxy, running bool) {
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Hint(locales.OpensFirefoxWithATemporary())
	uikit.Code("network.proxy.type=1 · HTTP/SSL " + addr + "\nsecurity.enterprise_roots.enabled=true").Style(style.MaxLines(2)).Selectable()
	clientActionButton(locales.OpenFirefox(), openIcon, running).Disabled(!running).OnClick(act(a.openProxiedFirefox))
	if runtime.GOOS == "windows" {
		uikit.Meta(locales.FirefoxUsesTheWindowsRoot())
	} else {
		uikit.Meta(locales.TheTemporaryProfileTrustsThe())
	}
}

func (a *app) clientAndroidPanel(p clientsetup.Proxy, running bool) {
	c := ui.Current()
	s := &a.clientUI
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if len(s.android) > 0 {
			choice := ui.NewSignal(s.androidChoice())
			ui.Watch(choice.Get, func(v, prev string) {
				if v != prev && v != s.androidChoice() {
					s.setAndroidChoice(v)
					changed()
				}
			})
			uikit.Select(choice, s.androidLabels()).Label(locales.AndroidDevice()).Style(style.Width(280))
		} else {
			uikit.Meta(locales.NoAndroidDeviceOrEmulator())
		}
		uikit.SecondaryButton(locales.Refresh(), refreshIcon).OnClick(act(func() {
			s.androidLoaded = false
			a.loadAndroidDevices()
		}))
	})
	switch {
	case s.androidLoading:
		uikit.Meta(locales.LookingForAdbDevices())
	case s.androidProblem != "":
		uikit.Tip(uikit.ErrorText(s.androidProblem).Style(style.MaxLines(2)), s.androidProblem)
	case len(s.android) == 0:
		uikit.Meta(locales.StartAnEmulatorOrConnect())
	}
	_, applied := s.androidApplied[s.androidSerial]
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true)).Children(func() {
		clientActionButton(locales.SetProxy(), upstreamIcon, running).
			Disabled(observeValue(func() bool { return !running || s.androidSerial == "" || s.androidPending }).Get).
			OnClick(act(a.applyAndroidProxy))
		uikit.SecondaryButton(locales.UndoProxy(), resetIcon).
			Disabled(observeValue(func() bool { return s.androidSerial == "" || !applied && p.Addr == "" }).Get).
			OnClick(act(a.clearAndroidProxy))
		uikit.SecondaryButton(locales.ForgetSavedProxy(), clearIcon).Disabled(!applied).OnClick(act(a.forgetAndroidProxy))
		uikit.SecondaryButton(locales.CopyCaToDevice(), copyIcon).
			Disabled(observeValue(func() bool { return !running || s.androidSerial == "" }).Get).
			OnClick(act(a.pushAndroidCA))
		uikit.SecondaryButton(locales.InstallSystemCa(), trustIcon).
			Disabled(observeValue(func() bool { return !running || s.androidSerial == "" || s.androidPending }).Get).
			OnClick(act(a.installAndroidSystemCA))
		uikit.SecondaryButton(locales.NetworkSecurityConfig(), settingsIcon).OnClick(act(func() { s.androidSnippet = !s.androidSnippet }))
	})
	uikit.Meta(locales.UsesAdbReverseSo127())
	if s.androidSnippet {
		ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
			uikit.SecondaryButton(locales.CopySnippet(), copyIcon).OnClick(act(func() {
				c.WriteClipboard(clientsetup.AndroidNetworkSecurityConfig())
				a.done(locales.CopiedTheNetworkSecurityConfig())
			}))
		})
		uikit.Meta(locales.TheSnippetTrustsTheCaOnlyIn())
		uikit.Code(clientsetup.AndroidNetworkSecurityConfig()).Style(style.MaxLines(12)).Selectable()
	}
	uikit.Meta(locales.TheCaIsCopiedTo())
	uikit.Meta(locales.InstallingASystemCaRebootBehavior())
}

func (a *app) clientIOSPanel(p clientsetup.Proxy, running bool) {
	if runtime.GOOS != "darwin" {
		uikit.Meta(locales.IosSimulatorsRunOnlyOn())
		return
	}
	uikit.Hint(locales.AddsThePublicCaTo())
	uikit.Code("xcrun simctl keychain booted add-root-cert " + cmp.Or(p.CAPath, "<CA>")).Style(style.MaxLines(2)).Selectable()
	clientActionButton(locales.InstallCaInBootedSimulator(), trustIcon, running).Disabled(!running).OnClick(act(a.installSimulatorCA))
}

func (a *app) clientJavaPanel(p clientsetup.Proxy, running bool) {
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
		// The plan is what the panel shows: the next pass draws it.
		a.invalidate()
	}
	if s.javaCACerts == "" {
		uikit.Tip(uikit.ErrorText(cmp.Or(s.javaProblem, locales.JdkCacertsAreUnavailable())).Style(style.MaxLines(3)), s.javaProblem)
		return
	}
	commands, err := clientsetup.JavaTruststoreCommands(p, keystore, s.javaCACerts)
	if err != nil {
		uikit.Tip(uikit.ErrorText(err.Error()).Style(style.MaxLines(3)), err.Error())
		return
	}
	command := clientsetup.JoinCommands(commands, runtime.GOOS == "windows")
	uikit.Hint(locales.CopiesTheJdkSCacerts())
	uikit.Tip(uikit.Meta(locales.JdkCACerts(s.javaCACerts)).Style(style.Font(uikit.FontMono), style.MaxLines(2)).Selectable(), s.javaCACerts)
	uikit.Tip(uikit.Meta(locales.Truststore(keystore)).Style(style.Font(uikit.FontMono), style.MaxLines(2)).Selectable(), keystore)
	uikit.Code(command).Style(style.MaxLines(8)).Selectable()
	ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true)).Children(func() {
		uikit.SecondaryButton(locales.CopyCommands(), copyIcon).OnClick(act(func() {
			c.WriteClipboard(command)
			a.done(locales.CopiedKeytoolCommands())
		}))
		clientActionButton(locales.ImportText(), importIcon, running).Disabled(!running).OnClick(act(func() {
			s.javaConfirm = true
		}))
	})
	uikit.Meta(locales.TheTruststoreStartsAsA())
	args, err := clientsetup.JVMArgs(p, keystore)
	if err == nil {
		argsText := clientsetup.POSIXCommandLine("java", args)
		if runtime.GOOS == "windows" {
			argsText = clientsetup.WindowsCommandLine("java", args)
		}
		uikit.Code(argsText).Style(style.MaxLines(3)).Selectable()
	}
}

func (a *app) clientElectronPanel(p clientsetup.Proxy, running bool) {
	s := &a.clientUI
	uikit.FormRow(locales.App(), "", "", func() {
		ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			uikit.Input(bindField(&s.electronPath)).Placeholder(locales.ElectronAppExample()).Style(style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(uikit.WidthField)).Label(locales.ElectronApp())
			uikit.SecondaryButton(locales.ChooseApp(), folderIcon).OnClick(act(func() {
				if a.win == nil {
					return
				}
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
							changed()
						}
					})
				})
			}))
		})
	})
	addr := cmp.Or(p.Addr, "127.0.0.1:7890")
	uikit.Code("--proxy-server=http://" + addr).Style(style.MaxLines(1)).Selectable()
	clientActionButton(locales.LaunchWithProxy(), openIcon, running).
		Disabled(derive(func() bool { return !running || strings.TrimSpace(s.electronPath) == "" }).Get).
		OnClick(act(a.launchElectronApp))
	uikit.Meta(locales.NeverDisablesCertificateVerificationCertificate())
}

func (a *app) clientSetupExamples() {
	c := ui.Current()
	s := &a.clientUI
	p := a.clientProxy()
	running := a.srv != nil && a.srv.Running()
	uikit.PaneScroll().Style(style.Shrink(1), style.MinHeight(0), style.Gap(uikit.SpaceL)).Children(func() {
		uikit.SettingsCard("", func() {
			uikit.SettingsCardBlock("", "", func() {
				ui.Form(func() {
					uikit.FormRow(locales.ClientRuntime(), "", "", func() {
						uikit.Select(bindField(&s.runtime), []string{"cURL", "Node.js", "Python", "Go"}).Label(locales.ClientRuntime()).Style(style.Width(uikit.WidthField))
					})
					uikit.FormRow(locales.SetupHttpsUrl(), "", "", func() {
						uikit.Input(bindField(&s.url)).Style(style.Width(style.Fill)).Label(locales.SetupHttpsUrl())
					})
				})
			})
		})
		// The example is made from the runtime and URL above it, so it is
		// made anew as either changes; the fields themselves stay mounted.
		type exampleKey struct{ runtime, url string }
		ui.DynamicOn(observeValue(func() exampleKey { return exampleKey{s.runtime, s.url} }).Get, func(key exampleKey) {
			uikit.SettingsCard("", func() {
				uikit.SettingsCardBlock("", "", func() {
					addr := p.Addr
					uikit.Body(locales.ProxyListener(cmp.Or(addr, locales.NotRunning())))
					uikit.Meta(locales.TheExampleTrustsOnlyThe())
					example := clientExample(key.runtime, addr, p.CAPath, key.url)
					clientActionButton(locales.CopyClientExample(), copyIcon, running).Disabled(addr == "" || p.CAPath == "").OnClick(act(func() {
						c.WriteClipboard(example)
						a.done(locales.CopiedClientSetup(key.runtime))
					}))
					uikit.Code(example).Selectable()
					uikit.Meta(locales.RunItThenUseDiagnose())
				})
			})
		})
	})
}
