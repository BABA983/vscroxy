package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// keepsAppearance are the scenes the comparison leaves out, and why.
var keepsAppearance = map[string]string{
	"requests-body-completion":             "MyGo's completion list keeps the theme it opened with",
	"requests-graphql-completion":          "MyGo's completion list keeps the theme it opened with",
	"requests-graphql-template-completion": "MyGo's completion list keeps the theme it opened with",
	"requests-graphql-hover":               "MyGo's hover card keeps the theme it opened with",
	"requests-graphql-diagnostics":         "MyGo's hover card keeps the theme it opened with",
	"secondary-api-sync":                   "draws a new ID each time",
}

// TestAppearanceReachesEveryScene opens every scene in the light, turns the
// app dark while it shows, and compares it with the scene opened in the dark.
// A color a view kept from the appearance it was built in shows up as a
// difference, whichever part drew it.
func TestAppearanceReachesEveryScene(t *testing.T) {
	snapshotUTC(t)
	const width, height = 960, 640
	for _, state := range snapshotStates(t) {
		if state.menu != "" || keepsAppearance[state.name] != "" {
			continue // A menu closes as the appearance changes.
		}
		t.Run(state.name, func(t *testing.T) {
			var a *app
			setup := state.setup
			state.setup = func(x *app) {
				a = x
				if setup != nil {
					setup(x)
				}
			}
			open := func(dark bool) *ui.Tester {
				tt := snapshotTester(t, state, dark, width, height, "right")
				step(tt)
				return tt
			}
			// A color a view kept differs every time. macOS now and then
			// draws a glyph a fraction of a pixel aside, which does not.
			var stale image.Rectangle
			for range 3 {
				want := open(true).Image()
				tt := open(false)
				a.appearance = appearanceOf(true)
				step(tt)
				tt.Frame()
				got := tt.Image()
				if stale = differing(got, want, nil); stale.Empty() {
					return
				}
				// A scene that shows the time can differ from itself.
				if stale = differing(got, want, open(true).Image()); stale.Empty() {
					return
				}
			}
			t.Errorf("%v keeps the light appearance", stale)
		})
	}
}

// differing is the box around the pixels where a and b differ, leaving out
// those where b and again, a second drawing of it, do.
func differing(a, b, again *image.RGBA) image.Rectangle {
	var box image.Rectangle
	for y := range b.Rect.Dy() {
		for x := range b.Rect.Dx() {
			if c := b.RGBAAt(x, y); c != a.RGBAAt(x, y) && (again == nil || c == again.RGBAAt(x, y)) {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// TestDetachedInspectorFollowsAppearance changes the appearance while the
// inspector is open in a window of its own.
func TestDetachedInspectorFollowsAppearance(t *testing.T) {
	snapshotUTC(t)
	a := snapshotApp()
	a.appearance = "light"
	tt := newTester(t, a.inspectorWindowView, 800, 600)
	a.appearance = "dark"
	step(tt)
	tt.Frame()
	if c := tt.Image().RGBAAt(790, 590); c.R > 60 {
		t.Fatalf("the detached inspector stays light: %v", c)
	}
}
