package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSplitPublishesOnlyCompletedDrag(t *testing.T) {
	size := ui.NewSignal[float32](160)
	var first ui.Element
	tt := ui.NewTester(func() {
		SplitVertical(size, func() { first = ui.Box().Style(s.Grow(1)) }, func() {}).Style(s.Height(s.Fill))
	}, 600, 500)
	tt.Frame()
	for _, cancel := range []bool{true, false} {
		tt.Press(ui.Point{X: 90, Y: 160}, 0)
		to := ui.Point{X: 90, Y: 255}
		tt.MoveTo(to)
		tt.Frame()
		if first.Bounds().H != 255 || size.Peek() != 160 {
			t.Fatalf("drag: height %v, saved %v", first.Bounds().H, size.Peek())
		}
		want := float32(255)
		if cancel {
			tt.CancelPress()
			want = 160
		} else {
			tt.Release(to)
		}
		tt.Frame()
		if first.Bounds().H != want || size.Peek() != want {
			t.Fatalf("cancel=%v: height %v, saved %v, want %v", cancel, first.Bounds().H, size.Peek(), want)
		}
	}
}
