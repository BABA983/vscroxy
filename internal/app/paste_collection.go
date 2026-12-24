package app

import (
	"cmp"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pasteCollectionPanel(d *importDrafts, tab *ui.Signal[int], preview *ui.Signal[*importPlan]) {
	problem := ui.NewSignal("")
	uikit.Hint(locales.PasteCollectionHint())
	uikit.TextArea(d.collection, locales.PasteCollection()).AutoFocus().Style(style.Font(uikit.FontMono), style.Grow(1), style.MinHeight(0)).OnChange(func() { problem.Set("") })
	ui.Show(func() bool { return problem.Get() != "" }, func() { uikit.ErrorText(problem.Get) })
	uikit.DialogFooter().Children(func() {
		uikit.SecondaryButton(locales.Cancel()).OnClick(func() { d.open.Set(false) })
		uikit.PrimaryButton(locales.Preview()).Disabled(func() bool { return strings.TrimSpace(d.collection.Get()) == "" }).OnClick(func() {
			source := strings.TrimPrefix(d.collection.Peek(), "\ufeff")
			if fields := strings.Fields(source); len(fields) > 0 && (fields[0] == "curl" || fields[0] == "curl.exe") {
				d.curl.Set(source)
				tab.Set(importCommands)
				return
			}
			p, err := readImport([]byte(source), "")
			if err != nil {
				problem.Set(err.Error())
				return
			}
			preview.Set(p)
		})
	})
}

func (a *app) importPreview(t *ui.Theme, d *importDrafts, preview *ui.Signal[*importPlan], tree *transferTree) {
	p := tree.plan
	mode := ui.NewSignal(0)
	section := ui.NewSignal(0)
	count := 0
	for _, c := range p.Collections {
		count += len(c.Requests)
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Tabs(section, locales.ImportReview(), locales.TransferSelect(), locales.TransferCompare())
		ui.Spacer()
		uikit.Badge(p.format, style.Palette.Accent).Label(locales.ImportDetected() + " · " + p.format)
		if count > 0 {
			uikit.Meta(locales.RequestsCount(count))
		}
	})
	skipped := ui.NewMemo(func() int {
		n := 0
		for key, node := range tree.globals {
			_, initial := a.globals[key]
			_, current := a.globalsCurrent[key]
			if (initial || current) && node.checked.Get() {
				n++
			}
		}
		return n
	})
	ui.DynamicOn(tree.root.selected.Get, func(_ int) {
		chosen := tree.selection()
		conflicts := a.importConflicts(chosen, false)
		onlyGlobals := chosen.globals != nil && len(chosen.Collections) == 0 && len(chosen.Environments) == 0
		if len(conflicts) > 0 {
			keep, merge := locales.ImportKeepBoth(), locales.ImportMerge()
			if onlyGlobals {
				keep, merge = locales.ImportSkipExisting(), locales.ImportUpdateExisting()
			} else if skipped.Peek() > 0 {
				keep += " · " + locales.ImportSkipExisting()
			}
			uikit.SegmentedFill(mode, keep, merge).Label(locales.ImportConflicts())
			if !onlyGlobals {
				ui.Show(func() bool { return mode.Get() == 1 }, func() {
					message := locales.PasteCollectionConflict()
					if chosen.preserveLocal || chosen.partial {
						message = locales.BackupMergeHint()
					}
					uikit.Small(message).Style(style.TextColor(style.Palette.Warning))
				})
			}
		}
		ui.Show(func() bool { return section.Get() == 0 }, func() {
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.MaxHeight(3*uikit.HeightRow), style.Shrink(1), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
				warnings := func(lines []string) {
					for _, w := range lines {
						uikit.Small(w).Style(style.TextColor(style.Palette.Warning))
					}
				}
				if len(conflicts) > 0 {
					uikit.BodyStrong(locales.ImportConflicts()).Style(style.TextColor(style.Palette.Warning))
					for _, line := range conflicts {
						uikit.Body(func() string {
							if mode.Get() == 1 {
								before, _, _ := strings.Cut(line, " → ")
								return before
							}
							return line
						}).Style(style.SingleLine(true))
					}
				}
				warnings(p.Warnings)
				if p.globals != nil {
					warnings(p.globals.Warnings)
				}
				for _, e := range p.Environments {
					warnings(e.Warnings)
				}
				for _, c := range p.Collections {
					warnings(c.Warnings)
				}
			})
		})
	})
	ui.Show(func() bool { return section.Get() == 0 }, func() { tree.view(t) }, func() {
		ui.DynamicOn(mode.Get, func(choice int) { a.compareImport(tree, choice == 0).view(t) })
	})
	uikit.DialogFooter().Children(func() {
		uikit.SecondaryButton(locales.Cancel()).OnClick(func() { d.open.Set(false) })
		uikit.SecondaryButton(locales.Back()).OnClick(func() { preview.Set(nil) })
		uikit.PrimaryButton(locales.ImportAction()).Disabled(func() bool {
			selected := tree.root.selected.Get()
			return selected == 0 || selected == skipped.Get() && mode.Get() == 0
		}).OnClick(act(func() { d.open.Set(false); a.applyImport(tree.selection(), mode.Peek() == 0) }))
	})
}

func pasteRequestRow(t *ui.Theme, r request.Request, selected *ui.Signal[bool]) {
	ui.Row().Style(style.Height(uikit.HeightTabs), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		target := redactHistoryURL(r.URL)
		if selected != nil {
			uikit.Checkbox(selected, "").Label(r.Method + " " + target)
		}
		uikit.MethodLabel(cmp.Or(r.Protocol, r.Method))
		uikit.Tip(uikit.Body(target).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1)), target)
	})
}
