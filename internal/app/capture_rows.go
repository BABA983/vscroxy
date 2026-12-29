package app

import "github.com/egoist/mygo/ui"

// The same flow can match in different places in two capture groups. Only
// mounted URL cells need that group's result, independently of row marks.
type hitBinding struct {
	view *captureView
	id   int
}

func (v *captureViews) observeHit(view *captureView, id int) ui.Reader[captureHit] {
	if !v.split {
		view = v.activeView()
	}
	var hit captureHit
	if view != nil {
		hit = view.cache.hits[id]
	}
	s := ui.NewSignal(hit)
	if v.mountedHits == nil {
		v.mountedHits = make(map[*ui.Signal[captureHit]]hitBinding)
	}
	v.mountedHits[s] = hitBinding{view, id}
	ui.OnCleanup(func() { delete(v.mountedHits, s) })
	return s
}

func (v *captureViews) publishHits(view *captureView) {
	for s, b := range v.mountedHits {
		if !v.split || b.view == view {
			s.Set(view.cache.hits[b.id])
		}
	}
}

type columnDisplay struct {
	value, problem string
	pending        bool
}

type columnBinding struct {
	id     int
	column string
}

func (a *app) columnDisplay(b columnBinding) columnDisplay {
	if at, ok := a.flowPosition(b.id); ok {
		if cell := a.flows[at].columnData[b.column]; cell != nil {
			return columnDisplay{cell.value, cell.problem, cell.pending}
		}
	}
	return columnDisplay{}
}

func (a *app) observeColumn(id int, column string) ui.Reader[columnDisplay] {
	b := columnBinding{id, column}
	s := ui.NewSignal(a.columnDisplay(b))
	if a.columnRead.mounted == nil {
		a.columnRead.mounted = make(map[*ui.Signal[columnDisplay]]columnBinding)
	}
	a.columnRead.mounted[s] = b
	ui.OnCleanup(func() { delete(a.columnRead.mounted, s) })
	return s
}

// Captured evidence is immutable. A restored session can reuse a numeric
// ID, so keep its working copy identity alongside the editable decorations.
type captureRowState struct {
	session          uint64
	millis           int
	key, color, note string
	pinned, strike   bool
	edited, resent   bool
}

func (a *app) rowState(f *flow) captureRowState {
	s := captureRowState{session: f.session, millis: f.millis, key: f.debugKey, color: f.color, note: f.note, pinned: f.pinned, strike: f.strike}
	if d := a.flowDrafts[f.id]; d != nil {
		s.edited, s.resent = d.dirty(), d.sentSet
	}
	return s
}

type mountedCaptureRow struct {
	state *ui.Signal[captureRowState]
	cells int
}

// A row has one signal across groups and windows, independent of its position.
func (a *app) observeCaptureRow(f *flow) ui.Reader[captureRowState] {
	id := f.id
	if a.mountedRows == nil {
		a.mountedRows = make(map[int]*mountedCaptureRow)
	}
	r := a.mountedRows[id]
	if r == nil {
		r = &mountedCaptureRow{state: ui.NewSignal(a.rowState(f))}
		a.mountedRows[id] = r
	}
	r.cells++
	ui.OnCleanup(func() {
		r.cells--
		if r.cells == 0 {
			delete(a.mountedRows, id)
		}
	})
	return r.state
}

func (a *app) publishCaptureRow(f *flow) {
	if r := a.mountedRows[f.id]; r != nil {
		r.state.Set(a.rowState(f))
	}
}

// The strip already compared this document with its baseline. Share that
// result across all mounted views, but never with another draft of the same ID.
func (a *app) publishDraftMarks(d *requestDocument, dirty bool) {
	if r := a.mountedRows[d.sourceFlow]; r != nil && a.flowDrafts[d.sourceFlow] == d {
		s := r.state.Peek()
		s.edited, s.resent = dirty, d.sentSet
		r.state.Set(s)
	}
}

func (a *app) removeFlowDraft(id int) {
	delete(a.flowDrafts, id)
	if i, ok := a.flowPosition(id); ok {
		a.publishCaptureRow(&a.flows[i])
	}
}
