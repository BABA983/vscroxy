package app

import (
	"slices"
	"testing"
)

func TestAnnotationBodyPendingAndCachedPins(t *testing.T) {
	a := workspaceApp()
	v := &a.views
	v.init(a, "")
	t.Cleanup(v.stopSearch)
	view := v.activeView()
	view.filter, view.body = "pinned", "projects"
	v.bind(a)
	a.applyFilter()

	// Neither answer is visible until drain, even if the workers finish now.
	order := a.rowOrderVersion
	a.togglePinFlows(a.flows)
	if view.run == nil || len(a.activityRows) != 0 || a.rowOrderVersion != order {
		t.Fatal("pending pins should start reads without rebuilding the table")
	}
	run := view.run
	a.togglePin(a.flows[0])
	settle(t, a, v)
	if len(a.visible) != 0 || !view.cache.matches[1] {
		t.Fatal("late answer should be cached but not restore the unpinned row")
	}
	a.togglePin(a.flows[0])
	a.togglePin(a.flows[1])
	a.togglePin(a.flows[1])
	if _, total := run.progress(); view.run != run || total != 2 || !slices.Equal(visibleIDs(a), []int{1}) {
		t.Fatalf("cached hit and miss: rows %v, reads %d", visibleIDs(a), total)
	}
}

func TestAnnotationBodyORWhilePending(t *testing.T) {
	a := workspaceApp()
	v := &a.views
	v.init(a, "")
	t.Cleanup(v.stopSearch)
	a.markFlows(a.flows, "Blue")
	view := v.activeView()
	view.any, view.triage.Color, view.body = true, "Blue", "projects"
	v.bind(a)
	a.applyFilter()
	if view.run != nil {
		t.Fatal("metadata matches should not read bodies")
	}
	a.markFlows(a.flows, "")
	if len(a.visible) != 0 || view.run == nil {
		t.Fatal("clearing the OR alternative should hide both rows until proven")
	}
	a.markFlows(a.flows, "Blue")
	a.markFlows(a.flows[:1], "")
	if !slices.Equal(visibleIDs(a), []int{2}) {
		t.Fatalf("pending metadata match: %v", visibleIDs(a))
	}
	settle(t, a, v)
	if _, total := view.run.progress(); total != 2 || !slices.Equal(visibleIDs(a), []int{1, 2}) {
		t.Fatalf("OR union: rows %v, reads %d", visibleIDs(a), total)
	}
}

func TestAnnotationBodySplitActivity(t *testing.T) {
	a := splitTestApp(t)
	v := &a.views
	t.Cleanup(v.stopSearch)
	left, right := v.groupViews()[0], v.groupViews()[1]
	left.body, right.body = "projects", "projects"
	left.triage.Note, right.triage.Note = "review", "review"
	right.activity = activityRange{from: a.flows[0].at.Add(1), to: a.flows[0].at.Add(2)}
	v.bind(a)
	a.applyFilter()
	a.openMark(a.flows[0])
	a.markNote = "Review"
	a.saveMark()
	waitAppSignal(t, a, func() bool {
		v.drain(a)
		return left.cache.matches[1] && right.cache.matches[1]
	}, nil, func() string { return "both groups should receive their own body answer" })
	for _, note := range []string{"", "Review"} {
		a.openMark(a.flows[0])
		a.markNote = note
		a.saveMark()
	}
	if got := groupIDs(a, 0); !slices.Equal(got, []int{1}) {
		t.Fatalf("unbrushed group: %v", got)
	}
	if v.activeView() != right || v.rows != 0 || len(a.visible) != 0 || !slices.Equal(a.activityRows, []int{0}) {
		t.Fatalf("brushed group: count=%d visible=%v context=%v", v.rows, a.visible, a.activityRows)
	}
}
