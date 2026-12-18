package app

import (
	"context"
	"math"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

const (
	globalSearchDebounce  = 120 * time.Millisecond
	globalSearchBatchSize = 16
	globalSearchLimit     = 200
)

// globalSearch is the Search view's state. The runner and worker own no UI
// elements; batches are applied on the UI thread, and a generation check
// drops anything a superseded query left in the channel.
type globalSearch struct {
	input  string
	armed  searchRequest
	query  searchQuery
	handle *ui.TextInputElement
	// focusPending focuses the field once it is made.
	focusPending bool
	matchCase    *ui.Signal[bool]
	wholeWord    *ui.Signal[bool]
	regexpQuery  *ui.Signal[bool]
	results      []searchResult
	current      int
	limited      int
	running      bool
	problem      string
	reveal       searchResult
	runner       *globalSearchRunner
	replace      searchReplaceState
	// collapsedSources and collapsedResources keep the result tree's folded
	// branches while the query is unchanged. A new query searches new rows,
	// so it starts with everything open.
	collapsedSources   map[searchSource]bool
	collapsedResources map[string]bool
	// scopeOff leaves a source out of the scan; nil is every source on.
	scopeOff map[searchSource]bool
}

// searchScopes is the set of sources a query searches, as a comparable
// value the request comparison can see.
type searchScopes uint8

const (
	searchScopeRequests searchScopes = 1 << iota
	searchScopeVariables
	searchScopeTraffic
	searchScopeAll = searchScopeRequests | searchScopeVariables | searchScopeTraffic
)

func (s *globalSearch) scopes() searchScopes {
	if len(s.scopeOff) == 0 {
		return searchScopeAll
	}
	mask := searchScopeAll
	for source := range s.scopeOff {
		mask &^= 1 << source
	}
	return mask
}

func (s *globalSearch) searches(source searchSource) bool {
	return s.scopes()&(1<<source) != 0
}

type searchRequest struct {
	input       string
	matchCase   bool
	wholeWord   bool
	regexpQuery bool
	scopes      searchScopes
}

func searchOption(option **ui.Signal[bool]) *ui.Signal[bool] {
	if *option == nil {
		*option = ui.NewSignal(false)
	}
	return *option
}

func (s *globalSearch) caseOption() *ui.Signal[bool]   { return searchOption(&s.matchCase) }
func (s *globalSearch) wordOption() *ui.Signal[bool]   { return searchOption(&s.wholeWord) }
func (s *globalSearch) regexpOption() *ui.Signal[bool] { return searchOption(&s.regexpQuery) }

func (s *globalSearch) request() searchRequest {
	// Each mount's watch tracks the toggles directly. Clicking a toggle
	// changes its signal without ticking the rest of the model.
	return searchRequest{s.input, s.caseOption().Get(), s.wordOption().Get(), s.regexpOption().Get(), s.scopes()}
}

// step moves the selected result. The next and previous commands are in the
// registry and the palette, and the view offers the same two buttons.
func (s *globalSearch) step(dir int) {
	if len(s.results) == 0 {
		s.current = 0
		return
	}
	s.current = (s.current + dir + len(s.results)) % len(s.results)
}

type globalSearchRunner struct {
	delayer *async.Delayer[uint64]
	mu      sync.Mutex
	gen     uint64
	ctx     context.Context
	cancel  context.CancelFunc
	starts  chan uint64
	batches chan searchBatch
	notify  func()
}

func newGlobalSearchRunner(clock async.Clock, notify func()) *globalSearchRunner {
	return &globalSearchRunner{
		delayer: async.NewDelayer[uint64](globalSearchDebounce, async.WithClock(clock)),
		ctx:     context.Background(),
		starts:  make(chan uint64, 1),
		batches: make(chan searchBatch, globalSearchBatchSize*4),
		notify:  notify,
	}
}

// change cancels the query before it, including one still waiting in the
// debounce timer. Each query gets its own context, so a slow worker cannot
// append rows after a newer query has started.
func (r *globalSearchRunner) change() {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.delayer.Cancel()
	r.gen++
	ctx, cancel := context.WithCancel(context.Background())
	r.ctx, r.cancel = ctx, cancel
	r.mu.Unlock()
}

func (r *globalSearchRunner) schedule() {
	r.mu.Lock()
	ctx, gen := r.ctx, r.gen
	r.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	delivered := r.delayer.Trigger(ctx, func(context.Context) (uint64, error) { return gen, nil })
	go func() {
		result := <-delivered
		if result.Err != nil {
			return
		}
		// A completed timer can resume after a newer start was queued.
		// Check and replace under the same lock as change and stop.
		r.mu.Lock()
		if result.Value != r.gen {
			r.mu.Unlock()
			return
		}
		select {
		case <-r.starts:
		default:
		}
		r.starts <- result.Value
		r.mu.Unlock()
		if r.notify != nil {
			r.notify()
		}
	}()
}

func (r *globalSearchRunner) contextFor(gen uint64) context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen || r.ctx.Err() != nil {
		return nil
	}
	return r.ctx
}

func (r *globalSearchRunner) stop() {
	r.mu.Lock()
	r.gen++ // invalidate batches already waiting on the UI thread
	if r.cancel != nil {
		r.cancel()
	}
	r.delayer.Cancel()
	r.mu.Unlock()
}

func (a *app) searchRunner() *globalSearchRunner {
	s := &a.searchAll
	if s.runner == nil {
		s.runner = newGlobalSearchRunner(a.timerClock(), func() { a.workerReady(searchReady) })
	}
	return s.runner
}

// setSearchQuery is what typing into the view and tests call. The worker
// starts only after the delayer fires, so a burst of keystrokes scans once.
func (a *app) setSearchQuery(input string) {
	s := &a.searchAll
	s.input = input
	a.syncSearchQuery()
}

// syncSearchQuery notices edits to the query and to the shared find options.
// It compares the request with the one armed, so it is safe to call on every
// tick; option toggles reach it through the same target interface Alt+C/W/R
// uses.
func (a *app) syncSearchQuery() {
	s := &a.searchAll
	req := s.request()
	if req == s.armed {
		return
	}
	if req.input != s.armed.input || req.scopes != s.armed.scopes {
		s.collapsedSources, s.collapsedResources = nil, nil
	}
	s.armed = req
	runner := a.searchRunner()
	runner.change()
	a.scrubSearchReplace()
	s.results, s.limited, s.current, s.problem = nil, 0, 0, ""
	s.reveal = searchResult{}
	if req.input == "" {
		s.running, s.query = false, searchQuery{}
		return
	}
	if req.scopes == 0 {
		s.running, s.query, s.problem = false, searchQuery{}, locales.NoScopeSelected()
		return
	}
	q, err := compileSearchQuery(req.input, s)
	if err != nil {
		s.running, s.query, s.problem = false, searchQuery{}, err.Error()
		return
	}
	s.query, s.running = q, true
	runner.schedule()
}

// drainSearch is called once on the UI thread per view pass. Starting a scan
// snapshots the data there; the scanner itself reads only that copy.
func (a *app) drainSearch() {
	s := &a.searchAll
	runner := a.searchRunner()
	select {
	case gen := <-runner.starts:
		if ctx := runner.contextFor(gen); ctx != nil {
			snapshot := a.searchSnapshot(s.query, s.armed.scopes)
			go guarded(func() { scanSearch(ctx, snapshot, gen, runner.batches, runner.notify) })
		}
	default:
	}
	for {
		select {
		case batch := <-runner.batches:
			a.applySearchBatch(batch)
		default:
			return
		}
	}
}

func (a *app) applySearchBatch(batch searchBatch) {
	s := &a.searchAll
	if batch.gen != s.armedGen() {
		return // stale: a newer query owns the result list
	}
	if len(batch.results) > 0 {
		// Search reads literal draft text, so an environment change only
		// invalidates variable rows, not other matches in the same batch.
		hasVars := slices.ContainsFunc(batch.results, func(row searchResult) bool { return row.source == searchEnvironments })
		staleVars := hasVars && !reflect.DeepEqual(batch.vars, a.localEnvs())
		for _, row := range batch.results {
			if staleVars && row.source == searchEnvironments {
				continue
			}
			if target := row.target; target.owner == "document" {
				ref, d, ok := a.variableResolveField(variableMatch{Owner: target.owner, Key: target.key, Code: target.code})
				if !ok || target.revision != revisionOf(d, target.code, ref.state) || row.fieldText != *ref.text {
					continue
				}
			}
			s.results = append(s.results, row)
		}
		if len(s.results) > globalSearchLimit {
			s.results = s.results[:globalSearchLimit]
			s.limited++
		}
	}
	if batch.limited > 0 {
		s.limited = batch.limited
	}
	if batch.done {
		s.running = false
	}
}

func (s *globalSearch) armedGen() uint64 {
	if s.runner == nil {
		return 0
	}
	s.runner.mu.Lock()
	defer s.runner.mu.Unlock()
	return s.runner.gen
}

// focusSearch switches the sidebar to Search, brings it back if hidden, and
// hands the keyboard to the query with its text selected, as VS Code does.
func (a *app) focusSearch() {
	a.sidebarMode = sidebarSearch
	a.workbench.sidebarHidden = false
	a.invalidate()
	if query := a.searchAll.handle; query != nil {
		query.Focus()
		query.SetTextSelection(0, math.MaxInt)
	} else {
		a.searchAll.focusPending = true
	}
}

func (a *app) openSearchResult(r searchResult) {
	s := &a.searchAll
	if at := slices.Index(s.results, r); at >= 0 {
		s.current = at
	}
	s.reveal = searchResult{}
	a.variableRefs.reveal = variableReveal{}
	switch r.source {
	case searchCollections:
		t := r.target
		if t.owner == "" {
			a.openSaved(r.key)
		} else {
			a.openVariableMatch(variableMatch{Owner: t.owner, Key: t.key, Code: t.code, Text: r.fieldText,
				Start: t.start, End: t.end, revision: t.revision})
		}
	case searchEnvironments:
		if r.env == "" {
			a.editGlobals()
			a.varsGlobals, a.varsOpen = true, true
		} else {
			a.openEnvironment(r.env)
		}
	case searchFlows:
		a.page, a.sidebarChoice, a.filter, a.query = pageLive, "all", "all", ""
		a.applyFilter()
		a.pickedID = r.flowID
		a.restoreSelection()
		a.choosePicked()
		if r.side >= 0 {
			s.reveal = r
			a.bodyMode[r.side] = 0
		}
	}
	// The sidebar stays in Search while its result opens: following the new
	// tab would replace the results with Collections and lose the reader's
	// place. A later tab change follows as usual.
	a.sidebarMode = sidebarSearch
	a.sidebarFollows = a.tabsGroup().active()
}

// revealSearchMatch puts the caret on the match once the editor for the
// resource exists. It runs at the end of a build, after opening a tab or a
// captured flow, and clears itself so it cannot fire on later frames.
func (a *app) revealSearchMatch() {
	s := &a.searchAll
	reveal := s.reveal
	if reveal.text == "" {
		return
	}
	if a.page == pageLive && reveal.flowID != 0 {
		if f, ok := a.current(); !ok || f.id != reveal.flowID || reveal.side < 0 || reveal.side >= 2 {
			return
		}
		state := a.bodyText[reveal.side]
		if state == nil {
			return // the body reader is built later in the view
		}
		s.reveal = searchResult{}
		// The read-only reader may pretty-print JSON. Recompute matches in
		// that view and use exact offsets only when the source line survived.
		state.Find(reveal.match())
		lineNo := 0
		for base, line := range documentLines(state.Buffer.String()) {
			lineNo++
			if lineNo == max(1, reveal.line) {
				if line == reveal.text {
					state.Select(base+reveal.start, base+reveal.end)
				}
				return
			}
		}
	}
}

// stopSearch cancels a running scan when the app shuts down.
func (a *app) stopSearch() {
	if a.searchAll.runner != nil {
		a.searchAll.runner.stop()
	}
}

// searchProblemText is the inline explanation for an invalid regular
// expression. A broken pattern must be readable without a notice or a crash.
func searchProblemText(problem string) string {
	if problem == "" {
		return ""
	}
	return locales.InvalidSearchPatternWith(problem)
}
