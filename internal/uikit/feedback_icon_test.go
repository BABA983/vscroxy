package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A sentence that wraps keeps its icon on the first line, not between lines.
func TestFirstLineIconStaysOnTheFirstLine(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(Theme(false))
		ui.Row().Style(s.Width(200), s.Align(s.Start)).Children(func() {
			FirstLineIcon(errorIcon, IconLarge, TextBody, LineBody).Style(s.TextColor(P.Danger))
			Body("A sentence long enough to wrap onto three or more lines in a narrow row").Style(s.Grow(1), s.MinWidth(0))
		})
	}, 200, 120)
	tt.Frame()
	im, first, last := tt.Image(), -1, -1
	for y := range im.Bounds().Dy() {
		for x := range IconLarge {
			if c := im.RGBAAt(x, y); int(c.R) > int(c.G)+60 {
				if first < 0 {
					first = y
				}
				last = y
			}
		}
	}
	if first < 0 || last >= 20 {
		t.Fatalf("the icon covers rows %d to %d, want it inside the first 20-point line", first, last)
	}
}
