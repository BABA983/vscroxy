package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCaptureShiftRangeKeepsAnchor(t *testing.T) {
	a := splitTestApp(t)
	a.views.closeGroup(a)
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("api.example.com/login"); err != nil {
		t.Fatal(err)
	}
	check := func(key ui.Key, current int, want ...int) {
		t.Helper()
		tt.Key(ui.Shift, key)
		got := a.chosen.Keys()
		slices.Sort(got)
		if a.pickedID != current || !slices.Equal(got, want) {
			t.Fatalf("picked %d, selected %v; want %d, %v", a.pickedID, got, current, want)
		}
	}
	check(ui.KeyDown, 3, 2, 3)
	check(ui.KeyDown, 4, 2, 3, 4)
	check(ui.KeyUp, 3, 2, 3)
	check(ui.KeyUp, 2, 2)
	check(ui.KeyUp, 1, 1, 2)
	check(ui.KeyDown, 2, 2)
	tt.Key(0, ui.KeyDown)
	check(ui.KeyUp, 2, 2, 3)
	check(ui.KeyUp, 1, 1, 2, 3)
	check(ui.KeyDown, 2, 2, 3)
}

func TestCaptureInspectorReturnsKeysToFilteredGroup(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 1, "host:other.test", "")
	groupFilter(a, 0, "errors", "")
	tt := newTester(t, a.view, 1500, 900)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if a.pickedID != 3 {
		t.Fatalf("picked %d before focus, want 3", a.pickedID)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if !tt.HasText("Back to list") {
		t.Fatal("inspector did not take the content area")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if a.views.focus != 0 || a.pickedID != 3 || !a.views.activeView().list.Focused() {
		t.Fatalf("returned to group %d row %d, list focused: %t", a.views.focus, a.pickedID, a.views.activeView().list.Focused())
	}
	tt.Key(0, ui.KeyUp)
	if a.pickedID != 2 || !slices.Equal(groupChosen(a, 0), []int{2}) {
		t.Fatalf("Up after focus picked %d, selected %v", a.pickedID, groupChosen(a, 0))
	}
}

func TestCaptureInspectorEscapeRevealsCurrentRow(t *testing.T) {
	a := workspaceApp()
	for id := 3; id <= 80; id++ {
		a.flows = append(a.flows, flow{id: id, method: "GET", host: "example.test"})
	}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("Captured requests") || a.pickedID != 2 || !tt.HasText("/login") {
		t.Fatalf("Escape returned to row %d, list focused: %t, row visible: %t", a.pickedID, tt.Focused("Captured requests"), tt.HasText("/login"))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyDown)
	if a.pickedID != 3 {
		t.Fatalf("Down after ordinary Enter/Escape picked %d", a.pickedID)
	}
}
