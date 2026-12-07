package uikit

import (
	"cmp"

	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PropertyRow is a workspace setting: a bold title with one muted description
// under it on the left, and the control on the right. A footnote under the
// control, such as "Default: Collection", is muted and right-aligned. Rows are
// separated by their parent's gap rather than a rule.
func PropertyRow(title, description string, control func(), footnote ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXL)), s.Align(s.Start))
	row.Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		head := ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(t.Space(SpaceXS)))
		head.Children(func() {
			BodyStrong(title)
			if description != "" {
				Hint(description)
			}
		})
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(t.Space(SpaceXS))).Children(func() {
			control()
			if len(footnote) > 0 && footnote[0] != "" {
				Hint(footnote[0])
			}
		})
	})
	return row
}

// SettingRowOptions is one row of a compact settings list, as Postman's
// request settings are: a title and a description, the control in a fixed
// column at the right, and a Reset for a field that differs from the value it
// inherits.
type SettingRowOptions struct {
	Title, Description string
	Control            func()
	// Default names the scope the value inherits from, such as
	// "Default: Collection". It is the Reset's tooltip, never a line of its
	// own: a row at its default says nothing.
	Default string
	// Overridden offers Reset for this one field.
	Overridden bool
	OnReset    func()
}

// SettingRow draws one setting without a card or a rule. The control column
// keeps one width, and every control ends at its right edge, so switches,
// selects and fields line up down the list. Only a field that differs from the
// value it inherits offers Reset; the scope it inherits is the link's tip.
func SettingRow(o SettingRowOptions) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXL)), s.Align(s.Start))
	row.Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		head := ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(t.Space(SpaceXS)))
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
		// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		actions := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(SpaceM)))
		actions.Children(func() {
			if o.Overridden && o.OnReset != nil {
				reset := ui.ButtonBase().Label(locales.Reset()).Style(s.Height(line), s.Padding(0), s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta), s.TextColor(s.Palette.
					TextMuted))
				reset.Children(func() {
					ui.Text(locales.Reset()).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineMeta))
				})
				Tip(reset, cmp.Or(o.Default, locales.Reset()))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if reset.Hovered() {
					// TODO(mygo 1.0): .Underline is an attribute now: put s.Underline(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					reset.TextColor(s.Palette.Text).Underline()
				}
				reset.OnClick(func() {
					o.OnReset()
					// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
					c.Invalidate()
				})
			}
			control := ui.Column().Style(s.Width(WidthField), s.NoShrink(true), s.Align(s.End))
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
// A row is at least 44 points high, with its title and one line of
// description on the left and its control on the right.
func SettingsCard(legend string, rows func()) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM))).Children(func() {
		if legend != "" {
			Label(legend)
		}
		// TODO(mygo 1.0): .Background(p.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Radius(RadiusCard), s.Background(p.Background), s.BorderWidth(HairlineWidth), s.BorderColor(p.Border)).Children(rows)
	})
}

// SettingsCardRowWithReset is a SettingsCardRow that can show VS Code's
// modified marker and reset menu. Both slots keep their width whether the
// setting is modified or not, so toggling a control cannot move it under the
// pointer between a press and a release.
func SettingsCardRowWithReset(title, description string, modified bool, control func(), menu func(*ui.Menu), tip ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(SettingsRowHeight), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(t.Space(SpaceM)), s.Align(s.Center), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
	// The marker sits on the card's own edge, out of the row's layout: every
	// row keeps the same inset whether or not its setting is modified, so
	// titles in one card line up.
	if modified {
		// TODO(mygo 1.0): .Top(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Bottom(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Bottom(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(Colors(t).Info) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(t.Space(SpaceS)), s.Bottom(t.Space(SpaceS)), s.Width(3), s.Radius(2), s.Background(Colors(t).Info))
	}
	row.Children(func() {
		head := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0))
		head.Children(func() {
			Body(title)
			if description != "" {
				Small(description).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		if len(tip) > 0 && tip[0] != "" {
			Tip(head, tip[0])
		}
		if modified {
			// The reset menu sits before the control, so the control keeps the
			// card's inner edge whether or not the row is modified. An empty
			// slot after it left every other row short of that edge.
			MoreMenu(locales.SettingsSettingActions(title), menu)
		}
		if control != nil {
			control()
		}
	})
	return row
}

// SettingsCardBlockWithReset is SettingsCardRowWithReset for an editor that
// takes the card's full width; its marker and menu reserve their slots too.
func SettingsCardBlockWithReset(title, description string, modified bool, content func(), menu func(*ui.Menu), tip ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	block := ui.Column().Style(s.Width(s.Fill), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(t.Space(SpaceM)), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
	if modified {
		// TODO(mygo 1.0): .Top(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Bottom(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Bottom(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(Colors(t).Info) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(t.Space(SpaceS)), s.Bottom(t.Space(SpaceS)), s.Width(3), s.Radius(2), s.Background(Colors(t).Info))
	}
	block.Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM))).Children(func() {
			head := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0))
			head.Children(func() {
				if title != "" {
					Body(title)
				}
				if description != "" {
					Small(description).Style(s.TextColor(s.Palette.TextMuted))
				}
			})
			if len(tip) > 0 && tip[0] != "" {
				Tip(head, tip[0])
			}
			if modified {
				MoreMenu(locales.SettingsSettingActions(title), menu)
			} else {
				ui.Box().Size(HeightRowAction, HeightRowAction).Style(s.NoShrink(true))
			}
		})
		if content != nil {
			content()
		}
	})
	return block
}

// SettingsCardRow is one row of a SettingsCard. The title is body text, the
// description one small muted line, and the control stays at the trailing
// edge, vertically centered. A longer tip can explain the description.
func SettingsCardRow(title, description string, control func(), tip ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(SettingsRowHeight), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(t.Space(SpaceXL)), s.Align(s.Center), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
	row.Children(func() {
		head := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0))
		head.Children(func() {
			Body(title)
			if description != "" {
				Small(description).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		if len(tip) > 0 && tip[0] != "" {
			Tip(head, tip[0])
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
func SettingsCardBlock(title, description string, content func(), tip ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	block := ui.Column().Style(s.Width(s.Fill), s.Padding(CardRowPaddingY, CardPaddingX), s.Gap(t.Space(SpaceM)), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
	block.Children(func() {
		if title != "" || description != "" {
			head := ui.Column().Style(s.Gap(0))
			head.Children(func() {
				if title != "" {
					Body(title)
				}
				if description != "" {
					Small(description).Style(s.TextColor(s.Palette.TextMuted))
				}
			})
			if len(tip) > 0 && tip[0] != "" {
				Tip(head, tip[0])
			}
		}
		if content != nil {
			content()
		}
	})
	return block
}
