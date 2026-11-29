package app

import (
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// envQuickLook is the tab bar's eye: the active environment and the globals
// a send reads, with their Current values editable where they show. The rows
// are a copy of the environment made when the popover opens; every edit is
// written back through the environment file, which is the same path the
// Variables dialog saves.
type envQuickLook struct {
	open    bool
	forEnv  string
	envRows []variableRow
	globals []variableRow
	problem string
}

// refreshEnvQuickLook takes a fresh copy of both scopes. It runs when the
// popover opens and when the active environment changes underneath it.
func (a *app) refreshEnvQuickLook() {
	s := &a.envLook
	env := a.activeEnvironment()
	s.forEnv = a.activeEnv
	s.envRows = variableRowsOf(env.Vars, env.Current, env.Credentials)
	s.globals = variableRowsOf(a.globals, a.globalsCurrent, nil)
	s.problem = ""
}

// envQuickLookButton is the eye after the environment select. The popover is
// 420 wide and scrolls its rows within 480 points, with the overlay bar the
// rest of the app's lists use.
func (a *app) envQuickLookButton(c *ui.Context, t *ui.Theme) {
	s := &a.envLook
	eye := uikit.IconButton(c, locales.EnvironmentQuickLook(), locales.EnvironmentQuickLook(), lucide.Eye()).Size(24, 24)
	if eye.Clicked() {
		s.open = !s.open
		if s.open {
			a.refreshEnvQuickLook()
		}
	}
	ui.PopoverBase(c, eye, &s.open, func(panel ui.Element) {
		uikit.PopoverPanel(c, panel).Width(420).Padding(t.Space(uikit.SpaceL)).
			Margin(t.Space(uikit.SpaceS), 0, 0, 0)
		if s.forEnv != a.activeEnv {
			a.refreshEnvQuickLook()
		}
		ui.Scroll(c).MaxHeight(480).ScrollbarStyle(uikit.OverlayScrollbar(t)).
			PaddingEnd(uikit.ScrollbarInset(t)).Children(func() {
			a.envQuickLookActive(c, t)
			ui.Box(c).Height(uikit.HairlineWidth).MarginY(t.Space(uikit.SpaceM)).Background(t.Border)
			a.envQuickLookGlobals(c, t)
			if s.problem != "" {
				uikit.ErrorText(c, s.problem)
			}
		})
	})
}

// envQuickLookActive draws the active environment's name, its Edit link and
// its rows. With no environment in use, a select names one instead.
func (a *app) envQuickLookActive(c *ui.Context, t *ui.Theme) {
	s := &a.envLook
	names := a.envNames()
	env := a.activeEnvironment()
	header := ui.Row(c).Height(26).AlignItems(ui.Center)
	header.Children(func() {
		uikit.Label(c, locales.ActiveEnvironment()).SingleLine()
		ui.Spacer(c)
		if uikit.LinkButton(c, locales.Edit()).Clicked() {
			s.open = false
			a.openVars()
		}
	})
	if env.Name == "" {
		ui.Row(c).Height(26).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
			uikit.Body(c, locales.NoEnvironmentSelected()).Grow(1).SingleLine()
			if len(names) > 0 {
				before := a.activeEnv
				select_ := uikit.Select(c, &a.activeEnv, names).Width(uikit.WidthField).Label(locales.Environment())
				if select_.Changed() {
					if err := a.saveLocalEnvs(); err != nil {
						a.activeEnv = before
						s.problem = locales.VariablesNotSaved(err.Error())
					} else {
						a.refreshEnvQuickLook()
					}
				}
			} else if uikit.SecondaryButton(c, locales.ManageEnvironments2()).Clicked() {
				s.open = false
				a.openVars()
			}
		})
		return
	}
	ui.Row(c).Height(26).AlignItems(ui.Center).Children(func() {
		uikit.Body(c, env.Name).Grow(1).SingleLine()
	})
	a.envQuickLookRows(c, t, "env", &s.envRows)
}

// envQuickLookGlobals draws the globals beneath every environment.
func (a *app) envQuickLookGlobals(c *ui.Context, t *ui.Theme) {
	s := &a.envLook
	header := ui.Row(c).Height(26).AlignItems(ui.Center)
	header.Children(func() {
		uikit.Label(c, locales.Globals()).SingleLine()
		ui.Spacer(c)
		if uikit.LinkButton(c, locales.Edit()).Clicked() {
			s.open = false
			a.editGlobals()
			a.varsOpen = true
		}
	})
	a.envQuickLookRows(c, t, "global", &s.globals)
}

// envQuickLookRows is the section's three-column grid: Variable, Initial
// value and Current value, 26 points a row. The Current cell is the only
// editable one; a secret row masks both values until its eye is pressed.
func (a *app) envQuickLookRows(c *ui.Context, t *ui.Theme, key string, rows *[]variableRow) {
	if len(*rows) == 0 {
		uikit.Hint(c, locales.NoVariables()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))
		return
	}
	ui.Row(c).Height(26).AlignItems(ui.Center).Children(func() {
		envQuickLookColumn(c, t, 3, func() { uikit.Label(c, locales.VariableColumn()) })
		envQuickLookColumn(c, t, 3, func() { uikit.Label(c, locales.InitialValue()) })
		envQuickLookColumn(c, t, 4, func() { uikit.Label(c, locales.CurrentValue()) })
	})
	for i := range *rows {
		r := &(*rows)[i]
		secret := r.secret()
		row := ui.Row(c.Key(key + "\x00" + r.Name)).Height(26).AlignItems(ui.Center)
		row.Children(func() {
			envQuickLookColumn(c, t, 3, func() {
				uikit.Small(c, r.Name).SingleLine().Ellipsis("…").MarginY(uikit.Scaled(3))
			})
			envQuickLookColumn(c, t, 3, func() {
				value := r.Initial
				if secret && !r.Revealed {
					value = strings.Repeat("•", 8)
				}
				uikit.Small(c, value).TextColor(t.TextMuted).SingleLine().Ellipsis("…").MarginY(uikit.Scaled(3))
			})
			envQuickLookColumn(c, t, 4, func() {
				ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center).Children(func() {
					field := uikit.GridInput(c, &r.Current).Label(locales.VariableCurrentValue(i + 1)).
						Placeholder(locales.UseInitial()).FillWidth().MinWidth(0)
					if secret && !r.Revealed {
						field.Password()
					}
					if field.Changed() {
						r.HasCurrent = true
						a.saveEnvQuickLook()
					}
					ui.Box(c).Size(20, 26).Shrink(0).Center().Children(func() {
						if !secret {
							return
						}
						label := locales.RevealVariable(i + 1)
						icon := lucide.Eye()
						if r.Revealed {
							label, icon = locales.HideCookieValues(), lucide.EyeOff()
						}
						if uikit.RowIconButton(c, label, locales.RevealOrHideBothValues(), icon).Clicked() {
							r.Revealed = !r.Revealed
						}
					})
				})
			})
		})
	}
}

// envQuickLookColumn is one grid cell: the columns grow in the same ratio on
// the header and every row, so their text starts on one line.
func envQuickLookColumn(c *ui.Context, t *ui.Theme, grow int, draw func()) {
	ui.Box(c).Basis(0).Grow(float32(grow)).MinWidth(0).FillHeight().
		PaddingEnd(t.Space(uikit.SpaceS)).Children(draw)
}

// saveEnvQuickLook writes both sections as edited. Current values live in the
// local environment file; Initial values go through the same save path the
// Variables dialog uses, so a project folder's shared values stay shared.
func (a *app) saveEnvQuickLook() {
	s := &a.envLook
	initial, current, credentials, err := variablesOf(s.envRows)
	if err != nil {
		s.problem = locales.VariableNamesRules()
		return
	}
	globalInitial, globalCurrent, _, err := variablesOf(s.globals)
	if err != nil {
		s.problem = locales.VariableNamesRules()
		return
	}
	envs := slices.Clone(a.envs)
	if at := slices.IndexFunc(envs, func(e environment) bool { return e.Name == a.activeEnv }); at >= 0 {
		envs[at].Vars, envs[at].Current, envs[at].Credentials = initial, current, credentials
	}
	f := a.localEnvs()
	f.Envs, f.Globals, f.GlobalsCurrent = envs, globalInitial, globalCurrent
	if err := a.saveEnvFile(f); err != nil {
		s.problem = locales.VariablesNotSaved(err.Error())
		return
	}
	a.envs, a.globals, a.globalsCurrent = envs, globalInitial, globalCurrent
	s.problem = ""
}
