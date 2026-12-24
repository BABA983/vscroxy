package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const (
	importLocal = iota
	importCommands
	importCollectionText
	importRemote
	importFolder // Direct command: open the picker on the local tab.
)

func (a *app) openImportCenter() { a.openImportSource(importLocal) }

func (a *app) openImportSource(source int) {
	a.importOpen, a.importSource = true, source
}

// Drafts live for one opening of the center, not one visit to a tab.
type importDrafts struct {
	open                  *ui.Signal[bool]
	local                 *ui.Signal[*localImport]
	trees                 [importFolder]*transferTree
	curl, collection, url *ui.Signal[string]
	selectionSource       string
	selected              []*ui.Signal[bool]
}

func (a *app) importCenterModal(t *ui.Theme) {
	open := bindField(&a.importOpen)
	uikit.Modal(open, locales.ImportCenter(), func() {
		d := &importDrafts{
			open: open, local: ui.NewSignal[*localImport](nil),
			curl: ui.NewSignal(""), collection: ui.NewSignal(""), url: ui.NewSignal(""),
		}
		var previews [importFolder]*ui.Signal[*importPlan]
		for i := range previews {
			previews[i] = ui.NewSignal[*importPlan](nil)
		}
		initial := a.importSource
		if initial == importFolder {
			initial = importLocal
			a.chooseImport(true, func(item localImport) { d.local.Set(&item) })
		}
		tab := ui.NewSignal(initial)
		uikit.DialogColumn(uikit.DialogMedium).Style(style.Height(22 * uikit.HeightRow)).Children(func() {
			uikit.DialogTitle(locales.ImportCenter())
			uikit.Tabs(tab, locales.ImportCenter(), locales.ImportLocal(), locales.ImportCurl2(), locales.PasteCollectionText(), locales.ImportFromUrl2())
			ui.DynamicOn(tab.Get, func(source int) {
				preview := previews[source]
				ui.DynamicOn(preview.Get, func(p *importPlan) {
					if p != nil {
						if d.trees[source] == nil || d.trees[source].plan != p {
							d.trees[source] = newTransferTree(p)
						}
						a.importPreview(t, d, preview, d.trees[source])
						return
					}
					switch source {
					case importLocal:
						a.localImportPanel(t, d, preview)
					case importCommands:
						a.curlImportPanel(t, d)
					case importCollectionText:
						pasteCollectionPanel(d, tab, preview)
					case importRemote:
						a.urlImportPanel(t, d, preview)
					}
				})
			})
		})
	})
}

func (a *app) localImportPanel(t *ui.Theme, d *importDrafts, preview *ui.Signal[*importPlan]) {
	busy, problem := ui.NewSignal(false), ui.NewSignal("")
	password := ui.NewSignal("")
	locked := ui.NewSignal(false)
	needsPassword := func() bool {
		item := d.local.Get()
		return locked.Get() || item != nil && !item.folder && slices.ContainsFunc(item.paths, func(path string) bool {
			return strings.EqualFold(filepath.Ext(path), ".backup")
		})
	}
	load := a.previewLoader(locales.ImportLocal(), busy, problem, preview, locked)
	row := func(folder bool, icon *ui.SVG, title, detail, button string) {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(t.Space(uikit.SpaceXL)),
			style.Radius(uikit.RadiusCard), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(uikit.P.Border)).Children(func() {
			ui.Icon(icon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(uikit.P.MutedForeground))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
				uikit.BodyStrong(title)
				uikit.Hint(detail)
				ui.DynamicOn(d.local.Get, func(item *localImport) {
					if item != nil && item.folder == folder {
						names := make([]string, len(item.paths))
						for i, path := range item.paths {
							names[i] = filepath.Base(path)
						}
						uikit.Tip(uikit.BodyStrong(strings.Join(names, " · ")).Style(style.SingleLine(true), style.TextColor(uikit.P.Success)), strings.Join(item.paths, "\n"))
					}
				})
			})
			uikit.SecondaryButton(button).Disabled(busy.Get).Style(style.NoShrink(true)).OnClick(func() {
				a.chooseImport(folder, func(item localImport) { locked.Set(false); password.Set(""); problem.Set(""); d.local.Set(&item) })
			})
		})
	}
	uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
		uikit.Hint(locales.ImportLocalHint())
		row(false, lucide.FileUp(), locales.ImportFileTitle(), locales.ImportFileDetail(), locales.ChooseFile())
		ui.Show(needsPassword, func() {
			uikit.BodyStrong(locales.BackupPassword())
			uikit.Input(password).Password(true).Placeholder(locales.BackupPassword()).AutoFocus().OnChange(func() { problem.Set("") }).Label(locales.BackupPassword()).Style(style.Width(style.Fill))
			uikit.Hint(locales.BackupUnlock())
		})
		ui.Show(func() bool { return problem.Get() != "" }, func() { uikit.ErrorText(problem.Get) })
		row(true, lucide.FolderOpen(), locales.ImportFolderTitle(), locales.ImportFolderDetail(), locales.ImportChooseFolder())
	})
	uikit.DialogFooter().Children(func() {
		uikit.SecondaryButton(locales.Cancel()).OnClick(func() { d.open.Set(false) })
		uikit.PrimaryButtonBusy(locales.Preview(), busy.Get).Disabled(func() bool { return busy.Get() || d.local.Get() == nil || needsPassword() && password.Get() == "" }).OnClick(func() {
			item := d.local.Peek()
			secret := password.Peek()
			load(func(ctx context.Context) (*importPlan, error) {
				if item.folder {
					return readCollectionDir(ctx, item.paths[0])
				}
				return readLocalImports(ctx, item.paths, secret)
			})
		})
	})
}

func (a *app) previewLoader(title string, busy *ui.Signal[bool], problem *ui.Signal[string], preview *ui.Signal[*importPlan], locked *ui.Signal[bool]) func(func(context.Context) (*importPlan, error)) {
	var run *progressRun
	ui.OnCleanup(func() {
		if run != nil {
			a.cancelProgress(run.id)
			run = nil
		}
	})
	return func(load func(context.Context) (*importPlan, error)) {
		busy.Set(true)
		problem.Set("")
		var plan *importPlan
		var err error
		run = a.withProgress(progressOptions{
			title:       locales.Preview() + " · " + title,
			location:    progressWindow,
			cancellable: true,
			settle:      func() { busy.Set(false) },
			finish: func() (string, error) {
				if run == nil {
					return "", context.Canceled
				}
				run = nil
				if locked != nil && errors.Is(err, errBackupPassword) {
					locked.Set(true)
					return "", context.Canceled
				}
				if err != nil {
					problem.Set(err.Error())
					// Parser and transport errors can include source text or URLs.
					return "", errors.New(locales.ImportPreviewFailed())
				}
				preview.Set(plan)
				return "", nil
			},
		}, func(ctx context.Context, report func(progressReport)) (string, error) {
			plan, err = load(ctx)
			return "", ctx.Err()
		})
	}
}
