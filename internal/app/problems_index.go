package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/markers"
	"github.com/egoist/mygo/ui"
)

// Marker events may arrive on workers. Coalesce by resource, not by owner:
// the UI reads the final state, even if notifications arrived out of order.
func (a *app) subscribeProblems() lifecycle.Disposable {
	var mu sync.Mutex
	var pending, changed map[string]bool
	var disposed bool
	// Reconciliation and UI posts run independently. A late write to a
	// closed resource must be noticed even before the first view mounts.
	a.problems.takeChanges = func() map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		dirty := changed
		changed = nil
		return dirty
	}
	sub := a.markers.OnMarkerChanged(func(resources []string) {
		c := a.uiContext.Load()
		mu.Lock()
		if disposed {
			mu.Unlock()
			return
		}
		if changed == nil {
			changed = make(map[string]bool)
		}
		for _, resource := range resources {
			changed[resource] = true
		}
		if c == nil {
			mu.Unlock()
			return // the first view seeds its index from the service
		}
		post := pending == nil
		if post {
			pending = make(map[string]bool)
		}
		for _, resource := range resources {
			pending[resource] = true
		}
		mu.Unlock()
		if post {
			c.Post(func() {
				mu.Lock()
				dirty := pending
				pending = nil
				mu.Unlock()
				if index := a.problems.index; index != nil && len(dirty) != 0 {
					index.refresh(a.markers, dirty)
				}
			})
		}
	})
	return lifecycle.ToDisposable(func() {
		mu.Lock()
		disposed, pending, changed = true, nil, nil
		mu.Unlock()
		sub.Dispose()
	})
}

// The UI thread owns the index. Replacing one resource's rows doesn't
// invalidate another resource, the set of resources, or an unchanged count.
type problemIndex struct {
	rows       map[string]*ui.Signal[*problemRows]
	membership *ui.Signal[uint64]
	count      *ui.Signal[int]
}

func (a *app) problemIndex() *problemIndex {
	if a.problems.index == nil {
		service := a.problemService()
		rows := make(map[string]*ui.Signal[*problemRows])
		count := 0
		for _, resource := range service.Resources() {
			list := service.Read(markers.Filter{Resource: resource})
			if len(list) > 0 {
				rows[resource] = ui.NewSignal(&problemRows{all: list})
				count += len(list)
			}
		}
		a.problems.index = &problemIndex{rows, ui.NewSignal(uint64(0)), ui.NewSignal(count)}
	}
	return a.problems.index
}

func (p *problemIndex) refresh(service *markers.Service, dirty map[string]bool) {
	count := p.count.Peek()
	changed := false
	for resource := range dirty {
		list := service.Read(markers.Filter{Resource: resource})
		count += len(list)
		if sig := p.rows[resource]; sig != nil {
			count -= len(sig.Peek().all)
			sig.Set(&problemRows{all: list})
			if len(list) == 0 {
				delete(p.rows, resource)
				changed = true
			}
		} else if len(list) > 0 {
			p.rows[resource] = ui.NewSignal(&problemRows{all: list})
			changed = true
		}
	}
	if changed {
		p.membership.Set(p.membership.Peek() + 1)
	}
	p.count.Set(count)
}

type problemRows struct {
	all, visible []markers.Marker
	query        string
	mask         markers.Severity
}

func (r *problemRows) filtered(query string, mask markers.Severity) []markers.Marker {
	if r.visible != nil && r.query == query && r.mask == mask {
		return r.visible
	}
	r.query, r.mask = query, mask
	r.visible = make([]markers.Marker, 0, len(r.all))
	for _, m := range r.all {
		if (mask == 0 || mask&m.Severity != 0) && (query == "" || strings.Contains(strings.ToLower(m.Message), query)) {
			r.visible = append(r.visible, m)
		}
	}
	slices.SortStableFunc(r.visible, compareProblems)
	return r.visible
}

type problemGroup struct {
	label, method   string
	open            bool
	start, selected int
	list            []markers.Marker
}

type problemSource struct {
	label, method, query string
	open                 bool
	mask                 markers.Severity
	rows                 *ui.Signal[*problemRows]
}

// Titles, methods and filters follow model edits. A marker replacement
// alone doesn't need to look up any documents or sort their titles.
func (a *app) problemSources() []problemSource {
	index := a.problemIndex()
	index.membership.Get()
	docs := make(map[string]*requestDocument)
	for _, d := range a.problemDocuments() {
		docs[problemResource(d)] = d
	}
	query := strings.ToLower(strings.TrimSpace(a.problems.query))
	mask := a.problemMask()
	sources := make([]problemSource, 0, len(index.rows))
	for _, resource := range slices.Sorted(maps.Keys(index.rows)) {
		s := problemSource{rows: index.rows[resource], mask: mask, query: query}
		if d := docs[resource]; d != nil {
			s.label, s.method = d.title(), cmp.Or(d.protocol, d.composeMethod)
		} else {
			s.label = a.problemResourceLabel(resource)
		}
		if query != "" && strings.Contains(strings.ToLower(s.label), query) {
			s.query = ""
		}
		s.open = !a.problems.collapsed[s.label]
		sources = append(sources, s)
	}
	slices.SortStableFunc(sources, func(x, y problemSource) int { return cmp.Compare(x.label, y.label) })
	return sources
}

// Fold by displayed label, including distinct documents with the same name.
// Only those ties need to merge already sorted resources. Offsets include
// folded rows so F8 and clicks continue to use the same navigation order.
func problemGroups(sources []problemSource, selection int) []problemGroup {
	var groups []problemGroup
	for _, s := range sources {
		list := s.rows.Get().filtered(s.query, s.mask)
		if len(list) == 0 {
			continue
		}
		if i := len(groups) - 1; i >= 0 && groups[i].label == s.label {
			if compareProblems(list[0], groups[i].list[0]) < 0 {
				groups[i].method = s.method
			}
			groups[i].list = slices.Concat(groups[i].list, list)
			slices.SortStableFunc(groups[i].list, compareProblems)
			continue
		}
		groups = append(groups, problemGroup{label: s.label, method: s.method, open: s.open, list: list, selected: -1})
	}
	start := 0
	for i := range groups {
		g := &groups[i]
		g.start = start
		start += len(g.list)
		if selection >= g.start && selection < start {
			g.selected = selection
		}
	}
	return groups
}
