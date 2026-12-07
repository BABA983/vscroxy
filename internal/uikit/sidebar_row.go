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
func SidebarHeading(title string, open *bool, trailing func(), compact ...bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	top := t.Space(SpaceM)
	if len(compact) > 0 && compact[0] {
		top = 0
	}
	// TODO(mygo 1.0): .Margin(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	head := ui.Row().Style(s.Height(HeightStatus), s.NoShrink(true), s.Margin(top, 0, 0, 0), s.Padding(0, t.Space(SpaceL)), s.Gap(t.Space(SpaceM)), s.Align(s.Center)).Label(title)
	if open != nil {
		head.OnClick(func() { *open = !*open })
	}
	head.Children(func() {
		Label(title).Style(s.Grow(1), s.SingleLine(true))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if open != nil {
			arrow := ui.Box().Size(IconInline, IconInline).Style(s.NoShrink(true))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if head.Hovered() || !*open {
				icon := disclosure
				if *open {
					icon = chevronIcon
				}
				arrow.Children(func() {
					ui.Icon(icon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
				})
			}
		}
		if trailing != nil {
			trailing()
		}
	})
	return head
}

// SidebarButton is a sidebar row that acts rather than chooses: it takes the
// rows' height, inset, slot and label, with no face until the pointer is on
// it. on marks the thing it stands for as on, in the accent. Add to it with
// Children for what follows the label, as a chevron or a close button.
func SidebarButton(label, tip string, icon *ui.SVG, on bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	ink := s.Palette.TextMuted
	if on {
		ink = s.Palette.Accent
	}
	// An acting row takes a choosing row's height, icon and gap: "New view"
	// and "Open session" sit in the same column as the rows around them.
	// TODO(mygo 1.0): .Margin(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ToolbarButton(label, tip, false).Style(s.TextColor(s.Palette.Text), s.Height(HeightRow), s.Margin(0, t.Space(SpaceS)), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceS))).Children(func() {
		ui.Icon(cmp.Or(icon, SidebarDot)).Size(IconLarge, IconLarge).Style(s.TextColor(ink))
		Body(label).Style(s.SingleLine(true), s.Grow(1))
	})
}
