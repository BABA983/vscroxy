package uikit

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// numberInvalid reports text that is not a number in range, so the field
// shows its invalid face while it is typed. A blank field is not invalid: it
// keeps the value it had.
func numberInvalid(text string, lo, hi float64) bool {
	s := strings.TrimSpace(text)
	if s == "" {
		return false
	}
	v, err := strconv.ParseFloat(s, 64)
	return err != nil || v < lo || v > hi
}

// numberTip says why an invalid number field is red: its allowed range, after
// any caller explanation. A valid field keeps the caller's tip alone.
func numberTip(tip string, invalid bool, lo, hi float64) string {
	if !invalid {
		return tip
	}
	allowed := strconv.FormatFloat(lo, 'f', -1, 64) + "–" + strconv.FormatFloat(hi, 'f', -1, 64)
	if tip == "" {
		return allowed
	}
	return tip + " · " + allowed
}

// NumberField edits a whole number with its unit beside it, as [60] s. The
// text holds the value across builds so a half-typed number is not replaced
// under the caret. Up and Down step it by step, clamped to lo and hi, as
// MyGo's number input does without its buttons. It is the protocol editors'
// number control.
func NumberField(text *string, value *float64, lo, hi, step float64, unit, label, tip string, changed func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	invalid := numberInvalid(*text, lo, hi)
	// The unit is the field's muted suffix, inside the same face: a settings
	// column then sizes the whole control, not the text box plus whatever
	// word follows it.
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Height(HeightControl), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, Scaled(ControlPaddingX)))
	var in ui.Element
	row.Children(func() {
		quiet := *t
		quiet.Accent, quiet.Border, quiet.Text, quiet.Danger = style.Color{}, style.Color{}, style.Color{}, style.Color{}
		c.SetTheme(&quiet)
		in = ui.TextInput(text).Style(style.Height(HeightControl), style.FontSize(Scaled(TextBody)), style.Radius(RadiusControl), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent), style.Padding(0), style.Grow(1), style.MinWidth(WidthNumber), style.Font(FontMono)).FocusRing(false).
			Label(label)
		c.SetTheme(t)
		in.Invalid(invalid)
		if tip := numberTip(tip, invalid, lo, hi); tip != "" {
			in = Tip(in, tip)
		}
		valid := !invalid
		if in.Changed() {
			v, err := strconv.ParseFloat(strings.TrimSpace(*text), 64)
			valid = err == nil && v >= lo && v <= hi
			if valid {
				*value = v
				if changed != nil {
					changed()
				}
			}
		}
		// Up and Down keep the keyboard in the field and step the value, as
		// the buttons an input may draw beside it would. A step from an
		// out-of-range draft replaces the draft with the stepped value.
		delta := float64(0)
		if step > 0 && in.Focused() {
			switch {
			case in.Shortcut(0, ui.KeyUp):
				delta = step
			case in.Shortcut(0, ui.KeyDown):
				delta = -step
			}
		}
		if delta != 0 {
			next := min(hi, max(lo, *value+delta))
			if next != *value {
				*value = next
				if changed != nil {
					changed()
				}
			}
			*text, valid = strconv.Itoa(int(next)), true
		}
		// A half-typed or out-of-range number stays as typed, so the person
		// can fix it; only a valid value is normalized back into the field.
		if !in.Focused() && valid {
			*text = strconv.Itoa(int(*value))
		}
		if unit != "" {
			Meta(unit).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		}
	})
	return fieldFace(Colors(t), row, in.Focused(), invalid)
}

// Committed reports that an always-visible name field should be written:
// Enter, or the focus leaving it, as Finder commits a renamed file. Callers
// check it where they build the field, beside Reverted.
func Committed(in ui.Element) bool { return in.Submitted() || in.FocusLeft() }

// Reverted restores saved when Escape is pressed in an always-visible name
// field, and reports it: the caller writes nothing then. It is Committed's
// other half, so Escape never reaches the commit.
func Reverted(in ui.Element, name *string, saved string) bool {
	c := ui.Current()
	if !in.Shortcut(0, ui.KeyEscape) {
		return false
	}
	if *name != saved {
		*name = saved
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return true
}

// Input is a single-line text field at control height: a near-white
// Background face with a 15% ink edge at rest and one Ring point outside it
// while focused.
func Input(value *string) ui.Element {
	return InputState(value, false)
}

// InputState is Input with an invalid face: a Danger edge, and one Danger
// point outside it while focused. FormRow sets the accessible error; this is
// the visual half, so a caller passes err != "" here.
func InputState(value *string, invalid bool) ui.Element {
	c := ui.Current()
	in := InputControl(value)
	if invalid {
		in.Invalid(true)
	}
	return fieldFace(Colors(c.Theme()), in, in.Focused(), invalid)
}

// InputControl is Input's text input without the field face, for a field that
// styles runs of its text before wrapping it with FieldFace. It keeps the
// control's height, padding and font, so the field looks like Input.
func InputControl(value *string) ui.Element {
	// MyGo paints a text field's border from the theme it was built with, in
	// Accent when focused, Border or Text when hovered, Danger when invalid.
	// The inset border below must stay clear in every state, so the field is
	// built with those colors clear, and the caller's theme comes back after.
	c := ui.Current()
	t := c.Theme()
	quiet := *t
	quiet.Accent, quiet.Border, quiet.Text, quiet.Danger = style.Color{}, style.Color{}, style.Color{}, style.Color{}
	c.SetTheme(&quiet)
	e := TextInset(ui.TextInput(value).Style(style.Height(HeightControl), style.FontSize(Scaled(TextBody)), style.Radius(RadiusControl)).FocusRing(false), Scaled(ControlPaddingX))
	c.SetTheme(t)
	return e
}

// GridInput is the text input of a dense key/value grid cell: no face, no
// radius, the grid's row height and the small type. Its own padding keeps the
// text clear of the cell's dividers, so the table can outline the whole cell
// on focus instead of drawing a box around the input.
func GridInput(value *string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	quiet := *t
	quiet.Accent, quiet.Border, quiet.Text, quiet.Danger = style.Color{}, style.Color{}, style.Color{}, style.Color{}
	c.SetTheme(&quiet)
	// TODO(mygo 1.0): .Padding(t.Space(GridCellPadding)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	e := ui.TextInputBase(value).Style(style.Height(HeightGridRow), style.FontSize(Scaled(TextSmall)), style.Padding(0, t.Space(GridCellPadding)), style.Overflow(style.Clip)).FocusRing(false)
	c.SetTheme(t)
	return e
}

// TextInset gives a single-line text field inset points at each side. The
// left one is padding. MyGo clips a field's text to its border box, not its
// padding, so the right one is a border: its width sets the room the text
// keeps, and it paints nothing because its color is clear. A field whose
// border MyGo restyles by state, as Input's, is built with clear colors too
// (see InputControl).
func TextInset(e ui.Element, inset float32) ui.Element {
	return e.Padding(0, 0, 0, inset).BorderWidth(0, inset, 0, 0).BorderColor(style.Color{})
}

// Combobox is MyGo's text field with a suggestion popup, in the select face:
// the panel color in an 8-point field, with the same 15% ink edge and
// one Ring point on focus. Its focus edge is Ring, and the one edge it draws
// is the face's, so callers add no face of their own. The popup's highlight is
// the menus' 7% wash with ink text, not the theme's solid Accent.
func Combobox(value *string, options []string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	face := *t
	face.Accent, face.AccentText = p.Accent, style.Palette.Text
	c.SetTheme(&face)
	// The field's gap sits between the text and the arrow, so a long value
	// stops ControlPaddingX short of the arrow, as an Input's stops at its inset.
	e := ui.Combobox(value, options).Style(style.BorderWidth(0), style.BorderColor(style.Transparent), style.Height(HeightControl), style.Padding(0, Scaled(ControlPaddingX)), style.Gap(Scaled(ControlPaddingX)), style.FontSize(Scaled(TextBody)))
	c.SetTheme(t)
	return fieldFaceRadius(p, e, e.Focused(), false, RadiusPanel)
}

// TextArea is MyGo's multiline text field with the kit's focus edge: its
// border takes Ring while it has the focus, not the ink accent a primary
// action uses. The rest of its face stays MyGo's.
func TextArea(value *string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	face := *t
	face.Accent = p.Ring
	c.SetTheme(&face)
	e := ui.TextArea(value).Style(style.Padding(Scaled(ControlPaddingXSmall), Scaled(ControlPaddingX)))
	c.SetTheme(t)
	return e
}

// FieldFace gives a text field, or a row holding one with its own controls
// (a search box, the URL bar), the face a field has on the canvas: a well,
// a 15% ink edge at rest and one Ring point outside it while focused. Hover
// leaves the face alone. The focus edge is a neutral rather than the ink
// accent: a field's focus is a place in a form, not the screen's one primary
// action, so it reads quieter than the button beside it while staying above
// 3:1 against both the field and the surface around it. A scroll container
// around a field leaves Space(1) at each side for that point.
func FieldFace(field ui.Element, focused bool) ui.Element {
	c := ui.Current()
	return fieldFace(Colors(c.Theme()), field, focused, false)
}

// ChromeFieldFace is FieldFace for a field on chrome: the canvas face with
// a hairline, so it stays lighter than the bar it sits in.
func ChromeFieldFace(field ui.Element, focused bool) ui.Element {
	c := ui.Current()
	return fieldFace(Colors(c.Theme()), field, focused, false)
}

// SearchField is a one-line field that finds something in a list, with the
// magnifier that says so. onChrome draws it as a field on chrome: the canvas
// with a hairline rather than the well it is on the canvas.
func SearchField(value *string, label, placeholder string, onChrome bool) ui.Element {
	field, _ := SearchFieldInput(value, label, placeholder, onChrome)
	return field
}

// SearchFieldInput is SearchField with its text input, for a field a screen
// focuses from elsewhere.
func SearchFieldInput(value *string, label, placeholder string, onChrome bool) (ui.Element, ui.Element) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	field := ui.Row().Style(style.Height(HeightSearchField), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, t.Space(SpaceM)))
	var in ui.Element
	field.Children(func() {
		ui.Icon(searchIcon).Size(IconInline, IconInline).Style(style.TextColor(style.Palette.TextMuted))
		// The face is the row's: the input inside carries no border or fill
		// of its own, so a hairline is drawn once.
		in = ui.TextInput(value).
			Placeholder(placeholder).Style(style.Height(HeightSearchField), style.Padding(0), style.FontSize(Scaled(TextSmall)), style.Grow(1), style.MinWidth(0), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).FocusRing(false).
			Label(label)
	})
	var radius float32 = RadiusPanel
	if onChrome {
		radius = RadiusControl
	}
	// Search is a near-white surface with a 15% edge, not the Input well used
	// by ordinary text fields, on either chrome or canvas.
	fieldFaceRadius(Colors(t), field, in.Focused(), false, radius)
	return field, in
}

// fieldFace draws a field's face inside its own edges, so its box stays the
// control height whether or not it has the focus. A faced field's Draw belongs
// to the kit: MyGo's Draw is a single slot, so the edge replaces any Draw a
// caller set, and a Draw set after it would drop the edge.
func fieldFace(p *Palette, field ui.Element, focused, invalid bool) ui.Element {
	return fieldFaceRadius(p, field, focused, invalid, RadiusControl)
}

// fieldFaceRadius is fieldFace at a caller's corner radius: a text input is a
// 6-point field, its selects and search fields are 8-point. Every face is the
// near-white background, with the 15% edge carrying the shape.
func fieldFaceRadius(p *Palette, field ui.Element, focused, invalid bool, radius float32) ui.Element {
	face := p.Background
	// The face's radius also clips what sits inside it: a method control's
	// hover or a chip's fill follows the field's corners instead of squaring
	// them off.
	field.Radius(radius).Background(face).Clip()
	// A 15% ink edge stays at rest; hover does not change it. Focus adds one
	// ring point outside that edge, without a halo.
	edge := p.Foreground.Alpha(0.15)
	ring := p.Ring
	if invalid {
		edge, ring = p.Danger, p.Danger
	}
	fieldEdge(field, edge, radius)
	if focused {
		field.Shadow(0, 0, 0, HairlineWidth, ring)
	}
	return field
}

// fieldEdge draws a field's edge round its whole box. An inset shadow stops
// at the padding edge, so a field whose text room is a transparent right
// border (TextInset) would leave that border's side bare; a stroke on the
// box does not.
func fieldEdge(field ui.Element, color style.Color, radius float32) {
	field.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Border(r, color, HairlineWidth, radius)
	})
}

// Select picks one of a few options at control height, with a button's face.
// It is SelectLabels with each option named as itself.
func Select(selected *string, options []string) ui.Element {
	return SelectLabels(selected, options, func(option string) string { return option })
}

// SelectLabels is Select for values a screen names in its own language: the
// stored value stays option, while the trigger and the popup show label of
// it. The app uses it where an option is an identifier it compares, such as
// "Raw" or "In", and the screen says "原始" or "入". Every select on a surface
// shares this trigger and popup, so they read alike.
func SelectLabels(selected *string, options []string, label func(string) string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	sel := ui.SelectBase(selected)
	trigger := selectTrigger(sel.Trigger, sel.Open()).Style(style.Justify(style.SpaceBetween), style.TextColor(style.Palette.Text))
	trigger.Children(func() {
		ui.Text(label(*selected)).Style(style.SingleLine(true))
		chevron()
	})
	sel.Popup(func(panel ui.Element) {
		menuTheme(func() {
			// MyGo's popover helper attaches a Select panel flush to its
			// trigger. Select and Menu poppers keep sideOffset 4.
			panel.Margin(t.Space(SpaceXS), 0, 0, 0)
			popoverFace(panel.Padding(t.Space(SpaceXS)).Gap(t.Space(SpaceHair)))
			for _, option := range options {
				// Menu item: one 7% wash while highlighted, the
				// chosen option marked with a check in the same ink.
				// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				item := sel.Item(option).Height(MenuRowHeight).Padding(0, t.Space(SpaceM)).
					Radius(RadiusInner).AlignItems(style.Center).Gap(t.Space(SpaceS))
				ink := style.Palette.Text
				if item.Highlighted() {
					item.Background(p.Accent).TextColor(style.Palette.Text)
				}
				item.Children(func() {
					ui.Text(label(option)).Style(style.FontSize(Scaled(TextSmall)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if option == *selected {
						ui.Icon(checkIcon).Size(IconInline, IconInline).Style(style.TextColor(ink), style.NoShrink(true))
					}
				})
			}
		})
	})
	return trigger
}

// selectTrigger gives a select's trigger the select face: the panel
// color in an 8-point field, with a 15% ink edge that does not react to the
// pointer and one Ring point outside it while focused. A select's trigger is
// a button with no look of its own, so the face is painted here.
func selectTrigger(b ui.Element, _ bool) ui.Element {
	c := ui.Current()
	p := Colors(c.Theme())
	b = fieldFaceRadius(p, b, b.Focused(), false, RadiusPanel)
	return b.Height(HeightControl).Padding(0, Scaled(ControlPaddingX)).FontSize(Scaled(TextBody)).
		AlignItems(style.Center).MinWidth(WidthPicker)
}

// chevron draws the arrow of a control that opens something below it.
func chevron() {
	c := ui.Current()
	t := c.Theme()
	ui.Box().Size(t.Space(SpaceCompact), t.Space(SpaceCompact)).Style(style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		var path ui.Path
		path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
		p.StrokePath(&path, 1.5, style.Palette.TextMuted)
	})
}
