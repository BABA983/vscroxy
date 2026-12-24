package uikit

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// The keyboard focus shows on every control, and only in the control's own
// box: a line outside it is cut by the first scroll or clip with no room.
func TestFocusStaysInsideItsControl(t *testing.T) {
	yes, no := ui.NewSignal(true), ui.NewSignal(false)
	word, picked := ui.NewSignal("a"), ui.NewSignal(1)
	number := ui.NewSignal(8.0)
	choices := []string{"a", "b"}
	controls := map[string]func(){
		"input":         func() { Input(word) },
		"invalid input": func() { InputState(word, true) },
		"search":        func() { SearchField(word, "Search", "") },
		"find":          func() { FindField(word, "Find", "") },
		"number":        func() { NumberField(ui.NewSignal("8"), number, 1, 9, 1, "s", "Number", "", nil) },
		"combobox":      func() { Combobox(word, choices) },
		"select":        func() { Select(word, choices) },
		"text area":     func() { TextArea(word, "Area").Style(style.Width(160), style.Height(60)) },
		"code": func() {
			CodeFrame(func() { editor.View(&editor.State{}).Style(style.Grow(1)) }).Style(style.Width(160), style.Height(60))
		},
		"primary":          func() { PrimaryButton("Send") },
		"destructive":      func() { DestructiveButton("Delete") },
		"secondary":        func() { SecondaryButton("Cancel") },
		"compact":          func() { CompactButton("Copy") },
		"link":             func() { LinkButton("Add") },
		"toolbar":          func() { ToolbarButton("Tool", "", false) },
		"filter chip":      func() { FilterChip("JSON", yes) },
		"tab menu":         func() { TabMenu("More", "More", func(*ui.Menu) {}) },
		"checkbox on":      func() { Checkbox(yes, "Sync") },
		"checkbox off":     func() { Checkbox(no, "Sync") },
		"outline checkbox": func() { OutlineCheckbox(yes, "") },
		"radio on":         func() { RadioGroup(func() { Radio(picked, 1, "One") }) },
		"radio off":        func() { RadioGroup(func() { Radio(picked, 2, "Two") }) },
		"switch on":        func() { Switch(yes).Label("On") },
		"switch off":       func() { Switch(no).Label("Off") },
	}
	for name, build := range controls {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%t", name, dark), func(t *testing.T) {
				theme := Theme(dark)
				tt := ui.NewTester(func() {
					ui.Current().SetTheme(theme)
					ui.Column().Style(style.Padding(20), style.Align(style.Start), style.Background(theme.Background)).Children(func() {
						ui.Box().Role(ui.RoleGroup).Label("control box").Children(build)
					})
				}, 300, 140)
				defer tt.Close()
				settle := func() *image.RGBA {
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
					return tt.Image()
				}
				rest := settle()
				tt.Key(0, ui.KeyTab)
				focused := settle()
				box, ok := tt.AccessNamed("control box")
				if !ok {
					t.Fatal("the control is missing")
				}
				own := image.Rect(int(box.Bounds.X), int(box.Bounds.Y), int(box.Bounds.X+box.Bounds.W+0.99), int(box.Bounds.Y+box.Bounds.H+0.99))
				// A focused button also shows its tip, four points away.
				near := own.Inset(-3)
				inside := 0
				for y := near.Min.Y; y < near.Max.Y; y++ {
					for x := near.Min.X; x < near.Max.X; x++ {
						if rest.RGBAAt(x, y) == focused.RGBAAt(x, y) {
							continue
						}
						if !(image.Point{X: x, Y: y}).In(own) {
							t.Fatalf("the focus paints (%d, %d), outside the control's box %v", x, y, own)
						}
						inside++
					}
				}
				// More than a caret: 1.5 points wide and a line high.
				if inside < 40 {
					t.Fatalf("the focus changes %d pixels, so it does not show", inside)
				}
			})
		}
	}
}
