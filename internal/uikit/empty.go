package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func EmptyState(title, hint string, actions func()) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(t.Space(Space2XL)), s.Gap(t.Space(SpaceM))).Children(func() {
		// TODO(mygo 1.0): .Margin(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(emptyIcon).Size(IconLarge, IconLarge).Style(s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, t.Space(SpaceM), 0))
		Heading(title).Style(s.TextColor(s.Palette.Text))
		Hint(hint)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if actions != nil {
			// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center), s.Justify(s.Center)).Children(actions)
		}
	})
}

// NextStepRow is one action in an empty pane that lists what a person can do
// rather than explaining why the pane is empty, as Postman's response pane
// does: a 24-point row with an inline icon and body text. It has no face; the
// pointer brings the text to the primary ink and leaves the surface under it
// unchanged.
func NextStepRow(label string, icon *ui.SVG) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Label(label).Style(s.Height(HeightRow), s.NoShrink(true), s.Padding(0, t.Space(SpaceXS)), s.Gap(t.Space(SpaceS)), s.Align(s.Center))
	ink := s.Palette.TextMuted
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		ink = s.Palette.Text
	}
	b.Children(func() {
		ui.Icon(icon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
		Body(label).Style(s.TextColor(ink))
	})
	return b
}
