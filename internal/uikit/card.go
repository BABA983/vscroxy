package uikit

import (
	"cmp"

	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PropertyRowOptions is one property of the thing being edited, such as a
// request's timeout or a check's expected status: a title and a description,
// the control in a column at the right, and a Reset for a field that differs
// from the value it inherits.
type PropertyRowOptions struct {
	Title, Description string
	Control            func()
	// ControlWidth is the control column's width, WidthField when zero. The
	// control fills it, so it also fills the row once the row is stacked.
	ControlWidth float32
	// Default names the scope the value inherits from, such as
	// "Default: Collection". It is the Reset's tooltip, never a line of its
	// own: a row at its default says nothing.
	Default string
	// Overridden offers Reset for this one field while it reports true. The
	// row follows it, so a control in the row keeps its focus as the field
	// becomes overridden; nil never offers Reset.
	Overridden func() bool
	OnReset    func()
}

// PropertyRow draws one property without a card or a rule: rows are separated
// by their parent's gap. Every control ends at the row's right edge, so
// switches, selects and fields line up down the list. Only a field that
// differs from the value it inherits offers Reset; the scope it inherits is
// the link's tip. A row too narrow to leave its title WidthField beside the
// control puts the control under the title instead.
func PropertyRow(o PropertyRowOptions) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	width := cmp.Or(o.ControlWidth, WidthField)
	gap := t.Space(SpaceXL)
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Start))
	size := row.Size()
	// Only the styles follow the width, so a control keeps its focus and its
	// text while a pane is dragged past the point where the row stacks.
	stacked := func(attrs ...s.Attr) s.Attr {
		on := s.Of(attrs...)
		return s.Dynamic(func() s.Attr {
			if w := size.Get().Width; w > 0 && w < WidthField+gap+max(width, WidthField) {
				return on
			}
			return s.Attr{}
		})
	}
	row.Style(stacked(s.Direction(s.Vertical), s.Gap(t.Space(SpaceS))))
	row.Children(func() {
		head := ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(t.Space(SpaceXS)), stacked(s.Basis(s.Auto), s.Grow(0), s.Width(s.Fill)))
		head.Children(func() {
			Small(o.Title).Style(s.FontWeight(s.Weight(WeightMedium)))
			if o.Description != "" {
				Small(o.Description).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		// Reset sits on the control's line, to its left, so an overridden
		// field is no taller than the others. Its tip names the scope the
		// value returns to.
		line := Scaled(TextMeta) * LineMeta
		actions := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(SpaceM)), stacked(s.Width(s.Fill), s.Reverse(true)))
		actions.Children(func() {
			if o.Overridden != nil && o.OnReset != nil {
				ui.Show(o.Overridden, func() {
					reset := ui.ButtonBase().Label(locales.Reset()).Style(s.Height(line), s.Padding(0), s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta),
						s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text), s.Underline(true)))
					reset.Children(func() {
						ui.Text(locales.Reset()).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta))
					})
					Tip(reset, cmp.Or(o.Default, locales.Reset()))
					reset.OnClick(o.OnReset)
				})
			}
			control := ui.Column().Style(s.Width(width), s.NoShrink(true), s.Align(s.End), stacked(s.Width(s.Auto), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Start)))
			control.Children(func() {
				if o.Control != nil {
					o.Control()
				}
			})
		})
	})
	return row
}

// SettingsCard groups related rows in one canvas card, its legend above it.
// A row is at least SettingsRowHeight high, with its title and one line of
// description on the left and its control on the right. The card draws the
// line between two rows; a row draws none of its own.
func SettingsCard(legend string, rows func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM))).Children(func() {
		if legend != "" {
			Label(legend)
		}
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Radius(RadiusCard), s.Background(P.Background), s.BorderWidth(HairlineWidth), s.BorderColor(P.Border)).
			Dividers(s.Rule{Width: HairlineWidth, Color: P.Border}).Children(rows)
	})
}

// SettingsCardRowOptions is what a SettingsCardRow or a SettingsCardBlock may
// carry beyond its title, description and control.
type SettingsCardRowOptions struct {
	// Tip explains the description at more length.
	Tip string
	// ResetMenu gives the row VS Code's modified marker and a menu that
	// resets it, both shown while Modified reports true. The row stays as
	// they come and go, and so does the focus of its control.
	Modified  func() bool
	ResetMenu func(*ui.Menu)
}

// marker shows on the card's own edge, out of the row's layout: every row
// keeps the same inset whether or not its setting is modified, so titles in
// one card line up.
func (o SettingsCardRowOptions) marker(t *ui.Theme) {
	ui.Show(o.Modified, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(t.Space(SpaceS)), s.Bottom(t.Space(SpaceS)), s.Width(3), s.Radius(RadiusRound), s.Background(P.Info))
	})
}

// head is the title and its one muted line.
func (o SettingsCardRowOptions) head(title, description string) ui.Element {
	head := ui.Column().Style(s.Gap(0)).Children(func() {
		if title != "" {
			Body(title)
		}
		if description != "" {
			Small(description).Style(s.TextColor(s.Palette.TextMuted))
		}
	})
	if o.Tip != "" {
		Tip(head, o.Tip)
	}
	return head
}

// SettingsCardRow is one row of a SettingsCard. The title is body text, the
// description one small muted line, and the control stays at the trailing
// edge, vertically centered.
func SettingsCardRow(title, description string, control func(), options ...SettingsCardRowOptions) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	o := cardRowOptions(options)
	// The reset menu belongs to its control, so the two sit closer than a
	// control does to its title.
	gap := t.Space(SpaceXL)
	if o.ResetMenu != nil {
		gap = t.Space(SpaceM)
	}
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(SettingsRowHeight), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(gap), s.Align(s.Center))
	row.Children(func() {
		if o.ResetMenu != nil {
			o.marker(t)
		}
		o.head(title, description).Style(s.Grow(1), s.MinWidth(0))
		if o.ResetMenu != nil {
			// The reset menu sits before the control, so the control keeps
			// the card's inner edge whether or not the row is modified.
			ui.Show(o.Modified, func() {
				MoreMenu(locales.SettingsSettingActions(title), o.ResetMenu)
			})
		}
		if control != nil {
			control()
		}
	})
	return row
}

// SettingsCardBlock is a row of a SettingsCard for content that does not fit
// beside its title: a multiline field, a list of editors or certificate
// details. The title and one description line sit above the content, and the
// block keeps the card's full width.
func SettingsCardBlock(title, description string, content func(), options ...SettingsCardRowOptions) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	o := cardRowOptions(options)
	block := ui.Column().Style(s.Width(s.Fill), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(t.Space(SpaceM)))
	block.Children(func() {
		switch {
		case o.ResetMenu != nil:
			o.marker(t)
			ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM))).Children(func() {
				o.head(title, description).Style(s.Grow(1), s.MinWidth(0))
				// The menu's slot keeps its room, so the content under it
				// does not move as the setting is changed or reset.
				ui.Show(o.Modified, func() {
					MoreMenu(locales.SettingsSettingActions(title), o.ResetMenu)
				}, func() {
					ui.Box().Style(s.Width(HeightRowAction), s.Height(HeightRowAction), s.NoShrink(true))
				})
			})
		case title != "" || description != "":
			o.head(title, description)
		}
		if content != nil {
			content()
		}
	})
	return block
}

// cardRowOptions returns the options a caller passed, or none.
func cardRowOptions(options []SettingsCardRowOptions) (o SettingsCardRowOptions) {
	if len(options) > 0 {
		o = options[0]
	}
	return o
}
