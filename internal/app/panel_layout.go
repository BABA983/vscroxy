package app

import (
	"cmp"
	"slices"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func (a *app) restorePanelLayout(v settings) {
	b := a.bottomPanel()
	b.height = max(0, v.PanelHeight)
	b.wide.Set(v.PanelWide)
	b.maximized.Set(false)
	a.workbench.captureGroupPercent = v.CaptureGroupPercent
	if v.CaptureGroupPercent <= 0 || v.CaptureGroupPercent >= 100 {
		a.workbench.captureGroupPercent = 50
	}
}

// Only the discrete layout choices come from the workspace. Both dividers
// and the panel follow live drag sizes directly, including a remounted split.
type panelSpace struct{ narrow, sides bool }

// Keep one panel mounted across alignment changes. Only the column reserving
// its space changes, so neither the editor nor the log list loses its place.
func (a *app) panelHost(workspace func()) {
	b := a.bottomPanel()
	b.space = observeValue(func() panelSpace {
		return panelSpace{a.contentWidth() < contentMinWidth, a.sidebarShown() || a.rightSidebarShown()}
	})
	a.mountColumns()
	b.panelSize = uikit.NewDragSize(bindField(&b.height))
	host := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip))
	size := host.Size()
	b.room = func() float32 { return size.Get().Height }
	b.active = ui.NewSignal[*panelSeam](nil)
	host.Children(func() {
		ui.Row().Disabled(func() bool { return b.maximized.Get() && a.panelWide() }).DimDisabled(false).
			Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(workspace)
		a.panelSpace(true)
		a.bottomPanelView()
	})
	ui.Effect(func() { b.active.Get(); host.Repaint() })
	host.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if seam := b.active.Peek(); seam != nil {
			edge := seam.position()
			box := host.Bounds()
			y := box.Y + box.H - a.panelHeight()
			p.Fill(ui.Rect{X: r.X + edge.X - box.X - uikit.DividerWidth/2, Y: r.Y + edge.Y - box.Y, W: uikit.DividerWidth, H: max(0, y-edge.Y)}, uikit.WashDivider, 0)
		}
	})
}

// Leave room for both tabs, the filter and the window controls. A narrow
// editor borrows the sidebars' width without changing the saved alignment.
func (a *app) panelWide() bool {
	return a.bottom.wide.Get() || a.bottom.space.Get().narrow
}

func (a *app) panelSpace(wide bool) {
	ui.Box().Style(s.NoShrink(true), s.Height(func() float32 {
		if a.bottom.tab.Get() == bottomClosed || a.panelWide() != wide {
			return 0
		}
		return a.normalPanelHeight()
	}))
}

// panelJoined: the panel keeps to the page's column and continues its card.
func (a *app) panelJoined() bool {
	return !a.panelWide() || !a.bottom.space.Get().sides
}

func (a *app) panelLeft() float32 {
	if !a.panelJoined() {
		return 0
	}
	return leadingShell(a.workbench.columns.widths.Get()[0])
}

func (a *app) panelRight() float32 {
	if right := a.workbench.columns.widths.Get()[1]; right > 0 && a.panelJoined() {
		return right + columnGutter
	}
	return 0
}

// panelEdge is the panel's outline: the page's card goes on around it, except
// where the panel runs under the side columns.
func (a *app) panelEdge() s.Attr {
	const line, round = uikit.HairlineWidth, uikit.RadiusPanel
	if !a.panelJoined() {
		return s.Of(s.BorderWidth(line, 0, 0, 0), s.Radius(0))
	}
	if a.workbench.columns.widths.Get()[1] > 0 {
		return s.Of(s.BorderWidth(line, line, line, line), s.Radius(0, 0, round, round))
	}
	return s.Of(s.BorderWidth(line, 0, line, line), s.Radius(0, 0, 0, round))
}

func limitPanel(height, room float32) float32 {
	return min(max(height, 120), max(room-180, room/3))
}

func (a *app) normalPanelHeight() float32 {
	room := a.bottom.room()
	return limitPanel(cmp.Or(a.bottom.panelSize.Live.Get(), min(max(room*.36, 190), 300)), room)
}

func (a *app) panelHeight() float32 {
	if a.bottom.maximized.Get() {
		return a.bottom.room()
	}
	return a.normalPanelHeight()
}

func (a *app) togglePanelSize() {
	full := a.bottomPanel().maximized
	full.Set(!full.Peek())
}

func (a *app) panelLayoutActions() {
	ui.DynamicOn(a.bottom.wide.Get, func(wide bool) {
		name, icon := locales.WideBottomPanel(), lucide.UnfoldHorizontal()
		if wide {
			name, icon = locales.CenterBottomPanel(), lucide.FoldHorizontal()
		}
		uikit.RowIconButton(name, name, icon).KeepFocus().Hidden(func() bool {
			space := a.bottom.space.Get()
			return space.narrow || !space.sides
		}).OnClick(act(func() { a.bottom.wide.Set(!wide) }))
	})
	ui.DynamicOn(a.bottom.maximized.Get, func(full bool) {
		name, icon := locales.MaximizeBottomPanel(), lucide.Maximize2()
		if full {
			name, icon = locales.RestoreBottomPanel(), lucide.Minimize2()
		}
		uikit.RowIconButton(name, name, icon).KeepFocus().OnClick(a.togglePanelSize)
	})
}

// A seam lives only as long as the split it joins. Freeze the drag origin
// at press time: each move may reflow either pane or replace the split.
type panelSeam struct {
	position func() ui.Rect // left edge of the pane to the right
	start    func() (move func(dx float32), end func(keep bool))
	reset    func()
}

func (b *bottomPanelState) join(seam *panelSeam) {
	if b.active == nil {
		return
	}
	b.seams = append(b.seams, seam)
	ui.OnCleanup(func() {
		b.seams = slices.DeleteFunc(b.seams, func(s *panelSeam) bool { return s == seam })
		if b.active.Peek() == seam {
			b.active.Set(nil)
		}
	})
}

func (a *app) panelSplit(value *ui.Signal[float32], reset float32, first, second func(), fromRight bool) *uikit.PaneSplit {
	sp := uikit.SplitPercent(value, first, second)
	if a.workbench.resizing != nil {
		sp.OnDragChange = a.workbench.resizing.Set
	}
	sp.Reset(reset)
	if fromRight {
		sp.Second()
	}
	a.bottom.join(&panelSeam{
		position: sp.SecondPane.Bounds,
		start: func() (func(float32), func(bool)) {
			sp.Begin()
			box := sp.Bounds()
			initial := sp.SecondPane.Bounds().X - box.X
			move := func(dx float32) {
				const minPane = 40 // MyGo's splitMinPane, in DIPs.
				if box.W <= 2*minPane {
					return
				}
				n := 100 * max(minPane, min(box.W-minPane, initial+dx)) / box.W
				if fromRight {
					n = 100 - n
				}
				sp.Live.Set(n)
			}
			return move, func(keep bool) {
				if keep {
					sp.Commit()
				} else {
					sp.Cancel()
				}
			}
		}, reset: func() { value.Set(reset) },
	})
	return sp
}

func (a *app) panelGrip() {
	b := &a.bottom
	hot, held := ui.NewSignal(false), ui.NewSignal(false)
	var origin ui.Point
	var height float32
	var move func(float32)
	grip := ui.Box().Key("panel-grip").Focusable().KeepFocus().Role(ui.RoleSplitter).Label(locales.ResizeBottomPanel()).Style(
		s.Position(s.Absolute), s.Left(func() float32 { return max(0, a.panelLeft()-columnGrip/2) }), s.Right(func() float32 { return max(0, a.panelRight()-columnGrip/2) }), s.Bottom(func() float32 { return a.panelHeight() - columnGrip/2 }),
		s.Height(columnGrip), s.Cursor(s.CursorResizeNS), s.When(func() bool { return b.active.Get() != nil }, s.Cursor(s.CursorMove)))
	pick := func(x float32) {
		for _, seam := range b.seams {
			r := seam.position()
			y := grip.Bounds().Y
			if r.W > 0 && r.Y < y && r.Y+r.H >= y && x >= r.X-columnGrip && x <= r.X+columnGrip {
				b.active.Set(seam)
				return
			}
		}
		b.active.Set(nil)
	}
	var end func(bool)
	finish := func(keep bool) {
		if held.Peek() {
			held.Set(false)
			if keep {
				b.panelSize.Commit()
			} else {
				b.panelSize.Cancel()
			}
			if end != nil {
				end(keep)
				move, end = nil, nil
			}
			a.workbench.resizing.Set(false)
		}
		b.active.Set(nil)
	}
	ui.OnCleanup(func() { finish(false) })
	grip.OnHover(func(in bool) {
		hot.Set(in)
		if !in && !held.Peek() {
			b.active.Set(nil)
		}
	})
	grip.OnPointerMove(func(x, y float32) {
		if !held.Peek() {
			pick(grip.Bounds().X + x)
		}
	})
	grip.OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			if e.Button != 0 {
				return
			}
			pick(e.Window.X)
			seam := b.active.Peek()
			if e.Clicks == 2 {
				b.height = 0
				if seam != nil {
					seam.reset()
				}
				b.active.Set(nil)
				changed()
				return
			}
			origin, height = e.Window, a.panelHeight()
			held.Set(true)
			a.workbench.resizing.Set(true)
			b.panelSize.Begin()
			if seam != nil {
				move, end = seam.start()
			}
		case ui.PointerMove:
			if !held.Peek() {
				return
			}
			if move != nil && b.active.Peek() != nil {
				move(e.Window.X - origin.X)
			}
			b.panelSize.Live.Set(limitPanel(height+origin.Y-e.Window.Y, b.room()))
		case ui.PointerRelease:
			finish(true)
		case ui.PointerCancel:
			finish(false)
		}
	})
	grip.OnKey(func(e ui.KeyEvent) bool {
		switch e.Key {
		case ui.KeyUp:
			b.height = limitPanel(a.panelHeight()+10, b.room())
		case ui.KeyDown:
			b.height = limitPanel(a.panelHeight()-10, b.room())
		case ui.KeyHome:
			b.height = 0
		default:
			return false
		}
		changed()
		return true
	})
	grip.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top((columnGrip-uikit.DividerWidth)/2), s.Width(s.Fill), s.Height(uikit.DividerWidth), s.When(func() bool { return hot.Get() || held.Get() }, s.Background(uikit.WashDivider))).PassThrough(true)
	})
}
