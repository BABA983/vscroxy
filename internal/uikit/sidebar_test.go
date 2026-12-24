package uikit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A Tab into a sidebar list shows where the keyboard is at once, before any
// arrow moves the choice, and the ring moves nothing in the row.
func TestSidebarListRingsItsChosenRowOnTab(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Themed(Theme(false)).Children(func() {
			chosen := ui.NewSignal("b")
			ui.Column().Style(style.Width(200), style.Background(P.Window)).Children(func() {
				PrimaryButton("Before")
				SidebarList("list", "List", chosen, chosen.Set, func() {
					for _, id := range []string{"a", "b", "c"} {
						SidebarItem(id, nil, "Row "+id, func() bool { return chosen.Get() == id }, true)
					}
				})
			})
		})
	}, 200, 200)
	defer tt.Close()
	tt.Frame()
	rest, ok := tt.Find("Row b")
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	// The row's own top edge, above its centered label.
	edge := func() [3]uint8 {
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		c := tt.Image().RGBAAt(100, int(rest.Y+rest.H/2-HeightRow/2))
		return [3]uint8{c.R, c.G, c.B}
	}
	before := edge()
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("List") {
		t.Fatal("Tab did not reach the list")
	}
	ring := Light.Ring
	if got, want := edge(), [3]uint8{ring.R, ring.G, ring.B}; got == before || got != want {
		t.Fatalf("chosen row's edge = %v, want the ring %v (at rest %v)", got, want, before)
	}
	if now, _ := tt.Find("Row b"); now != rest {
		t.Fatalf("the ring moved the label from %v to %v", rest, now)
	}
}
