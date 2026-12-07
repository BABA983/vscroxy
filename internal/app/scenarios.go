package app

// The Scenarios page of Tools: the groups of rules switched together, at
// most one at a time, with the rules in each.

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
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// scenarioUI is the scenario the page shows and its name as being edited.
type scenarioUI struct {
	choice, name, nameFor string
	list                  ui.ListState
	deleting              bool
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
	a.done(locales.ScenarioDeleted(name, len(gone)))
}

func (a *app) scenariosPage(t *ui.Theme, top float32, active bool) {
	c := ui.Current()
	s := &a.scenarioUI
	names := a.scenarioNames()
	if !slices.Contains(names, s.choice) {
		s.choice = ""
		if len(names) > 0 {
			s.choice = names[0]
		}
	}
	current := capture.ActiveScenario(a.rules)
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(268), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Heading(locales.Scenarios()).TextColor(t.Text)
		uikit.Meta(locales.OneAtATimeIts())
		choice := slices.Index(names, s.choice)
		s.list.Selected = &choice
		s.list.Key = func(i int) any { return names[i] }
		s.list.Label = func(i int) string { return names[i] }
		pick := *t
		pick.Accent, pick.AccentText = style.Color{}, t.Text
		c.SetTheme(&pick)
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
		ui.List(&s.list, len(names)).Label(locales.Scenarios()).Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceHair))).Rows(func(row ui.ListRow) {
			c := row.Context
			c.SetTheme(t)
			name := names[row.Index]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			r := ui.Row(c).Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			if row.Selected() {
				uikit.Selected(c, r, active)
			}
			r.Children(func() {
				on := name == current
				if uikit.Switch(c, &on).Label(locales.ScenarioActiveNamed(name)).Changed() {
					a.selectRuleScenario(map[bool]string{true: name}[on])
				}
				uikit.Body(c, name).TextColor(t.Text).Grow(1).SingleLine()
				n := 0
				for _, rule := range a.rules {
					if rule.Scenario == name {
						n++
					}
				}
				uikit.Tip(c, uikit.Meta(c, fmt.Sprint(n)).Font(uikit.FontMono).FontFeatures("tnum"), locales.RulesCount(n))
			})
		})
		c.SetTheme(t)
		if choice >= 0 && choice < len(names) {
			s.choice = names[choice]
		}
	})
	ui.Divider()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		if s.choice == "" {
			uikit.EmptyState(locales.NoScenarios(), locales.AScenarioIsRulesSwitched(), func() {
				if uikit.PrimaryButton(locales.OpenRules()).Clicked() {
					a.openRules()
				}
			})
			return
		}
		a.scenarioDetail(t, s.choice, current)
	})
	switch uikit.ConfirmDialog(&s.deleting, uikit.ConfirmOptions{
		Title:         locales.DeleteScenarioTitle(),
		Message:       locales.DeleteScenarioMessage(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.Delete(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	}) {
	case uikit.ConfirmPrimary:
		s.deleting = false
		a.deleteScenario(s.choice)
	case uikit.ConfirmCancel:
		s.deleting = false
	}
}

// scenarioDetail is a scenario's name, switch, actions and rules.
func (a *app) scenarioDetail(t *ui.Theme, name, current string) {
	s := &a.scenarioUI
	if s.nameFor != name {
		s.name, s.nameFor = name, name
	}
	// The name is a field like any other page's, with its label above it,
	// not a title that happens to accept typing.
	uikit.FormRow(locales.ScenarioName(), "", "", func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			in := uikit.Input(&s.name).Label(locales.ScenarioName()).Grow(1).MaxWidth(360).Height(uikit.HeightControl)
			switch {
			case uikit.Reverted(in, &s.name, name):
			case uikit.Committed(in):
				a.renameScenario(name, strings.TrimSpace(s.name))
			}
			on := name == current
			if uikit.Switch(&on).Label(locales.ScenarioActive()).Changed() {
				a.selectRuleScenario(map[bool]string{true: name}[on])
			}
		})
	})
	status := locales.ScenarioOff()
	if name == current {
		status = locales.ScenarioOn()
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Meta(status).Grow(1).SingleLine()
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
	uikit.Meta(locales.RulesKeepTheirPlaceIn()).SingleLine()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, r := range a.rules {
			if r.Scenario != name {
				continue
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			row := ui.Row().Key(fmt.Sprint("scenario-rule", i)).Style(style.Height(uikit.HeightControl+12), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			if name != current || r.Disabled {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				row.Style(ui.LiveOpacity(0.6))
			}
			row.Children(func() {
				on := !r.Disabled
				if uikit.Switch(&on).Label(locales.EnableRule(i + 1)).Changed() {
					a.switchRule(i, on)
				}
				uikit.Tip(uikit.Glyph(ruleIcons[max(slices.Index(ruleTypes, r.Type), 0)]), ruleLabel(r.Type))
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					uikit.Body(cmp.Or(r.Name, r.Match)).TextColor(t.Text).SingleLine()
					uikit.Meta(ruleSummary(r)).Font(uikit.FontMono).SingleLine()
				})
				if uikit.RowIconButton(locales.EditRule(i+1), locales.Edit2(), lucide.Pencil()).Clicked() {
					a.editRule(i, r)
					a.openTools("rules")
				}
			})
		}
	})
}
