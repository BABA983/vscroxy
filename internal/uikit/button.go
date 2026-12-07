package uikit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ButtonBase keeps native keyboard, focus-ring and accessibility behavior.
// The face is chosen as the button is built, so disable it through an
// ancestor (IsDisabled includes one); Disabled on the result comes too late
// to stop the hover face. keys draws a shortcut as Kbd caps in its tip.
func ToolbarButton(label, tip string, active bool, keys ...string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := TipKeys(ui.ButtonBase().Label(label), tip, keys...).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.Gap(t.Space(SpaceM)), s.Radius(RadiusControl), s.Align(s.Center), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.
		TextMuted))
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	if !b.IsDisabled() {
		if active {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			b.TextColor(s.Palette.Text)
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case b.Pressed():
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.MutedPressed)
		case b.Hovered():
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.MutedHover)
		case active:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.Accent)
		}
	}
	// A disabled control keeps its own text color: MyGo already draws disabled
	// elements at half opacity, and painting the faint color as well dimmed
	// them twice.
	return b
}

// FooterButton is one action in the footer bar: 22 points high, at rest
// 12-point muted text with no face of its own. The pointer brings a face, and
// an item that is on keeps its ink so a toggle still reads as on without
// carrying a second background down the bar.
func FooterButton(label, tip string, on bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	b := Tip(ui.ButtonBase().Label(label), tip).Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusInner), s.Align(s.Center), s.FontSize(Scaled(TextSmall)), s.TextColor(s.Palette.
		TextMuted))
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextSmall))) })
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case b.Pressed():
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedPressed).TextColor(s.Palette.Text)
	case b.Hovered():
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedHover).TextColor(s.Palette.Text)
	case on:
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		b.TextColor(s.Palette.Text)
	}
	return b
}

// IconButton is an icon-only action at control height: the title bar, a
// toolbar and the footer. Its tip is its only label, so it always has one.
func IconButton(label, tip string, icon *ui.SVG, keys ...string) ui.Element {
	return iconAction(label, tip, icon, HeightControl, keys...)
}

// RowIconButton is IconButton at the row-action size, for an action inside a
// row, a sidebar heading or a pane header: HeightRowAction square, a 14-point
// icon, and RadiusInner, the corner a row's own radius leaves at its inset.
func RowIconButton(label, tip string, icon *ui.SVG) ui.Element {
	return iconAction(label, tip, icon, HeightRowAction).Style(s.Radius(RadiusInner))
}

// iconAction is a ToolbarButton that is a square of size, with the icon as its
// only child.
func iconAction(label, tip string, icon *ui.SVG, size float32, keys ...string) ui.Element {
	return ToolbarButton(label, tip, false, keys...).Size(size, size).
		Style(s.Padding(0), s.Justify(s.Center)).Children(func() {
		ui.Icon(icon).Size(IconInline, IconInline)
	})
}

// ButtonState is one of the faces a button can wear. It lets a gallery or a
// documentation plate draw a face without moving the pointer or holding the
// button down.
type ButtonState int

const (
	ButtonRest ButtonState = iota
	ButtonHover
	ButtonPressed
)

// PrimaryButton is the one action a screen or dialog is for. Its face is ink,
// and green is left to Success so a primary action never signals a pass.
func PrimaryButton(label string) ui.Element {
	return PrimaryButtonState(label, ButtonRest)
}

// PrimaryButtonState draws the primary button with one of its faces. The
// constructor still owns the geometry and label; only the theme's accent
// colors change, so a plate shows exactly what the pointer would.
func PrimaryButtonState(label string, state ButtonState) ui.Element {
	c := ui.Current()
	t := c.Theme()
	face := *t
	switch state {
	case ButtonHover:
		face.Accent, face.AccentHover, face.AccentPressed = s.Palette.AccentHover, s.Palette.AccentHover, s.Palette.AccentHover
	case ButtonPressed:
		face.Accent, face.AccentHover, face.AccentPressed = s.Palette.AccentPressed, s.Palette.AccentPressed, s.Palette.AccentPressed
	}
	c.SetTheme(&face)
	b := ui.PrimaryButton(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(
		WeightMedium)), s.Radius(RadiusControl))
	c.SetTheme(t)
	return b
}

// PrimaryButtonBusy is PrimaryButton while work runs under it: the button is
// disabled and a spinner turns where its label is. The label keeps its space,
// so the button is the same width busy or idle.
func PrimaryButtonBusy(label string, busy bool) ui.Element {
	if !busy {
		return PrimaryButton(label)
	}
	return busyButton(PrimaryButton(""), label, 500, s.Palette.AccentText)
}

// SecondaryButtonBusy is SecondaryButton while work runs under it: the same
// disabled face and spinner as PrimaryButtonBusy, in the text color.
func SecondaryButtonBusy(label string, busy bool) ui.Element {
	if !busy {
		return SecondaryButton(label)
	}
	return busyButton(SecondaryButton(""), label, 400, s.Palette.Text)
}

// busyButton disables b and turns a spinner where its label is. b is named by
// label, and an invisible copy of the label holds the width it had.
func busyButton(b ui.Element, label string, weight int, ink s.Color) ui.Element {
	b = b.Label(label).Disabled(true)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(weight)), s.Opacity(0))
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Spinner().Label(label).Style(s.TextColor(ink))
		})
	})
	return b
}

// SecondaryButton is an outlined ghost: clear at rest with a hairline, a 5%
// ink wash under the pointer, and 8 points of side room. It reads the same on
// the window, a panel or a selected row.
func SecondaryButton(label string) ui.Element {
	return secondary(label, HeightSecondary, ControlPaddingXSmall, TextSmall)
}

// secondary is the face behind SecondaryButton and CompactButton. The button
// stays clear until hovered, so neither the resting wash nor the pressed face
// replaces the hairline.
func secondary(label string, height, inset, size float32) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.Button(label).Style(s.Height(height), s.Padding(0, Scaled(inset)), s.FontSize(Scaled(size)), s.Radius(RadiusInner), s.BorderWidth(HairlineWidth), s.BorderColor(p.Border), s.TextColor(s.Palette.
		Text))
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if !b.IsDisabled() && (b.Hovered() || b.Pressed()) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.Foreground.Alpha(0.05))
	}
	return b
}

// ChipButton is a control with the neutral face and no text of its own: the
// caller builds what it shows, as an icon and a shortcut. It reads on every
// surface, as every control does.
func ChipButton(label, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return faced(func() ui.Element { return Tip(ui.ButtonBase().Label(label), tip) }).
		Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Gap(t.Space(SpaceS)), s.Radius(RadiusControl), s.Align(s.Center))
}

// CompactButton is a secondary button for dense rows and bars: the same
// clear/hairline face at the smaller control height and meta type size.
func CompactButton(label string) ui.Element {
	return secondary(label, HeightControlSmall, ControlPaddingXSmall, TextMeta)
}

// LinkButton is an inline action, such as "Add property": text at the small
// control height with no face until the pointer arrives. An optional icon
// leads the label, so an add action uses the same plus as a table's add row.
func LinkButton(label string, icon ...*ui.SVG) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := Tip(ui.ButtonBase().Label(label), label).Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Gap(t.Space(SpaceXS)), s.Radius(RadiusInner), s.Align(s.Center), s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.
		TextMuted))
	b.Children(func() {
		if len(icon) > 0 && icon[0] != nil {
			ui.Icon(icon[0]).Size(IconInline, IconInline)
		}
		ui.Text(label).Style(s.FontSize(Scaled(TextMeta)))
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	if b.Hovered() && !b.IsDisabled() {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedHover).TextColor(s.Palette.Text)
	}
	return b
}

// Kbd draws an inline shortcut keycap: transparent face, a 10% ring,
// shadow-sm, an 11-point label and ss06/ss07 symbol features. Menu and command
// rows use it; it also keeps a small gap and even width for the final key.
func Kbd(key string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	prefixLen := 0
	for _, r := range key {
		if !strings.ContainsRune("⌘⇧⌥⌃", r) {
			break
		}
		prefixLen += len(string(r))
	}
	prefix, last := key[:prefixLen], key[prefixLen:]
	if last == "" {
		prefix, last = "", key
	}
	// TextAlign centers the glyph inside MinWidth; Center would align the
	// whole text element inside the keycap and leave the last key too far left.
	ink := func(text string, minWidth float32) ui.Element {
		return ui.Text(text).Style(s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted), s.FontFeatures("ss06,ss07"), s.SingleLine(true), s.MinWidth(minWidth), s.TextAlign(s.Center))
	}
	// TODO(mygo 1.0): .Gap(t.Space(SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(-t.Space(SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	e := ui.Row().Style(s.Gap(t.Space(SpaceHair)), s.Align(s.Center), s.Height(HeightInlineKbd), s.Padding(t.Space(SpaceXS)), s.Radius(RadiusInner), s.Margin(-t.Space(SpaceHair), 0), s.Justify(s.Center))
	e.Children(func() {
		if prefix != "" {
			ink(prefix, 0)
		}
		ink(last, Scaled(TextMeta)*0.75)
	})
	return ShadowKbd.Apply(e, t.Dark)
}

// DestructiveButton is the one action a destructive confirmation is for. It
// fills with Danger and prints in the palette's canvas text; it belongs in a
// dialog's footer, not in a row or a menu. A destructive action outside a
// dialog asks first, or is a menu item.
func DestructiveButton(label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	face := *t
	face.Accent, face.AccentText = p.Danger, p.PrimaryForeground
	face.AccentHover = p.Danger.Mix(p.Foreground, 0.12)
	face.AccentPressed = p.Danger.Mix(p.Foreground, 0.22)
	c.SetTheme(&face)
	b := ui.PrimaryButton(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(
		WeightMedium)), s.Radius(RadiusControl))
	c.SetTheme(t)
	return b
}

// faced builds a MyGo control with the neutral face and no border. MyGo
// picks a control's resting, hover and pressed colors from the theme as
// it is built, so the theme is swapped only around the constructor and
// disabled controls keep MyGo's own handling.
func faced(build func() ui.Element) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	face := *t
	face.Surface, face.SurfaceHover, face.SurfacePressed = p.Muted, p.MutedHover, p.MutedPressed
	face.Border = s.Color{}
	c.SetTheme(&face)
	e := build()
	c.SetTheme(t)
	return e
}

// SwatchButton picks a color; the chosen one carries a check mark, and a hovered
// one an outline, so the color itself stays unaltered.
func SwatchButton(label string, color s.Color, chosen bool) ui.Element {
	b := Tip(ui.ButtonBase().Label(label), label).Checked(chosen).Size(HeightControl, HeightControl).
		Style(s.Radius(RadiusControl), s.Background(color), s.Align(s.Center), s.Justify(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	if b.Hovered() && !b.IsDisabled() {
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		b.Border(HairlineWidth, s.Palette.Text)
	}
	return b.Children(func() {
		if chosen {
			ui.Text("✓").Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(SwatchText))
		}
	})
}

// FilterChip is a small multi-select chip: a filled wash with ink text while
// on, a hairline with muted text while off, and the hover wash either way.
// The caller reads Clicked and flips its own state.
func FilterChip(label string, on bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Label(label).Style(s.Height(18), s.Padding(0, Scaled(SpaceS)+2), s.Radius(9), s.Align(s.Center), s.Gap(t.Space(SpaceXS)))
	ink := s.Palette.TextMuted
	if on {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.Muted)
		ink = s.Palette.Text
	} else {
		// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.InsetShadow(…) in the element's Style, given a signal or a function of the state
		b.InsetShadow(0, 0, 0, HairlineWidth, p.Border)
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if b.Hovered() || b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedHover)
	}
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	b.TextColor(ink)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta)).AccessHidden(true)
	})
	return b
}
