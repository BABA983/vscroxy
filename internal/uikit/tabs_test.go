package uikit

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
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
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Background), s.Gap(4)).Children(func() {
					Tabs(&selected, "Pane", "Params", "Headers")
					SubTabs(&selected, "Response", "Body", "Cookies")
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
			sample := func(name string) s.Color {
				t.Helper()
				a, ok := tt.Access(name)
				if !ok {
					t.Fatalf("%s is missing", name)
				}
				got := img.RGBAAt(int(a.Bounds.X+3), int(a.Bounds.Y+a.Bounds.H/2))
				return s.RGB(got.R, got.G, got.B)
			}
			same := func(got, want s.Color) bool {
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
	ink := s.RGB(200, 30, 30)
	render := func(content float32) *ui.Tester {
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(theme)
			// TODO(mygo 1.0): .Background(surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(surface)).Children(func() {
				tabStripOn(surface, func() {
					ui.Box().Style(s.Width(content), s.Height(20), s.Background(ink))
				}).Style(s.Width(200), s.Height(20))
			})
		}, 240, 24)
		tt.Frame()
		return tt
	}
	pixel := func(tt *ui.Tester, x int) s.Color {
		got := tt.Image().RGBAAt(x, 10)
		return s.RGB(got.R, got.G, got.B)
	}
	distance := func(a, b s.Color) float64 {
		dr, dg, db := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
		return dr*dr + dg*dg + db*db
	}
	near := func(got, want s.Color) bool { return distance(got, want) <= 12 }
	closer := func(got, a, b s.Color) bool { return distance(got, a) < distance(got, b) }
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
