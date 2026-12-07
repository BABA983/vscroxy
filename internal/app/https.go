package app

import (
	"cmp"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type certificateResult struct {
	cert       *x509.Certificate
	err        error
	installErr error
}

// Only the UI accesses this state. Workers return results through pending.
type certificateSetup struct {
	certificateResult
	checked    bool
	checking   bool
	installing bool
	pending    chan certificateResult
}

func (a *app) checkCertificate(install bool) {
	s := &a.certificate
	if s.checking {
		return
	}
	if s.pending == nil {
		s.pending = make(chan certificateResult, 1)
	}
	s.checking, s.installing = true, install
	previousError := s.installErr
	if install {
		s.installErr = nil
	}
	path, pending := a.caPath, s.pending
	go guarded(func() {
		var result certificateResult
		if install {
			result.installErr = system.InstallCA(path)
		} else {
			result.installErr = previousError
		}
		result.cert, result.err = system.CheckCA(path)
		if result.err == nil {
			result.installErr = nil
		}
		pending <- result
		a.invalidate()
	})
}

func (a *app) drainCertificate() {
	s := &a.certificate
	select {
	case result := <-s.pending:
		if s.installing {
			switch {
			case errors.Is(result.installErr, system.ErrInstallCancelled):
				a.warn(locales.CertificateInstallationCancelledSystemTrust())
			case result.installErr != nil:
				a.fail(locales.InstallCertificate(), result.installErr)
			case result.err != nil:
				a.warn(locales.InstallationFinishedSystemTrustNot())
			default:
				a.done(locales.CaTrustedByThisSystem())
			}
		}
		s.certificateResult = result
		s.checked, s.checking, s.installing = true, false, false
	default:
	}
}

func (a *app) certificateStatus(t *ui.Theme) (string, style.Color) {
	s := &a.certificate
	if !s.checked && !s.checking {
		a.checkCertificate(false)
	}
	switch {
	case s.installing:
		return locales.InstallingCertificate(), t.TextMuted
	case s.checking:
		return locales.CheckingSystemTrust(), t.TextMuted
	case s.cert == nil:
		return locales.LocalCaUnavailable(), t.Warning
	case s.err != nil:
		return locales.TrustNotVerifiedOnThis(), t.Warning
	default:
		return locales.TrustedByThisSystem(), t.Success
	}
}

// decryptedHTTPS reports whether the capture holds an HTTPS exchange the
// proxy decrypted into a request and response, rather than a tunnel or a
// connection that failed before its content could be read. The flag is
// maintained by the capture paths, so this is O(1) on every frame.
func (a *app) decryptedHTTPS() bool { return a.hasDecryptedHTTPS }

// noteDecryptedHTTPS records a flow that arrives in the capture.
func (a *app) noteDecryptedHTTPS(f flow) {
	if f.decryptedHTTPS() {
		a.hasDecryptedHTTPS = true
	}
}

// recomputeDecryptedHTTPS rebuilds the flag after the capture list is
// replaced, filtered by deletes, or restored by undo. It is never called
// from a frame.
func (a *app) recomputeDecryptedHTTPS() {
	a.hasDecryptedHTTPS = slices.ContainsFunc(a.flows, func(f flow) bool { return f.decryptedHTTPS() })
}

// certificateBanner says, under the filter bar, why HTTPS traffic may still
// read as encrypted tunnels: this system does not trust the CA the app
// decrypts with. Clients that trust the CA themselves are decrypted, so a
// capture with a decrypted HTTPS exchange has nothing to say here. It is the
// one place on the capture screen that says so, and it can be put away; the
// connection's own pane keeps its facts, not this app's.
func (a *app) certificateBanner(t *ui.Theme) {
	s := &a.certificate
	if a.certBannerOff || a.guide || a.decryptedHTTPS() {
		return
	}
	// Nothing to say until the launch's trust check has answered, and
	// nothing to say while it trusts the CA.
	if !s.checked || s.cert != nil && s.err == nil {
		return
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(t.Warning.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Background(t.Warning.Alpha(0.12))).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(warningIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.Warning))
		uikit.Caption(locales.HttpsStaysEncryptedWithoutTrust()).
			TextColor(t.Warning).Grow(1).SingleLine()
		if uikit.CompactButton(locales.InstallCertificate()).Clicked() {
			a.openSettings(2)
			a.checkCertificate(false)
		}
		if uikit.IconButton(locales.DismissCertificateBanner(), locales.DismissCertificateBanner(), closeIcon).Clicked() {
			a.certBannerOff = true
		}
	})
}

func (a *app) httpsSettings(t *ui.Theme) {
	status, color := a.certificateStatus(t)
	s := &a.certificate
	uikit.SettingsCardPage(locales.HttpsDecryption(), locales.TrustingTheCaMakesDecryption(), func() {
		uikit.SettingsCard(locales.Certificate(), func() {
			settingsCardBlock(locales.Trust(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.BodyStrong(status).TextColor(color)
					if s.cert != nil {
						uikit.Body(cmp.Or(s.cert.Subject.CommonName, s.cert.Subject.String()))
						uikit.Meta(locales.CertValid(s.cert.NotBefore.Local().Format("2006-01-02"), s.cert.NotAfter.Local().Format("2006-01-02")))
						fingerprint := fmt.Sprintf("%X", sha256.Sum256(s.cert.Raw))
						uikit.Tip(uikit.Meta(locales.Sha256Fingerprint(fingerprint)).Font(uikit.FontMono).SingleLine(), fingerprint).Selectable()
					}
					if s.installing {
						uikit.Meta(locales.IfTheSystemAsksFor())
					}
					if s.checked && !s.checking && s.err != nil {
						problem := s.err.Error()
						if errors.Is(s.err, os.ErrNotExist) {
							problem = locales.CaFileNotFoundStart()
						}
						uikit.Tip(uikit.Caption(problem).TextColor(t.Warning).SingleLine(), s.err.Error())
					}
					if s.installErr != nil {
						if errors.Is(s.installErr, system.ErrInstallCancelled) {
							uikit.Meta(locales.InstallationCancelledYouCanTry())
						} else {
							uikit.Tip(uikit.ErrorText(locales.InstallationFailed(s.installErr.Error())).MaxLines(2), s.installErr.Error())
							switch runtime.GOOS {
							case "darwin":
								uikit.Meta(locales.ManualFallbackUseShowCertificate())
							case "windows":
								uikit.Meta(locales.ManualFallbackUseShowCertificate2())
							default:
								uikit.Meta(locales.ManualFallbackUseShowCertificate3())
							}
						}
					}
				})
			}, "")
			// The buttons are their own row, so a disabled one does not
			// gray the Trust label.
			settingsCardBlock("", func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
					if uikit.Tip(uikit.PrimaryButton(locales.InstallTrust()), locales.TrustTheLocalCaOn()).Disabled(s.checking || s.cert == nil || s.checked && s.err == nil).Clicked() {
						a.checkCertificate(true)
					}
					if uikit.SecondaryButtonBusy(locales.CheckAgain(), s.checking).Clicked() {
						a.checkCertificate(false)
					}
					if uikit.Tip(uikit.SecondaryButton(locales.ShowCertificate()), a.caPath).Disabled(a.caPath == "").Clicked() {
						a.revealCA()
					}
				})
			}, certificateScope())
		})
		uikit.SettingsCard(locales.Decryption(), func() {
			a.settingRow("https.allDomains", locales.EveryDomain(), func() ui.Element {
				all := a.sslAll
				toggle := uikit.SettingsSwitch(&all, locales.DecryptEveryDomain())
				if toggle.Changed() {
					cfg := a.inspectionConfig()
					cfg.All = all
					a.saveSSL(cfg)
				}
				return toggle
			}, locales.DecryptEveryNewHttpsConnection())
			domains := splitHosts(a.sslHosts)
			summary := locales.None()
			hint := locales.EnableADomainOrA2()
			switch {
			case len(a.sslApps) > 0:
				summary = locales.DomainAndLocalRules(len(domains), len(a.sslApps))
				hint = locales.ListedDomainsOrExactLocal()
			case len(domains) > 0:
				summary = strings.Join(domains, ", ")
				hint = locales.TheseDomainsAndTheirSubdomains()
			}
			a.settingBlock("https.domains", locales.DomainsAndApps(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.ManageDomains()).Clicked() {
						a.sslOpen = true
					}
					uikit.Tip(uikit.Hint(summary).SingleLine().Shrink(1).MinWidth(0), summary)
				})
			}, hint)
			excluded := splitHosts(a.sslExclude)
			excludedSummary := locales.None()
			if len(excluded) > 0 {
				excludedSummary = strings.Join(excluded, ", ")
			}
			// A card block like its neighbours: the label-column SettingsRow
			// ignored the card's inset, so its label sat on the card's edge.
			a.settingBlock("https.neverDecrypt", locales.NeverDecrypt(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.ManageExclusions()).Clicked() {
						a.sslOpen = true
					}
					uikit.Tip(uikit.Hint(excludedSummary).SingleLine().Shrink(1).MinWidth(0), excludedSummary)
				})
			}, locales.NeverDecryptHint(), locales.NeverDecryptHint())
			allowed := splitHosts(a.sslUntrusted)
			allowedSummary := locales.None()
			if len(allowed) > 0 {
				allowedSummary = strings.Join(allowed, ", ")
			}
			a.settingBlock("https.allowUntrusted", locales.AllowUntrustedUpstream(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.ManageExceptions()).Clicked() {
						a.sslOpen = true
					}
					uikit.Tip(uikit.Hint(allowedSummary).SingleLine().Shrink(1).MinWidth(0), allowedSummary)
				})
			}, locales.AllowUntrustedUpstreamHint())
		})
		uikit.SettingsCard(locales.Wireshark(), func() {
			a.settingBlock("https.keyLog", locales.TlsKeyLog(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.TlsKeyLog2()).Clicked() {
						a.openKeyLog()
					}
					uikit.Tip(uikit.Mono(cmp.Or(a.keyLogPath, "Off")).TextColor(t.TextMuted).SingleLine().MaxWidth(260), a.keyLogPath)
				})
			}, locales.WriteTlsSecretsToA())
		})
	})
}

// certificateScope says where trusting the CA here reaches, and where not.
func certificateScope() string {
	scope := locales.TrustThisCaOnThe()
	if runtime.GOOS == "windows" {
		scope += locales.OnWindowsTrustsCurrentUser()
	}
	return scope
}

func (a *app) inspectionConfig() capture.SSLConfig {
	return capture.SSLConfig{
		All:            a.sslAll,
		Hosts:          splitHosts(a.sslHosts),
		Exclude:        splitHosts(a.sslExclude),
		AllowUntrusted: splitHosts(a.sslUntrusted),
		Apps:           slices.Clone(a.sslApps),
	}
}

func (a *app) appInspectionEnabled(path string) bool {
	return path != "" && slices.ContainsFunc(a.sslApps, func(app capture.SSLApp) bool { return app.Path == path })
}

// A sidebar name may represent more than one executable. Never silently give
// all of them a permission intended for one, or infer a parent/Helper group.
func (a *app) capturedApps(name string) []capture.SSLApp {
	return a.clientApps[name]
}

func (a *app) setAppInspection(app capture.SSLApp, enabled bool) {
	if !filepath.IsAbs(app.Path) {
		a.warn(locales.HttpsAppRuleUnavailableA())
		return
	}
	app.Name = cmp.Or(app.Name, filepath.Base(app.Path))
	cfg := a.inspectionConfig()
	cfg.Apps = slices.DeleteFunc(cfg.Apps, func(rule capture.SSLApp) bool { return rule.Path == app.Path })
	if enabled {
		cfg.Apps = append(cfg.Apps, app)
	}
	if a.saveSSL(cfg) {
		message := locales.AppRuleDisabled(app.Name)
		if enabled {
			message = locales.AppRuleEnabled(app.Name)
		}
		a.inform(message)
	}
}

func (a *app) appInspectionActions(app capture.SSLApp) []action {
	label := locales.EnableHTTPSFor(cmp.Or(app.Name, locales.ThisApp()))
	enabled := a.appInspectionEnabled(app.Path)
	if enabled {
		label = locales.DisableHTTPSFor(app.Name)
	}
	return []action{do("https.app", label, func() { a.setAppInspection(app, !enabled) }).
		when(filepath.IsAbs(app.Path), locales.TheAppSExecutableIs()).checked(checkbox(enabled))}
}

// httpsDecryptionMenu is a flow's HTTPS decryption submenu: its host's rule,
// the app that sent it, and the way to the rules.
func httpsDecryptionMenu(a *app, f flow) []action {
	items := []action{a.decryptHostAction(f.host)}
	items = append(items, a.appInspectionActions(capture.SSLApp{Name: f.process, Path: f.processPath})...)
	items = append(items, do("https.rules", locales.ViewHttpsRules(), func() { a.sslOpen = true }).in("rules"))
	return []action{submenu(locales.HttpsDecryption(), items...).in("host")}
}

// connectPanel describes this historical tunnel separately from today's rules:
// what happened, what is configured, and what to do next, in that order.
func (a *app) connectPanel(f flow) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	domainEnabled := a.inspectionConfig().Decrypts(f.host)
	e := f.conn.explanation()
	failed := f.conn.error != ""
	inspection := func() {
		padding, gap := float32(16), float32(10)
		if height <= 760 {
			padding, gap = 10, 6
		}
		// One scroll: at a short window the whole explanation moves, rather
		// than a sliver of configuration scrolling inside it. A detail panel
		// reads in a column of a comfortable measure, not the full width of a
		// wide window.
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.MaxWidth(880), style.Padding(padding, t.Space(uikit.SpaceXL)), style.Gap(gap)).Children(func() {
				// One line says what this row is, and the button beside it
				// is the way out: everything else about why the tunnel is
				// closed lives in the Connection tab.
				title := locales.EncryptedNotDecrypted()
				if failed {
					title = e.title
				}
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					ui.Icon(lockIcon).Size(uikit.IconLarge, uikit.IconLarge).Style(style.TextColor(style.Palette.Text))
					uikit.Heading(title).Label(locales.EncryptedNotIndividual()).Grow(1).SingleLine()
				})
				if failed {
					uikit.Hint(e.summary)
				}
				if failed {
					// What happened: the stage and the raw error, copyable.
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS)), style.BorderColor(style.Palette.Danger), style.BorderWidth(0, 0, 0, 2)).Children(func() {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Label(locales.RecordedFailure(cmp.Or(f.conn.errorStage, locales.UnknownStage()))).Grow(1)
							if uikit.ToolbarButton(locales.CopyError(), locales.CopyTheRecordedError(), false).Gap(t.Space(uikit.SpaceXS)).Children(func() {
								ui.Icon(copyIcon).Size(uikit.IconInline, uikit.IconInline)
								uikit.Caption(locales.Copy())
							}).Clicked() {
								// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
								c.Services().WriteClipboard(f.conn.error)
								a.done(locales.CopiedTheRecordedError())
							}
						})
						uikit.Tip(uikit.DataMeta(f.conn.error).TextColor(style.Palette.Danger).Selectable().SingleLine(), f.conn.error)
					})
				}
				// What to do next. A failure is read before anything is
				// reconfigured, so the record leads and enabling inspection
				// is an independent configuration step; a healthy tunnel
				// leads with the rule that would decrypt it.
				if !failed {
					if domainEnabled {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
							ui.Icon(checkIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(style.Palette.Success))
							uikit.Caption(locales.DecryptingNewConnectionsTo(f.host)).TextColor(style.Palette.Success)
						})
					} else {
						uikit.Caption(locales.NewConnectionsToHostDecrypted(f.host)).TextColor(style.Palette.TextMuted)
					}
				}
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
					record := func() {
						if uikit.LinkButton(locales.ViewConnectionRecord(), lucide.ChevronRight()).Clicked() {
							a.inspect.pane = inspectorConnection
						}
					}
					switch {
					case failed:
						// Read the evidence first; enabling inspection is a
						// configuration step, not the fix for this failure.
						record()
					default:
						x := a.decryptHostAction(f.host)
						var button ui.Element
						if domainEnabled {
							button = uikit.SecondaryButton(x.label)
						} else {
							button = uikit.PrimaryButton(x.label)
						}
						// The rule names a domain, but this tunnel is this
						// host and port: name it in full, and follow the
						// action's state, for assistive technology.
						label := locales.DecryptHost(f.host)
						if domainEnabled {
							label = locales.StopDecryptingHost(f.host)
						}
						button.Label(label)
						if uikit.Tip(button, locales.ConfigurationForNewConnectionsA()).Clicked() {
							x.run()
						}
						// An open tunnel keeps the rules it was made with;
						// only a new connection is decrypted.
						if domainEnabled && a.srv != nil && a.srv.Running() {
							if uikit.Tip(uikit.SecondaryButton(locales.DropOpenConnections()), locales.CloseTheClientsOpenConnections()).Clicked() {
								a.dropConnections()
							}
						}
						record()
					}
					// The certificate is the capture screen's banner to
					// offer: a tunnel pane that offered it too would say
					// the same thing in a second place.
				})
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.workbench.sideBySide && width >= 1100 && (len(f.reqHeader) > 0 || f.reqHeaders != "") {
		ui.Row().Style(style.Grow(1)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Percent(44)), style.Height(style.Fill), style.Padding(t.Space(uikit.SpaceXL), t.Space(uikit.SpaceXL))).Children(func() {
				a.headerBlock(t, locales.Request(), strings.TrimSpace("CONNECT "+f.host+" "+f.conn.proto), "", f.reqHeader, f.reqHeaders, nil)
			})
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
			ui.Column().Style(style.Grow(1), style.Height(style.Fill)).Children(inspection)
		})
	} else {
		ui.Column().Style(style.Grow(1), style.Width(style.Fill)).Children(inspection)
	}
}
