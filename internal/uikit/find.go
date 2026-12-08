package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FindToggle is one option of a find field. On is the option's state; Label
// and Tip name it for assistive technology and the pointer. Key is the letter
// the bar's Alt shortcut uses, and Shortcut names that letter in the tip.
type FindToggle struct {
	On       *ui.Signal[bool]
	Label    string
	Tip      string
	Icon     *ui.SVG
	Key      ui.Key
	Shortcut string
}

// FindToggles draws a find bar's options as compact icon toggles at the
// trailing edge of its field, as VS Code does. They keep the keyboard in the
// query, so typing continues after a click. An option that is on takes a
// faint accent wash and an accent edge; the icon alone marks its meaning.
func FindToggles(toggles ...FindToggle) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(SpaceHair)), s.Align(s.Center))
	row.Children(func() {
		for _, option := range toggles {
			if option.On == nil {
				continue
			}
			toggle := ui.ToggleBase(option.On).Label(option.Label).KeepFocus().KeyShortcuts(ui.Alt, option.Key).
				Style(s.Width(HeightControlSmall), s.Height(HeightControlSmall), s.Padding(0), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Radius(RadiusInner),
					s.When(option.On.Get, s.Background(P.Accent), s.BorderWidth(HairlineWidth), s.BorderColor(P.Foreground.Alpha(0.28))))
			toggle.Children(func() {
				ui.Icon(option.Icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted),
					s.When(option.On.Get, s.TextColor(s.Palette.Text)))
			})
			TipKeys(toggle, option.Tip, "Alt", option.Shortcut)
		}
	})
	return row
}

// FindField is a find bar's query field with its option toggles inside the
// field's trailing edge. The field carries the focus edge; the returned input
// is what the bar binds and focuses.
func FindField(value *ui.Signal[string], label, placeholder string, toggles ...FindToggle) (ui.Element, *ui.TextInputElement) {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(s.Height(HeightControl), s.Align(s.Center), s.Gap(t.Space(SpaceXS)), s.Padding(0, t.Space(SpaceXS)), s.Radius(RadiusControl))
	var input *ui.TextInputElement
	row.Children(func() {
		input = ui.TextInputBase(value).Placeholder(placeholder)
		input.FocusRing(false).Label(label).
			Style(s.Height(HeightControl), s.FontSize(Scaled(TextSmall)), s.Padding(0, t.Space(SpaceM)), s.Grow(1), s.MinWidth(0))
		if len(toggles) > 0 {
			FindToggles(toggles...)
		}
	})
	// The row's face follows the focus anywhere inside it, the toggles too.
	FieldFace(row)
	return row, input
}
