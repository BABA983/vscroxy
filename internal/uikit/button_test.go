package uikit

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// LinkButton paints its own label: the accessibility name alone left the
// inline action blank.
func TestLinkButtonShowsItsText(t *testing.T) {
	tt := ui.NewTester(func() { LinkButton("Add property") }, 320, 80)
	tt.Frame()
	if !tt.HasText("Add property") {
		t.Fatalf("LinkButton did not draw its label: %q", tt.Texts())
	}
}

// The kit has two control heights: the default for forms, toolbars and
// primary actions, and the small one for inline actions and chips.
func TestControlHeights(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			PrimaryButton("").Label("Primary")
			SecondaryButton("").Label("Secondary")
			ToolbarButton("", "", false).Label("Toolbar")
			ChipButton("", "").Label("Chip")
			CompactButton("").Label("Compact")
			LinkButton("").Label("Link")
			FooterButton("", "", false).Label("Footer")
			IconButton("Icon", "Icon", closeIcon)
		})
	}, 480, 360)
	tt.Frame()
	for _, tc := range []struct {
		label string
		want  float32
	}{
		{"Primary", HeightControl},
		{"Secondary", HeightSecondary},
		{"Toolbar", HeightControl},
		{"Chip", HeightControlSmall},
		{"Compact", HeightControlSmall},
		{"Link", HeightControlSmall},
		{"Footer", HeightControlSmall},
		{"Icon", HeightControl},
	} {
		r, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("%s is missing", tc.label)
		}
		if r.H != tc.want {
			t.Errorf("%s height = %.0f, want %.0f", tc.label, r.H, tc.want)
		}
	}
}

// The primary button is ink, and hover and pressed share one face: the ink
// lifts in Light and lowers in Dark. Disabled keeps the resting face at
// MyGo's half opacity. None of them changes the button's geometry.
func TestPrimaryButtonFaces(t *testing.T) {
	for _, tc := range []struct {
		dark                     bool
		rest, active, foreground s.Color
	}{
		{false, s.Hex("#171917"), s.Hex("#2f312f"), s.Hex("#fafaf8")},
		{true, s.Hex("#eaf3e9"), s.Hex("#d3dbd2"), s.Hex("#0b0d0b")},
	} {
		theme := Theme(tc.dark)
		p := Colors(theme)
		if p.Primary != tc.rest || p.PrimaryHover != tc.active || p.PrimaryPressed != tc.active || p.PrimaryForeground != tc.foreground {
			t.Fatalf("dark=%t: primary palette = %v/%v/%v/%v", tc.dark, p.Primary, p.PrimaryHover, p.PrimaryPressed, p.PrimaryForeground)
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(theme)
			// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Gap(8), s.Background(theme.Background)).Children(func() {
				PrimaryButton("Rest")
				PrimaryButtonState("Hover", ButtonHover)
				PrimaryButtonState("Pressed", ButtonPressed)
				PrimaryButton("Disabled").Disabled(true)
			})
		}, 260, 240)
		tt.Frame()
		image := tt.Image()
		for _, face := range []struct {
			label string
			want  s.Color
		}{
			{"Rest", tc.rest},
			{"Hover", tc.active},
			{"Pressed", tc.active},
			{"Disabled", tc.rest.Alpha(0.5).Over(theme.Background)},
		} {
			button, ok := tt.AccessByRole(ui.RoleButton, face.label)
			if !ok {
				t.Fatalf("dark=%t: %s is missing", tc.dark, face.label)
			}
			r := button.Bounds
			got := image.RGBAAt(int(r.X+6), int(r.Y+r.H/2))
			for _, channel := range []struct {
				name      string
				got, want uint8
			}{
				{"R", got.R, face.want.R}, {"G", got.G, face.want.G}, {"B", got.B, face.want.B},
			} {
				if math.Abs(float64(channel.got)-float64(channel.want)) > 1 {
					t.Errorf("dark=%t: %s %s = %d, want %d", tc.dark, face.label, channel.name, channel.got, channel.want)
				}
			}
		}
	}
}
