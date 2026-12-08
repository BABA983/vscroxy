package uikit

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tipBreakRun is how many characters a tip lets run before it breaks them.
const tipBreakRun = 32

// Tip gives e a tip of the kit's look: the canvas on the popover shadow, a
// hairline edge, RadiusPanel, 6 by 10 of padding and the small text role at
// the normal ink. It is the one tip the app draws; nothing styles its own.
// A URL or another long run breaks after / ? & = - _ . and every 32
// characters, so a tip never runs off the window. text is a string, or a
// binding the tip follows.
//
// The timing is MyGo's TooltipBase: the pointer rests for TooltipDelay (120ms)
// before the tip appears, and within two thirds of it
// after a tip goes the next shows at once, so moving along a row of controls
// does not wait again. Keyboard focus shows the tip at once; Escape hides it;
// it goes above e, or below where there is no room. e is described to
// assistive technology.
func Tip[T ui.StringValue](e ui.Element, text T) ui.Element {
	return TipKeys(e, text)
}

// TipKeys is Tip with the shortcut as quiet text after the sentence:
// TipKeys(b, "Hide sidebar", "⌘", "B") reads "⌘B".
func TipKeys[T ui.StringValue](e ui.Element, text T, keys ...string) ui.Element {
	if v, ok := any(text).(string); ok && v == "" && len(keys) == 0 {
		return e
	}
	t := ui.Untrack(ui.Current().Theme)
	sentence := String(text)
	// The tip's text is what assistive technology reads of e: the sentence,
	// then its keys.
	ui.TooltipBase(e, func() string { return tipDescription(sentence(), keys) }, func(tip ui.Element) {
		tipFace(tip)
		tip.Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(SpaceS))).Children(func() {
				ui.Show(func() bool { return sentence() != "" }, func() {
					ui.Text(func() string { return breakTip(sentence()) }).Style(style.FontSize(Scaled(TextSmall)), style.LineHeight(LineSmall), style.TextColor(style.Palette.Text))
				})
				if len(keys) > 0 {
					ui.Text(shortcutLabel(keys)).Style(style.FontSize(Scaled(TextMeta)), style.FontWeight(style.Weight(WeightMedium)), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				}
			})
		})
	})
	return e
}

// shortcutLabel joins modifiers without a gap and named keys with one, so
// "⌘"+"B" is ⌘B and "Ctrl"+"S" is Ctrl S.
func shortcutLabel(keys []string) string {
	var label strings.Builder
	for i, key := range keys {
		if i > 0 && utf8.RuneCountInString(keys[i-1]) > 1 {
			label.WriteByte(' ')
		}
		label.WriteString(key)
	}
	return label.String()
}

// tipDescription is what assistive technology reads for a tip: the sentence,
// then the keys it names.
func tipDescription(text string, keys []string) string {
	if len(keys) == 0 {
		return text
	}
	return text + " (" + shortcutLabel(keys) + ")"
}

// tipFace is the one surface a tip and a hover card share: a square popover
// face, 2×4 inset, 450-point wrap and three-layer shadow. The tip's
// own short words do not need a corner or a border as a card would.
func tipFace(tip ui.Element) {
	tip.Style(style.Background(P.Background), style.TextColor(style.Palette.Text), style.Radius(0), style.MaxWidth(Scaled(TipMaxWidth)),
		style.Padding(TipPaddingY, TipPaddingX), ShadowPopover.Attr())
}

// cardFace is the rich hover card: a 320-point panel with the same shadow as
// the small tip and 12 points of inset on all four sides.
func cardFace(tip ui.Element) {
	tip.Style(style.Background(P.Background), style.TextColor(style.Palette.Text), style.Radius(RadiusControl),
		style.Width(Scaled(CardTipWidth)), style.MaxWidth(Scaled(TipMaxWidth)),
		style.Padding(Scaled(CardTipPaddingY), Scaled(CardTipPaddingX), Scaled(CardTipPaddingBottom), Scaled(CardTipPaddingX)), ShadowPopover.Attr())
}

// TipSurface gives a tip built by the caller the kit's one face: a square
// popover panel. It is for a tip whose content is more than text and
// key/value rows, as a field's list of variables; the timing, placement and
// dismissal are still TooltipBase's.
func TipSurface(tip ui.Element) {
	tipFace(tip)
}

// DetailTip gives e the rich hover card behind a response's status, time,
// size and network facts. description is what the card is about, for
// assistive technology; it becomes e's description, and MyGo shows no tip
// without one. width is the card's own width, clamped to the window; body
// styles the popover panel and adds its children, each time the card shows:
// the panel is already a popover face with 12 points of padding on every
// side and no gap, so each card sets the rhythm of its own sections. It
// shows by e as a tip does, after the same short rest.
func DetailTip(e ui.Element, description string, width float32, body func(panel ui.Element)) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	size := c.Size()
	ui.TooltipBase(e, description, func(tip ui.Element) {
		PopoverPanel(tip).Style(style.Width(func() float32 {
			if window := size.Get().Width; window > 0 {
				return max(1, min(width, window-2*WindowMargin))
			}
			return width
		}), style.Padding(t.Space(SpaceL)), style.Gap(0))
		body(tip)
	})
	return e
}

// HoverCard is the rich tip of a row: a title, one line of facts under it,
// and named values. It is for what a row cannot show in its width, as the
// full URL, method and status of a captured request. A card that answers for
// several things, as a capture that several saved requests match, gives one
// Block per thing instead.
type HoverCard struct {
	Title string
	Meta  string
	Rows  []HoverCardRow
	// Blocks are groups drawn under the title block, each a hairline apart.
	// A block has a title of its own, its meta and its rows.
	Blocks []HoverCardBlock
	// description is what assistive technology reads, built when the card
	// is made (NewHoverCard). A card made as a literal builds it per use.
	description string
}

// HoverCardRow is one named value of a HoverCard. Its key is a label, never
// a request's name: a key is one line in a fixed column.
type HoverCardRow struct {
	Key   string
	Value string
}

// HoverCardBlock is one named group of a HoverCard: a title, its facts under
// it and named values, as one match of a capture among several.
type HoverCardBlock struct {
	Title string
	Meta  string
	Rows  []HoverCardRow
}

// NewHoverCard builds a card and the description assistive technology reads
// from it, once. A table builds a card for a row and gives it to each of the
// row's cells; building that description per cell allocated a string for
// every key and value on every frame.
func NewHoverCard(title, meta string, rows []HoverCardRow) HoverCard {
	card := HoverCard{Title: title, Meta: meta, Rows: rows}
	card.description = card.describe()
	return card
}

// describe reads the card as one sentence for assistive technology.
func (card HoverCard) describe() string {
	parts := make([]string, 0, 2+len(card.Rows))
	add := func(title, meta string, rows []HoverCardRow) {
		if title != "" {
			parts = append(parts, title)
		}
		if meta != "" {
			parts = append(parts, meta)
		}
		for _, row := range rows {
			if row.Key != "" || row.Value != "" {
				parts = append(parts, strings.TrimSpace(row.Key+": "+row.Value))
			}
		}
	}
	add(card.Title, card.Meta, card.Rows)
	for _, block := range card.Blocks {
		add(block.Title, block.Meta, block.Rows)
	}
	return strings.Join(parts, ". ")
}

// CardTip gives e a rich tip: a title, one line of meta and key/value rows on
// a 320-point card. It waits longer than a one-line tip and is
// described to assistive technology by its text, since MyGo's tooltip itself
// is not read. TooltipBase's placement keeps it clear of the window's edges.
func CardTip(e ui.Element, card HoverCard) ui.Element {
	c := ui.Current()
	if card.Title == "" && card.Meta == "" && len(card.Rows) == 0 && len(card.Blocks) == 0 {
		return e
	}
	t := ui.Untrack(c.Theme)
	if card.description == "" {
		card.description = card.describe()
	}
	ui.TooltipBase(e, card.description, func(tip ui.Element) {
		cardFace(tip)
		cardWait(tip, e)
		tip.Children(func() {
			ui.Column().Style(style.Gap(t.Space(SpaceM))).Children(func() {
				if card.Title != "" || card.Meta != "" || len(card.Rows) > 0 {
					hoverCardBlock(t, card.Title, card.Meta, card.Rows)
				}
				for i, block := range card.Blocks {
					if i > 0 || card.Title != "" || card.Meta != "" || len(card.Rows) > 0 {
						ui.Divider()
					}
					hoverCardBlock(t, block.Title, block.Meta, block.Rows)
				}
			})
		})
	})
	return e
}

// CardTipBeside is CardTip for a sidebar row. MyGo places every tip by its
// anchor alike, above it or below where there is no room, so the card no
// longer lies beside the row.
func CardTipBeside(e ui.Element, card HoverCard) ui.Element {
	return CardTip(e, card)
}

// A rich card appears much later than a one-line tip: about 650ms after the
// pointer settles.
const cardTipDelay = 650 * time.Millisecond

// cardWait keeps a card shown for the pointer unseen until it has rested on
// anchor for cardTipDelay. The window's tips share one delay, the theme's
// TooltipDelay, after which the card's tip shows; the card waits out the
// rest. A card shown for the keyboard focus shows at once, as a tip does.
func cardWait(tip, anchor ui.Element) {
	c := ui.Current()
	delay := ui.Untrack(c.Theme).TooltipDelay
	if delay == 0 {
		delay = 600 * time.Millisecond // MyGo's own when the theme sets none.
	}
	rest := cardTipDelay - max(delay, 0)
	if rest <= 0 || ui.Untrack(anchor.Focused) {
		return
	}
	waiting := ui.NewSignal(true)
	tip.Style(style.When(waiting.Get, style.Opacity(0)))
	ui.OnCleanup(c.After(rest, func() { waiting.Set(false) }))
}

// hoverCardBlock draws one group of a card: a title that wraps to three lines
// at most, one line of meta 4 points under it, and the rows 8 points under the
// meta. A row's key is a label in a fixed 72-point column that never wraps, so
// a long one ends in an ellipsis instead of a column one character wide; its
// value takes the rest and wraps at any character of a URL.
func hoverCardBlock(t *ui.Theme, title, meta string, rows []HoverCardRow) {
	ui.Column().Children(func() {
		if title != "" {
			ui.Text(breakTip(title)).Style(style.FontSize(Scaled(TextBody)), style.FontWeight(style.Weight(WeightMedium)), style.LineHeight(LineBody), style.TextColor(style.Palette.Text), style.MaxLines(3))
		}
		if meta != "" {
			line := Meta(meta).Style(style.SingleLine(true))
			if title != "" {
				line.Style(style.Padding(t.Space(SpaceXS), 0, 0, 0))
			}
		}
		if len(rows) > 0 {
			ui.Column().Style(style.Gap(t.Space(SpaceS)), style.Padding(t.Space(SpaceM), 0, 0, 0)).Children(func() {
				for _, row := range rows {
					if row.Key == "" && row.Value == "" {
						continue
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(SpaceM)), style.Align(style.Start)).Children(func() {
						Small(row.Key).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Width(Scaled(CardKeyWidth)), style.NoShrink(true))
						// A URL reads as text here, not as code: the card is a
						// sentence about the row, and one face holds it.
						Small(breakTip(row.Value)).Style(style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
					})
				}
			})
		}
	})
}

// breakTip gives a tip's text places to wrap only where a word cannot fit:
// a URL, or a run longer than the limit. Prose keeps its own spaces and
// punctuation, so a sentence is not cut at every dash.
func breakTip(s string) string {
	if strings.Contains(s, "://") {
		return breakURL(s)
	}
	run := 0
	for _, r := range s {
		switch r {
		case ' ', '\n', '\t':
			run = 0
			continue
		}
		run++
		if run > tipBreakRun {
			return breakLong(s)
		}
	}
	return s
}

// breakURL gives a URL places to wrap only between its parts: after a slash,
// a question mark and an ampersand. Its host never breaks inside a label: a
// hyphen takes a word joiner, which the text engine would otherwise break at,
// and a dot takes a zero-width space, so a host too long for the card wraps
// between labels rather than through one. A long path segment without a
// dividing character stays whole, as a word does.
func breakURL(s string) string {
	start := strings.Index(s, "://")
	if start < 0 {
		return breakLong(s)
	}
	end := len(s)
	for i := start + 3; i < len(s); i++ {
		if c := s[i]; c == '/' || c == '?' || c == '#' {
			end = i
			break
		}
	}
	var b strings.Builder
	host := strings.ReplaceAll(s[:end], "-", "-\u2060")
	b.WriteString(strings.ReplaceAll(host, ".", ".\u200b"))
	for _, r := range s[end:] {
		b.WriteRune(r)
		if r == '/' || r == '?' || r == '&' {
			b.WriteRune('\u200b')
		}
	}
	return strings.TrimSuffix(b.String(), "\u200b")
}

// breakLong gives a long run places to wrap. It takes the characters that
// already divide a value and, for a run that has none of them, breaks after 32
// characters.
func breakLong(s string) string {
	const limit = tipBreakRun
	var b strings.Builder
	run := 0
	for _, r := range s {
		b.WriteRune(r)
		if r == '\u200b' {
			run = 0
			continue
		}
		run++
		if strings.ContainsRune("/?&=-_.", r) || run >= limit {
			b.WriteRune('\u200b')
			run = 0
		}
	}
	return strings.TrimSuffix(b.String(), "\u200b")
}
