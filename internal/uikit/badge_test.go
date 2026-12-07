package uikit

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The small status badge tints its face with 10% of its signal color; the
// quiet status pill's label stays on one line.
func TestBadgeTint(t *testing.T) {
	theme := Theme(false)
	p := Colors(theme)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Row().Style(s.Gap(8), s.Padding(8)).Children(func() {
			Badge("Error", p.Danger)
			StatusPill("Running", p.Success)
		})
	}, 320, 80)
	tt.Frame()
	image := tt.Image()
	badge, ok := tt.AccessNamed("Error")
	if !ok {
		t.Fatal("the badge is missing")
	}
	got := image.RGBAAt(int(badge.Bounds.X+2), int(badge.Bounds.Y+badge.Bounds.H/2))
	want := p.Danger.Alpha(0.10).Over(theme.Background)
	for _, channel := range []struct {
		name      string
		got, want uint8
	}{
		{"R", got.R, want.R}, {"G", got.G, want.G}, {"B", got.B, want.B},
	} {
		if math.Abs(float64(channel.got)-float64(channel.want)) > 2 {
			t.Errorf("badge %s = %d, want %d", channel.name, channel.got, channel.want)
		}
	}
	pill, ok := tt.AccessNamed("Running")
	if !ok {
		t.Fatal("the status pill is missing")
	}
	// A 12-point line draws 17 points tall once ascent and descent round up;
	// a second line would be more than 30.
	if pill.Bounds.H > 20 {
		t.Errorf("status pill label is %.0f points tall, want one line", pill.Bounds.H)
	}
}

// TestStatusPillCentresItsLabel checks a pill in a taller row: its label's ink
// sits on the row's own centre, not at the top of the pill's box as a text
// given only a height does.
func TestStatusPillCentresItsLabel(t *testing.T) {
	theme := Theme(false)
	p := Colors(theme)
	// The row's 40-point content starts 8 points down, so its centre is 28.
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Row().Style(s.Padding(8), s.Height(56), s.Align(s.Center)).Children(func() {
			StatusPill("Running", p.Success)
		})
	}, 320, 80)
	tt.Frame()
	label, ok := tt.Find("Running")
	if !ok {
		t.Fatal("the status pill is missing")
	}
	ink := inkLineCentres(tt.Image(), label)
	if len(ink) != 1 {
		t.Fatalf("the label drew %d lines of ink, want one", len(ink))
	}
	if d := math.Abs(ink[0] - 28); d > 0.5 {
		t.Errorf("label ink centre %.1f, want the row's centre 28", ink[0])
	}
}
