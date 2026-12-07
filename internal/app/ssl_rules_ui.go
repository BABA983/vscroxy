package app

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const sslRuleListHeight = 228

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// sslRulesEditor is the HTTPS decryption dialog's staged list editor. The
// lists are UI-only until Save copies them into its SSLConfig; Cancel drops
// this state with the dialog. The three tabs are the three lists the settings
// file has always kept, in the same order.
type sslRulesEditor struct {
	ready bool
	lists [3][]string
	tab   int

	query string

	adding   bool
	addText  string
	addError string
	focusAdd bool

	focusSearch uint64

	states   [3]ui.ListState
	selected [3]int
}

func (s *sslRulesEditor) reset(cfg capture.SSLConfig) {
	*s = sslRulesEditor{
		ready: true,
		lists: [3][]string{
			slices.Clone(cfg.Hosts),
			slices.Clone(cfg.Exclude),
			slices.Clone(cfg.AllowUntrusted),
		},
	}
	for i := range s.lists {
		s.selected[i] = -1
		s.states[i].Selected = &s.selected[i]
	}
}

func (s *sslRulesEditor) active() []string { return s.lists[s.tab] }

func sslRuleTabLabel(tab int) string {
	switch tab {
	case 1:
		return locales.NeverDecrypt()
	case 2:
		return locales.AllowUntrustedTab()
	default:
		return locales.DecryptDomainsTab()
	}
}

func (a *app) sslRulesDialog(t *ui.Theme, draft *capture.SSLConfig) {
	c := ui.Current()
	s := &a.sslRules
	uikit.Modal(&a.sslOpen, locales.HttpsDecryption(), func() {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyF, func() {
			s.focusSearch++
			a.invalidate()
		})
		// The dialog is as tall as its contents, up to what the window leaves it:
		// a fixed height left an empty band above the footer.
		uikit.DialogColumn(uikit.SettingsWidth).Children(func() {
			uikit.DialogTitle(locales.HttpsDecryption())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.SettingsCard("", func() {
					uikit.SettingsCardRow(locales.DecryptEveryDomain(), locales.DecryptEveryNewHttpsConnection(), func() {
						uikit.Switch(&draft.All)
					})
				})
				uikit.SettingsCard(locales.DecryptionDomains(), func() {
					s.sslRuleTabs(t)
					s.sslRuleSearch(t)
					if s.adding {
						s.sslRuleAdd(t)
					}
					s.sslRuleList(t)
				})
				a.sslLocalApps(t, draft)
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					a.sslOpen = false
				}
				if uikit.PrimaryButton(locales.Save()).Clicked() {
					if !a.commitSSLAdd() {
						return
					}
					draft.Hosts = slices.Clone(s.lists[0])
					draft.Exclude = slices.Clone(s.lists[1])
					draft.AllowUntrusted = slices.Clone(s.lists[2])
					if a.saveSSL(*draft) {
						a.sslOpen = false
					}
				}
			})
		})
	})
}

func (s *sslRulesEditor) sslRuleTabs(t *ui.Theme) {
	labels := []string{
		fmt.Sprintf("%s %d", locales.DecryptDomainsTab(), len(s.lists[0])),
		fmt.Sprintf("%s %d", locales.NeverDecrypt(), len(s.lists[1])),
		fmt.Sprintf("%s %d", locales.AllowUntrustedTab(), len(s.lists[2])),
	}
	// The card's rows keep its 16-point side inset, as the Decrypt every
	// domain card above them does, so both cards' contents start on one line.
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(uikit.CardRowPaddingY, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX)).Children(func() {
		if uikit.Tabs(&s.tab, locales.HttpsDecryption(), labels...).Changed() {
			s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
		}
	})
}

func (s *sslRulesEditor) sslRuleSearch(t *ui.Theme) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(0, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		field, input := uikit.SearchFieldInput(&s.query, locales.SearchDomains(), locales.SearchDomains(), false)
		field.Grow(1).MinWidth(0)
		input.FocusBind(&s.focusSearch, s.focusSearch)
		if input.Changed() {
			s.selected[s.tab] = -1
		}
		if s.query != "" {
			input.OnShortcut(0, ui.KeyEscape, func() {
				s.query = ""
				s.selected[s.tab] = -1
			})
		}
		if uikit.SecondaryButton(locales.AddDomain()).Clicked() {
			s.adding, s.addError, s.focusAdd = true, "", true
		}
	})
}

func (s *sslRulesEditor) sslRuleAdd(t *ui.Theme) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(0, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			in := uikit.InputState(&s.addText, s.addError != "").FillWidth()
			in.Label(locales.AddDomain()).Placeholder(locales.DomainExample())
			if s.focusAdd {
				in.Focus()
				s.focusAdd = false
			}
			if in.Changed() {
				s.addError = ""
			}
			if in.Submitted() {
				s.commitSSLAdd()
			}
			in.OnShortcut(0, ui.KeyEscape, func() {
				s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
			})
			if s.addError != "" {
				in.ErrorMessage(uikit.ErrorText(s.addError))
			}
		})
		if uikit.SecondaryButton(locales.Add()).Clicked() {
			s.commitSSLAdd()
		}
	})
}

// commitSSLAdd adds what the inline field holds, if anything, and reports
// whether the list is ready to save. An empty field is ready: there is
// nothing waiting to be added. Save calls it too, so a valid pattern typed
// just before Save is not lost.
func (s *sslRulesEditor) commitSSLAdd() bool {
	pattern := strings.TrimSpace(s.addText)
	if pattern == "" {
		return true
	}
	if !validSSLPattern(pattern) {
		s.addError = locales.EnterAValidDomainName()
		return false
	}
	if slices.ContainsFunc(s.active(), func(existing string) bool { return strings.EqualFold(existing, pattern) }) {
		s.addError = locales.DomainAlreadyListed()
		return false
	}
	s.lists[s.tab] = append(s.lists[s.tab], pattern)
	s.query = ""
	s.selected[s.tab] = len(s.lists[s.tab]) - 1
	s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
	s.states[s.tab].Selected = &s.selected[s.tab]
	return true
}

// validSSLPattern accepts what the proxy's host matcher understands: a host
// or host:port and the * and ? wildcards, without a scheme, path, whitespace
// or a malformed character class. Bracketed IPv6 literals stay valid.
func validSSLPattern(pattern string) bool {
	if pattern == "" || strings.ContainsAny(pattern, " \t\r\n/\\#,") || strings.Contains(pattern, "://") {
		return false
	}
	_, err := path.Match(pattern, "api.example.com")
	return err == nil
}

func (s *sslRulesEditor) sslRuleList(t *ui.Theme) {
	visible := s.visible()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(visible) == 0 {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Height(sslRuleListHeight), style.Justify(style.Center), style.Align(style.Center), style.Padding(t.Space(uikit.SpaceL))).Children(func() {
			ui.Column().Style(style.MaxWidth(440)).Children(func() {
				if s.query != "" {
					uikit.Hint(locales.NoDomainsMatch(s.query))
				} else {
					uikit.Hint(locales.NoDomainsYet()).TextAlign(style.Center)
				}
			})
		})
		return
	}
	st := &s.states[s.tab]
	st.Selected = &s.selected[s.tab]
	st.Key = func(i int) any { return visible[i] }
	st.Label = func(i int) string { return visible[i] }
	list := uikit.DataList(st, len(visible), func(row ui.ListRow) {
		pattern := visible[row.Index]
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row(row.Context).Style(style.Height(uikit.HeightControl), style.Padding(0, uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
			uikit.Body(row.Context, pattern).Grow(1).MinWidth(0).SingleLine()
			remove := uikit.RowIconButton(row.Context, locales.RemoveDomain(pattern), locales.RemoveDomain(pattern), closeIcon)
			if !row.Hovered() && !remove.Focused() && !remove.FocusWithin() {
				remove.Style(ui.LiveOpacity(0))
			}
			if remove.Clicked() {
				s.remove(pattern)
			}
		})
	}).Height(sslRuleListHeight).FillWidth().KeepScrollbars(true)
	list.Label(sslRuleTabLabel(s.tab))
	st.Handle.OnShortcut(0, ui.KeyDelete, func() { s.removeSelected() })
	st.Handle.OnShortcut(0, ui.KeyBackspace, func() { s.removeSelected() })
}

func (s *sslRulesEditor) visible() []string {
	query := strings.TrimSpace(strings.ToLower(s.query))
	if query == "" {
		return s.active()
	}
	return slices.DeleteFunc(slices.Clone(s.active()), func(pattern string) bool {
		return !strings.Contains(strings.ToLower(pattern), query)
	})
}

func (s *sslRulesEditor) removeSelected() {
	visible := s.visible()
	if i := s.selected[s.tab]; i >= 0 && i < len(visible) {
		s.remove(visible[i])
	}
}

func (s *sslRulesEditor) remove(pattern string) {
	list := s.active()
	i := slices.IndexFunc(list, func(existing string) bool { return strings.EqualFold(existing, pattern) })
	if i < 0 {
		return
	}
	s.lists[s.tab] = slices.Delete(list, i, i+1)
	if s.selected[s.tab] >= len(s.lists[s.tab]) {
		s.selected[s.tab] = len(s.lists[s.tab]) - 1
	}
	s.states[s.tab].Selected = &s.selected[s.tab]
}

func (a *app) commitSSLAdd() bool {
	if a.sslRules.commitSSLAdd() {
		return true
	}
	a.invalidate()
	return false
}

// sslLocalApps keeps the existing local-executable list in the dialog. It is
// independent of the domain lists; Save writes the bytes it already carries.
func (a *app) sslLocalApps(t *ui.Theme, draft *capture.SSLConfig) {
	uikit.SettingsCard(locales.LocalApps(), func() {
		// The way in stays above the rows: a list tall enough to fill the
		// dialog must not push it below the footer. It is one card row, its
		// state on the left and the action on the right, with the card's own
		// inset, so an empty card does not leave its words against the edge.
		rule := float32(0)
		if len(draft.Apps) > 0 {
			rule = 1
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.SettingsRowHeight), style.Padding(t.Space(uikit.SpaceM), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderColor(t.Border), style.BorderWidth(0, 0, rule, 0)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(draft.Apps) == 0 {
				uikit.Hint(locales.NoAppRulesEnabled()).Grow(1).MinWidth(0)
			} else {
				ui.Box().Style(style.Grow(1))
			}
			if uikit.SecondaryButton(locales.AddAppEllipsis()).Clicked() {
				a.chooseSSLApp()
			}
		})
		if len(draft.Apps) == 0 {
			return
		}
		remove := -1
		listHeight := min(float32(180), float32(len(draft.Apps))*uikit.SettingsRowHeight+2)
		// TODO(mygo 1.0): .Height(listHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Height(listHeight)).Children(func() {
			uikit.DataListIndexed(&a.sslList, len(draft.Apps), func(i int) {
				app := draft.Apps[i]
				// Rows divide from each other; the last one has no rule of
				// its own, or it doubles the card's bottom edge.
				rule := float32(1)
				if i == len(draft.Apps)-1 {
					rule = 0
				}
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .BorderColor(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Height(uikit.SettingsRowHeight), style.Padding(t.Space(uikit.SpaceXS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderColor(t.Border), style.BorderWidth(0, 0, rule, 0)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
						uikit.Body(app.Name).SingleLine()
						uikit.Tip(uikit.Meta(app.Path).SingleLine(), app.Path)
					})
					if uikit.RowIconButton(locales.RemoveHttpsApp(app.Path), app.Path, closeIcon).Clicked() {
						remove = i
					}
				})
			})
		})
		if remove >= 0 {
			draft.Apps = slices.Delete(draft.Apps, remove, remove+1)
		}
	})
}
