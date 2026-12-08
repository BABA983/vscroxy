package uikit

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SidebarDot is the icon slot's dot, for a sidebar row that names a host, an
// app or a thing without an icon of its own: the slot keeps its width, so the
// row's label starts on the line the rows with icons do.
var SidebarDot = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 14 14" width="14" height="14"><circle cx="7" cy="7" r="2.5"/></svg>`))

// SidebarHeading names a region of a sidebar's list: small, quiet and set off
// from the rows above it. With open the heading folds the rows under it away,
// as a source list's section does: a click on it toggles them, and the arrow
// that says which way is drawn under the pointer, or while the region is shut.
// trailing draws what the heading itself offers at the far end, as the switch
// between two lists of the same thing does.
func SidebarHeading(title string, open *ui.Signal[bool], trailing func(), compact ...bool) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	top := t.Space(SpaceM)
	if len(compact) > 0 && compact[0] {
		top = 0
	}
	head := ui.Row().Style(s.Height(HeightStatus), s.NoShrink(true), s.Margin(top, 0, 0, 0), s.Padding(0, t.Space(SpaceL)), s.Gap(t.Space(SpaceM)), s.Align(s.Center)).Label(title)
	hovered := ui.NewSignal(false)
	if open != nil {
		head.OnClick(func() { open.Set(!open.Peek()) })
		head.OnHover(hovered.Set)
	}
	head.Children(func() {
		Label(title).Style(s.Grow(1), s.SingleLine(true))
		if open != nil {
			arrow := ui.Box().Style(s.Width(IconInline), s.Height(IconInline), s.NoShrink(true))
			arrow.Children(func() {
				ui.Show(func() bool { return hovered.Get() || !open.Get() }, func() {
					ui.Icon(func() *ui.SVG {
						if open.Get() {
							return chevronIcon
						}
						return disclosure
					}).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
		if trailing != nil {
			trailing()
		}
	})
	return head
}

// SidebarButton is a sidebar row that acts rather than chooses: it takes the
// rows' height, inset, slot and label, with no face until the pointer is on
// it. on, a bool or a binding, marks the thing it stands for as on, in the
// accent. Add to it with Children for what follows the label, as a chevron or
// a close button.
func SidebarButton[O ui.BoolValue](label, tip string, icon *ui.SVG, on O) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// An acting row takes a choosing row's height, icon and gap: "New view"
	// and "Open session" sit in the same column as the rows around them.
	return ToolbarButton(label, tip, false).Style(s.TextColor(s.Palette.Text), s.Height(HeightRow), s.Margin(0, t.Space(SpaceS)), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceS))).Children(func() {
		ui.Icon(cmp.Or(icon, SidebarDot)).Style(s.Width(IconLarge), s.Height(IconLarge), s.TextColor(s.Palette.TextMuted), s.When(Bool(on), s.TextColor(s.Palette.Accent)))
		Body(label).Style(s.SingleLine(true), s.Grow(1))
	})
}
