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
		a.workerReady(certificateReady)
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

func (a *app) certificateStatus() (string, style.Color) {
	s := &a.certificate
	if !s.checked && !s.checking {
		a.checkCertificate(false)
	}
	switch {
	case s.installing:
		return locales.InstallingCertificate(), style.Palette.TextMuted
	case s.checking:
		return locales.CheckingSystemTrust(), style.Palette.TextMuted
	case s.cert == nil:
		return locales.LocalCaUnavailable(), style.Palette.Warning
	case s.err != nil:
		return locales.TrustNotVerifiedOnThis(), style.Palette.Warning
	default:
		return locales.TrustedByThisSystem(), style.Palette.Success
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
func (a *app) certificateBanner() {
	// Nothing to say until the launch's trust check has answered, and
	// nothing to say while it trusts the CA.
	show := derive(func() bool {
		s := &a.certificate
		return !a.certBannerOff && !a.guide && !a.decryptedHTTPS() &&
			s.checked && (s.cert == nil || s.err != nil)
	}).Get

	ui.Show(show, func() {
		ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Background(uikit.WashStatus(style.Palette.Warning))).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(uikit.SpaceS)).Children(func() {
				uikit.FirstLineIcon(warningIcon, uikit.IconInline, uikit.TextMeta, uikit.LineMeta).Style(style.TextColor(style.Palette.Warning))
				uikit.Caption(locales.HttpsStaysEncryptedWithoutTrust()).Style(style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
			})
			uikit.CompactButton(locales.InstallCertificate(), trustIcon).OnClick(act(func() {
				a.openSettings(2)
				a.checkCertificate(false)
			}))
			uikit.RowIconButton(locales.DismissCertificateBanner(), locales.DismissCertificateBanner(), closeIcon).OnClick(act(func() {
				a.certBannerOff = true
			}))
		})
	})
}

func (a *app) httpsSettings() {
	s := &a.certificate
	status := derive(func() string { text, _ := a.certificateStatus(); return text }).Get
	statusColor := derive(func() style.Color { _, color := a.certificateStatus(); return color }).Get
	domains := func() []string { return splitHosts(a.sslHosts) }
	excluded := func() []string { return splitHosts(a.sslExclude) }
	allowed := func() []string { return splitHosts(a.sslUntrusted) }
	summary := func() string {
		switch {
		case len(a.sslApps) > 0:
			return locales.DomainAndLocalRules(len(domains()), len(a.sslApps))
		case len(domains()) > 0:
			return strings.Join(domains(), ", ")
		}
		return locales.None()
	}
	summaryHint := func() string {
		switch {
		case len(a.sslApps) > 0:
			return locales.ListedDomainsOrExactLocal()
		case len(domains()) > 0:
			return locales.TheseDomainsAndTheirSubdomains()
		}
		return locales.EnableADomainOrA2()
	}
	joined := func(hosts func() []string) func() string {
		return func() string {
			if list := hosts(); len(list) > 0 {
				return strings.Join(list, ", ")
			}
			return locales.None()
		}
	}
	uikit.SettingsCardPage(locales.HttpsDecryption(), locales.TrustingTheCaMakesDecryption(), func() {
		uikit.SettingsCard(locales.Certificate(), func() {
			settingsCardBlock(locales.Trust(), func() ui.Element {
				return ui.Column().Style(style.Gap(uikit.SpaceXS)).Children(func() {
					uikit.BodyStrong(status).Style(style.TextColor(statusColor))
					ui.Show(observeValue(func() bool { return a.certificate.cert != nil }).Get, func() {
						cert := a.certificate.cert
						uikit.Body(cmp.Or(cert.Subject.CommonName, cert.Subject.String()))
						uikit.Meta(locales.CertValid(cert.NotBefore.Local().Format("2006-01-02"), cert.NotAfter.Local().Format("2006-01-02")))
						fingerprint := fmt.Sprintf("%X", sha256.Sum256(cert.Raw))
						uikit.Tip(uikit.Meta(locales.Sha256Fingerprint(fingerprint)).Style(style.Font(uikit.FontMono), style.SingleLine(true)), fingerprint).Selectable()
					})
					ui.Show(observeValue(func() bool { return a.certificate.installing }).Get, func() {
						uikit.Meta(locales.IfTheSystemAsksFor())
					})
					ui.Show(derive(func() bool {
						s := &a.certificate
						return s.checked && !s.checking && s.err != nil
					}).Get,

						func() {
							problem := locales.HttpsStaysEncryptedWithoutTrust()
							if errors.Is(s.err, os.ErrNotExist) {
								problem = locales.CaFileNotFoundStart()
							}
							uikit.Tip(uikit.Caption(problem).Style(style.TextColor(style.Palette.Warning), style.SingleLine(true)), s.err.Error())
						})
					ui.Show(observeValue(func() bool { return a.certificate.installErr != nil }).Get, func() {
						if errors.Is(s.installErr, system.ErrInstallCancelled) {
							uikit.Meta(locales.InstallationCancelledYouCanTry())
						} else {
							uikit.Tip(uikit.ErrorText(locales.InstallationFailed(s.installErr.Error())).Style(style.MaxLines(2)), s.installErr.Error())
							switch runtime.GOOS {
							case "darwin":
								uikit.Meta(locales.ManualFallbackUseShowCertificate())
							case "windows":
								uikit.Meta(locales.ManualFallbackUseShowCertificate2())
							default:
								uikit.Meta(locales.ManualFallbackUseShowCertificate3())
							}
						}
					})
				})
			}, "")
			// The buttons are their own row, so a disabled one does not
			// gray the Trust label.
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true)).Children(func() {
					installDisabled := derive(func() bool {
						s := &a.certificate
						return s.checking || s.cert == nil || s.checked && s.err == nil
					}).Get

					uikit.Tip(uikit.PrimaryButton(locales.InstallTrust(), trustIcon), locales.TrustTheLocalCaOn()).Disabled(installDisabled).OnClick(act(func() {
						a.checkCertificate(true)
					}))
					uikit.SecondaryButtonBusy(locales.CheckAgain(), observeValue(func() bool { return a.certificate.checking }).Get, refreshIcon).OnClick(act(func() {
						a.checkCertificate(false)
					}))
					uikit.Tip(uikit.SecondaryButton(locales.ShowCertificate(), folderIcon), a.caPath).Disabled(a.caPath == "").OnClick(act(func() {
						a.revealCA()
					}))
				})
			}, certificateScope())
		})
		uikit.SettingsCard(locales.Decryption(), func() {
			a.settingRow("https.allDomains", locales.EveryDomain(), func() ui.Element {
				all := ui.NewSignal(a.sslAll)
				ui.Watch(all.Get, func(on, before bool) {
					if on == before {
						return
					}
					cfg := a.inspectionConfig()
					cfg.All = on
					a.saveSSL(cfg)
					changed()
				})
				return uikit.SettingsSwitch(all, locales.DecryptEveryDomain())
			}, locales.DecryptEveryNewHttpsConnection())
			a.settingBlock("https.domains", locales.DomainsAndApps(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceL), style.Align(style.Center)).Children(func() {
					uikit.SecondaryButton(locales.ManageDomains(), editIcon).OnClick(act(func() {
						a.sslOpen = true
					}))
					uikit.Tip(uikit.Hint(summary).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), summary)
				})
			}, summaryHint())
			// A card block like its neighbours: a FormRow ignores the card's
			// inset, so its label would sit on the card's edge.
			excludedSummary := joined(excluded)
			a.settingBlock("https.neverDecrypt", locales.NeverDecrypt(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceL), style.Align(style.Center)).Children(func() {
					uikit.SecondaryButton(locales.ManageExclusions(), editIcon).OnClick(act(func() {
						a.sslRules.tab = 1
						a.sslOpen = true
					}))
					uikit.Tip(uikit.Hint(excludedSummary).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), excludedSummary)
				})
			}, locales.NeverDecryptHint(), locales.NeverDecryptHint())
			allowedSummary := joined(allowed)
			a.settingBlock("https.allowUntrusted", locales.AllowUntrustedUpstream(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceL), style.Align(style.Center)).Children(func() {
					uikit.SecondaryButton(locales.ManageExceptions(), editIcon).OnClick(act(func() {
						a.sslRules.tab = 2
						a.sslOpen = true
					}))
					uikit.Tip(uikit.Hint(allowedSummary).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), allowedSummary)
				})
			}, locales.AllowUntrustedUpstreamHint())
		})
		uikit.SettingsCard(locales.Wireshark(), func() {
			a.settingBlock("https.keyLog", locales.TlsKeyLog(), func() ui.Element {
				return ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
					uikit.SecondaryButton(locales.TlsKeyLog2(), fileInputIcon).OnClick(act(func() {
						a.openKeyLog()
					}))
					uikit.Tip(uikit.Mono(cmp.Or(a.keyLogPath, locales.Off())).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(260)), a.keyLogPath)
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
	if a.applySSL(cfg) {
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
	size := c.Size()
	domainEnabled := func() bool { return a.inspectionConfig().Decrypts(f.host) }
	e := f.conn.explanation()
	failed := f.conn.error != ""
	// The panel's shape follows the window's width and height and the host's
	// rule: a remake only when one of those crosses, so a resize within a
	// tier keeps what the pointer and the keyboard hold.
	type panelShape struct {
		side    bool
		short   bool
		decrypt bool
		hello   *capture.Hello
	}
	shape := derive(func() panelShape {
		sz := size.Get()
		return panelShape{
			side:    !a.workbench.sideBySide && sz.Width >= 1100 && (len(f.reqHeader) > 0 || f.reqHeaders != ""),
			short:   sz.Height <= 760,
			decrypt: domainEnabled(),
			hello:   f.conn.hello(),
		}
	})

	inspection := func(shape panelShape) {
		padding, gap := float32(16), float32(10)
		if shape.short {
			padding, gap = 10, 6
		}
		// One scroll: at a short window the whole explanation moves, rather
		// than a sliver of configuration scrolling inside it. A detail panel
		// reads in a column of a comfortable measure, not the full width of a
		// wide window.
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.MaxWidth(880), style.Padding(padding, uikit.SpaceXL), style.Gap(gap)).Children(func() {
				// One line says what this row is, and the button beside it
				// is the way out: everything else about why the tunnel is
				// closed lives in the Connection tab.
				title := locales.TunnelPlain()
				label := title
				if shape.hello != nil {
					title = locales.EncryptedNotDecrypted()
					label = locales.EncryptedNotIndividual()
				}
				if failed {
					title = e.title
					label = title
				}
				ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					ui.Icon(lockIcon).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.TextColor(style.Palette.Text))
					uikit.Heading(title).Label(label).Style(style.Grow(1), style.SingleLine(true))
				})
				if failed {
					uikit.Hint(e.summary)
				}
				if failed {
					// What happened: the stage and the raw error, copyable.
					ui.Column().Style(style.Width(style.Fill), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceXS), style.BorderColor(style.Palette.Danger), style.BorderWidth(0, 0, 0, 2)).Children(func() {
						ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
							uikit.Label(locales.RecordedFailure(cmp.Or(stateLabel(f.conn.errorStage), locales.UnknownStage()))).Style(style.Grow(1))
							uikit.IconButton(locales.CopyError(), locales.CopyTheRecordedError(), copyIcon).OnClick(act(func() {
								c.WriteClipboard(f.conn.error)
								a.done(locales.CopiedTheRecordedError())
							}))
						})
						uikit.Tip(uikit.DataMeta(f.conn.error).Selectable().Style(style.TextColor(style.Palette.Danger), style.SingleLine(true)), f.conn.error)
					})
				}
				if failed && f.conn.errorStage == "TLS client" {
					uikit.Body(locales.ClientTrustStep())
					uikit.Hint(e.steps)
				}
				// What to do next. A failure is read before anything is
				// reconfigured, so the record leads and enabling inspection
				// is an independent configuration step; a healthy tunnel
				// leads with the rule that would decrypt it.
				if !failed {
					if shape.decrypt {
						ui.Row().Style(style.Gap(uikit.SpaceS), style.Align(style.Center)).Children(func() {
							uikit.FirstLineIcon(checkIcon, uikit.IconInline, uikit.TextMeta, uikit.LineMeta).Style(style.TextColor(style.Palette.Success))
							uikit.Caption(locales.DecryptingNewConnectionsTo(f.host)).Style(style.TextColor(style.Palette.Success), style.Grow(1), style.MinWidth(0))
						})
					} else {
						uikit.Caption(locales.NewConnectionsToHostDecrypted(f.host)).Style(style.TextColor(style.Palette.TextMuted))
					}
				}
				ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Align(style.Center)).Children(func() {
					record := func() {
						uikit.LinkButton(locales.ViewConnectionRecord(), lucide.ChevronRight()).OnClick(act(func() {
							a.tab = 1
						}))
					}
					switch {
					case failed:
						if f.conn.errorStage == "TLS client" {
							uikit.PrimaryButton(locales.InstallCertificate(), trustIcon).OnClick(act(func() { a.openSettings(2) }))
							uikit.SecondaryButton(locales.SetUpAClient(), clientIcon).OnClick(act(a.openClientSetup))
						}
						record()
					default:
						x := a.decryptHostAction(f.host)
						var button ui.Element
						if shape.decrypt {
							button = uikit.SecondaryButton(x.label, lockIcon)
						} else {
							button = uikit.PrimaryButton(x.label, unlockIcon)
						}
						// The rule names a domain, but this tunnel is this
						// host and port: name it in full, and follow the
						// action's state, for assistive technology.
						label := locales.DecryptHost(f.host)
						if shape.decrypt {
							label = locales.StopDecryptingHost(f.host)
						}
						button.Label(label)
						uikit.Tip(button, locales.ConfigurationForNewConnectionsA()).OnClick(act(func() {
							x.run()
						}))
						// An open tunnel keeps the rules it was made with;
						// only a new connection is decrypted.
						if shape.decrypt && a.srv != nil && a.srv.Running() {
							uikit.Tip(uikit.SecondaryButton(locales.DropOpenConnections(), disconnectIcon), locales.CloseTheClientsOpenConnections()).OnClick(act(func() {
								a.dropConnections()
							}))
						}
						record()
					}
					// The certificate is the capture screen's banner to
					// offer: a tunnel pane that offered it too would say
					// the same thing in a second place.
				})
				if !failed {
					ui.Divider()
					if h := shape.hello; h != nil {
						uikit.BodyStrong(locales.TunnelHello())
						if h.ECH {
							uikit.Small(locales.TunnelEch()).Style(style.TextColor(uikit.P.Warning))
						}
						uikit.Small(locales.TlsName() + ": " + cmp.Or(h.Name, locales.None())).Selectable()
						uikit.Small(locales.TunnelOffers() + ": " + cmp.Or(h.Protocols, locales.None())).Selectable()
						uikit.Hint(locales.TunnelPrivate())
					} else {
						uikit.Hint(locales.TunnelMissing())
					}
					uikit.BodyStrong(locales.QuicMissing())
					uikit.Hint(locales.QuicTcp() + " " + locales.QuicUdp())
					uikit.Hint(locales.QuicDiagnose())
				}
			})
		})
	}
	ui.DynamicOn(shape.Get, func(shape panelShape) {
		if shape.side {
			ui.Row().Style(style.Grow(1)).Children(func() {
				ui.Column().Style(style.Width(style.Percent(44)), style.Height(style.Fill), style.Padding(uikit.SpaceXL, uikit.SpaceXL)).Children(func() {
					a.headerBlock(locales.Request(), strings.TrimSpace("CONNECT "+f.host+" "+f.conn.proto), "", f.reqHeader, f.reqHeaders, nil)
				})
				ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
				ui.Column().Style(style.Grow(1), style.Height(style.Fill)).Children(func() { inspection(shape) })
			})
		} else {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill)).Children(func() { inspection(shape) })
		}
	})
}
