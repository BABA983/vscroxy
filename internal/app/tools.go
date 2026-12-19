package app

// Tools is the window for what changes traffic and is switched often: rules,
// scenarios, rule scripts, Host profiles and mocks. It shares the main
// window's state, as Settings does.

import (
	"fmt"
	"net"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// openTools shows a debugging tool's page ("rules", "scenarios", "scripts",
// "hosts", "mocks" or "git") in the Settings window, whose categories list
// the tools below the settings, as one place to find and change anything.
func (a *app) openTools(page string) {
	a.profiles.menuOpen = false
	a.toolsOpen, a.toolsPage = true, page
	a.settingsChoice = page
	a.showSettings()
}

// closeTools forgets what Tools had not saved: a new rule's response file.
func (a *app) closeTools() {
	a.toolsOpen = false
	a.discardRuleDraft()
}

func (a *app) invalidateTools() {
	a.invalidate()
}

// toolPages are the debugging tools Settings lists under its own
// categories, in that order.
func toolPages() []struct {
	id    string
	icon  *ui.SVG
	label string
} {
	return []struct {
		id    string
		icon  *ui.SVG
		label string
	}{{"rules", rulesIcon, locales.Rules()}, {"hosts", hostsIcon, locales.HostProfiles()}, {"git", gitIcon, locales.Git()}}
}

// toolsPageContent is the chosen tool's page beside Settings' categories.
// It runs the menu command chosen while it was in front, Save, first.
func (a *app) toolsPageContent(t *ui.Theme, active bool) {
	if a.toolsMenuAction == "request.save" {
		switch a.toolsPage {
		case "rules", "mocks":
			if a.ruleUI.open {
				a.saveRule()
			}
		case "scripts":
			if name, ok := a.scriptToSave(); ok {
				a.saveScript(name)
			}
		case "hosts":
			if i, ok := a.profileToSave(); ok {
				a.saveProfile(i)
			}
		}
	}
	a.toolsMenuAction = ""
	// The search bar above takes the place of the window's title inset.
	top := t.Space(uikit.SpaceXS)
	switch a.toolsPage {
	case "rules", "mocks", "scripts", "scenarios":
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
			if a.toolsPage != "rules" {
				uikit.LinkButton("‹ " + locales.Rules()).OnClick(act(func() {
					if a.toolsPage == "mocks" {
						a.discardRuleDraft()
						a.ruleUI.finishRewrite()
					}
					a.openRules()
				}))
			}
			ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
				switch a.toolsPage {
				case "scenarios":
					a.scenariosPage(t, top, active)
				case "scripts":
					a.scriptsPage(t, top, active)
				default:
					a.rulesPage(t, top, active)
				}
			})
		})
	case "git":
		a.gitPage(t, top, active)
	default:
		a.hostProfilesPage(t, top)
	}
}

// hostProfilesPage is the profiles in priority order beside the chosen one's
// hosts file.
func (a *app) hostProfilesPage(t *ui.Theme, top float32) {
	c := ui.Current()
	size := c.Size()
	h := &a.profiles
	listWidth := func() float32 {
		if size.Get().Width < 1000 {
			return 220
		}
		return 268
	}
	ui.Column().Style(style.Width(listWidth), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			uikit.Heading(locales.HostProfiles()).Style(style.TextColor(t.Text), style.Grow(1))
			uikit.RowIconButton(locales.NewProfile(), locales.NewProfile(), plusIcon).OnClick(act(func() {
				if a.newProfile("Untitled", "", "") {
					h.nameFor = "" // the name field takes the new one
				}
			}))
		})
		ui.Row().Children(func() { a.hostsMode() })
		ui.DynamicOn(observeValue(func() bool { return h.set.Exclusive }).Get, func(exclusive bool) {
			caption := locales.HigherProfilesWin()
			if exclusive {
				caption = locales.TurningOneOn()
			}
			uikit.Meta(caption)
		})
		ui.Show(observeValue(func() bool { return h.problem != nil }).Get, func() {
			ui.DynamicOn(derive(func() string {
				if h.problem == nil {
					return ""
				}
				return h.problem.Error()
			}).Get, func(problem string) {
				uikit.ErrorText(locales.ReadOnlyReason(problem)).Style(style.MaxLines(3))
			})
		})
		a.profileList(t)
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
			uikit.Tip(uikit.CompactButton(locales.ImportSystemHosts()), locales.CopySystemHosts(hosts.SystemFile())).OnClick(act(a.importSystemHosts))
			uikit.Tip(uikit.CompactButton(locales.SubscribeToUrl()), locales.AProfileFetchedFromA()).OnClick(act(func() {
				a.newProfile("Subscription", "", "https://")
				h.nameFor, h.urlFor = "", ""
			}))
		})
	})
	ui.Divider()
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		ui.DynamicOn(derive(func() int {
			i, ok := h.chosen()
			if ok {
				return i
			}
			return -1
		}).Get, func(i int) {
			if i < 0 || i >= len(h.set.Profiles) {
				uikit.EmptyState(locales.NoHostProfiles(), locales.PointHostsAtOtherMachines(), func() {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.PrimaryButton(locales.NewProfile()).OnClick(act(func() {
							a.newProfile("Default", "# address host…, or host = address; add @ App to limit a line to an app\n", "")
						}))
						uikit.SecondaryButton(locales.ImportSystemHosts()).OnClick(act(a.importSystemHosts))
					})
				})
				return
			}
			a.profileEditor(t, i)
		})
	})
}

// profileList is the profiles with their switches; dragging a row reorders
// them, which decides which wins.
func (a *app) profileList(t *ui.Theme) {
	h := &a.profiles
	chosen := following(func() string {
		if i, ok := h.chosen(); ok {
			return h.set.Profiles[i].Name
		}
		return ""
	}, func(name string) {
		if i := slices.IndexFunc(h.set.Profiles, func(p hosts.Profile) bool { return p.Name == name }); i >= 0 {
			h.choice = i
		}
	})
	list := uikit.DataList(collectionValues(func() []hosts.Profile { return h.set.Profiles }), func(p hosts.Profile) string { return p.Name }, func(p hosts.Profile, row ui.ListRow) {
		name := p.Name
		r := ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center))
		r.Children(func() {
			on := following(func() bool { return profileOn(h, name) }, func(on bool) {
				if i := slices.IndexFunc(h.set.Profiles, func(p hosts.Profile) bool { return p.Name == name }); i >= 0 {
					a.switchProfile(i, on)
				}
			})
			uikit.Switch(on).Label(locales.HostProfileNamed(name))
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				uikit.Body(name).Style(style.TextColor(t.Text), style.SingleLine(true))
				if p.URL != "" {
					uikit.Meta(derive(func() string { return profileFreshness(profileByName(h, name), h.fetching[name]) }).Get).
						Style(style.SingleLine(true))
				}
			})
			// The subscription mark sits with the trailing marks, so only the
			// names share the column the switch leaves.
			if p.URL != "" {
				uikit.Tip(uikit.Glyph(subscribeIcon), locales.SubscribedUrl(p.URL))
			}
			ui.Show(derive(func() bool {
				n := a.profileConflicts()[name]
				return n > 0 && profileOn(h, name)
			}).Get,

				func() {
					// A conflict is a state of the row, so the mark follows the
					// profile's switch.
					ui.DynamicOn(derive(func() int { return a.profileConflicts()[name] }).Get, func(n int) {
						uikit.Tip(ui.Box().Style(style.Width(7), style.Height(7), style.Radius(uikit.RadiusControl), style.Background(t.Warning)).
							Label(locales.ConflictCount(n)), locales.AHigherProfileMapsThe())
					})
				})
			uikit.Tip(uikit.Meta(fmt.Sprint(profileHosts(profileByName(h, name)))).Style(style.Font(uikit.FontMono), style.FontFeatures("tnum")), locales.HostsMapped())
			uikit.MoreMenu(locales.ProfileActions(name), func(m *ui.Menu) {
				actionMenu(m, []action{
					do("hosts.duplicate", locales.Duplicate(), func() {
						if i := profileIndex(h, name); i >= 0 {
							a.duplicateProfile(i)
						}
					}).in("edit"),
					do("hosts.refresh", locales.RefreshNow(), func() {
						if i := profileIndex(h, name); i >= 0 {
							a.refreshProfile(i)
						}
					}).when(p.URL != "" && !h.fetching[name], locales.OnlySubscribedRefresh()).in("edit"),
					do("hosts.delete", locales.Delete(), func() {
						if i := profileIndex(h, name); i >= 0 {
							a.deleteProfile(i)
						}
					}).in("danger"),
				})
			})
		})
	})
	list.Label(locales.HostProfiles()).Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceHair)))
	list.Select(chosen)
	list.Reorder(a.moveProfiles)
}

// profileIndex is the current place of a profile by name: a menu action holds
// the name, not a place that another change may have moved.
func profileIndex(h *hostsState, name string) int {
	return slices.IndexFunc(h.set.Profiles, func(p hosts.Profile) bool { return p.Name == name })
}

func profileByName(h *hostsState, name string) hosts.Profile {
	if i := profileIndex(h, name); i >= 0 {
		return h.set.Profiles[i]
	}
	return hosts.Profile{Name: name}
}

func profileOn(h *hostsState, name string) bool {
	return profileByName(h, name).On
}

// profileFreshness says when a subscription was last fetched.
func profileFreshness(p hosts.Profile, fetching bool) string {
	switch {
	case fetching:
		return locales.Updating()
	case p.Updated.IsZero():
		return locales.NotFetchedYet()
	}
	return locales.UpdatedAgo(sinceLabel(time.Since(p.Updated)))
}

func sinceLabel(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

// profileToSave is the profile Save writes: the chosen one, when it is local
// and its draft has changed.
func (a *app) profileToSave() (int, bool) {
	h := &a.profiles
	i, ok := h.chosen()
	if !ok {
		return 0, false
	}
	p := h.set.Profiles[i]
	st := h.editors[p.Name]
	return i, p.URL == "" && st != nil && documentText(st.Buffer) != p.Text
}

// profileEditor is the chosen profile: its name and switch, the hosts
// file with its problems and conflicts, and Save.
func (a *app) profileEditor(t *ui.Theme, i int) {
	h := &a.profiles
	p := h.set.Profiles[i]
	if h.nameFor != p.Name {
		h.name, h.nameFor = p.Name, p.Name
	}
	if h.urlFor != p.Name {
		h.url, h.urlFor = p.URL, p.Name
	}
	st := h.editors[p.Name]
	if st == nil {
		buf := editor.NewBuffer(p.Text)
		buf.SetLanguage(hostsLanguage)
		st = &editor.State{Buffer: buf, NoScrollPastEnd: true, Label: locales.HostsOf(p.Name),
			Placeholder: "10.0.3.21  api.example.com auth.example.com"}
		if h.editors == nil {
			h.editors = map[string]*editor.State{}
		}
		h.editors[p.Name] = st
	}
	st.ReadOnly = p.URL != ""
	// The editor outlives a rename, so the profile's name is asked of the set
	// as it is now rather than kept from the frame that made the row: Escape
	// and the switch must name the profile that is there.
	savedName := func() string {
		if name := h.profileName(i); name != "" {
			return name
		}
		return p.Name
	}
	uikit.FormRow(locales.ProfileName(), "", "", func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			name := bindField(&h.name)
			in := uikit.Input(name)
			// Escape puts the saved name back; Enter or leaving the field
			// renames the profile when the text changed.
			uikit.Committed(in, func() {
				if strings.TrimSpace(h.name) != savedName() {
					a.renameProfile(i, strings.TrimSpace(h.name))
				}
			})
			uikit.Reverted(in.Element, name, derive(savedName).Get)
			in.Label(locales.ProfileName()).Style(style.Grow(1), style.MaxWidth(320), style.Height(uikit.HeightControl))
			on := following(func() bool { return profileOn(h, savedName()) }, func(on bool) {
				a.switchProfile(i, on)
			})
			uikit.Switch(on).Label(locales.ProfileOn())
		})
	})
	a.hostTest(t)
	ui.Show(observeValue(func() bool { return p.URL != "" }).Get, func() {
		uikit.FormRow(locales.SubscriptionUrl(), "", "", func() {
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				url := bindField(&h.url)
				apply := func() {
					u := strings.TrimSpace(h.url)
					if u != p.URL && a.changeHosts(func(s *hosts.Set) { s.Profiles[i].URL, s.Profiles[i].Updated = u, time.Time{} }) {
						p.URL = u
					}
					a.refreshProfile(i)
				}
				in := uikit.Input(url).Placeholder("https://example.com/hosts")
				uikit.Committed(in, apply)
				uikit.SecondaryButtonBusy(locales.Refresh(), derive(func() bool { return h.fetching[p.Name] }).Get).OnClick(act(apply))
				in.Label(locales.SubscriptionUrl()).Style(style.Font(uikit.FontMono), style.Grow(1))
				uikit.Meta(derive(func() string { return profileFreshness(p, h.fetching[p.Name]) }).Get).Style(style.SingleLine(true))
			})
		})
	})
	// The marks follow the draft as it is typed and the saved profiles it
	// is checked against; a change to them shows in the model.
	type diagKey struct {
		version uint64
		rev     int
	}
	ui.Watch(derive(func() diagKey { return diagKey{st.Version(), int(a.profiles.rev)} }).Get, func(_, prev diagKey) {
		a.profileDiagnostics(st, i)
		if prev != (diagKey{}) {
			changed()
		}
	})
	theme := uikit.EditorThemeFor(t, st.Focused())
	pal := uikit.Colors(t)
	theme.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: pal.Info}
	theme.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: pal.MethodPatch}
	st.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	st.Theme = theme
	// The editor is as tall as its hosts, up to a point: a short file leaves
	// its annotations right below it instead of at the bottom of a large
	// empty box, and a long one still scrolls inside the cap.
	lines := max(1, st.Buffer.LineCount())
	height := min(float32(lines)*uikit.Scaled(uikit.TextBody)*1.5+16, 320)
	ui.Box().Style(style.Height(height), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusControl)).Children(func() {
		editor.View(st).Style(style.Grow(1), style.Width(style.Fill)).FocusRing(true)
	})
	ui.Show(observeValue(func() bool { return len(h.diag) > 0 }).Get, func() {
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			ui.For(collectionValues(func() []editor.Diagnostic { return h.diag }), func(d editor.Diagnostic) string {
				return fmt.Sprint(d.Start, d.End, d.Severity, d.Message)
			}, func(d editor.Diagnostic) {
				color, icon := t.Warning, checkWarnIcon
				if d.Severity == editor.SeverityError {
					color, icon = t.Danger, checkFailIcon
				}
				line := st.Buffer.Pos(d.Start).Line + 1
				message := locales.LineName(line, d.Message)
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
					ui.Icon(icon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(color))
					uikit.Tip(uikit.Caption(message).Style(style.TextColor(color), style.MaxLines(2)), message)
				})
			})
		})
	})
	ui.Spacer()
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		note := locales.ChangesApplyNewConnections()
		if p.URL != "" {
			note = locales.SubscriptionReadOnly()
		}
		uikit.Tip(uikit.Meta(note).Style(style.Grow(1), style.SingleLine(true)), note)
		ui.Row().Disabled(a.srv == nil).Children(func() {
			uikit.Tip(uikit.SecondaryButton(locales.DropOpenConnections()), locales.CloseTheClientsOpenConnections()).OnClick(act(a.dropConnections))
		})
		ui.Show(observeValue(func() bool { return p.URL == "" }).Get, func() {
			ui.Row().Disabled(derive(func() bool { _, modified := a.profileToSave(); return !modified }).Get).Children(func() {
				save := uikit.TipKeys(uikit.PrimaryButton(locales.Save()), locales.Save(), saveKeys()...)
				save.OnClick(act(func() { a.saveProfile(i) }))
			})
		})
	})
	// In the Tools window the menu's Save takes the key first.
	ui.Shortcut(ui.Cmd, ui.KeyS, act(func() {
		if _, modified := a.profileToSave(); modified {
			a.saveProfile(i)
		}
	}))
}

// hostTest asks the profiles that are on where a host goes.
func (a *app) hostTest(t *ui.Theme) {
	h := &a.profiles
	ui.Column().Style(style.Width(uikit.WidthWide), style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
		uikit.Input(bindField(&h.test)).Placeholder(locales.TestAHostApiExample()).Label(locales.TestAHost()).
			Style(style.Font(uikit.FontMono), style.Width(style.Fill))
		host := derive(func() string { return strings.TrimSpace(h.test) }).Get
		ui.Show(derive(func() bool { return host() != "" }).Get, func() {
			ui.DynamicOn(derive(host).Get, func(host string) {
				if r, ok := hosts.Lookup(h.set.Rules(), host, ""); ok {
					uikit.Meta(locales.MappedRule(r.IP.String(), r.Profile, r.Line)).Style(style.Font(uikit.FontMono), style.SingleLine(true))
					return
				}
				uikit.Meta(locales.NotMappedResolvedAsUsual()).Style(style.SingleLine(true))
			})
		})
	})
}

// profileDiagnostics underlines the lines that map nothing and marks those
// another profile that is on hides or is hidden by. They are worked out
// again only when the draft or the profiles change.
func (a *app) profileDiagnostics(st *editor.State, i int) {
	h := &a.profiles
	p := h.set.Profiles[i]
	version := st.Buffer.Version()
	if h.diagFor.name == p.Name && h.diagFor.version == version && h.diagFor.rev == h.rev {
		return
	}
	h.diagFor.name, h.diagFor.version, h.diagFor.rev = p.Name, version, h.rev
	text := st.Buffer.String()
	lineRange := func(n int) (int, int) {
		start := st.Buffer.Offset(editor.Pos{Line: n - 1})
		return start, start + len(st.Buffer.Line(n-1))
	}
	var ds []editor.Diagnostic
	_, problems := hosts.Parse(text)
	for _, problem := range problems {
		start, end := lineRange(problem.Line)
		ds = append(ds, editor.Diagnostic{Start: start, End: end, Severity: editor.SeverityError, Message: problem.Message})
	}
	if p.On {
		// The draft as it would apply, against the others as saved.
		set := h.set
		set.Profiles = append([]hosts.Profile(nil), h.set.Profiles...)
		set.Profiles[i].Text = text
		for _, conflict := range set.Conflicts() {
			var mine, other hosts.Rule
			var message string
			switch p.Name {
			case conflict.Loser.Profile:
				mine, other = conflict.Loser, conflict.Winner
				message = fmt.Sprintf("%s wins (%s)", where(other, p.Name), other.IP)
			case conflict.Winner.Profile:
				mine, other = conflict.Winner, conflict.Loser
				message = fmt.Sprintf("overrides %s (%s)", where(other, p.Name), other.IP)
			default:
				continue
			}
			start, end := lineRange(mine.Line)
			ds = append(ds, editor.Diagnostic{Start: start, End: end, Severity: editor.SeverityWarning, Message: message})
		}
	}
	st.SetDiagnostics(version, ds)
	st.SetInlays(nil)
	h.diag = ds
}

// where names a conflicting line: its profile, or its line in this one.
func where(r hosts.Rule, current string) string {
	if r.Profile == current {
		return fmt.Sprintf("line %d", r.Line)
	}
	return fmt.Sprintf("%s line %d", r.Profile, r.Line)
}

// hostsLanguage highlights hosts files: comments, addresses, = and the apps
// after @.
var hostsLanguage = &editor.Language{
	Name:        "Hosts",
	Extensions:  []string{".hosts"},
	LineComment: "#",
	Tokenizer: editor.TokenizerFunc(func(line string, state uint64, tokens []editor.Token) ([]editor.Token, uint64) {
		code, _, commented := strings.Cut(line, "#")
		spec, _, scoped := strings.Cut(code, "@")
		at := 0
		emit := func(end int, kind editor.TokenKind) {
			if end > at {
				tokens = append(tokens, editor.Token{End: end, Kind: kind})
				at = end
			}
		}
		for at < len(spec) {
			start := at
			switch r := rune(spec[at]); {
			case r == '=':
				emit(at+1, editor.TokenOperator)
			case unicode.IsSpace(r):
				end := start
				for end < len(spec) && unicode.IsSpace(rune(spec[end])) {
					end++
				}
				emit(end, editor.TokenText)
			default:
				end := start
				for end < len(spec) && spec[end] != '=' && !unicode.IsSpace(rune(spec[end])) {
					end++
				}
				kind := editor.TokenText
				if net.ParseIP(spec[start:end]) != nil {
					kind = editor.TokenNumber
				}
				emit(end, kind)
			}
		}
		if scoped {
			emit(len(code), editor.TokenKeyword)
		}
		if commented {
			emit(len(line), editor.TokenComment)
		}
		return tokens, 0
	}),
}
