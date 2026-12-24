package app

import (
	"cmp"

	"github.com/baba983/vscroxy/internal/uikit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The window is three columns, as VS Code's is: the sidebar, the page, and the
// request's own column. One set of rules sizes them. A side column keeps the
// width it was given while the page has contentMinWidth; under that the side
// columns give way, and only once both are at their minimum does the page.
// Dragged under half its minimum a side column shuts, and the same drag brings
// it back.
const (
	columnMaxWidth  = 520
	contentMinWidth = 480
	// columnGutter is the shell between two columns, and columnGrip the handle
	// over it: the pointer finds the grip without aiming at the gutter.
	columnGutter float32 = 2
	columnGrip   float32 = 8
)

// columnRule is one side column's smallest width and the one it starts with.
type columnRule struct{ min, usual float32 }

var (
	leftColumn  = columnRule{180, 220}
	rightColumn = columnRule{220, 280}
)

func (r columnRule) clamp(w float32) float32 {
	return min(max(cmp.Or(w, r.usual), r.min), columnMaxWidth)
}

// fitColumns returns the widths the side columns are shown at in a window this
// wide. A column that is away is 0. What the two are over goes from each in
// proportion to what it has above its minimum.
func fitColumns(window, left, right float32) (float32, float32) {
	room := window - contentMinWidth
	var least float32
	if left > 0 {
		room -= columnGutter
		least += leftColumn.min
	}
	if right > 0 {
		room -= columnGutter
		least += rightColumn.min
	}
	spare, have := max(0, room-least), left+right-least
	if have <= spare {
		return left, right
	}
	give := spare / have
	if left > 0 {
		left = leftColumn.min + float32(int((left-leftColumn.min)*give))
	}
	if right > 0 {
		right = rightColumn.min + float32(int((right-rightColumn.min)*give))
	}
	return left, right
}

// columnWidths are the side columns' widths by the model, 0 for one that is
// away.
func (a *app) columnWidths() (left, right float32) {
	if a.sidebarShown() {
		left = leftColumn.clamp(a.sidebarWidth)
	}
	if a.rightSidebarShown() {
		right = rightColumn.clamp(a.rightSidebar.width)
	}
	return fitColumns(a.windowWidth, left, right)
}

// leadingShell is the shell before the page: the sidebar and its gutter, or a
// margin while the sidebar is away.
func leadingShell(left float32) float32 {
	if left > 0 {
		return left + columnGutter
	}
	return uikit.SpaceM * uikit.SpaceGrid
}

// sideColumn is a side column while the window is open. Its width follows the
// pointer here and reaches the model when the drag ends.
type sideColumn struct {
	columnRule
	size *uikit.DragSize
	// shut is a drag that is past the point where the column goes away.
	shut *ui.Signal[bool]
	// toward is the direction, along x, that makes the column wider.
	toward float32
	shown  func() bool
	// show puts the column away or brings it back in the model.
	show func(bool)
}

// windowColumns are the two side columns and the widths they are drawn at.
type windowColumns struct {
	left, right sideColumn
	widths      *ui.Memo[[2]float32]
}

func (a *app) mountColumns() {
	w := &a.workbench
	a.sidebarWidth, a.rightSidebar.width = leftColumn.clamp(a.sidebarWidth), rightColumn.clamp(a.rightSidebar.width)
	w.columns.left = sideColumn{
		columnRule: leftColumn, toward: 1, shown: a.sidebarShown, show: func(on bool) { w.sidebarHidden = !on },
		size: uikit.NewDragSize(bindField(&a.sidebarWidth)), shut: ui.NewSignal(false),
	}
	w.columns.right = sideColumn{
		columnRule: rightColumn, toward: -1, shown: a.rightSidebarShown, show: func(on bool) { a.rightSidebar.open = on },
		size: uikit.NewDragSize(bindField(&a.rightSidebar.width)), shut: ui.NewSignal(false),
	}
	open := observeValue(func() [2]bool { return [2]bool{a.sidebarShown(), a.rightSidebarShown()} })
	ui.Watch(open.Get, func(_, _ [2]bool) {
		w.columns.left.shut.Set(false)
		w.columns.right.shut.Set(false)
	})
	window := ui.Current().Size()
	w.columns.widths = ui.NewMemo(func() [2]float32 {
		var out [2]float32
		for i, c := range []*sideColumn{&w.columns.left, &w.columns.right} {
			// A drag that opens a column shows it before the model does.
			if on := open.Get()[i]; !c.shut.Get() && (on || c.size.Held()) {
				out[i] = c.clamp(c.size.Live.Get())
			}
		}
		out[0], out[1] = fitColumns(window.Get().Width, out[0], out[1])
		return out
	})
}

// dragColumn starts a drag of one side column. move takes the distance from
// where it started; end keeps the result or puts everything back.
func (a *app) dragColumn(c *sideColumn) (move func(float32), end func(bool)) {
	other := &a.workbench.columns.left
	if c == other {
		other = &a.workbench.columns.right
	}
	widths := a.workbench.columns.widths.Peek()
	own, beside := widths[0], widths[1]
	if c == &a.workbench.columns.right {
		own, beside = beside, own
	}
	// The page is the only one that gives or takes room in a drag: the other
	// column stays as wide as it is drawn, whatever width it was given.
	limit := a.windowWidth - contentMinWidth - columnGutter
	if beside > 0 {
		limit -= beside + columnGutter
	}
	limit = min(max(limit, c.min), columnMaxWidth)
	moved, was := false, c.shown()
	c.shut.Set(own == 0)
	c.size.Begin()
	move = func(dx float32) {
		if !moved {
			if dx == 0 {
				return
			}
			moved = true
			if beside > 0 {
				other.size.Begin()
				other.size.Live.Set(beside)
			}
		}
		to := own + dx*c.toward
		c.shut.Set(to < c.min/2)
		if !c.shut.Peek() {
			c.size.Live.Set(min(max(to, c.min), limit))
		}
	}
	end = func(keep bool) {
		shut := c.shut.Peek()
		if keep && moved && !shut {
			c.size.Commit()
		} else {
			// A column that was dragged shut comes back at the width it had.
			c.size.Cancel()
		}
		if moved && beside > 0 {
			if keep {
				other.size.Commit()
			} else {
				other.size.Cancel()
			}
		}
		if keep && moved && was == shut {
			// It stays shut here until the model says so too.
			c.show(!shut)
			changed()
			return
		}
		c.shut.Set(false)
	}
	return move, end
}

// columnDivider is the handle over a side column's gutter. It is invisible at
// rest and shows the divider's line under the pointer and while dragged, below
// the document tabs: through them the line looked like a stray tick.
func (a *app) columnDivider(c *sideColumn, label string) {
	hovered, held := ui.NewSignal(false), ui.NewSignal(false)
	left := c.toward > 0
	reach := (columnGrip - columnGutter) / 2
	width := func() float32 {
		w := a.workbench.columns.widths.Get()
		if left {
			return w[0]
		}
		return w[1]
	}
	handle := ui.Box().Focusable().KeepFocus().Role(ui.RoleSplitter).Label(label).Style(s.Position(s.Absolute), s.Width(columnGrip), s.Top(0), s.Bottom(0), s.Cursor(s.CursorResizeEW))
	at := func() float32 { return max(0, width()-reach) }
	if left {
		handle.Style(s.Left(at))
	} else {
		handle.Style(s.Right(at))
	}
	reset := func() {
		if left {
			a.sidebarWidth = c.usual
		} else {
			a.rightSidebar.width = c.usual
		}
		changed()
	}
	a.bottom.join(&panelSeam{
		position: func() ui.Rect { r := handle.Bounds(); r.X += columnGrip / 2; return r },
		start:    func() (func(float32), func(bool)) { return a.dragColumn(c) },
		reset:    reset,
	})
	var from float32
	var move func(float32)
	var end func(bool)
	finish := func(keep bool) {
		if held.Peek() {
			held.Set(false)
			end(keep)
			a.workbench.resizing.Set(false)
		}
	}
	ui.OnCleanup(func() { finish(false) })
	handle.OnHover(hovered.Set)
	handle.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				reset()
				return
			}
			from = ev.Window.X
			move, end = a.dragColumn(c)
			a.workbench.resizing.Set(true)
			held.Set(true)
		case ui.PointerMove:
			if held.Peek() {
				move(ev.Window.X - from)
			}
		case ui.PointerRelease:
			finish(true)
		case ui.PointerCancel:
			finish(false)
		}
	})
	handle.OnKey(func(e ui.KeyEvent) bool {
		by := map[ui.Key]float32{ui.KeyLeft: -10, ui.KeyRight: 10}[e.Key]
		switch {
		case e.Key == ui.KeyHome:
			reset()
		case by != 0 && width() > 0:
			step, done := a.dragColumn(c)
			step(by)
			done(true)
		default:
			return false
		}
		return true
	})
	handle.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(reach), s.Width(columnGutter), s.Top(uikit.HeightDocumentTabs), s.Bottom(0),
			s.When(func() bool { return held.Get() || hovered.Get() }, s.Background(uikit.WashDivider)))
	})
}
