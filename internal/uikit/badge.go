package uikit

import (
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StatusPill prints a status in its signal color. It uses the quiet filter
// pill: clear face, 22 points tall, 6 points either side, 12-point type and a
// full-pill corner. Status and method colors never fill a background here.
// The text sits in a row that centres it: MyGo draws text from the top of a
// text box, so a text given the height alone sat a few points high beside
// another line, as the SSE dialog's title did.
func StatusPill(label string, foreground s.Color) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Row().Style(s.Height(HeightControlSmall), s.Padding(0, t.Space(SpaceS)), s.Align(s.Center), s.Radius(HeightControlSmall/2)).Children(func() {
		ui.Text(label).Style(s.FontSize(Scaled(TextSmall)), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(foreground))
	})
}

// QueryChip is one condition in the query bar, written as the query syntax
// writes it. A filter is not a selection, so the chip is a neutral face. A
// click on its text runs edit, which turns it back into text to change; a
// condition with no syntax passes nil and has no such button. The × runs
// remove.
func QueryChip(text string, edit, remove func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Row().Key("query-chip:"+text).Style(s.Height(HeightChip), s.NoShrink(true), s.Padding(0, t.Space(SpaceHair)), s.Gap(0), s.Align(s.Center), s.Radius(RadiusInner), s.Background(P.Muted)).Children(func() {
		label := func() {
			ui.Text(text).Style(s.Font(FontMono), s.FontSize(Scaled(TextData)), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0), s.Ellipsis("…")).TruncateMiddle()
		}
		if edit == nil {
			ui.Row().Style(s.Padding(0, t.Space(SpaceXS))).Children(label)
		} else {
			b := Tip(ui.ButtonBase().Label(locales.QueryEditLabel(text)), locales.QueryEditTip(text)).
				Style(s.Height(HeightChip), s.MinWidth(0), s.Shrink(1), s.Padding(0, t.Space(SpaceXS)), s.Radius(RadiusInner), s.Align(s.Center), s.Hover(s.Background(P.MutedHover)))
			b.Children(label)
			b.OnClick(edit)
		}
		x := Tip(ui.ButtonBase().Label(locales.QueryRemoveLabel(text)), locales.QueryRemoveTip(text)).
			Style(s.Width(HeightChip), s.NoShrink(true), s.Height(HeightChip), s.Radius(RadiusInner), s.Justify(s.Center), s.Align(s.Center), s.TextColor(s.Palette.TextMuted),
				s.Hover(s.Background(P.MutedHover)))
		x.Children(func() { ui.Icon(closeIcon).Style(s.Width(IconInline), s.Height(IconInline)) })
		x.OnClick(remove)
	})
}

// MethodLabel is a method where it names the row's data: the URL bar, a tab
// or a table cell. It stays at the data size, so it reads as the row's own
// text. method is a string, or a binding the label and its ink follow.
func MethodLabel[V ui.StringValue](method V) ui.Element {
	m := String(method)
	return ui.Text(m).Style(s.Font(FontMono), s.FontSize(Scaled(TextData)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(func() s.Color { return methodColor(m(), &P) }), s.SingleLine(true))
}

// MethodTagSize is a method tag's size in the collection tree: much smaller
// than the request's name, so the name is what the row reads as, as Postman's
// sidebar sets it.
const MethodTagSize = 10

// MethodTag is a method as the collection tree's short column names it:
// monospace at weight 600 in the method's colour. Use MethodLabel everywhere
// the method is the row's own data.
func MethodTag[V ui.StringValue](method V) ui.Element {
	m := String(method)
	return ui.Text(m).Style(s.Font(FontMono), s.FontSize(Scaled(MethodTagSize)), s.FontWeight(600), s.TextColor(func() s.Color { return methodColor(m(), &P) }), s.SingleLine(true))
}
