package app

import (
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/condition"
)

// Menus and the note dialog can outlive a sort, eviction or session change.
type annotationTarget struct {
	id      int
	session uint64
	key     string
}

func annotationTargets(flows []flow) []annotationTarget {
	targets := make([]annotationTarget, len(flows))
	for i := range flows {
		f := &flows[i]
		targets[i] = annotationTarget{f.id, f.session, f.debugKey}
	}
	return targets
}

func (a *app) flowPosition(id int) (int, bool) {
	pos, ok := a.tally.known[id]
	i := pos - a.tally.base
	return i, ok && i >= 0 && i < len(a.flows) && a.flows[i].id == id
}

// Nil leaves a field alone. An empty note or color clears it.
type annotationEdit struct {
	pinned, strike *bool
	color, note    *string
}

type annotationChange struct {
	rows                []int
	pinned, color, note bool
}

func (c annotationChange) affects(e *condition.Expr) bool {
	return e != nil && (c.note && e.UsesField("note") || c.color && e.UsesField("color"))
}

// Resolve once on the UI thread. A mixed selection toggles on, based on
// current values rather than the snapshots that opened the menu.
func (a *app) annotationRows(targets []annotationTarget) []int {
	if a.tallyStale() {
		a.recount()
	}
	rows := make([]int, 0, len(targets))
	seen := make(map[int]bool, len(targets))
	for _, target := range targets {
		i, ok := a.flowPosition(target.id)
		if !ok || seen[i] || target.session != a.captureGeneration || target.key != a.flows[i].debugKey {
			continue
		}
		seen[i] = true
		rows = append(rows, i)
	}
	return rows
}

// Update the authoritative rows and counters before publishing any reader.
// An annotation is not a new arrival: it must not append to the HTTPS index.
func (a *app) editAnnotations(rows []int, edit annotationEdit) int {
	var change annotationChange
	var note string
	if edit.note != nil {
		note = strings.TrimSpace(*edit.note)
	}
	for _, i := range rows {
		f := &a.flows[i]
		changed := false
		if edit.pinned != nil && f.pinned != *edit.pinned {
			f.pinned = *edit.pinned
			if f.pinned {
				a.tally.pinned++
			} else {
				a.tally.pinned--
			}
			change.pinned, changed = true, true
		}
		if edit.color != nil && f.color != *edit.color {
			a.tally.memory += int64(len(*edit.color) - len(f.color))
			f.color = *edit.color
			change.color, changed = true, true
		}
		if edit.note != nil && f.note != note {
			a.tally.memory += int64(len(note) - len(f.note))
			f.note = note
			change.note, changed = true, true
		}
		if edit.strike != nil && f.strike != *edit.strike {
			f.strike = *edit.strike
			changed = true
		}
		if changed {
			if f.replayOf != 0 {
				replays := a.tally.replays[f.replayOf]
				for j := range replays {
					if replays[j].id == f.id {
						replays[j] = *f
						break
					}
				}
			}
			change.rows = append(change.rows, i)
		}
	}
	if len(change.rows) == 0 {
		return 0
	}
	// Hidden views can reuse their body results when reopened. Retire only
	// snapshots that included the changed annotation, even if still in flight.
	if change.note || change.color {
		for _, view := range a.views.views {
			cache := &view.cache
			if cache.terms.free == "" && !change.affects(cache.terms.expr) {
				continue
			}
			for _, i := range change.rows {
				id := a.flows[i].id
				delete(cache.pending, id)
				delete(cache.matches, id)
				delete(cache.errs, id)
				delete(cache.hits, id)
			}
		}
	}
	a.updateAnnotationOrder(change)
	if a.views.split {
		focused := a.views.activeView()
		for _, view := range a.views.groupsInUse() {
			if view != focused {
				a.views.withView(a, view, func() { a.updateAnnotationOrder(change) })
			}
		}
		a.views.rows = len(a.visible)
	}
	for _, i := range change.rows {
		a.publishCaptureRow(&a.flows[i])
	}
	return len(change.rows)
}

func (a *app) updateAnnotationOrder(change annotationChange) {
	// Pinning sorts before every column. Only a pinned scope, a note or a
	// color condition can change membership. Body searches own their cache.
	view := a.views.activeView()
	filter := change.pinned && (a.filter == "pinned" || view != nil && view.compiled.shortcuts&searchPinned != 0) ||
		change.note && a.filterTriage.Note != "" ||
		change.color && a.filterTriage.Color != ""
	if view != nil && (change.note || change.color) {
		filter = filter || view.cache.terms.free != "" || change.affects(view.compiled.expr)
	}
	reorder := change.pinned || change.note && a.sort.Column == "comment"
	if !filter && !reorder {
		return
	}
	var fresh []int
	if filter {
		match := a.captureSearch()
		for _, i := range change.rows {
			if a.shows(&a.flows[i], match) {
				fresh = append(fresh, i)
			}
		}
		fresh = a.views.narrowView(a, a.views.activeView(), fresh)
	}
	// The common single edit moves only integer positions. Keep both backing
	// arrays and binary-search the insertion point in mergeRows.
	if len(change.rows) == 1 {
		i := change.rows[0]
		old := slices.Index(a.activityRows, i)
		if old < 0 && len(fresh) == 0 {
			return
		}
		if old >= 0 {
			if !filter {
				fresh = []int{i}
			}
			a.activityRows = slices.Delete(a.activityRows, old, old+1)
			if at := slices.Index(a.visible, i); at >= 0 {
				a.visible = slices.Delete(a.visible, at, at+1)
			}
		}
		a.mergeVisibleRows(fresh)
		return
	}
	moved := make(map[int]bool, len(change.rows))
	for _, i := range change.rows {
		moved[i] = true
	}
	before := len(a.activityRows)
	a.activityRows = slices.DeleteFunc(a.activityRows, func(i int) bool {
		if !moved[i] {
			return false
		}
		if !filter {
			fresh = append(fresh, i)
		}
		return true
	})
	if len(fresh) == 0 && len(a.activityRows) == before {
		return
	}
	a.visible = slices.DeleteFunc(a.visible, func(i int) bool { return moved[i] })
	a.mergeVisibleRows(fresh)
}
