package uikit

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A settings row reads left to right: its label holds a fixed column, its
// control sits beside it, and a long hint wraps under the control instead of
// running the width of the page.
func TestSettingsRowKeepsTheLabelColumnAndWrapsTheHint(t *testing.T) {
	hint := strings.TrimSpace(strings.Repeat("A sentence that says what the setting changes. ", 6))
	tt := ui.NewTester(func() {
		SettingsRow("System proxy", func() ui.Element {
			return ui.Row().Style(s.Height(HeightRow)).Children(func() {
				ui.Text("Control")
			})
		}, hint)
	}, 640, 240)
	label, ok := tt.Find("System proxy")
	if !ok {
		t.Fatal("the row's label is missing")
	}
	control, ok := tt.Find("Control")
	if !ok {
		t.Fatal("the row's control is missing")
	}
	text, ok := tt.Find(hint)
	if !ok {
		t.Fatalf("the row's hint is missing; texts=%q", tt.Texts())
	}
	if want := Scaled(112); label.W != want {
		t.Fatalf("label width = %.0f, want %.0f", label.W, want)
	}
	if label.X >= control.X {
		t.Fatalf("label at x=%.0f, control at x=%.0f: the control is not to its right", label.X, control.X)
	}
	if text.Y < control.Y+control.H-1 {
		t.Fatalf("hint at y=%.0f, control ends at %.0f: the hint is not below it", text.Y, control.Y+control.H)
	}
	if text.X < control.X-1 {
		t.Fatalf("hint at x=%.0f, control at x=%.0f: the hint does not start under the control", text.X, control.X)
	}
	if text.W > Scaled(400)+1 {
		t.Fatalf("hint width = %.0f, want at most %.0f", text.W, Scaled(400))
	}
}

// A single-line control's label sits on the control's line, not above it.
func TestSettingsRowCentersTheLabelOnASingleLineControl(t *testing.T) {
	value := ui.NewSignal("")
	tt := ui.NewTester(func() {
		SettingsRow("Port", func() ui.Element {
			return Input(value).Label("Proxy port").Style(s.Width(100))
		}, "")
	}, 640, 120)
	label, ok := tt.Find("Port")
	if !ok {
		t.Fatal("the row's label is missing")
	}
	control, ok := tt.Find("Proxy port")
	if !ok {
		t.Fatal("the row's control is missing")
	}
	dy := (label.Y + label.H/2) - (control.Y + control.H/2)
	if dy < 0 {
		dy = -dy
	}
	if dy > 1 {
		t.Fatalf("label center %.1f, control center %.1f: they differ by %.1f", label.Y+label.H/2, control.Y+control.H/2, dy)
	}
}

// A label wider than the old fixed column takes the width it needs, up to the
// cap, and the group's other labels share its column.
func TestSettingsGroupWidensForALongLabel(t *testing.T) {
	tt := ui.NewTester(func() {
		SettingsGroup("Response", func() {
			SettingsRow("Response information", func() ui.Element {
				return ui.Text("Value")
			}, "")
			SettingsRow("Port", func() ui.Element {
				return ui.Text("80")
			}, "")
		})
	}, 640, 200)
	tt.Frame()
	tt.Frame()
	long, ok := tt.Find("Response information")
	if !ok {
		t.Fatal("the long label is missing")
	}
	if long.W <= Scaled(112) || long.W > Scaled(180)+1 {
		t.Fatalf("long label width = %.0f, want above 112 and at most 180", long.W)
	}
	short, ok := tt.Find("Port")
	if !ok || short.X != long.X {
		t.Fatalf("labels do not share the group column: long %v short %v", long, short)
	}
	value, _ := tt.Find("Value")
	port, _ := tt.Find("80")
	if value.X != port.X || value.X < long.X+long.W {
		t.Fatalf("controls do not line up after the widest label: %v %v, label %v", value, port, long)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// The modified marker belongs to its own row: a card with one modified setting
// must not mark the settings around it.
func TestModifiedMarkerStaysInItsRow(t *testing.T) {
	changed := SettingsCardRowOptions{Modified: func() bool { return true }, ResetMenu: func(*ui.Menu) {}}
	tt := ui.NewTester(func() {
		SettingsCard("", func() {
			SettingsCardRow("Above", "", nil)
			SettingsCardRow("Changed row", "", nil, changed)
			SettingsCardBlock("Changed block", "", nil, changed)
			SettingsCardRow("Below", "", nil)
		})
	}, 400, 4*SettingsRowHeight+40)
	defer tt.Close()
	tt.Frame()
	img := tt.Image()
	// The marker is the only thing drawn between the card's edge and its text.
	marked := func(title string) bool {
		label, ok := tt.Find(title)
		if !ok {
			t.Fatalf("%q is missing; texts=%q", title, tt.Texts())
		}
		y := int(label.Y + label.H/2)
		return img.RGBAAt(2, y) != img.RGBAAt(8, y)
	}
	for title, want := range map[string]bool{"Above": false, "Changed row": true, "Changed block": true, "Below": false} {
		if got := marked(title); got != want {
			t.Errorf("%s: marked = %v, want %v", title, got, want)
		}
	}
}
