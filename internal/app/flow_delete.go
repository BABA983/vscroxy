package app

import (
	"runtime"
	"slices"

	"github.com/baba983/vscroxy/internal/undo"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// flowDeleteShortcut is the whole gesture, modifier included. The capture
// table and the collection tree share it, so a selected row is deleted the
// same way wherever it lives.
func flowDeleteShortcut() shortcut {
	if runtime.GOOS == "darwin" {
		return shortcut{ui.Cmd, ui.KeyBackspace}
	}
	return shortcut{0, ui.KeyDelete}
}

// queueDeleteFlows defers a row deletion until the next view pass, after the
// table that offered the action has finished building.
func (a *app) queueDeleteFlows(flows []flow) {
	if len(flows) == 0 {
		return
	}
	a.pendingFlowDelete = flows
	a.invalidate()
}

// bulkUndoRows is where a deletion is bulk: a Clear or a multi-row Delete
// keeps its rows for Undo under the capture limits. A single row is cheap
// enough to leave on the ordinary undo stack.
const bulkUndoRows = 2

// bulkUndoState is the capture rows the last bulk deletion keeps for Undo,
// and the memory and disk they hold. Retention counts them with the live rows
// and releases them before it drops a live row.
type bulkUndoState struct {
	handle *undo.Handle
	count  int
	memory int64
	disk   int64
}

// releaseBulkUndo drops the last bulk deletion's rows and spills. Its toast no
// longer offers Undo afterwards.
func (a *app) releaseBulkUndo() {
	if a.bulkUndo.handle != nil {
		a.undoHistory().Drop(a.bulkUndo.handle)
	}
	a.bulkUndo = bulkUndoState{}
}

// deleteFlows removes the chosen rows and pushes one in-memory undo element.
// The snapshot keeps the rows, their order and the selection, so Undo puts
// back the same rows and the same # numbers.
func (a *app) deleteFlows(flows []flow) {
	if len(flows) == 0 {
		return
	}
	ids := make(map[int]struct{}, len(flows))
	for _, f := range flows {
		ids[f.id] = struct{}{}
	}
	nextID := 0
	firstRow := -1
	for row, at := range a.visible {
		if _, gone := ids[a.flows[at].id]; gone {
			if firstRow < 0 {
				firstRow = row
			}
			continue
		}
	}
	if firstRow >= 0 {
		for row := firstRow; row < len(a.visible); row++ {
			if _, gone := ids[a.flows[a.visible[row]].id]; !gone {
				nextID = a.flows[a.visible[row]].id
				break
			}
		}
		if nextID == 0 {
			for row := firstRow - 1; row >= 0; row-- {
				if _, gone := ids[a.flows[a.visible[row]].id]; !gone {
					nextID = a.flows[a.visible[row]].id
					break
				}
			}
		}
	}
	kept := make([]flow, 0, len(a.flows))
	var removedFlows []flow
	var positions, removedIDs, order []int
	for i, f := range a.flows {
		order = append(order, f.id)
		if _, gone := ids[f.id]; gone {
			removedFlows = append(removedFlows, f)
			positions, removedIDs = append(positions, i), append(removedIDs, f.id)
			continue
		}
		kept = append(kept, f)
	}
	removed := len(removedFlows)
	if removed == 0 {
		return
	}
	a.flows = keepFlows(kept)
	a.captureCleared = len(a.flows) == 0
	a.recomputeDecryptedHTTPS()
	a.recountBytes()
	for id := range ids {
		a.chosen.Delete(id)
	}
	for _, f := range flows {
		a.clearCompareSelection(flowTarget(f))
	}
	a.recount()
	a.pickedID = nextID
	a.applyFilter()
	if nextID != 0 {
		a.choosePicked()
	}
	label := locales.DeletedRequests(removed)
	// A toggle of these exact rows, rather than a whole-capture snapshot:
	// undoing an older notice must leave a newer deletion in place.
	undoRows := func() error {
		a.flows = restoreFlows(a.flows, order, removedFlows, positions)
		a.recomputeDecryptedHTTPS()
		a.recount()
		a.recountBytes()
		a.pickedID = removedFlows[0].id
		a.applyFilter()
		a.choosePicked()
		a.invalidate()
		return nil
	}
	redoRows := func() error {
		kept := slices.DeleteFunc(a.flows, func(f flow) bool { _, gone := ids[f.id]; return gone })
		if len(kept) == len(a.flows) {
			return nil
		}
		a.flows = keepFlows(kept)
		a.captureCleared = len(a.flows) == 0
		for _, id := range removedIDs {
			a.chosen.Delete(id)
		}
		a.recomputeDecryptedHTTPS()
		a.recount()
		a.recountBytes()
		a.applyFilter()
		if len(a.visible) > 0 {
			a.pickedID = a.flows[a.visible[0]].id
			a.choosePicked()
		}
		a.invalidate()
		return nil
	}
	// The rows stay readable while this element is reachable, so their
	// bodies and messages stay on disk. Clear (a replacement capture) or
	// quitting releases them through the element's drop.
	var files []string
	for _, f := range removedFlows {
		for _, file := range []string{f.reqFile, f.resFile} {
			if file != "" {
				files = append(files, file)
			}
		}
	}
	for _, id := range removedIDs {
		for _, m := range a.frames[id] {
			if m.file != "" {
				files = append(files, m.file)
			}
		}
	}
	drop := func() {
		a.discardCaptureFiles(files)
		for _, id := range removedIDs {
			delete(a.frames, id)
		}
	}
	bulk := removed >= bulkUndoRows
	if bulk {
		// Only the newest bulk deletion keeps its rows: the one before it is
		// released here, including its spills, before the new one is recorded.
		a.releaseBulkUndo()
	}
	handle := a.recordUndo(undoRecord{
		code: "capture.delete", label: label,
		before: a.captureMetaUndo(), after: a.captureMetaUndo(),
		undoAction: undoRows, redoAction: redoRows, drop: drop,
	})
	if bulk && handle != nil {
		var memory, disk int64
		for _, f := range removedFlows {
			memory += f.retained() + messagesRetained(a.frames[f.id])
			disk += f.spilled() + messagesSpilled(a.frames[f.id])
		}
		a.bulkUndo = bulkUndoState{handle: handle, count: removed, memory: memory, disk: disk}
	}
	a.undoNotice(label, handle)
}

// keepFlows adopts rows after a deletion or redo. An array much larger than
// the rows left would hold every removed row's slot, so a table cleared from
// 100,000 rows to a few releases the old array instead of keeping it.
func keepFlows(flows []flow) []flow {
	switch {
	case len(flows) == 0:
		return nil
	case len(flows) < cap(flows)/2:
		out := make([]flow, len(flows))
		copy(out, flows)
		return out
	}
	return flows
}

// recountBytes keeps the table's total with its rows after a deletion or
// undo. The capture's own arrival path still adds each new flow's size.
func (a *app) recountBytes() {
	a.totalBytes = 0
	for i := range a.flows {
		a.totalBytes += int64(a.flows[i].bytes)
	}
}

// deleteTargets is what Delete acts on: the whole chosen set when the row is
// part of it, otherwise just that row.
func (a *app) deleteTargets(f flow) []flow {
	if a.chosen.Len() > 1 && a.chosen.Has(f.id) {
		return a.selectedFlows()
	}
	return []flow{f}
}

// restoreFlows puts deleted rows back among the rows still here, using the
// capture order remembered at deletion: each goes right after the nearest
// earlier row that is still here, or before the nearest later one, or at its
// old position when none is. Rows deleted together keep their order, and
// undoing an older notice after a newer one must not put its rows above the
// newer rows already restored. It is one pass, so undoing a 10,000-row Clear
// is not quadratic.
func restoreFlows(flows []flow, order []int, removed []flow, positions []int) []flow {
	gone := make(map[int]bool, len(removed))
	for _, f := range removed {
		gone[f.id] = true
	}
	here := make(map[int]bool, len(flows))
	for _, f := range flows {
		here[f.id] = true
	}
	// anchor[i] is the nearest row of order before (prev) or after (next)
	// position i that is still here; 0 when there is none.
	prev, next := make([]int, len(order)), make([]int, len(order))
	last := 0
	for i, id := range order {
		prev[i] = last
		if !gone[id] && here[id] {
			last = id
		}
	}
	last = 0
	for i := len(order) - 1; i >= 0; i-- {
		next[i] = last
		if id := order[i]; !gone[id] && here[id] {
			last = id
		}
	}
	after, before := map[int][]flow{}, map[int][]flow{}
	var loose []flow
	var loosePos []int
	for i, f := range removed {
		at := positions[i]
		switch {
		case prev[at] != 0:
			after[prev[at]] = append(after[prev[at]], f)
		case next[at] != 0:
			before[next[at]] = append(before[next[at]], f)
		default:
			loose, loosePos = append(loose, f), append(loosePos, at)
		}
	}
	out := make([]flow, 0, len(flows)+len(removed))
	for _, f := range flows {
		out = append(out, before[f.id]...)
		out = append(out, f)
		out = append(out, after[f.id]...)
	}
	if len(loose) == 0 {
		return out
	}
	// Rows with no neighbour left go back to their old index, in order, as
	// inserting each there in turn would put them.
	merged := make([]flow, 0, len(out)+len(loose))
	k := 0
	for _, f := range out {
		for k < len(loose) && loosePos[k] <= len(merged) {
			merged, k = append(merged, loose[k]), k+1
		}
		merged = append(merged, f)
	}
	return append(merged, loose[k:]...)
}
