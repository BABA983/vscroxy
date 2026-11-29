package gallery

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSSEHeaderInkIsCentred checks the contract StatusPill has: its label is
// centred in the row, so beside the dialog's title its ink shares a vertical
// centre. A text given only a height draws from the top of its box, which is
// how the pill used to sit about 3 points above the title.
func TestSSEHeaderInkIsCentred(t *testing.T) {
	g := New()
	e := g.Entry("sse-session")
	if e == nil {
		t.Fatal("no sse-session plate")
	}
	view, settled, close := plateView(t, e, false)
	defer close()
	width, height := plateSize(e)
	tt := ui.NewTester(view, width, height)
	tt.SetLocale("en-US")
	tt.Frame()
	for !settled() {
		tt.Frame()
	}
	tt.Advance(250e6)
	tt.Frame()
	img := tt.Image()

	pill, ok := tt.Find("Connected")
	if !ok {
		t.Fatal("the status pill is missing")
	}
	pillInk := inkCentre(img, image.Rect(int(pill.X), int(pill.Y), int(pill.X+pill.W), int(pill.Y+pill.H)))
	// The title is the only ink left of the pill in its line: 6 points of gap,
	// then the title's line box.
	titleBand := image.Rect(int(pill.X)-140, int(pill.Y)-4, int(pill.X)-6, int(pill.Y+pill.H)+4)
	titleInk := inkCentre(img, titleBand)
	if pillInk == 0 || titleInk == 0 {
		t.Fatalf("no ink found: title %v, pill %v", titleInk, pillInk)
	}
	if d := absF(titleInk - pillInk); d > 1 {
		t.Errorf("title ink centre %.1f, pill ink centre %.1f: %.1f apart, want within 1", titleInk, pillInk, d)
	}
}

// inkCentre is the vertical centre of the pixels inside r that differ from
// r's most common color, or 0 when r holds no ink.
func inkCentre(img *image.RGBA, r image.Rectangle) float64 {
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return 0
	}
	counts := make(map[[3]uint8]int, 32)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			counts[[3]uint8{c.R, c.G, c.B}]++
		}
	}
	var bg [3]uint8
	most := -1
	for c, n := range counts {
		if n > most {
			bg, most = c, n
		}
	}
	top, bottom := -1, -1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			d := absF(float64(c.R)-float64(bg[0])) + absF(float64(c.G)-float64(bg[1])) + absF(float64(c.B)-float64(bg[2]))
			if d > 30 {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	if top < 0 {
		return 0
	}
	return float64(top+bottom) / 2
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
