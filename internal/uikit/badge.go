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
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.Height(HeightControlSmall), s.Padding(0, t.Space(SpaceS)), s.Align(s.Center), s.Radius(HeightControlSmall/2)).Children(func() {
		ui.Text(label).Style(s.FontSize(Scaled(TextSmall)), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(foreground))
	})
}

// QueryChip is one condition in the query bar, written as the query syntax
// writes it. A filter is not a selection, so the chip is a neutral face. A
// click on its text runs edit, which turns it back into text to change; a
// condition with no syntax passes nil and has no such button. The × runs
// remove. Both run after the chip is built.
func QueryChip(text string, edit, remove func()) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Padding(t.Space(SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Key("query-chip:"+text).Style(s.Height(HeightChip), s.NoShrink(true), s.Padding(0, t.Space(SpaceHair)), s.Gap(0), s.Align(s.Center), s.Radius(RadiusInner), s.Background(p.Muted)).Children(func() {
		label := func() {
			ui.Text(text).Style(s.Font(FontMono), s.FontSize(Scaled(TextData)), s.TextColor(s.Palette.Text), s.SingleLine(true))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if edit == nil {
			// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(0, t.Space(SpaceXS))).Children(label)
		} else {
			// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			b := Tip(ui.ButtonBase().Label(locales.QueryEditLabel(text)), locales.QueryEditTip(text)).
				Style(s.Height(HeightChip), s.Padding(0, t.Space(SpaceXS)), s.Radius(RadiusInner), s.Align(s.Center))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if b.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Background(p.MutedHover)
			}
			b.Children(label)
			b.OnClick(func() {
				edit()
			})
		}
		x := Tip(ui.ButtonBase().Label(locales.QueryRemoveLabel(text)), locales.QueryRemoveTip(text)).
			Size(HeightChip, HeightChip).Style(s.Radius(RadiusInner), s.Justify(s.Center), s.Align(s.Center), s.TextColor(s.Palette.TextMuted))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if x.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			x.Background(p.MutedHover)
		}
		x.Children(func() { ui.Icon(closeIcon).Size(IconInline, IconInline) })
		x.OnClick(func() {
			remove()
		})
	})
}

// MethodLabel is a method where it names the row's data: the URL bar, a tab
// or a table cell. It stays at the data size, so it reads as the row's own
// text.
func MethodLabel(method string) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .TextColor(MethodColor(method, c.Theme())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(method).Style(s.Font(FontMono), s.FontSize(Scaled(TextData)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(MethodColor(method, c.Theme())), s.SingleLine(true))
}

// MethodTagSize is a method tag's size in the collection tree: much smaller
// than the request's name, so the name is what the row reads as, as Postman's
// sidebar sets it.
const MethodTagSize = 10

// MethodTag is a method as the collection tree's short column names it:
// monospace at weight 600 in the method's colour. Use MethodLabel everywhere
// the method is the row's own data.
func MethodTag(method string) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .TextColor(MethodColor(method, c.Theme())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(method).Style(s.Font(FontMono), s.FontSize(Scaled(MethodTagSize)), s.FontWeight(600), s.TextColor(MethodColor(method, c.Theme())), s.SingleLine(true))
}
