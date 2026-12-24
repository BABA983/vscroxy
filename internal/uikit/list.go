package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The selection ladder: one neutral ink wash at three strengths, shared by
// every list, tab and filter that holds a choice. A row under the pointer is
// the faintest, a choice whose list lacks the focus is next and the choice
// itself is strongest, so the pointer never reads as a second selection.
// Buttons and menu items take the palette's MutedHover (7%) instead, and
// everything pressed takes MutedPressed (11%).
// Green stays for status; the primary button and the focus ring are their
// own marks.
var (
	WashHover     = P.Foreground.Alpha(0.04)
	WashChosenDim = P.Foreground.Alpha(0.06)
	WashChosen    = P.Foreground.Alpha(0.09)
	// WashDivider is the 2-point line a dragged divider shows under the
	// pointer and while it moves.
	WashDivider = P.Foreground.Alpha(0.32)
	// WashHit marks the text a search matched.
	WashHit = P.Warning.Alpha(0.25)
)

// WashStatus is the face behind a status in its own ink: a badge, a status
// pill, a notice's strip.
func WashStatus(ink s.Color) s.Color { return ink.Alpha(0.12) }

// ListTheme is the theme a MyGo table, list or tree paints its selection
// from. Scope it to the list with ui.Themed; rows draw RowMarker themselves.
func ListTheme(t *ui.Theme, focused bool) *ui.Theme {
	p := Colors(t)
	list := *t
	list.Accent, list.AccentText = p.Foreground.Alpha(0.09), t.Text
	list.SurfaceHover = p.Foreground.Alpha(0.04)
	if !focused {
		// MyGo paints a chosen row's fill from SurfacePressed while the
		// list lacks the focus; the ladder's quieter step.
		list.Accent, list.SurfacePressed = p.Foreground.Alpha(0.06), p.Foreground.Alpha(0.06)
	}
	return &list
}

// DataList is a list of data: the selection is the app's tint plus a marker,
// never the solid accent a menu uses. It paints the tint and draws RowMarker
// for the chosen rows, so a caller cannot forget either: the wash while the
// list has the keyboard focus, the muted one while it does not. The caller
// chooses rows with Select or SelectMany on what it returns.
func DataList[T any, K comparable, V ui.ListValue[T]](items V, key func(T) K, row func(item T, r ui.ListRow)) *ui.ListElement[T, K] {
	focused := ui.NewSignal(false)
	list := ui.List(items, key, func(item T, r ui.ListRow) {
		ui.Show(r.Selected, func() {
			// The tint is the row's first child, under what the row shows.
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(WashChosenDim), s.When(focused, s.Background(WashChosen))).PassThrough(true)
			RowMarker(focused)
		})
		row(item, r)
	})
	// MyGo's own fill is cleared so the tint above is all a chosen row
	// shows; the text keeps the ink either way.
	list.SelectionColor(s.Transparent)
	list.OnFocus(focused.Set)
	return list
}

// DataListIndexed is DataList for a row callback by index: its items are the
// indexes below count, each its own key, so Select takes a *ui.Signal[int]
// of the chosen index.
func DataListIndexed(count int, row func(i int)) *ui.ListElement[int, int] {
	items := make([]int, count)
	for i := range items {
		items[i] = i
	}
	return DataList(items, func(i int) int { return i }, func(i int, _ ui.ListRow) { row(i) })
}

// marker paints the selection marker on the leading edge of r, in the
// accent while focused holds and the faint ink otherwise.
func marker(t *ui.Theme, focused func() bool) func(p *ui.Painter, r ui.Rect) {
	// The palette's accent, not t.Accent: inside ListTheme that is the fill.
	inset := t.Space(SpaceS)
	return func(p *ui.Painter, r ui.Rect) {
		color := P.Faint
		if focused() {
			color = P.Primary
		}
		inset := min(inset, r.H/4)
		p.Fill(ui.Rect{X: r.X, Y: r.Y + inset, W: 2, H: r.H - 2*inset}, color, 1)
	}
}

// RowMarker adds the marker to the row being built by a MyGo list or table,
// whose own selection fill comes from ListTheme. focused, a bool or a
// binding, says whether the list has the keyboard focus.
func RowMarker[F ui.BoolValue](focused F) {
	c := ui.Current()
	box := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(rowMarkerBox))
	box.Draw(marker(ui.Untrack(c.Theme), paintBool(box, focused)))
}

// The faces of a chosen row. MyGo paints its own selection for list rows,
// with the solid Accent: our wash is composited on the surface first, so the
// softer face completely covers that ink instead of tinting over it.
var (
	selectedFocused = WashChosen.Over(P.Background)
	selectedDim     = WashChosenDim.Over(P.Background)
)

// Selected gives a rounded row the selection look. focused, a bool or a
// binding, says whether the row's list has the keyboard focus.
func Selected[F ui.BoolValue](e ui.Element, focused F) ui.Element {
	return e.Style(s.Background(selectedDim), s.When(Bool(focused), s.Background(selectedFocused)), s.TextColor(s.Palette.Text))
}
