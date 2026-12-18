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

	selected [3]string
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
	s := &a.sslRules
	uikit.Modal(bindField(&a.sslOpen), locales.HttpsDecryption(), func() {
		// The draft belongs to the dialog's opening: the caller may install the
		// dialog while it is closed, before the app has made the draft.
		if draft == nil {
			draft = a.sslDraft
		}
		if draft == nil {
			return
		}
		ui.Shortcut(ui.Cmd, ui.KeyF, act(func() { s.focusSearch++ }))
		// The dialog is as tall as its contents, up to what the window leaves it:
		// a fixed height left an empty band above the footer.
		uikit.DialogColumn(uikit.SettingsWidth).Children(func() {
			uikit.DialogTitle(locales.HttpsDecryption())
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.SettingsCard("", func() {
					uikit.SettingsCardRow(locales.DecryptEveryDomain(), locales.DecryptEveryNewHttpsConnection(), func() {
						uikit.Switch(bindField(&draft.All))
					})
				})
				uikit.SettingsCard(locales.DecryptionDomains(), func() {
					s.sslRuleTabs(t)
					s.sslRuleSearch(t)
					ui.Show(observeField(&s.adding).Get, func() {
						s.sslRuleAdd(t)
					})
					s.sslRuleList(t)
				})
				a.sslLocalApps(t, draft)
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { a.sslOpen = false }))
				uikit.PrimaryButton(locales.Save()).OnClick(act(func() {
					if !a.commitSSLAdd() {
						return
					}
					draft.Hosts = slices.Clone(s.lists[0])
					draft.Exclude = slices.Clone(s.lists[1])
					draft.AllowUntrusted = slices.Clone(s.lists[2])
					if a.saveSSL(*draft) {
						a.sslOpen = false
					}
				}))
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
	ui.Row().Style(style.Padding(uikit.CardRowPaddingY, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX)).Children(func() {
		tab := following(func() int { return s.tab }, func(v int) {
			s.tab = v
			s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
		})
		uikit.Tabs(tab, locales.HttpsDecryption(), labels...)
	})
}

func (s *sslRulesEditor) sslRuleSearch(t *ui.Theme) {
	ui.Row().Style(style.Padding(0, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		field, input := uikit.SearchFieldInput(bindField(&s.query), locales.SearchDomains(), locales.SearchDomains(), false)
		field.Style(style.Grow(1), style.MinWidth(0))
		ui.Watch(observeField(&s.focusSearch).Get, func(v, prev uint64) {
			if v != prev && v != 0 {
				input.Focus()
			}
		})
		input.OnChange(func() {
			s.selected[s.tab] = ""
			changed()
		})
		// Escape clears a query, and the selection with it.
		input.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 || ev.Key != ui.KeyEscape || s.query == "" {
				return false
			}
			s.query = ""
			s.selected[s.tab] = ""
			changed()
			return true
		})
		uikit.SecondaryButton(locales.AddDomain()).OnClick(act(func() {
			s.adding, s.addError, s.focusAdd = true, "", true
		}))
	})
}

func (s *sslRulesEditor) sslRuleAdd(t *ui.Theme) {
	ui.Row().Style(style.Padding(0, uikit.CardPaddingX, t.Space(uikit.SpaceS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			in := uikit.InputState(bindField(&s.addText), observeValue(func() bool { return s.addError != "" }).Get).
				Placeholder(locales.DomainExample())
			ui.Watch(observeField(&s.focusAdd).Get, func(v, _ bool) {
				if !v {
					return
				}
				// The field is made with the row and laid out in the same
				// frame: AutoFocus gives it the keyboard once it is there.
				in.AutoFocus()
				s.focusAdd = false
			})
			in.OnChange(func() {
				s.addError = ""
				changed()
			})
			in.OnSubmit(act(func() { s.commitSSLAdd() }))
			in.OnShortcut(0, ui.KeyEscape, act(func() {
				s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
			}))
			ui.Show(observeValue(func() bool { return s.addError != "" }).Get, func() {
				in.ErrorMessage(uikit.ErrorText(observeField(&s.addError).Get))
			})
			in.Label(locales.AddDomain()).Style(style.Width(style.Fill))
		})
		uikit.SecondaryButton(locales.Add()).OnClick(act(func() { s.commitSSLAdd() }))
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
	s.selected[s.tab] = pattern
	s.adding, s.addText, s.addError, s.focusAdd = false, "", "", false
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
	visible := collectionValues(func() []string { return s.visible() })
	ui.Show(derive(func() bool { return len(visible()) == 0 }).Get, func() {
		ui.Column().Style(style.Height(sslRuleListHeight), style.Justify(style.Center), style.Align(style.Center), style.Padding(t.Space(uikit.SpaceL))).Children(func() {
			ui.Column().Style(style.MaxWidth(440)).Children(func() {
				if s.query != "" {
					uikit.Hint(locales.NoDomainsMatch(s.query))
				} else {
					uikit.Hint(locales.NoDomainsYet()).Style(style.TextAlign(style.Center))
				}
			})
		})
	}, func() {
		choice := following(func() string { return s.selected[s.tab] }, func(pattern string) {
			s.selected[s.tab] = pattern
		})
		list := uikit.DataList(visible, func(pattern string) string { return pattern }, func(pattern string, row ui.ListRow) {
			ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
				uikit.Body(pattern).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				remove := uikit.RowIconButton(locales.RemoveDomain(pattern), locales.RemoveDomain(pattern), closeIcon)
				remove.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1)))
				remove.OnClick(act(func() { s.remove(pattern) }))
			})
		})
		list.Style(style.Height(sslRuleListHeight), style.Width(style.Fill)).Label(sslRuleTabLabel(s.tab))
		list.Select(choice)
		list.OnShortcut(0, ui.KeyDelete, act(func() { s.removeSelected() }))
		list.OnShortcut(0, ui.KeyBackspace, act(func() { s.removeSelected() }))
		list.KeepScrollbars(true)
	})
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
	if pattern := s.selected[s.tab]; pattern != "" && slices.Contains(visible, pattern) {
		s.remove(pattern)
	}
}

func (s *sslRulesEditor) remove(pattern string) {
	list := s.active()
	i := slices.IndexFunc(list, func(existing string) bool { return strings.EqualFold(existing, pattern) })
	if i < 0 {
		return
	}
	s.lists[s.tab] = slices.Delete(list, i, i+1)
	if s.selected[s.tab] == pattern {
		s.selected[s.tab] = ""
		if len(s.lists[s.tab]) > 0 {
			s.selected[s.tab] = s.lists[s.tab][len(s.lists[s.tab])-1]
		}
	}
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
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.SettingsRowHeight), style.Padding(t.Space(uikit.SpaceM), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderColor(t.Border),
			style.Dynamic(func() style.Attr {
				if len(draft.Apps) > 0 {
					return style.BorderWidth(0, 0, 1, 0)
				}
				return style.BorderWidth(0)
			})).Children(func() {
			ui.Show(observeValue(func() bool { return len(draft.Apps) == 0 }).Get, func() {
				uikit.Hint(locales.NoAppRulesEnabled()).Style(style.Grow(1), style.MinWidth(0))
			}, func() {
				ui.Box().Style(style.Grow(1))
			})
			uikit.SecondaryButton(locales.AddAppEllipsis()).OnClick(act(a.chooseSSLApp))
		})
		ui.Show(observeValue(func() bool { return len(draft.Apps) > 0 }).Get, func() {
			listHeight := derive(func() float32 {
				return min(float32(180), float32(len(draft.Apps))*uikit.SettingsRowHeight+2)
			}).Get

			ui.Column().Style(style.Height(listHeight)).Children(func() {
				uikit.DataList(collectionValues(func() []capture.SSLApp { return draft.Apps }), func(app capture.SSLApp) string { return app.Path }, func(app capture.SSLApp, row ui.ListRow) {
					// Rows divide from each other; the last one has no rule of
					// its own, or it doubles the card's bottom edge.
					rule := float32(1)
					if row.Index() == len(draft.Apps)-1 {
						rule = 0
					}
					ui.Row().Style(style.Height(uikit.SettingsRowHeight), style.Padding(t.Space(uikit.SpaceXS), uikit.CardPaddingX), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderColor(t.Border), style.BorderWidth(0, 0, rule, 0)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
							uikit.Body(app.Name).Style(style.SingleLine(true))
							uikit.Tip(uikit.Meta(app.Path).Style(style.SingleLine(true)), app.Path)
						})
						path := app.Path
						uikit.RowIconButton(locales.RemoveHttpsApp(path), path, closeIcon).OnClick(act(func() {
							draft.Apps = slices.DeleteFunc(draft.Apps, func(candidate capture.SSLApp) bool { return candidate.Path == path })
						}))
					})
				}).RowHeight(uikit.SettingsRowHeight)
			})
		})
	})
}
