package app

// Tools is the window for what changes traffic and is switched often: rules,
// scenarios, rule scripts, Host profiles and mocks. It shares the main
// window's state, as Settings does.

import (
	"fmt"
	"net"
	"strings"
	"time"
	"unicode"

	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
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
	}{{"rules", rulesIcon, locales.Rules()}, {"scenarios", layersIcon, locales.Scenarios()}, {"scripts", scriptsIcon, locales.Scripts()},
		{"hosts", hostsIcon, locales.HostProfiles()}, {"mocks", mocksIcon, locales.Mocks()}, {"git", gitIcon, locales.Git()}}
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
	case "rules", "mocks":
		a.rulesPage(t, top, active)
	case "scenarios":
		a.scenariosPage(t, top, active)
	case "scripts":
		a.scriptsPage(t, top, active)
	case "git":
		a.gitPage(t, top, active)
	default:
		a.hostProfilesPage(t, top)
	}
}

var mocksIcon = lucide.Server()

// hostProfilesPage is the profiles in priority order beside the chosen one's
// hosts file.
func (a *app) hostProfilesPage(t *ui.Theme, top float32) {
	c := ui.Current()
	h := &a.profiles
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, _ := c.Size()
	listWidth := float32(268)
	if width < 1000 {
		listWidth = 220
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(listWidth), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			uikit.Heading(locales.HostProfiles()).TextColor(t.Text).Grow(1)
			if uikit.RowIconButton(locales.NewProfile(), locales.NewProfile(), plusIcon).Clicked() {
				if a.newProfile("Untitled", "", "") {
					h.nameFor = "" // the name field takes the new one
				}
			}
		})
		ui.Row().Children(func() { a.hostsMode() })
		caption := locales.HigherProfilesWin()
		if h.set.Exclusive {
			caption = locales.TurningOneOn()
		}
		uikit.Meta(caption)
		if h.problem != nil {
			uikit.ErrorText(locales.ReadOnlyReason(h.problem.Error())).MaxLines(3)
		}
		a.profileList(t)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
			if uikit.Tip(uikit.CompactButton(locales.ImportSystemHosts()), locales.CopySystemHosts(hosts.SystemFile())).Clicked() {
				a.importSystemHosts()
			}
			if uikit.Tip(uikit.CompactButton(locales.SubscribeToUrl()), locales.AProfileFetchedFromA()).Clicked() {
				a.newProfile("Subscription", "", "https://")
				h.nameFor, h.urlFor = "", ""
			}
		})
	})
	ui.Divider()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		i, ok := h.chosen()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !ok {
			uikit.EmptyState(locales.NoHostProfiles(), locales.PointHostsAtOtherMachines(), func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					if uikit.PrimaryButton(locales.NewProfile()).Clicked() {
						a.newProfile("Default", "# address host…, or host = address; add @ App to limit a line to an app\n", "")
					}
					if uikit.SecondaryButton(locales.ImportSystemHosts()).Clicked() {
						a.importSystemHosts()
					}
				})
			})
			return
		}
		a.profileEditor(t, i)
	})
}

// profileList is the profiles with their switches; dragging a row reorders
// them, which decides which wins.
func (a *app) profileList(t *ui.Theme) {
	h := &a.profiles
	conflicts := a.profileConflicts()
	h.list.Selected = &h.choice
	h.list.Key = func(i int) any { return h.set.Profiles[i].Name }
	h.list.Label = func(i int) string { return h.set.Profiles[i].Name }
	h.list.Reorder = a.moveProfiles
	var run func()
	uikit.DataList(&h.list, len(h.set.Profiles), func(row ui.ListRow) {
		p := h.set.Profiles[row.Index]
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		r := ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center))
		r.Children(func() {
			on := p.On
			if uikit.Switch(&on).Label(locales.HostProfileNamed(p.Name)).Changed() {
				a.switchProfile(row.Index, on)
			}
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				uikit.Body(p.Name).TextColor(t.Text).SingleLine()
				if p.URL != "" {
					uikit.Meta(profileFreshness(p, h.fetching[p.Name])).SingleLine()
				}
			})
			// The subscription mark sits with the trailing marks, so only the
			// names share the column the switch leaves.
			if p.URL != "" {
				uikit.Tip(uikit.Glyph(subscribeIcon), locales.SubscribedUrl(p.URL))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if n := conflicts[p.Name]; n > 0 && p.On {
				// TODO(mygo 1.0): .Background(t.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				uikit.Tip(ui.Box().Size(7, 7).Style(style.Radius(uikit.RadiusControl), style.Background(t.Warning)).
					Label(locales.ConflictCount(n)), locales.AHigherProfileMapsThe())
			}
			uikit.Tip(uikit.Meta(fmt.Sprint(profileHosts(p))).Font(uikit.FontMono).FontFeatures("tnum"), locales.HostsMapped())
			uikit.MoreMenu(locales.ProfileActions(p.Name), func(m *ui.Menu) {
				actionMenu(m, []action{
					do("hosts.duplicate", locales.Duplicate(), func() { run = func() { a.duplicateProfile(row.Index) } }).in("edit"),
					do("hosts.refresh", locales.RefreshNow(), func() { run = func() { a.refreshProfile(row.Index) } }).
						when(p.URL != "" && !h.fetching[p.Name], locales.OnlySubscribedRefresh()).in("edit"),
					do("hosts.delete", locales.Delete(), func() { run = func() { a.deleteProfile(row.Index) } }).in("danger"),
				})
			})
		})
	}).Label(locales.HostProfiles()).Grow(1).MinHeight(0).Gap(t.Space(uikit.SpaceHair))
	// Insertion and deletion change the rows the list is building.
	if run != nil {
		run()
	}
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

// profileEditor is the chosen profile: its name and switch, the hosts
// file with its problems and conflicts, and Save.
func (a *app) profileEditor(t *ui.Theme, i int) {
	c := ui.Current()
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
	uikit.FormRow(locales.ProfileName(), "", "", func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			name := uikit.Input(&h.name).Label(locales.ProfileName()).Grow(1).MaxWidth(320).Height(uikit.HeightControl)
			switch {
			case uikit.Reverted(name, &h.name, p.Name):
			case uikit.Committed(name):
				a.renameProfile(i, strings.TrimSpace(h.name))
			}
			on := p.On
			if uikit.Switch(&on).Label(locales.ProfileOn()).Changed() {
				a.switchProfile(i, on)
			}
		})
	})
	a.hostTest(t)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if p.URL != "" {
		uikit.FormRow(locales.SubscriptionUrl(), "", "", func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				in := uikit.Input(&h.url).Label(locales.SubscriptionUrl()).Placeholder("https://example.com/hosts").Font(uikit.FontMono).Grow(1)
				refresh := uikit.SecondaryButtonBusy(locales.Refresh(), h.fetching[p.Name])
				if in.Submitted() || refresh.Clicked() {
					url := strings.TrimSpace(h.url)
					if url != p.URL && a.changeHosts(func(s *hosts.Set) { s.Profiles[i].URL, s.Profiles[i].Updated = url, time.Time{} }) {
						p.URL = url
					}
					a.refreshProfile(i)
				}
				uikit.Meta(profileFreshness(p, h.fetching[p.Name])).SingleLine()
			})
		})
	}
	a.profileDiagnostics(st, i)
	theme := uikit.EditorThemeFor(t, st.Focused())
	pal := uikit.Colors(t)
	theme.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: pal.Info}
	theme.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: pal.MethodPatch}
	st.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	st.Theme = theme
	// The editor is as tall as its hosts, up to a point: a short file leaves
	// its annotations right below it instead of at the bottom of a large
	// empty box, and a long one still scrolls inside the cap.
	lines := max(1, st.Buffer.LineCount())
	height := min(float32(lines)*uikit.Scaled(uikit.TextBody)*1.5+16, 320)
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Height(height), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusControl)).Children(func() {
		editor.View(st).Grow(1).FillWidth().FocusRing(true)
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(h.diag) > 0 {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			for _, d := range h.diag {
				color, icon := t.Warning, checkWarnIcon
				if d.Severity == editor.SeverityError {
					color, icon = t.Danger, checkFailIcon
				}
				line := st.Buffer.Pos(d.Start).Line + 1
				message := locales.LineName(line, d.Message)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
					// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(icon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(color))
					uikit.Tip(uikit.Caption(message).TextColor(color).MaxLines(2), message)
				})
			}
		})
	}
	ui.Spacer()
	_, modified := a.profileToSave()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		note := locales.ChangesApplyNewConnections()
		if p.URL != "" {
			note = locales.SubscriptionReadOnly()
		}
		uikit.Tip(uikit.Meta(note).Grow(1).SingleLine(), note)
		ui.Row().Disabled(a.srv == nil).Children(func() {
			if uikit.Tip(uikit.SecondaryButton(locales.DropOpenConnections()), locales.CloseTheClientsOpenConnections()).Clicked() {
				a.dropConnections()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if p.URL == "" {
			ui.Row().Disabled(!modified).Children(func() {
				save := uikit.TipKeys(uikit.PrimaryButton(locales.Save()), locales.Save(), saveKeys()...)
				save.OnClick(func() { a.saveProfile(i) })
			})
		}
	})
	if modified {
		// In the Tools window the menu's Save takes the key first.
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyS, func() { a.saveProfile(i) })
	}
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
	return i, p.URL == "" && st != nil && st.Buffer.String() != p.Text
}

// hostTest asks the profiles that are on where a host goes.
func (a *app) hostTest(t *ui.Theme) {
	h := &a.profiles
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(uikit.WidthWide), style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
		uikit.Input(&h.test).Label(locales.TestAHost()).Placeholder(locales.TestAHostApiExample()).Font(uikit.FontMono).FillWidth()
		host := strings.TrimSpace(h.test)
		if host == "" {
			return
		}
		if r, ok := hosts.Lookup(h.set.Rules(), host, ""); ok {
			uikit.Meta(locales.MappedRule(r.IP.String(), r.Profile, r.Line)).Font(uikit.FontMono).SingleLine()
			return
		}
		uikit.Meta(locales.NotMappedResolvedAsUsual()).SingleLine()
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
