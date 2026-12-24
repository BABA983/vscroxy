package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FormRow is one field: its label, the control, an optional description and an
// optional error, which takes the description's place while there is one. It
// uses MyGo's Field, so the label names the control and what shows under it is
// read with it; the error also marks the control invalid. The description and error are strings, or functions, signals or
// memos of one; an empty one shows nothing. A text field should use
// InputState(value, invalid) for the visible danger edge, since the face is
// drawn by this kit rather than MyGo.
func FormRow[D, E ui.StringValue](label string, description D, errText E, control func()) ui.Element {
	desc, errs := String(description), String(errText)
	return ui.Field(label, control).Description(func() string {
		if errs() != "" {
			return ""
		}
		return desc()
	}).Error(errs).Element
}

// FormRowTip is FormRow with its explanation as a tip on the label rather
// than a line under the control: for a tall field whose description would
// otherwise sit below it, away from the name it explains. The label still
// names the control for assistive technology.
func FormRowTip(label, tip string, control func() ui.Element) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXS))).Children(func() {
		name := Tip(ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text)), tip)
		field := control()
		field.LabelledBy(name)
	})
}

// FormRowTall is FormRow for a control taller than one line, such as a code
// editor: its label sits on the control's top line instead of being centered
// on the whole box. It names the control, and binds the description and error
// directly, since MyGo's Field aligns a form row's first text line and a tall
// editor has none. Use it inside a ui.Form, beside FormRow fields. The
// description and error take what FormRow's do.
func FormRowTall[D, E ui.StringValue](label string, description D, errText E, control func() ui.Element) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	desc, errs := String(description), String(errText)
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceL)), s.Align(s.Start))
	row.Children(func() {
		lab := ui.Text(label).Style(s.Width(Scaled(formTallLabelWidth)), s.TextAlign(s.End), s.TextColor(s.Palette.Text))
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(SpaceXS)))
		col.Children(func() {
			ctrl := control()
			ctrl.LabelledBy(lab).Invalid(func() bool { return errs() != "" }).Description(desc)
			// The error is drawn once, and named as the control's error for
			// assistive technology; the description shows in its place while
			// there is none.
			msg := ui.Text(errs).Style(s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.Danger)).
				Hidden(func() bool { return errs() == "" })
			ctrl.ErrorMessage(msg)
			ui.DynamicOn(func() string {
				if errs() != "" {
					return ""
				}
				return desc()
			}, func(d string) {
				if d != "" {
					Meta(d)
				}
			})
		})
	})
	return row
}
