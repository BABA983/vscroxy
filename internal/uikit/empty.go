package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func EmptyState(title, hint string, actions func()) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(t.Space(Space2XL)), s.Gap(t.Space(SpaceM))).Children(func() {
		ui.Icon(emptyIcon).Style(s.Width(IconLarge), s.Height(IconLarge), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, t.Space(SpaceM), 0))
		Heading(title).Style(s.TextColor(s.Palette.Text))
		Hint(hint)
		if actions != nil {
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
	t := ui.Untrack(c.Theme)
	b := ui.ButtonBase().Label(label).Style(s.Height(HeightRow), s.NoShrink(true), s.Padding(0, t.Space(SpaceXS)), s.Gap(t.Space(SpaceS)), s.Align(s.Center))
	b.Group().Children(func() {
		ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
		Body(label).Style(s.TextColor(s.Palette.TextMuted), s.GroupHover(s.TextColor(s.Palette.Text)))
	})
	return b
}
