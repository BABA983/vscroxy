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

// PopoverPanel is the chrome of anything floating above the window short of
// a menu, a hover card or a dialog. It is a 12-point canvas panel on the
// popover shadow, whose ring is its only edge. A menu takes MenuPanel, a
// hover card hoverPanel; a dialog Modal's own.
func PopoverPanel(panel ui.Element) ui.Element {
	return panel.Style(s.Radius(RadiusCard), s.Background(P.Background), ShadowPopover.Attr())
}

// toastPanel is the chrome of a toast: the dialog's 16-point corner and the
// popover's shadow, so a toast reads as a lighter, temporary dialog rather
// than a second dialog.
func toastPanel(panel ui.Element) ui.Element {
	return panel.Style(s.Radius(RadiusDialog), s.Background(P.Background), ShadowPopover.Attr())
}

// edgeFade fades a row clipped by a scroll into the surface behind it: from
// fades its leading edge, otherwise its trailing one. It only paints, so what
// is half under it still takes its click. It leaves the last point alone, where
// the page's outline runs under the document tabs.
func edgeFade(from bool, fill s.Color) ui.Element {
	c := ui.Current()
	edge := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(HairlineWidth), s.Width(ui.Untrack(c.Theme).Space(Space2XL))).PassThrough(true)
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
	// A tab brings its own inset, so its word lies on the PanelPadding line, as
	// the icon at the other end does.
	// A pane header is a row, not a band: the regions around it are told
	// apart by the split and by space, never by a rule of its own.
	return ui.Row().Style(s.Width(s.Fill), s.Height(HeightPageRow), s.Padding(0, PageIconInset, 0, t.Space(SpaceS)), s.Gap(t.Space(SpaceM)), s.Align(s.Center)).Children(func() {
		content()
		if trailing != nil {
			trailing()
		}
	})
}

// Glyph is a quiet inline icon that marks rather than acts: a folder, a pin,
// a note.
func Glyph(icon *ui.SVG) ui.Element {
	return ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
}
