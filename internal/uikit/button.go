package uikit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ToolbarButton keeps native keyboard, focus-ring and accessibility behavior.
// Its faces are style states, so a disabled button (or one inside a disabled
// element) shows none of them: MyGo dims it instead. active, a bool or a
// binding, keeps the ink and the accent wash while it holds. keys draws a
// shortcut as Kbd caps in its tip.
func ToolbarButton[A ui.BoolValue](label, tip string, active A, keys ...string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return TipKeys(ui.ButtonBase().Label(label), tip, keys...).Style(
		s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.Gap(t.Space(SpaceM)),
		s.Radius(RadiusControl), s.Align(s.Center), s.FontSize(Scaled(TextBody)),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)),
		// A state draws over a When, so a button that is on says its hover too:
		// it answers the pointer by going deeper, never fainter.
		s.When(Bool(active), s.TextColor(s.Palette.Text), s.Background(WashChosen), s.Hover(s.Background(P.MutedPressed))),
		// A disabled control keeps its own text color and no face: MyGo
		// already draws it at half opacity.
		s.Disabled(s.Background(s.Transparent)),
	)
}

// FooterButton is one action in the footer bar: 22 points high, at rest
// 12-point muted text with no face of its own. The pointer brings a face, and
// an item that is on keeps its ink so a toggle still reads as on without
// carrying a second background down the bar.
func FooterButton[O ui.BoolValue](label, tip string, on O) ui.Element {
	b := Tip(ui.ButtonBase().Label(label), tip).Style(
		s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusInner),
		s.Align(s.Center), s.FontSize(Scaled(TextSmall)), s.TextColor(s.Palette.TextMuted),
		s.When(Bool(on), s.TextColor(s.Palette.Text)),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)),
	)
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextSmall))) })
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
	return ToolbarButton(label, tip, false, keys...).
		Style(s.Width(size), s.Height(size), s.Padding(0), s.Justify(s.Center)).Children(func() {
		ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline))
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
	b := ui.PrimaryButton(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)),
		s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.Radius(RadiusControl))
	switch state {
	case ButtonHover:
		b.Style(s.Background(s.Palette.AccentHover))
	case ButtonPressed:
		b.Style(s.Background(s.Palette.AccentPressed))
	}
	return b
}

// PrimaryButtonBusy is PrimaryButton while work runs under it: the button is
// disabled and a spinner turns where its label is. The label keeps its space,
// so the button is the same width busy or idle.
func PrimaryButtonBusy[B ui.BoolValue](label string, busy B) ui.Element {
	return busyButton(PrimaryButton(label), label, busy, s.Palette.AccentText)
}

// SecondaryButtonBusy is SecondaryButton while work runs under it: the same
// disabled face and spinner as PrimaryButtonBusy, in the text color.
func SecondaryButtonBusy[B ui.BoolValue](label string, busy B) ui.Element {
	return busyButton(SecondaryButton(label), label, busy, s.Palette.Text)
}

// busyButton disables b and turns a spinner where its label is while busy
// holds. b's own label turns clear while busy, so the button holds its width.
func busyButton[B ui.BoolValue](b ui.Element, label string, busy B, ink s.Color) ui.Element {
	working := Bool(busy)
	b = b.Label(label).Disabled(working).Style(s.When(working, s.TextColor(s.Transparent)))
	b.Children(func() {
		ui.Show(working, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Spinner().Label(label).Style(s.TextColor(ink))
			})
		})
	})
	return b
}

// SecondaryButton is an outlined ghost: clear at rest with a hairline, the
// button wash under the pointer, and 8 points of side room. It is as tall and
// as round as PrimaryButton, so the two line up in one row. It reads the same on
// the window, a panel or a selected row.
func SecondaryButton(label string) ui.Element {
	return secondary(label, HeightControl, RadiusControl, TextSmall)
}

// secondary is the face behind SecondaryButton and CompactButton. The button
// stays clear until hovered, so neither the resting wash nor the pressed face
// replaces the hairline.
func secondary[V ui.StringValue](label V, height, radius, size float32) ui.Element {
	return ui.Button(label).Style(s.Height(height), s.Padding(0, Scaled(ControlPaddingXSmall)), s.FontSize(Scaled(size)),
		s.Radius(radius), s.BorderWidth(HairlineWidth), s.BorderColor(P.Border), s.TextColor(s.Palette.Text),
		s.Background(s.Transparent),
		s.Hover(s.Background(P.MutedHover)),
		s.Pressed(s.Background(P.MutedPressed)),
		s.Disabled(s.Background(s.Transparent)))
}

// ChipButton is a control with the neutral face and no text of its own: the
// caller builds what it shows, as an icon and a shortcut. It reads on every
// surface, as every control does.
func ChipButton(label, tip string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return faced(func() ui.Element { return Tip(ui.ButtonBase().Label(label), tip) }).
		Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Gap(t.Space(SpaceS)), s.Radius(RadiusControl), s.Align(s.Center))
}

// CompactButton is a secondary button for dense rows and bars: the same
// clear/hairline face at the smaller control height and meta type size.
func CompactButton[V ui.StringValue](label V) ui.Element {
	return secondary(label, HeightControlSmall, RadiusInner, TextMeta)
}

// LinkButton is an inline action, such as "Add property": text at the small
// control height with no face until the pointer arrives. An optional icon
// leads the label, so an add action uses the same plus as a table's add row.
func LinkButton(label string, icon ...*ui.SVG) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	b := Tip(ui.ButtonBase().Label(label), label).Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)),
		s.Gap(t.Space(SpaceXS)), s.Radius(RadiusInner), s.Align(s.Center), s.FontSize(Scaled(TextMeta)),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)),
		s.Disabled(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)))
	b.Children(func() {
		if len(icon) > 0 && icon[0] != nil {
			ui.Icon(icon[0]).Style(s.Width(IconInline), s.Height(IconInline))
		}
		ui.Text(label).Style(s.FontSize(Scaled(TextMeta)))
	})
	return b
}

// Kbd draws an inline shortcut keycap: transparent face, a 10% ring,
// shadow-sm, an 11-point label and ss06/ss07 symbol features. Menu and command
// rows use it; it also keeps a small gap and even width for the final key.
func Kbd(key string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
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
	e := ui.Row().Style(s.NoShrink(true), s.Gap(t.Space(SpaceHair)), s.Align(s.Center), s.Height(HeightInlineKbd), s.Padding(t.Space(SpaceXS)), s.Radius(RadiusInner), s.Margin(-t.Space(SpaceHair), 0), s.Justify(s.Center))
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
	return ui.PrimaryButton(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)),
		s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.Radius(RadiusControl),
		s.Background(P.Danger), s.TextColor(P.PrimaryForeground),
		s.Hover(s.Background(destructiveHover)), s.Pressed(s.Background(destructivePressed)))
}

// The destructive faces: Danger darkened toward the ink, on each theme.
var (
	destructiveHover   = s.LightDark(Light.Danger.Mix(Light.Foreground, 0.12), Dark.Danger.Mix(Dark.Foreground, 0.12))
	destructivePressed = s.LightDark(Light.Danger.Mix(Light.Foreground, 0.22), Dark.Danger.Mix(Dark.Foreground, 0.22))
)

// faced styles a MyGo control with the neutral face and no border: the
// muted wash at rest and the pressed wash under the pointer and the press,
// since the resting face is already what other buttons show on hover.
func faced(build func() ui.Element) ui.Element {
	return build().Style(s.Background(P.Muted), s.BorderWidth(0),
		s.Hover(s.Background(P.MutedPressed)), s.Pressed(s.Background(P.MutedPressed)))
}

// SwatchButton picks a color; the chosen one carries a check mark, and a hovered
// one an outline, so the color itself stays unaltered.
func SwatchButton[C ui.BoolValue](label string, color s.Color, chosen C) ui.Element {
	b := Tip(ui.ButtonBase().Label(label), label).Checked(chosen).
		Style(s.Width(HeightControl), s.Height(HeightControl), s.Radius(RadiusControl), s.Background(color),
			s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.BorderWidth(HairlineWidth), s.BorderColor(s.Palette.Text)))
	return b.Children(func() {
		ui.Show(chosen, func() {
			ui.Text("✓").Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(SwatchText))
		})
	})
}

// FilterChip is a small multi-select chip: a filled wash with ink text while
// on, a hairline with muted text while off, and the hover wash either way.
// The caller flips its own state in OnClick.
func FilterChip[O ui.BoolValue](label string, on O) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	b := ui.ButtonBase().Label(label).Style(s.Height(18), s.Padding(0, Scaled(SpaceS)+2), s.Radius(RadiusRound),
		s.Align(s.Center), s.Gap(t.Space(SpaceXS)),
		s.TextColor(s.Palette.TextMuted), s.Shadow(s.BoxShadow{Spread: HairlineWidth, Color: P.Border, Inset: true}),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)),
		s.When(Bool(on), s.Background(WashChosen), s.TextColor(s.Palette.Text), s.Shadow(s.BoxShadow{}), s.Hover(s.Background(P.MutedPressed))))
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta)).AccessHidden(true)
	})
	return b
}
