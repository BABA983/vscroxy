package uikit

import (
	"fmt"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The list of open tabs shows its count beside the chevron, and it steps
// aside while the fixed Live tab is all there is to list.
func TestTabStripOverflowShowsItsCount(t *testing.T) {
	strip := func(tabs []DocumentTab) *ui.Tester {
		tt := ui.NewTester(func() {
			DocumentTabs(DocumentTabsOptions{Tabs: func() []DocumentTab { return tabs }, OnOverflow: func(ui.Element) {}})
		}, 400, 32)
		tt.Frame()
		return tt
	}
	live := strip([]DocumentTab{{Title: "Live", Fixed: true}})
	if _, ok := live.Find("All open tabs (1)"); ok {
		t.Fatalf("the overflow button lists only Live: %q", live.Texts())
	}
	open := strip([]DocumentTab{{Title: "Live", Fixed: true}, {Title: "Request", Closable: true}})
	if _, ok := open.Find("All open tabs (2)"); !ok {
		t.Fatalf("the overflow button has no count in its tip: %q", open.Texts())
	}
	found := false
	for _, text := range open.Texts() {
		found = found || text == "2"
	}
	if !found {
		t.Fatalf("the overflow button does not draw its count: %q", open.Texts())
	}
}

// Dragging a tab to the right half of another moves it after that tab; Live
// is fixed and cannot be dragged, and its place stays first.
func TestTabStripDragReordersWithoutMovingLive(t *testing.T) {
	tabs := []DocumentTab{
		{Title: "Live", Fixed: true},
		{Title: "A"},
		{Title: "B"},
		{Title: "C"},
	}
	tt := ui.NewTester(func() {
		DocumentTabs(DocumentTabsOptions{Tabs: func() []DocumentTab { return tabs }, OnMove: func(from, to int) {
			if from < 0 || from >= len(tabs) || to < 1 || to >= len(tabs) {
				t.Fatalf("move %d -> %d out of range", from, to)
			}
			moved := tabs[from]
			tabs = slices.Delete(slices.Clone(tabs), from, from+1)
			tabs = slices.Insert(tabs, to, moved)
		}})
	}, 600, 32)
	tt.Frame()
	live, ok := tt.Find("Live")
	if !ok {
		t.Fatal("no Live tab")
	}
	a, _ := tt.Find("A")
	c, _ := tt.Find("C")
	x0, y0 := a.X+a.W/2, a.Y+a.H/2
	x1, y1 := c.X+40, c.Y+c.H/2
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y0 + (y1-y0)*f})
	}
	tt.Frame() // the insertion line shows while the pointer is over C
	tt.Release(ui.Point{X: x1, Y: y1})
	tt.Frame()
	var titles []string
	for _, tab := range tabs {
		titles = append(titles, tab.Title)
	}
	if want := []string{"Live", "B", "C", "A"}; !slices.Equal(titles, want) {
		t.Fatalf("tabs after the drag = %q, want %q", titles, want)
	}
	if again, ok := tt.Find("Live"); !ok || again.X != live.X {
		t.Fatalf("Live moved from %v to %v", live, again)
	}
}

// A tab strip is one row, so a mouse wheel's vertical notch moves it
// sideways rather than doing nothing.
func TestTabStripWheelMovesSideways(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			tabStripOn(s.Color{}, func() {
				for i := range 10 {
					ui.Box().Style(s.Width(100), s.Height(32)).Label(fmt.Sprintf("tab %d", i))
				}
			}).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, 300, 32)
	tt.Frame()
	before, ok := tt.Find("tab 5")
	if !ok {
		t.Fatal("no tab 5")
	}
	tt.MoveTo(ui.Point{X: 150, Y: 16})
	tt.Frame()
	tt.Wheel(ui.Point{X: 150, Y: 16}, 0, 120, false, 0)
	tt.Frame()
	after, ok := tt.Find("tab 5")
	if !ok {
		t.Fatal("no tab 5 after the wheel")
	}
	if got := before.X - after.X; got != 120 {
		t.Fatalf("the wheel moved the strip %.0f, want 120", got)
	}
}

// A tab opened at a cut edge of the strip comes in whole: its feet and outline
// clear the fade that says more tabs follow.
func TestOpenTabClearsTheFade(t *testing.T) {
	const width, clear = 600, 24 + tabFoot // the fade, then a foot
	active := ui.NewSignal(1)
	tt := ui.NewTester(func() {
		DocumentTabs(DocumentTabsOptions{Tabs: func() []DocumentTab {
			tabs := []DocumentTab{{Title: "Live", Fixed: true}}
			for i := 1; i <= 8; i++ {
				open := active.Get() == i
				tabs = append(tabs, DocumentTab{Title: fmt.Sprintf("Request number %d", i), Closable: true, Active: open, Reveal: open})
			}
			return tabs
		}})
	}, width, 36)
	tt.Frame()
	live, _ := tt.Find("Live")
	start := live.X + live.W + 2 - tabFoot // the strip leaves the first tab's foot its room
	for _, i := range []int{1, 5, 7, 8, 6, 3, 2, 1} {
		active.Set(i)
		tt.Frame()
		tt.Frame()
		tab, ok := tt.Find(fmt.Sprintf("Request number %d", i))
		if !ok {
			t.Fatalf("no tab %d", i)
		}
		left, right := tab.X-start, width-tab.X-tab.W
		// At either end of the strip there is no fade, only the foot.
		if i == 1 && left != tabFoot || i == 8 && right != tabFoot {
			t.Errorf("tab %d has %g before it and %g after, want %d at the strip's end", i, left, right, tabFoot)
		}
		if i > 1 && left < clear || i < 8 && right < clear {
			t.Errorf("tab %d has %g before it and %g after, want %d", i, left, right, clear)
		}
	}
}

// A tab is read as one button, so Tab passes its close mark by and Delete
// closes the focused tab instead, leaving the keyboard on the tab that shows
// then. Live is fixed and stays.
func TestTabStripClosesTheFocusedTabFromTheKeyboard(t *testing.T) {
	tabs := ui.NewSignalFunc([]DocumentTab{{Title: "Live", Fixed: true}, {Title: "A", Closable: true}, {Title: "B", Closable: true, Active: true}}, nil)
	tt := ui.NewTester(func() {
		DocumentTabs(DocumentTabsOptions{Tabs: tabs.Get, OnClose: func(i int) {
			left := slices.Delete(slices.Clone(tabs.Peek()), i, i+1)
			left[len(left)-1].Active = true
			tabs.Set(left)
		}})
	}, 600, 32)
	tt.Frame()
	press := func(key ui.Key, focused string, left int) {
		t.Helper()
		tt.Key(0, key)
		tt.Frame()
		if a, ok := tt.AccessNamed(focused); !ok || !a.Focused {
			t.Fatalf("the keyboard is not on %q", focused)
		}
		if n := len(tabs.Peek()); n != left {
			t.Fatalf("%d tabs are open, want %d", n, left)
		}
	}
	press(ui.KeyTab, "Live", 3)
	press(ui.KeyDelete, "Live", 3)
	press(ui.KeyTab, "A", 3)
	press(ui.KeyTab, "B", 3)
	press(ui.KeyDelete, "A", 2)
	press(ui.KeyDelete, "Live", 1)
}
