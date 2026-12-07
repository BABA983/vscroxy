package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ListTheme is the theme a MyGo table, list or tree paints its selection
// from. Scope it to the list with SetTheme; rows draw RowMarker themselves.
func ListTheme(t *ui.Theme, focused bool) *ui.Theme {
	p := Colors(t)
	list := *t
	list.Accent, list.AccentText = p.Accent, t.Text
	if !focused {
		// MyGo v0.11 paints a chosen row's fill from SurfacePressed while
		// the list lacks the focus; the app's quieter wash is Muted.
		list.Accent, list.SurfacePressed = p.Muted, p.Muted
	}
	return &list
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// DataList is a list of data: the selection is the app's tint plus a marker,
// never the solid accent a menu uses. It applies ListTheme and draws RowMarker
// for the selected row, so a caller cannot forget either. Build rows with
// Rows, and do not reset the row context's theme inside the callback.
func DataList(state *ui.ListState, count int, rows func(ui.ListRow)) ui.Element {
	c := ui.Current()
	t := c.Theme()
	focused := state != nil && state.Handle.Focused()
	c.SetTheme(ListTheme(t, focused))
	// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
	list := ui.List(state, count).Rows(func(row ui.ListRow) {
		if row.Selected() {
			RowMarker(row.Context, focused)
		}
		rows(row)
	})
	c.SetTheme(t)
	return list
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// DataListIndexed is DataList for the original index callback. It draws the
// marker from the state's selected index, which the list keeps current.
func DataListIndexed(state *ui.ListState, count int, row func(int)) ui.Element {
	c := ui.Current()
	t := c.Theme()
	focused := state != nil && state.Handle.Focused()
	c.SetTheme(ListTheme(t, focused))
	list := ui.List(state, count, func(i int) {
		if state != nil && state.Selected != nil && *state.Selected == i {
			RowMarker(focused)
		}
		row(i)
	})
	c.SetTheme(t)
	return list
}

// marker paints the selection marker on the leading edge of r.
func marker(t *ui.Theme, focused bool) func(p *ui.Painter, r ui.Rect) {
	// The palette's accent, not t.Accent: inside ListTheme that is the fill.
	pal := Colors(t)
	color := pal.Primary
	if !focused {
		color = pal.Faint
	}
	return func(p *ui.Painter, r ui.Rect) {
		inset := min(t.Space(SpaceS), r.H/4)
		p.Fill(ui.Rect{X: r.X, Y: r.Y + inset, W: 2, H: r.H - 2*inset}, color, 1)
	}
}

// RowMarker adds the marker to the row being built by a MyGo list or table,
// whose own selection fill comes from ListTheme.
func RowMarker(focused bool) {
	c := ui.Current()
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(rowMarkerBox)).Draw(marker(c.Theme(), focused))
}

// Selected gives a rounded row the selection look.
func Selected(e ui.Element, focused bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// MyGo paints its own selection for list rows, with the solid Accent.
	// Composite our wash on the surface before painting it, so the softer
	// face completely covers that ink instead of tinting over it.
	fill := p.Accent.Over(p.Background)
	if !focused {
		fill = p.Muted.Over(p.Background)
	}
	return e.Background(fill).TextColor(s.Palette.Text)
}
