package uikit

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

// inkLineCentres returns the vertical centre of every run of ink rows in r,
// top to bottom, taking a row as ink when it differs from r's usual color.
// A text's ink sits high or low in its line box by its glyphs, so tests that
// compare two texts read where the ink is rather than trusting the box.
func inkLineCentres(img *image.RGBA, box ui.Rect) []float64 {
	r := image.Rect(int(box.X), int(box.Y), int(box.X+box.W), int(box.Y+box.H)).Intersect(img.Bounds())
	counts := map[[3]uint8]int{}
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
	var centres []float64
	top := -1
	for y := r.Min.Y; y <= r.Max.Y; y++ {
		ink := false
		if y < r.Max.Y {
			for x := r.Min.X; x < r.Max.X && !ink; x++ {
				c := img.RGBAAt(x, y)
				ink = math.Abs(float64(c.R)-float64(bg[0]))+math.Abs(float64(c.G)-float64(bg[1]))+math.Abs(float64(c.B)-float64(bg[2])) > 30
			}
		}
		switch {
		case ink && top < 0:
			top = y
		case !ink && top >= 0:
			centres = append(centres, float64(top+y-1)/2)
			top = -1
		}
	}
	if len(centres) == 0 {
		return []float64{0}
	}
	return centres
}
