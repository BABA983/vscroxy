package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FormRow is one field: its label, the control, an optional description and an
// optional error. It uses MyGo's Field, so the label names the control and the
// description and error are read with it; the error also marks the control
// invalid. A text field should use InputState(c, &value, err != "") for the
// visible danger edge, since the face is drawn by this kit rather than MyGo.
func FormRow(label, description, errText string, control func()) ui.Element {
	field := ui.Field(label, control)
	if description != "" {
		field.Description(description)
	}
	if errText != "" {
		field.Error(errText)
	}
	return field
}

// FormRowTip is FormRow with its explanation as a tip on the label rather
// than a line under the control: for a tall field whose description would
// otherwise sit below it, away from the name it explains. The label still
// names the control for assistive technology.
func FormRowTip(label, tip string, control func() ui.Element) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
// editor has none. Use it inside a ui.Form, beside FormRow fields.
func FormRowTall(label, description, errText string, control func() ui.Element) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceL)), s.Align(s.Start))
	row.Children(func() {
		lab := ui.Text(label).Style(s.Width(Scaled(formTallLabelWidth)), s.TextAlign(s.End), s.TextColor(s.Palette.Text))
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(SpaceXS)))
		col.Children(func() {
			ctrl := control()
			ctrl.LabelledBy(lab).Invalid(errText != "")
			if description != "" {
				ctrl.Description(description)
			}
			if errText != "" {
				// The error is drawn once, and named as the control's error for
				// assistive technology.
				ctrl.ErrorMessage(ui.Text(errText).Style(s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.Danger)))
			} else if description != "" {
				Meta(description)
			}
		})
	})
	return row
}
