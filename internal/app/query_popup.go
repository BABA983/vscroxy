package app

import (
	"slices"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (r queryRange) choices(q string, suggestions []querySuggestion, out []queryChoice) []queryChoice {
	for _, s := range suggestions {
		c := r.choice(q, s)
		if c.value == q || slices.ContainsFunc(out, func(other queryChoice) bool { return c.value == other.value }) {
			continue
		}
		out = append(out, c)
		if len(out) == maxQuerySuggestions {
			break
		}
	}
	return out
}

func queryRow(t *ui.Theme, item ui.Element, choice queryChoice) {
	item.Style(style.Height(uikit.MenuRowHeight), style.Padding(0, t.Space(uikit.SpaceM)),
		style.Gap(t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusInner), style.Align(style.Center),
		style.Checked(style.Background(uikit.P.Accent), style.TextColor(style.Palette.Text)),
		style.Hover(style.Background(uikit.P.MutedHover))).Children(func() {
		uikit.Mono(choice.text).Style(style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"))
		uikit.Meta(choice.hint).Style(style.SingleLine(true), style.NoShrink(true))
	})
}

func queryPopup(t *ui.Theme, cb *ui.ComboboxParts, text *ui.Signal[string], choices func(string, queryRange) []queryChoice, accept func(queryChoice) func()) {
	in := cb.Input
	// TextSelection isn't reactive. Read it alongside every edit and also
	// invalidate the rows on navigation without waking the workspace.
	cursor := ui.NewSignal([2]int{})
	refresh := func() { lo, hi := in.TextSelection(); cursor.Set([2]int{lo, hi}) }
	in.OnKeyUp(func(ui.KeyEvent) bool { refresh(); return false })
	ctx := ui.Current()
	in.OnPressInside(func() { ctx.Post(refresh) })
	current := func() (string, queryRange) {
		q := text.Get()
		lo, hi := in.TextSelection()
		return q, comparisonAt(q, runeToByte(q, lo), runeToByte(q, hi))
	}
	in.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyTab || k.Mods != 0 || !cb.Open() || in.Composing() {
			return false
		}
		value, _ := cb.Highlighted()
		q, r := current()
		for _, c := range choices(q, r) {
			// Enter preserves literal search. Tab takes its first completion.
			if c.submit || value != "" && value != q && c.value != value {
				continue
			}
			// A shortcut may replace just one word within a free-text phrase.
			start := c.caret - utf8.RuneCountInString(c.text)
			end := c.caret + utf8.RuneCountInString(q) - utf8.RuneCountInString(c.value)
			in.ReplaceText(start, end, c.text)
			cb.Close()
			accept(c)()
			return true
		}
		return false
	})
	uikit.ComboboxPopup(cb, func(panel ui.Element) {
		panel.Style(style.Padding(t.Space(uikit.SpaceXS)), style.Margin(t.Space(uikit.SpaceS), 0, 0, 0))
		ui.For(func() []queryChoice {
			cursor.Get()
			if in.Composing() {
				return nil
			}
			return choices(current())
		}, func(c queryChoice) queryChoice { return c }, func(c queryChoice) {
			queryRow(t, cb.Item(c.value).Label(c.value).OnClick(accept(c)), c)
		})
	})
}
