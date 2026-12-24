package uikit

import "github.com/egoist/mygo/ui"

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
