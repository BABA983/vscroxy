package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DataList owns the list theme and the row marker: a selected row draws the
// marker at its leading edge without the caller doing either.
func TestDataListDrawsTheSelectionMarker(t *testing.T) {
	selected := ui.NewSignal(1)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(P.Background)).Children(func() {
			DataListIndexed(2, func(i int) {
				ui.Text([]string{"First", "Second"}[i]).Style(s.Height(HeightRow), s.Padding(0, 8))
			}).Select(selected).Style(s.Height(HeightRow * 2))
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
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}
