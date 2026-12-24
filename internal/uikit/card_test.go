package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A property row keeps its control at the row's end while the title has room
// beside it, and puts the control under the title, as wide as the row, when it
// has not. The control stays the same one, so typing survives the change.
func TestPropertyRowStacksWhenNarrow(t *testing.T) {
	width := ui.NewSignal[float32](600)
	value := ui.NewSignal("")
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(Theme(false))
		ui.Column().Style(s.Width(width.Get)).Children(func() {
			PropertyRow(PropertyRowOptions{
				Title: "Response headers", Description: "One per line.", ControlWidth: WidthFieldWide,
				Overridden: func() bool { return true }, OnReset: func() {},
				Control: func() { Input(value).Label("Headers").Style(s.Width(s.Fill)) },
			})
		})
	}, 700, 300)
	defer tt.Close()
	tt.Frame()
	find := func(name string) ui.Rect {
		t.Helper()
		a, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("%q is missing; texts=%q", name, tt.Texts())
		}
		return a.Bounds
	}
	near := func(what string, got, want float32) {
		t.Helper()
		if d := got - want; d < -1 || d > 1 {
			t.Errorf("%s = %.1f, want %.1f", what, got, want)
		}
	}
	title, field := find("Response headers"), find("Headers")
	near("wide: field's end", field.X+field.W, 600)
	near("wide: field's width", field.W, WidthFieldWide)
	if field.Y > title.Y+title.H {
		t.Errorf("wide: field at y=%.1f is under the title ending at %.1f", field.Y, title.Y+title.H)
	}
	tt.Click("Headers")
	tt.Type("a")

	width.Set(300)
	tt.Frame()
	tt.Frame()
	field, reset, hint := find("Headers"), find("Reset"), find("One per line.")
	near("narrow: field's start", field.X, 0)
	near("narrow: Reset's end", reset.X+reset.W, 300)
	if field.W < 200 {
		t.Errorf("narrow: field is %.1f wide, want the row less its Reset", field.W)
	}
	if field.Y < hint.Y+hint.H-1 {
		t.Errorf("narrow: field at y=%.1f, description ends at %.1f: the field is not below it", field.Y, hint.Y+hint.H)
	}
	tt.Type("b")
	if got := value.Peek(); got != "ab" {
		t.Errorf("typed %q across the change, want %q", got, "ab")
	}
}
