package app

// The sections of Settings: configuration that is set once and rarely
// changed, as macOS forms, labels in a column beside their controls and what
// a setting does under it. A change applies at once; the few that need the
// app to restart say so, and show Restart to apply while one is pending.
// Tools that are switched often (rules, throttling, breakpoints) live in
// the title bar and Tools, not here.

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// settingsCardRow keeps the Settings pages' label, control, hint order while
// the kit's row takes the title, description and control. It is used across
// all seven pages, so a page reads the same as the card it is built from.
func settingsCardRow(label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	return uikit.SettingsCardRow(label, hint, func() { control() }, tip...)
}

// settingsCardBlock is settingsCardRow for content that needs the card's full
// width: a multiline field, a list of editors or certificate details.
func settingsCardBlock(label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	return uikit.SettingsCardBlock(label, hint, func() { control() }, tip...)
}

// settingRow is a page row with a stable id. A changed row gets the marker
// and reset menu; the id, not the localized label, chooses both.
func (a *app) settingRow(id, label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	spec, ok := settingByID(id)
	if !ok {
		return settingsCardRow(label, control, hint, tip...)
	}
	return uikit.SettingsCardRowWithReset(label, hint, spec.modified(a), func() { control() }, a.settingMenu(spec), tip...)
}

// settingBlock is settingRow for an editor that takes the card's full width.
func (a *app) settingBlock(id, label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	spec, ok := settingByID(id)
	if !ok {
		return settingsCardBlock(label, control, hint, tip...)
	}
	return uikit.SettingsCardBlockWithReset(label, hint, spec.modified(a), func() { control() }, a.settingMenu(spec), tip...)
}

func (a *app) settingMenu(spec settingSpec) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(locales.SettingsResetToDefault()).Chosen() {
			a.resetSetting(spec.id)
		}
	}
}

// logLevelLabel names a stored level in the reader's language; the value in
// settings.json and on the command line stays an applog identifier.
func logLevelLabel(name string) string {
	switch name {
	case applog.LevelTrace:
		return locales.LogLevelTrace()
	case applog.LevelDebug:
		return locales.LogLevelDebug()
	case applog.LevelWarning:
		return locales.LogLevelWarning()
	case applog.LevelError:
		return locales.LogLevelError()
	case applog.LevelOff:
		return locales.LogLevelOff()
	default:
		return locales.LogLevelInfo()
	}
}

// restartPending marks a saved setting the running app does not use yet.
func restartPending(pending bool) {
	c := ui.Current()
	if pending {
		uikit.Tip(uikit.StatusPill(locales.RestartToApply(), uikit.Colors(c.Theme()).Warning), locales.SavedTheAppUsesIt())
	}
}

func (a *app) generalSettings(t *ui.Theme) {
	uikit.SettingsCardPage(locales.General(), locales.RulesConfigurationFilesAndHelp(), func() {
		uikit.SettingsCard(locales.Language(), func() {
			a.languageSettings()
		})
		uikit.SettingsCard(locales.Notifications(), func() {
			a.settingRow("general.attentionSignals", locales.AttentionSignals(), func() ui.Element {
				modes := []string{attentionAuto, attentionOn, attentionOff}
				selected := max(slices.Index(modes, a.attentionMode()), 0)
				return ui.Row().Children(func() { // as wide as its segments
					uikit.Segmented(&selected, locales.Auto(), locales.AttentionSignalsOn(), locales.Off()).Label(locales.AttentionSignals())
					if modes[selected] != a.attentionMode() {
						a.setAttentionMode(modes[selected])
					}
				})
			}, locales.AttentionSignalsHint())
		})
		uikit.SettingsCard(locales.MenuBar(), func() {
			a.settingRow("general.animateTray", locales.AnimateMenuBarCat(), func() ui.Element {
				on := a.trayAnimation
				toggle := uikit.SettingsSwitch(&on, locales.AnimateMenuBarCat())
				if toggle.Changed() {
					a.setTrayAnimation(on)
				}
				return toggle
			}, locales.AnimateMenuBarCatHint())
		})
		uikit.SettingsCard(locales.WorkspaceTrust(), func() {
			trusted, untrusted := a.trustLists()
			settingsCardRow(locales.WorkspaceTrust(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.ManageWorkspaceTrust()).Clicked() {
						a.openWorkspaceTrust()
					}
				})
			}, locales.WorkspaceTrustHint()+" "+locales.ProjectDecisionCount(len(trusted), len(untrusted)))
		})
		uikit.SettingsCard(locales.Logging(), func() {
			a.settingRow("general.logLevel", locales.LogLevel(), func() ui.Element {
				selected := applog.EffectiveLevel()
				control := uikit.SelectLabels(&selected, applog.LevelNames(), logLevelLabel).
					Label(locales.LogLevel()).Width(uikit.WidthField).Disabled(applog.FlagLevelOverridden())
				if control.Changed() {
					a.setLogLevel(selected)
				}
				return control
			}, logLevelHint())
		})
		uikit.SettingsCard(locales.Collections(), func() {
			a.settingBlock("general.projectFolder", locales.ProjectFolder(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
						field := uikit.Input(&a.projectInput).Label(locales.ProjectFolder()).Placeholder(locales.Automatic()).MinWidth(260).Grow(1)
						// Leaving the field or pressing Enter applies what it holds,
						// as Save used to; a value that is already applied is left
						// alone instead of reloading the library for nothing.
						if (field.Submitted() || field.FocusLeft()) && a.projectInput != a.projectDir {
							a.setProjectDir(a.projectInput)
						}
						if a.projectDir != "" && uikit.SecondaryButton(locales.UseDefaultFolder()).Clicked() {
							a.setProjectDir("")
						}
					})
				})
			}, locales.ProjectFolderHint())
		})
		uikit.SettingsCard(locales.RulesAndConfiguration(), func() {
			settingsCardRow(locales.DebuggingRules(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.ManageRules()).Clicked() {
						a.openRules()
					}
				})
			}, locales.MapRewriteBlockOrDelay())
			settingsCardRow(locales.Configuration(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.ReloadConfiguration()).Clicked() {
						a.reloadConfig()
					}
				})
			}, locales.ReadRulesScriptsHostProfiles())
			settingsCardRow(locales.BackUpAndShare(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					if uikit.SecondaryButton(locales.Export()).Clicked() {
						a.chooseConfigExport()
					}
					if uikit.SecondaryButton(locales.ImportText()).Clicked() {
						a.chooseConfigImport()
					}
				})
			}, locales.OneFileWithTheSettings())
		})
		uikit.SettingsCard(locales.ExternalLinksSettings(), func() {
			a.settingBlock("general.trustedLinkHosts", locales.TrustedLinkHosts(), func() ui.Element {
				hosts := slices.Clone(a.trustedLinkHosts)
				slices.Sort(hosts)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					if len(hosts) == 0 {
						uikit.Hint(locales.NoTrustedLinkHosts())
					}
					for _, host := range hosts {
						uikit.Mono(host).Selectable()
					}
					if uikit.SecondaryButton(locales.ClearTrustedLinkHosts()).Disabled(len(hosts) == 0).Clicked() {
						a.trustedLinkHosts = nil
						a.persistSettings()
						a.done(locales.TrustedLinkHostsCleared())
					}
				})
			}, locales.TrustedLinkHostsHint())
		})
		uikit.SettingsCard(locales.Startup(), func() {
			settingsCardRow(locales.OpenVscroxyAtLogin(), func() ui.Element {
				on := a.openAtLogin
				toggle := uikit.SettingsSwitch(&on, locales.OpenVscroxyAtLogin())
				if toggle.Changed() {
					a.setOpenAtLogin(on)
				}
				return toggle
			}, locales.OpenVscroxyAtLoginHint())
			a.cliSettingsRow(t)
		})
		uikit.SettingsCard(locales.Notifications(), func() {
			a.settingBlock("general.dismissedNotices", locales.DismissedNotices(), func() ui.Element {
				ids := slices.Clone(a.dismissedNotices)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
					if len(ids) == 0 {
						uikit.Hint(locales.NoDismissedNotices())
					} else {
						for _, id := range ids {
							uikit.Caption(id).SingleLine()
						}
					}
					ui.Spacer()
					if uikit.SecondaryButton(locales.ResetDismissedNotices()).Disabled(len(ids) == 0).Clicked() {
						a.resetSetting("general.dismissedNotices")
					}
				})
			}, locales.DismissedNoticesHint())
		})
		uikit.SettingsCard(locales.Help(), func() {
			a.settingRow("general.setupGuide", locales.SetupGuide(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.ShowSetupGuide()).Disabled(a.guide).Clicked() {
						a.openGuide()
					}
				})
			}, locales.CapturingTrustingTheCertificateAnd())
		})
		uikit.SettingsCard(locales.Updates(), func() {
			a.settingRow("general.checkForUpdates", locales.CheckForUpdates(), func() ui.Element {
				on := a.updateCheck
				toggle := uikit.SettingsSwitch(&on, locales.CheckForUpdates())
				if toggle.Changed() {
					a.updateCheck = on
					a.persistSettings()
				}
				return toggle
			}, locales.CheckForUpdatesHint())
			settingsCardRow(locales.CheckForUpdatesNow(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.CheckForUpdatesNow()).Clicked() {
						a.manualUpdateCheck()
					}
				})
			}, locales.CheckForUpdatesNowHint())
		})
		uikit.SettingsCard(locales.AboutVscroxy(), func() {
			settingsCardRow(locales.Version(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(version.String())
					if uikit.SecondaryButton(locales.AboutVscroxy()).Clicked() {
						a.openAbout()
					}
				})
			}, locales.AboutLicenseLine())
			a.dataFolderRow(t)
		})
	})
}

// setOpenAtLogin asks the OS to start the app at login, or to stop. The
// switch then shows the OS's answer, not the request, because registration may
// wait for approval in System Settings.
func (a *app) setOpenAtLogin(on bool) {
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		a.openAtLogin = mygo.App.OpenAtLogin()
		a.fail(locales.OpenVscroxyAtLogin(), err)
		return
	}
	a.openAtLogin = mygo.App.OpenAtLogin()
	if on {
		a.done(locales.OpenVscroxyAtLoginOn())
	} else {
		a.done(locales.OpenVscroxyAtLoginOff())
	}
}

// dataFolderRow shows the root every private file resolves against. The flag
// and the environment are read at launch, so the path is read-only here.
func (a *app) dataFolderRow(t *ui.Theme) ui.Element {
	return settingsCardRow(locales.DataFolder(), func() ui.Element {
		if a.dataDir == "" {
			return uikit.Body(locales.Unknown()).TextColor(t.Warning)
		}
		return uikit.Mono(shortenHome(a.dataDir)).Selectable()
	}, locales.DataFolderHint())
}

func (a *app) appearanceSettings(t *ui.Theme) {
	uikit.SettingsCardPage(locales.Appearance(), locales.HowVscroxyLooks(), func() {
		uikit.SettingsCard(locales.Theme(), func() {
			a.settingRow("appearance.theme", locales.Appearance(), func() ui.Element {
				return ui.Row().Children(func() { // as wide as its segments
					modes := []string{"", "light", "dark"}
					if !a.appearanceChoiceSet {
						a.appearanceChoice, a.appearanceChoiceSet = max(slices.Index(modes, a.appearance), 0), true
					}
					uikit.Segmented(&a.appearanceChoice, locales.System(), locales.Light(), locales.Dark()).Label(locales.Appearance())
					if a.appearanceChoice >= 0 && a.appearanceChoice < len(modes) && modes[a.appearanceChoice] != a.appearance {
						a.appearance = modes[a.appearanceChoice]
						a.syncNativeAppearance()
						a.persistSettings()
					}
				})
			}, locales.SystemFollowsThisComputerS())
		})
	})
}

func (a *app) proxySettings(t *ui.Theme) {
	uikit.SettingsCardPage(locales.Proxy(), locales.WhereVscroxyListensAndWhere(), func() {
		uikit.SettingsCard(locales.Listener(), func() {
			settingsCardRow(locales.Address(), func() ui.Element {
				if a.srv != nil && a.srv.Running() {
					return uikit.Mono(a.srv.Addr()).Selectable()
				}
				return uikit.Body(locales.CaptureIsNotRunning()).TextColor(t.Warning)
			}, "")
			a.settingBlock("proxy.port", locales.Port(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
						uikit.Input(&a.proxyPortInput).Label(locales.ProxyPort()).Placeholder(locales.Automatic()).Width(100).
							Invalid(a.proxyPortProblem != "")
						if uikit.SecondaryButton(locales.SaveForNextLaunch()).Clicked() {
							a.saveProxyPort()
						}
						restartPending(a.proxyPort != a.launchPort)
					})
					if a.proxyPortProblem != "" {
						uikit.ErrorText(a.proxyPortProblem)
					}
				})
			}, locales.BlankIsAutomaticPrefers7890())
		})
		a.systemProxySettings(t)
		a.upstreamSettingsGroup(t)
		a.socksSettings(t)
		a.reverseProxySettings(t)
	})
}

func (a *app) captureSettings(t *ui.Theme) {
	// list is a field of a host or app list: its editor and how many it has.
	list := func(label, text string, count func(int) string, about string, open *bool) ui.Element {
		return settingsCardRow(label, func() ui.Element {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			return ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				if uikit.SecondaryButton(label + "…").Clicked() {
					*open = true
				}
				n := len(splitHosts(text))
				summary := locales.None()
				if n > 0 {
					summary = count(n)
				}
				uikit.Hint(summary)
			})
		}, about)
	}
	uikit.SettingsCardPage(locales.Capture(), locales.WhatCaptureChangesOnThe(), func() {
		uikit.SettingsCard(locales.Startup(), func() {
			a.settingRow("capture.restoreLastSession", locales.RestoreLastSession(), func() ui.Element {
				on := a.restoreLastSession
				toggle := uikit.SettingsSwitch(&on, locales.RestoreLastSession())
				if toggle.Changed() {
					a.setRestoreLastSession(on)
				}
				return toggle
			}, locales.RestoreLastSessionHint())
		})
		uikit.SettingsCard(locales.Responses(), func() {
			a.settingRow("capture.noCaching", locales.DisableCaching(), func() ui.Element {
				running := a.srv != nil && a.srv.Running()
				on := running && a.srv.NoCaching()
				toggle := uikit.SettingsSwitch(&on, locales.DisableCaching()).Disabled(!running)
				if toggle.Changed() && running {
					a.srv.SetNoCaching(on)
				}
				return toggle
			}, func() string {
				description := locales.StripCachingHeadersBothWays()
				if a.srv == nil || !a.srv.Running() {
					description += " " + locales.StartCaptureToChangeThis()
				}
				return description
			}())
		})
		uikit.SettingsCard(locales.AllowList(), func() {
			empty := len(splitHosts(a.allowText))+len(splitHosts(a.allowAppsText)) == 0
			problem := ""
			if a.allowOn && empty {
				problem = locales.NothingShownUntilAdd()
			}
			settingsCardRow(locales.AllowList(), func() ui.Element {
				toggle := uikit.SettingsSwitch(&a.allowOn, locales.OnlyShowAllowedTraffic())
				if toggle.Changed() {
					a.applyAllow()
				}
				return toggle
			}, locales.ShowOnlyTheHostsAnd())
			if problem != "" {
				settingsCardBlock("", func() ui.Element {
					return uikit.ErrorText(problem)
				}, "")
			}
			list(locales.AllowedHosts(), a.allowText, locales.HostsCount, "Each host with its subdomains.", &a.allowOpen)
			list(locales.AllowedApps(), a.allowAppsText, locales.AppsCount, "As the sidebar's Apps names them.", &a.allowAppsOpen)
		})
		uikit.SettingsCard(locales.Ignored(), func() {
			list(locales.IgnoredHosts2(), a.ignoreText, locales.HostsCount, "Still proxied, but not shown in the table, even when allowed.", &a.ignoreOpen)
			list(locales.IgnoredApps2(), a.ignoreAppsText, locales.AppsCount, "The same by app.", &a.ignoreAppsOpen)
		})
		uikit.SettingsCard(locales.Memory(), func() {
			// limit is a field choosing one of options, labelled by label.
			limit := func(id, name string, value *int, fallback int, options []int, label func(int) string, hint string) ui.Element {
				return a.settingRow(id, name, func() ui.Element {
					labels := make([]string, len(options))
					for i, n := range options {
						labels[i] = label(n)
					}
					choice := label(cmp.Or(*value, fallback))
					sel := uikit.Select(&choice, labels).Label(name).Width(uikit.WidthField)
					if i := slices.Index(labels, choice); i >= 0 && options[i] != cmp.Or(*value, fallback) {
						*value = options[i]
						a.trimFlows()
						a.recount()
						a.applyFilter()
					}
					return sel
				}, hint)
			}
			limit("capture.flowLimit", locales.SettingKeepUpTo(), &a.flowLimit, defaultFlowLimit, flowLimits, func(n int) string {
				return groupThousands(n) + " requests"
			}, "")
			limit("capture.memoryLimit", locales.SettingMemoryLimit(), &a.memoryLimit, defaultMemoryLimit, memoryLimits, func(mb int) string {
				if mb >= 1024 {
					return fmt.Sprintf("%d GB", mb/1024)
				}
				return fmt.Sprintf("%d MB", mb)
			}, "")
			limit("capture.diskLimit", locales.SettingDiskLimit(), &a.diskLimit, defaultDiskLimit, diskLimits, func(gb int) string {
				return fmt.Sprintf("%d GB", gb)
			}, locales.BodiesPast64KbAre())
			limit("capture.historyLimit", locales.HistoryEntries(), &a.historyLimit, defaultExperimentRecords, []int{25, 50, 100, 250, 500, 1000}, func(n int) string {
				return groupThousands(n) + " " + locales.HistoryRecordsUnit()
			}, locales.HistoryEntriesHelp())
			limit("capture.historySizeMB", locales.HistorySize(), &a.historySizeMB, defaultExperimentSizeMB, []int{8, 16, 32, 64, 128, 256}, func(mb int) string {
				if mb >= 1024 {
					return fmt.Sprintf("%d GB", mb/1024)
				}
				return fmt.Sprintf("%d MB", mb)
			}, locales.HistorySizeHelp())
			a.applyHistoryLimits()
			settingsCardRow(locales.InUse(), func() ui.Element {
				memory, disk := a.retainedTotal()
				return uikit.Body(locales.InUseSummary(humanBytes(int(memory)), humanBytes(int(disk)), len(a.flows))).FontFeatures("tnum")
			}, "")
		})
	})
}

// groupThousands writes n with comma thousands separators.
func groupThousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// applyAllow hands the allow list to the proxy, for new flows.
func (a *app) applyAllow() {
	if a.srv != nil {
		a.srv.SetAllow(capture.AllowList{On: a.allowOn, Hosts: splitHosts(a.allowText), Apps: splitHosts(a.allowAppsText)})
	}
}

func (a *app) deviceSettings(t *ui.Theme) {
	uikit.SettingsCardPage(locales.Devices(), locales.SendTrafficFromOtherDevices(), func() {
		uikit.SettingsCard(locales.Access(), func() {
			settingsCardRow(locales.OtherDevices(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.ConnectADevice()).Clicked() {
						a.openDevices()
					}
				})
			}, locales.PhonesAndComputersOnYour())
			settingsCardRow(locales.ThisComputer(), func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.SetUpALocalClient()).Clicked() {
						a.openClientSetup()
					}
				})
			}, locales.PointOneProgramAtThe())
		})
	})
}
