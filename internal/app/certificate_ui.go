package app

import (
	"path/filepath"
	"slices"

	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

// chooseCertificateFile fills target from a file picker.
func (a *app) chooseCertificateFile(target *string, title string, extensions []string) {
	if a.win == nil {
		return
	}
	win := a.win
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title,
			Filters: []mygo.FileFilter{{Name: title, Extensions: extensions}}})
		win.Update(func() {
			if err != nil {
				a.fail(title, err)
				return
			}
			if len(paths) > 0 {
				*target = paths[0]
				a.certificateUI.dirty = true
			}
		})
	})
}

// certificateSettings is Settings → Certificates: client certificates by
// host and the extra roots used when a server is verified.
func (a *app) certificateSettings(t *ui.Theme) {
	e := &a.certificateUI
	e.load(a)
	uikit.SettingsCardPage(locales.Certificates(), locales.ClientCertificatesAndExtraRoots(), func() {
		if a.certProblem != "" {
			uikit.Callout(uikit.CalloutDanger, a.certProblem, nil)
		}
		if e.problem != "" {
			uikit.Callout(uikit.CalloutDanger, e.problem, nil)
		}
		uikit.SettingsCard(locales.SigningCa(), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Meta(locales.SigningCaHint())
			}, "")
			state := locales.SigningCaGenerated()
			switch {
			case e.signingClear:
				state = locales.SigningCaAfterSave()
			case e.signingSaved:
				subject := e.signingSubject
				if subject == "" {
					subject = e.signingCert
				}
				state = locales.CustomCaSubject(subject)
			}
			settingsCardBlock("", func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Body(state).TextColor(t.Text)
					if e.signingSaved && !e.signingClear {
						uikit.Tip(uikit.Meta(e.signingCert).SingleLine(), e.signingCert)
					}
				})
			}, "")
			settingsCardBlock(locales.SigningCaCertificate(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
					if uikit.Input(&e.signingCert).Label(locales.CertificateFile()).Placeholder(locales.PemRootCertificate()).Grow(1).Changed() {
						e.dirty = true
					}
					if uikit.SecondaryButton(locales.Choose()).Clicked() {
						a.chooseCertificateFile(&e.signingCert, locales.SigningCaCertificateFile(), []string{"pem", "crt", "cer"})
					}
				})
			}, "")
			settingsCardBlock(locales.SigningCaPrivateKey(), func() ui.Element {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
					if uikit.Input(&e.signingKey).Label(locales.SigningCaPrivateKey()).Placeholder(locales.PemPrivateKey()).Grow(1).Changed() {
						e.dirty = true
					}
					if uikit.SecondaryButton(locales.Choose()).Clicked() {
						a.chooseCertificateFile(&e.signingKey, locales.SigningCaPrivateKeyFile(), []string{"pem", "key"})
					}
				})
			}, locales.SigningCaKeyHint())
			showActions := !e.signingClear && (e.signingSaved || e.signingCert != "" || e.signingKey != "") ||
				e.signingClear && a.certificates.SigningCA != nil
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if showActions {
				settingsCardBlock("", func() ui.Element {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
						if !e.signingClear && (e.signingSaved || e.signingCert != "" || e.signingKey != "") {
							if uikit.SecondaryButton(locales.UseGeneratedCa()).Clicked() {
								e.signingClear, e.signingSaved = true, false
								e.signingCert, e.signingKey, e.signingSubject = "", "", ""
								e.dirty = true
							}
						}
						if e.signingClear && a.certificates.SigningCA != nil {
							if uikit.SecondaryButton(locales.KeepCustomCa()).Clicked() {
								e.signingClear, e.signingSaved = false, true
								e.signingCert = a.certificates.SigningCA.CertFile
								e.signingSubject = certs.CertificateSubject(e.signingCert)
								e.dirty = true
							}
						}
					})
				}, "")
			}
		})
		uikit.SettingsCard(locales.ClientCertificates(), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Meta(locales.PresentedToAMatchingHost())
			}, "")
			if len(e.rows) == 0 {
				settingsCardBlock("", func() ui.Element {
					return uikit.Hint(locales.NoClientCertificates())
				}, "")
			}
			remove := -1
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i := range e.rows {
				row := &e.rows[i]
				if e.open == nil {
					e.open = map[string]bool{}
				}
				expanded := e.open[row.ID]
				settingsCardBlock("", func() ui.Element {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					return ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							if uikit.Input(&row.Host).Label(locales.Host()).Placeholder("api.example.com or *.example.com:8443").Grow(1).MinWidth(0).Changed() {
								e.dirty = true
							}
							summary := certificateRowSummary(*row)
							if row.CertFile != "" {
								uikit.Tip(uikit.Meta(summary).SingleLine(), row.CertFile)
							} else {
								uikit.Meta(summary).SingleLine()
							}
							label := locales.Edit2()
							if expanded {
								label = locales.Done()
							}
							if uikit.CompactButton(label).Clicked() {
								e.open[row.ID] = !expanded
							}
							if uikit.RowIconButton(locales.Remove(), locales.Remove(), closeIcon).Clicked() {
								remove = i
							}
						})
						if !expanded {
							return
						}
						format := 0
						if row.Format == certs.FormatPKCS12 {
							format = 1
						}
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							uikit.Meta(locales.CertificateFormat()).Grow(1)
							if uikit.Segmented(&format, locales.Pem(), locales.Pkcs12()).Label(locales.CertificateFormat()).Changed() {
								row.Format = certs.FormatPEM
								if format == 1 {
									row.Format, row.KeyFile = certs.FormatPKCS12, ""
								}
								e.dirty = true
							}
						})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
							if uikit.Input(&row.CertFile).Label(locales.CertificateFile()).Placeholder(locales.PemChainOrP12Pfx()).Grow(1).Changed() {
								e.dirty = true
							}
							if uikit.SecondaryButton(locales.Choose()).Clicked() {
								a.chooseCertificateFile(&row.CertFile, locales.CertificateFile(), []string{"pem", "crt", "cer", "p12", "pfx"})
							}
						})
						if row.Format != certs.FormatPKCS12 {
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
								if uikit.Input(&row.KeyFile).Label(locales.KeyFile()).Placeholder(locales.PemPrivateKey()).Grow(1).Changed() {
									e.dirty = true
								}
								if uikit.SecondaryButton(locales.Choose()).Clicked() {
									a.chooseCertificateFile(&row.KeyFile, locales.PrivateKeyFile(), []string{"key", "pem"})
								}
							})
						}
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
							if uikit.Input(&row.Passphrase).Password().Label(locales.Passphrase()).Placeholder(locales.Optional()).Grow(1).Changed() {
								row.Clear, e.dirty = false, true
							}
						})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							switch {
							case row.Clear:
								uikit.Hint(locales.SavedPassphraseWillBeRemoved()).Grow(1)
								if uikit.SecondaryButton(locales.Keep()).Clicked() {
									row.Clear, e.dirty = false, true
								}
							case row.Saved && row.Passphrase == "":
								uikit.Hint(locales.SavedPassphraseInUse()).Grow(1)
								if uikit.SecondaryButton(locales.Clear()).Clicked() {
									row.Clear, e.dirty = true, true
								}
							default:
								uikit.Hint(locales.SealedLocallyNeverExported())
							}
						})
					})
				}, "")
			}
			if remove >= 0 {
				e.rows = slices.Delete(e.rows, remove, remove+1)
				e.dirty = true
			}
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					b := uikit.SecondaryButton(locales.AddClientCertificate())
					if b.Clicked() {
						id := uuid.NewString()
						e.rows = append(e.rows, certificateRow{ID: id, Format: certs.FormatPEM})
						if e.open == nil {
							e.open = map[string]bool{}
						}
						e.open[id] = true
						e.dirty = true
					}
				})
			}, "")
		})
		uikit.SettingsCard(locales.ServerCertificates(), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Meta(locales.ServerCertificatesHint() + " " + locales.ServerCertificateSanHint())
			}, "")
			if len(e.serverRows) == 0 {
				settingsCardBlock("", func() ui.Element {
					return uikit.Hint(locales.NoServerCertificates())
				}, "")
			}
			remove := -1
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i := range e.serverRows {
				row := &e.serverRows[i]
				if e.open == nil {
					e.open = map[string]bool{}
				}
				key := "certificates.server." + row.ID
				expanded := e.open[key]
				settingsCardBlock("", func() ui.Element {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					return ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							if uikit.Input(&row.Host).Label(locales.Host()).Placeholder("api.example.com or *.example.com:8443").Grow(1).MinWidth(0).Changed() {
								e.dirty = true
							}
							if row.CertFile != "" {
								uikit.Tip(uikit.Meta(serverCertificateRowSummary(*row)).SingleLine(), row.CertFile)
							} else {
								uikit.Meta(serverCertificateRowSummary(*row)).SingleLine()
							}
							label := locales.Edit2()
							if expanded {
								label = locales.Done()
							}
							if uikit.CompactButton(label).Clicked() {
								e.open[key] = !expanded
							}
							if uikit.RowIconButton(locales.Remove(), locales.Remove(), closeIcon).Clicked() {
								remove = i
							}
						})
						if !expanded {
							return
						}
						format := 0
						if row.Format == certs.FormatPKCS12 {
							format = 1
						}
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							uikit.Meta(locales.CertificateFormat()).Grow(1)
							if uikit.Segmented(&format, locales.Pem(), locales.Pkcs12()).Label(locales.CertificateFormat()).Changed() {
								row.Format = certs.FormatPEM
								if format == 1 {
									row.Format, row.KeyFile = certs.FormatPKCS12, ""
								}
								e.dirty = true
							}
						})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
							if uikit.Input(&row.CertFile).Label(locales.CertificateFile()).Placeholder(locales.PemChainOrP12Pfx()).Grow(1).Changed() {
								e.dirty = true
							}
							if uikit.SecondaryButton(locales.Choose()).Clicked() {
								a.chooseCertificateFile(&row.CertFile, locales.CertificateFile(), []string{"pem", "crt", "cer", "p12", "pfx"})
							}
						})
						if row.Format != certs.FormatPKCS12 {
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
								if uikit.Input(&row.KeyFile).Label(locales.KeyFile()).Placeholder(locales.PemPrivateKey()).Grow(1).Changed() {
									e.dirty = true
								}
								if uikit.SecondaryButton(locales.Choose()).Clicked() {
									a.chooseCertificateFile(&row.KeyFile, locales.PrivateKeyFile(), []string{"key", "pem"})
								}
							})
						}
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
							if uikit.Input(&row.Passphrase).Password().Label(locales.Passphrase()).Placeholder(locales.Optional()).Grow(1).Changed() {
								row.Clear, e.dirty = false, true
							}
						})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							switch {
							case row.Clear:
								uikit.Hint(locales.SavedPassphraseWillBeRemoved()).Grow(1)
								if uikit.SecondaryButton(locales.Keep()).Clicked() {
									row.Clear, e.dirty = false, true
								}
							case row.Saved && row.Passphrase == "":
								uikit.Hint(locales.SavedPassphraseInUse()).Grow(1)
								if uikit.SecondaryButton(locales.Clear()).Clicked() {
									row.Clear, e.dirty = true, true
								}
							default:
								uikit.Hint(locales.SealedLocallyNeverExported())
							}
						})
					})
				}, "")
			}
			if remove >= 0 {
				e.serverRows = slices.Delete(e.serverRows, remove, remove+1)
				e.dirty = true
			}
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					if uikit.SecondaryButton(locales.AddServerCertificate()).Clicked() {
						id := uuid.NewString()
						e.serverRows = append(e.serverRows, serverCertificateRow{ID: id, Format: certs.FormatPEM})
						if e.open == nil {
							e.open = map[string]bool{}
						}
						e.open[id] = true
						e.dirty = true
					}
				})
			}, "")
		})
		uikit.SettingsCard(locales.TrustedRoots(), func() {
			a.settingRow("certificates.trustSystemRoots", locales.TrustSystemRoots(), func() ui.Element {
				toggle := uikit.SettingsSwitch(&e.trustSystem, locales.TrustSystemRoots())
				if toggle.Changed() {
					e.dirty = true
				}
				return toggle
			}, locales.ExtraPemRootsAreAdded())
			remove := -1
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i := range e.roots {
				root := &e.roots[i]
				settingsCardBlock("", func() ui.Element {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
						if uikit.Input(&root.Path).Label(locales.CustomCaFile()).Placeholder(locales.PemRootCertificate()).Grow(1).Changed() {
							e.dirty = true
						}
						if uikit.SecondaryButton(locales.Choose()).Clicked() {
							a.chooseCertificateFile(&root.Path, locales.CustomCaFile(), []string{"pem", "crt", "cer"})
						}
						if uikit.SecondaryButton(locales.Remove()).Clicked() {
							remove = i
						}
					})
				}, "")
			}
			if remove >= 0 {
				e.roots = slices.Delete(e.roots, remove, remove+1)
				e.dirty = true
			}
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					b := uikit.SecondaryButton(locales.AddCaFile())
					if b.Clicked() {
						e.roots = append(e.roots, certificateRoot{})
						e.dirty = true
					}
				})
			}, "")
		})
	})
}

// certificateFooter keeps the editor's one primary action in view while the
// page scrolls: the Save stays under the list rather than below Trusted
// roots, where a 560-point Settings window cut it off.
func (a *app) certificateFooter(t *ui.Theme) {
	e := &a.certificateUI
	uikit.DialogFooter().Shrink(0).Padding(t.Space(uikit.SpaceM), t.Space(uikit.Space2XL)).Children(func() {
		uikit.Meta(locales.PassphrasesAreSealedInA()).Grow(1).MinWidth(0)
		if e.dirty && uikit.SecondaryButton(locales.DiscardChanges()).Clicked() {
			e.loaded, e.dirty, e.problem = false, false, ""
		}
		if uikit.PrimaryButton(locales.SaveCertificates()).Disabled(!e.dirty).Clicked() {
			a.saveCertificates()
		}
	})
}

// certificateRowSummary is the one line a client certificate shows while it
// is folded: its format and file name, or what is still missing.
func certificateRowSummary(row certificateRow) string {
	if row.CertFile == "" {
		return locales.ChooseACertificate()
	}
	format := "PEM"
	if row.Format == certs.FormatPKCS12 {
		format = "PKCS#12"
	}
	summary := format + " · " + filepath.Base(row.CertFile)
	if row.Saved {
		summary += " · " + locales.SealedPassphrase()
	}
	return summary
}

// serverCertificateRowSummary is the folded row's format and file name. Its
// passphrase is only ever described as sealed, never shown.
func serverCertificateRowSummary(row serverCertificateRow) string {
	format := "PEM"
	if row.Format == certs.FormatPKCS12 {
		format = "PKCS#12"
	}
	summary := format + " · " + filepath.Base(row.CertFile)
	if row.Saved {
		summary += " · " + locales.SealedPassphrase()
	}
	return summary
}
