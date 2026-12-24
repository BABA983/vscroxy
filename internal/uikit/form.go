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
// drawn by this kit rather than MyGo. Inside a ui.Form the label sits beside the
// control, right-aligned in one column as wide as the form's widest label, and
// level with the control's first line; what shows under the control starts at
// the control's edge.
func FormRow[D, E ui.StringValue](label string, description D, errText E, control func()) ui.Element {
	desc, errs := String(description), String(errText)
	return ui.Field(label, control).Description(func() string {
		if errs() != "" {
			return ""
		}
		return desc()
	}).Error(errs).Element
}

// FormGroup is a group of related FormRows under its legend: a heading and a
// rule, not a card, so the page reads as one canvas rather than a stack of
// boxes. The groups of a page belong in one ui.Form, so their labels share a
// column.
func FormGroup(legend string, rows func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Fieldset(legend, rows).Style(s.Margin(0), s.Padding(0, 0, t.Space(SpaceXL), 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
}
