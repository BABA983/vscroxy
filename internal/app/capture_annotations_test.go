package app

import (
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/control"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestAnnotationReadersFollowOnlyTheirRow(t *testing.T) {
	a := workspaceApp()
	var reads [2]int
	first := newTester(t, func() {
		for i := range reads {
			row := a.observeCaptureRow(&a.flows[i])
			ui.Watch(func() captureRowState {
				reads[i]++
				return row.Get()
			}, func(s, _ captureRowState) {
				if s.pinned && (a.tally.pinned != 1 || a.visible[0] != i || s.note != "复查" || s.color != "Red") {
					t.Error("observer saw a partial annotation")
				}
			})
		}
	}, 400, 200)
	second := newTester(t, func() { a.captureMarkButtons(2) }, 400, 200)
	first.Frame()
	second.Frame()
	reads = [2]int{}
	a.columnRead.dirty = false
	cmd := control.Command{Action: "flows.annotate", Params: []byte(`{"id":2,"confirm":true,"pinned":true,"note":" 复查 ","color":"Red"}`)}
	memory := a.tally.memory
	for range 2 {
		if _, err := a.controlCapture(cmd); err != nil {
			t.Fatal(err)
		}
		first.Frame()
		second.Frame()
	}
	if reads != [2]int{0, 1} || a.columnRead.dirty || a.tally.memory-memory != int64(len("Red复查")) {
		t.Fatalf("reads=%v, full filter=%t, memory delta=%d", reads, a.columnRead.dirty, a.tally.memory-memory)
	}
	if _, ok := second.Find(locales.EditCaptureNote()); !ok {
		t.Fatal("inspector did not see the note")
	}
	first.Close()
	if err := second.Click(locales.Unpin()); err != nil {
		t.Fatal(err)
	}
	if a.flows[1].pinned || len(a.mountedRows) != 1 {
		t.Fatal("closing a sibling window lost the remaining subscription")
	}
	second.Close()
	if len(a.mountedRows) != 0 {
		t.Fatal("last window left mounted rows behind")
	}
}

func TestAnnotationInspectorSwitchesBetweenEqualRows(t *testing.T) {
	a := workspaceApp()
	id := ui.NewSignal(1)
	tt := newTester(t, func() { ui.DynamicOn(id.Get, a.captureMarkButtons) }, 400, 200)
	tt.Frame()
	id.Set(2)
	tt.Frame()
	if a.mountedRows[1] != nil || a.mountedRows[2] == nil {
		t.Fatal("equal initial marks retained the previous subscription")
	}
	a.togglePin(a.flows[0])
	tt.Frame()
	if err := tt.Click(locales.PinToTheTop()); err != nil {
		t.Fatal(err)
	}
	if !a.flows[0].pinned || !a.flows[1].pinned {
		t.Fatal("inspector edited the wrong row")
	}
}

func TestAnnotationOrderUsesEachGroupsOwnMembership(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 0, "pinned", "")
	groupFilter(a, 1, "errors", "")
	a.picked, a.pickedID = 0, 2
	a.togglePinFlows([]flow{a.flows[0], a.flows[2], a.flows[2]})
	if got := groupIDs(a, 0); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("pinned group: %v", got)
	}
	if got := groupIDs(a, 1); !slices.Equal(got, []int{3, 2}) || a.pickedID != 2 || a.picked != 1 {
		t.Fatalf("errors group: %v, selection %d at %d", got, a.pickedID, a.picked)
	}
	a.togglePin(a.flows[2])
	if got := groupIDs(a, 0); !slices.Equal(got, []int{1}) {
		t.Fatalf("unpin left rows %v", got)
	}
}

func TestAnnotationOutsideTimeBrushStillUpdatesOtherGroup(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 0, "pinned", "")
	groupFilter(a, 1, "all", "")
	a.activity = activityRange{from: a.flows[0].at.Add(1), to: a.flows[0].at.Add(2)}
	a.applyFilter()
	a.togglePin(a.flows[3])
	if len(a.visible) != 0 || !slices.Equal(a.activityRows, []int{3, 0, 1, 2}) {
		t.Fatalf("time brush: visible=%v context=%v", a.visible, a.activityRows)
	}
	if got := groupIDs(a, 0); !slices.Equal(got, []int{4}) {
		t.Fatalf("pinned group after time brush: %v", got)
	}
}

func TestAnnotationTargetsSurviveEvictionButNotSessionReplacement(t *testing.T) {
	a := benchApp(6)
	a.togglePin(a.flows[1])
	a.openMarkFlows([]flow{a.flows[0], a.flows[1], a.flows[5]})
	a.flowLimit = 3
	a.trimFlows()
	a.markNote = "kept"
	a.saveMark()
	if len(a.flows) != 3 || a.flows[0].id != 2 || a.flows[0].note != "kept" || a.flows[1].note != "" || a.flows[2].note != "kept" {
		t.Fatal("note did not follow the retained identities")
	}
	old := a.flows[0]
	a.openMark(old)
	a.replaceSession(slices.Clone(a.flows), nil)
	a.togglePin(old)
	a.markNote = "stale"
	a.saveMark()
	if a.markOpen || !a.flows[0].pinned || a.flows[0].note != "kept" {
		t.Fatal("a previous session edited a reused ID and debug key")
	}
}

func TestAnnotationFiltersAndCommentSort(t *testing.T) {
	a := workspaceApp()
	a.filterTriage.Color, a.filterTriage.Note = "Marked", "review"
	a.applyFilter()
	a.markFlows(a.flows, "Blue")
	if len(a.visible) != 0 {
		t.Fatal("color bypassed the note condition")
	}
	a.openMark(a.flows[1])
	a.markNote = "Review"
	a.saveMark()
	if !slices.Equal(a.visible, []int{1}) {
		t.Fatalf("note did not enter view: %v", a.visible)
	}
	a.markFlows(a.flows, "")
	if len(a.visible) != 0 {
		t.Fatal("clearing color left a nonmatching row")
	}
	a.filterTriage.Color, a.filterTriage.Note = "", ""
	a.sort.Column = "comment"
	a.applyFilter()
	a.openMark(a.flows[0])
	a.markNote = "Zebra"
	a.saveMark()
	if !slices.Equal(a.visible, []int{1, 0}) {
		t.Fatalf("comment order: %v", a.visible)
	}
}
