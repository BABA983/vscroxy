package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Checkbox and Radio are the kit's choice controls. Their boxes have a clear
// face with a Primary edge when off and a Primary fill with a PrimaryForeground
// mark when on. Hover and press leave the box alone; MyGo
// dims a disabled row. The label stays body text beside the box.

var checkIcon = lucide.Check()

// Checkbox toggles *checked with a label; a click on the box or the label
// checks it, as does Space while it has the focus.
func Checkbox(checked *bool, label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.CheckboxBase(checked).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		box := ui.Box().Size(IconLarge, IconLarge).Style(s.Radius(RadiusInner), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
		if *checked {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			box.Background(p.Primary)
		}
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		box.Border(HairlineWidth, p.Primary)
		box.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if *checked {
				// TODO(mygo 1.0): .TextColor(p.PrimaryForeground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(checkIcon).Size(IconInline, IconInline).Style(s.TextColor(p.PrimaryForeground))
			}
		})
		if label != "" {
			Body(label)
		}
	})
	return row
}

// OutlineCheckbox is the table's checkbox: a hairline box on the surface with
// an ink check when on, rather than the filled Primary box of a form choice.
// The label stays body text beside the box.
func OutlineCheckbox(checked *bool, label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.CheckboxBase(checked).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		// TODO(mygo 1.0): .Border(p.MutedForeground.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		box := ui.Box().Size(IconLarge, IconLarge).Style(s.Radius(RadiusInner), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(HairlineWidth), s.BorderColor(p.MutedForeground.Alpha(0.45)))
		if *checked {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			box.Background(p.Muted)
		}
		box.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if *checked {
				ui.Icon(checkIcon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.Text))
			}
		})
		if label != "" {
			Body(label)
		}
	})
	return row
}

// CompactRadio is Radio at the table's density: a 14-point mark and the small
// text role, for a row of choices that must fit beside other tools.
func CompactRadio[T comparable](selected *T, value T, label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	on := *selected == value
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.RadioBase(selected, value).Label(label).Style(s.Gap(t.Space(SpaceS)), s.Align(s.Center))
	row.Children(func() {
		dot := ui.Box().Size(IconInline, IconInline).Style(s.Radius(IconInline/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
		if on {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			dot.Background(p.Primary)
		}
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		dot.Border(HairlineWidth, p.Primary)
		dot.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if on {
				// TODO(mygo 1.0): .Background(p.PrimaryForeground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Size(DotSize, DotSize).Style(s.Radius(DotSize/2), s.Background(p.PrimaryForeground))
			}
		})
		if label != "" {
			Small(label)
		}
	})
	return row
}

// Radio selects value into *selected with a label; a click selects it, as
// does Space while it has the focus. Build the choices in a RadioGroup.
func Radio[T comparable](selected *T, value T, label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	on := *selected == value
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.RadioBase(selected, value).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		dot := ui.Box().Size(IconLarge, IconLarge).Style(s.Radius(IconLarge/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
		if on {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			dot.Background(p.Primary)
		}
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		dot.Border(HairlineWidth, p.Primary)
		dot.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if on {
				// TODO(mygo 1.0): .Background(p.PrimaryForeground) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Size(DotSize, DotSize).Style(s.Radius(DotSize/2), s.Background(p.PrimaryForeground))
			}
		})
		if label != "" {
			Body(label)
		}
	})
	return row
}

// RadioGroup holds radio buttons as one stop of Tab, laid out in a column with
// the kit's gap between them. Make it a row with Row for a short choice.
func RadioGroup(fn func()) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .Gap(c.Theme().Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.RadioGroup(fn).Style(s.Gap(c.Theme().Space(SpaceS)))
}
