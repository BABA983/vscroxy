package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// searchView is the sidebar's Search mode: a query with the shared find
// options, the replace field, the scope chips, the count, and a tree of
// sources, resources and matching lines.
func (a *app) searchView(t *ui.Theme) {
	s := &a.searchAll
	// The query follows the field and the shared find options: a keystroke or
	// an Alt+C/W/R toggle re-arms the scan once.
	ui.Watch(derive(func() searchRequest { return s.request() }).Get, func(req, _ searchRequest) {
		if req == s.armed {
			return
		}
		a.syncSearchQuery()
		changed()
	})
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceHair), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		a.searchInputs(t)
		a.searchScopeChips(t)
		ui.Show(observeValue(func() bool { return s.problem != "" }), func() {
			uikit.ErrorText(derive(func() string { return searchProblemText(s.problem) }).Get)
		}, func() {
			a.searchCountLine(t)
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				ui.Show(observeValue(func() bool { return s.input == "" }), func() {
					ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Padding(t.Space(uikit.SpaceM), 0)).Children(func() {
						uikit.Hint(locales.SearchTips())
						uikit.Hint(locales.SearchTipScope())
						uikit.Hint(locales.SearchTipOptions())
						uikit.Hint(locales.SearchTipReplace())
					})
				}, func() {
					ui.Show(observeValue(func() bool { return len(s.results) == 0 && !s.running }), func() {
						uikit.Hint(locales.SearchNoResults()).Style(style.Padding(t.Space(uikit.SpaceM), 0))
					}, func() {
						a.searchResults()
						ui.Show(observeValue(func() bool { return s.limited > 0 }), func() {
							uikit.Hint(locales.SearchResultsLimited(globalSearchLimit)).
								Style(style.Padding(t.Space(uikit.SpaceM), 0))
						})
					})
				})
			})
		})
	})
}

// searchInputs is the query row and, while Replace is open, the replacement
// row. The narrow strip at their start spans both rows, as VS Code's does,
// and carries the disclosure instead of a floating chevron.
func (a *app) searchInputs(t *ui.Theme) {
	s := &a.searchAll
	open := bindField(&s.replace.open)
	ui.Row().Key("global-search-bar").Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		strip := ui.CollapsibleBase(open).Trigger.Label(locales.ToggleReplace()).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyU).
			Style(style.Direction(style.Vertical), style.Width(16), style.NoShrink(true), style.Height(style.Fill), style.Align(style.Center), style.Padding(t.Space(uikit.SpaceXS), 0), style.Radius(uikit.RadiusControl),
				style.When(open, style.Background(uikit.P.Muted)), style.Hover(style.Background(uikit.P.Muted)))
		strip.Children(func() {
			ui.Show(open, func() {
				ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
			}, func() {
				ui.Icon(statusMoreIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
			})
		})
		uikit.Tip(strip, locales.ToggleReplaceTip())

		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			queryField, query := uikit.FindField(bindField(&s.input), locales.SearchEverywhere(),
				locales.Search(), findToggles(s)...)
			queryField.Style(style.Grow(1), style.MinWidth(0))
			s.handle = query
			ui.OnCleanup(func() {
				if s.handle == query {
					s.handle = nil
				}
			})
			// Search asked for while the view was not shown focuses the
			// field as it is made.
			if s.focusPending {
				s.focusPending = false
				query.Element.AutoFocus()
				query.SetTextSelection(0, math.MaxInt)
			}
			bindFindOptionKeys(query.Element, s)
			query.OnShortcut(0, ui.KeyEnter, act(func() { s.step(1) }))
			query.OnShortcut(ui.Shift, ui.KeyEnter, act(func() { s.step(-1) }))
			ui.Show(open, func() {
				a.searchReplaceField(t)
			})
		})
	})
}

// searchReplaceField is the replacement text with Preserve Case and Replace
// All at its trailing edge, as the mockup places them.
func (a *app) searchReplaceField(t *ui.Theme) {
	s := &a.searchAll.replace
	preserveOn := observeField(&s.preserve)
	field := ui.Row().Style(style.Height(uikit.HeightControl), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceXS)), style.Radius(uikit.RadiusControl))
	field.Children(func() {
		input := ui.TextInputBase(bindField(&s.input)).Placeholder(locales.ReplaceWith())
		input.Label(locales.ReplaceWith()).
			Style(style.Height(uikit.HeightControl), style.FontSize(uikit.Scaled(uikit.TextSmall)), style.Padding(0, t.Space(uikit.SpaceM)), style.Grow(1), style.MinWidth(0)).
			FocusRing(false)
		bindFindOptionKeys(input.Element, &a.searchAll)
		preserve := ui.ToggleBase(bindField(&s.preserve)).Label(locales.PreserveCase()).KeepFocus().
			KeyShortcuts(ui.Alt, ui.KeyP).
			Style(style.Width(uikit.HeightControlSmall), style.Height(uikit.HeightControlSmall),
				style.Padding(0), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Radius(uikit.RadiusTight),
				style.When(preserveOn, style.Background(uikit.WashChosen), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(style.Palette.TextMuted)))
		preserve.Children(func() {
			ink := derive(func() style.Color {
				if s.preserve {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			}).Get

			ui.Text(locales.PreserveCaseBadge()).Style(style.Font(uikit.FontMono), style.FontSize(uikit.Scaled(uikit.TextMeta)), style.TextColor(ink))
		})
		uikit.TipKeys(preserve, locales.PreserveCase(), "Alt", "P")
		input.OnShortcut(ui.Alt, ui.KeyP, act(func() {
			s.preserve = !s.preserve
		}))
		uikit.RowIconButton(locales.ReplaceAll(), locales.ReplaceAll(), lucide.Replace()).
			Disabled(derive(func() bool { return a.replaceableSearchCount() == 0 }).Get).
			OnClick(act(func() { a.openSearchReplace() }))
	})
	uikit.FieldFace(field)
}

// searchScopeChips filters which sources the query scans. All are on until a
// chip is switched off; the engine skips the source it no longer searches.
func (a *app) searchScopeChips(t *ui.Theme) {
	s := &a.searchAll
	ui.Row().Style(style.PaddingStart(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Wrap(true)).Children(func() {
		for _, source := range []searchSource{searchCollections, searchEnvironments, searchFlows} {
			uikit.FilterChip(searchSourceName(source), derive(func() bool { return s.searches(source) }).Get).
				Label(locales.SearchInSource(searchSourceName(source))).
				OnClick(act(func() { a.toggleSearchScope(source) }))
		}
	})
}

func (a *app) toggleSearchScope(source searchSource) {
	s := &a.searchAll
	if s.scopeOff == nil {
		s.scopeOff = map[searchSource]bool{}
	}
	s.scopeOff[source] = !s.scopeOff[source]
	if !s.scopeOff[source] {
		delete(s.scopeOff, source)
	}
	a.invalidate()
}

// searchCountLine is "N results in M resources", or the replaceable count
// while Replace is open, with Collapse All and Clear at its end.
func (a *app) searchCountLine(t *ui.Theme) {
	s := &a.searchAll
	line := derive(func() string {
		if s.replace.open {
			return locales.ReplaceSearchResultsInResources(fmt.Sprint(a.replaceableSearchCount()),
				fmt.Sprint(searchReplaceableResources(s.results)))
		}
		return locales.SearchResultsInResources(len(s.results), searchResourceCount(s.results))
	}).Get

	ui.Show(observeValue(func() bool { return s.input != "" }), func() {
		ui.Row().Style(style.PaddingStart(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			uikit.Tip(uikit.Meta(line).Style(style.FontFeatures("tnum"), style.Grow(1), style.SingleLine(true)), line)
			ui.Show(observeField(&s.running), func() {
				uikit.Spinner(locales.SearchRunning()).Style(style.NoShrink(true))
			})
			uikit.RowIconButton(locales.CollapseAll(), locales.CollapseAll(), lucide.ChevronsDownUp()).
				Style(style.Width(18), style.Height(18)).
				OnClick(act(a.collapseAllSearch))
			uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).
				Style(style.Width(18), style.Height(18)).
				OnClick(act(a.clearSearch))
		})
	})
}

func (a *app) collapseAllSearch() {
	s := &a.searchAll
	s.collapsedSources = map[searchSource]bool{}
	s.collapsedResources = map[string]bool{}
	for _, result := range s.results {
		s.collapsedSources[result.source] = true
		s.collapsedResources[searchResultKey(result.source, result.resource)] = true
	}
	a.invalidate()
}

func (a *app) clearSearch() {
	s := &a.searchAll
	s.input, s.replace.input = "", ""
	a.setSearchQuery("")
	s.results, s.limited, s.current = nil, 0, 0
	a.invalidate()
}

// searchResourceCount is how many distinct resources the results name, for
// the count under the query.
func searchResourceCount(results []searchResult) int {
	seen := make(map[string]bool, len(results))
	for _, r := range results {
		seen[strconv.Itoa(int(r.source))+"\x00"+r.resource] = true
	}
	return len(seen)
}

func searchSourceName(source searchSource) string {
	switch source {
	case searchCollections:
		return locales.SearchSourceRequests()
	case searchEnvironments:
		return locales.SearchScopeVariables()
	default:
		return locales.Traffic()
	}
}

// searchResultKey names one resource in one source for its collapse state.
func searchResultKey(source searchSource, resource string) string {
	return strconv.Itoa(int(source)) + "\x00" + resource
}

// searchResults is the source › resource › line tree. Sources and resources
// collapse with their chevrons, and keep that state while the query and
// scopes stay the same; a new query starts open. Expanded groups keep a
// hairline guide under them.
//
// The tree is made anew when what it shows changes shape — a new batch of
// results, a folded branch, the chosen match — and never while a field is
// typed in: the query's own row is outside it.
func (a *app) searchResults() {
	s := &a.searchAll
	shape := derive(func() string {

		return fmt.Sprintf("%d/%d/%t/%t|%v|%v|%g", len(s.results), s.current, s.replace.open, s.replace.input != "",
			s.collapsedSources, s.collapsedResources, a.sidebarWidth)
	})

	ui.DynamicOn(shape.Get, func(string) {
		for i := 0; i < len(s.results); {
			source := s.results[i].source
			sourceEnd := i
			for sourceEnd < len(s.results) && s.results[sourceEnd].source == source {
				sourceEnd++
			}
			a.searchSourceGroup(source, i, sourceEnd)
			i = sourceEnd
		}
	})
}

// searchSourceGroup is one source's row and, while it is open, its resources.
func (a *app) searchSourceGroup(source searchSource, from, to int) {
	s := &a.searchAll
	open := !s.collapsedSources[source]
	toggle := act(func() { setCollapsed(&s.collapsedSources, source, open) })
	sourceLabel := searchSourceName(source)
	row := searchTreeRow(0).Label(locales.SearchSourceResults(sourceLabel))
	row.OnClick(toggle)
	row.Children(func() {
		searchBranchArrow(open, toggle)
		uikit.Label(sourceLabel).Style(style.Grow(1), style.SingleLine(true))
		searchCountBadge(to - from)
	})
	ui.Show(open, func() {
		ui.Box().Style(style.Width(style.Fill)).Children(func() {
			searchGuide(searchRowInset + searchChevronSize/2)
			for j := from; j < to; {
				resource := s.results[j].resource
				resourceEnd := j
				for resourceEnd < to && s.results[resourceEnd].resource == resource {
					resourceEnd++
				}
				a.searchResourceGroup(source, resource, j, resourceEnd)
				j = resourceEnd
			}
		})
	})
}

// searchResourceGroup is one resource's row and, while it is open, its
// matching lines.
func (a *app) searchResourceGroup(source searchSource, resource string, from, to int) {
	s := &a.searchAll
	key := searchResultKey(source, resource)
	open := !s.collapsedResources[key]
	toggle := act(func() { setCollapsed(&s.collapsedResources, key, open) })
	hovered := ui.NewSignal(false)
	row := searchTreeRow(1).Label(resource)
	row.OnClick(toggle)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		searchBranchArrow(open, toggle)
		a.searchResourceMark(s.results[from])
		a.searchResourceLabel(s.results[from])
		ui.Show(observeValue(func() bool { return s.replace.open }).Get, func() {
			ui.Show(hovered, func() {
				indices := a.resourceMatchIndices(source, resource)
				if len(indices) > 0 {
					uikit.RowIconButton(locales.ReplaceAllInThisResource(),
						locales.ReplaceAllInThisResource(), lucide.Replace()).Style(style.Width(18), style.Height(18)).
						OnClick(act(func() { a.applySearchReplace(indices...) }))
				}
				uikit.RowIconButton(locales.DismissResult(),
					locales.DismissResult(), closeIcon).Style(style.Width(18), style.Height(18)).
					OnClick(act(func() { a.dismissSearchResource(source, resource) }))
			}, func() {
				ui.Show(observeValue(func() bool { return source == searchFlows }), func() {
					uikit.Tip(ui.Icon(lucide.Lock()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline),
						style.TextColor(style.Palette.TextMuted), style.NoShrink(true)), locales.ReadOnly())
				}, func() {
					searchCountBadge(to - from)
				})
			})
		}, func() {
			searchCountBadge(to - from)
		})
	})
	ui.Show(open, func() {
		ui.Box().Style(style.Width(style.Fill)).Children(func() {
			searchGuide(searchRowInset + searchIndentStep + searchChevronSize/2)
			for at := from; at < to; at++ {
				a.searchResultRow(at)
			}
		})
	})
}

// searchResourceMark is the type mark before a resource's name: the request
// method, a scope badge for a variable, the traffic icon for a flow.
func (a *app) searchResourceMark(result searchResult) {
	switch result.source {
	case searchCollections:
		uikit.MethodLabel(result.method).Style(style.FontSize(uikit.Scaled(uikit.TextMeta)), style.NoShrink(true))
	case searchEnvironments:
		letter, label := a.variableScopeBadge(result)
		scopeBadge(letter, label)
	default:
		ui.Icon(captureIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	}
}

// searchResourceLabel is the name first and the muted place after it. The
// name keeps its width; the place shrinks first, and is left out when less
// than searchDetailMin points would remain for it.
func (a *app) searchResourceLabel(result searchResult) {
	c := ui.Current()
	name := result.resource
	if result.source == searchFlows {
		if _, rest, ok := strings.Cut(name, " "); ok {
			name = rest
		}
	}
	t := ui.Untrack(c.Theme)
	rowWidth := a.sidebarWidth - 2*t.Space(uikit.SpaceL) - 2*t.Space(uikit.SpaceXS)
	fixed := 2*searchRowInset + searchIndentStep + searchChevronSize +
		t.Space(uikit.SpaceXS)*3 + 18
	markWidth := float32(14)
	if result.source == searchCollections {
		markWidth = paneTextWidth(result.method, uikit.Scaled(uikit.TextMeta), uikit.WeightMedium)
	}
	fixed += markWidth
	available := max(0, rowWidth-fixed)
	nameWidth := min(available, paneTextWidth(name, uikit.Scaled(uikit.TextBody), uikit.WeightMedium))
	detailWidth := float32(0)
	if result.location != "" {
		detailWidth = paneTextWidth(result.location, uikit.Scaled(uikit.TextMeta), 0)
	}
	gap := t.Space(uikit.SpaceS)
	showDetail := detailWidth > 0 && available-nameWidth-gap >= searchDetailMin
	if showDetail {
		detailWidth = min(detailWidth, available-nameWidth-gap)
	} else {
		detailWidth = 0
	}
	ui.Row().Style(style.Width(style.Fill), style.Grow(1), style.MinWidth(0), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(nameWidth), style.NoShrink(true), style.Overflow(style.Clip)).Children(func() {
			uikit.Body(name).Style(style.SingleLine(true))
		})
		ui.Show(showDetail, func() {
			ui.Box().Style(style.Width(gap), style.NoShrink(true))
			ui.Box().Style(style.Width(detailWidth), style.NoShrink(true), style.Overflow(style.Clip)).Children(func() {
				uikit.Meta(result.location).Style(style.SingleLine(true))
			})
		})
	})
}

// resourceMatchIndices lists the results under one resource that Replace All
// in this resource may write.
func (a *app) resourceMatchIndices(source searchSource, resource string) []int {
	var indices []int
	for i, result := range a.searchAll.results {
		if result.source == source && result.resource == resource && result.replaceable() {
			indices = append(indices, i)
		}
	}
	return indices
}

// variableScopeBadge maps a variable result onto the badge of the scope its
// editor writes.
func (a *app) variableScopeBadge(result searchResult) (string, string) {
	switch result.target.valueKind {
	case searchValueEnvInitial, searchValueEnvCurrent:
		return "E", locales.KindPath(locales.Environment(), result.env)
	case searchValueGlobalInitial, searchValueGlobalCurrent:
		return "G", locales.ScopeGlobal()
	case searchValueFolderDef, searchValueFolderCurrent:
		if strings.Contains(result.env, "/") {
			return "F", locales.KindPath(locales.FolderName(), result.env)
		}
		return "C", locales.KindPath(locales.Collection(), result.env)
	}
	if result.variable != "" {
		if result.env == "" {
			return "G", locales.ScopeGlobal()
		}
		return "E", locales.KindPath(locales.Environment(), result.env)
	}
	return "?", result.resource
}

// searchTreeRow is the search tree's compact row metrics: a 20-point row
// with 4-point gaps and a shorter indent, so a 220-point sidebar still has
// room for a resource's name and its place.
// The search tree's geometry. Every row fills the sidebar's width, so its
// hover and selection wash starts at one edge; indentation happens inside the
// row, and a group's guide sits under its parent's chevron.
const (
	searchRowInset    = 4
	searchIndentStep  = 16
	searchChevronSize = 16
	searchDetailMin   = 40
)

func searchTreeRow(depth int) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Row().Style(style.Width(style.Fill), style.Height(20), style.Padding(0, searchRowInset),
		style.PaddingStart(searchRowInset+float32(depth)*searchIndentStep),
		style.Gap(t.Space(uikit.SpaceXS)), style.Radius(uikit.RadiusControl), style.Align(style.Center),
		style.Hover(style.Background(uikit.WashHover)))
}

// searchBranchArrow is a group row's disclosure: the chevron says whether the
// row is open, and pressing it toggles the group.
func searchBranchArrow(open bool, toggle func()) {
	icon := statusMoreIcon
	if open {
		icon = chevronIcon
	}
	arrow := ui.Box().Style(style.Width(uikit.HeightRow-8), style.Height(uikit.HeightRow-8), style.NoShrink(true)).OnClick(toggle)
	arrow.Children(func() {
		ui.Icon(icon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
	})
}

// searchGuide draws one group's vertical guide inside the children's indent
// area. x is the centre of the parent's chevron, so the line runs exactly
// under it from the first child to the last.
func searchGuide(x float32) {
	ui.Box().Style(style.Position(style.Absolute), style.Left(x), style.Top(0), style.Bottom(0), style.Width(uikit.HairlineWidth), style.Background(style.Palette.
		Border)).PassThrough(true)
}

// setCollapsed records a tree row's open state, keeping false as the default
// rather than storing every resource the reader never touched.
func setCollapsed[K comparable](state *map[K]bool, key K, collapsed bool) {
	if *state == nil {
		*state = make(map[K]bool)
	}
	if collapsed {
		(*state)[key] = true
	} else {
		delete(*state, key)
	}
}

// searchCountBadge is a resource's or source's muted count at the row's end.
func searchCountBadge(count int) {
	c := ui.Current()
	t := c.Theme()
	uikit.Meta(strconv.Itoa(count)).Style(style.FontFeatures("tnum"), style.NoShrink(true),
		style.Padding(0, t.Space(uikit.SpaceXS)), style.Radius(uikit.RadiusInner),
		style.Background(uikit.P.Muted))
}

// searchResultRow is one matching line: its field name as a short muted
// prefix, the highlighted line cut with an ellipsis, and its actions while
// hovered or chosen. The current match takes the sidebar's selection look.
func (a *app) searchResultRow(at int) {
	s := &a.searchAll
	result := s.results[at]
	hovered := ui.NewSignal(false)
	row := searchTreeRow(2).Label(locales.OpenSearchResult(result.resource))
	row.OnHover(func(in bool) { hovered.Set(in) })
	if at == s.current {
		uikit.Selected(row, observeValue(func() bool { return !a.windowBehind }).Get)
	}
	row.OnClick(act(func() { a.openSearchResult(result) }))
	inline := s.replace.open && s.replace.input != "" && result.replaceable()
	row.Children(func() {
		uikit.Meta(searchFieldPrefix(result.field)).Style(style.NoShrink(true), style.SingleLine(true))
		a.searchMatchedLine(result, inline)
		ui.Show(observeValue(func() bool { return s.replace.open }).Get, func() {
			ui.Show(observeValue(func() bool { return at == s.current }).Get, func() {
				a.searchMatchActions(result, at)
			}, func() {
				ui.Show(hovered, func() {
					a.searchMatchActions(result, at)
				})
			})
		})
	})
}

// searchMatchActions are one match's replace and dismiss buttons, shown while
// its row is hovered or chosen.
func (a *app) searchMatchActions(result searchResult, at int) {
	if result.replaceable() {
		uikit.RowIconButton(locales.Replace(), locales.ReplaceThisMatch(), lucide.Replace()).Style(style.Width(18), style.Height(18)).
			OnClick(act(func() { a.replaceOneSearchMatch(at) }))
	}
	uikit.RowIconButton(locales.DismissResult(), locales.DismissResult(), closeIcon).Style(style.Width(18), style.Height(18)).
		OnClick(act(func() { a.dismissSearchMatch(at) }))
}

// searchMatchLead is how much of the text before a match the row keeps. The
// match must be visible in a 220-point sidebar, so a long lead is replaced by
// an ellipsis and its last few characters rather than hiding the reason the
// row is here at the truncated end.
const searchMatchLead = 10

// searchLineParts splits a line around its match for the row: a short lead,
// the match itself, and the rest. The lead and match keep their width; the
// tail yields and truncates, so the highlighted match is never what the row
// cuts off.
func searchLineParts(text string, start, end int) (lead, match, tail string) {
	if start < 0 || end < start || end > len(text) {
		return "", text, ""
	}
	prefix := []rune(text[:start])
	if len(prefix) > searchMatchLead {
		lead = "…" + string(prefix[len(prefix)-searchMatchLead:])
	} else {
		lead = string(prefix)
	}
	return lead, text[start:end], text[end:]
}

// searchLeadRun is one non-wrapping run of the match line at the same small
// monospace size as the field prefix.
func searchLeadRun(text string, size float32) ui.Element {
	return ui.RichText(func() { ui.Text(text).Style(style.FontSize(size)) }).Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
}

// searchFieldPrefix shortens the field names that would otherwise leave too
// little of a 220-point row for the match itself. The request/response
// distinction stays; only the word "body" is dropped.
func searchFieldPrefix(field string) string {
	switch field {
	case locales.ResponseBody():
		return locales.Response()
	case locales.RequestBody():
		return locales.Request()
	default:
		return field
	}
}

// searchMatchedLine is one matching line. The match takes a translucent
// warning wash; with Replace open it is struck through on the danger wash
// and followed by the replacement on the success wash.
func (a *app) searchMatchedLine(result searchResult, inline bool) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	p := uikit.Colors(t)
	lead, match, tail := searchLineParts(result.text, result.start, result.end)
	size := uikit.Scaled(uikit.TextMeta)
	line := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center)).Label(locales.OpenSearchResult(result.resource))
	line.Children(func() {
		if lead != "" {
			searchLeadRun(lead, size)
		}
		if inline {
			ui.RichText(func() {
				ui.Text(match).Style(style.FontSize(size), style.Strikethrough(true), style.TextColor(p.Faint),
					style.Background(uikit.WashStatus(p.Danger)), style.Radius(uikit.RadiusTight))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
			replacement := a.searchAll.query.expand(result.text, result.start, result.end, a.searchAll.replace.input)
			if a.searchAll.replace.preserve {
				replacement = preserveCase(result.match(), replacement)
			}
			ui.RichText(func() {
				ui.Text(replacement).Style(style.FontSize(size), style.TextColor(style.Palette.Text),
					style.Background(uikit.WashStatus(p.Success)), style.Radius(uikit.RadiusTight))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
		} else {
			ui.RichText(func() {
				ui.Text(match).Style(style.FontSize(size), style.TextColor(style.Palette.Text),
					style.Background(uikit.WashHit), style.Radius(uikit.RadiusTight))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
		}
		if tail != "" {
			ui.RichText(func() { ui.Text(tail).Style(style.FontSize(size)) }).Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		} else {
			ui.Spacer()
		}
	})
	return line
}
