package app

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// The right sidebar's panels, in the order its icon row shows them.
const (
	rightVariables = iota
	rightCode
	rightInfo
	rightRuns
	rightExamples
)

// rightSidebarState is the request workspace's third column: whether it is
// open, its width, the mode chosen in it and the panels' own state.
type rightSidebarState struct {
	open  bool
	width float32
	// tab is Variables, Code, Info, Runs or Examples; it is remembered while
	// the app runs.
	tab int
	// chosen records a panel the person picked this session. Until then the
	// active document decides the panel: saved requests open Runs, drafts and
	// captured flows Variables. defaultDoc is the document whose default was
	// applied, so a later tick does not undo a panel set after it opened.
	chosen     bool
	defaultDoc int
	// codeFormat is the snippet language chosen in Code, and codeKeep leaves
	// {{variables}} as written rather than resolving them for display.
	codeFormat string
	codeKeep   bool
	codeWrap   bool
	// codeView is rebuilt when the snippet text changes.
	codeView  *editor.State
	copyFlash uikit.CopyFlash
	// varsExpanded opens the All variables groups by scope; a group starts
	// folded, as the mockup shows them.
	varsExpanded map[string]bool
	// split is the room the request pane gets while the sidebar is open. It
	// is derived from width when the sidebar opens and after a drag.
	split      float32
	splitReady bool
	splitWidth float32
}

// rightSidebarShown: the third column belongs to a request tab, as VS Code's
// secondary side bar belongs to its editor.
func (a *app) rightSidebarShown() bool {
	return a.rightSidebar.open && a.page == pageRequest && a.requestDocument != nil
}

// clampRightSidebar keeps the column readable and leaves the request most of
// the window.
func clampRightSidebar(w float32) float32 {
	return min(max(w, 220), 520)
}

// rightSidebarSplit lays the request beside the third column. The split's
// size is the sidebar's own width, so the request pane takes or gives the
// room when the window changes; a drag moves the sidebar itself and updates
// the width settings carries.
func (a *app) rightSidebarSplit(main func()) {
	s := &a.rightSidebar
	available := a.workspaceWidth()
	s.width = clampRightSidebar(cmp.Or(s.width, 280))
	width := bound(&s.width)
	ui.Watch(width.Get, func(v, _ float32) {
		s.width = clampRightSidebar(v)
		s.split = a.workspaceWidth() - s.width - 1
	})
	s.split, s.splitReady, s.splitWidth = available-s.width-1, true, available
	sp := uikit.Split(width, main, func() { a.rightSidebarView() }).Second().Reset(280)
	sp.Limits(ui.SplitLimits{SecondMin: 220, SecondMax: 520}).Element.
		Style(style.Grow(1), style.Height(style.Fill))
	a.bottom.join(&panelSeam{
		position: func() ui.Rect { r := sp.Bounds(); r.X += r.W - width.Peek(); return r },
		start: func() func(float32) {
			initial := width.Peek()
			return func(dx float32) { width.Set(clampRightSidebar(initial - dx)) }
		},
		reset: func() { width.Set(280) },
	})
}

// defaultRightSidebarPanel picks the panel before the person chooses one:
// a saved request opens Runs, while drafts and captured flows keep Variables.
func (a *app) defaultRightSidebarPanel() {
	s := &a.rightSidebar
	d := a.requestDocument
	if s.chosen || d == nil || s.defaultDoc == d.id {
		return
	}
	s.defaultDoc = d.id
	s.tab = rightVariables
	if d.savedKey != "" {
		s.tab = rightRuns
	}
}

// rightSidebarPanelKey names the panel the column shows and what makes that
// panel's content anew: the snippet's format and whether it keeps variables,
// the variables panel's rows, and the tab itself.
type rightSidebarPanelKey struct {
	tab    int
	format string
	keep   bool
	wrap   bool
	vars   string
}

// rightSidebarPanel names the panel to show now, with the content that makes
// the panel's body anew when it changes.
func (a *app) rightSidebarPanel() rightSidebarPanelKey {
	s := &a.rightSidebar
	key := rightSidebarPanelKey{tab: s.tab, format: s.codeFormat, keep: s.codeKeep, wrap: s.codeWrap}
	if s.tab == rightVariables {
		key.vars = a.rightSidebarVariablesKey()
	}
	return key
}

// rightSidebarView is the column's own surface and its icon tabs.
func (a *app) rightSidebarView() {
	c := ui.Current()
	t := c.Theme()
	s := &a.rightSidebar
	a.defaultRightSidebarPanel()
	items := []uikit.ModeItem{
		{Icon: lucide.Braces(), Label: locales.Variables()},
		{Icon: lucide.Code(), Label: locales.Code()},
		{Icon: lucide.Info(), Label: locales.Info()},
		{Icon: sendHistoryIcon, Label: locales.RequestHistory()},
		{Icon: exampleIcon, Label: locales.Examples()},
	}
	ui.Column().Style(style.Height(style.Fill), style.Overflow(style.Clip), style.Background(uikit.P.Window), style.BorderColor(uikit.P.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			tab := bound(&s.tab)
			uikit.ModeSwitch(tab, items...)
			// A panel the person picked stays, overriding the document's
			// default.
			ui.Watch(tab.Get, func(v, was int) {
				if v != was {
					s.chosen = true
				}
			})
		})
		ui.DynamicOn(seeing(a.rightSidebarPanel).Get, func(key rightSidebarPanelKey) {
			switch key.tab {
			case rightCode:
				a.rightSidebarCode(t)
			case rightInfo:
				a.rightSidebarInfo(t)
			case rightRuns, rightExamples:
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceM))).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						if key.tab == rightRuns {
							a.rightSidebarRuns(t)
						} else {
							a.rightSidebarExamples(t)
						}
					})
				})
			default:
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceM))).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						a.rightSidebarVariables(t)
					})
				})
			}
		})
	})
}

// scopeBadge is a scope's one-letter mark: E environment, C collection,
// F folder, G globals, V vault, D dynamic.
func scopeBadge(letter, label string) {
	box := ui.Box().Style(style.Width(14), style.Height(14), style.Radius(3), style.Background(uikit.P.Muted), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
	box.Children(func() {
		uikit.Meta(letter).Style(style.FontSize(uikit.Scaled(uikit.TextMeta)), style.TextColor(style.Palette.TextMuted))
	})
	uikit.Tip(box, label)
}

// rightSidebarVariablesKey names what the Variables panel shows, so the
// panel is made again when a name, its value, its scope or an open group
// changes, and kept as the request is edited otherwise.
func (a *app) rightSidebarVariablesKey() string {
	d := a.requestDocument
	if d == nil {
		return ""
	}
	r := d.value()
	set := a.variableHintSet(r.Collection)
	var b strings.Builder
	for _, row := range r.ResolveVariables(a.inheritance(r.Collection), a.activeVars(), nil) {
		value, _ := a.hintValueText(set, row.Name, row.Value)
		hint, _ := set.hint(row.Name)
		fmt.Fprintf(&b, "%s\x00%s\x00", hint.source(), hint.Overridden)
		fmt.Fprintf(&b, "%s\x00%s\x00%t\x00%s\n", row.Name, row.Source, row.Missing || row.Source == "Missing", value)
	}
	for _, group := range a.rightSidebarVariableGroups(set) {
		fmt.Fprintf(&b, "g\x00%s\x00%t\n", group.key, a.rightSidebar.varsExpanded[group.key])
		for _, hint := range group.hints {
			value, _ := a.hintValueText(set, hint.Name, hint.Value)
			fmt.Fprintf(&b, "h\x00%s\x00%s\n", hint.Name, value)
		}
	}
	return b.String()
}

// scopeOfSource maps a resolved variable's source onto the badge and the
// scope's own name. The environment's values come back as Run input from
// request.ResolveVariables, as the request panel already renames them.
func (a *app) scopeOfSource(source string) (letter, label string) {
	switch {
	case source == "Run input":
		name := cmp.Or(a.activeEnv, locales.NoEnvironment())
		return "E", locales.KindPath(locales.Environment(), name)
	case strings.HasPrefix(source, "Collection:"):
		path := strings.TrimSpace(strings.TrimPrefix(source, "Collection:"))
		if strings.Contains(path, "/") {
			return "F", locales.KindPath(locales.FolderName(), path)
		}
		return "C", locales.KindPath(locales.Collection(), path)
	case source == "Global":
		return "G", locales.ScopeGlobal()
	case source == "Vault":
		return "V", locales.ScopeVault()
	case source == "Dynamic":
		return "D", locales.ScopeDynamic()
	case source == "Data file", source == "Pre-request script":
		return "D", source
	}
	return "?", source
}

// rightSidebarVariables lists what the request uses and every variable the
// request's scopes offer. A missing name can be added where a send would
// look for it, then its editor opens on that value.
func (a *app) rightSidebarVariables(t *ui.Theme) {
	d := a.requestDocument
	if d == nil {
		return
	}
	r := d.value()
	in := a.inheritance(r.Collection)
	set := a.variableHintSet(r.Collection)
	rows := r.ResolveVariables(in, a.activeVars(), nil)
	uikit.BodyStrong(locales.VariablesInRequest())
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		if len(rows) == 0 {
			uikit.Hint(locales.NoReferencedVariablesInThis())
			return
		}
		for _, row := range rows {
			letter, label := a.scopeOfSource(row.Source)
			undefined := row.Missing || row.Source == "Missing"
			hint, known := set.hint(row.Name)
			if known && !undefined {
				letter, label = a.scopeBadgeForScope(hint.Scope)
			}
			ui.Row().Style(style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceXS)), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
				if undefined {
					warn := ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
					warn.Children(func() {
						uikit.Meta("!").Style(style.TextColor(style.Palette.Warning))
					})
				} else {
					scopeBadge(letter, label)
				}
				uikit.Tip(uikit.DataMeta(row.Name).Style(style.MinWidth(0), style.SingleLine(true)), row.Name)
				if undefined {
					uikit.Tip(uikit.Meta(locales.NotDefinedInAnyScope()).Style(style.TextColor(style.Palette.Warning), style.SingleLine(true), style.Grow(1), style.MinWidth(0)), locales.NotDefinedInAnyScope())
					uikit.LinkButton(locales.Add()).OnClick(act(func() { a.addVariableFromSidebar(row.Name) }))
					return
				}
				ui.Spacer()
				if edit := a.scopeEditor(hint.Scope, row.Name); edit != nil {
					uikit.LinkButton(locales.EditScope()).Label(locales.EditVariableNamed(row.Name)).OnClick(act(edit))
				}
			})
			if undefined {
				continue
			}
			value, ink := a.hintValueText(set, row.Name, row.Value)
			uikit.Tip(uikit.DataMeta(value).Style(style.PaddingStart(t.Space(uikit.SpaceXS)), style.TextColor(ink), style.SingleLine(true)), value)
			if known {
				uikit.Meta(hint.source()).Style(style.PaddingStart(t.Space(uikit.SpaceXS)))
				if hint.Overridden != "" {
					uikit.Meta(locales.VariableOverrides(hint.Overridden)).Style(style.PaddingStart(t.Space(uikit.SpaceXS)))
				}
			}
		}
	})

	uikit.BodyStrong(locales.AllVariables())
	groups := a.rightSidebarVariableGroups(set)
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		if len(groups) == 0 {
			uikit.Hint(locales.NoReferencedVariablesInThis())
			return
		}
		for _, group := range groups {
			open := a.rightSidebar.varsExpanded[group.key]
			arrow := statusMoreIcon
			if open {
				arrow = chevronIcon
			}
			row := ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceXS)), style.Gap(t.Space(uikit.SpaceS)), style.Radius(uikit.RadiusControl), style.Align(style.Center),
				style.Hover(style.Background(uikit.P.MutedHover)))
			row.Children(func() {
				ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).Children(func() {
					ui.Icon(arrow).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
				})
				scopeBadge(group.letter, group.label)
				uikit.Caption(group.label).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				uikit.Meta(fmt.Sprint(len(group.hints))).Style(style.FontFeatures("tnum"), style.NoShrink(true))
				if group.edit != nil {
					uikit.LinkButton(locales.EditScope()).OnClick(act(func() { group.edit() }))
				}
			})
			row.OnClick(act(func() {
				a.toggleVarsGroup(group.key)
			}))
			if open {
				ui.Column().Style(style.Width(style.Fill), style.PaddingStart(t.Space(uikit.SpaceL)), style.BorderColor(uikit.P.Border), style.Gap(t.Space(uikit.SpaceXS)), style.BorderWidth(0, 0, 0, 1)).Children(func() {
					for _, hint := range group.hints {
						ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
							uikit.DataMeta(hint.Name).Style(style.NoShrink(true), style.MaxWidth(110), style.SingleLine(true))
							value, ink := a.hintValueText(set, hint.Name, hint.Value)
							uikit.Tip(uikit.DataMeta(value).Style(style.TextColor(ink), style.SingleLine(true), style.Grow(1), style.MinWidth(0)), value)
						})
					}
				})
			}
		}
	})
}

func (a *app) toggleVarsGroup(key string) {
	if a.rightSidebar.varsExpanded == nil {
		a.rightSidebar.varsExpanded = map[string]bool{}
	}
	a.rightSidebar.varsExpanded[key] = !a.rightSidebar.varsExpanded[key]
}

// hintValueText is what a variable's value reads as in the sidebar: masked
// for a credential or the vault, empty as a dash, and otherwise the value.
func (a *app) hintValueText(set variableSet, name, fallback string) (string, style.Color) {
	hint, ok := set.hint(name)
	if ok {
		if hint.Vault || hint.Sensitive {
			return "••••••", style.Palette.TextMuted
		}
		if hint.Value != "" {
			return oneLine(hint.Value), style.Palette.TextMuted
		}
	}
	if fallback != "" {
		return oneLine(fallback), style.Palette.TextMuted
	}
	return locales.EmptyValue(), style.Palette.TextMuted
}

type rightSidebarGroup struct {
	key    string
	letter string
	label  string
	hints  []variableHint
	edit   func()
}

// rightSidebarVariableGroups groups every defined variable by its scope, in
// the completion list's nearest-first order.
func (a *app) rightSidebarVariableGroups(set variableSet) []rightSidebarGroup {
	var groups []rightSidebarGroup
	index := map[string]int{}
	for _, hint := range set.list {
		if !hint.Defined || hint.Dynamic {
			continue
		}
		key := hint.Scope
		at, ok := index[key]
		if !ok {
			letter, label := a.scopeBadgeForScope(hint.Scope)
			group := rightSidebarGroup{key: key, letter: letter, label: label, edit: a.scopeEditor(hint.Scope, "")}
			groups = append(groups, group)
			at = len(groups) - 1
			index[key] = at
		}
		groups[at].hints = append(groups[at].hints, hint)
	}
	for i := range groups {
		slices.SortFunc(groups[i].hints, func(x, y variableHint) int { return strings.Compare(x.Name, y.Name) })
	}
	return groups
}

func (a *app) scopeBadgeForScope(scope string) (letter, label string) {
	kind, path, _ := strings.Cut(scope, " · ")
	switch kind {
	case "Environment":
		return "E", locales.KindPath(locales.Environment(), path)
	case "Collection":
		return "C", locales.KindPath(locales.Collection(), path)
	case "Folder":
		return "F", locales.KindPath(locales.FolderName(), path)
	case "Global":
		return "G", locales.ScopeGlobal()
	case "Vault":
		return "V", locales.ScopeVault()
	case "Dynamic":
		return "D", locales.ScopeDynamic()
	}
	return "?", scope
}

// scopeEditor opens the editor the scope already has: the environment
// dialog, the folder's settings, the globals or the vault.
func (a *app) scopeEditor(scope, name string) func() {
	kind, path, _ := strings.Cut(scope, " · ")
	switch kind {
	case "Environment":
		return func() {
			a.editEnvironment(path)
			a.varsOpen, a.varsFocus = true, name
		}
	case "Collection", "Folder":
		return func() {
			a.openFolder(path)
			a.folderUI.tab, a.folderUI.focus = 2, name
		}
	case "Global":
		return func() {
			a.editGlobals()
			a.varsOpen, a.varsFocus = true, name
		}
	case "Vault":
		return func() { a.openVault() }
	}
	return nil
}

// addVariableFromSidebar adds an undefined name where a send would look:
// the active environment, otherwise the request's collection, otherwise
// globals. It reuses the quick fix's writers and opens that editor.
func (a *app) addVariableFromSidebar(name string) {
	d := a.requestDocument
	if d == nil || name == "" {
		return
	}
	if a.envsProblem != "" {
		a.warn(locales.VariablesNotSaved(a.envsProblem))
		return
	}
	collection := d.composeCollection
	if a.activeEnv != "" {
		if err := a.addQuickFixEnvVariable(a.activeEnv, name); err != nil {
			a.fail(locales.Variables(), err)
			return
		}
		a.editEnvironment(a.activeEnv)
		a.varsOpen, a.varsFocus = true, name
		return
	}
	root := collectionRoot(collection)
	if root != "" {
		if err := a.addQuickFixFolderVariable(root, name); err != nil {
			a.fail(locales.Variables(), err)
			return
		}
		a.openFolder(root)
		a.folderUI.tab, a.folderUI.focus = 2, name
		return
	}
	globals := maps.Clone(a.globals)
	if globals == nil {
		globals = map[string]string{}
	}
	globals[name] = ""
	f := a.localEnvs()
	f.Globals = globals
	if err := a.saveEnvFile(f); err != nil {
		a.fail(locales.Variables(), err)
		return
	}
	a.globals = globals
	a.editGlobals()
	a.varsOpen, a.varsFocus = true, name
}

// sidebarSnippet is what the Code panel shows: the text rendered with the
// credentials masked, the text a copy takes, and why neither could be made.
type sidebarSnippet struct {
	display, copy, problem string
}

// rightSidebarCode is the generated snippet: its format, a copy action and
// the request rendered in the editor's syntax colors. The snippet follows the
// draft as it is edited.
func (a *app) rightSidebarCode(t *ui.Theme) {
	d := a.requestDocument
	if d == nil {
		return
	}
	s := &a.rightSidebar
	if s.codeFormat == "" {
		s.codeFormat = requestCopyFormats[0].format
	}
	snippet := seeing(func() sidebarSnippet {
		display, copyText, problem := a.rightSidebarSnippet(d)
		return sidebarSnippet{display: display, copy: copyText, problem: problem}
	})
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
			uikit.Select(bound(&s.codeFormat), codeLanguages).Label(locales.CodeLanguage()).Style(style.Grow(1), style.MinWidth(0))
			copy := uikit.ToolbarButton(locales.Copy(), locales.Copy(), false).
				Disabled(func() bool { return snippet.Get().copy == "" }).
				Style(style.Width(uikit.HeightControl), style.Height(uikit.HeightControl), style.Padding(0), style.Justify(style.Center))
			copy.Children(func() {
				ui.Show(see(func() bool { return s.copyFlash.Showing() }), func() {
					ui.Icon(lucide.Check()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(uikit.P.Success))
				}, func() {
					ui.Icon(lucide.Copy()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
				})
			})
			copy.OnClick(act(func() {
				if text := snippet.Get().copy; text != "" {
					a.copyText(s.codeFormat, func() (string, error) { return text, nil })
					s.copyFlash.Copied()
				}
			}))
		})

		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Checkbox(bound(&s.codeKeep), locales.KeepVariables())
			uikit.Checkbox(bound(&s.codeWrap), locales.CodeWrap())
		})
		ui.Show(func() bool { return snippet.Get().problem != "" }, func() {
			s.codeView = nil
			uikit.ErrorText(func() string { return snippet.Get().problem })
		}, func() {
			first := snippet.Get()
			buf := editor.NewBuffer(first.display)
			if language := codeLanguage(s.codeFormat); language != "" {
				buf.SetLanguage(editor.LanguageNamed(language))
			}
			s.codeView = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: s.codeWrap,
				LineNumbers: editor.LineNumbersOff, NoFolding: true, NoIndentGuides: true, Label: locales.CodeNamed(s.codeFormat)}
			ui.Watch(snippet.Get, func(v, was sidebarSnippet) {
				if v.display == was.display || s.codeView == nil {
					return
				}
				buf := editor.NewBuffer(v.display)
				if language := codeLanguage(s.codeFormat); language != "" {
					buf.SetLanguage(editor.LanguageNamed(language))
				}
				s.codeView.Buffer = buf
				s.codeView.Refresh()
			})
			requestCodeEditor(s.codeView).Style(style.Grow(1), style.MinHeight(0))
			ui.Show(func() bool { v := snippet.Get(); return v.display != v.copy }, func() {
				uikit.SecondaryButton(locales.CodeCopyShown()).OnClick(act(func() {
					text := snippet.Get().display
					a.copyText(locales.CodeCopyShown(), func() (string, error) { return text, nil })
				}))
				uikit.Hint(locales.CodeCopyHint())
			})
			uikit.Hint(see(func() string {
				if s.codeKeep {
					return locales.CodeKeepCaption()
				}
				return locales.CodeCopyResolvedCaption(cmp.Or(a.activeEnv, locales.NoEnvironment()))
			}))
		})
	})
}

// rightSidebarSnippet renders the current format for the panel. Curl is
// written the way Postman writes it: one argument per line, without the
// exact-replay flags or header suppression the Copy as path uses. Other
// languages use their own snippet writers.
func (a *app) rightSidebarSnippet(d *requestDocument) (display, copyText, problem string) {
	s := &a.rightSidebar
	var vars map[string]string
	if !s.codeKeep {
		vars = a.inheritance(d.composeCollection).Values(a.activeVars())
	}
	req, err := a.draftPreparedWith(d, vars)
	if err != nil {
		return "", "", err.Error()
	}
	text, err := sidebarSnippetText(req, s.codeFormat)
	if err != nil {
		return "", "", err.Error()
	}
	masked := a.maskPreparedSecrets(req)
	shown, err := sidebarSnippetText(masked, s.codeFormat)
	if err != nil {
		return "", "", err.Error()
	}
	return shown, text, ""
}

// sidebarSnippetText writes the panel's copy of a request. A curl command is
// clean and readable rather than an exact replay: empty headers are left out,
// the hop-by-hop headers are removed, and each argument has its own line.
func sidebarSnippetText(req *request.Prepared, format string) (string, error) {
	clean := cleanSidebarPrepared(req)
	switch format {
	case "cURL":
		return sidebarCurl(clean, false), nil
	case "cURL (CMD)":
		return sidebarCurl(clean, true), nil
	}
	return request.Snippet(format, clean)
}

// cleanSidebarPrepared drops the header entries an authored request carries
// with no value. An empty value is curl's suppression syntax, not something a
// person writes in a snippet.
func cleanSidebarPrepared(req *request.Prepared) *request.Prepared {
	out := *req
	out.Header = http.Header{}
	for name, values := range req.Header {
		for _, value := range values {
			if strings.TrimSpace(value) != "" {
				out.Header.Add(name, value)
			}
		}
	}
	return &out
}

// sidebarCurl writes curl --location with one argument per line. It is the
// authored snippet, not a capture replay: no -q/--path-as-is/--globoff, and no
// empty -H suppressions.
func sidebarCurl(req *request.Prepared, cmd bool) string {
	method := strings.ToUpper(strings.TrimSpace(cmp.Or(req.Method, "GET")))
	quote, binary, cont := shellQuote, "curl", " \\"
	if cmd {
		quote, binary, cont = cmdQuote, "curl.exe", " ^"
	}
	lines := []string{binary + " --location " + quote(req.URL)}
	multipart := req.BodyMode == "Multipart"
	if method != "GET" || multipart || req.Body != "" || req.BodyFile != "" {
		lines = append(lines, "--request "+quote(method))
	}
	for _, name := range slices.Sorted(maps.Keys(req.Header)) {
		if curlSkip[strings.ToLower(name)] || multipart && strings.EqualFold(name, "Content-Type") {
			continue
		}
		for _, value := range req.Header[name] {
			if strings.TrimSpace(value) == "" {
				continue
			}
			lines = append(lines, "--header "+quote(name+": "+value))
		}
	}
	if multipart {
		for _, arg := range request.CurlFormArguments(req.Form) {
			lines = append(lines, arg.Flag+" "+quote(arg.Value))
		}
	} else if req.Body != "" {
		lines = append(lines, "--data "+quote(req.Body))
	} else if req.BodyFile != "" {
		lines = append(lines, "--data-binary "+quote("@"+req.BodyFile))
	}
	var b strings.Builder
	for i, line := range lines {
		if i == 0 {
			b.WriteString(line)
		} else {
			b.WriteString("\n  ")
			b.WriteString(line)
		}
		if i < len(lines)-1 {
			b.WriteString(cont)
		}
	}
	return b.String()
}

// draftPreparedWith is draftPrepared with a variable map: nil keeps the
// references as written, as Copy as does, and a map resolves them.
func (a *app) draftPreparedWith(d *requestDocument, vars map[string]string) (*request.Prepared, error) {
	r := d.draft()
	r.Auth, _ = a.inheritance(r.Collection).InheritAuth(r.Auth)
	if r.Auth.Type == request.AuthOAuth2 {
		if in, cfg, err := a.oauthConfig(r.Auth, r.Collection); err == nil {
			tok, _ := in.Tokens.Peek(cfg)
			r.Auth.Token, r.Auth.OAuth2.HeaderPrefix = tok.Access, cfg.HeaderPrefix
		}
	}
	return r.Prepare(vars)
}

// maskPreparedSecrets replaces the values a credential or the vault supplies
// in a prepared request. Display only; the copy path keeps the real bytes.
func (a *app) maskPreparedSecrets(req *request.Prepared) *request.Prepared {
	out := *req
	out.URL = maskURLValues(req.URL, "••••••")
	out.Header = req.Header.Clone()
	values := a.secretValues(a.requestDocument)
	for _, value := range values {
		if len([]rune(value)) < 3 {
			continue
		}
		out.URL = strings.ReplaceAll(out.URL, value, "••••••")
		out.Body = strings.ReplaceAll(out.Body, value, "••••••")
		for name, list := range out.Header {
			for i, item := range list {
				out.Header[name][i] = strings.ReplaceAll(item, value, "••••••")
			}
		}
	}
	for name, list := range out.Header {
		if sensitiveVariable(name) {
			for i, value := range list {
				if onlyVariableReferences(strings.TrimPrefix(value, "Bearer ")) {
					continue
				}
				out.Header[name][i] = "••••••"
			}
		}
	}
	return &out
}

// secretValues are the values the request's scopes mark as credentials, plus
// the vault's loaded secrets. Longest first so a value that contains another
// is not partly replaced.
func (a *app) secretValues(d *requestDocument) []string {
	if d == nil {
		return nil
	}
	set := a.variableHintSet(d.composeCollection)
	var values []string
	for _, hint := range set.list {
		if !hint.Defined || hint.Value == "" {
			continue
		}
		if hint.Vault || hint.Sensitive {
			values = append(values, hint.Value)
		}
	}
	for _, secret := range a.vault.secrets {
		if secret.Value != "" {
			values = append(values, secret.Value)
		}
	}
	slices.SortFunc(values, func(x, y string) int { return len(y) - len(x) })
	return values
}

// rightSidebarInfo is what the app knows about the open request: its place,
// its file, its last send and its identity. It is a panel like Variables and
// Code, with the same inset and its own scroll, so its first line does not sit
// on the column's edge.
func (a *app) rightSidebarInfo(t *ui.Theme) {
	d := a.requestDocument
	if d == nil {
		return
	}
	r := d.value()
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceM))).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.BodyStrong(locales.Details())
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
				infoRow(locales.Name(), d.title(), false)
				if r.Collection != "" {
					infoRow(locales.Collection(), strings.ReplaceAll(r.Collection, "/", " / "), false)
				}
				if d.savedKey != "" {
					file := path.Join(dirOf(r.Collection), escapeName(r.Name)+requestFileSuffix)
					infoRowMiddle(locales.File(), file, file, true)
				}
				// The draft's target is what the URL resolves to before scripts can
				// change it; the request panel's line above the editor used to say
				// it, and the sidebar keeps it out of the editor's way.
				target, tip := a.draftTarget(d)
				infoRowMiddle(locales.Target(), target, tip, true)
				if d.sentSet && d.sent.Method != "" {
					sent := d.sentAt.Local().Format("15:04:05")
					if res := d.response; res != nil && res.Status != 0 {
						sent += fmt.Sprintf(" · %d", res.Status)
					}
					if res := d.response; res != nil && res.Millis > 0 {
						sent += " · " + (time.Duration(res.Millis) * time.Millisecond).Round(time.Millisecond).String()
					}
					infoRow(locales.LastSent(), sent, false)
				}
				if r.ID != "" {
					a.requestIDField(t, r.ID)
				}
			})
		})
	})
}

// requestIDField shows the request's identity in a read-only field box, as
// Postman's Details shows its ID: the whole value selectable, and a copy
// action at its end.
func (a *app) requestIDField(t *ui.Theme, id string) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Meta(locales.RequestId())
		field := ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightControl), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceS)))
		uikit.FieldFace(field)
		field.Children(func() {
			uikit.Tip(uikit.DataMeta(id).Selectable().Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)), id)
			uikit.RowIconButton(locales.Copy(), locales.Copy(), lucide.Copy()).Style(style.NoShrink(true)).OnClick(act(func() {
				ui.Current().WriteClipboard(id)
				a.done(locales.CopiedRequestId())
			}))
		})
	})
}

// draftTarget is where the draft would go before its scripts run, in the form
// the request's own line used to read: the host only, never its query or
// userinfo, or the unresolved name that stops a target from being known.
func (a *app) draftTarget(d *requestDocument) (string, string) {
	r := d.value()
	in := a.inheritance(r.Collection)
	target := locales.UnresolvedReviewVariables()
	tip := locales.TargetBeforeScripts(target)
	if r.Protocol == "MCP" && r.MCP.Transport == request.MCPTransportStdio {
		target = locales.StdioProcess()
		tip = locales.TargetBeforeScripts(target)
	} else {
		expanded := request.ExpandVars(d.composeURL, in.Values(a.activeVars()))
		// A target needs a real scheme and host. A name that is still written
		// as {{name}} in either one is not the host the draft has: it is a
		// draft that cannot be sent until the variable is defined, and the
		// row says so instead of printing the braces as an address.
		if u, err := url.Parse(expanded); err == nil && u.Scheme != "" && u.Hostname() != "" && !strings.Contains(u.Hostname(), "{{") {
			target = u.Scheme + "://" + u.Host // Do not reveal query tokens or userinfo.
			tip = locales.TargetBeforeScripts(target)
		}
	}
	if r.Protocol != "" {
		tip = locales.TargetAfterVariables(target)
	}
	return target, tip
}

// infoLabelWidth is the one column every Details label starts in, so the
// values line up down the panel.
const infoLabelWidth float32 = 72

func infoRow(label, value string, mono bool) {
	infoRowTip(label, value, value, mono)
}

// infoRowTip is infoRow whose tip says more than the value it shows, as a
// target's sentence explains when it is taken. Each row is one fixed-height
// line, its label and value centered on the same baseline.
func infoRowTip(label, value, tip string, mono bool) {
	ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Align(style.Center), style.Gap(0)).Children(func() {
		uikit.Meta(label).Style(style.Width(infoLabelWidth), style.NoShrink(true))
		box := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(uikit.HeightRow), style.Align(style.Center), style.Overflow(style.Clip))
		box.Children(func() {
			var element ui.Element
			if mono {
				element = uikit.DataMeta(value)
			} else {
				element = uikit.Body(value)
			}
			element.Style(style.SingleLine(true))
		})
		uikit.Tip(box, tip)
	})
}

// infoRowMiddle is infoRowTip for a value that lives at both of its ends, as
// a file path and a URL do: the middle is cut instead of the end, and the tip
// still carries the whole value.
func infoRowMiddle(label, value, tip string, mono bool) {
	infoRowTip(label, middleEllipsis(value, 31), tip, mono)
}

// middleEllipsis cuts s in the middle to max runes, keeping both the start
// and the end: a path's root and file name, or a URL's scheme and host.
func middleEllipsis(s string, max int) string {
	r := []rune(s)
	if len(r) <= max || max < 3 {
		return s
	}
	keep := max - 1
	head := keep / 2
	tail := keep - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}
