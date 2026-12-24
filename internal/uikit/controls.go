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

// Focus shows only in pixels the focused control owns. Whatever holds the
// control may clip it at its edge, so a line outside that edge survives only
// where every ancestor happens to leave room; one inside always shows whole,
// and no screen has to pad for it. Four forms follow from that:
//   - a control with an edge turns the edge Ring (fieldFace, TextArea,
//     CodeFrame, the outlined buttons);
//   - one without gets Ring on the outermost point of its box, which the
//     theme's own ring draws;
//   - one filled with ink, where Ring would not read, gets its label's color
//     one point in (filledRing, markRing, Switch);
//   - a row whose list holds the keyboard draws InnerRing itself.

// InnerRing is the theme's keyboard ring as a style, for a row that shows the
// focus of the list around it. As a shadow it takes no room, so the row's
// content stays where it is.
var InnerRing = s.Shadow(s.BoxShadow{Spread: HairlineWidth, Color: P.Ring, Inset: true})

// filledRing gives a control filled with ink its keyboard ring: the color of
// its label, one point inside the fill, since Ring is too close to a filled
// face to read on it.
func filledRing(e ui.Element) ui.Element {
	return e.FocusRingColor(P.PrimaryForeground).FocusRingOffset(-2 * HairlineWidth)
}

// markRing is the keyboard focus of a choice control, drawn in its mark
// alone: a ring in the row would be square and take in the label. It sits
// just inside the mark's edge, in the color of the check or dot while filled
// holds.
func markRing(row ui.Element, filled func() bool) s.Attr {
	row.FocusRing(false)
	ring := func(c s.Color) s.Attr {
		return s.Shadow(s.BoxShadow{Spread: HairlineWidth, Color: c, Inset: true})
	}
	return s.Of(
		s.When(row.FocusVisible, ring(P.Ring)),
		s.When(func() bool { return filled() && row.FocusVisible() }, ring(P.PrimaryForeground)),
	)
}

// Checkbox toggles checked with a label; a click on the box or the label
// checks it, as does Space while it has the focus.
func Checkbox(checked *ui.Signal[bool], label string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.CheckboxBase(checked).Label(label).Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center))
	row.Children(func() {
		box := ui.Box().Style(s.Width(IconLarge), s.Height(IconLarge), s.Radius(RadiusInner), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(HairlineWidth), s.BorderColor(P.Primary), s.When(checked.Get, s.Background(P.Primary)), markRing(row, checked.Get))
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
			s.BorderWidth(HairlineWidth), s.BorderColor(EdgeStatus(P.MutedForeground)), s.When(checked.Get, s.Background(P.Muted)), markRing(row, func() bool { return false }))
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
		s.BorderWidth(HairlineWidth), s.BorderColor(P.Primary), s.When(on, s.Background(P.Primary)), markRing(row, on))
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
