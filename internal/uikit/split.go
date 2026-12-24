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
func Split(size *ui.Signal[float32], first, second func()) *PaneSplit {
	return flush(ui.Split, size, first, second, false)
}

// SplitVertical is ui.SplitVertical with the divider kept quiet.
func SplitVertical(size *ui.Signal[float32], first, second func()) *PaneSplit {
	return flush(ui.SplitVertical, size, first, second, true)
}

// SplitPercent is ui.SplitPercent with the divider kept quiet.
func SplitPercent(percent *ui.Signal[float32], first, second func()) *PaneSplit {
	return flush(ui.SplitPercent, percent, first, second, false)
}

// SplitVerticalPercent is ui.SplitVerticalPercent with the divider kept
// quiet.
func SplitVerticalPercent(percent *ui.Signal[float32], first, second func()) *PaneSplit {
	return flush(ui.SplitVerticalPercent, percent, first, second, true)
}

// PaneSplit exposes the laid-out edge, including MyGo's minimum sizes,
// so a perpendicular divider can meet it without guessing its position.
type PaneSplit struct {
	*ui.SplitElement
	*DragSize
	SecondPane   ui.Element
	OnDragChange func(bool)
}

// DragSize separates the geometry under the pointer from the saved layout.
// Keyboard, reset and programmatic changes outside a drag take effect at once.
type DragSize struct {
	Live  *ui.Signal[float32]
	saved *ui.Signal[float32]
	held  bool
}

func NewDragSize(saved *ui.Signal[float32]) *DragSize {
	d := &DragSize{Live: ui.NewSignal(saved.Peek()), saved: saved}
	ui.Watch(saved.Get, func(v, _ float32) { d.Live.Set(v) })
	ui.Watch(d.Live.Get, func(v, _ float32) {
		if !d.held {
			saved.Set(v)
		}
	})
	return d
}

func (d *DragSize) Begin() { d.held = true }

// Held reports whether a drag is under way.
func (d *DragSize) Held() bool { return d.held }

func (d *DragSize) Commit() {
	d.held = false
	d.saved.Set(d.Live.Peek())
}

func (d *DragSize) Cancel() {
	d.held = false
	d.Live.Set(d.saved.Peek())
}

// dividerReach is how far from a divider the pointer still takes it, on either
// side: half the handle MyGo lays over the seam.
const dividerReach = 3

func flush(build func(*ui.Signal[float32], func(), func()) *ui.SplitElement, size *ui.Signal[float32], first, second func(), vertical bool) *PaneSplit {
	edge := s.BorderWidth(0, 0, 0, HairlineWidth)
	if vertical {
		edge = s.BorderWidth(HairlineWidth, 0, 0, 0)
	}
	hot := false
	sp := &PaneSplit{DragSize: NewDragSize(size)}
	// Only the innermost element following the pointer hears it move, so a
	// split inside a pane keeps the moves from this one: entering either pane
	// is what says the pointer left the divider. The second pane lies over the
	// divider's handle, so it leaves that strip to it.
	leave := func(in bool) {
		if in && hot {
			hot = false
			sp.Repaint()
		}
	}
	sp.SplitElement = build(sp.Live, func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).OnHover(leave).Children(first)
	}, func() {
		sp.SecondPane = ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), edge, s.BorderColor(P.Border)).OnHover(leave).Children(second)
		sp.SecondPane.HitTest(func(x, y float32, r ui.Rect) bool {
			if vertical {
				return y-r.Y > dividerReach
			}
			return x-r.X > dividerReach
		})
	}).Gap(0)
	near := func(x, y float32) bool {
		box, pane := sp.Bounds(), sp.SecondPane.Bounds()
		d := box.X + x - pane.X
		if vertical {
			d = box.Y + y - pane.Y
		}
		return pane.W > 0 && pane.H > 0 && d >= -dividerReach && d <= dividerReach
	}
	ui.OnCleanup(func() {
		if sp.held && sp.OnDragChange != nil {
			sp.OnDragChange(false)
		}
	})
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
		wasHeld := sp.held
		if e.Kind == ui.InputPointerDown && e.Button == 0 && e.Clicks != 2 && near(e.X, e.Y) {
			sp.Begin()
		}
		if e.Kind == ui.InputPointerUp && sp.held && (e.Button == 0 || e.Canceled) {
			hot = false
			if e.Canceled {
				sp.Cancel()
			} else {
				sp.Commit()
			}
		}
		if sp.held != wasHeld {
			if sp.OnDragChange != nil {
				sp.OnDragChange(sp.held)
			}
			sp.Repaint()
		}
	})
	sp.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !hot && !sp.held {
			return
		}
		box, pane := sp.Bounds(), sp.SecondPane.Bounds()
		if pane.W <= 0 || pane.H <= 0 {
			return
		}
		line := ui.Rect{X: r.X + pane.X - box.X - DividerWidth/2, Y: r.Y, W: DividerWidth, H: r.H}
		if vertical {
			line = ui.Rect{X: r.X, Y: r.Y + pane.Y - box.Y - DividerWidth/2, W: r.W, H: DividerWidth}
		}
		p.Fill(line, WashDivider, 0)
	})
	return sp
}
