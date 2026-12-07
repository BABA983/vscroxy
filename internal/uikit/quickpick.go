package uikit

import (
	"runtime"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// QuickPickItem is one row of a QuickPick. Label is what the row shows; Search
// is extra text fuzzy matching reads without showing, such as a request's URL;
// Detail is the muted fact at the row's end, such as its collection.
type QuickPickItem struct {
	ID       string
	Label    string
	Search   string
	Detail   string
	Method   string
	Icon     *ui.SVG
	Dirty    bool
	Closable bool
	// Current marks the row the view already shows, as the active tab. The
	// row keeps it as an accent dot instead of the selection's wash, so the
	// wash stays the keyboard's.
	Current bool

	// matches are the label's fuzzy runs, filled by the picker.
	matches []fuzzy.Match
}

// QuickPickGroup is one titled run of rows. Groups keep the caller's order,
// as the open tabs keep their recency order.
type QuickPickGroup struct {
	Title string
	Items []QuickPickItem
}

// QuickPickState is a picker's query and highlighted row. Keep it in the app
// so the query survives the frames while the popover is open.
type QuickPickState struct {
	Query    string
	Selected int
}

// QuickPickOptions draws a quick pick under anchor: a focused search field,
// grouped rows with fuzzy highlights, and the keys that move, open and close
// them. The caller supplies the rows; matching, drawing and keys live here so
// every searchable list behaves alike.
type QuickPickOptions struct {
	Open        *bool
	State       *QuickPickState
	Groups      func() []QuickPickGroup
	Placeholder string
	Empty       string
	Width       float32
	OnActivate  func(id string)
	OnClose     func(id string)
}

// QuickPick draws the popover. anchor.Clicked toggles it; the command that
// opens a picker from the palette sets Open itself.
func QuickPick(anchor ui.Element, o QuickPickOptions) {
	c := ui.Current()
	s := o.State
	if s == nil {
		s = &QuickPickState{}
	}
	t, p := c.Theme(), Colors(c.Theme())
	width := o.Width
	if width == 0 {
		width = 320
	}
	if anchor.Clicked() {
		*o.Open = !*o.Open
		s.Query, s.Selected = "", 0
	}
	groups := quickPickMatches(o.Groups(), s.Query, &s.Selected)
	ui.PopoverBase(anchor, o.Open, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		MenuPanel(panel).Style(style.Width(width), style.Padding(t.Space(SpaceS)), style.Gap(t.Space(SpaceXS)))
		field, input := quickPickField(&s.Query, o.Placeholder)
		field.FillWidth()
		if input.Changed() {
			s.Selected = 0
		}
		// The picker owns these keys while it is open; the field keeps the
		// focus, so typing continues after a move.
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, ui.KeyDown, func() { quickPickStep(groups, &s.Selected, 1) })
		c.OnShortcut(0, ui.KeyUp, func() { quickPickStep(groups, &s.Selected, -1) })
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != ui.Cmd || k.Key != ui.KeyBackspace {
				return false
			}
			if item, ok := quickPickSelected(groups, s.Selected); ok && item.Closable && o.OnClose != nil {
				o.OnClose(item.ID)
			}
			return true
		})
		var selected ui.Element
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if quickPickCount(groups) == 0 {
			// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(t.Space(SpaceS), t.Space(SpaceM))).Children(func() {
				Hint(o.Empty)
			})
		} else {
			// The rows clear the overlay bar at the list's end while the list
			// has more than fits, so the close button never sits under the
			// thumb. The bar keeps its track 4 points in from the list's
			// edges, with the same air at its top and bottom.
			overflow := quickPickOverflows(groups)
			ui.ScrollView().Style(style.MaxHeight(quickPickMaxHeight), style.Grow(1)).
				ScrollbarStyle(OverlayScrollbar(t)).
				ScrollbarInsets(style.Pad(t.Space(SpaceXS), t.Space(SpaceXS), t.Space(SpaceXS), 0)).Children(func() {
				index := 0
				for _, group := range groups {
					if group.Title != "" {
						// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Height(22), style.Padding(0, t.Space(SpaceS)), style.Align(style.Center)).Children(func() {
							Meta(group.Title).Style(style.SingleLine(true))
						})
					}
					for _, item := range group.Items {
						at := index
						row := quickPickRow(item, at == s.Selected, overflow)
						if at == s.Selected {
							selected = row
						}
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if item.Closable && o.OnClose != nil && (row.Hovered() || at == s.Selected) {
							row.Children(func() {
								close := RowIconButton(locales.CloseTabNamed(item.Label), locales.Close(), closeIcon)
								// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
								close.Size(16, 16).Shrink(0)
								close.OnClick(func() {
									o.OnClose(item.ID)
								})
							})
						}
						// TODO(mygo 1.0): this handler changes s.Selected, *o.Open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						row.OnClick(func() {
							s.Selected = at
							if o.OnActivate != nil {
								*o.Open = false
								o.OnActivate(item.ID)
							}
						})
						index++
					}
				}
			})
		}
		if input.Submitted() {
			if item, ok := quickPickSelected(groups, s.Selected); ok && o.OnActivate != nil {
				*o.Open = false
				o.OnActivate(item.ID)
			}
		}
		if selected.Valid() {
			selected.ScrollIntoView()
		}
		// TODO(mygo 1.0): .Background(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(style.Fill), style.Height(HairlineWidth), style.Background(p.Border))
		// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(SpaceXS), t.Space(SpaceS)), style.Gap(t.Space(SpaceS)), style.Align(style.Center)).Children(func() {
			Kbd("↑↓")
			Small(locales.SelectHint())
			Kbd("↵")
			Small(locales.Open())
			Kbd("esc")
			Small(locales.Close())
			closeKeys := "⌘⌫"
			if runtime.GOOS != "darwin" {
				closeKeys = "Ctrl+⌫"
			}
			Kbd(closeKeys)
			Small(locales.CloseTab())
		})
	})
}

// quickPickField is the picker's search field: the field face without a
// separate box inside the popover's own.
func quickPickField(value *string, placeholder string) (ui.Element, ui.Element) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Height(HeightControl), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, t.Space(SpaceXS)), style.Radius(RadiusControl))
	var input ui.Element
	row.Children(func() {
		ui.Icon(lucide.Search()).Size(IconInline, IconInline).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input = ui.TextInputBase(value).
			Placeholder(placeholder).Style(style.Height(HeightControl), style.FontSize(Scaled(TextSmall)), style.Padding(0, t.Space(SpaceS)), style.Grow(1), style.MinWidth(0)).FocusRing(false).
			Label(locales.SearchTabs())
		input.AutoFocus()
	})
	return FieldFace(row, input.Focused()), input
}

// quickPickMaxHeight bounds the list: the search field, the list and the
// footer stay inside about half of a tall window.
const quickPickMaxHeight = 340

// quickPickOverflows reports whether the rows and group titles take more than
// the list's height. It is what decides the room the rows give the overlay
// bar, which is only drawn while the list scrolls.
func quickPickOverflows(groups []QuickPickGroup) bool {
	height := float32(0)
	for _, group := range groups {
		if group.Title != "" {
			height += 22
		}
		height += float32(len(group.Items)) * HeightRow
	}
	return height > quickPickMaxHeight
}

// quickPickRow draws one item: its method or icon, highlighted label, dirty
// mark and muted detail, over the selected wash. Hovering shows the close
// button but never a second wash: the keyboard's selection is the one
// highlighted row, and the view's current row keeps an accent dot instead.
func quickPickRow(item QuickPickItem, selected, overflow bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	pad := t.Space(SpaceS)
	if overflow {
		pad += ScrollbarInset(t)
	}
	// TODO(mygo 1.0): .Padding(pad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Height(HeightRow), style.Padding(0, pad, 0, t.Space(SpaceS)), style.Gap(t.Space(SpaceS)), style.Radius(RadiusControl), style.Align(style.Center))
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(p.Muted)
	}
	row.Children(func() {
		if item.Method != "" {
			// The tag is smaller than the label, so the two share a
			// baseline: the label sets the line and the tag follows it.
			// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(SpaceS)), style.Align(style.Baseline)).Children(func() {
				MethodTag(item.Method).Style(style.NoShrink(true))
				label := quickPickLabel(item)
				// TODO(mygo 1.0): .SingleLine is an attribute now: put s.SingleLine(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
				label.Grow(1).MinWidth(0).SingleLine()
			})
		} else {
			if item.Icon != nil {
				ui.Icon(item.Icon).Size(IconInline, IconInline).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
			label := quickPickLabel(item)
			// TODO(mygo 1.0): .SingleLine is an attribute now: put s.SingleLine(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			label.Grow(1).MinWidth(0).SingleLine()
		}
		if item.Dirty {
			ui.Box().Size(6, 6).Style(style.Radius(3), style.Background(style.Palette.Text), style.NoShrink(true))
		}
		if item.Detail != "" {
			Meta(item.Detail).Style(style.SingleLine(true), style.NoShrink(true), style.MaxWidth(132))
		}
		if item.Current {
			ui.Box().Size(6, 6).Style(style.Radius(3), style.Background(style.Palette.Accent), style.NoShrink(true))
		}
	})
	return row
}

// quickPickLabel draws the label with the fuzzy runs in the primary ink.
func quickPickLabel(item QuickPickItem) ui.Element {
	c := ui.Current()
	if len(item.matches) == 0 {
		return Body(item.Label)
	}
	spans := quickPickSpans(item.Label, item.matches, Colors(c.Theme()).Primary, Scaled(TextBody))
	return ui.Spans(spans).Label(item.Label)
}

// quickPickSpans splits plain into spans that always concatenate back to plain.
func quickPickSpans(plain string, matches []fuzzy.Match, ink style.Color, size float32) []ui.Span {
	runes := []rune(plain)
	spans := make([]ui.Span, 0, len(matches)*2+1)
	at := 0
	for _, match := range matches {
		if match.Start < at || match.End <= match.Start || match.End > len(runes) {
			continue
		}
		if match.Start > at {
			spans = append(spans, ui.Span{Text: string(runes[at:match.Start]), Style: style.FontSize(size)})
		}
		spans = append(spans, ui.Span{
			Text: string(runes[match.Start:match.End]), Style: style.Of(style.FontSize(size),
				style.TextColor(ink), style.FontWeight(600)),
		})
		at = match.End
	}
	if at < len(runes) {
		spans = append(spans, ui.Span{Text: string(runes[at:]), Style: style.FontSize(size)})
	}
	return spans
}

// quickPickMatches filters and highlights the groups. Selected stays within
// the rows shown.
func quickPickMatches(groups []QuickPickGroup, query string, selected *int) []QuickPickGroup {
	prepared := fuzzy.PrepareQuery(query)
	cache := fuzzy.NewFuzzyScorerCache()
	accessor := quickPickAccessor{}
	out := make([]QuickPickGroup, 0, len(groups))
	for _, group := range groups {
		matched := QuickPickGroup{Title: group.Title}
		for _, item := range group.Items {
			if query == "" {
				matched.Items = append(matched.Items, item)
				continue
			}
			score := fuzzy.ScoreItemFuzzy(item, prepared, true, accessor, cache)
			if score == nil || score.Score == 0 {
				continue
			}
			item.matches = score.LabelMatch
			matched.Items = append(matched.Items, item)
		}
		if len(matched.Items) > 0 {
			out = append(out, matched)
		}
	}
	*selected = clampSelection(*selected, quickPickCount(out))
	return out
}

func quickPickCount(groups []QuickPickGroup) int {
	n := 0
	for _, group := range groups {
		n += len(group.Items)
	}
	return n
}

func clampSelection(selected, count int) int {
	if count == 0 {
		return 0
	}
	return max(0, min(count-1, selected))
}

func quickPickStep(groups []QuickPickGroup, selected *int, dir int) {
	*selected = clampSelection(*selected+dir, quickPickCount(groups))
}

func quickPickSelected(groups []QuickPickGroup, selected int) (QuickPickItem, bool) {
	at := 0
	for _, group := range groups {
		for _, item := range group.Items {
			if at == selected {
				return item, true
			}
			at++
		}
	}
	return QuickPickItem{}, false
}

type quickPickAccessor struct{}

func (quickPickAccessor) GetItemLabel(item QuickPickItem) string { return item.Label }
func (quickPickAccessor) GetItemDescription(item QuickPickItem) (string, bool) {
	if item.Search == "" {
		return "", false
	}
	return item.Search, true
}
func (quickPickAccessor) GetItemPath(QuickPickItem) (string, bool) { return "", false }
