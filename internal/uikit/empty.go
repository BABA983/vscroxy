package uikit

import (
	"github.com/egoist/mygo/ui"
)

func EmptyState(c *ui.Context, title, hint string, actions func()) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Padding(t.Space(Space2XL)).Gap(t.Space(SpaceM)).Children(func() {
		ui.Icon(c, emptyIcon).Size(IconLarge, IconLarge).TextColor(t.TextMuted).Margin(0, 0, t.Space(SpaceM), 0)
		Heading(c, title).TextColor(t.Text)
		Hint(c, hint)
		if actions != nil {
			ui.Row(c).Gap(t.Space(SpaceM)).AlignItems(ui.Center).Justify(ui.Center).Children(actions)
		}
	})
}

// NextStepRow is one action in an empty pane that lists what a person can do
// rather than explaining why the pane is empty, as Postman's response pane
// does: a 24-point row with an inline icon and body text. It has no face; the
// pointer brings the text to the primary ink and leaves the surface under it
// unchanged.
func NextStepRow(c *ui.Context, label string, icon *ui.SVG) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Height(HeightRow).Shrink(0).
		Padding(0, t.Space(SpaceXS)).Gap(t.Space(SpaceS)).AlignItems(ui.Center)
	ink := t.TextMuted
	if b.Hovered() {
		ink = t.Text
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(IconInline, IconInline).TextColor(t.TextMuted)
		Body(c, label).TextColor(ink)
	})
	return b
}
