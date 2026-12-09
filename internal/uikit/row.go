package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RowButton is a full-width row in a list of things to pick: no face of its
// own until pressed, as rows in a macOS list do not light up under the
// pointer. Pair it with Selected for the picked row.
func RowButton(label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.MinHeight(HeightControl), s.Padding(t.Space(SpaceXS), Scaled(ControlPaddingXSmall)), s.Gap(t.Space(SpaceM)), s.Radius(RadiusControl), s.Align(s.Center), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text),
		s.Pressed(s.Background(P.MutedPressed)),
		// A disabled row keeps no face: MyGo already dims it.
		s.Disabled(s.Background(s.Transparent)))
}

// Read-only key/value rows preserve wrapping and existing value actions.
func KVRow(content func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Row().Style(s.Gap(t.Space(SpaceL)), s.Padding(t.Space(SpaceXS), t.Space(SpaceL)), s.MinHeight(HeightRow), s.Align(s.Start), s.Width(s.Fill)).Children(content)
}
