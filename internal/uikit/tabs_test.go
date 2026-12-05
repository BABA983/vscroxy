package uikit

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Tabs use the row's control height and a 5% ink wash under the chosen word;
// SubTabs keep their smaller, underlined word row.
func TestTabsUsePaneHeightAndWash(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		t.Run(tc.name, func(t *testing.T) {
			theme := Theme(tc.dark)
			p := Colors(theme)
			selected := 0
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(theme)
				ui.Column(c).Fill().Background(theme.Background).Gap(4).Children(func() {
					Tabs(c, &selected, "Pane", "Params", "Headers")
					SubTabs(c, &selected, "Response", "Body", "Cookies")
				})
			}, 320, 120)
			tt.Frame()
			for _, tc := range []struct {
				name string
				want float32
			}{
				{"Pane: Params", HeightRow},
				{"Response: Body", HeightControlSmall},
			} {
				a, ok := tt.Access(tc.name)
				if !ok {
					t.Fatalf("%s is missing", tc.name)
				}
				if a.Bounds.H != tc.want {
					t.Errorf("%s height = %.0f, want %.0f", tc.name, a.Bounds.H, tc.want)
				}
			}
			img := tt.Image()
			sample := func(name string) ui.Color {
				t.Helper()
				a, ok := tt.Access(name)
				if !ok {
					t.Fatalf("%s is missing", name)
				}
				got := img.RGBAAt(int(a.Bounds.X+3), int(a.Bounds.Y+a.Bounds.H/2))
				return ui.RGB(got.R, got.G, got.B)
			}
			same := func(got, want ui.Color) bool {
				return math.Abs(float64(int(got.R)-int(want.R))) <= 2 &&
					math.Abs(float64(int(got.G)-int(want.G))) <= 2 &&
					math.Abs(float64(int(got.B)-int(want.B))) <= 2
			}
			if got, want := sample("Pane: Params"), p.Foreground.Alpha(0.05).Over(theme.Background); !same(got, want) {
				t.Errorf("chosen tab face = %v, want %v", got, want)
			}
			if got, want := sample("Pane: Headers"), theme.Background; !same(got, want) {
				t.Errorf("resting tab face = %v, want %v", got, want)
			}
		})
	}
}

// The trailing fade marks a tab row the strip cuts off. A row whose last tab
// ends inside the strip keeps its colour: the fade over a whole row tinted the
// last letter of a tab that was never cut, which reads as a clipped label.
func TestTabStripFadesOnlyCutOffRows(t *testing.T) {
	theme := Theme(false)
	surface := Colors(theme).Background
	ink := ui.RGB(200, 30, 30)
	render := func(content float32) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Column(c).Fill().Background(surface).Children(func() {
				tabStripOn(c, surface, func() {
					ui.Box(c).Width(content).Height(20).Background(ink)
				}).Width(200).Height(20)
			})
		}, 240, 24)
		tt.Frame()
		return tt
	}
	pixel := func(tt *ui.Tester, x int) ui.Color {
		got := tt.Image().RGBAAt(x, 10)
		return ui.RGB(got.R, got.G, got.B)
	}
	distance := func(a, b ui.Color) float64 {
		dr, dg, db := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
		return dr*dr + dg*dg + db*db
	}
	near := func(got, want ui.Color) bool { return distance(got, want) <= 12 }
	closer := func(got, a, b ui.Color) bool { return distance(got, a) < distance(got, b) }
	// Ten points of the strip are spare: the row's own colour reaches the
	// edge, under where an unconditional fade would have washed it out.
	fits := render(190)
	if got, want := pixel(fits, 188), ink; !near(got, want) {
		t.Errorf("a row that fits shows %v at its end, want its own %v", got, want)
	}
	// A row 60 points wider than the strip is cut: its end fades into the
	// surface behind it, and the part before the fade keeps its colour.
	cut := render(260)
	if got := pixel(cut, 199); !closer(got, surface, ink) {
		t.Errorf("a cut row shows %v at the strip's edge, want it nearer the surface %v than the row %v", got, surface, ink)
	}
	if got := pixel(cut, 170); !near(got, ink) {
		t.Errorf("a cut row shows %v before the fade, want its own %v", got, ink)
	}
}
