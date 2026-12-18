package app

import "github.com/egoist/mygo/ui"

// A table can still own the old slot while retention moves an exchange or
// a split group mounts the same exchange at its new slot.
type captureSlot struct{ index, id int }

type columnDisplay struct {
	value, problem string
	pending        bool
}

func (a *app) observeColumn(at, id int, column string) *ui.Memo[columnDisplay] {
	return derive(func() columnDisplay {
		if at < len(a.flows) && a.flows[at].id == id {
			if cell := a.flows[at].columnData[column]; cell != nil {
				return columnDisplay{cell.value, cell.problem, cell.pending}
			}
		}
		return columnDisplay{}
	})

}

// Captured evidence is immutable. A restored session can reuse a numeric
// ID, so keep its working copy identity alongside the editable decorations.
type captureRowState struct {
	key, color, note string
	pinned, strike   bool
	edited, resent   bool
}

func (a *app) rowState(f *flow) captureRowState {
	s := captureRowState{key: f.debugKey, color: f.color, note: f.note, pinned: f.pinned, strike: f.strike}
	if d := a.flowDrafts[f.id]; d != nil {
		s.edited, s.resent = d.dirty(), d.sentSet
	}
	return s
}

type mountedCaptureRow struct {
	state *ui.Signal[captureRowState]
	cells int
}

// Only mounted cells own subscriptions, independent of retained history size.
func (a *app) observeCaptureRow(slot captureSlot) ui.Reader[captureRowState] {
	if a.mountedRows == nil {
		a.mountedRows = make(map[captureSlot]*mountedCaptureRow)
	}
	r := a.mountedRows[slot]
	if r == nil {
		r = &mountedCaptureRow{state: ui.NewSignal(a.rowState(&a.flows[slot.index]))}
		a.mountedRows[slot] = r
	}
	r.cells++
	ui.OnCleanup(func() {
		r.cells--
		if r.cells == 0 {
			delete(a.mountedRows, slot)
		}
	})
	return r.state
}

func (a *app) syncMountedRows() {
	for slot, r := range a.mountedRows {
		if slot.index < len(a.flows) && a.flows[slot.index].id == slot.id {
			r.state.Set(a.rowState(&a.flows[slot.index]))
		}
	}
}
