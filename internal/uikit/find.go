package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FindToggle is one option of a find field. On is the option's state; Label
// and Tip name it for assistive technology and the pointer. Key is the letter
// the bar's Alt shortcut uses, and Shortcut names that letter in the tip.
type FindToggle struct {
	On       *bool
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
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(SpaceHair)), s.Align(s.Center))
	row.Children(func() {
		for _, option := range toggles {
			if option.On == nil {
				continue
			}
			toggle := ui.ToggleBase(option.On).Label(option.Label).KeepFocus().
				KeyShortcuts(ui.Alt, option.Key).Size(HeightControlSmall, HeightControlSmall).
				Style(s.Padding(0), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Radius(RadiusInner))
			if *option.On {
				// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				toggle.Background(p.Accent).Border(HairlineWidth, p.Foreground.Alpha(0.28))
			}
			ink := s.Palette.TextMuted
			if *option.On {
				ink = s.Palette.Text
			}
			toggle.Children(func() {
				ui.Icon(option.Icon).Size(IconInline, IconInline).Style(s.TextColor(ink))
			})
			TipKeys(toggle, option.Tip, "Alt", option.Shortcut)
		}
	})
	return row
}

// FindField is a find bar's query field with its option toggles inside the
// field's trailing edge. The field carries the focus edge; the returned input
// is what the bar binds and focuses.
func FindField(value *string, label, placeholder string, toggles ...FindToggle) (ui.Element, ui.Element) {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Height(HeightControl), s.Align(s.Center), s.Gap(t.Space(SpaceXS)), s.Padding(0, t.Space(SpaceXS)), s.Radius(RadiusControl))
	var input ui.Element
	row.Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input = ui.TextInputBase(value).
			Placeholder(placeholder).Style(s.Height(HeightControl), s.FontSize(Scaled(TextSmall)), s.Padding(0, t.Space(SpaceM)), s.Grow(1), s.MinWidth(0)).FocusRing(false).
			Label(label)
		if len(toggles) > 0 {
			FindToggles(toggles...)
		}
	})
	fieldFaceRadius(p, row, input.Focused(), false, RadiusControl)
	return row, input
}
