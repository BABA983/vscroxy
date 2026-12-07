package uikit

import (
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SettingsPage is one category of a settings window, as in macOS's System
// Settings: its title, a sentence on what it holds, and a form of
// SettingsGroups, whose labels line up across the page. It keeps a reading
// width however wide the window is.
func SettingsPage(title, about string, groups func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Gap(t.Space(SpaceXXL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Gap(t.Space(SpaceXS))).Children(func() {
			Heading(title)
			if about != "" {
				Hint(about)
			}
		})
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Form(groups).Style(s.Gap(t.Space(SpaceXL)))
	})
}

// SettingsCardPage is the looser Settings skeleton: a page 760 points wide
// and left-aligned, a title and one sentence, then groups of SettingsCards.
// It is for the settings, first-run and wizard surfaces; the workspace keeps
// its own density.
func SettingsCardPage(title, about string, groups func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(SettingsPageWidth), s.Gap(t.Space(SpaceXL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Gap(t.Space(SpaceXS))).Children(func() {
			Display(title)
			if about != "" {
				Hint(about)
			}
		})
		// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Form(groups).Style(s.Gap(t.Space(SpaceXL)))
	})
}

// settingsGroups and settingsWidths remember the current group and the widest
// label seen in it. The first frame uses the old 112-point column; measuring a
// wider label asks for one more frame, and the next frame uses the new width.
var settingsGroups sync.Map // *ui.Context -> string
var settingsWidths sync.Map // *ui.Context -> map[string]float32
func settingsGroupName() string {
	name, _ := settingsGroups.Load()
	group, _ := name.(string)
	return group
}
func settingsLabelWidth(label string) float32 {
	c := ui.Current()
	group := settingsGroupName()
	if group == "" {
		return Scaled(SettingsLabelWidth)
	}
	width := float32(0)
	if stored, ok := settingsWidths.Load(); ok {
		if widths, ok := stored.(map[string]float32); ok {
			width = widths[group]
		}
	}
	if width == 0 {
		width = Scaled(SettingsLabelWidth)
	}
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	measured, _ := c.MeasureText(0, ui.Span{Text: label, Style: s.FontSize(Scaled(TextBody))})
	want := min(max(measured+Scaled(settingsLabelSlack), Scaled(SettingsLabelWidth)), Scaled(SettingsLabelMax))
	if want > width {
		settingsWidths.Store(map[string]float32{group: want})
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return width
}

// SettingsGroup is a group of related fields under its legend: a heading and
// a rule, not a card, so the page reads as one canvas rather than a stack of
// boxes.
func SettingsGroup(legend string, fields func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	previous := settingsGroupName()
	settingsGroups.Store(legend)
	defer func() {
		if previous == "" {
			settingsGroups.Delete()
		} else {
			settingsGroups.Store(previous)
		}
	}()
	// TODO(mygo 1.0): .Padding(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Fieldset(legend, fields).Style(s.Margin(0), s.Padding(0, 0, t.Space(SpaceXL), 0), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
}

// first returns the first value, or fallback when there is none.
func first(values []string, fallback string) string {
	if len(values) > 0 && values[0] != "" {
		return values[0]
	}
	return fallback
}

// SettingsRow is one setting as a row: its label in a fixed left column, its
// control beside it, and a hint under the control when it needs one. The
// label column is Scaled so it follows the text size, the label is centered
// on a single-line control, and the hint stays a meta line within the
// control's width instead of running across the page.
func SettingsRow(label string, control func() ui.Element, hint string, tip ...string) ui.Element {
	return settingsRow(label, control, hint, first(tip, hint), false)
}

// SettingsRowMultiline is SettingsRow for a control taller than one line,
// such as a text area: the label lines up with the control's first line.
func SettingsRowMultiline(label string, control func() ui.Element, hint string) ui.Element {
	return settingsRow(label, control, hint, hint, true)
}
func settingsRow(label string, control func() ui.Element, hint, tip string, multiline bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	align := s.Center
	if multiline {
		align = s.Start
	}
	if hint == "" {
		return settingsRowBody(label, control, "", align)
	}
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXS))).Children(func() {
		settingsRowBody(label, control, hint, align)
		ui.Row().Children(func() {
			// TODO(mygo 1.0): .Width(Scaled(SettingsLabelWidth) + t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(Scaled(SettingsLabelWidth)+t.Space(SpaceXL)), s.NoShrink(true))
			Tip(ui.Text(hint).Style(s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted), s.MaxWidth(Scaled(SettingsHintWidth)), s.LineHeight(LineProse)), tip)
		})
	})
}

// settingsRowBody lines the label up with the control. The hint is the
// control's description for assistive technology; the hint line is drawn
// under the row by settingsRow. The label is not bound to the control with
// LabelledBy: that would replace the control's own name, which the settings
// screens rely on.
func settingsRowBody(label string, control func() ui.Element, hint string, align s.Alignment) ui.Element {
	c := ui.Current()
	t := c.Theme()
	labelWidth := settingsLabelWidth(label)
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXL)), s.Align(align))
	row.Children(func() {
		if label == "" {
			// TODO(mygo 1.0): .Width(labelWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(labelWidth), s.NoShrink(true))
		} else {
			// TODO(mygo 1.0): .Width(labelWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text), s.Width(labelWidth), s.NoShrink(true), s.MaxLines(2))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			control().Description(hint)
		})
	})
	return row
}
