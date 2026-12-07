package app

// Settings' search: one index over every registered setting, built when the
// language or a saved value changes, and a small scored result list on each
// keystroke. The index holds only the registry's title, description and
// stable id; no setting value is stored in it or drawn in a result, so a
// password or token cannot be echoed into a match.

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsSearchEntry struct {
	spec        settingSpec
	title       string
	description string
}

// settingsSearchIndex is a snapshot for one language and one settings
// generation. builds counts snapshots for the contract tests; nothing else
// needs to know how often a frame calls search().
type settingsSearchIndex struct {
	locale  string
	gen     int
	built   bool
	builds  int
	entries []settingsSearchEntry
}

func (a *app) settingsSearchKey() (string, int) { return i18n.Locale(), a.settingsGen }

// settingsSearch builds at most one index per language/settings change. The
// call is cheap and safe in a drawing callback: every repeated frame with an
// unchanged key returns the existing snapshot.
func (a *app) settingsSearch() settingsSearchIndex {
	locale, gen := a.settingsSearchKey()
	idx := a.settingsIndex
	if idx.built && idx.locale == locale && idx.gen == gen {
		return idx
	}
	idx = settingsSearchIndex{locale: locale, gen: gen, built: true, builds: a.settingsIndex.builds + 1,
		entries: make([]settingsSearchEntry, 0, len(settingSpecs()))}
	for _, spec := range settingSpecs() {
		idx.entries = append(idx.entries, settingsSearchEntry{
			spec: spec, title: spec.title(), description: spec.description(),
		})
	}
	a.settingsIndex = idx
	return idx
}

// settingsSearchQuery splits VS Code's @modified filter from the fuzzy text.
// The filter word is a command, not translated text, as in VS Code.
func settingsSearchQuery(input string) (text string, modifiedOnly bool) {
	words := strings.Fields(input)
	if len(words) > 0 && strings.EqualFold(words[0], "@modified") {
		modifiedOnly = true
		words = words[1:]
	}
	return strings.Join(words, " "), modifiedOnly
}

// settingsSearchHit keeps one match per rendered field, in that field's own
// rune offsets, so the highlighter never has to search the visible text.
type settingsSearchHit struct {
	entry              settingsSearchEntry
	score              int
	titleMatches       []fuzzy.Match
	descriptionMatches []fuzzy.Match
	idMatches          []fuzzy.Match
	modified           bool
}

// settingsScoreField returns the score and match ranges for one indexed
// field. It uses the same scorer and cache-less accessor as the command
// palette, so a query that ranks a command ranks a setting the same way.
func settingsScoreField(target string, query fuzzy.IPreparedQuery) (int, []fuzzy.Match) {
	if target == "" {
		return 0, nil
	}
	score := fuzzy.ScoreItemFuzzy(paletteScoreItem{label: target}, query, true, paletteAccessor{}, nil)
	return score.Score, score.LabelMatch
}

// settingsDescriptionMatch follows VS Code's settings search: titles and ids
// are fuzzy, but prose is a contiguous case-insensitive substring, with a
// word start outranking a match inside a word. Scattered letters in a long
// description must not pull an unrelated row into the results.
func settingsDescriptionMatch(description, query string) (int, []fuzzy.Match) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return 0, nil
	}
	lower := strings.ToLower(description)
	before, _, ok := strings.Cut(lower, needle)
	if !ok {
		return 0, nil
	}
	start := utf8.RuneCountInString(before)
	match := fuzzy.Match{Start: start, End: start + utf8.RuneCountInString(needle)}
	score := 1000
	runes := []rune(description)
	if start == 0 || unicode.IsSpace(runes[start-1]) || unicode.IsPunct(runes[start-1]) {
		score += 200
	}
	return score, []fuzzy.Match{match}
}

// settingsFind ranks the snapshot for one input, including the @modified
// filter. A title match outranks an id match, which outranks a description
// match; for "@modified" alone the registry order is kept.
func settingsFind(a *app, input string) []settingsSearchHit {
	query, modifiedOnly := settingsSearchQuery(input)
	idx := a.settingsSearch()
	prepared := fuzzy.PrepareQuery(query)
	hits := make([]settingsSearchHit, 0, len(idx.entries))
	for _, entry := range idx.entries {
		hit := settingsSearchHit{entry: entry, modified: entry.spec.modified(a)}
		if modifiedOnly && !hit.modified {
			continue
		}
		if prepared.Normalized == "" {
			hit.score = 1
			hits = append(hits, hit)
			continue
		}
		titleScore, titleMatches := settingsScoreField(entry.title, prepared)
		idScore, idMatches := settingsScoreField(entry.spec.id, prepared)
		descScore, descMatches := settingsDescriptionMatch(entry.description, query)
		hit.titleMatches, hit.idMatches, hit.descriptionMatches = titleMatches, idMatches, descMatches
		best := max(titleScore*4, idScore*3, descScore*2)
		if best == 0 {
			continue
		}
		hit.score = best
		hits = append(hits, hit)
	}
	if prepared.Normalized != "" {
		slices.SortStableFunc(hits, func(x, y settingsSearchHit) int {
			if x.score != y.score {
				return y.score - x.score
			}
			if x.entry.spec.section != y.entry.spec.section {
				return int(x.entry.spec.section) - int(y.entry.spec.section)
			}
			return strings.Compare(x.entry.spec.id, y.entry.spec.id)
		})
	}
	return hits
}

// settingsSearchBar is the dialog's search row. The window keeps the same
// field in its title bar instead, so Cmd/Ctrl+, can focus one field in either
// shell.
func (a *app) settingsSearchBar(t *ui.Theme) {
	// TODO(mygo 1.0): .Height(uikit.HeightBar + t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("settings-search").Style(s.Width(s.Fill), s.Height(uikit.HeightBar+t.Space(uikit.SpaceM)), s.Align(s.Center), s.Padding(0, t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		a.settingsSearchField()
	})
}

// settingsSearchField adds Settings' search field, and its Clear action when
// there is a query, to the row being built. The hint is the field's tooltip:
// a second run beside it crowded the title bar and the categories alike.
func (a *app) settingsSearchField() {
	// The field is the app's own search field, not a text field with a
	// magnifier beside it: Settings is one more list to find something in.
	field, input := uikit.SearchFieldInput(&a.settingsQuery, locales.SettingsSearchLabel(), locales.SettingsSearchPlaceholder(), false)
	field.Grow(1).MinWidth(240)
	input.Bind(&a.settingsSearchHandle)
	input.FocusBind(&a.settingsFocusSearch, a.settingsFocusSearch)
	// Escape clears a query; on an empty field it is left to the window, so
	// it closes Settings as it closed Tools.
	if a.settingsQuery != "" {
		input.OnShortcut(0, ui.KeyEscape, func() {
			a.settingsQuery = ""
			a.settingsFocusSearch = 0
		})
		// Down leaves the field for its results, as VS Code's settings
		// search does. The rows then move with the arrows as one group.
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods == 0 && k.Key == ui.KeyDown {
				a.settingsFocusResults = true
				return true
			}
			return false
		})
	}
	uikit.Tip(field, locales.SettingsSearchHint())
	if a.settingsQuery != "" && uikit.SecondaryButton(locales.Clear()).KeepFocus().Clicked() {
		a.settingsQuery = ""
	}
}

// settingsSearchResults draws ranked hits grouped by Settings section. The
// row's own title and description carry the matched spans, and a modified
// row gets the same edge marker and menu as a row on a Settings page. The rows
// are one focus group: Down in the search field enters them, the arrows move
// among them, and Enter reveals the setting, as a click does.
func (a *app) settingsSearchResults(t *ui.Theme) {
	_, modifiedOnly := settingsSearchQuery(a.settingsQuery)
	hits := settingsFind(a, a.settingsQuery)
	var tools []toolSearchHit
	if !modifiedOnly {
		tools = a.toolSearch(a.settingsQuery)
	}
	focusResults := a.settingsFocusResults
	a.settingsFocusResults = false
	if modifiedOnly {
		uikit.Hint(locales.SettingsModifiedCount(len(hits))).Padding(0, t.Space(uikit.SpaceXL))
		if len(hits) == 0 {
			uikit.Hint(locales.SettingsNoModified()).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceXL))
			return
		}
	} else if len(hits) == 0 && len(tools) == 0 {
		uikit.Hint(locales.SettingsSearchNoMatches(a.settingsQuery)).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceXL))
		return
	}
	first := true
	ui.Column().Style(s.Width(s.Fill)).FocusGroup(ui.Vertical).Role(ui.RoleGroup).Label(locales.SettingsSearchResults()).Children(func() {
		var section settingsSection = -1
		for _, hit := range hits {
			if hit.entry.spec.section != section {
				section = hit.entry.spec.section
				uikit.Label(section.title()).Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL))
			}
			row := a.settingsSearchResultRow(t, hit)
			if first {
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				row.Bind(&a.settingsResultFocus)
				first = false
			}
		}
		if row := a.toolSearchResults(t, tools); first && row.Valid() {
			row.Bind(&a.settingsResultFocus)
			first = false
		}
	})
	// The row exists now, so its focus is no longer a wait for a hidden
	// control: move the keyboard into the results this frame.
	if focusResults && !first {
		a.settingsResultFocus.Focus()
	}
}

func (a *app) settingsSearchResultRow(t *ui.Theme, hit settingsSearchHit) ui.Element {
	id := hit.entry.spec.id
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key("settings-result:"+id).Style(s.Width(s.Fill), s.MinHeight(uikit.SettingsRowHeight), s.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Focusable().Role(ui.RoleButton).Label(hit.entry.title)
	reveal := func() { a.revealSetting(id) }
	row.OnClick(reveal)
	if row.Focused() {
		// Down hands the row the keyboard from the field; its own ring is
		// for a focus the keyboard moved, so show where the keys are even
		// for an app-requested focus.
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		row.Border(2, uikit.Colors(t).Primary)
	}
	row.Children(func() {
		if hit.modified {
			// TODO(mygo 1.0): .Height(uikit.SettingsRowHeight - t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(uikit.Colors(t).Info) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(3), s.Height(uikit.SettingsRowHeight-t.Space(uikit.SpaceL)), s.NoShrink(true), s.Radius(2), s.Background(uikit.Colors(t).Info))
		} else {
			ui.Box().Style(s.Width(3), s.NoShrink(true))
		}
		// The whole row acts as the button, so the text takes no click of
		// its own: a press on the ⋯ menu is the menu's, and does not rebuild
		// the row under it.
		head := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0))
		head.Children(func() {
			settingsHighlighted(hit.entry.title, hit.titleMatches, uikit.Scaled(uikit.TextBody), false, t.Text)
			settingsHighlighted(hit.entry.description, hit.descriptionMatches, uikit.Scaled(uikit.TextSmall), false, t.TextMuted)
			ui.Row().Style(s.Gap(0)).Children(func() {
				uikit.Meta(locales.SettingsSettingID(""))
				settingsHighlighted(id, hit.idMatches, uikit.Scaled(uikit.TextMeta), true, t.TextMuted).
					Label(locales.SettingsSettingID(id))
			})
		})
		if hit.modified {
			uikit.MoreMenu(locales.SettingsSettingActions(hit.entry.title), func(m *ui.Menu) {
				if m.Item(locales.SettingsResetToDefault()).Chosen() {
					a.resetSetting(id)
				}
			})
		}
	})
	return row
}

// settingsHighlighted adds the fuzzy spans to a title, description or id and
// keeps the plain text as the accessible label, as the palette does.
func settingsHighlighted(text string, matches []fuzzy.Match, size float32, mono bool, ink s.Color) ui.Element {
	c := ui.Current()
	if text == "" {
		return ui.Box()
	}
	if len(matches) == 0 {
		if mono {
			return uikit.Mono(text).FontSize(size).TextColor(ink)
		}
		return uikit.Body(text).FontSize(size).TextColor(ink)
	}
	element := ui.Spans(paletteSpans(text, matches, uikit.Colors(c.Theme()).Info, size)).Style(s.TextColor(ink))
	if mono {
		// TODO(mygo 1.0): .Font is an attribute now: put s.Font(…) in the element's Style, given a signal or a function of the state
		element = element.Font(uikit.FontMono)
	}
	return element.Label(text)
}

// revealSetting opens the section that owns an id and leaves the search, so
// the row is visible on the page with its control.
func (a *app) revealSetting(id string) {
	spec, ok := settingByID(id)
	if !ok {
		return
	}
	a.chooseSettingsCategory(spec.section.id())
	a.settingsQuery = ""
	a.settingsOpen = true
}

// toolSearchHit is a debugging tool, or a rule, script or Host profile in
// one, found by its name. Only names are searched: a rule's match or a
// script's code is the editor's own Find.
type toolSearchHit struct {
	key, name, kind string
	matches         []fuzzy.Match
	score           int
	open            func()
}

// toolSearch ranks the tools' pages and the named things on them for the
// Settings search, best first.
func (a *app) toolSearch(input string) []toolSearchHit {
	query, _ := settingsSearchQuery(input)
	prepared := fuzzy.PrepareQuery(query)
	if prepared.Normalized == "" {
		return nil
	}
	var hits []toolSearchHit
	add := func(key, name, kind string, open func()) {
		score, matches := settingsScoreField(name, prepared)
		if score == 0 {
			return
		}
		hits = append(hits, toolSearchHit{key: key, name: name, kind: kind, matches: matches, score: score, open: open})
	}
	for _, page := range toolPages() {
		add("page:"+page.id, page.label, locales.Tools(), func() { a.chooseSettingsCategory(page.id) })
	}
	for i, r := range a.rules {
		add("rule:"+strconv.Itoa(i), cmp.Or(r.Name, r.Match), locales.Rules(), func() {
			a.chooseSettingsCategory("rules")
			a.editRule(i, r)
		})
	}
	a.scripts.mu.RLock()
	names := slices.Sorted(maps.Keys(a.scripts.texts))
	a.scripts.mu.RUnlock()
	for _, name := range names {
		add("script:"+name, name, locales.Scripts(), func() {
			a.chooseSettingsCategory("scripts")
			a.openScript(name)
		})
	}
	for i, p := range a.profiles.set.Profiles {
		add("hosts:"+strconv.Itoa(i), p.Name, locales.HostProfiles(), func() {
			a.chooseSettingsCategory("hosts")
			a.profiles.choice = i
		})
	}
	slices.SortStableFunc(hits, func(x, y toolSearchHit) int { return y.score - x.score })
	return hits
}

// toolSearchResults lists the tools' hits under the settings: a row names
// what it found and where, and opens it there. It returns the first row, for
// the search field's Down to focus when no setting matched.
func (a *app) toolSearchResults(t *ui.Theme, hits []toolSearchHit) ui.Element {
	if len(hits) == 0 {
		return ui.Element{}
	}
	uikit.Label(locales.Tools()).Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL))
	var first ui.Element
	for _, hit := range hits {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Key("tool-result:"+hit.key).Style(s.Width(s.Fill), s.MinHeight(uikit.HeightRow), s.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).
			Focusable().Role(ui.RoleButton).Label(hit.kind + ": " + hit.name)
		if !first.Valid() {
			first = row
		}
		if row.Focused() {
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			row.Border(2, uikit.Colors(t).Primary)
		}
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if row.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(t.SurfaceHover)
		}
		row.OnClick(func() {
			a.settingsQuery = ""
			hit.open()
		})
		row.Children(func() {
			ui.Box().Style(s.Width(3), s.NoShrink(true))
			settingsHighlighted(hit.name, hit.matches, uikit.Scaled(uikit.TextBody), false, t.Text).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			uikit.Meta(hit.kind).SingleLine()
		})
	}
	return first
}
