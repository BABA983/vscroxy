package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// InputActionRow gives the field all the space left by the actions. Configure
// the input in place so it keeps its own label, focus and editing callbacks.
func InputActionRow(value *ui.Signal[string], configure func(*ui.TextInputElement), actions func()) ui.Element {
	return actionRow(SpaceM, func() ui.Element {
		in := Input(value)
		configure(in)
		return in.Element
	}, actions)
}

// TextActionRow truncates one text role before it takes room from the actions.
func TextActionRow(gap float32, text func() ui.Element, actions func()) ui.Element {
	return actionRow(gap, func() ui.Element {
		return text().Style(s.SingleLine(true))
	}, actions)
}

func actionRow(gap float32, lead func() ui.Element, actions func()) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	return ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(gap))).Children(func() {
		lead().Style(s.Grow(1), s.MinWidth(0))
		ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(gap))).Children(actions)
	})
}
