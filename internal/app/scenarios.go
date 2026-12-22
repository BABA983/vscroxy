package app

// The Scenarios page of Tools: the groups of rules switched together, at
// most one at a time, with the rules in each.

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// scenarioUI is the scenario the page shows and its name as being edited.
type scenarioUI struct {
	choice, name, nameFor string
	deleting              bool

	// The dialog that makes a scenario of rules in none: its name, and the
	// rules it takes, by index.
	saving  bool
	newName string
	take    map[int]bool
}

// scenarioRuleRow is one rule of the shown scenario: its index in the rules,
// and the key its row is kept by.
type scenarioRuleRow struct {
	index int
	key   string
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

// scenarioRuleRows are the rules of scenario name, keyed so a row is made
// again when its rule changed and kept when only its switch flipped.
func (a *app) scenarioRuleRows(name string) []scenarioRuleRow {
	var rows []scenarioRuleRow
	for i, r := range a.rules {
		if r.Scenario != name {
			continue
		}
		rows = append(rows, scenarioRuleRow{index: i, key: strconv.Itoa(i) + "\x00" + ruleKey(r)})
	}
	return rows
}

// ruleKey identifies a rule by what it does, so a list row is made again when
// the rule it shows changed, and kept when only its switch flipped.
func ruleKey(r capture.Rule) string {
	return strings.Join([]string{r.Scenario, r.Name, string(r.Type), r.Method, r.Match, r.Target}, "\x00")
}

// ruleDisabled reports whether rule i is switched off; an index past the
// rules, as one a binding still holds after the rules shrank, counts as off.
func (a *app) ruleDisabled(i int) bool {
	return i < 0 || i >= len(a.rules) || a.rules[i].Disabled
}

// ruleSwitch is the switch that enables or disables rule i, following the
// rule as the model changes.
func (a *app) ruleSwitch(i int, label string) ui.Element {
	on := ui.NewSignal(!a.ruleDisabled(i))
	ui.Watch(derive(func() bool { return !a.ruleDisabled(i) }).Get, func(v, _ bool) { on.Set(v) })
	return uikit.Switch(on).Label(label).OnChange(act(func() { a.switchRule(i, on.Peek()) }))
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

func (a *app) renameScenario(old, name string) {
	if name == old {
		a.scenarioUI.name = old
		return
	}
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		a.warn(locales.EnterAScenarioNameWithout())
		a.scenarioUI.name = old
		return
	}
	if slices.Contains(a.scenarioNames(), name) {
		a.warn(locales.ScenarioExists(name))
		a.scenarioUI.name = old
		return
	}
	if a.changeScenario(old, func(r *capture.Rule) bool { r.Scenario = name; return true }) {
		a.scenarioUI.choice, a.scenarioUI.nameFor = name, ""
	} else {
		a.scenarioUI.name = old
	}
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
	// The page shows another scenario now, or none.
	a.scenarioUI.choice, a.scenarioUI.nameFor = "", ""
	if names := a.scenarioNames(); len(names) > 0 {
		a.scenarioUI.choice = names[0]
	}
	a.done(locales.ScenarioDeleted(name, len(gone)))
}

func (a *app) scenariosPage(t *ui.Theme, top float32, active bool) {
	s := &a.scenarioUI
	// The page opens on a scenario; the rules may have changed while another
	// page showed, so the choice is settled as the page is made.
	names := a.scenarioNames()
	if !slices.Contains(names, s.choice) {
		s.choice = ""
		if len(names) > 0 {
			s.choice = names[0]
		}
	}
	ui.Column().Style(style.Width(268), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Heading(locales.Scenarios())
		uikit.Meta(locales.OneAtATimeIts())
		choice := bindField(&s.choice)
		uikit.DataList(collectionValues(a.scenarioNames), func(name string) string { return name }, func(name string, row ui.ListRow) {
			a.scenarioRow(t, name)
		}).Select(choice).Label(locales.Scenarios()).Style(style.Grow(1), style.MinHeight(0))
	})
	ui.Divider()
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		ui.DynamicOn(observeField(&s.choice).Get, func(name string) {
			if name == "" {
				uikit.EmptyState(locales.NoScenarios(), locales.AScenarioIsRulesSwitched(), func() {
					uikit.PrimaryButton(locales.OpenRules()).OnClick(act(func() { a.openRules() }))
				})
				return
			}
			a.scenarioDetail(t, name)
		})
	})
	deleting := bindField(&s.deleting)
	uikit.ConfirmDialog(deleting, func() uikit.ConfirmOptions {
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
}

// scenarioRow is one scenario in the page's list: its switch, its name and
// how many rules it holds.
func (a *app) scenarioRow(t *ui.Theme, name string) {
	ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl)).Children(func() {
		a.scenarioSwitch(name, locales.ScenarioActiveNamed(name))
		uikit.Body(name).Style(style.Grow(1), style.SingleLine(true))
		uikit.Tip(uikit.Meta(derive(func() string { return fmt.Sprint(a.scenarioRuleCount(name)) }).Get).Style(style.Font(uikit.FontMono), style.FontFeatures("tnum")),
			derive(func() string { return locales.RulesCount(a.scenarioRuleCount(name)) }).Get)
	})
}

// scenarioDetail is a scenario's name, switch, actions and rules.
func (a *app) scenarioDetail(t *ui.Theme, name string) {
	s := &a.scenarioUI
	if s.nameFor != name {
		s.name, s.nameFor = name, name
	}
	// The name is a field like any other page's, with its label above it,
	// not a title that happens to accept typing.
	uikit.FormRow(locales.ScenarioName(), "", "", func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			typed := bindField(&s.name)
			in := uikit.Input(typed)
			uikit.Committed(in, act(func() { a.renameScenario(name, strings.TrimSpace(s.name)) }))
			uikit.Reverted(in.Element, typed, name)
			in.Label(locales.ScenarioName()).Style(style.Grow(1), style.MaxWidth(360), style.Height(uikit.HeightControl))
			a.scenarioSwitch(name, locales.ScenarioActive())
		})
	})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Meta(derive(func() string {
			if a.scenarioActive(name) {
				return locales.ScenarioOn()
			}
			return locales.ScenarioOff()
		}).Get).Style(style.Grow(1), style.SingleLine(true))
		uikit.MoreMenu(locales.ScenarioActions(), func(m *ui.Menu) {
			actionMenu(m, []action{
				do("scenarios.rebuild", locales.RebuildFromExamples(), func() { a.scenarioFromExamples(name) }).
					when(a.examplesUnder(name), locales.OnlyAScenarioNamedFor()).in("edit"),
				do("scenarios.ungroup", locales.UngroupRules(), func() {
					a.changeScenario(name, func(r *capture.Rule) bool { r.Scenario, r.ScenarioActive = "", false; return true })
				}).in("edit"),
				do("scenarios.delete", locales.DeleteWithItsRules(), func() { s.deleting = true }).in("danger"),
			})
		})
	})
	uikit.Meta(locales.RulesKeepTheirPlaceIn()).Style(style.SingleLine(true))
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
		ui.For(collectionValues(func() []scenarioRuleRow { return a.scenarioRuleRows(name) }), func(r scenarioRuleRow) string { return r.key }, func(r scenarioRuleRow) {
			a.scenarioRuleRow(t, name, r)
		})
	})
}

// scenarioRuleRow is one rule of the shown scenario: its switch, its kind and
// name, and the way to its editor. A rule the scenario leaves off, or one of
// a scenario that is not the active one, reads faded.
func (a *app) scenarioRuleRow(t *ui.Theme, name string, row scenarioRuleRow) {
	r := a.rules[row.index]
	ui.Row().Style(
		style.Height(uikit.HeightControl+12), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)),
		style.Align(style.Center), style.Radius(uikit.RadiusControl),
		style.Opacity(derive(func() float32 {
			if !a.scenarioActive(name) || a.ruleDisabled(row.index) {
				return 0.6
			}
			return 1
		}).Get),
	).Children(func() {
		a.ruleSwitch(row.index, locales.EnableRule(row.index+1))
		uikit.Tip(uikit.Glyph(ruleIcons[max(slices.Index(ruleTypes, r.Type), 0)]), ruleLabel(r.Type))
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			uikit.Body(cmp.Or(r.Name, r.Match)).Style(style.SingleLine(true))
			uikit.Meta(ruleSummary(r)).Style(style.Font(uikit.FontMono), style.SingleLine(true))
		})
		uikit.RowIconButton(locales.EditRule(row.index+1), locales.Edit2(), lucide.Pencil()).OnClick(act(func() {
			a.editRule(row.index, r)
			a.openTools("rules")
		}))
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
				ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(280), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					for _, i := range a.looseRules() {
						r := a.rules[i]
						take := ui.NewSignal(s.take[i])
						uikit.Tip(uikit.Checkbox(take, cmp.Or(r.Name, ruleSummary(r))).OnChange(func() {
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
