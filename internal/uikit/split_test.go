package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSplitDragPublishesOnlyOnRelease(t *testing.T) {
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

// A split inside a pane hears the pointer's moves instead of the split around
// it, whose divider must still go quiet once the pointer is in that pane.
func TestSplitDividerGoesQuietOverANestedSplit(t *testing.T) {
	for _, nestedFirst := range []bool{false, true} {
		outer, inner := ui.NewSignal[float32](200), ui.NewSignal[float32](150)
		nested := func() {
			SplitVertical(inner, func() {}, func() {}).Style(s.Grow(1), s.Width(s.Fill))
		}
		first, second := func() {}, nested
		if nestedFirst {
			first, second = nested, first
		}
		tt := ui.NewTester(func() {
			ui.Themed(Theme(false)).Children(func() {
				ui.Column().Style(s.Width(600), s.Height(400)).Children(func() {
					Split(outer, first, second).Style(s.Width(s.Fill), s.Grow(1))
				})
			})
		}, 600, 400)
		// The line covers the point on each side of the seam; the resting
		// hairline only the one after it.
		at := func(x, y float32) any {
			tt.MoveTo(ui.Point{X: x, Y: y})
			tt.Frame()
			return tt.Image().RGBAAt(199, 50)
		}
		far := float32(400)
		if nestedFirst {
			far = 100
		}
		rest := at(far, 60)
		if lit := at(200, 60); lit == rest {
			t.Fatalf("nestedFirst=%t: the divider does not light under the pointer", nestedFirst)
		}
		if got := at(far, 60); got != rest {
			t.Errorf("nestedFirst=%t: divider = %v over the nested split, want %v", nestedFirst, got, rest)
		}
		tt.Close()
	}
}
