package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SettingsPage is one category of a settings window, as in macOS's System
// Settings: its title, a sentence on what it holds, and a form of
// SettingsGroups, whose labels line up across the page. It keeps a reading
// width however wide the window is.
func SettingsPage(title, about string, groups func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Gap(t.Space(SpaceXXL))).Children(func() {
		ui.Column().Style(s.Gap(t.Space(SpaceXS))).Children(func() {
			Heading(title)
			if about != "" {
				Hint(about)
			}
		})
		ui.Form(groups).Style(s.Gap(t.Space(SpaceXL)))
	})
}

// SettingsCardPage is the looser Settings skeleton: a page 760 points wide
// and left-aligned, a title and one sentence, then groups of SettingsCards.
// It is for the settings, first-run and wizard surfaces; the workspace keeps
// its own density.
func SettingsCardPage(title, about string, groups func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(SettingsPageWidth), s.Gap(t.Space(SpaceXL))).Children(func() {
		ui.Column().Style(s.Gap(t.Space(SpaceXS))).Children(func() {
			Display(title)
			if about != "" {
				Hint(about)
			}
		})
		ui.Form(groups).Style(s.Gap(t.Space(SpaceXL)))
	})
}

// settingsGroup is the label column of the SettingsGroup whose fields are
// being made, nil outside one. Every row of the group reads its width, and
// each raises it to fit its own label, so the labels line up in one column
// as wide as the widest of them.
var settingsGroup *ui.Signal[float32]

// settingsLabelWidth is the width of a row's label column: the group's,
// which the label widens to fit up to SettingsLabelMax, or the fixed column
// outside a group.
func settingsLabelWidth(label string) func() float32 {
	group := settingsGroup
	if group == nil {
		w := Scaled(SettingsLabelWidth)
		return func() float32 { return w }
	}
	measured := ui.ShapeText(label, s.FontSize(Scaled(TextBody)), 0).Width
	want := min(max(measured+Scaled(settingsLabelSlack), Scaled(SettingsLabelWidth)), Scaled(SettingsLabelMax))
	ui.Watch(group.Get, func(width, _ float32) {
		if want > width {
			group.Set(want)
		}
	})
	return group.Get
}

// SettingsGroup is a group of related fields under its legend: a heading and
// a rule, not a card, so the page reads as one canvas rather than a stack of
// boxes.
func SettingsGroup(legend string, fields func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	column := ui.NewSignal(Scaled(SettingsLabelWidth))
	return ui.Fieldset(legend, func() {
		previous := settingsGroup
		settingsGroup = column
		defer func() { settingsGroup = previous }()
		fields()
	}).Style(s.Margin(0), s.Padding(0, 0, t.Space(SpaceXL), 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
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
	t := ui.Untrack(c.Theme)
	align := s.Center
	if multiline {
		align = s.Start
	}
	if hint == "" {
		return settingsRowBody(label, control, "", align)
	}
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXS))).Children(func() {
		settingsRowBody(label, control, hint, align)
		ui.Row().Children(func() {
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
	t := ui.Untrack(c.Theme)
	labelWidth := settingsLabelWidth(label)
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceXL)), s.Align(align))
	row.Children(func() {
		if label == "" {
			ui.Box().Style(s.Width(labelWidth), s.NoShrink(true))
		} else {
			ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text), s.Width(labelWidth), s.NoShrink(true), s.MaxLines(2))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			control().Description(hint)
		})
	})
	return row
}
