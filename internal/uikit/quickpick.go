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

// QuickPickState is a picker's query and highlighted row, as signals the app
// keeps (NewQuickPickState), so it can open a picker on a query of its own and
// read which row is highlighted.
type QuickPickState struct {
	Query    *ui.Signal[string]
	Selected *ui.Signal[int]
}

// NewQuickPickState returns an empty query on the first row.
func NewQuickPickState() *QuickPickState {
	return &QuickPickState{Query: ui.NewSignal(""), Selected: ui.NewSignal(0)}
}

// QuickPickOptions draws a quick pick under anchor: a focused search field,
// grouped rows with fuzzy highlights, and the keys that move, open and close
// them. The caller supplies the rows; matching, drawing and keys live here so
// every searchable list behaves alike. Groups is read in a binding, so the
// rows follow the signals it reads while the picker is open.
type QuickPickOptions struct {
	Open        *ui.Signal[bool]
	State       *QuickPickState
	Groups      func() []QuickPickGroup
	Placeholder string
	Empty       string
	Width       float32
	OnActivate  func(id string)
	OnClose     func(id string)
}

// QuickPick draws the popover while o.Open is true. A click on anchor toggles
// it on an empty query; the command that opens a picker from the palette sets
// Open itself.
func QuickPick(anchor ui.Element, o QuickPickOptions) {
	t := ui.Untrack(ui.Current().Theme)
	st := o.State
	if st == nil {
		st = NewQuickPickState()
	}
	width := o.Width
	if width == 0 {
		width = 320
	}
	anchor.OnClick(func() {
		o.Open.Set(!o.Open.Peek())
		st.Query.Set("")
		st.Selected.Set(0)
	})
	groups := ui.NewMemoFunc(func() []QuickPickGroup { return quickPickMatches(o.Groups(), st.Query.Get()) }, nil)
	// The highlighted row stays within the rows shown.
	selected := func() int { return clampSelection(st.Selected.Get(), quickPickCount(groups.Get())) }
	step := func(dir int) {
		st.Selected.Set(clampSelection(ui.Untrack(selected)+dir, quickPickCount(groups.Peek())))
	}
	activate := func() {
		if item, ok := quickPickSelected(groups.Peek(), ui.Untrack(selected)); ok && o.OnActivate != nil {
			o.Open.Set(false)
			o.OnActivate(item.ID)
		}
	}
	ui.PopoverBase(anchor, o.Open, func(panel ui.Element) {
		MenuPanel(panel).Style(style.Radius(RadiusCard), style.Width(width), style.Padding(t.Space(SpaceS)), style.Gap(t.Space(SpaceXS)))
		field, input := quickPickField(st.Query, o.Placeholder)
		field.Style(style.Width(style.Fill))
		// The picker owns these keys while it is open; the field keeps the
		// focus, so typing continues after a move.
		input.OnChange(func() { st.Selected.Set(0) }).OnSubmit(activate).OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Mods == 0 && k.Key == ui.KeyDown:
				step(1)
			case k.Mods == 0 && k.Key == ui.KeyUp:
				step(-1)
			case k.Mods == ui.Cmd && k.Key == ui.KeyBackspace:
				if item, ok := quickPickSelected(groups.Peek(), ui.Untrack(selected)); ok && item.Closable && o.OnClose != nil {
					o.OnClose(item.ID)
				}
			default:
				return false
			}
			return true
		})
		ui.Show(func() bool { return quickPickCount(groups.Get()) == 0 }, func() {
			ui.Row().Style(style.Padding(t.Space(SpaceS), t.Space(SpaceM))).Children(func() {
				Hint(o.Empty)
			})
		}, func() {
			// The rows clear the overlay bar at the list's end while the list
			// has more than fits, so the close button never sits under the
			// thumb. The bar keeps its track 4 points in from the list's
			// edges, with the same air at its top and bottom.
			ui.ScrollView().Style(style.MaxHeight(quickPickMaxHeight), style.Grow(1)).
				ScrollbarStyle(SmallScrollbar).
				ScrollbarInsets(style.Pad(t.Space(SpaceXS), t.Space(SpaceXS), t.Space(SpaceXS), 0)).Children(func() {
				// The rows are made anew as the matches change; the field
				// is outside them, so typing keeps its focus.
				ui.Dynamic(func() {
					shown := groups.Get()
					overflow := quickPickOverflows(shown)
					var rows []ui.Element
					index := 0
					for _, group := range shown {
						if group.Title != "" {
							ui.Row().Style(style.Height(22), style.Padding(0, t.Space(SpaceS)), style.Align(style.Center)).Children(func() {
								Meta(group.Title).Style(style.SingleLine(true))
							})
						}
						for _, item := range group.Items {
							at := index
							isSelected := func() bool { return selected() == at }
							row := quickPickRow(item, isSelected, overflow)
							rows = append(rows, row)
							if item.Closable && o.OnClose != nil {
								hovered := ui.NewSignal(false)
								row.OnHover(hovered.Set)
								row.Children(func() {
									ui.Show(func() bool { return hovered.Get() || isSelected() }, func() {
										RowIconButton(locales.CloseTabNamed(item.Label), locales.Close(), closeIcon).
											Style(style.Width(16), style.Height(16), style.NoShrink(true)).
											OnClick(func() { o.OnClose(item.ID) })
									})
								})
							}
							row.OnClick(func() {
								st.Selected.Set(at)
								if o.OnActivate != nil {
									o.Open.Set(false)
									o.OnActivate(item.ID)
								}
							})
							index++
						}
					}
					// The highlighted row scrolls into view as the keys move it.
					ui.Effect(func() {
						if i := selected(); i < len(rows) {
							rows[i].ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				})
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(HairlineWidth), style.Background(P.Border))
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
func quickPickField(value *ui.Signal[string], placeholder string) (ui.Element, *ui.TextInputElement) {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(style.Height(HeightControl), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, t.Space(SpaceXS)), style.Radius(RadiusControl))
	var input *ui.TextInputElement
	row.Children(func() {
		ui.Icon(lucide.Search()).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		input = ui.TextInputBase(value).Placeholder(placeholder)
		input.FocusRing(false).Label(locales.SearchTabs()).AutoFocus().
			Style(style.Height(HeightControl), style.FontSize(Scaled(TextSmall)), style.Padding(0, t.Space(SpaceS)), style.Grow(1), style.MinWidth(0))
	})
	return FieldFace(row), input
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
// mark and muted detail, over the selected wash while selected holds.
// Hovering shows the close button but never a second wash: the keyboard's
// selection is the one highlighted row, and the view's current row keeps an
// accent dot instead.
func quickPickRow(item QuickPickItem, selected func() bool, overflow bool) ui.Element {
	t := ui.Current().Theme()
	pad := t.Space(SpaceS)
	if overflow {
		pad += SmallScrollbar.TrackWidth
	}
	row := ui.Row().Style(style.Height(HeightRow), style.Padding(0, pad, 0, t.Space(SpaceS)), style.Gap(t.Space(SpaceS)), style.Radius(RadiusControl), style.Align(style.Center),
		style.When(selected, style.Background(WashChosen)))
	row.Children(func() {
		if item.Method != "" {
			// The tag is smaller than the label, so the two share a
			// baseline: the label sets the line and the tag follows it.
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(SpaceS)), style.Align(style.Baseline)).Children(func() {
				MethodTag(item.Method).Style(style.NoShrink(true))
				quickPickLabel(item).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			})
		} else {
			if item.Icon != nil {
				ui.Icon(item.Icon).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
			quickPickLabel(item).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		}
		if item.Dirty {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(RadiusRound), style.Background(style.Palette.Text), style.NoShrink(true))
		}
		if item.Detail != "" {
			Meta(item.Detail).Style(style.SingleLine(true), style.NoShrink(true), style.MaxWidth(132))
		}
		if item.Current {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(RadiusRound), style.Background(style.Palette.Accent), style.NoShrink(true))
		}
	})
	return row
}

// quickPickLabel draws the label with the fuzzy runs in the primary ink.
func quickPickLabel(item QuickPickItem) ui.Element {
	if len(item.matches) == 0 {
		return Body(item.Label)
	}
	spans := quickPickSpans(item.Label, item.matches, P.Primary, Scaled(TextBody))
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

// quickPickMatches filters and highlights the groups.
func quickPickMatches(groups []QuickPickGroup, query string) []QuickPickGroup {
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
