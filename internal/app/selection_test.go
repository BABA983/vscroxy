package app

import (
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

// A custom-selected list row must show the 7% ink wash, not the solid Accent
// MyGo paints for its own selection: the row's body text is body-colored and
// disappears over the solid fill in both appearances.
func TestChosenScriptRowUsesSelectionWash(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := NewGallery("tools-scripts")
		a.SetDark(dark)
		tt := ui.NewTester(a.View, 1280, 900)
		tt.SetLocale("en-US")
		tt.Frame()
		a.Close()

		// The row's wash is the accent while the list has the focus; a
		// click on the chosen row is how a reader puts it there.
		if err := tt.Click("onRequest · onResponse"); err != nil {
			t.Fatal(err)
		}
		r, ok := tt.Find("onRequest · onResponse")
		if !ok {
			t.Fatalf("dark=%t: chosen script row missing: %q", dark, tt.Texts())
		}
		p := &uikit.Light
		if dark {
			p = &uikit.Dark
		}
		// The wash is the accent ink at 7% over what the row sits on, which
		// is the list's surface rather than the window's background: the
		// composite can differ by a point a channel, so the count allows
		// that and still rejects the solid accent or the unfocused gray.
		want := p.Accent.Over(p.Background)
		near := func(a, b uint8) bool {
			d := int(a) - int(b)
			return d >= -2 && d <= 2
		}
		img := tt.Image()
		found := 0
		for y := max(img.Bounds().Min.Y, int(r.Y)-14); y < min(img.Bounds().Max.Y, int(r.Y+r.H)+14); y++ {
			for x := max(img.Bounds().Min.X, int(r.X)-24); x < min(img.Bounds().Max.X, int(r.X+r.W)+24); x++ {
				got := img.RGBAAt(x, y)
				if near(got.R, want.R) && near(got.G, want.G) && near(got.B, want.B) {
					found++
				}
			}
		}
		if found < 100 {
			t.Errorf("dark=%t: only %d pixels of the chosen row use the %v wash", dark, found, want)
		}
	}
}
