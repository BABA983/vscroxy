package app

import (
	"fmt"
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
	a.syncSearchQuery() // an Alt+C/W/R toggle changes the query too
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		a.searchInputs(t)
		a.searchScopeChips(t)
		if s.problem != "" {
			uikit.ErrorText(searchProblemText(s.problem))
			return
		}
		a.searchCountLine(t)
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if s.input == "" {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Padding(t.Space(uikit.SpaceM), 0)).Children(func() {
					uikit.Hint(locales.SearchTips())
					uikit.Hint(locales.SearchTipScope())
					uikit.Hint(locales.SearchTipOptions())
					uikit.Hint(locales.SearchTipReplace())
				})
				return
			}
			if len(s.results) == 0 && !s.running {
				uikit.Hint(locales.SearchNoResults()).Padding(t.Space(uikit.SpaceM), 0)
				return
			}
			a.searchResults()
			if s.limited > 0 {
				uikit.Hint(locales.SearchResultsLimited(globalSearchLimit)).
					Padding(t.Space(uikit.SpaceM), 0)
			}
		})
	})
}

// searchInputs is the query row and, while Replace is open, the replacement
// row. The narrow strip at their start spans both rows, as VS Code's does,
// and carries the disclosure instead of a floating chevron.
func (a *app) searchInputs(t *ui.Theme) {
	c := ui.Current()
	s := &a.searchAll
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("global-search-bar").Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		strip := ui.Column().Style(style.Width(16), style.NoShrink(true), style.Height(style.Fill), style.Align(style.Center), style.Padding(t.Space(uikit.SpaceXS), 0), style.Radius(uikit.RadiusControl))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if s.replace.open || strip.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			strip.Background(uikit.Colors(t).Muted)
		}
		strip.OnClick(func() {
			s.replace.open = !s.replace.open
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		})
		strip.Children(func() {
			icon := statusMoreIcon
			if s.replace.open {
				icon = chevronIcon
			}
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted))
		})
		uikit.Tip(strip, locales.ToggleReplaceTip())

		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			queryField, query := uikit.FindField(&s.input, locales.SearchEverywhere(),
				locales.Search(), findToggles(s)...)
			queryField.Grow(1).MinWidth(0)
			query.Bind(&s.handle)
			bindFindOptionKeys(query, s)
			query.OnShortcut(0, ui.KeyEnter, func() { s.step(1) })
			query.OnShortcut(ui.Shift, ui.KeyEnter, func() { s.step(-1) })
			if s.replace.open {
				a.searchReplaceField(t)
			}
		})
	})
}

// searchReplaceField is the replacement text with Preserve Case and Replace
// All at its trailing edge, as the mockup places them.
func (a *app) searchReplaceField(t *ui.Theme) {
	c := ui.Current()
	s := &a.searchAll.replace
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	field := ui.Row().Style(style.Height(uikit.HeightControl), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(0, t.Space(uikit.SpaceXS)), style.Radius(uikit.RadiusControl))
	var input ui.Element
	field.Children(func() {
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep s.input in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input = ui.TextInputBase(&s.input).
			Placeholder(locales.ReplaceWith()).Style(style.Height(uikit.HeightControl), style.FontSize(uikit.Scaled(uikit.TextSmall)), style.Padding(0, t.Space(uikit.SpaceM)), style.Grow(1), style.MinWidth(0)).FocusRing(false).
			Label(locales.ReplaceWith())
		input.Bind(&s.handle)
		bindFindOptionKeys(input, &a.searchAll)
		// TODO(mygo 1.0): ui.ToggleBase takes a signal in 1.0, not a pointer: keep s.preserve in a *ui.Signal and pass it
		preserve := ui.ToggleBase(&s.preserve).Label(locales.PreserveCase()).KeepFocus().
			KeyShortcuts(ui.Alt, ui.KeyP).Size(uikit.HeightControlSmall, uikit.HeightControlSmall).
			Style(style.Padding(0), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Radius(uikit.RadiusInner))
		if s.preserve {
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			preserve.Background(uikit.Colors(t).Accent).Border(uikit.HairlineWidth, t.TextMuted)
		}
		preserve.Children(func() {
			ink := t.TextMuted
			if s.preserve {
				ink = t.Text
			}
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.PreserveCaseBadge()).Style(style.Font(uikit.FontMono), style.FontSize(uikit.Scaled(uikit.TextMeta)), style.TextColor(ink))
		})
		uikit.TipKeys(preserve, locales.PreserveCase(), "Alt", "P")
		input.OnShortcut(ui.Alt, ui.KeyP, func() {
			s.preserve = !s.preserve
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		})
		replaceAll := uikit.RowIconButton(locales.ReplaceAll(), locales.ReplaceAll(), lucide.Replace()).
			Disabled(a.replaceableSearchCount() == 0)
		if replaceAll.Clicked() {
			a.openSearchReplace()
		}
	})
	uikit.FieldFace(field, input.Focused())
}

// searchScopeChips filters which sources the query scans. All are on until a
// chip is switched off; the engine skips the source it no longer searches.
func (a *app) searchScopeChips(t *ui.Theme) {
	s := &a.searchAll
	// TODO(mygo 1.0): .PaddingStart(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.PaddingStart(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Wrap(true)).Children(func() {
		for _, source := range []searchSource{searchCollections, searchEnvironments, searchFlows} {
			on := s.searches(source)
			chip := uikit.FilterChip(searchSourceName(source), on).
				Label(locales.SearchInSource(searchSourceName(source)))
			if chip.Clicked() {
				a.toggleSearchScope(source)
			}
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
	if s.input == "" {
		return
	}
	line := locales.SearchResultsInResources(len(s.results), searchResourceCount(s.results))
	if s.replace.open {
		line = locales.ReplaceSearchResultsInResources(fmt.Sprint(a.replaceableSearchCount()),
			fmt.Sprint(searchReplaceableResources(s.results)))
	}
	// TODO(mygo 1.0): .PaddingStart(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.PaddingStart(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
		uikit.Tip(uikit.Meta(line).FontFeatures("tnum").Grow(1).SingleLine(), line)
		if s.running {
			uikit.Spinner(locales.SearchRunning()).Shrink(0)
		}
		if uikit.RowIconButton(locales.CollapseAll(), locales.CollapseAll(), lucide.ChevronsDownUp()).Size(18, 18).Clicked() {
			a.collapseAllSearch()
		}
		if uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).Size(18, 18).Clicked() {
			a.clearSearch()
		}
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
func (a *app) searchResults() {
	c := ui.Current()
	s := &a.searchAll

	tree := ui.TreeBase()
	tree.Root.Gap(0).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := 0; i < len(s.results); {
			source := s.results[i].source
			sourceEnd := i
			for sourceEnd < len(s.results) && s.results[sourceEnd].source == source {
				sourceEnd++
			}
			open := !s.collapsedSources[source]
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(fmt.Sprintf("search-source-%d", source))
			sourceItem := tree.Item(&open)
			sourceLabel := searchSourceName(source)
			sourceRow := searchTreeRow(sourceItem, 0).Label(locales.SearchSourceResults(sourceLabel))
			sourceRow.Children(func() {
				branchArrow(&open)
				uikit.Label(sourceLabel).Grow(1).SingleLine()
				searchCountBadge(sourceEnd - i)
			})
			// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			sourceRow.OnClick(func() {
				open = !open
			})
			if open == s.collapsedSources[source] {
				setCollapsed(&s.collapsedSources, source, !open)
			}
			sourceItem.Group(func() {
				ui.Box().Style(style.Width(style.Fill)).Children(func() {
					searchGuide(searchRowInset + searchChevronSize/2)
					for j := i; j < sourceEnd; {
						resource := s.results[j].resource
						resourceEnd := j
						for resourceEnd < sourceEnd && s.results[resourceEnd].resource == resource {
							resourceEnd++
						}
						key := searchResultKey(source, resource)
						resourceOpen := !s.collapsedResources[key]
						c.Key("search-resource-" + key)
						resourceItem := tree.Item(&resourceOpen)
						resourceRow := searchTreeRow(resourceItem, 1).Label(resource)
						resourceRow.Children(func() {
							branchArrow(&resourceOpen)
							a.searchResourceMark(s.results[j])
							a.searchResourceLabel(s.results[j])
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if s.replace.open && resourceRow.Hovered() {
								indices := a.resourceMatchIndices(source, resource)
								if len(indices) > 0 {
									if uikit.RowIconButton(locales.ReplaceAllInThisResource(),
										locales.ReplaceAllInThisResource(), lucide.Replace()).Size(18, 18).Clicked() {
										a.applySearchReplace(indices...)
									}
								}
								if uikit.RowIconButton(locales.DismissResult(),
									locales.DismissResult(), closeIcon).Size(18, 18).Clicked() {
									a.dismissSearchResource(source, resource)
								}
								return
							}
							if source == searchFlows && s.replace.open {
								uikit.Tip(ui.Icon(lucide.Lock()).Size(uikit.IconInline, uikit.IconInline).
									Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true)), locales.ReadOnly())
								return
							}
							searchCountBadge(resourceEnd - j)
						})
						// TODO(mygo 1.0): this handler changes resourceOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						resourceRow.OnClick(func() {
							resourceOpen = !resourceOpen
						})
						if resourceOpen == s.collapsedResources[key] {
							setCollapsed(&s.collapsedResources, key, !resourceOpen)
						}
						resourceItem.Group(func() {
							ui.Box().Style(style.Width(style.Fill)).Children(func() {
								searchGuide(searchRowInset + searchIndentStep + searchChevronSize/2)
								for at := j; at < resourceEnd; at++ {
									a.searchResultRow(tree, at)
								}
							})
						})
						j = resourceEnd
					}
				})
			})
			i = sourceEnd
		}
	})
}

// searchResourceMark is the type mark before a resource's name: the request
// method, a scope badge for a variable, the traffic icon for a flow.
func (a *app) searchResourceMark(result searchResult) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch result.source {
	case searchCollections:
		uikit.MethodLabel(result.method).FontSize(uikit.Scaled(uikit.TextMeta)).Shrink(0)
	case searchEnvironments:
		letter, label := a.variableScopeBadge(result)
		scopeBadge(letter, label)
	default:
		ui.Icon(captureIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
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
	t := c.Theme()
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
		// TODO(mygo 1.0): .Width(nameWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		nameBox := ui.Box().Style(style.Width(nameWidth), style.NoShrink(true), style.Overflow(style.Clip))
		nameBox.Children(func() {
			uikit.Body(name).SingleLine()
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if showDetail {
			// TODO(mygo 1.0): .Width(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(gap), style.NoShrink(true))
			detailBox := ui.Box().Style(style.Width(detailWidth), style.NoShrink(true), style.Overflow(style.Clip))
			detailBox.Children(func() {
				uikit.Meta(result.location).SingleLine()
			})
		}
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

// TODO(mygo 1.0): ui.TreeItemParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
func searchTreeRow(item ui.TreeItemParts, depth int) ui.Element {
	c := ui.Current()
	t := c.Theme()
	row := item.Row.FillWidth().Height(20).Padding(0, searchRowInset).
		PaddingStart(searchRowInset + float32(depth)*searchIndentStep).
		Gap(t.Space(uikit.SpaceXS)).Radius(uikit.RadiusControl).AlignItems(style.Center)
	if row.Hovered() {
		row.Background(style.Palette.SurfaceHover)
	}
	return row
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
	uikit.Meta(strconv.Itoa(count)).FontFeatures("tnum").Shrink(0).
		Padding(0, t.Space(uikit.SpaceXS)).Radius(uikit.RadiusInner).
		Background(uikit.Colors(t).Muted)
}

// TODO(mygo 1.0): ui.TreeParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
// searchResultRow is one matching line: its field name as a short muted
// prefix, the highlighted line cut with an ellipsis, and its actions while
// hovered or chosen. The current match takes the sidebar's selection look.
func (a *app) searchResultRow(tree ui.TreeParts, at int) {
	c := ui.Current()
	s := &a.searchAll
	result := s.results[at]
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(fmt.Sprintf("search-match-%d", at))
	item := tree.Item(nil)
	row := searchTreeRow(item, 2).Label(locales.OpenSearchResult(result.resource))
	if at == s.current {
		uikit.Selected(row, !a.windowBehind)
	}
	activate := func() { a.openSearchResult(result) }
	row.OnClick(activate)
	inline := s.replace.open && s.replace.input != "" && result.replaceable()
	row.Children(func() {
		uikit.Meta(searchFieldPrefix(result.field)).Shrink(0).SingleLine()
		a.searchMatchedLine(result, inline)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if s.replace.open && (row.Hovered() || at == s.current) {
			if result.replaceable() {
				if uikit.RowIconButton(locales.Replace(), locales.ReplaceThisMatch(), lucide.Replace()).Size(18, 18).Clicked() {
					a.replaceOneSearchMatch(at)
				}
			}
			if uikit.RowIconButton(locales.DismissResult(), locales.DismissResult(), closeIcon).Size(18, 18).Clicked() {
				a.dismissSearchMatch(at)
			}
		}
	})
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
	c := ui.Current()
	t := c.Theme()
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
					style.Background(p.Danger.Alpha(0.18)), style.Radius(2))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
			replacement := a.searchAll.query.expand(result.text, result.start, result.end, a.searchAll.replace.input)
			if a.searchAll.replace.preserve {
				replacement = preserveCase(result.match(), replacement)
			}
			ui.RichText(func() {
				ui.Text(replacement).Style(style.FontSize(size), style.TextColor(style.Palette.Text),
					style.Background(p.Success.Alpha(0.22)), style.Radius(2))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
		} else {
			ui.RichText(func() {
				ui.Text(match).Style(style.FontSize(size), style.TextColor(style.Palette.Text),
					style.Background(p.Warning.Alpha(0.30)), style.Radius(2))
			}).
				Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.NoShrink(true))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if tail != "" {
			ui.RichText(func() { ui.Text(tail).Style(style.FontSize(size)) }).Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		} else {
			ui.Spacer()
		}
	})
	return line
}
