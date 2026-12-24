package app

import (
	"slices"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

type treeDropVisual uint8

const (
	dropNoVisual treeDropVisual = iota
	dropIntoFolder
	dropBeforeRow
	dropAfterRow
)

// libraryDropOnRow turns a drag over a tree row into the move it would make.
// A folder's middle is its interior, its top and bottom are the gaps next to
// it; other rows are entirely gaps around their name. at is where the pointer
// is, in the window. The indicator is drawn only for a move the app can
// actually make, so an impossible drop gives no promise that it will work.
func (a *app) libraryDropOnRow(row ui.Element, at ui.Point, source, target libraryDrag, branch bool, parent string, paths map[string]bool) (libraryDrop, treeDropVisual, bool) {
	if !source.valid() || source.key() == target.key() {
		return libraryDrop{}, dropNoVisual, false
	}
	box := row.Bounds()
	y := at.Y - box.Y
	h := box.H
	if h <= 0 {
		h = uikit.HeightRow
	}
	var visual treeDropVisual
	switch {
	case branch && y >= h/4 && y <= h*3/4:
		visual = dropIntoFolder
	case y < h/2:
		visual = dropBeforeRow
	default:
		visual = dropAfterRow
	}
	destination := parent
	if visual == dropIntoFolder {
		destination = target.id
	}
	if source.kind == folderItem && !canMoveFolderInto(source.id, destination) {
		return libraryDrop{}, dropNoVisual, false
	}
	drop := libraryDrop{parent: destination}
	if visual != dropIntoFolder {
		siblings := a.librarySiblings(parent, paths)
		at := slices.IndexFunc(siblings, func(x libraryDrag) bool { return x.key() == target.key() })
		if at < 0 {
			return libraryDrop{}, dropNoVisual, false
		}
		if visual == dropAfterRow {
			at++
		}
		if at < len(siblings) {
			drop.before = siblings[at]
		}
	}
	return drop, visual, true
}

// drawTreeDrop paints the drop a row shows: a line in the gap where the item
// would go, or a wash on the folder that would receive it. The colors are
// theme roles, as the tree's own rows are.
func drawTreeDrop(p *ui.Painter, r ui.Rect, visual treeDropVisual, t *ui.Theme) {
	switch visual {
	case dropIntoFolder:
		p.Fill(r, uikit.Colors(t).Accent, uikit.RadiusControl)
	case dropBeforeRow, dropAfterRow:
		y := r.Y + r.H - 2
		if visual == dropBeforeRow {
			y = r.Y + 2
		}
		p.Fill(ui.Rect{X: r.X + 4, Y: y, W: r.W - 8, H: uikit.DividerWidth}, uikit.Colors(t).Ring, uikit.RadiusRound)
		p.Fill(ui.Rect{X: r.X + 1, Y: y - 3, W: 8, H: 8}, uikit.Colors(t).Ring, uikit.RadiusRound)
	}
}

// queueTreeDrop registers the hover and the release on one tree row. MyGo
// starts the drag and cancels it with Escape; the app only decides where it
// may land, and keeps the face the drop would make while the pointer is over
// the row.
func (a *app) queueTreeDrop(row ui.Element, target libraryDrag, branch bool, parent string, paths map[string]bool) {
	t := ui.Current().Theme()
	visual := ui.NewSignal(dropNoVisual)
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if v := visual.Peek(); v != dropNoVisual {
			drawTreeDrop(p, r, v, t)
		}
	})
	// The face follows the drag: a drawing reads no signal, so it is painted
	// again as the placement changes.
	ui.Effect(func() {
		visual.Get()
		row.Repaint()
	})
	row.OnDragMove(func(dragged libraryDrag, at ui.Point) {
		if _, v, ok := a.libraryDropOnRow(row, at, dragged, target, branch, parent, paths); ok {
			visual.Set(v)
		} else {
			visual.Set(dropNoVisual)
		}
	})
	row.OnDragOver(func(dragged libraryDrag, over bool) {
		if !over {
			visual.Set(dropNoVisual)
		}
	})
	row.OnDrop(func(dragged libraryDrag, at ui.Point) {
		visual.Set(dropNoVisual)
		if drop, _, valid := a.libraryDropOnRow(row, at, dragged, target, branch, parent, paths); valid {
			a.pendingMove = &libraryMove{item: dragged, to: drop}
			changed()
		}
	})
}
