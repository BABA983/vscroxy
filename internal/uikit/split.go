package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// MyGo paints a split's divider with the theme's Border, and its hover and
	// drag line with the theme's Accent. This app spends Accent on the primary
	// button's fill, so an unhushed split draws a near-black rule across the pane
	// the moment the pointer touches it. These wrappers set the split flush, so
	// MyGo draws neither, and the second pane draws the hairline itself in the
	// palette's Border; the panes keep the full theme, so a primary button
	// inside one keeps its ink.
)

// Split is ui.Split with the divider kept quiet. size is the first pane's
// width; the caller adds Reset, Limits or Second on what it returns.
func Split(size *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.Split(size, first, ruled(false, second)))
}

// SplitVertical is ui.SplitVertical with the divider kept quiet.
func SplitVertical(size *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitVertical(size, first, ruled(true, second)))
}

// SplitPercent is ui.SplitPercent with the divider kept quiet.
func SplitPercent(percent *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitPercent(percent, first, ruled(false, second)))
}

// SplitVerticalPercent is ui.SplitVerticalPercent with the divider kept
// quiet.
func SplitVerticalPercent(percent *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitVerticalPercent(percent, first, ruled(true, second)))
}

// SplitPercentCollapsed is SplitPercent for a first pane that may take
// nearly the whole room: the split draws no rule at all, so the second pane
// shrinks to MyGo's least pane with nothing marking the edge. MyGo 1.0 keeps
// every pane at least 40 DIPs, whatever the theme's spacing.
func SplitPercentCollapsed(percent *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitPercent(percent, first, second))
}

// SplitVerticalPercentCollapsed is SplitVerticalPercent's collapsing split.
func SplitVerticalPercentCollapsed(percent *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitVerticalPercent(percent, first, second))
}

// flush sets the panes flush, which leaves MyGo's divider without its rule,
// and takes away the accent line it draws over a flush split while the
// divider is under the pointer or held. The handle still drags, and the
// divider still takes the keyboard.
func flush(sp *ui.SplitElement) *ui.SplitElement {
	sp.Gap(0)
	sp.DrawOver(func(*ui.Painter, ui.Rect) {})
	return sp
}

// ruled draws pane with a hairline in the palette's Border on the edge it
// shares with the first pane: the rule the divider no longer draws, in the
// same one point it took.
func ruled(vertical bool, pane func()) func() {
	edge := s.BorderWidth(0, 0, 0, HairlineWidth)
	if vertical {
		edge = s.BorderWidth(HairlineWidth, 0, 0, 0)
	}
	return func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), edge, s.BorderColor(P.Border)).Children(pane)
	}
}
