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

// InnerRing is the keyboard focus of a row that fills its list from edge to
// edge, where a ring outside it would be clipped. As a shadow it takes no
// room, so the row's content stays where it is.
var InnerRing = s.Shadow(s.BoxShadow{Spread: HairlineWidth, Color: P.Ring, Inset: true})

// markRing is the keyboard focus of a choice control, drawn round its mark
// alone: a ring round the row would be square and take in the label.
func markRing(row ui.Element) s.Attr {
	row.FocusRing(false)
	return s.When(row.FocusVisible, s.Shadow(s.BoxShadow{Spread: HairlineWidth, Color: P.Ring}))
}

// Checkbox toggles checked with a label; a click on the box or the label
// checks it, as does Space while it has the focus.
func Checkbox(checked *ui.Signal[bool], label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.CheckboxBase(checked).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		box := ui.Box().Style(s.Width(IconLarge), s.Height(IconLarge), s.Radius(RadiusInner), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(HairlineWidth), s.BorderColor(P.Primary), s.When(checked.Get, s.Background(P.Primary)), markRing(row))
		box.Children(func() {
			ui.Show(checked, func() {
				ui.Icon(checkIcon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(P.PrimaryForeground))
			})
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
func OutlineCheckbox(checked *ui.Signal[bool], label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.CheckboxBase(checked).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		box := ui.Box().Style(s.Width(IconLarge), s.Height(IconLarge), s.Radius(RadiusInner), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(HairlineWidth), s.BorderColor(P.MutedForeground.Alpha(0.45)), s.When(checked.Get, s.Background(P.Muted)), markRing(row))
		box.Children(func() {
			ui.Show(checked, func() {
				ui.Icon(checkIcon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.Text))
			})
		})
		if label != "" {
			Body(label)
		}
	})
	return row
}

// CompactRadio is Radio at the table's density: a 14-point mark and the small
// text role, for a row of choices that must fit beside other tools.
func CompactRadio[T comparable](selected *ui.Signal[T], value T, label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.RadioBase(selected, value).Label(label).Style(s.Gap(t.Space(SpaceS)), s.Align(s.Center))
	row.Children(func() {
		radioMark(row, selected, value, IconInline)
		if label != "" {
			Small(label)
		}
	})
	return row
}

// Radio selects value into selected with a label; a click selects it, as
// does Space while it has the focus. Build the choices in a RadioGroup.
func Radio[T comparable](selected *ui.Signal[T], value T, label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.RadioBase(selected, value).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		radioMark(row, selected, value, IconLarge)
		if label != "" {
			Body(label)
		}
	})
	return row
}

// radioMark is a radio button's round mark of size: a Primary ring, filled
// with a PrimaryForeground dot at its center while value is the one selected.
func radioMark[T comparable](row ui.Element, selected *ui.Signal[T], value T, size float32) {
	on := func() bool { return selected.Get() == value }
	dot := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(HairlineWidth), s.BorderColor(P.Primary), s.When(on, s.Background(P.Primary)), markRing(row))
	dot.Children(func() {
		ui.Show(on, func() {
			ui.Box().Style(s.Width(DotSize), s.Height(DotSize), s.Radius(DotSize/2), s.Background(P.PrimaryForeground))
		})
	})
}

// RadioGroup holds radio buttons as one stop of Tab, laid out in a column with
// the kit's gap between them. Make it a row with Row for a short choice.
func RadioGroup(fn func()) ui.Element {
	c := ui.Current()
	// The choices sit on one line, as they did before MyGo 1.0 made a
	// group's default direction vertical.
	return ui.RadioGroup(fn).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(ui.Untrack(c.Theme).Space(SpaceS)))
}
