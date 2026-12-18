package app

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	exportCollection = iota
	exportCurrentRequest
	exportEnvironment
	exportGlobals
	exportBatch
)

type exportSelection struct {
	source int
	name   string
	http   bool
}

func (a *app) exportCenterModal(t *ui.Theme) {
	open := bindField(&a.exportCenterOpen)
	uikit.Modal(open, locales.ExportCenter(), func() {
		collections, environments := a.collectionNames(), a.envNames()
		choice := func(names []string, preferred string) *ui.Signal[string] {
			if len(names) == 0 {
				return ui.NewSignal("")
			}
			if !slices.Contains(names, preferred) {
				preferred = names[0]
			}
			return ui.NewSignal(preferred)
		}
		root := ""
		if a.requestDocument != nil {
			root = collectionRoot(a.composeCollection)
		}
		collection, env := choice(collections, root), choice(environments, a.activeEnv)
		tab, format := ui.NewSignal(exportCollection), ui.NewSignal(0)
		selection := func() exportSelection {
			s := exportSelection{source: tab.Get()}
			switch s.source {
			case exportCollection:
				s.name, s.http = collection.Get(), format.Get() == 1
			case exportEnvironment:
				s.name = env.Get()
			}
			return s
		}
		var tree *transferTree
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ExportCenter())
			uikit.Tabs(tab, locales.ExportCenter(), locales.Collection(), locales.ExportCenterRequest(), locales.Environment(), locales.Globals(), locales.BatchTransfer())
			ui.Show(func() bool { return tab.Get() == exportBatch }, func() {
				if tree == nil {
					tree = newTransferTree(a.libraryPlan())
				}
				ui.Column().Style(style.Height(18*uikit.HeightRow), style.MinHeight(0), style.Shrink(1), style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
					a.batchExportPanel(t, open, tree)
				})
			}, func() {
				ui.Column().Style(style.MinHeight(5*uikit.HeightRow), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					ui.DynamicOn(tab.Get, func(source int) {
						switch source {
						case exportCollection:
							if len(collections) > 0 {
								uikit.Select(collection, collections).Label(locales.Collection()).Style(style.Width(style.Fill))
								uikit.SegmentedFill(format, locales.ExportCenterPostman(), locales.ExportCenterHTTP()).Label(locales.Format())
							}
						case exportCurrentRequest:
							uikit.BodyStrong(locales.ExportCenterHTTP())
						case exportEnvironment:
							if len(environments) > 0 {
								uikit.Select(env, environments).Label(locales.Environment()).Style(style.Width(style.Fill))
							}
						case exportGlobals:
							uikit.BodyStrong(locales.Globals())
						}
					})
					uikit.Body(func() string { summary, _ := a.exportScope(selection()); return summary }).Style(style.SingleLine(true))
				})
				uikit.Hint(locales.ExportCenterHint())
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
					uikit.PrimaryButton(locales.ExportCenterReview()).Disabled(func() bool {
						_, review := a.exportScope(selection())
						return review == nil
					}).OnClick(act(func() {
						if _, review := a.exportScope(selection()); review != nil {
							review()
							if a.exportUI.open {
								open.Set(false)
							}
						}
					}))
				})
			})
		})
	})
}

func (a *app) batchExportPanel(t *ui.Theme, open *ui.Signal[bool], tree *transferTree) {
	format := ui.NewSignal(0)
	uikit.SegmentedFill(format, locales.ShareZip(), locales.LibraryBackup()).Label(locales.Format())
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() { tree.view(t) })
	ui.DynamicOn(format.Get, func(mode int) {
		consent := ui.NewSignal(false)
		encrypt := ui.NewSignal(true)
		password, confirm := ui.NewSignal(""), ui.NewSignal("")
		label := locales.ExportCenterReview()
		if mode == 1 {
			label = locales.SaveBackup()
			uikit.Hint(locales.BackupHint())
			uikit.Checkbox(encrypt, locales.BackupEncrypt()).OnChange(func() {
				consent.Set(false)
				password.Set("")
				confirm.Set("")
			})
			ui.Show(encrypt.Get, func() {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(password).Password(true).Placeholder(locales.BackupPassword()).Label(locales.BackupPassword()).Style(style.Grow(1), style.MinWidth(0))
					uikit.Input(confirm).Password(true).Placeholder(locales.BackupConfirm()).Label(locales.BackupConfirm()).Style(style.Grow(1), style.MinWidth(0))
				})
				ui.Show(func() bool { return confirm.Get() != "" && password.Get() != confirm.Get() }, func() {
					uikit.ErrorText(locales.BackupMismatch())
				}, func() { uikit.Hint(locales.BackupPasswordHint()) })
			}, func() { uikit.Checkbox(consent, locales.BackupConsent()) })
		} else {
			uikit.Hint(locales.ShareZipHint())
		}
		uikit.DialogFooter().Children(func() {
			uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
			uikit.PrimaryButton(label).Disabled(func() bool {
				if tree.root.selected.Get() == 0 {
					return true
				}
				if mode == 0 {
					return false
				}
				if !encrypt.Get() {
					return !consent.Get()
				}
				return utf8.RuneCountInString(strings.TrimSpace(password.Get())) < 12 || password.Get() != confirm.Get()
			}).OnClick(act(func() {
				p := tree.selection()
				if mode == 1 {
					data, err := p.backupData()
					if err != nil {
						a.fail(label, err)
						return
					}
					secret := password.Peek()
					locked := encrypt.Peek()
					go guarded(func() {
						name := "request-library.json"
						if locked {
							name = "request-library.backup"
							data, err = sealBackup(data, secret)
							if err != nil {
								a.fail(label, err)
								return
							}
						}
						if len(data) > transferBytes {
							a.fail(label, errors.New(locales.BackupTooLarge()))
							return
						}
						a.saveTransfer(label, name, data)
					})
				} else {
					files, notes, err := p.shareFiles()
					if err != nil {
						a.fail(label, err)
						return
					}
					a.exportUI = exportReview{open: true, title: locales.ShareZip(), file: "postman.zip", archive: files, warnings: notes, options: safeExportOptions()}
				}
				open.Set(false)
			}))
		})
	})
}

// A nil review explains an unavailable scope without starting an export.
func (a *app) exportScope(s exportSelection) (string, func()) {
	switch s.source {
	case exportCollection:
		if s.name == "" {
			return locales.ExportCenterNoCollection(), nil
		}
		count := 0
		for i := range a.requests {
			r := &a.requests[i]
			if r.Protocol == "" && collectionRoot(r.Collection) == s.name && (!s.http || strings.TrimSpace(r.URL) != "") {
				count++
			}
		}
		if count == 0 {
			return locales.ExportCenterNoRequests(), nil
		}
		if s.http {
			return locales.ExportCenterRequests(count), func() { a.exportHTTPCollection(s.name) }
		}
		return locales.ExportCenterRequests(count), func() { a.exportPostman(s.name) }
	case exportCurrentRequest:
		d := a.requestDocument
		if d == nil || (a.page != pageRequest && a.page != pageLive) || d.protocol != "" || strings.TrimSpace(d.composeURL) == "" {
			return locales.ExportCenterNoRequest(), nil
		}
		return cmpOr(d.composeName, locales.UntitledRequest()), func() { a.exportHTTPDocument(d) }
	case exportEnvironment:
		for _, env := range a.envs {
			if env.Name == s.name {
				return a.exportInitialValues(env.Name, env.Vars, false)
			}
		}
		return locales.ExportCenterNoEnvironment(), nil
	case exportGlobals:
		return a.exportInitialValues("globals", a.globals, true)
	}
	return "", nil
}

func (a *app) exportInitialValues(name string, initial map[string]string, globals bool) (string, func()) {
	if len(initial) == 0 {
		return locales.ExportCenterNoVariables(), nil
	}
	return locales.ExportCenterVariables(len(initial)), func() {
		a.reviewVariables(name, initial, globals)
	}
}
