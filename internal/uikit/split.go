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
	return flush(ui.Split, size, first, second, false).SplitElement
}

// SplitVertical is ui.SplitVertical with the divider kept quiet.
func SplitVertical(size *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitVertical, size, first, second, true).SplitElement
}

// SplitPercent is ui.SplitPercent with the divider kept quiet.
func SplitPercent(percent *ui.Signal[float32], first, second func()) *PaneSplit {
	return flush(ui.SplitPercent, percent, first, second, false)
}

// SplitVerticalPercent is ui.SplitVerticalPercent with the divider kept
// quiet.
func SplitVerticalPercent(percent *ui.Signal[float32], first, second func()) *ui.SplitElement {
	return flush(ui.SplitVerticalPercent, percent, first, second, true).SplitElement
}

// PaneSplit exposes the laid-out edge, including MyGo's minimum sizes,
// so a perpendicular divider can meet it without guessing its position.
type PaneSplit struct {
	*ui.SplitElement
	SecondPane ui.Element
}

func flush(build func(*ui.Signal[float32], func(), func()) *ui.SplitElement, size *ui.Signal[float32], first, second func(), vertical bool) *PaneSplit {
	edge := s.BorderWidth(0, 0, 0, HairlineWidth)
	if vertical {
		edge = s.BorderWidth(HairlineWidth, 0, 0, 0)
	}
	sp := new(PaneSplit)
	sp.SplitElement = build(size, first, func() {
		sp.SecondPane = ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), edge, s.BorderColor(P.Border)).Children(second)
	}).Gap(0)
	near := func(x, y float32) bool {
		box, pane := sp.Bounds(), sp.SecondPane.Bounds()
		d := box.X + x - pane.X
		if vertical {
			d = box.Y + y - pane.Y
		}
		return pane.W > 0 && pane.H > 0 && d >= -3 && d <= 3
	}
	hot, held := false, false
	sp.OnPointerMove(func(x, y float32) {
		if v := near(x, y); v != hot {
			hot = v
			sp.Repaint()
		}
	})
	sp.OnHover(func(in bool) {
		if !in && hot {
			hot = false
			sp.Repaint()
		}
	})
	sp.ObserveInput(func(e ui.InputEvent) {
		if e.Kind == ui.InputPointerDown && e.Button == 0 && near(e.X, e.Y) {
			held = true
			sp.Repaint()
		}
		if e.Kind == ui.InputPointerUp && held {
			held, hot = false, false
			sp.Repaint()
		}
	})
	sp.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !hot && !held {
			return
		}
		box, pane := sp.Bounds(), sp.SecondPane.Bounds()
		if pane.W <= 0 || pane.H <= 0 {
			return
		}
		line := ui.Rect{X: r.X + pane.X - box.X - 1, Y: r.Y, W: 2, H: r.H}
		if vertical {
			line = ui.Rect{X: r.X, Y: r.Y + pane.Y - box.Y - 1, W: r.W, H: 2}
		}
		p.Fill(line, P.Foreground.Alpha(.32), 0)
	})
	return sp
}
