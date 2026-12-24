package uikit

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A press the system cancels must not leave a time range behind, while a
// normal release still selects one.
func TestActivityCanceledPressKeepsSelection(t *testing.T) {
	selected := ui.NewSignal(ActivityRange{})
	buckets := make([]ActivityBucket, 10)
	for i := range buckets {
		buckets[i][0] = 1
	}
	tt := ui.NewTester(func() {
		ActivityInline(func() []ActivityBucket { return buckets }, selected, "10:30:05", false, func() {})
	}, 600, 120)
	plot, ok := tt.Find("Activity time range")
	if !ok {
		t.Fatal("activity plot missing")
	}
	y := plot.Y + plot.H/2
	tt.Press(ui.Point{X: plot.X + plot.W*0.2, Y: y}, 0)
	tt.MoveTo(ui.Point{X: plot.X + plot.W*0.7, Y: y})
	tt.CancelPress()
	if r := selected.Peek(); r != (ActivityRange{}) {
		t.Fatalf("canceled press left range %+v", r)
	}

	tt.Press(ui.Point{X: plot.X + plot.W*0.2, Y: y}, 0)
	tt.MoveTo(ui.Point{X: plot.X + plot.W*0.7, Y: y})
	tt.Release(ui.Point{X: plot.X + plot.W*0.7, Y: y})
	if r := selected.Peek(); r.To <= r.From {
		t.Fatalf("normal press selected no range: %+v", r)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}

// A bucket with one request beside a busy one still draws a bar a person can
// see, and a chosen window is a face under the bars even where it holds no
// traffic.
func TestActivityStripDrawsReadableBarsAndABand(t *testing.T) {
	buckets := make([]ActivityBucket, 60)
	buckets[10][0] = 1
	buckets[30][0] = 20
	selected := ui.NewSignal(ActivityRange{})
	tt := ui.NewTester(func() {
		ActivityInline(func() []ActivityBucket { return buckets }, selected, "10:30:05", false, func() {})
	}, 600, 120)
	plot, ok := tt.Find("Activity time range")
	if !ok {
		t.Fatal("activity plot missing")
	}
	barHeight := func(im *image.RGBA, bucket int) int {
		x := int(plot.X + plot.W*(float32(bucket)+0.5)/60)
		height := 0
		for y := int(plot.Y+plot.H) - 1; y >= int(plot.Y); y-- {
			p := im.RGBAAt(x, y)
			if p.R >= 0x80 || p.G >= 0x80 || p.B >= 0x80 {
				break
			}
			height++
		}
		return height
	}
	im := tt.Image()
	one, busy := barHeight(im, 10), barHeight(im, 30)
	if one < 4 {
		t.Fatalf("a one-request bucket draws %d px, want a readable bar", one)
	}
	if busy <= one {
		t.Fatalf("a busy bucket draws %d px, no taller than a single request's %d", busy, one)
	}
	// Choose an empty stretch and look at its face.
	y := plot.Y + plot.H/2
	tt.Press(ui.Point{X: plot.X + plot.W*40/60, Y: y}, 0)
	tt.MoveTo(ui.Point{X: plot.X + plot.W*50/60, Y: y})
	tt.Release(ui.Point{X: plot.X + plot.W*50/60, Y: y})
	tt.Frame()
	im = tt.Image()
	band := im.RGBAAt(int(plot.X+plot.W*45/60), int(plot.Y+plot.H/2))
	canvas := im.RGBAAt(int(plot.X+plot.W*5/60), int(plot.Y+plot.H/2))
	if canvas.R-band.R < 15 {
		t.Fatalf("the chosen window's face is %v on a canvas of %v, too close to see", band, canvas)
	}
}

// The pane's menu and its extra tab are drawn, not empty strips: ButtonBase
// has no look of its own, so both have to draw their icon or label.
func TestPaneMenusDrawTheirWords(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			MoreMenu("Inspector options", func(*ui.Menu) {})
			TabMenu("More", "Pane options", func(*ui.Menu) {})
		})
	}, 300, 60)
	tt.Frame()
	more, ok := tt.Find("Inspector options")
	if !ok {
		t.Fatalf("the menu has no box: %q", tt.Texts())
	}
	// At rest a row menu has no face, so its corner is the window's
	// background; any ink inside the box is what it draws.
	if ink := inkWithin(tt.Image(), more); ink < 10 {
		t.Fatalf("the menu draws %d ink pixels in its box, want its icon", ink)
	}
	if _, ok := tt.Find("More"); !ok {
		t.Fatalf("the tab has no label: %q", tt.Texts())
	}
}

// inkWithin counts the pixels in r that differ from r's top-left corner.
func inkWithin(im *image.RGBA, r ui.Rect) int {
	face := im.RGBAAt(int(r.X), int(r.Y))
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	ink := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := im.RGBAAt(x, y)
			if diff(p.R, face.R)+diff(p.G, face.G)+diff(p.B, face.B) > 60 {
				ink++
			}
		}
	}
	return ink
}
