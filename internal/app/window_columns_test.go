package app

import (
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSideColumnsGiveWayBeforeThePage(t *testing.T) {
	for _, c := range []struct{ window, left, right, wantLeft, wantRight float32 }{
		{1280, 220, 280, 220, 280}, // room for all three
		{1524, 520, 520, 520, 520}, // exactly enough
		{1523, 520, 520, 519, 519}, // a point short, taken in whole points
		{960, 520, 520, 220, 255},  // the smallest window, both at their widest
		{960, 520, 0, 478, 0},      // the other one away
		{884, 520, 520, 180, 220},  // both at their minimum, the page at 480
		{860, 520, 520, 180, 220},  // only now the page is under 480
	} {
		left, right := fitColumns(c.window, c.left, c.right)
		if left != c.wantLeft || right != c.wantRight {
			t.Errorf("%v wide, %v and %v given: %v and %v, want %v and %v", c.window, c.left, c.right, left, right, c.wantLeft, c.wantRight)
		}
	}
}

func TestDraggingAColumnPastHalfItsMinimumShutsIt(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	a.rightSidebar.open = true
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	drag := func(from float32, to ...float32) {
		t.Helper()
		tt.Press(ui.Point{X: from, Y: 400}, 0)
		for _, x := range to {
			tt.MoveTo(ui.Point{X: x, Y: 400})
			tt.Frame()
		}
	}
	drop := func(x float32) {
		tt.Release(ui.Point{X: x, Y: 400})
		tt.Frame()
		tt.Frame()
	}
	shown := func(label string) bool { _, ok := tt.Find(label); return ok }

	// Under the minimum it holds; past half of it, it goes at once.
	drag(221, 120)
	if !shown(locales.SidebarShows()) {
		t.Fatal("the sidebar went before half its minimum")
	}
	tt.MoveTo(ui.Point{X: 80, Y: 400})
	tt.Frame()
	if shown(locales.SidebarShows()) {
		t.Fatal("the sidebar is still there past half its minimum")
	}
	// The same drag brings it back.
	tt.MoveTo(ui.Point{X: 261, Y: 400})
	tt.Frame()
	drop(261)
	if !a.sidebarShown() || a.sidebarWidth != 260 {
		t.Fatalf("back in one drag: shown %v, %v wide", a.sidebarShown(), a.sidebarWidth)
	}
	// Let go, it stays away and keeps its width for the title bar's button.
	drag(261, 40)
	drop(40)
	if a.sidebarShown() || a.sidebarWidth != 260 {
		t.Fatalf("shut: shown %v, %v wide", a.sidebarShown(), a.sidebarWidth)
	}
	// Its handle waits at the window's edge.
	drag(3, 243)
	drop(243)
	if !a.sidebarShown() || a.sidebarWidth != 240 {
		t.Fatalf("pulled out again: shown %v, %v wide", a.sidebarShown(), a.sidebarWidth)
	}

	right := a.rightSidebar.width
	drag(1440-right-1, 1400)
	drop(1400)
	if a.rightSidebar.open || a.rightSidebar.width != right {
		t.Fatalf("right column shut: open %v, %v wide, want %v", a.rightSidebar.open, a.rightSidebar.width, right)
	}
}

func TestSettingsLeavesTheSidebarAsItWas(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	a.rightSidebar.open = true
	tt := newTester(t, a.view, 1280, 800)
	for _, hidden := range []bool{false, true} {
		a.workbench.sidebarHidden = hidden
		a.openSettings(0)
		tt.Frame()
		tt.Frame()
		if a.page != pageSettings || a.sidebarShown() == hidden {
			t.Fatalf("page %v, hidden %v: the sidebar is shown=%v", a.page, hidden, a.sidebarShown())
		}
	}
	if a.rightSidebarShown() {
		t.Fatal("Settings has the request's own column")
	}
}

func TestRuleEditorTakesThePageWhereTheListHasNoRoom(t *testing.T) {
	a := workspaceApp()
	a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "example.com"}}
	a.openRules()
	tt := newTester(t, a.view, 960, 640)
	tt.Frame()
	list := func() bool { r, ok := tt.Find(locales.NewRule()); return ok && r.W > 0 }
	if !list() {
		t.Fatal("no list before a rule is open")
	}
	a.editRule(0, a.rules[0])
	step(tt)
	tt.Frame()
	if list() {
		t.Fatal("the list is squeezed beside the editor at 960")
	}
	tt.Resize(1280, 800)
	tt.Frame()
	tt.Frame()
	if !list() {
		t.Fatal("the list is covered at 1280, where both fit")
	}
	tt.Resize(960, 640)
	tt.Frame()
	tt.Frame()
	if err := tt.Click(locales.Close()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !list() {
		t.Fatal("closing the editor did not bring the list back")
	}
}
