package uikit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestActionRowsReserveActions(t *testing.T) {
	path := ui.NewSignal("a")
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(Theme(false))
		InputActionRow(path, func(in *ui.TextInputElement) {
			in.Label("Path")
		}, func() {
			SecondaryButton("File")
			SecondaryButton("Folder").OnClick(func() { path.Set("folder/") })
		})
		TextActionRow(SpaceS, func() ui.Element {
			return BodyStrong(path).Label("Preview")
		}, func() {
			LinkButton("Clear").OnClick(func() { path.Set("") })
		})
	}, 520, 100)
	defer tt.Close()
	find := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.W <= 0 {
			t.Fatalf("missing %s: %v", name, r)
		}
		return r
	}
	tt.Frame()
	field, preview := find("Path"), find("Preview")
	file, folder, clear := find("File"), find("Folder"), find("Clear")
	tt.Resize(240, 100)
	if err := tt.Click("Path"); err != nil {
		t.Fatal(err)
	}
	tt.Type(strings.Repeat("long/", 20))
	tt.Frame()
	if len(path.Peek()) != 101 {
		t.Fatalf("input lost text: %q", path.Peek())
	}
	for name, before := range map[string]ui.Rect{"File": file, "Folder": folder, "Clear": clear} {
		after := find(name)
		if after.W != before.W || after.X != before.X-280 || after.X+after.W > 240 {
			t.Errorf("%s should keep its width and trailing inset: %v -> %v", name, before, after)
		}
	}
	for name, before := range map[string]ui.Rect{"Path": field, "Preview": preview} {
		after := find(name)
		if after.W != before.W-280 || after.H != before.H {
			t.Errorf("%s should shrink without wrapping: %v -> %v", name, before, after)
		}
	}
	for _, action := range []struct{ name, want string }{{"Folder", "folder/"}, {"Clear", ""}} {
		if err := tt.Click(action.name); err != nil || path.Peek() != action.want {
			t.Fatalf("%s: got %q, %v", action.name, path.Peek(), err)
		}
	}
}
