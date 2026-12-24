package app

// Scenarios are groups of rules switched together, at most one at a time.
// Rules lists them; the footer's chip switches them.

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// scenarioUI is what the dialogs about scenarios hold.
type scenarioUI struct {
	choice, name       string // the scenario a dialog is about, and its name as typed
	renaming, deleting bool

	// The dialog that makes a scenario of rules in none: its name, and the
	// rules it takes, by index.
	saving  bool
	newName string
	take    map[int]bool
}

// scenarioNames are the scenarios the rules name, in the order they first
// appear.
func (a *app) scenarioNames() []string {
	var names []string
	for _, r := range a.rules {
		if r.Scenario != "" && !slices.Contains(names, r.Scenario) {
			names = append(names, r.Scenario)
		}
	}
	return names
}

// scenarioActive reports whether name is the scenario switched on.
func (a *app) scenarioActive(name string) bool {
	return capture.ActiveScenario(a.rules) == name
}

// scenarioRuleCount counts the rules in scenario name.
func (a *app) scenarioRuleCount(name string) int {
	n := 0
	for _, r := range a.rules {
		if r.Scenario == name {
			n++
		}
	}
	return n
}

// ruleKey identifies a rule by what it does, so a list row is made again when
// the rule it shows changed, and kept when only its switch flipped.
func ruleKey(r capture.Rule) string {
	r.Disabled, r.ScenarioActive = false, false
	var network capture.Throttle
	if r.Network != nil {
		network, r.Network = *r.Network, nil
	}
	return fmt.Sprintf("%+v %+v", r, network)
}

// ruleDisabled reports whether rule i is switched off; an index past the
// rules, as one a binding still holds after the rules shrank, counts as off.
func (a *app) ruleDisabled(i int) bool {
	return i < 0 || i >= len(a.rules) || a.rules[i].Disabled
}

// ruleCheckbox enables or disables rule i, following the rule as the model
// changes.
func (a *app) ruleCheckbox(i int) ui.Element {
	on := ui.NewSignal(!a.ruleDisabled(i))
	ui.Watch(derive(func() bool { return !a.ruleDisabled(i) }).Get, func(v, _ bool) { on.Set(v) })
	return uikit.Checkbox(on, "").Label(locales.EnableRule(i + 1)).OnChange(act(func() { a.switchRule(i, on.Peek()) }))
}

// scenarioSwitch is the switch that switches scenario name on, or off when
// switched off again, following the active scenario as the model changes.
func (a *app) scenarioSwitch(name, label string) ui.Element {
	on := ui.NewSignal(a.scenarioActive(name))
	ui.Watch(derive(func() bool { return a.scenarioActive(name) }).Get, func(v, _ bool) { on.Set(v) })
	return uikit.Switch(on).Label(label).OnChange(act(func() {
		if on.Peek() {
			a.selectRuleScenario(name)
			return
		}
		a.selectRuleScenario("")
	}))
}

// changeScenario saves the rules with change applied to those in name.
func (a *app) changeScenario(name string, change func(r *capture.Rule) bool) bool {
	return a.changeScenarioWithDrop(name, change, nil)
}

// changeScenarioWithDrop applies the scenario change and keeps cleanup with
// the undo element, when the operation owns files that undo must restore.
func (a *app) changeScenarioWithDrop(name string, change func(r *capture.Rule) bool, drop func()) bool {
	var next []capture.Rule
	for _, r := range a.rules {
		if r.Scenario != name || change(&r) {
			next = append(next, r)
		}
	}
	if !a.applyRuleChangesWithDrop(next, drop) {
		a.fail(locales.Scenario(), errors.New(a.ruleUI.problem))
		return false
	}
	// The rule being edited may have moved or gone; show it again from disk.
	a.ruleUI.open = false
	return true
}

func (a *app) renameScenario(old, name string) error {
	if name == old {
		return nil
	}
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New(locales.EnterAScenarioNameWithout())
	}
	if slices.Contains(a.scenarioNames(), name) {
		return errors.New(locales.ScenarioExists(name))
	}
	if !a.changeScenario(old, func(r *capture.Rule) bool { r.Scenario = name; return true }) {
		return errors.New(a.ruleUI.problem)
	}
	return nil
}

// deleteScenario removes its rules. The mock files only they read wait for
// the undo element to be dropped: undoing the deletion must find them again.
func (a *app) deleteScenario(name string) {
	var gone []capture.Rule
	var stale []capture.Rule
	for _, r := range a.rules {
		if r.Scenario != name {
			continue
		}
		gone = append(gone, r)
		if r.Type == capture.RuleMapLocal && filepath.Dir(r.Target) == a.mocksDir() &&
			!slices.ContainsFunc(a.rules, func(o capture.Rule) bool {
				return o.Scenario != name && o.Target == r.Target
			}) {
			stale = append(stale, r)
		}
	}
	dropped := false
	drop := func() {
		if !dropped {
			dropped = true
			removeMocks(stale)
		}
	}
	if !a.changeScenarioWithDrop(name, func(*capture.Rule) bool { return false }, drop) {
		return
	}
	a.done(locales.ScenarioDeleted(name, len(gone)))
}

// ruleGroupHeader is a scenario's line above its rules: its name, how many
// rules it holds, its menu and its switch. The rules in no scenario have the
// name and the count alone.
func (a *app) ruleGroupHeader(t *ui.Theme, name string) {
	e := &a.ruleUI
	ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightBar), style.PaddingEnd(t.Space(uikit.SpaceM)),
		style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Background(uikit.P.Background)).Children(func() {
		title := cmp.Or(name, locales.RuleAlways())
		folded := derive(func() bool { return a.groupFolded(name) })
		uikit.RowButton(title).Expanded(func() bool { return !folded.Get() }).
			Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Padding(0, t.Space(uikit.SpaceS))).
			OnClick(act(func() {
				if e.folded == nil {
					e.folded = map[string]bool{}
				}
				e.folded[name] = !folded.Peek()
			})).Children(func() {
			ui.DynamicOn(folded.Get, func(folded bool) {
				icon := chevronIcon
				if folded {
					icon = statusMoreIcon
				}
				uikit.Glyph(icon).Style(style.NoShrink(true))
			})
			uikit.BodyStrong(title).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
			uikit.Meta(derive(func() string { return locales.RulesCount(a.scenarioRuleCount(name)) }).Get).Style(style.SingleLine(true), style.NoShrink(true))
		})
		if name == "" {
			return
		}
		uikit.MoreMenu(locales.ScenarioActions(), func(m *ui.Menu) {
			actionMenu(m, []action{
				do("scenarios.rename", locales.ScenarioRename()+"…", func() { a.scenarioUI.choice, a.scenarioUI.name, a.scenarioUI.renaming = name, name, true }).in("edit"),
				do("scenarios.rebuild", locales.RebuildFromExamples(), func() { a.scenarioFromExamples(name) }).
					when(a.examplesUnder(name), locales.OnlyAScenarioNamedFor()).in("edit"),
				do("scenarios.ungroup", locales.UngroupRules(), func() {
					a.changeScenario(name, func(r *capture.Rule) bool { r.Scenario, r.ScenarioActive = "", false; return true })
				}).in("edit"),
				do("scenarios.delete", locales.DeleteWithItsRules(), func() { a.scenarioUI.choice, a.scenarioUI.deleting = name, true }).in("danger"),
			})
		})
		a.scenarioSwitch(name, locales.ScenarioActiveNamed(name))
	})
}

// scenarioDialogs ask for a scenario's new name, and before deleting one.
func (a *app) scenarioDialogs(t *ui.Theme) {
	s := &a.scenarioUI
	uikit.ConfirmDialog(bindField(&s.deleting), func() uikit.ConfirmOptions {
		return uikit.ConfirmOptions{
			Title:         locales.DeleteScenarioTitle(),
			Message:       locales.DeleteScenarioMessage(),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.Delete(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				s.deleting = false
				a.deleteScenario(s.choice)
			}),
		}
	})
	open := bindField(&s.renaming)
	uikit.Modal(open, locales.ScenarioRename(), func() {
		problem := ui.NewSignal("")
		save := act(func() {
			problem.Set("")
			if err := a.renameScenario(s.choice, strings.TrimSpace(s.name)); err != nil {
				problem.Set(err.Error())
				return
			}
			s.renaming = false
		})
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(locales.ScenarioRename())
			uikit.FormRow(locales.ScenarioName(), "", problem.Get, func() {
				in := uikit.Input(bindField(&s.name))
				in.Label(locales.ScenarioName()).Style(style.Width(style.Fill))
				in.OnSubmit(save)
				in.AutoFocus()
			})
			uikit.DialogFooter().Children(func() {
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).OnClick(save)
			})
		})
	})
}

// looseRules are the indexes of the rules that act in no scenario and could
// be in one.
func (a *app) looseRules() []int {
	var out []int
	for i, r := range a.rules {
		if r.Scenario == "" && !r.Disabled && capture.ScenarioRule(r.Type) {
			out = append(out, i)
		}
	}
	return out
}

// scenarioChip says which scenario is on, or how many rules act without one,
// and switches between them. It stays while a scenario is off, so that one
// click switches it on again.
func (a *app) scenarioChip() (footerChip, bool) {
	loose, names, active := len(a.looseRules()), a.scenarioNames(), capture.ActiveScenario(a.rules)
	if loose == 0 && len(names) == 0 {
		return footerChip{}, false
	}
	choose := func(name string) func() {
		return act(func() {
			a.selectRuleScenario(name)
			if a.ruleUI.problem != "" && name == "" {
				a.warn(locales.CouldNotDisableScenario(a.ruleUI.problem))
			} else if a.ruleUI.problem != "" {
				a.fail(locales.Scenario(), errors.New(a.ruleUI.problem))
			}
		})
	}
	chip := footerChip{id: "scenario", label: locales.ScenarioLabel(active), openLabel: locales.SwitchScenario(), tip: locales.SwitchScenario(), icon: layersIcon, open: a.openRules}
	if active != "" {
		chip.off = choose("")
	} else if chip.label = locales.RulesActing(loose); loose == 0 {
		chip.label = locales.NoScenario()
	}
	chip.menu = func(m *ui.Menu) {
		// The chip stays while its label does, so read the rules as they are.
		loose, names, active := len(a.looseRules()), a.scenarioNames(), capture.ActiveScenario(a.rules)
		if len(names) > 0 {
			m.Item(locales.NoScenario()).Radio(active == "").OnClick(choose(""))
			for _, name := range names {
				m.Item(name).Radio(active == name).OnClick(choose(name))
			}
			m.Separator()
		}
		if active == "" && loose > 0 {
			m.Item(locales.ScenarioSave()).Icon(menuIcon(layersIcon)).OnClick(act(a.openScenarioSave))
		}
		m.Item(locales.ManageRules()).Icon(menuIcon(rulesIcon)).OnClick(act(a.openRules))
	}
	return chip, true
}

func (a *app) openScenarioSave() {
	s := &a.scenarioUI
	s.saving, s.newName, s.take = true, "", map[int]bool{}
	for _, i := range a.looseRules() {
		s.take[i] = true
	}
}

// saveScenario moves the chosen rules into a new scenario and switches it on.
func (a *app) saveScenario() error {
	s := &a.scenarioUI
	name := strings.TrimSpace(s.newName)
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New(locales.EnterAScenarioNameWithout())
	}
	if slices.Contains(a.scenarioNames(), name) {
		return errors.New(locales.ScenarioExists(name))
	}
	next := slices.Clone(a.rules)
	for _, i := range a.looseRules() {
		if s.take[i] {
			next[i].Scenario = name
		}
	}
	next, err := capture.SelectScenario(next, name)
	if err != nil {
		return err
	}
	if !a.applyRuleChanges(next) {
		return errors.New(a.ruleUI.problem)
	}
	// An open rule editor may hold one of the rules as it was.
	a.ruleUI.open = false
	s.saving = false
	return nil
}

func (a *app) scenarioSaveModal(t *ui.Theme) {
	open := bindField(&a.scenarioUI.saving)
	uikit.Modal(open, locales.ScenarioSaveTitle(), func() {
		s := &a.scenarioUI
		name, problem, chosen := bindField(&s.newName), ui.NewSignal(""), ui.NewSignal(len(s.take))
		save := act(func() {
			problem.Set("")
			if err := a.saveScenario(); err != nil {
				problem.Set(err.Error())
			}
		})
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ScenarioSaveTitle())
			uikit.FormRow(locales.ScenarioName(), "", problem.Get, func() {
				in := uikit.Input(name)
				in.Label(locales.ScenarioName()).Placeholder(locales.ScenarioSaveHint()).Style(style.Width(style.Fill))
				in.OnSubmit(func() {
					if chosen.Peek() > 0 {
						save()
					}
				})
				in.AutoFocus()
			})
			uikit.FormRow(locales.Rules(), "", "", func() {
				ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.Width(style.Fill), style.MaxHeight(280), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					for _, i := range a.looseRules() {
						r := a.rules[i]
						take := ui.NewSignal(s.take[i])
						uikit.Tip(uikit.Checkbox(take, a.ruleName(r)).OnChange(func() {
							s.take[i] = take.Peek()
							n := 0
							for _, on := range s.take {
								if on {
									n++
								}
							}
							chosen.Set(n)
						}), ruleLabel(r.Type)+" · "+ruleSummary(r))
					}
				})
			})
			uikit.DialogFooter().Children(func() {
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" || chosen.Get() == 0 }).OnClick(save)
			})
		})
	})
}
