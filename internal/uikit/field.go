package uikit

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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

// quietBorder keeps a text input's own border clear in every state. MyGo
// paints it in Border at rest, BorderStrong under the pointer, Accent with
// the focus and Danger while invalid; the kit's face draws the one edge a
// field has, and TextInset's border is only room for the text.
var quietBorder = style.Of(
	style.BorderColor(style.Transparent),
	style.Hover(style.BorderColor(style.Transparent)),
	style.Focused(style.BorderColor(style.Transparent)),
	style.Invalid(style.BorderColor(style.Transparent)),
)

// NumberField edits a whole number with its unit beside it, as [60] s. The
// text holds what is typed, so a half-typed number is not replaced under the
// caret: a valid number sets value as it is typed, and value comes back into
// the text while the field does not have the focus. Up and Down step it by
// step, clamped to lo and hi, as MyGo's number input does without its
// buttons. It is the protocol editors' number control.
func NumberField(text *ui.Signal[string], value *ui.Signal[float64], lo, hi, step float64, unit, label, tip string, changed func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	invalid := func() bool { return numberInvalid(text.Get(), lo, hi) }
	// The unit is the field's muted suffix, inside the same face: a settings
	// column then sizes the whole control, not the text box plus whatever
	// word follows it.
	row := ui.Row().Style(style.Height(HeightControl), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, Scaled(ControlPaddingX)))
	var in *ui.TextInputElement
	row.Children(func() {
		in = ui.TextInput(text)
		in.Label(label).FocusRing(false).Invalid(invalid).Style(style.Height(HeightControl), style.FontSize(Scaled(TextBody)), style.Radius(RadiusControl),
			style.Background(style.Transparent), style.BorderWidth(0), quietBorder, style.Padding(0), style.Grow(1), style.MinWidth(WidthNumber), style.Font(FontMono))
		Tip(in.Element, tip)
		// The range joins the description while the text is out of it.
		in.Description(func() string { return numberTip(tip, invalid(), lo, hi) })
		set := func(v float64) {
			if v == value.Peek() {
				return
			}
			value.Set(v)
			if changed != nil {
				changed()
			}
		}
		in.OnChange(func() {
			v, err := strconv.ParseFloat(strings.TrimSpace(text.Peek()), 64)
			if err == nil && v >= lo && v <= hi {
				set(v)
			}
		})
		// Up and Down keep the keyboard in the field and step the value, as
		// the buttons an input may draw beside it would. A step from an
		// out-of-range draft replaces the draft with the stepped value.
		if step > 0 {
			stepBy := func(delta float64) func() {
				return func() {
					next := min(hi, max(lo, value.Peek()+delta))
					set(next)
					text.Set(strconv.Itoa(int(next)))
				}
			}
			in.OnShortcut(0, ui.KeyUp, stepBy(step))
			in.OnShortcut(0, ui.KeyDown, stepBy(-step))
		}
		if unit != "" {
			Meta(unit).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		}
	})
	// A half-typed or out-of-range number stays as typed, so the person can
	// fix it; only a valid one is normalized back into the field, as the
	// field loses the focus or the value changes elsewhere.
	normalize := func() {
		if !in.Focused() && !numberInvalid(text.Peek(), lo, hi) {
			text.Set(strconv.Itoa(int(value.Peek())))
		}
	}
	ui.Watch(value.Get, func(float64, float64) { normalize() })
	in.OnFocus(func(on bool) {
		if !on {
			normalize()
		}
	})
	return fieldFace(row, invalid)
}

// Committed runs commit when an always-visible name field should be
// written: Enter, or the focus leaving it, as Finder commits a renamed file.
// Escape goes to Reverted first, which puts the saved name back, so a
// commit after it writes the name that was saved.
func Committed(in *ui.TextInputElement, commit func()) *ui.TextInputElement {
	in.OnSubmit(commit)
	in.OnFocusLeave(commit)
	return in
}

// Reverted restores saved into name when Escape is pressed in an
// always-visible name field. It is Committed's other half: a commit that
// follows finds the saved name, so the caller writes nothing new. saved is a
// string, or a function, signal or memo of one, read as Escape is pressed.
func Reverted[V ui.StringValue](in ui.Element, name *ui.Signal[string], saved V) ui.Element {
	was := String(saved)
	return in.OnShortcut(0, ui.KeyEscape, func() { name.Set(was()) })
}

// Input is a single-line text field at control height: a near-white
// Background face whose 15% ink edge turns Ring while focused.
func Input(value *ui.Signal[string]) *ui.TextInputElement {
	return InputState(value, false)
}

// InputState is Input with an invalid face while invalid holds: a Danger
// edge, twice as wide while focused. FormRow sets the
// accessible error; this is the visual half, so a caller passes err != ""
// here, as a bool or a function of the state.
func InputState[B ui.BoolValue](value *ui.Signal[string], invalid B) *ui.TextInputElement {
	in := InputControl(value)
	in.Invalid(Bool(invalid))
	fieldFace(in.Element, invalid)
	return in
}

// InputControl is Input's text input without the field face, for a field that
// styles runs of its text before wrapping it with FieldFace. It keeps the
// control's height, padding and font, so the field looks like Input.
func InputControl(value *ui.Signal[string]) *ui.TextInputElement {
	in := ui.TextInput(value)
	in.FocusRing(false).Style(style.Height(HeightControl), style.FontSize(Scaled(TextBody)), style.Radius(RadiusControl))
	TextInset(in.Element, Scaled(ControlPaddingX))
	return in
}

// GridInput is the text input of a dense key/value grid cell: no face, no
// radius, the grid's row height and the small type. Its own padding keeps the
// text clear of the cell's dividers, so the table can outline the whole cell
// on focus instead of drawing a box around the input.
func GridInput(value *ui.Signal[string]) *ui.TextInputElement {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	in := ui.TextInputBase(value)
	in.FocusRing(false).Style(style.Width(style.Fill), style.MinWidth(0), style.Height(HeightGridRow), style.FontSize(Scaled(TextSmall)), style.Padding(0, t.Space(GridCellPadding)), style.Overflow(style.Clip))
	return in
}

// TextInset gives a single-line text field inset points at each side. The
// left one is padding. The right one is a border, whose color stays clear in
// every state: its width sets the room the caret keeps. MyGo clips a field's
// text to its border box, not inside a border of one side, so a value longer
// than the field would still run on under that border: the field paints the
// band over it in the kit's field face (Background), and a face given to it
// later (FieldFace) keeps that band.
func TextInset(e ui.Element, inset float32) ui.Element {
	e.Style(style.Padding(0, 0, 0, inset), style.BorderWidth(0, inset, 0, 0), quietBorder)
	textBands[e.ID()] = inset
	ui.OnCleanup(func() { delete(textBands, e.ID()) })
	return e.DrawOver(func(p *ui.Painter, r ui.Rect) { coverBand(p, r, inset) })
}

// textBands holds the right inset TextInset gave each field still shown, by
// element ID, so the face drawn over it later covers the same band.
var textBands = map[uint64]float32{}

// coverBand paints the face over the last band points of r, inside its
// hairlines, hiding the text that runs on under a TextInset border.
func coverBand(p *ui.Painter, r ui.Rect, band float32) {
	if band <= 0 {
		return
	}
	p.Fill(ui.Rect{X: r.X + r.W - band, Y: r.Y + HairlineWidth, W: band - HairlineWidth, H: max(r.H-2*HairlineWidth, 0)}, P.Background, 0)
}

// Combobox is MyGo's text field with a suggestion popup, in the select face:
// the panel color in a 6-point field, with the same edge at rest and
// on focus, and the select's chevron at its end. The one edge it draws is the
// face's, so callers add no face of their own. options is a slice, or a function, signal or memo of
// one.
func Combobox[V ui.ListValue[string]](value *ui.Signal[string], options V) *ui.TextInputElement {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	e := ui.Combobox(value, options)
	// The arrow sits ControlPaddingX inside the end, and the text stops
	// ControlPaddingX short of it, as an Input's stops at its inset: the
	// border on that side is the room of both.
	pad, arrow := Scaled(ControlPaddingX), t.Space(SpaceCompact)
	e.Style(style.Height(HeightControl), style.FontSize(Scaled(TextBody)),
		style.Padding(0, 0, 0, pad), style.BorderWidth(0, pad+arrow+pad, 0, 0), quietBorder)
	fieldFace(e.Element, false, func(p *ui.Painter, r ui.Rect) {
		coverBand(p, r, pad+arrow+pad)
		drawChevron(p, ui.Rect{X: r.X + r.W - pad - arrow, Y: r.Y + (r.H-arrow)/2, W: arrow, H: arrow})
	})
	return e
}

// TextArea is MyGo's multiline text field with the kit's focus edge: its
// border turns Ring while it has the focus, as every field's does, not the ink
// accent a primary action uses. The rest of its face stays MyGo's.
func TextArea(value *ui.Signal[string], label string) *ui.TextAreaElement {
	e := ui.TextArea(value)
	e.Label(label)
	e.Style(style.Padding(Scaled(ControlPaddingXSmall), Scaled(ControlPaddingX)), style.Focused(style.BorderColor(P.Ring)))
	return e
}

// FieldFace gives a text field, or a row holding one with its own controls
// (a search box, the URL bar), the face a field has on the canvas: a well,
// a 15% ink edge at rest that turns Ring while the focus is in it. Hover leaves the face alone. The focus edge is a neutral rather than
// the ink accent: a field's focus is a place in a form, not the screen's one
// primary action, so it reads quieter than the button beside it while
// staying above 3:1 against both the field and the surface around it.
func FieldFace(field ui.Element) ui.Element {
	return fieldFace(field, false)
}

// SearchField is a one-line field that finds something in a list, with the
// magnifier that says so. It is the canvas with a 15% edge, on chrome and on
// the canvas alike.
func SearchField(value *ui.Signal[string], label, placeholder string) ui.Element {
	field, _ := SearchFieldInput(value, label, placeholder)
	return field
}

// SearchFieldInput is SearchField with its text input, for a field a screen
// focuses from elsewhere.
func SearchFieldInput(value *ui.Signal[string], label, placeholder string) (ui.Element, ui.Element) {
	return searchField(value, label, placeholder, HeightSearchField)
}

// PaneSearchField is SearchField at HeightPaneSearch, for a filter inside a
// pane or a sidebar: it lines up with the buttons in its row. A page's own
// search, as Settings has, keeps SearchField.
func PaneSearchField(value *ui.Signal[string], label, placeholder string) ui.Element {
	field, _ := PaneSearchFieldInput(value, label, placeholder)
	return field
}

// PaneSearchFieldInput is PaneSearchField with its text input.
func PaneSearchFieldInput(value *ui.Signal[string], label, placeholder string) (ui.Element, ui.Element) {
	return searchField(value, label, placeholder, HeightPaneSearch)
}

func searchField(value *ui.Signal[string], label, placeholder string, height float32) (ui.Element, ui.Element) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	field := ui.Row().Style(style.Height(height), style.Align(style.Center), style.Gap(t.Space(SpaceXS)), style.Padding(0, t.Space(SpaceM)))
	var in ui.Element
	field.Children(func() {
		ui.Icon(searchIcon).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.TextMuted))
		// The face is the row's: the input inside carries no border or fill
		// of its own, so a hairline is drawn once.
		in = ui.TextInput(value).Placeholder(placeholder).Label(label).FocusRing(false).
			Style(style.Height(height), style.Padding(0), style.FontSize(Scaled(TextSmall)), style.Grow(1), style.MinWidth(0),
				style.Background(style.Transparent), style.BorderWidth(0), quietBorder)
	})
	// Search is a near-white surface with a 15% edge, not the Input well used
	// by ordinary text fields, on either chrome or canvas.
	fieldFace(field, false)
	return field, in
}

// fieldFace draws a field's face inside its own edges, so its box stays the
// control height whether or not it has the focus, and nothing
// around it can cut the edge. invalid turns the edge Danger while it holds.
// over, when given, paints what the field shows above its text, under the
// edge. A faced field's DrawOver belongs to the kit: MyGo's DrawOver is a
// single slot, and a text input paints its text with Draw, so the edge goes
// over it; it replaces any DrawOver a caller set, and one set after it would
// drop the edge.
func fieldFace[B ui.BoolValue](field ui.Element, invalid B, over ...func(*ui.Painter, ui.Rect)) ui.Element {
	// The face's radius also clips what sits inside it: a method control's
	// hover or a chip's fill follows the field's corners instead of squaring
	// them off.
	field.Style(style.Radius(RadiusControl), style.Background(P.Background), style.Overflow(style.Clip))
	bad, focused := paintBool(field, invalid), paintBool(field, field.FocusWithin)
	band := textBands[field.ID()]
	// The edge is a stroke on the whole box, not an inset shadow: a shadow
	// stops inside the border, so a field whose text room is a transparent
	// right border (TextInset) would leave that border's side bare.
	field.DrawOver(func(p *ui.Painter, r ui.Rect) {
		coverBand(p, r, band)
		for _, paint := range over {
			paint(p, r)
		}
		color, width := EdgeField, float32(HairlineWidth)
		switch {
		case bad() && focused():
			// Danger already colors the edge at rest, so the focus widens it.
			color, width = P.Danger, 2*HairlineWidth
		case bad():
			color = P.Danger
		case focused():
			color = P.Ring
		}
		p.Border(r, color, width, RadiusControl)
	})
	return field
}

// CodeFrame is the bordered box a code editor sits in on a form. The editor is
// a field like any other, so the frame's edge turns Ring while the focus is in
// it; an editor draws no focus of its own.
func CodeFrame(fn func()) ui.Element {
	return ui.Box().Style(style.Width(style.Fill), style.BorderWidth(HairlineWidth), style.BorderColor(P.Border), style.Radius(RadiusControl), style.Overflow(style.Clip),
		style.FocusWithin(style.BorderColor(P.Ring))).Children(fn)
}

// CodeView is a code editor that fills a pane, with CodeScrollbar. An editor
// framed in a form (CodeFrame) is an editor.View, with the theme's thin bar.
func CodeView(st *editor.State) ui.Element {
	st.Scrollbar = editor.ScrollbarStyle(CodeScrollbar)
	return editor.View(st)
}

// DiffView is a comparison that fills a pane, with CodeScrollbar. MyGo's diff
// takes its bar from the theme alone, so it sits in a theme that names the
// wide one; what it returns is the diff itself.
func DiffView(st *editor.DiffState) ui.Element {
	c := ui.Current()
	var view ui.Element
	ui.Themed(func() *ui.Theme {
		code := *c.Theme()
		code.ScrollbarStyle.TrackWidth, code.ScrollbarStyle.ThumbWidth = CodeScrollbar.TrackWidth, CodeScrollbar.ThumbWidth
		code.ScrollbarStyle.Radius, code.ScrollbarStyle.Square, code.ScrollbarStyle.Flush = 0, true, true
		code.ScrollbarStyle.MinLength = CodeScrollbar.MinLength
		return &code
	}).Style(style.Background(style.Transparent), style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		view = editor.DiffView(st)
	})
	return view
}

// Select picks one of a few options at control height, with a button's face.
// It is SelectLabels with each option named as itself.
func Select[V ui.ListValue[string]](selected *ui.Signal[string], options V) ui.Element {
	return SelectLabels(selected, options, func(option string) string { return option })
}

// SelectLabels is Select for values a screen names in its own language: the
// stored value stays option, while the trigger and the popup show label of
// it. The app uses it where an option is an identifier it compares, such as
// "Raw" or "In", and the screen says "原始" or "入". Every select on a surface
// shares this trigger and popup, so they read alike. options is a slice, or a
// function, signal or memo of one.
func SelectLabels[V ui.ListValue[string]](selected *ui.Signal[string], options V, label func(string) string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	sel := ui.SelectBase(selected)
	trigger := selectTrigger(sel.Trigger, false).Style(style.Justify(style.SpaceBetween), style.TextColor(style.Palette.Text))
	trigger.Children(func() {
		ui.Text(func() string { return label(selected.Get()) }).Style(style.SingleLine(true))
		chevron()
	})
	sel.Popup(func(panel ui.Element) {
		// MyGo's popover helper attaches a Select panel flush to its
		// trigger. Select and Menu poppers keep sideOffset 4.
		panel.Style(style.Margin(t.Space(SpaceXS), 0, 0, 0), style.Padding(t.Space(SpaceXS)))
		popoverFace(panel)
		ui.For(options, func(option string) string { return option }, func(option string) {
			// Menu item: one 7% wash while highlighted, the chosen option
			// marked with a check in the same ink.
			name := label(option)
			item := sel.Item(option).Style(style.Direction(style.Horizontal), style.Height(MenuRowHeight), style.Padding(0, t.Space(SpaceM)),
				style.Radius(RadiusInner), style.Align(style.Center), style.Gap(t.Space(SpaceS)),
				style.Focused(style.Background(P.Accent), style.TextColor(style.Palette.Text)))
			item.Children(func() {
				ui.Text(name).Style(style.FontSize(Scaled(TextSmall)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Show(func() bool { return selected.Get() == option }, func() {
					ui.Icon(checkIcon).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.Text), style.NoShrink(true))
				})
			})
		})
	})
	return trigger
}

// SelectTyped is Select for options that carry a leading icon each, with
// an optional group header over the first option and a rule under it:
// the auth type picker's Inherited group. label names an option, icon
// draws its glyph (nil for none), and first is the grouped option's
// value. The trigger shows the chosen option's icon and label.
func SelectTyped[V ui.ListValue[string]](selected *ui.Signal[string], options V, header, first string, label func(string) string, icon func(string) *ui.SVG) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	sel := ui.SelectBase(selected)
	trigger := selectTrigger(sel.Trigger, false).Style(style.Justify(style.SpaceBetween), style.TextColor(style.Palette.Text))
	trigger.Children(func() {
		ui.Row().Style(style.Gap(t.Space(SpaceS)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			ui.DynamicOn(ui.NewMemo(func() string { return selected.Get() }).Get, func(value string) {
				if ic := icon(value); ic != nil {
					ui.Icon(ic).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				}
			})
			ui.Text(func() string { return label(selected.Get()) }).Style(style.SingleLine(true))
		})
		chevron()
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(style.Margin(t.Space(SpaceXS), 0, 0, 0), style.Padding(t.Space(SpaceXS)))
		popoverFace(panel)
		if header != "" {
			ui.Row().Style(style.Height(HeightRow), style.Padding(0, t.Space(SpaceM)), style.Align(style.Center)).Children(func() {
				ui.Text(header).Style(style.FontSize(Scaled(TextSmall)), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			})
		}
		ui.For(options, func(option string) string { return option }, func(option string) {
			name := label(option)
			item := sel.Item(option).Style(style.Direction(style.Horizontal), style.Height(MenuRowHeight), style.Padding(0, t.Space(SpaceM)),
				style.Radius(RadiusInner), style.Align(style.Center), style.Gap(t.Space(SpaceS)),
				style.Focused(style.Background(P.Accent), style.TextColor(style.Palette.Text)))
			item.Children(func() {
				if ic := icon(option); ic != nil {
					ui.Icon(ic).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				}
				ui.Text(name).Style(style.FontSize(Scaled(TextSmall)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Show(func() bool { return selected.Get() == option }, func() {
					ui.Icon(checkIcon).Style(style.Width(IconInline), style.Height(IconInline), style.TextColor(style.Palette.Text), style.NoShrink(true))
				})
			})
			if header != "" && option == first {
				ui.Box().Style(style.Width(style.Fill), style.Height(HairlineWidth),
					style.Margin(t.Space(SpaceXS), t.Space(SpaceS)), style.Background(style.Palette.Border))
			}
		})
	})
	return trigger
}

// selectTrigger gives a select's trigger the select face: the panel
// color in a 6-point field, with a 15% ink edge that does not react to the
// pointer and turns Ring while focused. A select's trigger is
// a button with no look of its own, so the face is painted here.
func selectTrigger(b ui.Element, _ bool) ui.Element {
	fieldFace(b, false)
	return b.Style(style.Height(HeightControl), style.Padding(0, Scaled(ControlPaddingX)), style.FontSize(Scaled(TextBody)),
		style.Align(style.Center), style.MinWidth(WidthPicker))
}

// chevron draws the arrow of a control that opens something below it.
func chevron() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Box().Style(style.Width(t.Space(SpaceCompact)), style.Height(t.Space(SpaceCompact)), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		drawChevron(p, r)
	})
}

// drawChevron strokes the arrow in r.
func drawChevron(p *ui.Painter, r ui.Rect) {
	var path ui.Path
	path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
	p.StrokePath(&path, 1.5, style.Palette.TextMuted)
}
