package uikit

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A menu row highlights with the menu's 7% ink wash and normal text, never the
// primary ink: a filled row would read as a pressed button. The shortcut's
// muted ink stays readable on that wash.
func TestMenuRowsUseTheWashNotThePrimaryInk(t *testing.T) {
	line := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	lum := func(c style.Color) float64 { return 0.2126*line(c.R) + 0.7152*line(c.G) + 0.0722*line(c.B) }
	ratio := func(a, b style.Color) float64 {
		lo, hi := lum(a), lum(b)
		return (max(lo, hi) + 0.05) / (min(lo, hi) + 0.05)
	}
	for _, dark := range []bool{false, true} {
		th := Theme(dark)
		p := Colors(th)
		wash := p.Accent.Over(p.Background)
		if got := ratio(th.TextMuted, wash); got < 4.5 {
			t.Errorf("dark=%t: the shortcut on the wash reads %.2f:1, want at least 4.5:1", dark, got)
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(th)
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.Background), style.Padding(20)).Children(func() {
				b := ui.ButtonBase().Label("Choose").Style(style.Padding(6, 10))
				PopoverMenuButton(b, func(m *ui.Menu) {
					m.Item("Copy").Shortcut(ui.Cmd, ui.KeyC)
					m.Item("Delete")
				})
				b.Children(func() { ui.Text("Choose") })
			})
		}, 360, 240)
		tt.Frame()
		if err := tt.Click("Choose"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		item, ok := tt.Find("Copy")
		if !ok {
			t.Fatalf("dark=%t: the menu's first item is not drawn: %v", dark, tt.Menu())
		}
		tt.MoveTo(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
		tt.Frame()
		item, _ = tt.Find("Copy")
		// A point in the row between the label and its shortcut, clear of
		// both: the row's fill, not a glyph.
		got := tt.Image().RGBAAt(int(item.X)+100, int(item.Y+item.H/2))
		if math.Abs(float64(got.R)-float64(wash.R)) > 2 || math.Abs(float64(got.G)-float64(wash.G)) > 2 || math.Abs(float64(got.B)-float64(wash.B)) > 2 {
			t.Errorf("dark=%t: the highlighted row is (%d, %d, %d), want the wash %v", dark, got.R, got.G, got.B, wash)
		}
		if got.R == p.Primary.R && got.G == p.Primary.G && got.B == p.Primary.B {
			t.Errorf("dark=%t: the highlighted row is the primary ink", dark)
		}
	}
}

// A drawn menu item's tip is a tip like the kit's others: the canvas under the
// ink, not the theme turned over, so the one it explains shows in the same face
// as the tips beside it.
func TestDisabledMenuItemTipIsTheCanvas(t *testing.T) {
	for _, dark := range []bool{false, true} {
		th := Theme(dark)
		p := Colors(th)
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(th)
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.Background), style.Padding(20)).Children(func() {
				b := ui.ButtonBase().Label("Choose").Style(style.Padding(6, 10))
				PopoverMenuButton(b, func(m *ui.Menu) {
					m.Item("Run").Disabled(true).Tooltip("Only subscriptions refresh")
				})
				b.Children(func() { ui.Text("Choose") })
			})
		}, 360, 240)
		tt.Frame()
		if err := tt.Click("Choose"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		item, ok := tt.Find("Run")
		if !ok {
			t.Fatalf("dark=%t: the menu's item is not drawn: %v", dark, tt.Menu())
		}
		tt.MoveTo(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
		tt.Advance(700 * time.Millisecond)
		tt.Frame()
		tip, ok := tt.Find("Only subscriptions refresh")
		if !ok {
			t.Fatalf("dark=%t: the disabled item has no tip: %v", dark, tt.Texts())
		}
		// The tip's face, to the left of its words and clear of its edge.
		got := tt.Image().RGBAAt(int(tip.X)-4, int(tip.Y+tip.H/2))
		if math.Abs(float64(got.R)-float64(p.Background.R)) > 2 || math.Abs(float64(got.G)-float64(p.Background.G)) > 2 || math.Abs(float64(got.B)-float64(p.Background.B)) > 2 {
			t.Errorf("dark=%t: the tip is (%d, %d, %d), want the canvas %v", dark, got.R, got.G, got.B, p.Background)
		}
	}
}
