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

// NextStepRow keeps the shortcut visible when the label has to shrink.
func NextStepRow(label string, icon *ui.SVG, key string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	b := ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.Height(HeightControl), s.NoShrink(true), s.Padding(0, t.Space(SpaceM)), s.Gap(t.Space(SpaceM)), s.Align(s.Center), s.Radius(RadiusControl), s.Hover(s.Background(P.Muted)), s.Pressed(s.Background(P.MutedPressed)))
	b.Group().Children(func() {
		ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
		Body(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.GroupHover(s.TextColor(s.Palette.Text)))
		if key != "" {
			Kbd(key)
		}
	})
	return b
}
