package uikit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// FormRow binds the label, description and error to the control MyGo sees,
// and an invalid input says so to assistive technology.
func TestFormRowBindsDescriptionAndError(t *testing.T) {
	value := ui.NewSignal("70000")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		FormRow("Port", "Blank is automatic; 1024–65535.", "Port must be 1024–65535.", func() {
			InputState(value, true)
		})
	}, 480, 160)
	tt.Frame()
	for _, a := range tt.AccessAll() {
		if a.Name != "Port" || !a.Focusable {
			continue
		}
		if !a.Invalid {
			t.Fatal("the field's control is not invalid")
		}
		if !strings.Contains(a.Description, "1024–65535") || !strings.Contains(a.Description, "must be") {
			t.Fatalf("description = %q, want the hint and the error", a.Description)
		}
		return
	}
	t.Fatal("the field's control is missing")
}

// The groups of one form share a label column: every control starts at the
// same edge whatever the length of its label, a label ends where the longest
// one does, and a hint starts under its control rather than under the labels.
func TestFormGroupsShareTheLabelColumn(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(Theme(false))
		ui.Form(func() {
			FormGroup("Broker", func() {
				FormRow("Port", "Blank is automatic.", "", func() { ui.Text("80") })
			})
			FormGroup("Properties", func() {
				FormRow("Request response information", "", "", func() { ui.Text("Value") })
			})
		})
	}, 640, 240)
	defer tt.Close()
	tt.Frame()
	find := func(text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%q is missing; texts=%q", text, tt.Texts())
		}
		return r
	}
	short, long := find("Port"), find("Request response information")
	port, value, hint := find("80"), find("Value"), find("Blank is automatic.")
	if short.W >= long.W {
		t.Fatalf("labels are %.0f and %.0f wide: the test needs a longer second label", short.W, long.W)
	}
	near := func(what string, got, want float32) {
		t.Helper()
		if d := got - want; d < -1 || d > 1 {
			t.Errorf("%s at %.1f, want %.1f", what, got, want)
		}
	}
	near("short label's end", short.X+short.W, long.X+long.W)
	near("second group's control", value.X, port.X)
	near("hint", hint.X, port.X)
	if port.X < long.X+long.W {
		t.Errorf("control at %.1f covers the label ending at %.1f", port.X, long.X+long.W)
	}
	if hint.Y < port.Y+port.H-1 {
		t.Errorf("hint at y=%.1f, control ends at %.1f: the hint is not below it", hint.Y, port.Y+port.H)
	}
}
