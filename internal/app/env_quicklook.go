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
	open := bound(&s.open)
	eye := uikit.IconButton(locales.EnvironmentQuickLook(), locales.EnvironmentQuickLook(), lucide.Eye()).Style(style.Width(24), style.Height(24))
	eye.OnClick(act(func() {
		s.open = !s.open
		if s.open {
			a.refreshEnvQuickLook()
		}
	}))
	ui.PopoverBase(eye, open, func(panel ui.Element) {
		uikit.PopoverPanel(panel).Style(style.Width(420), style.Padding(t.Space(uikit.SpaceL)),
			style.Margin(t.Space(uikit.SpaceS), 0, 0, 0))
		// The rows are a copy taken when the popover opens and whenever the
		// active environment changes under it.
		ui.DynamicOn(seeing(func() string { return s.forEnv + "\x00" + a.activeEnv }).Get, func(string) {
			if s.forEnv != a.activeEnv {
				a.refreshEnvQuickLook()
			}
			ui.ScrollView().Style(style.MaxHeight(480), style.PaddingEnd(uikit.ScrollbarInset(t))).ScrollbarStyle(uikit.OverlayScrollbar(t)).
				Children(func() {
					a.envQuickLookActive(t)
					ui.Box().Style(style.Height(uikit.HairlineWidth), style.Margin(t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceM), 0), style.Background(uikit.P.Border))
					a.envQuickLookGlobals(t)
					ui.Show(seeing(func() bool { return s.problem != "" }), func() {
						uikit.ErrorText(see(func() string { return s.problem }))
					})
				})
		})
	})
}

// envQuickLookActive draws the active environment's name, its Edit link and
// its rows. With no environment in use, a select names one instead.
func (a *app) envQuickLookActive(t *ui.Theme) {
	s := &a.envLook
	names := a.envNames()
	header := ui.Row().Style(style.Height(26), style.Align(style.Center))
	header.Children(func() {
		uikit.Label(locales.ActiveEnvironment()).Style(style.SingleLine(true))
		ui.Spacer()
		uikit.LinkButton(locales.Edit()).OnClick(act(func() {
			s.open = false
			a.openVars()
		}))
	})
	ui.Show(seeing(func() bool { return a.activeEnvironment().Name == "" }), func() {
		ui.Row().Style(style.Height(26), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Body(locales.NoEnvironmentSelected()).Style(style.Grow(1), style.SingleLine(true))
			if len(names) > 0 {
				uikit.Select(bound(&a.activeEnv), names).Style(style.Width(uikit.WidthField)).Label(locales.Environment())
				ui.Watch(see(func() string { return a.activeEnv }), func(name, before string) {
					if name == before {
						return
					}
					act(func() {
						if err := a.saveLocalEnvs(); err != nil {
							a.activeEnv = before
							s.problem = locales.VariablesNotSaved(err.Error())
						} else {
							a.refreshEnvQuickLook()
						}
					})()
				})
			} else {
				uikit.SecondaryButton(locales.ManageEnvironments2()).OnClick(act(func() {
					s.open = false
					a.openVars()
				}))
			}
		})
	}, func() {
		ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
			uikit.Body(see(func() string { return a.activeEnvironment().Name })).Style(style.Grow(1), style.SingleLine(true))
		})
		a.envQuickLookRows(t, "env", &s.envRows)
	})
}

// envQuickLookGlobals draws the globals beneath every environment.
func (a *app) envQuickLookGlobals(t *ui.Theme) {
	s := &a.envLook
	header := ui.Row().Style(style.Height(26), style.Align(style.Center))
	header.Children(func() {
		uikit.Label(locales.Globals()).Style(style.SingleLine(true))
		ui.Spacer()
		uikit.LinkButton(locales.Edit()).OnClick(act(func() {
			s.open = false
			a.editGlobals()
			a.varsOpen = true
		}))
	})
	a.envQuickLookRows(t, "global", &s.globals)
}

// envQuickLookRows is the section's three-column grid: Variable, Initial
// value and Current value, 26 points a row. The Current cell is the only
// editable one; a secret row masks both values until its eye is pressed.
func (a *app) envQuickLookRows(t *ui.Theme, key string, rows *[]variableRow) {
	ui.Show(seeing(func() bool { return len(*rows) == 0 }), func() {
		uikit.Hint(locales.NoVariables()).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)))
	}, func() {
		ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
			envQuickLookColumn(t, 3, func() { uikit.Label(locales.VariableColumn()) })
			envQuickLookColumn(t, 3, func() { uikit.Label(locales.InitialValue()) })
			envQuickLookColumn(t, 4, func() { uikit.Label(locales.CurrentValue()) })
		})
		for i := range *rows {
			r := &(*rows)[i]
			secret := r.secret()
			row := ui.Row().Key(key+"\x00"+r.Name).Style(style.Height(26), style.Align(style.Center))
			row.Children(func() {
				envQuickLookColumn(t, 3, func() {
					uikit.Small(r.Name).Style(style.SingleLine(true), style.Ellipsis("…"), style.Margin(0, uikit.Scaled(3)))
				})
				envQuickLookColumn(t, 3, func() {
					uikit.Small(see(func() string {
						if secret && !r.Revealed {
							return strings.Repeat("•", 8)
						}
						return r.Initial
					})).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.Margin(0, uikit.Scaled(3)))
				})
				envQuickLookColumn(t, 4, func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center)).Children(func() {
						value := bound(&r.Current)
						field := uikit.GridInput(value).Placeholder(locales.UseInitial()).Password(see(func() bool { return secret && !r.Revealed }))
						field.Label(locales.VariableCurrentValue(i+1)).
							Style(style.Width(style.Fill), style.MinWidth(0)).
							OnChange(act(func() {
								// The input committed its text to the signal;
								// the field follows when the writes settle, so
								// take the row's value from the signal now.
								r.Current = value.Peek()
								r.HasCurrent = true
								a.saveEnvQuickLook()
							}))
						if secret {
							ui.Box().Style(style.Width(20), style.Height(26), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								ui.Show(see(func() bool { return r.Revealed }), func() {
									uikit.RowIconButton(locales.HideCookieValues(), locales.RevealOrHideBothValues(), lucide.EyeOff()).
										OnClick(act(func() { r.Revealed = false }))
								}, func() {
									uikit.RowIconButton(locales.RevealVariable(i+1), locales.RevealOrHideBothValues(), lucide.Eye()).
										OnClick(act(func() { r.Revealed = true }))
								})
							})
						}
					})
				})
			})
		}
	})
}

// envQuickLookHeader names the three columns once, above the rows.
func envQuickLookHeader(t *ui.Theme) {
	ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
		envQuickLookColumn(t, 3, func() { uikit.Label(locales.VariableColumn()) })
		envQuickLookColumn(t, 3, func() { uikit.Label(locales.InitialValue()) })
		envQuickLookColumn(t, 4, func() { uikit.Label(locales.CurrentValue()) })
	})
}

// envQuickLookColumn is one grid cell: the columns grow in the same ratio on
// the header and every row, so their text starts on one line.
func envQuickLookColumn(t *ui.Theme, grow int, draw func()) {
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
