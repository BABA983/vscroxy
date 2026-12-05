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

func (a *app) certificateStatus(t *ui.Theme) (string, ui.Color) {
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
func (a *app) certificateBanner(c *ui.Context, t *ui.Theme) {
	s := &a.certificate
	if a.certBannerOff || a.guide || a.decryptedHTTPS() {
		return
	}
	// Nothing to say until the launch's trust check has answered, and
	// nothing to say while it trusts the CA.
	if !s.checked || s.cert != nil && s.err == nil {
		return
	}
	ui.Row(c).Height(uikit.HeightControl).Padding(0, t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).
		Background(t.Warning.Alpha(0.12)).Children(func() {
		ui.Icon(c, warningIcon).Size(uikit.IconInline, uikit.IconInline).TextColor(t.Warning)
		uikit.Caption(c, locales.HttpsStaysEncryptedWithoutTrust()).
			TextColor(t.Warning).Grow(1).SingleLine()
		if uikit.CompactButton(c, locales.InstallCertificate()).Clicked() {
			a.openSettings(2)
			a.checkCertificate(false)
		}
		if uikit.IconButton(c, locales.DismissCertificateBanner(), locales.DismissCertificateBanner(), closeIcon).Clicked() {
			a.certBannerOff = true
		}
	})
}

func (a *app) httpsSettings(c *ui.Context, t *ui.Theme) {
	status, color := a.certificateStatus(t)
	s := &a.certificate
	uikit.SettingsCardPage(c, locales.HttpsDecryption(), locales.TrustingTheCaMakesDecryption(), func() {
		uikit.SettingsCard(c, locales.Certificate(), func() {
			settingsCardBlock(c, locales.Trust(), func() ui.Element {
				return ui.Column(c).Gap(t.Space(uikit.SpaceXS)).Children(func() {
					uikit.BodyStrong(c, status).TextColor(color)
					if s.cert != nil {
						uikit.Body(c, cmp.Or(s.cert.Subject.CommonName, s.cert.Subject.String()))
						uikit.Meta(c, locales.CertValid(s.cert.NotBefore.Local().Format("2006-01-02"), s.cert.NotAfter.Local().Format("2006-01-02")))
						fingerprint := fmt.Sprintf("%X", sha256.Sum256(s.cert.Raw))
						uikit.Tip(c, uikit.Meta(c, locales.Sha256Fingerprint(fingerprint)).Font(uikit.FontMono).SingleLine(), fingerprint).Selectable()
					}
					if s.installing {
						uikit.Meta(c, locales.IfTheSystemAsksFor())
					}
					if s.checked && !s.checking && s.err != nil {
						problem := s.err.Error()
						if errors.Is(s.err, os.ErrNotExist) {
							problem = locales.CaFileNotFoundStart()
						}
						uikit.Tip(c, uikit.Caption(c, problem).TextColor(t.Warning).SingleLine(), s.err.Error())
					}
					if s.installErr != nil {
						if errors.Is(s.installErr, system.ErrInstallCancelled) {
							uikit.Meta(c, locales.InstallationCancelledYouCanTry())
						} else {
							uikit.Tip(c, uikit.ErrorText(c, locales.InstallationFailed(s.installErr.Error())).MaxLines(2), s.installErr.Error())
							switch runtime.GOOS {
							case "darwin":
								uikit.Meta(c, locales.ManualFallbackUseShowCertificate())
							case "windows":
								uikit.Meta(c, locales.ManualFallbackUseShowCertificate2())
							default:
								uikit.Meta(c, locales.ManualFallbackUseShowCertificate3())
							}
						}
					}
				})
			}, "")
			// The buttons are their own row, so a disabled one does not
			// gray the Trust label.
			settingsCardBlock(c, "", func() ui.Element {
				return ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().Children(func() {
					if uikit.Tip(c, uikit.PrimaryButton(c, locales.InstallTrust()), locales.TrustTheLocalCaOn()).Disabled(s.checking || s.cert == nil || s.checked && s.err == nil).Clicked() {
						a.checkCertificate(true)
					}
					if uikit.SecondaryButtonBusy(c, locales.CheckAgain(), s.checking).Clicked() {
						a.checkCertificate(false)
					}
					if uikit.Tip(c, uikit.SecondaryButton(c, locales.ShowCertificate()), a.caPath).Disabled(a.caPath == "").Clicked() {
						a.revealCA()
					}
				})
			}, certificateScope())
		})
		uikit.SettingsCard(c, locales.Decryption(), func() {
			a.settingRow(c, "https.allDomains", locales.EveryDomain(), func() ui.Element {
				all := a.sslAll
				toggle := uikit.SettingsSwitch(c, &all, locales.DecryptEveryDomain())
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
			a.settingBlock(c, "https.domains", locales.DomainsAndApps(), func() ui.Element {
				return ui.Row(c).Gap(t.Space(uikit.SpaceL)).AlignItems(ui.Center).Children(func() {
					if uikit.SecondaryButton(c, locales.ManageDomains()).Clicked() {
						a.leaveSettings()
						a.sslOpen = true
					}
					uikit.Tip(c, uikit.Hint(c, summary).SingleLine().Shrink(1).MinWidth(0), summary)
				})
			}, hint)
			excluded := splitHosts(a.sslExclude)
			excludedSummary := locales.None()
			if len(excluded) > 0 {
				excludedSummary = strings.Join(excluded, ", ")
			}
			// A card block like its neighbours: the label-column SettingsRow
			// ignored the card's inset, so its label sat on the card's edge.
			a.settingBlock(c, "https.neverDecrypt", locales.NeverDecrypt(), func() ui.Element {
				return ui.Row(c).Gap(t.Space(uikit.SpaceL)).AlignItems(ui.Center).Children(func() {
					if uikit.SecondaryButton(c, locales.ManageExclusions()).Clicked() {
						a.leaveSettings()
						a.sslOpen = true
					}
					uikit.Tip(c, uikit.Hint(c, excludedSummary).SingleLine().Shrink(1).MinWidth(0), excludedSummary)
				})
			}, locales.NeverDecryptHint(), locales.NeverDecryptHint())
			allowed := splitHosts(a.sslUntrusted)
			allowedSummary := locales.None()
			if len(allowed) > 0 {
				allowedSummary = strings.Join(allowed, ", ")
			}
			a.settingBlock(c, "https.allowUntrusted", locales.AllowUntrustedUpstream(), func() ui.Element {
				return ui.Row(c).Gap(t.Space(uikit.SpaceL)).AlignItems(ui.Center).Children(func() {
					if uikit.SecondaryButton(c, locales.ManageExceptions()).Clicked() {
						a.leaveSettings()
						a.sslOpen = true
					}
					uikit.Tip(c, uikit.Hint(c, allowedSummary).SingleLine().Shrink(1).MinWidth(0), allowedSummary)
				})
			}, locales.AllowUntrustedUpstreamHint())
		})
		uikit.SettingsCard(c, locales.Wireshark(), func() {
			a.settingBlock(c, "https.keyLog", locales.TlsKeyLog(), func() ui.Element {
				return ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().AlignItems(ui.Center).Children(func() {
					if uikit.SecondaryButton(c, locales.TlsKeyLog2()).Clicked() {
						a.leaveSettings()
						a.openKeyLog()
					}
					uikit.Tip(c, uikit.Mono(c, cmp.Or(a.keyLogPath, "Off")).TextColor(t.TextMuted).SingleLine().MaxWidth(260), a.keyLogPath)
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
func (a *app) connectPanel(c *ui.Context, f flow) {
	t := c.Theme()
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
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).MaxWidth(880).Padding(padding, t.Space(uikit.SpaceXL)).Gap(gap).Children(func() {
				// One line says what this row is, and the button beside it
				// is the way out: everything else about why the tunnel is
				// closed lives in the Connection tab.
				title := locales.EncryptedNotDecrypted()
				if failed {
					title = e.title
				}
				ui.Row(c).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, lockIcon).Size(uikit.IconLarge, uikit.IconLarge).TextColor(t.Text)
					uikit.Heading(c, title).Label(locales.EncryptedNotIndividual()).Grow(1).SingleLine()
				})
				if failed {
					uikit.Hint(c, e.summary)
				}
				if failed {
					// What happened: the stage and the raw error, copyable.
					ui.Column(c).FillWidth().Padding(0, t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceXS)).BorderWidth(0, 0, 0, 2).BorderColor(t.Danger).Children(func() {
						ui.Row(c).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
							uikit.Label(c, locales.RecordedFailure(cmp.Or(f.conn.errorStage, locales.UnknownStage()))).Grow(1)
							if uikit.ToolbarButton(c, locales.CopyError(), locales.CopyTheRecordedError(), false).Gap(t.Space(uikit.SpaceXS)).Children(func() {
								ui.Icon(c, copyIcon).Size(uikit.IconInline, uikit.IconInline)
								uikit.Caption(c, locales.Copy())
							}).Clicked() {
								c.Services().WriteClipboard(f.conn.error)
								a.done(locales.CopiedTheRecordedError())
							}
						})
						uikit.Tip(c, uikit.DataMeta(c, f.conn.error).TextColor(t.Danger).Selectable().SingleLine(), f.conn.error)
					})
				}
				// What to do next. A failure is read before anything is
				// reconfigured, so the record leads and enabling inspection
				// is an independent configuration step; a healthy tunnel
				// leads with the rule that would decrypt it.
				if !failed {
					if domainEnabled {
						ui.Row(c).Gap(t.Space(uikit.SpaceS)).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, checkIcon).Size(uikit.IconInline, uikit.IconInline).TextColor(t.Success)
							uikit.Caption(c, locales.DecryptingNewConnectionsTo(f.host)).TextColor(t.Success)
						})
					} else {
						uikit.Caption(c, locales.NewConnectionsToHostDecrypted(f.host)).TextColor(t.TextMuted)
					}
				}
				ui.Row(c).Gap(t.Space(uikit.SpaceM)).Wrap().AlignItems(ui.Center).Children(func() {
					record := func() {
						if uikit.LinkButton(c, locales.ViewConnectionRecord(), lucide.ChevronRight()).Clicked() {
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
							button = uikit.SecondaryButton(c, x.label)
						} else {
							button = uikit.PrimaryButton(c, x.label)
						}
						// The rule names a domain, but this tunnel is this
						// host and port: name it in full, and follow the
						// action's state, for assistive technology.
						label := locales.DecryptHost(f.host)
						if domainEnabled {
							label = locales.StopDecryptingHost(f.host)
						}
						button.Label(label)
						if uikit.Tip(c, button, locales.ConfigurationForNewConnectionsA()).Clicked() {
							x.run()
						}
						// An open tunnel keeps the rules it was made with;
						// only a new connection is decrypted.
						if domainEnabled && a.srv != nil && a.srv.Running() {
							if uikit.Tip(c, uikit.SecondaryButton(c, locales.DropOpenConnections()), locales.CloseTheClientsOpenConnections()).Clicked() {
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
	if !a.workbench.sideBySide && width >= 1100 && (len(f.reqHeader) > 0 || f.reqHeaders != "") {
		ui.Row(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(44).FillHeight().Padding(t.Space(uikit.SpaceXL), t.Space(uikit.SpaceXL)).Children(func() {
				a.headerBlock(c, t, locales.Request(), strings.TrimSpace("CONNECT "+f.host+" "+f.conn.proto), "", f.reqHeader, f.reqHeaders, nil)
			})
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			ui.Column(c).Grow(1).FillHeight().Children(inspection)
		})
	} else {
		ui.Column(c).Grow(1).FillWidth().Children(inspection)
	}
}
