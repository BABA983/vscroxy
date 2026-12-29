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
	"runtime"
	"slices"
	"strconv"
	"strings"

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
	return uikit.SettingsCardRow(label, hint, func() { control() }, uikit.SettingsCardRowOptions{Tip: strings.Join(tip, "")})
}

// following is a controlled input's signal over a value: it shows what read
// gives as the model ticks, and apply runs when the user changes it. apply is
// the one place that writes what read reads, so a setter that persists or
// applies the choice runs once.
func following[T comparable](read func() T, apply func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(read))
	ui.Watch(derive(read).Get, func(v, _ T) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	ui.Watch(sig.Get, func(v, _ T) {
		if read() != v {
			apply(v)
			changed()
		}
	})
	return sig
}

// settingsCardBlock is settingsCardRow for content that needs the card's full
// width: a multiline field, a list of editors or certificate details.
func settingsCardBlock(label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	return uikit.SettingsCardBlock(label, hint, func() { control() }, uikit.SettingsCardRowOptions{Tip: strings.Join(tip, "")})
}

// settingRow is a page row with a stable id. A changed row gets the marker
// and reset menu; the id, not the localized label, chooses both.
func (a *app) settingRow(id, label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	spec, ok := settingByID(id)
	if !ok {
		return settingsCardRow(label, control, hint, tip...)
	}
	return uikit.SettingsCardRow(label, hint, func() { control() }, a.settingOptions(spec, tip))
}

// settingBlock is settingRow for an editor that takes the card's full width.
func (a *app) settingBlock(id, label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	spec, ok := settingByID(id)
	if !ok {
		return settingsCardBlock(label, control, hint, tip...)
	}
	return uikit.SettingsCardBlock(label, hint, func() { control() }, a.settingOptions(spec, tip))
}

func (a *app) settingOptions(spec settingSpec, tip []string) uikit.SettingsCardRowOptions {
	return uikit.SettingsCardRowOptions{
		Tip:       strings.Join(tip, ""),
		Modified:  derive(func() bool { return spec.modified(a) }).Get,
		ResetMenu: a.settingMenu(spec),
	}
}

func (a *app) settingMenu(spec settingSpec) func(*ui.Menu) {
	return func(m *ui.Menu) {
		m.Item(locales.SettingsResetToDefault()).OnClick(act(func() { a.resetSetting(spec.id) }))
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
	restartPendingWhen(func() bool { return pending })
}

// restartPendingWhen is restartPending over a value that changes as the page
// shows, so the mark appears the moment the setting is saved.
func restartPendingWhen(pending func() bool) {
	ui.Show(derive(pending).Get, func() {
		uikit.Tip(uikit.StatusPill(locales.RestartToApply(), uikit.P.Warning), locales.SavedTheAppUsesIt())
	})
}

func trayAnimationTitle() string {
	if runtime.GOOS == "darwin" {
		return locales.AnimateMenuBarCat()
	}
	return locales.AnimateTrayCat()
}

func (a *app) setInsightHints(on bool) {
	a.hideInsightHints = !on
	a.persistSettings()
}

func (a *app) generalSettings() {
	uikit.SettingsCardPage(locales.General(), locales.RulesConfigurationFilesAndHelp(), func() {
		uikit.SettingsCard(locales.Language(), func() {
			a.languageSettings()
		})
		uikit.SettingsCard(locales.Notifications(), func() {
			a.settingRow("general.attentionSignals", locales.AttentionSignals(), func() ui.Element {
				modes := []string{attentionAuto, attentionOn, attentionOff}
				selected := following(func() int { return max(slices.Index(modes, a.attentionMode()), 0) }, func(i int) {
					if i >= 0 && i < len(modes) {
						a.setAttentionMode(modes[i])
					}
				})
				return ui.Row().Children(func() { // as wide as its segments
					uikit.Segmented(selected, locales.Auto(), locales.AttentionSignalsOn(), locales.Off()).Label(locales.AttentionSignals())
				})
			}, locales.AttentionSignalsHint())
		})
		tray := locales.SystemTray()
		if runtime.GOOS == "darwin" {
			tray = locales.MenuBar()
		}
		uikit.SettingsCard(tray, func() {
			a.settingRow("general.animateTray", trayAnimationTitle(), func() ui.Element {
				on := following(func() bool { return a.trayAnimation }, a.setTrayAnimation)
				return uikit.SettingsSwitch(on, trayAnimationTitle())
			}, locales.AnimateMenuBarCatHint())
		})
		uikit.SettingsCard(locales.WorkspaceTrust(), func() {
			trusted, untrusted := a.trustLists()
			settingsCardRow(locales.WorkspaceTrust(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.ManageWorkspaceTrust(), trustIcon).OnClick(act(a.openWorkspaceTrust))
				})
			}, locales.WorkspaceTrustHint()+" "+locales.ProjectDecisionCount(len(trusted), len(untrusted)))
		})
		uikit.SettingsCard(locales.Logging(), func() {
			a.settingRow("general.logLevel", locales.LogLevel(), func() ui.Element {
				selected := following(applog.EffectiveLevel, a.setLogLevel)
				return uikit.SelectLabels(selected, applog.LevelNames(), logLevelLabel).
					Label(locales.LogLevel()).Style(style.Width(uikit.WidthField)).Disabled(applog.FlagLevelOverridden())
			}, logLevelHint())
		})
		uikit.SettingsCard(locales.Collections(), func() {
			a.settingBlock("general.projectFolder", locales.ProjectFolder(), func() ui.Element {
				return ui.Column().Style(style.Gap(uikit.SpaceXS)).Children(func() {
					ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
						field := uikit.Input(bindField(&a.projectInput)).Placeholder(locales.Automatic())
						// Leaving the field or pressing Enter applies what it holds,
						// as Save used to; a value that is already applied is left
						// alone instead of reloading the library for nothing.
						uikit.Committed(field, func() {
							if a.projectInput != a.projectDir {
								a.setProjectDir(a.projectInput)
							}
						})
						field.Label(locales.ProjectFolder()).Style(style.MinWidth(260), style.Grow(1))
						if a.projectDir != "" {
							uikit.SecondaryButton(locales.UseDefaultFolder(), resetIcon).OnClick(act(func() { a.setProjectDir("") }))
						}
					})
				})
			}, locales.ProjectFolderHint())
		})
		uikit.SettingsCard(locales.ProtocolInsights(), func() {
			a.settingRow("general.insightHints", locales.InsightHints(), func() ui.Element {
				return uikit.SettingsSwitch(following(func() bool { return !a.hideInsightHints }, a.setInsightHints), locales.InsightHints())
			}, locales.InsightHintsHelp())
		})
		uikit.SettingsCard(locales.RulesAndConfiguration(), func() {
			settingsCardRow(locales.DebuggingRules(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.ManageRules(), rulesIcon).OnClick(act(a.openRules))
				})
			}, locales.MapRewriteBlockOrDelay())
			settingsCardRow(locales.Configuration(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.ReloadConfiguration(), refreshIcon).OnClick(act(a.reloadConfig))
				})
			}, locales.ReadRulesScriptsHostProfiles())
			settingsCardRow(locales.BackUpAndShare(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
					uikit.SecondaryButton(locales.Export(), exportIcon).OnClick(act(a.chooseConfigExport))
					uikit.SecondaryButton(locales.ImportText(), importIcon).OnClick(act(a.chooseConfigImport))
				})
			}, locales.OneFileWithTheSettings())
		})
		uikit.SettingsCard(locales.ExternalLinksSettings(), func() {
			a.settingBlock("general.trustedLinkHosts", locales.TrustedLinkHosts(), func() ui.Element {
				hosts := slices.Clone(a.trustedLinkHosts)
				slices.Sort(hosts)
				return ui.Column().Style(style.Gap(uikit.SpaceXS)).Children(func() {
					if len(hosts) == 0 {
						uikit.Hint(locales.NoTrustedLinkHosts())
					}
					for _, host := range hosts {
						uikit.Mono(host).Selectable()
					}
					uikit.SecondaryButton(locales.ClearTrustedLinkHosts(), clearIcon).Disabled(len(hosts) == 0).OnClick(act(func() {
						a.trustedLinkHosts = nil
						a.persistSettings()
						a.done(locales.TrustedLinkHostsCleared())
					}))
				})
			}, locales.TrustedLinkHostsHint())
		})
		uikit.SettingsCard(locales.Startup(), func() {
			settingsCardRow(locales.OpenVscroxyAtLogin(), func() ui.Element {
				on := following(func() bool { return a.openAtLogin }, a.setOpenAtLogin)
				return uikit.SettingsSwitch(on, locales.OpenVscroxyAtLogin())
			}, locales.OpenVscroxyAtLoginHint())
			a.cliSettingsRow()
		})
		uikit.SettingsCard(locales.Notifications(), func() {
			a.settingBlock("general.dismissedNotices", locales.DismissedNotices(), func() ui.Element {
				ids := slices.Clone(a.dismissedNotices)
				return ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(uikit.SpaceS)).Children(func() {
					if len(ids) == 0 {
						uikit.Hint(locales.NoDismissedNotices())
					} else {
						for _, id := range ids {
							uikit.Caption(id).Style(style.SingleLine(true))
						}
					}
					ui.Spacer()
					uikit.SecondaryButton(locales.ResetDismissedNotices(), resetIcon).Disabled(len(ids) == 0).
						OnClick(act(func() { a.resetSetting("general.dismissedNotices") }))
				})
			}, locales.DismissedNoticesHint())
		})
		uikit.SettingsCard(locales.Help(), func() {
			a.settingRow("general.setupGuide", locales.SetupGuide(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.ShowSetupGuide(), guideIcon).Disabled(a.guide).OnClick(act(a.openGuide))
				})
			}, locales.CapturingTrustingTheCertificateAnd())
		})
		uikit.SettingsCard(locales.Updates(), func() {
			a.settingRow("general.checkForUpdates", locales.CheckForUpdates(), func() ui.Element {
				on := following(func() bool { return a.updateCheck }, func(on bool) {
					a.updateCheck = on
					a.persistSettings()
				})
				return uikit.SettingsSwitch(on, locales.CheckForUpdates())
			}, locales.CheckForUpdatesHint())
			settingsCardRow(locales.CheckForUpdatesNow(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.CheckForUpdatesNow(), refreshIcon).OnClick(act(a.manualUpdateCheck))
				})
			}, locales.CheckForUpdatesNowHint())
		})
		uikit.SettingsCard(locales.AboutVscroxy(), func() {
			settingsCardRow(locales.Version(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					uikit.Meta(version.String())
					uikit.SecondaryButton(locales.AboutVscroxy(), infoIcon).OnClick(act(a.openAbout))
				})
			}, locales.AboutLicenseLine())
			a.dataFolderRow()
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
func (a *app) dataFolderRow() ui.Element {
	return settingsCardRow(locales.DataFolder(), func() ui.Element {
		if a.dataDir == "" {
			return uikit.Body(locales.Unknown()).Style(style.TextColor(style.Palette.Warning))
		}
		return uikit.Mono(shortenHome(a.dataDir)).Selectable()
	}, locales.DataFolderHint())
}

func (a *app) appearanceSettings() {
	uikit.SettingsCardPage(locales.Appearance(), locales.HowVscroxyLooks(), func() {
		uikit.SettingsCard(locales.Theme(), func() {
			a.settingRow("appearance.theme", locales.Appearance(), func() ui.Element {
				modes := []string{"", "light", "dark"}
				choice := following(func() int { return max(slices.Index(modes, a.appearance), 0) }, func(i int) {
					if i < 0 || i >= len(modes) {
						return
					}
					a.appearance = modes[i]
					a.syncNativeAppearance()
					a.persistSettings()
				})
				return ui.Row().Children(func() { // as wide as its segments
					uikit.Segmented(choice, locales.System(), locales.Light(), locales.Dark()).Label(locales.Appearance())
				})
			}, locales.SystemFollowsThisComputerS())
		})
	})
}

func (a *app) proxySettings() {
	uikit.SettingsCardPage(locales.Proxy(), locales.WhereVscroxyListensAndWhere(), func() {
		uikit.SettingsCard(locales.Listener(), func() {
			settingsCardRow(locales.Address(), func() ui.Element {
				// The card outlives the proxy: the address it listens on, or
				// the reason it has none, follows the listener each tick.
				running := derive(func() bool { return a.srv != nil && a.srv.Running() }).Get
				return ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
					ui.Show(running, func() {
						uikit.Mono(derive(func() string {
							if a.srv != nil && a.srv.Running() {
								return a.srv.Addr()
							}
							return ""
						}).Get).Selectable()
					}, func() {
						uikit.Body(locales.CaptureIsNotRunning()).Style(style.TextColor(style.Palette.Warning))
					})
				})
			}, "")
			a.settingBlock("proxy.port", locales.Port(), func() ui.Element {
				return ui.Column().Style(style.Gap(uikit.SpaceXS)).Children(func() {
					ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
						uikit.Input(bindField(&a.proxyPortInput)).Placeholder(locales.Automatic()).Label(locales.ProxyPort()).
							Style(style.Width(100)).Invalid(observeValue(func() bool { return a.proxyPortProblem != "" }).Get)
						uikit.SecondaryButton(locales.SaveForNextLaunch(), saveIcon).OnClick(act(a.saveProxyPort))
						restartPendingWhen(func() bool { return a.proxyPort != a.launchPort })
					})
					ui.Show(observeValue(func() bool { return a.proxyPortProblem != "" }).Get, func() {
						uikit.ErrorText(observeField(&a.proxyPortProblem).Get)
					})
				})
			}, locales.BlankIsAutomaticPrefers7890())
		})
		a.systemProxySettings()
		a.upstreamSettingsGroup()
		a.socksSettings()
		a.reverseProxySettings()
	})
}

func (a *app) captureSettings() {
	// list is a field of a host or app list: its editor and how many it has.
	list := func(label string, text func() string, count func(int) string, about string, open *bool) ui.Element {
		return settingsCardRow(label, func() ui.Element {
			return ui.Row().Style(style.Gap(uikit.SpaceL), style.Align(style.Center)).Children(func() {
				uikit.SecondaryButton(label+"…", editIcon).OnClick(act(func() { *open = true }))
				uikit.Hint(derive(func() string {
					if n := len(splitHosts(text())); n > 0 {
						return count(n)
					}
					return locales.None()
				}).Get)
			})
		}, about)
	}
	uikit.SettingsCardPage(locales.Capture(), locales.WhatCaptureChangesOnThe(), func() {
		uikit.SettingsCard(locales.Startup(), func() {
			a.settingRow("capture.restoreLastSession", locales.RestoreLastSession(), func() ui.Element {
				on := following(func() bool { return a.restoreLastSession }, a.setRestoreLastSession)
				return uikit.SettingsSwitch(on, locales.RestoreLastSession())
			}, locales.RestoreLastSessionHint())
		})
		uikit.SettingsCard(locales.Responses(), func() {
			a.settingRow("capture.noCaching", locales.DisableCaching(), func() ui.Element {
				running := func() bool { return a.srv != nil && a.srv.Running() }
				on := following(func() bool { return running() && a.srv.NoCaching() }, func(on bool) {
					if a.srv != nil {
						a.srv.SetNoCaching(on)
					}
				})
				return uikit.SettingsSwitch(on, locales.DisableCaching()).Disabled(derive(func() bool { return !running() }).Get)
			}, func() string {
				description := locales.StripCachingHeadersBothWays()
				if a.srv == nil || !a.srv.Running() {
					description += " " + locales.StartCaptureToChangeThis()
				}
				return description
			}())
		})
		uikit.SettingsCard(locales.AllowList(), func() {
			settingsCardRow(locales.AllowList(), func() ui.Element {
				on := following(func() bool { return a.allowOn }, func(on bool) {
					a.allowOn = on
					a.applyAllow()
				})
				return uikit.SettingsSwitch(on, locales.OnlyShowAllowedTraffic())
			}, locales.ShowOnlyTheHostsAnd())
			// The warning follows the switch and the lists, not the card's
			// first frame: an allow list turned on with nothing in it says
			// that nothing shows.
			problem := derive(func() string {
				if a.allowOn && len(splitHosts(a.allowText))+len(splitHosts(a.allowAppsText)) == 0 {
					return locales.NothingShownUntilAdd()
				}
				return ""
			})

			ui.DynamicOn(problem.Get, func(problem string) {
				if problem != "" {
					settingsCardBlock("", func() ui.Element {
						return uikit.ErrorText(problem)
					}, "")
				}
			})
			list(locales.AllowedHosts(), func() string { return a.allowText }, locales.HostsCount, locales.AllowedHostsHint(), &a.allowOpen)
			list(locales.AllowedApps(), func() string { return a.allowAppsText }, locales.AppsCount, locales.AllowedAppsHint(), &a.allowAppsOpen)
		})
		uikit.SettingsCard(locales.Ignored(), func() {
			list(locales.IgnoredHosts2(), func() string { return a.ignoreText }, locales.HostsCount, locales.IgnoredHostsHint(), &a.ignoreOpen)
			list(locales.IgnoredApps2(), func() string { return a.ignoreAppsText }, locales.AppsCount, locales.IgnoredAppsHint(), &a.ignoreAppsOpen)
		})
		uikit.SettingsCard(locales.Memory(), func() {
			// limit is a field choosing one of options, labelled by label.
			limit := func(id, name string, value *int, fallback int, options []int, label func(int) string, hint string) ui.Element {
				return a.settingRow(id, name, func() ui.Element {
					labels := make([]string, len(options))
					for i, n := range options {
						labels[i] = label(n)
					}
					choice := following(func() string { return label(cmp.Or(*value, fallback)) }, func(v string) {
						if i := slices.Index(labels, v); i >= 0 && options[i] != cmp.Or(*value, fallback) {
							*value = options[i]
							a.trimFlows()
							a.recount()
							a.applyFilter()
							a.applyHistoryLimits()
						}
					})
					return uikit.Select(choice, labels).Label(name).Style(style.Width(uikit.WidthField))
				}, hint)
			}
			limit("capture.flowLimit", locales.SettingKeepUpTo(), &a.flowLimit, defaultFlowLimit, flowLimits, func(n int) string {
				return locales.RequestSummary(n)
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
				return uikit.Body(derive(func() string {
					memory, disk := a.retainedTotal()
					return locales.InUseSummary(humanBytes(int(memory)), humanBytes(int(disk)), len(a.flows))
				}).Get).Style(style.FontFeatures("tnum"))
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

func (a *app) deviceSettings() {
	uikit.SettingsCardPage(locales.Devices(), locales.SendTrafficFromOtherDevices(), func() {
		uikit.SettingsCard(locales.Access(), func() {
			settingsCardRow(locales.OtherDevices(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.ConnectADevice(), deviceIcon).OnClick(act(a.openDevices))
				})
			}, locales.PhonesAndComputersOnYour())
			settingsCardRow(locales.ThisComputer(), func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.SetUpALocalClient(), clientIcon).OnClick(act(a.openClientSetup))
				})
			}, locales.PointOneProgramAtThe())
		})
	})
}
