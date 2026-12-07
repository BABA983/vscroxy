package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DataList owns the list theme and the row marker: a selected row draws the
// marker at its leading edge without the caller doing either.
func TestDataListDrawsTheSelectionMarker(t *testing.T) {
	selected := 1
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	state := ui.ListState{Selected: &selected}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		// TODO(mygo 1.0): .Background(Colors(c.Theme()).Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(Colors(c.Theme()).Background)).Children(func() {
			DataListIndexed(&state, 2, func(i int) {
				ui.Text([]string{"First", "Second"}[i]).Style(s.Height(HeightRow), s.Padding(0, 8))
			}).Style(s.Height(HeightRow * 2))
		})
	}, 320, 120)
	tt.Frame()
	row, ok := tt.Find("Second")
	if !ok {
		t.Fatal("the selected row is missing")
	}
	img := tt.Image()
	got := img.RGBAAt(int(row.X)+1, int(row.Y+row.H/2))
	want := Colors(Theme(false)).Faint
	if got.R < want.R-2 || got.R > want.R+2 || got.G < want.G-2 || got.G > want.G+2 || got.B < want.B-2 || got.B > want.B+2 {
		t.Fatalf("marker pixel = %v, want the unfocused marker %v", got, want)
	}
}
