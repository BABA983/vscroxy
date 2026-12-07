package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// variableRow is one editable row of a variable scope. Initial is shared and
// exportable; Current is local to this machine. HasInitial and HasCurrent keep
// an explicitly empty value, which a map cannot tell from an absent one.
type variableRow struct {
	Name       string
	Initial    string
	Current    string
	HasInitial bool
	HasCurrent bool
	// Credential marks a Current value that came from a credential slot; it
	// stays local and Persist current skips it.
	Credential bool
	Disabled   bool
	Revealed   bool
}

// variableRowsOf shows a scope's Initial and Current values as one row per
// name, including a Current name that has no Initial row.
func variableRowsOf(initial, current map[string]string, credentials map[string]bool) []variableRow {
	rows := make([]variableRow, 0, len(initial)+len(current))
	for _, name := range slices.Sorted(maps.Keys(initial)) {
		rows = append(rows, variableRow{Name: name, Initial: initial[name], HasInitial: true, Credential: credentials[name]})
	}
	for _, name := range slices.Sorted(maps.Keys(current)) {
		value := current[name]
		if at := slices.IndexFunc(rows, func(r variableRow) bool { return r.Name == name }); at >= 0 {
			rows[at].Current, rows[at].HasCurrent, rows[at].Credential = value, true, rows[at].Credential || credentials[name]
			continue
		}
		rows = append(rows, variableRow{Name: name, Current: value, HasCurrent: true, Credential: credentials[name]})
	}
	slices.SortStableFunc(rows, func(a, b variableRow) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

// folderVariableRows shows one collection's or folder's Initial rows with its
// local Current values, including names that only exist locally.
func (a *app) folderVariableRows(path string) []variableRow {
	var initial []request.Variable
	for _, f := range a.folders {
		if f.Path == path {
			initial = f.Variables
			break
		}
	}
	rows := make([]variableRow, 0, len(initial)+len(a.folderCurrent[path]))
	credentials := a.folderCredentials[path]
	for _, v := range initial {
		name := strings.TrimSpace(v.Name)
		rows = append(rows, variableRow{Name: name, Initial: v.Initial, HasInitial: true, Disabled: v.Disabled, Credential: credentials[name]})
	}
	for _, name := range slices.Sorted(maps.Keys(a.folderCurrent[path])) {
		value := a.folderCurrent[path][name]
		if at := slices.IndexFunc(rows, func(r variableRow) bool { return r.Name == name }); at >= 0 {
			rows[at].Current, rows[at].HasCurrent, rows[at].Credential = value, true, rows[at].Credential || credentials[name]
			continue
		}
		rows = append(rows, variableRow{Name: name, Current: value, HasCurrent: true, Credential: credentials[name]})
	}
	slices.SortStableFunc(rows, func(a, b variableRow) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

type variableTableOptions struct {
	enable bool
	// focus names the row whose Initial value takes the keyboard when the
	// table opens, as Add from the request sidebar asks.
	focus string
	// scope enables Rename and Find All References on this row. It is the
	// scope the table edits, not a guess from the row's effective value.
	scope  variableScope
	reveal string
}

// secret reports whether both values in the row are credentials: a slot the
// vault filled, or a name that conventionally holds one.
func (r variableRow) secret() bool {
	return r.Credential || sensitiveVariable(r.Name)
}

// variableTable edits one scope's rows: name, Initial value, Current value,
// and the actions that persist a Current value as Initial or reset it. It
// reports whether any row changed.
func (a *app) variableTable(rows *[]variableRow, opts variableTableOptions) bool {
	c := ui.Current()
	t := c.Theme()
	changed, remove := false, -1
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(uikit.RadiusControl)).Children(func() {
		ui.Row().Style(s.Height(uikit.HeightRow), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			if opts.enable {
				ui.Box().Style(s.Width(uikit.HeightControl), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0))
			}
			// Keep the padding inside each column so the title's flex base
			// matches the rows' cells.
			ui.Box().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
				uikit.Label(locales.Name()).FillWidth().Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))
			})
			ui.Box().Style(s.Basis(0), s.Grow(2), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
				uikit.Label(locales.Initial()).FillWidth().Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))
			})
			ui.Box().Style(s.Basis(0), s.Grow(2), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
				uikit.Label(locales.Current()).FillWidth().Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))
			})
			// TODO(mygo 1.0): .Width(uikit.HeightRow*4 + t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(uikit.HeightRow*4 + t.Space(uikit.SpaceXS)))
		})
		// The app's thin overlay bar: MyGo's default track is a square block
		// that covered the row actions at the table's end.
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).ScrollbarStyle(uikit.OverlayScrollbar(t)).
			ScrollbarInsets(s.Pad(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceXS), 0)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i := range *rows {
				r := &(*rows)[i]
				row := ui.Row().Key(i).Style(s.Height(uikit.HeightRow), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
				row.Children(func() {
					// A row's actions are about the row under the pointer or
					// the keyboard, not about every row at once. The secret
					// eye and a reset that reports an override stay visible;
					// the rest keep their space at zero opacity, so the
					// columns never move between rows.
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					showActions := row.Hovered() || row.FocusWithin()
					if opts.enable {
						ui.Box().Style(s.Width(uikit.HeightControl), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
							enabled := !r.Disabled
							if uikit.Tip(uikit.Checkbox(&enabled, "").Label(locales.EnableVariable(i+1)), locales.UncheckedRowsStayHereAnd()).Changed() {
								r.Disabled, changed = !enabled, true
							}
						})
					}
					ui.Box().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
						if opts.reveal != "" && r.Name == opts.reveal {
							// TODO(mygo 1.0): .Background(uikit.Colors(t).MutedHover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(uikit.Colors(t).MutedHover))
						}
						field := requestGridInput(&r.Name, "name", locales.VariableName(i+1))
						cellBorder(t, field, field, false, false)
						// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
						if field.Changed() {
							changed = true
						}
						if opts.scope.valid() && r.Name != "" {
							// Overlay the symbol actions at the cell's right edge:
							// the input keeps the column width the heading measures.
							symbols := ui.Row().Style(s.Position(s.Absolute), s.Right(2), s.Top(0), s.Bottom(0), s.Align(s.Center))
							symbols.Children(func() {
								target := variableTarget{Name: r.Name, Scope: opts.scope}
								if uikit.RowIconButton(locales.FindAllReferencesForVariable(r.Name), locales.FindAllReferences(), searchIcon).Clicked() {
									a.openVariableReferences(target)
								}
								if uikit.RowIconButton(locales.RenameVariableNamed(r.Name), locales.RenameVariable(), lucide.Pencil()).Clicked() {
									a.openVariableRename(target)
								}
							})
							if !showActions {
								// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
								symbols.Style(ui.LiveOpacity(0))
							}
						}
					})
					secret := r.secret()
					ui.Box().Style(s.Basis(0), s.Grow(2), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
						field := requestGridInput(&r.Initial, locales.SharedValue(), locales.VariableInitialValue(i+1))
						if opts.focus != "" && r.Name == opts.focus {
							field.AutoFocus()
						}
						if secret && !r.Revealed {
							field.Password()
						}
						cellBorder(t, field, field, secret && !r.Revealed, secret && r.Revealed)
						// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
						if field.Changed() {
							r.HasInitial, changed = true, true
						}
					})
					ui.Box().Style(s.Basis(0), s.Grow(2), s.MinWidth(0), s.Height(s.Fill), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
						field := requestGridInput(&r.Current, locales.UseInitial(), locales.VariableCurrentValue(i+1))
						if secret && !r.Revealed {
							field.Password()
						}
						cellBorder(t, field, field, secret && !r.Revealed, secret && r.Revealed)
						// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
						if field.Changed() {
							r.HasCurrent, changed = true, true
						}
					})
					// Four 20-point actions with a standard 4-point gap, and the
					// Remove icon 8 points inside the column's edge on every row.
					// TODO(mygo 1.0): .Width(uikit.HeightRow*4 + t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(uikit.HeightRow*4+t.Space(uikit.SpaceXS)), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						if secret {
							if uikit.RowIconButton(locales.RevealVariable(i+1), locales.RevealOrHideBothValues(), eyeIcon).Clicked() {
								r.Revealed = !r.Revealed
							}
						} else {
							// Keep the action column's geometry steady when a
							// row has no secret to reveal.
							ui.Box().Size(uikit.HeightRowAction, uikit.HeightRowAction)
						}
						blocked := r.Credential || sensitiveVariable(r.Name)
						persistTooltip := locales.PersistCurrentAsInitialWrites()
						if blocked {
							persistTooltip = locales.SensitiveValuesStayLocalEdit()
						}
						persist := ui.Row().Disabled(!r.HasCurrent || r.Current == "" || blocked)
						persist.Children(func() {
							if uikit.RowIconButton(locales.PersistCurrentValue(i+1), persistTooltip, persistIcon).Clicked() {
								r.Initial, r.HasInitial, changed = r.Current, true, true
							}
						})
						if !showActions {
							// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
							persist.Style(ui.LiveOpacity(0))
						}
						showReset := r.HasCurrent && (!r.HasInitial || r.Current != r.Initial)
						reset := ui.Row().Disabled(!r.HasCurrent)
						reset.Children(func() {
							if uikit.RowIconButton(locales.ResetCurrentValue(i+1), locales.ResetCurrentUseTheInitial(), resetIcon).Clicked() {
								if !r.HasInitial && r.Initial == "" {
									remove = i // nothing shared remains, so the local-only row goes
								} else {
									r.Current, r.HasCurrent, changed = "", false, true
								}
							}
						})
						if !showReset && !showActions {
							// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
							reset.Style(ui.LiveOpacity(0))
						}
						// The action column ends at the table's edge, so keep
						// its focus ring inside the button instead of clipping
						// it against the table border.
						removeButton := uikit.RowIconButton(locales.RemoveVariableIndex(i+1), locales.RemoveVariable(), closeIcon).FocusRingOffset(-2)
						if removeButton.Clicked() {
							remove = i
						}
						if !showActions {
							removeButton.Style(ui.LiveOpacity(0))
						}
					})
				})
			}
			if remove >= 0 {
				*rows = slices.Delete(*rows, remove, remove+1)
				changed = true
			}
			ui.Row().Disabled(a.envsProblem != "").Children(func() {
				// The add row sits on the scroll's bottom edge; keep the
				// focus ring inside it instead of clipping it against the
				// table border.
				if uikit.ToolbarButton(locales.AddVariable(), locales.AddVariable(), false).FocusRingOffset(-2).Children(func() {
					ui.Icon(plusIcon).Size(uikit.IconInline, uikit.IconInline)
					uikit.Body(locales.AddVariable())
				}).Clicked() {
					*rows = append(*rows, variableRow{})
					changed = true
				}
			})
		})
	})
	return changed
}

// variableRowActions offers both symbol actions on a resolved Variables panel
// row. The target comes from the source the panel already resolved.
func (a *app) variableRowActions(target variableTarget, name string) {
	if name == "" {
		return
	}
	if uikit.RowIconButton(locales.FindAllReferencesForVariable(name), locales.FindAllReferences(), searchIcon).Clicked() {
		a.openVariableReferences(target)
	}
	if target.Defined && uikit.RowIconButton(locales.RenameVariableNamed(name), locales.RenameVariable(), lucide.Pencil()).Clicked() {
		a.openVariableRename(target)
	}
}

// persistAllCurrent copies non-sensitive Current values into Initial values.
// Credential slots and credential-like names stay local; the counts say what
// happened so the dialog can report skipped values.
func persistAllCurrent(rows []variableRow) (persisted, skipped int) {
	for i := range rows {
		if !rows[i].HasCurrent || rows[i].Current == "" {
			continue
		}
		if rows[i].secret() {
			skipped++
			continue
		}
		rows[i].Initial, rows[i].HasInitial = rows[i].Current, true
		persisted++
	}
	return persisted, skipped
}

// resetAllCurrent drops every local override, so Initial values apply again.
func resetAllCurrent(rows []variableRow) {
	for i := range rows {
		rows[i].Current, rows[i].HasCurrent = "", false
	}
}

func anyCurrent(rows []variableRow) bool {
	return slices.ContainsFunc(rows, func(r variableRow) bool { return r.HasCurrent })
}

// variablesOf splits edited rows into the Initial values a shared file or an
// export carries and the local Current values. A row with a name and no
// Current value is an Initial row, even when its value is empty; a row with
// only a Current value stays local until the reader persists it. It reports a
// bad name.
func variablesOf(rows []variableRow) (initial, current map[string]string, credentials map[string]bool, err error) {
	initial, current = map[string]string{}, map[string]string{}
	credentials = map[string]bool{}
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" && !r.HasInitial && !r.HasCurrent && r.Initial == "" && r.Current == "" {
			continue
		}
		if name == "" || strings.ContainsAny(name, "{}") {
			return nil, nil, nil, fmt.Errorf("variable names must be nonempty and contain no braces")
		}
		if seen[name] {
			return nil, nil, nil, fmt.Errorf("variable names must be unique")
		}
		seen[name] = true
		if r.HasInitial || !r.HasCurrent || r.Initial != "" {
			initial[name] = r.Initial
		}
		if r.Credential {
			credentials[name] = true
		}
		if r.HasCurrent {
			current[name] = r.Current
		}
	}
	if len(credentials) == 0 {
		credentials = nil
	}
	return initial, current, credentials, nil
}
