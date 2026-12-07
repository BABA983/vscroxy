package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Panel frames one data area on the canvas: the surface behind it, a
// hairline and RadiusPanel. Use it for a preview, a catalog or a reader that
// would otherwise float on the dialog's canvas, not for every group.
func Panel() ui.Element {
	c := ui.Current()
	p := Colors(c.Theme())
	// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(s.Background(p.Window), s.BorderWidth(HairlineWidth), s.BorderColor(p.Border), s.Radius(RadiusPanel))
}

// PopoverPanel is the chrome of anything floating above the window short of
// a menu or a dialog: popovers and timing cards. It is a 12-point canvas
// panel on the popover shadow. A menu takes MenuPanel; a dialog Modal's own.
func PopoverPanel(panel ui.Element) ui.Element {
	c := ui.Current()
	p := Colors(c.Theme())
	overlayShown()
	return ShadowPopover.Apply(panel.Radius(RadiusCard).Background(p.Background).InsetShadow(0, 0, 0, HairlineWidth, p.Border), c.Theme().Dark)
}

// ToastPanel is the chrome of a toast: the dialog's 16-point corner and the
// popover's shadow, so a toast reads as a lighter, temporary dialog rather
// than a second dialog.
func ToastPanel(panel ui.Element) ui.Element {
	c := ui.Current()
	p := Colors(c.Theme())
	return ShadowPopover.Apply(panel.Radius(RadiusDialog).Background(p.Background).InsetShadow(0, 0, 0, HairlineWidth, p.Border), c.Theme().Dark)
}

// EdgeFade fades a row clipped by a scroll into the surface behind it: from
// fades its leading edge, otherwise its trailing one. It only paints, so what
// is half under it still takes its click.
func EdgeFade(from bool, fill s.Color) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .Width(c.Theme().Space(Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	edge := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(c.Theme().Space(Space2XL))).PassThrough(true)
	if from {
		// TODO(mygo 1.0): .Gradient is an attribute now: put s.Gradient(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		return edge.Left(0).Gradient(fill, fill.Alpha(0), 90)
	}
	// TODO(mygo 1.0): .Gradient is an attribute now: put s.Gradient(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
	return edge.Right(0).Gradient(fill.Alpha(0), fill, 90)
}

// PaneHeader is the one row above a pane: what it shows, then what it reports
// or offers at the far end. The caller builds the title and tabs, so a pane can
// name itself with a status light and focus on a click; its tabs grow, which
// is what keeps what follows them at the edge.
func PaneHeader(content, trailing func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// A pane header is a row, not a band: the regions around it are told
	// apart by the split and by space, never by a rule of its own.
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.Height(HeightTabs), s.Padding(0, PanelPadding), s.Gap(t.Space(SpaceM)), s.Align(s.Center)).Children(func() {
		content()
		if trailing != nil {
			trailing()
		}
	})
}

// PaneTitle names a pane. dot lights it with a status color; ink colors the
// name when it carries a signal, and it stays in the body color otherwise. A
// click focuses the pane for the controls only one side owns at a time.
func PaneTitle(title, name string, dot, ink s.Color, onClick func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	if ink.A == 0 {
		ink = s.Palette.Text
	}
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := Tip(ui.ButtonBase().Label(name), name).Style(s.Height(HeightControlSmall), s.Padding(0), s.Gap(t.Space(SpaceS)), s.Radius(RadiusControl), s.Align(s.Center), s.TextColor(ink))
	b.Children(func() {
		if dot.A > 0 {
			ui.Box().Size(DotSize, DotSize).Style(s.Radius(DotSize/2), s.Background(dot), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.SingleLine(true))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if b.Clicked() && onClick != nil {
		onClick()
	}
	return b
}

// Glyph is a quiet inline icon that marks rather than acts: a folder, a pin,
// a note.
func Glyph(icon *ui.SVG) ui.Element {
	return ui.Icon(icon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
}
