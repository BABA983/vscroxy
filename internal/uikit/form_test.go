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

// FormRowTall draws its error once, under the control: the error is the
// control's message for assistive technology, not a second line of text. It
// follows the error as it comes and goes.
func TestFormRowTallDrawsItsErrorOnce(t *testing.T) {
	const message = "Syntax error on line 3."
	value := ui.NewSignal("{")
	errText := ui.NewSignal(message)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		FormRowTall("Script", "", errText, func() ui.Element {
			return TextArea(value, "Script").Element
		})
	}, 480, 200)
	tt.Frame()
	drawn := func() int {
		n := 0
		for _, s := range tt.Texts() {
			if s == message {
				n++
			}
		}
		return n
	}
	if n := drawn(); n != 1 {
		t.Fatalf("the error is drawn %d times, want once; texts=%q", n, tt.Texts())
	}
	if a, ok := tt.AccessByRole(ui.RoleTextField, "Script"); !ok || !a.Invalid {
		t.Fatalf("the control is not invalid: %+v", a)
	}
	errText.Set("")
	tt.Frame()
	if n := drawn(); n != 0 {
		t.Fatalf("a cleared error is still drawn %d times", n)
	}
	if a, ok := tt.AccessByRole(ui.RoleTextField, "Script"); !ok || a.Invalid {
		t.Fatalf("the control stays invalid without an error: %+v", a)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
