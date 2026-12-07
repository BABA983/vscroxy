package uikit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNumberFieldShowsItsUnit(t *testing.T) {
	text, value := ui.NewSignal("60"), ui.NewSignal(60.0)
	tt := ui.NewTester(func() {
		NumberField(text, value, 0, 65535, 1, "s", "Keep alive", "", nil)
	}, 320, 80)
	tt.Frame()
	if !tt.HasText("s") || !tt.HasText("Keep alive") {
		t.Fatalf("NumberField did not show its value and unit: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestNumberFieldStepsWithArrowKeys(t *testing.T) {
	text, value := ui.NewSignal("5"), ui.NewSignal(5.0)
	changes := 0
	tt := ui.NewTester(func() {
		NumberField(text, value, 1, 6, 2, "hops", "Redirects", "", func() { changes++ })
	}, 320, 80)
	tt.Frame()
	if err := tt.Click("Redirects"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyUp)
	if value.Peek() != 6 || text.Peek() != "6" {
		t.Fatalf("Up on 5 by 2 = %v %q, want 6 at the upper bound", value.Peek(), text.Peek())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	if value.Peek() != 2 || text.Peek() != "2" {
		t.Fatalf("two Downs on 6 by 2 = %v %q, want 2", value.Peek(), text.Peek())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	if value.Peek() != 1 || text.Peek() != "1" {
		t.Fatalf("Down below the lower bound = %v %q, want 1", value.Peek(), text.Peek())
	}
	// 5→6, 6→4, 4→2, 2→1; the last Down at the bound changes nothing.
	if changes != 4 {
		t.Fatalf("changed ran %d times, want 4", changes)
	}
}

func TestNumberFieldKeepsOutOfRangeOut(t *testing.T) {
	text, value := ui.NewSignal("3"), ui.NewSignal(3.0)
	other := ui.NewSignal("")
	tt := ui.NewTester(func() {
		NumberField(text, value, 1, 6, 1, "hops", "Redirects", "", nil)
		Input(other).Label("Other")
	}, 320, 120)
	tt.Frame()
	if err := tt.Click("Redirects"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("9")
	if text.Peek() != "9" {
		t.Fatalf("typed text = %q, want 9", text.Peek())
	}
	if value.Peek() != 3 {
		t.Fatalf("an out-of-range value was applied: %v", value.Peek())
	}
	if info, ok := tt.AccessNamed("Redirects"); !ok || !info.Invalid {
		t.Fatalf("an out-of-range value is not invalid: %+v, shown %t", info, ok)
	} else if info.Description != "1–6" {
		t.Fatalf("the invalid field's tooltip = %q, want its allowed range", info.Description)
	}
	// A valid number typed is applied, and the field keeps what was typed.
	tt.Command("selectAll")
	tt.Type("4")
	if value.Peek() != 4 {
		t.Fatalf("a valid value was not applied: %v", value.Peek())
	}
	// The value set elsewhere shows in the field once it has no focus.
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	value.Set(2)
	tt.Frame()
	if text.Peek() != "2" {
		t.Fatalf("text = %q after the value changed elsewhere, want 2", text.Peek())
	}
}

// Escape puts the saved name back, and the commit that follows writes it:
// Enter and the focus leaving both commit.
func TestNameFieldCommitsAndReverts(t *testing.T) {
	name := ui.NewSignal("Saved")
	var commits []string
	tt := ui.NewTester(func() {
		in := Input(name)
		in.Label("Name")
		Committed(in, func() { commits = append(commits, name.Peek()) })
		Reverted(in.Element, name, "Saved")
	}, 320, 80)
	tt.Frame()
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("Renamed")
	tt.Key(0, ui.KeyEnter)
	if len(commits) != 1 || commits[0] != "Renamed" {
		t.Fatalf("Enter committed %q, want [Renamed]", commits)
	}
	tt.Type(" again")
	tt.Key(0, ui.KeyEscape)
	if name.Peek() != "Saved" {
		t.Fatalf("Escape left %q, want the saved name", name.Peek())
	}
}
