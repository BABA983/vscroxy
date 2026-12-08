package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Panel frames one data area on the canvas: the surface behind it, a
// hairline and RadiusPanel. Use it for a preview, a catalog or a reader that
// would otherwise float on the dialog's canvas, not for every group.
func Panel() ui.Element {
	return ui.Column().Style(s.Background(P.Window), s.BorderWidth(HairlineWidth), s.BorderColor(P.Border), s.Radius(RadiusPanel))
}

// panelRing is the hairline inside a floating panel's edge.
var panelRing = s.BoxShadow{Spread: HairlineWidth, Color: P.Border, Inset: true}

// PopoverPanel is the chrome of anything floating above the window short of
// a menu or a dialog: popovers and timing cards. It is a 12-point canvas
// panel on the popover shadow. A menu takes MenuPanel; a dialog Modal's own.
func PopoverPanel(panel ui.Element) ui.Element {
	return panel.Style(s.Radius(RadiusCard), s.Background(P.Background), ShadowPopover.Attr(panelRing))
}

// ToastPanel is the chrome of a toast: the dialog's 16-point corner and the
// popover's shadow, so a toast reads as a lighter, temporary dialog rather
// than a second dialog.
func ToastPanel(panel ui.Element) ui.Element {
	return panel.Style(s.Radius(RadiusDialog), s.Background(P.Background), ShadowPopover.Attr(panelRing))
}

// EdgeFade fades a row clipped by a scroll into the surface behind it: from
// fades its leading edge, otherwise its trailing one. It only paints, so what
// is half under it still takes its click.
func EdgeFade(from bool, fill s.Color) ui.Element {
	c := ui.Current()
	edge := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(ui.Untrack(c.Theme).Space(Space2XL))).PassThrough(true)
	if from {
		return edge.Style(s.Left(0), ui.GradientFill(ui.LinearGradient{From: fill, To: fill.Alpha(0), Angle: 90}))
	}
	return edge.Style(s.Right(0), ui.GradientFill(ui.LinearGradient{From: fill.Alpha(0), To: fill, Angle: 90}))
}

// PaneHeader is the one row above a pane: what it shows, then what it reports
// or offers at the far end. The caller builds the title and tabs, so a pane can
// name itself with a status light and focus on a click; its tabs grow, which
// is what keeps what follows them at the edge.
func PaneHeader(content, trailing func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// A pane header is a row, not a band: the regions around it are told
	// apart by the split and by space, never by a rule of its own.
	return ui.Row().Style(s.Width(s.Fill), s.Height(HeightTabs), s.Padding(0, PanelPadding), s.Gap(t.Space(SpaceM)), s.Align(s.Center)).Children(func() {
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
	t := ui.Untrack(c.Theme)
	if ink.A == 0 {
		ink = s.Palette.Text
	}
	b := Tip(ui.ButtonBase().Label(name), name).Style(s.Height(HeightControlSmall), s.Padding(0), s.Gap(t.Space(SpaceS)), s.Radius(RadiusControl), s.Align(s.Center), s.TextColor(ink))
	b.Children(func() {
		if dot.A > 0 {
			ui.Box().Style(s.Width(DotSize), s.Height(DotSize), s.Radius(DotSize/2), s.Background(dot), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.SingleLine(true))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// Glyph is a quiet inline icon that marks rather than acts: a folder, a pin,
// a note.
func Glyph(icon *ui.SVG) ui.Element {
	return ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
}
