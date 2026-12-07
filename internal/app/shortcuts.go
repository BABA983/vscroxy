package app

import (
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shortcutRow is one command, or one toggle pair sharing a key, with at
// least one keybinding.
type shortcutRow struct {
	ids   []string
	label string
	keys  []shortcut
}

// shortcutSection groups keyed commands under the part of the app they act
// on, in the order the first member appeared in the registry.
type shortcutSection struct {
	title string
	rows  []shortcutRow
}

// shortcutCategory names the part of the app a command id belongs to. The id
// prefix is the registry's stable taxonomy; the group field only orders a
// menu, so it is not used here.
func shortcutCategory(id string) string {
	prefix, _, _ := strings.Cut(id, ".")
	switch prefix {
	case "app", "workbench", "notifications", "environment":
		return locales.App()
	case "capture", "flow":
		return locales.Capture()
	case "collection", "library":
		return locales.Collection()
	case "request", "tabs", "api":
		return locales.Request()
	case "view", "inspector", "outline":
		return locales.View()
	case "edit", "json", "editor":
		return locales.Edit2()
	case "search", "find":
		return locales.Search2()
	case "navigation", "go":
		return locales.Navigation()
	case "problems":
		return locales.Problems()
	case "compare":
		return locales.Compare()
	case "network":
		return locales.Network()
	case "session":
		return locales.Session()
	case "history":
		return locales.History()
	case "settings":
		return locales.Settings()
	case "help":
		return locales.Help()
	default:
		return locales.Tools()
	}
}

// shortcutCommandLabel is the stable name of a command in the shortcut
// reference. Selection-dependent names, such as Delete "GET /projects" from
// the palette, read as the command rather than as the current choice.
func shortcutCommandLabel(id, fallback string) string {
	switch id {
	case "flow.delete":
		return locales.DeleteSelectedRequests()
	case "request.delete":
		return locales.DeleteRequest()
	case "flow.pin":
		return locales.PinUnpinSelected()
	default:
		return fallback
	}
}

// shortcutMergedLabel names commands that share one key as the toggle it is.
func shortcutMergedLabel(ids []string, fallback string) string {
	has := func(id string) bool { return slices.Contains(ids, id) }
	switch {
	case has("capture.start") && has("capture.stop"):
		return locales.StartStopCapture()
	case has("inspector.detach") && has("inspector.dock"):
		return locales.DetachDockInspector()
	default:
		return fallback
	}
}

// shortcutSections lists every keyed registry command once, in the order the
// registry built it. Commands that share a key are one row: Start/Stop
// capture and Detach/Dock inspector are toggle pairs, not two bindings.
func shortcutSections(actions []action) []shortcutSection {
	type owner struct{ section, row int }
	var sections []shortcutSection
	at := make(map[string]int)
	seen := make(map[string]bool)
	byKey := make(map[shortcut]owner)
	for _, x := range actions {
		if seen[x.id] || x.shortcut.key == 0 && x.altShortcut.key == 0 {
			continue
		}
		seen[x.id] = true
		keys := make([]shortcut, 0, 2)
		for _, key := range []shortcut{x.shortcut, x.altShortcut} {
			if key.key != 0 {
				keys = append(keys, key)
			}
		}
		var existing *owner
		for _, key := range keys {
			if o, ok := byKey[key]; ok {
				existing = &o
				break
			}
		}
		if existing == nil {
			title := shortcutCategory(x.id)
			index, ok := at[title]
			if !ok {
				index = len(sections)
				at[title] = index
				sections = append(sections, shortcutSection{title: title})
			}
			sections[index].rows = append(sections[index].rows, shortcutRow{
				ids: []string{x.id}, label: shortcutCommandLabel(x.id, x.label), keys: keys,
			})
			existing = &owner{section: index, row: len(sections[index].rows) - 1}
		} else {
			row := &sections[existing.section].rows[existing.row]
			row.ids = append(row.ids, x.id)
			row.label = shortcutMergedLabel(row.ids, row.label)
			for _, key := range keys {
				if !slices.Contains(row.keys, key) {
					row.keys = append(row.keys, key)
				}
			}
		}
		for _, key := range keys {
			byKey[key] = *existing
		}
	}
	return sections
}

// shortcutsModal lists the commands that have keys, grouped by category. It
// reads the same registry as the palette, the menus and the shortcut
// dispatcher, so a new keybinding appears here without a second table.
func (a *app) shortcutsModal(t *ui.Theme) {
	if !a.shortcutsOpen {
		return
	}
	uikit.Modal(&a.shortcutsOpen, locales.KeyboardShortcuts(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Children(func() {
			uikit.DialogTitle(locales.KeyboardShortcuts())
			uikit.Hint(locales.KeyboardShortcutsHint())
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, section := range shortcutSections(a.actions()) {
					if i > 0 {
						ui.Divider()
					}
					uikit.Meta(section.title)
					for _, row := range section.rows {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightRow), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Label(row.label).Children(func() {
							uikit.Body(row.label).Grow(1).SingleLine()
							for _, key := range row.keys {
								uikit.Kbd(key.keycap())
							}
						})
					}
				}
			})
			uikit.DialogFooter().Children(func() {
				if uikit.PrimaryButton(locales.Close()).Clicked() {
					a.shortcutsOpen = false
				}
			})
		})
	})
}
