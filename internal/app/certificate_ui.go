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
	"github.com/oneo-me/onevra/source/icons/lucide"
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
	// A field the reader edits marks the page to save; the mark is set from
	// the field's own signal, once, not on the pass that shows the saved one.
	dirtyString := func(sig *ui.Signal[string]) {
		first := true
		ui.Watch(sig.Get, func(_, _ string) {
			if first {
				first = false
				return
			}
			if !e.dirty {
				e.dirty = true
				changed()
			}
		})
	}
	dirtyBool := func(sig *ui.Signal[bool]) {
		first := true
		ui.Watch(sig.Get, func(_, _ bool) {
			if first {
				first = false
				return
			}
			if !e.dirty {
				e.dirty = true
				changed()
			}
		})
	}
	caRow := func() string {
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
		return state
	}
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
			settingsCardBlock("", func() ui.Element {
				return ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Body(derive(caRow).Get).Style(s.TextColor(s.Palette.Text))
					ui.Show(observeValue(func() bool { return e.signingSaved && !e.signingClear }), func() {
						uikit.Tip(uikit.Meta(observeField(&e.signingCert).Get).Style(s.SingleLine(true)), e.signingCert)
					})
				})
			}, "")
			settingsCardBlock(locales.SigningCaCertificate(), func() ui.Element {
				return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
					cert := bindField(&e.signingCert)
					dirtyString(cert)
					uikit.Input(cert).Placeholder(locales.PemRootCertificate()).Style(s.Grow(1)).Label(locales.CertificateFile())
					uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
						a.chooseCertificateFile(&e.signingCert, locales.SigningCaCertificateFile(), []string{"pem", "crt", "cer"})
					}))
				})
			}, "")
			settingsCardBlock(locales.SigningCaPrivateKey(), func() ui.Element {
				return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
					key := bindField(&e.signingKey)
					dirtyString(key)
					uikit.Input(key).Placeholder(locales.PemPrivateKey()).Style(s.Grow(1)).Label(locales.SigningCaPrivateKey())
					uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
						a.chooseCertificateFile(&e.signingKey, locales.SigningCaPrivateKeyFile(), []string{"pem", "key"})
					}))
				})
			}, locales.SigningCaKeyHint())
			// The way back to a generated CA, or to the custom one saved
			// before, shows only while there is one to go back to.
			ui.Show(observeValue(func() bool {
				return !e.signingClear && (e.signingSaved || e.signingCert != "" || e.signingKey != "") ||
					e.signingClear && a.certificates.SigningCA != nil
			}), func() {
				settingsCardBlock("", func() ui.Element {
					return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
						ui.Show(observeValue(func() bool {
							return !e.signingClear && (e.signingSaved || e.signingCert != "" || e.signingKey != "")
						}), func() {
							uikit.SecondaryButton(locales.UseGeneratedCa()).OnClick(act(func() {
								e.signingClear, e.signingSaved = true, false
								e.signingCert, e.signingKey, e.signingSubject = "", "", ""
								e.dirty = true
							}))
						})
						ui.Show(observeValue(func() bool { return e.signingClear && a.certificates.SigningCA != nil }), func() {
							uikit.SecondaryButton(locales.KeepCustomCa()).OnClick(act(func() {
								e.signingClear, e.signingSaved = false, true
								e.signingCert = a.certificates.SigningCA.CertFile
								e.signingSubject = certs.CertificateSubject(e.signingCert)
								e.dirty = true
							}))
						})
					})
				}, "")
			})
		})
		uikit.SettingsCard(locales.ClientCertificates(), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Meta(locales.PresentedToAMatchingHost())
			}, "")
			ui.Show(observeValue(func() bool { return len(e.rows) == 0 }), func() {
				settingsCardBlock("", func() ui.Element {
					return uikit.Hint(locales.NoClientCertificates())
				}, "")
			})
			// One row per certificate, keyed by its id: adding or removing
			// one leaves the others and the field being typed in alone.
			ui.For(collectionValues(func() []string {
				ids := make([]string, len(e.rows))
				for i := range e.rows {
					ids[i] = e.rows[i].ID
				}
				return ids
			}), func(id string) string { return id }, func(id string) {
				row := e.rowByID(id)
				if row == nil {
					return
				}
				expanded := derive(func() bool { return e.openID(row.ID) })
				settingsCardBlock("", func() ui.Element {
					return ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							host := bindField(&row.Host)
							dirtyString(host)
							uikit.Input(host).Placeholder(locales.CertificateHostExample()).
								Style(s.Grow(1), s.MinWidth(0)).Label(locales.Host())
							if row.CertFile != "" {
								uikit.Tip(uikit.Meta(certificateRowSummary(*row)).Style(s.SingleLine(true)), row.CertFile)
							} else {
								uikit.Meta(certificateRowSummary(*row)).Style(s.SingleLine(true))
							}
							ui.Show(expanded.Get, func() {
								uikit.CompactButton(locales.Done()).OnClick(act(func() { e.toggleOpen(row.ID) }))
							}, func() {
								uikit.CompactButton(locales.Edit2()).OnClick(act(func() { e.toggleOpen(row.ID) }))
							})
							uikit.RowIconButton(locales.Remove(), locales.Remove(), closeIcon).OnClick(act(func() {
								e.removeRow(row.ID)
							}))
						})
						ui.Show(expanded.Get, func() {
							a.certificateRowFields(t, row)
						})
					})
				}, "")
			})
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.AddClientCertificate()).OnClick(act(func() { e.addRow() }))
				})
			}, "")
		})
		uikit.SettingsCard(locales.ServerCertificates(), func() {
			settingsCardBlock("", func() ui.Element {
				return uikit.Meta(locales.ServerCertificatesHint() + " " + locales.ServerCertificateSanHint())
			}, "")
			ui.Show(observeValue(func() bool { return len(e.serverRows) == 0 }), func() {
				settingsCardBlock("", func() ui.Element {
					return uikit.Hint(locales.NoServerCertificates())
				}, "")
			})
			ui.For(collectionValues(func() []string {
				ids := make([]string, len(e.serverRows))
				for i := range e.serverRows {
					ids[i] = e.serverRows[i].ID
				}
				return ids
			}), func(id string) string { return id }, func(id string) {
				row := e.serverRowByID(id)
				if row == nil {
					return
				}
				expanded := derive(func() bool { return e.openID("certificates.server." + row.ID) })
				settingsCardBlock("", func() ui.Element {
					return ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
							host := bindField(&row.Host)
							dirtyString(host)
							uikit.Input(host).Placeholder(locales.CertificateHostExample()).
								Style(s.Grow(1), s.MinWidth(0)).Label(locales.Host())
							if row.CertFile != "" {
								uikit.Tip(uikit.Meta(serverCertificateRowSummary(*row)).Style(s.SingleLine(true)), row.CertFile)
							} else {
								uikit.Meta(serverCertificateRowSummary(*row)).Style(s.SingleLine(true))
							}
							ui.Show(expanded.Get, func() {
								uikit.CompactButton(locales.Done()).OnClick(act(func() { e.toggleOpen("certificates.server." + row.ID) }))
							}, func() {
								uikit.CompactButton(locales.Edit2()).OnClick(act(func() { e.toggleOpen("certificates.server." + row.ID) }))
							})
							uikit.RowIconButton(locales.Remove(), locales.Remove(), closeIcon).OnClick(act(func() {
								e.removeServerRow(row.ID)
							}))
						})
						ui.Show(expanded.Get, func() {
							a.serverCertificateRowFields(t, row)
						})
					})
				}, "")
			})
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.AddServerCertificate()).OnClick(act(func() { e.addServerRow() }))
				})
			}, "")
		})
		uikit.SettingsCard(locales.TrustedRoots(), func() {
			a.settingRow("certificates.trustSystemRoots", locales.TrustSystemRoots(), func() ui.Element {
				trusted := bindField(&e.trustSystem)
				dirtyBool(trusted)
				return uikit.SettingsSwitch(trusted, locales.TrustSystemRoots())
			}, locales.ExtraPemRootsAreAdded())
			ui.For(collectionValues(func() []int {
				indices := make([]int, len(e.roots))
				for i := range e.roots {
					indices[i] = i
				}
				return indices
			}), func(i int) int { return i }, func(i int) {
				if i < len(e.roots) {
					root := &e.roots[i]
					settingsCardBlock("", func() ui.Element {
						return ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
							value := bindField(&root.Path)
							dirtyString(value)
							uikit.Input(value).Placeholder(locales.PemRootCertificate()).Style(s.Grow(1)).Label(locales.CustomCaFile())
							uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
								a.chooseCertificateFile(&root.Path, locales.CustomCaFile(), []string{"pem", "crt", "cer"})
							}))
							uikit.SecondaryButton(locales.Remove()).OnClick(act(func() { e.removeRoot(i) }))
						})
					}, "")
				}
			})
			settingsCardBlock("", func() ui.Element {
				return ui.Row().Children(func() {
					uikit.SecondaryButton(locales.AddCaFile()).OnClick(act(func() {
						e.roots = append(e.roots, certificateRoot{})
						e.dirty = true
					}))
				})
			}, "")
		})
	})
}

// certificateRowFields draws the open client certificate's fields: its
// format, its files and the passphrase sealed for it.
func (a *app) certificateRowFields(t *ui.Theme, row *certificateRow) {
	e := &a.certificateUI
	initial := 0
	if row.Format == certs.FormatPKCS12 {
		initial = 1
	}
	format := ui.NewSignal(initial)
	first := true
	ui.Watch(format.Get, func(v, _ int) {
		if first {
			first = false
			return
		}
		row.Format = certs.FormatPEM
		if v == 1 {
			row.Format, row.KeyFile = certs.FormatPKCS12, ""
		}
		e.dirty = true
		changed()
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.Meta(locales.CertificateFormat()).Style(s.Grow(1))
		uikit.Segmented(format, locales.Pem(), locales.Pkcs12()).Label(locales.CertificateFormat())
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
		cert := bindField(&row.CertFile)
		dirtyStringSignal(e, cert)
		uikit.Input(cert).Placeholder(locales.PemChainOrP12Pfx()).Style(s.Grow(1)).Label(locales.CertificateFile())
		uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
			a.chooseCertificateFile(&row.CertFile, locales.CertificateFile(), []string{"pem", "crt", "cer", "p12", "pfx"})
		}))
	})
	ui.Show(observeValue(func() bool { return row.Format != certs.FormatPKCS12 }), func() {
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
			key := bindField(&row.KeyFile)
			dirtyStringSignal(e, key)
			uikit.Input(key).Placeholder(locales.PemPrivateKey()).Style(s.Grow(1)).Label(locales.KeyFile())
			uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
				a.chooseCertificateFile(&row.KeyFile, locales.PrivateKeyFile(), []string{"key", "pem"})
			}))
		})
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
		pass := bindField(&row.Passphrase)
		first := true
		ui.Watch(pass.Get, func(_, _ string) {
			if first {
				first = false
				return
			}
			row.Clear, e.dirty = false, true
			changed()
		})
		uikit.Input(pass).Password(true).Placeholder(locales.Optional()).Style(s.Grow(1)).Label(locales.Passphrase())
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		switch {
		case row.Clear:
			uikit.Hint(locales.SavedPassphraseWillBeRemoved()).Style(s.Grow(1))
			uikit.SecondaryButton(locales.Keep()).OnClick(act(func() {
				row.Clear, e.dirty = false, true
			}))
		case row.Saved && row.Passphrase == "":
			uikit.Hint(locales.SavedPassphraseInUse()).Style(s.Grow(1))
			uikit.SecondaryButton(locales.Clear()).OnClick(act(func() {
				row.Clear, e.dirty = true, true
			}))
		default:
			uikit.Hint(locales.SealedLocallyNeverExported())
		}
	})
}

// serverCertificateRowFields draws the open server certificate's fields.
func (a *app) serverCertificateRowFields(t *ui.Theme, row *serverCertificateRow) {
	e := &a.certificateUI
	initial := 0
	if row.Format == certs.FormatPKCS12 {
		initial = 1
	}
	format := ui.NewSignal(initial)
	first := true
	ui.Watch(format.Get, func(v, _ int) {
		if first {
			first = false
			return
		}
		row.Format = certs.FormatPEM
		if v == 1 {
			row.Format, row.KeyFile = certs.FormatPKCS12, ""
		}
		e.dirty = true
		changed()
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.Meta(locales.CertificateFormat()).Style(s.Grow(1))
		uikit.Segmented(format, locales.Pem(), locales.Pkcs12()).Label(locales.CertificateFormat())
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
		cert := bindField(&row.CertFile)
		dirtyStringSignal(e, cert)
		uikit.Input(cert).Placeholder(locales.PemChainOrP12Pfx()).Style(s.Grow(1)).Label(locales.CertificateFile())
		uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
			a.chooseCertificateFile(&row.CertFile, locales.CertificateFile(), []string{"pem", "crt", "cer", "p12", "pfx"})
		}))
	})
	ui.Show(observeValue(func() bool { return row.Format != certs.FormatPKCS12 }), func() {
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
			key := bindField(&row.KeyFile)
			dirtyStringSignal(e, key)
			uikit.Input(key).Placeholder(locales.PemPrivateKey()).Style(s.Grow(1)).Label(locales.KeyFile())
			uikit.IconButton(locales.ChooseFile(), locales.ChooseFile(), lucide.FolderOpen()).OnClick(act(func() {
				a.chooseCertificateFile(&row.KeyFile, locales.PrivateKeyFile(), []string{"key", "pem"})
			}))
		})
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.End)).Children(func() {
		pass := bindField(&row.Passphrase)
		first := true
		ui.Watch(pass.Get, func(_, _ string) {
			if first {
				first = false
				return
			}
			row.Clear, e.dirty = false, true
			changed()
		})
		uikit.Input(pass).Password(true).Placeholder(locales.Optional()).Style(s.Grow(1)).Label(locales.Passphrase())
	})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		switch {
		case row.Clear:
			uikit.Hint(locales.SavedPassphraseWillBeRemoved()).Style(s.Grow(1))
			uikit.SecondaryButton(locales.Keep()).OnClick(act(func() {
				row.Clear, e.dirty = false, true
			}))
		case row.Saved && row.Passphrase == "":
			uikit.Hint(locales.SavedPassphraseInUse()).Style(s.Grow(1))
			uikit.SecondaryButton(locales.Clear()).OnClick(act(func() {
				row.Clear, e.dirty = true, true
			}))
		default:
			uikit.Hint(locales.SealedLocallyNeverExported())
		}
	})
}

// dirtyStringSignal marks the page to save when a field changed after it
// was shown.
func dirtyStringSignal(e *certificateEditor, sig *ui.Signal[string]) {
	first := true
	ui.Watch(sig.Get, func(_, _ string) {
		if first {
			first = false
			return
		}
		if !e.dirty {
			e.dirty = true
			changed()
		}
	})
}

// certificateFooter keeps the editor's one primary action in view while the
// page scrolls: the Save stays under the list rather than below Trusted
// roots, where a 560-point Settings window cut it off.
func (a *app) certificateFooter(t *ui.Theme) {
	e := &a.certificateUI
	uikit.DialogFooter().Style(s.NoShrink(true), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.Space2XL))).Children(func() {
		uikit.Meta(locales.PassphrasesAreSealedInA()).Style(s.Grow(1), s.MinWidth(0))
		uikit.SecondaryButton(locales.DiscardChanges()).OnClick(act(func() {
			e.loaded, e.dirty, e.problem = false, false, ""
			// The page reads the persisted settings again at once; it is
			// not rebuilt as a whole.
			e.load(a)
		}))
		save := uikit.PrimaryButton(locales.SaveCertificates()).Disabled(observeValue(func() bool { return !e.dirty }).Get)
		save.OnClick(act(func() {
			a.saveCertificates()
			if !e.loaded {
				// Saving normalizes the draft: read it back as saved.
				e.load(a)
			}
		}))
	})
}

// rowByID finds a client certificate row by its stable id.
func (e *certificateEditor) rowByID(id string) *certificateRow {
	for i := range e.rows {
		if e.rows[i].ID == id {
			return &e.rows[i]
		}
	}
	return nil
}

// serverRowByID finds a server certificate row by its stable id.
func (e *certificateEditor) serverRowByID(id string) *serverCertificateRow {
	for i := range e.serverRows {
		if e.serverRows[i].ID == id {
			return &e.serverRows[i]
		}
	}
	return nil
}

// openID reports whether a row shows its fields.
func (e *certificateEditor) openID(key string) bool {
	return e.open[key]
}

// toggleOpen folds or unfolds one row's fields.
func (e *certificateEditor) toggleOpen(key string) {
	if e.open == nil {
		e.open = map[string]bool{}
	}
	e.open[key] = !e.open[key]
}

// removeRow drops a client certificate row.
func (e *certificateEditor) removeRow(id string) {
	for i := range e.rows {
		if e.rows[i].ID == id {
			e.rows = slices.Delete(e.rows, i, i+1)
			e.dirty = true
			return
		}
	}
}

// removeServerRow drops a server certificate row.
func (e *certificateEditor) removeServerRow(id string) {
	for i := range e.serverRows {
		if e.serverRows[i].ID == id {
			e.serverRows = slices.Delete(e.serverRows, i, i+1)
			e.dirty = true
			return
		}
	}
}

// addRow adds an empty client certificate row, open for its host.
func (e *certificateEditor) addRow() {
	id := uuid.NewString()
	e.rows = append(e.rows, certificateRow{ID: id, Format: certs.FormatPEM})
	if e.open == nil {
		e.open = map[string]bool{}
	}
	e.open[id] = true
	e.dirty = true
}

// addServerRow adds an empty server certificate row, open for its host.
func (e *certificateEditor) addServerRow() {
	id := uuid.NewString()
	e.serverRows = append(e.serverRows, serverCertificateRow{ID: id, Format: certs.FormatPEM})
	if e.open == nil {
		e.open = map[string]bool{}
	}
	e.open[id] = true
	e.dirty = true
}

// removeRoot drops the root at index i.
func (e *certificateEditor) removeRoot(i int) {
	if i < 0 || i >= len(e.roots) {
		return
	}
	e.roots = slices.Delete(e.roots, i, i+1)
	e.dirty = true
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
