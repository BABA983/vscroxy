package app

import (
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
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
func (a *app) envQuickLookButton(t *ui.Theme) {
	s := &a.envLook
	eye := uikit.IconButton(locales.EnvironmentQuickLook(), locales.EnvironmentQuickLook(), lucide.Eye()).Size(24, 24)
	if eye.Clicked() {
		s.open = !s.open
		if s.open {
			a.refreshEnvQuickLook()
		}
	}
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep s.open in a *ui.Signal and pass it
	ui.PopoverBase(eye, &s.open, func(panel ui.Element) {
		uikit.PopoverPanel(panel).Width(420).Padding(t.Space(uikit.SpaceL)).
			Margin(t.Space(uikit.SpaceS), 0, 0, 0)
		if s.forEnv != a.activeEnv {
			a.refreshEnvQuickLook()
		}
		ui.ScrollView().Style(style.MaxHeight(480), style.PaddingEnd(uikit.ScrollbarInset(t))).ScrollbarStyle(uikit.OverlayScrollbar(t)).
			Children(func() {
				a.envQuickLookActive(t)
				// TODO(mygo 1.0): .MarginY(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginY(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(uikit.HairlineWidth), style.Margin(t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceM), 0), style.Background(t.Border))
				a.envQuickLookGlobals(t)
				if s.problem != "" {
					uikit.ErrorText(s.problem)
				}
			})
	})
}

// envQuickLookActive draws the active environment's name, its Edit link and
// its rows. With no environment in use, a select names one instead.
func (a *app) envQuickLookActive(t *ui.Theme) {
	s := &a.envLook
	names := a.envNames()
	env := a.activeEnvironment()
	header := ui.Row().Style(style.Height(26), style.Align(style.Center))
	header.Children(func() {
		uikit.Label(locales.ActiveEnvironment()).SingleLine()
		ui.Spacer()
		if uikit.LinkButton(locales.Edit()).Clicked() {
			s.open = false
			a.openVars()
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if env.Name == "" {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(26), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Body(locales.NoEnvironmentSelected()).Grow(1).SingleLine()
			if len(names) > 0 {
				before := a.activeEnv
				select_ := uikit.Select(&a.activeEnv, names).Width(uikit.WidthField).Label(locales.Environment())
				if select_.Changed() {
					if err := a.saveLocalEnvs(); err != nil {
						a.activeEnv = before
						s.problem = locales.VariablesNotSaved(err.Error())
					} else {
						a.refreshEnvQuickLook()
					}
				}
			} else if uikit.SecondaryButton(locales.ManageEnvironments2()).Clicked() {
				s.open = false
				a.openVars()
			}
		})
		return
	}
	ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
		uikit.Body(env.Name).Grow(1).SingleLine()
	})
	a.envQuickLookRows(t, "env", &s.envRows)
}

// envQuickLookGlobals draws the globals beneath every environment.
func (a *app) envQuickLookGlobals(t *ui.Theme) {
	s := &a.envLook
	header := ui.Row().Style(style.Height(26), style.Align(style.Center))
	header.Children(func() {
		uikit.Label(locales.Globals()).SingleLine()
		ui.Spacer()
		if uikit.LinkButton(locales.Edit()).Clicked() {
			s.open = false
			a.editGlobals()
			a.varsOpen = true
		}
	})
	a.envQuickLookRows(t, "global", &s.globals)
}

// envQuickLookRows is the section's three-column grid: Variable, Initial
// value and Current value, 26 points a row. The Current cell is the only
// editable one; a secret row masks both values until its eye is pressed.
func (a *app) envQuickLookRows(t *ui.Theme, key string, rows *[]variableRow) {
	if len(*rows) == 0 {
		uikit.Hint(locales.NoVariables()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))
		return
	}
	ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
		envQuickLookColumn(t, 3, func() { uikit.Label(locales.VariableColumn()) })
		envQuickLookColumn(t, 3, func() { uikit.Label(locales.InitialValue()) })
		envQuickLookColumn(t, 4, func() { uikit.Label(locales.CurrentValue()) })
	})
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i := range *rows {
		r := &(*rows)[i]
		secret := r.secret()
		row := ui.Row().Key(key+"\x00"+r.Name).Style(style.Height(26), style.Align(style.Center))
		row.Children(func() {
			envQuickLookColumn(t, 3, func() {
				uikit.Small(r.Name).SingleLine().Ellipsis("…").MarginY(uikit.Scaled(3))
			})
			envQuickLookColumn(t, 3, func() {
				value := r.Initial
				if secret && !r.Revealed {
					value = strings.Repeat("•", 8)
				}
				uikit.Small(value).TextColor(t.TextMuted).SingleLine().Ellipsis("…").MarginY(uikit.Scaled(3))
			})
			envQuickLookColumn(t, 4, func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center)).Children(func() {
					field := uikit.GridInput(&r.Current).Label(locales.VariableCurrentValue(i + 1)).
						Placeholder(locales.UseInitial()).FillWidth().MinWidth(0)
					if secret && !r.Revealed {
						field.Password()
					}
					if field.Changed() {
						r.HasCurrent = true
						a.saveEnvQuickLook()
					}
					ui.Box().Size(20, 26).Style(style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						if !secret {
							return
						}
						label := locales.RevealVariable(i + 1)
						icon := lucide.Eye()
						if r.Revealed {
							label, icon = locales.HideCookieValues(), lucide.EyeOff()
						}
						if uikit.RowIconButton(label, locales.RevealOrHideBothValues(), icon).Clicked() {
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
func envQuickLookColumn(t *ui.Theme, grow int, draw func()) {
	// TODO(mygo 1.0): .PaddingEnd(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Basis(0), style.Grow(float32(grow)), style.MinWidth(0), style.Height(style.Fill), style.PaddingEnd(t.Space(uikit.SpaceS))).Children(draw)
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
