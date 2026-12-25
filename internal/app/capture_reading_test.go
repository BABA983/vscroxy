package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/egoist/mygo/ui"
)

func TestCaptureReadingMenuTargetsAndCopy(t *testing.T) {
	a := splitTestApp(t)
	a.views.closeGroup(a)
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Shift, ui.KeyDown)
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Capture · 2 selected requests") || !tt.HasText("Advanced replay (2)…") || tt.HasText("Copy URL") {
		t.Fatal("right-click inside the range must offer only selection actions")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Copy (2)"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Copy as Markdown table"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); !strings.Contains(got, "/projects") || !strings.Contains(got, "/login") || strings.Count(got, "\n") != 4 {
		t.Fatal("bulk copy must include the two selected rows only")
	}
	dismissToasts(t, tt)
	if err := tt.RightClick("other.test/health"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	copyURL, copied := tt.Find("Copy URL")
	replay, found := tt.Find("Replay")
	if !tt.HasText("Capture #4 · GET /health") || !copied || !found || copyURL.Y >= replay.Y {
		t.Fatal("right-click outside the range must name the new target and put Copy URL before Replay")
	}
	if err := chooseMenu(tt, "Copy URL"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != "https://other.test/health" || !slices.Equal(a.chosen.Keys(), []int{4}) {
		t.Fatal("Copy URL did not use the right-clicked request")
	}
}

func TestCaptureFollowCountsAllArrivalsAcrossFilters(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	tt := newTester(t, a.view, 1280, 800)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("projects")
	tt.Key(0, ui.KeyEnter)
	a.pending = []capture.Flow{
		{ID: 3, Method: "GET", Host: "example.test", Path: "/projects"},
		{ID: 4, Method: "GET", Host: "example.test", Path: "/hidden"},
	}
	step(tt)
	if !tt.HasText("Follow +2") || a.pickedID != 1 || !slices.Equal(visibleIDs(a), []int{1, 3}) {
		t.Fatalf("picked %d, visible %v, arrivals %d", a.pickedID, visibleIDs(a), a.newRows)
	}
	if err := tt.Click("Follow new requests"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Following") || a.newRows != 0 || a.pickedID != 3 {
		t.Fatal("following must clear the count and choose the newest visible row")
	}
}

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
	a.flows[78].path = "/offscreen"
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
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	a.stepCapture(78 - a.picked)
	step(tt)
	if !a.workbench.focused || a.pickedID != 79 {
		t.Fatal("stepping should leave the inspector focused on request 79")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("Captured requests") || !tt.HasText("example.test/offscreen") {
		t.Fatal("Escape did not reveal the newly selected row in the list")
	}
	tt.Key(0, ui.KeyDown)
	if a.pickedID != 80 {
		t.Fatalf("Down after returning from the inspector picked %d", a.pickedID)
	}
}
