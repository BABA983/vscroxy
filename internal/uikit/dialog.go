package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Dialog content uses three width tiers inside Modal's shared padding.
// Callers choose the height; long content scrolls without moving the footer.
func DialogColumn(width float32) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	// The panel keeps 16 points at each edge, then its own 24-point inset.
	innerW := max(0, w-2*DialogPadding-2*WindowMargin)
	innerH := max(0, h-2*DialogPadding-2*WindowMargin)
	// TODO(mygo 1.0): .Width(min(width, innerW)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .MaxHeight(innerH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Width(min(width, innerW)), s.MaxHeight(innerH), s.MinHeight(0), s.Gap(DialogGap))
}

// DialogFooter holds a dialog's actions at its end. It has no rule above it:
// the dialog's own gap and the actions' inset carry the separation, as they do
// between every other pair of groups on the surface.
func DialogFooter() ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM)), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Padding(t.Space(SpaceL), 0, 0, 0))
}

// ModalFlush is a modal with no inset: its content owns the whole panel.
// It is for a command palette, whose input and rows run to the panel's edge;
// the panel hangs near the window's top as VS Code's quick open does, rather
// than sitting in the middle of the window. The title still names the dialog
// for assistive technology.
func ModalFlush(open *bool, title string, content func()) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	dialog := ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.Scrim)
		// The library centers a dialog's panel. A palette is a search that
		// opens where the eye starts reading, so its backdrop puts the panel
		// at the top edge with room to grow down.
		backdrop.Justify(s.Start).AlignItems(s.Center).Padding(max(WindowMargin*2, height*0.08), 0, 0, 0)
		// TODO(mygo 1.0): .Background(p.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .InsetShadow(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxWidth(max(0, width-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxHeight(max(0, height-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxHeight(max(0, height*0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		panel.Label(title).Style(s.Padding(0), s.Radius(RadiusCard), s.Background(p.Background), s.Overflow(s.Clip), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: HairlineWidth, Color: p.Border, Inset: true}), s.MaxWidth(max(0, width-2*WindowMargin)), s.MaxHeight(max(0, height*0.5)))
		ShadowPopover.Apply(panel, t.Dark)
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		seen := ui.Local(panel, "modal-in", func() bool { return false })
		if !*seen {
			panel.Jump("modal-in", 0)
			*seen = true
		}

		content()
	})
	if dialog.Dismissed() {
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return dialog
}

// DialogBase retains the library's modal focus and dismissal rules; only
// the shared desktop chrome is ours.
func Modal(open *bool, title string, content func()) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	dialog := ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.Scrim)
		// TODO(mygo 1.0): .Background(p.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .InsetShadow(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxWidth(max(0, width-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxHeight(max(0, height-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		panel.Label(title).Style(s.Padding(DialogPadding), s.Gap(DialogGap), s.Radius(RadiusDialog), s.Background(p.Background), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: HairlineWidth, Color: p.Border, Inset: true}), s.MaxWidth(max(0, width-2*WindowMargin)), s.MaxHeight(max(0, height-2*WindowMargin)))
		ShadowDialog.Apply(panel, t.Dark)
		content()
	})
	if dialog.Dismissed() {
		// MyGo v0.7.3 restores the opener after painting. Render its focus
		// ring even when no hover or animation would request another frame.
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return dialog
}

// DialogTitle names a dialog: the heading role in the body text color.
func DialogTitle(title string) ui.Element {
	return Heading(title).Style(s.TextColor(s.Palette.Text))
}

// ConfirmSeverity is what a confirmation's icon, if any, says about the
// question: nothing (Info), a choice that needs care (Warning), or one that
// destroys something (Danger).
type ConfirmSeverity int

const (
	SeverityInfo ConfirmSeverity = iota
	SeverityWarning
	SeverityDanger
)

// ConfirmResult is the button a confirmation chose. ConfirmNone is the
// frame the dialog is still open and nothing was chosen.
type ConfirmResult int

const (
	ConfirmNone ConfirmResult = iota
	ConfirmPrimary
	ConfirmSecondary
	ConfirmCancel
)

// ConfirmOptions is one question. Title is the question; Message explains it
// in body text and Detail adds a quiet line under that. Severity chooses the
// icon beside the title, and PrimaryDanger paints the primary action with the
// danger role. Primary is required; Secondary and Cancel are left out when
// empty. Cancel is also what Escape returns.
type ConfirmOptions struct {
	Title         string
	Message       string
	Detail        string
	Severity      ConfirmSeverity
	Primary       string
	Secondary     string
	Cancel        string
	PrimaryDanger bool
}

// ConfirmDialog asks the question in o over the window while *open is true,
// as macOS's and VS Code's message dialogs do. It is role alertdialog, named
// by the title and described by the message and detail, and its focus is
// trapped inside it. The buttons sit at its end in the order Secondary,
// Cancel, Primary: Primary is filled, Secondary outlined and Cancel a quiet
// text button. A destructive primary leaves the focus on Cancel, as macOS
// does, so Enter cancels; otherwise the focus starts on Primary and Enter
// chooses it. Escape cancels and a press outside does nothing. A choice is
// returned in the frame it is made; the caller closes the dialog by setting
// *open to false, so one whose action fails can leave the question up.
func ConfirmDialog(open *bool, o ConfirmOptions) ConfirmResult {
	c := ui.Current()
	if open == nil {
		return ConfirmNone
	}
	// The root ages this question's frames so the focus moves to its default
	// button as it opens, after MyGo's modal focus has settled too, and never
	// again while the reader Tabs or clicks elsewhere in it.
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	age := ui.Local(c.Root(), "confirm-age:"+o.Title+"\x00"+o.Primary+"\x00"+o.Secondary+"\x00"+o.Cancel, func() int { return 0 })
	if !*open {
		*age = 0
		return ConfirmNone
	}
	*age++
	focusDefault := *age <= 2
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	chosen := ConfirmNone
	var target ui.Element
	ui.Overlay(func() {
		// TODO(mygo 1.0): .Background(p.Scrim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		backdrop := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Scrim)).Modal()
		backdrop.Children(func() {
			// TODO(mygo 1.0): .Width(min(DialogConfirm, max(0, width-2*WindowMargin))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .MaxHeight(max(0, height-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(p.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .InsetShadow(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			panel := ui.Column().Role(ui.RoleAlertDialog).Label(o.Title).Description(confirmDescription(o)).
				Style(s.Width(min(DialogConfirm, max(0, width-2*WindowMargin))), s.MaxHeight(max(0, height-2*WindowMargin)), s.Overflow(s.Clip), s.Padding(t.Space(SpaceL), t.Space(SpaceXL)), s.Gap(t.Space(SpaceM)), s.Radius(RadiusCard), s.Background(p.Background), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: HairlineWidth, Color: p.Border, Inset: true}))
			ShadowDialog.Apply(panel, t.Dark)
			panel.Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				head := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM)), s.Align(s.Start))
				head.Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if icon, ink, ok := confirmIcon(o.Severity); ok {
						// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Margin(t.Space(SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(icon).Size(IconLarge, IconLarge).Style(s.NoShrink(true), s.TextColor(ink), s.Margin(t.Space(SpaceHair), 0, 0, 0))
					}
					BodyStrong(o.Title).Style(s.Grow(1), s.MinWidth(0))
				})
				if o.Message != "" {
					Body(o.Message).Style(s.TextColor(s.Palette.Text))
				}
				if o.Detail != "" {
					Hint(o.Detail)
				}
				// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				footer := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM)), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Padding(t.Space(SpaceS), 0, 0, 0))
				footer.Children(func() {
					// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
					if o.Secondary != "" && SecondaryButton(o.Secondary).Clicked() {
						chosen = ConfirmSecondary
					}
					if o.Cancel != "" {
						cancel := confirmCancelButton(o.Cancel)
						if o.PrimaryDanger {
							target = cancel
						}
						cancel.OnClick(func() {
							chosen = ConfirmCancel
						})
					}
					if o.Primary != "" {
						// Build one button: a MyGo constructor already adds the
						// element to the footer, so making a second to replace
						// it would leave both in the dialog.
						var primary ui.Element
						if o.PrimaryDanger {
							primary = DestructiveButton(o.Primary)
						} else {
							primary = PrimaryButton(o.Primary)
							target = primary
						}
						if primary.Clicked() {
							chosen = ConfirmPrimary
						}
					}
				})
			})
		})
		// TODO(mygo 1.0): this handler changes chosen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			chosen = ConfirmCancel
		})
	})
	if focusDefault && chosen == ConfirmNone {
		// Moving the focus after the overlay is built leaves MyGo's note of
		// the element that opened it intact; an AutoFocus inside would be
		// noted instead, and the opener would never get the focus back.
		target.Focus()
	}
	if chosen != ConfirmNone {
		// The next opening starts on its default button again.
		*age = 0
		// MyGo gives the opener its focus back after the painting that takes
		// this overlay away; ask for that frame so its ring is drawn then.
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return chosen
}

// confirmDescription is what assistive technology reads after the title.
func confirmDescription(o ConfirmOptions) string {
	switch {
	case o.Message != "" && o.Detail != "":
		return o.Message + " " + o.Detail
	case o.Message != "":
		return o.Message
	default:
		return o.Detail
	}
}

// confirmIcon is the signal an icon carries, if the severity has one: info is
// the dialog's own question and needs no mark.
func confirmIcon(severity ConfirmSeverity) (*ui.SVG, s.Color, bool) {
	switch severity {
	case SeverityWarning:
		return warningIcon, s.Palette.Warning, true
	case SeverityDanger:
		return errorIcon, s.Palette.Danger, true
	}
	return nil, s.Color{}, false
}

// confirmCancelButton is a confirmation's quiet third choice: ink text with a
// wash under the pointer, lighter than the outlined secondary action. It is
// how Cancel stays distinct from a secondary such as "Don't Save".
func confirmCancelButton(label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	b := ui.ButtonBase().Label(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.Radius(RadiusControl), s.Align(s.Center), s.TextColor(s.Palette.
		Text))
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium))) })
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case b.IsDisabled():
	case b.Pressed():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedPressed)
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.MutedHover)
	}
	return b
}
