package app

// Saved capture filters and independent capture views.
//
// A capture view is a tab over the one capture list: every view sees the same
// traffic, but keeps its own search, chip, content conditions, sort and chosen
// row, so narrowing one never narrows another. A saved filter is a named set
// of those conditions, kept in views.json, which any view can apply.
//
// The body condition is the part the app's own filter cannot do: it searches
// the whole of both sides, reading the spill files the capture core wrote, off
// the UI thread, once per flow and query.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// bodyChunk is how much of a spilled body a search reads at a time.
	bodyChunk = 256 << 10
	// bodyWorkers bounds how many spilled bodies are read at once, so a wide
	// body condition cannot make the machine crawl.
	bodyWorkers = 4
)

// savedCaptureFilter is a named capture filter kept in views.json: the
// conditions of a view, without the row it had chosen.
type savedCaptureFilter struct {
	Name   string        `json:"name"`
	Query  string        `json:"query,omitempty"`
	Mode   searchMode    `json:"mode,omitempty"`
	Filter string        `json:"filter,omitempty"`
	Chip   int           `json:"chip,omitzero"`
	Status string        `json:"status,omitempty"`
	Header string        `json:"header,omitempty"`
	Body   string        `json:"body,omitempty"`
	Triage captureTriage `json:"triage,omitzero"`
	Any    bool          `json:"any,omitzero"`
}

// captureTriage is shared by live views and portable saved filters. Numeric
// conditions name their units in the UI; there are no implicit KiB conversions.
type captureTriage struct {
	Host        string     `json:"host,omitempty"`
	Endpoint    string     `json:"endpoint,omitempty"`
	Folder      string     `json:"folder,omitempty"`
	Client      string     `json:"client,omitempty"`
	IP          string     `json:"ip,omitempty"`
	Query       string     `json:"query,omitempty"`
	Method      string     `json:"method,omitempty"`
	Duration    string     `json:"duration,omitempty"`
	Size        string     `json:"size,omitempty"`
	RequestSize string     `json:"requestSize,omitempty"`
	Expression  string     `json:"expression,omitempty"`
	Color       string     `json:"color,omitempty"`
	Note        string     `json:"note,omitempty"`
	Operation   string     `json:"operation,omitempty"`
	Field       fieldMatch `json:"field,omitzero"`
}

func numericCondition(value int, expression string) (bool, bool) {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return true, true
	}
	op := "="
	for _, prefix := range []string{">=", "<=", ">", "<", "="} {
		if rest, ok := strings.CutPrefix(expression, prefix); ok {
			op, expression = prefix, strings.TrimSpace(rest)
			break
		}
	}
	n, err := strconv.Atoi(expression)
	if err != nil || n < 0 {
		return false, false
	}
	switch op {
	case ">=":
		return value >= n, true
	case "<=":
		return value <= n, true
	case ">":
		return value > n, true
	case "<":
		return value < n, true
	default:
		return value == n, true
	}
}

// matchesContent evaluates the immediate content fields independently. Empty
// fields are not OR alternatives. Full-body matching is owned by narrow.
func (a *app) matchesContent(f *flow) (matched, active bool) {
	q := &a.filterTriage
	matched = !a.filterAny
	check := func(value string, ok bool) {
		if value == "" {
			return
		}
		active = true
		if a.filterAny {
			matched = matched || ok
		} else {
			matched = matched && ok
		}
	}
	text := func(expr string, def byte, targets ...string) {
		if strings.TrimSpace(expr) != "" {
			check(expr, a.textFor(expr, def).match(targets...))
		}
	}
	text(q.Host, '=', f.host)
	text(q.Client, '=', f.process)
	if q.IP != "" {
		text(q.IP, '=', clientAddress(f.conn.client), f.conn.remote)
	}
	if q.Query != "" {
		_, query, _ := strings.Cut(f.path, "?")
		text(q.Query, '~', query)
	}
	text(q.Note, '~', f.note)
	if q.Operation != "" {
		check(q.Operation, f.hasOperation(q.Operation))
	}
	if q.Method != "" {
		methodMatch := false
		for method := range strings.SplitSeq(q.Method, ",") {
			methodMatch = methodMatch || strings.EqualFold(strings.TrimSpace(method), f.method)
		}
		check(q.Method, methodMatch)
	}
	if q.Duration != "" {
		duration, _ := numericCondition(f.millis, q.Duration)
		check(q.Duration, duration)
	}
	if q.Size != "" {
		size, _ := numericCondition(f.resSize, q.Size)
		check(q.Size, size)
	}
	if q.RequestSize != "" {
		requestSize, _ := numericCondition(f.wireSize(), q.RequestSize)
		check(q.RequestSize, requestSize)
	}
	check(q.Color, q.Color == f.color || q.Color == "Marked" && f.color != "")
	if a.filterStatus != "" {
		check(a.filterStatus, statusMatches(a.filterStatus, f.status))
	}
	if a.filterHeader != "" {
		check(a.filterHeader, headerMatches(*f, a.filterHeader))
	}
	if field := q.Field; field.header() {
		check(field.Name, slices.Contains(field.headerValues(*f), field.Value) != field.Exclude)
	}
	if a.filterBody != "" {
		check(a.filterBody, strings.Contains(strings.ToLower(f.reqBody+f.resBody), strings.ToLower(a.filterBody)))
	}
	return matched, active
}

// clientAddress is the client's IP address, without the port that follows it.
func clientAddress(endpoint string) string {
	if host, _, err := net.SplitHostPort(endpoint); err == nil {
		return host
	}
	return endpoint
}

// loadCaptureFilters reads the saved filters, an empty list when there is no
// file.
// One that does not parse stays read-only.
func loadCaptureFilters(file *store.File) ([]savedCaptureFilter, error) {
	data, err := file.Read()
	if err != nil || data == nil {
		return nil, err
	}
	var doc struct {
		Filters []savedCaptureFilter `json:"filters"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		file.Fail(err)
		return nil, err
	}
	return doc.Filters, nil
}

// writeCaptureFilters writes the filters sorted by name.
func writeCaptureFilters(file *store.File, list []savedCaptureFilter) error {
	if file.Path == "" {
		return errors.New(locales.ProblemFiltersNoFile())
	}
	slices.SortFunc(list, func(x, y savedCaptureFilter) int { return cmp.Compare(x.Name, y.Name) })
	data, err := json.Marshal(struct {
		Version int                  `json:"version"`
		Filters []savedCaptureFilter `json:"filters"`
	}{store.Version, list})
	if err != nil {
		return err
	}
	return file.Write(append(data, '\n'))
}

// captureConditions is what narrows the table and how it is ordered, as one
// view holds it. The app's own filter fields mirror the active view.
type captureConditions struct {
	query    string
	mode     searchMode
	filter   string
	chip     int
	status   string
	header   string
	triage   captureTriage
	any      bool
	activity activityRange
	sort     ui.SortOrder
}

// captureColumns is the part of a group's app state that follows its rows
// rather than its conditions: the row indices, the choice and the reader's
// position. It is copied in and out of the app when the group is drawn.
type captureColumns struct {
	visible       []int
	activityRows  []int
	chosen        *ui.Set[int]
	sortApplied   ui.SortOrder
	queryProblem  string
	searchProblem string
	queryCaret    *int
	queryOpen     bool
	search        ui.Element
	inspector     ui.Element
	inspectorReq  ui.Element
	inspectorResp ui.Element
	editorReq     ui.Element
	editorResp    ui.Element
	tablePercent  float32
	sidePercent   float32
	protoPercent  float32
	dirty         bool
	detail        captureInspectorState
}

// captureView is one tab over the capture list: the same traffic, its own
// conditions.
type captureView struct {
	compiled compiledSearch
	id       int
	traffic  trafficPresentation
	focus    []focusStep
	// Levels converted to a view survive Escape, but can still be removed explicitly.
	fixedDepth int
	// name is what the user called the view, and outranks every name the
	// view can give itself.
	name string
	// preset names the saved filter the conditions came from, if any.
	preset string
	captureConditions
	// Keep one successful filter per view, even across several zero-result edits.
	lastMatch captureConditions
	lastBody  string
	// body is this view's body condition. The app's own filter only ever saw
	// the 64 KiB heads of the bodies, so the view owns the deep one.
	body     string
	picked   int
	pickedID int
	// list is the table this view draws, kept for its focus and its reveal
	// across redraws and tab changes. rows is its list of rows, where a
	// view's place in the traffic is read and put back as views change.
	list ui.Element
	rows *ui.ListElement[int, int]
	// topRow is the first row the view showed when another took the list.
	// A view that has none yet follows the latest traffic.
	topRow int
	hasTop bool
	// reveal scrolls the tab into view once, when the view is new or chosen.
	reveal bool

	// A group keeps its rows, choice and inspector here while another group
	// has the app's mirrored fields.
	captureColumns
	// The body condition is read off the UI thread with one cache and one
	// search per view, so two groups can hold different queries at once.
	cache bodyCache
	run   *bodySearch
}

// bodyJob is what a body search needs from a flow, copied on the UI thread so
// the workers never read the flow list while a frame writes it.
type bodyJob struct {
	exchange         *condition.Exchange
	terms            *captureTerms
	reqType, resType string
	encoded          bool
	id               int
	reqHead          string
	reqFile          string
	reqSize          int
	reqError         string
	resHead          string
	resFile          string
	resSize          int
	resError         string
}

// bodyJobOf takes one flow's bodies, the files they spilled to and how long
// they are.
func bodyJobOf(f *flow) bodyJob {
	return bodyJob{
		id:      f.id,
		reqType: f.bodyContentType(false), resType: f.bodyContentType(true), encoded: f.resBinary,
		reqHead: f.reqBody, reqFile: f.reqFile, reqSize: f.reqSize,
		resHead: f.resBody, resFile: f.resFile, resSize: f.resSize,
		reqError: f.reqError, resError: f.resError,
	}
}

// bodyResult is one flow's answer: whether a side holds the needle, or why
// neither could be read.
type bodyResult struct {
	hit     captureHit
	id      int
	matched bool
	err     string
}

// bodyCache is what the deep body search has answered for one query, so no
// frame reads a file again.
type bodyCache struct {
	terms   captureTerms
	pending map[int]uint8
	hits    map[int]captureHit
	query   string
	matches map[int]bool
	errs    map[int]string
}

// bodySearch is one deep body search in flight: its query, how many flows it
// covers, the flows being read and the answers that have come back.
type bodySearch struct {
	query  string
	ctx    context.Context
	cancel context.CancelFunc
	notify func()

	// inflight holds the flows a worker is reading, so a frame that rebuilds
	// the rows does not hand the same flow to a second reader. The UI thread
	// alone touches it.
	inflight map[int]bool

	mu      sync.Mutex
	total   int
	results []bodyResult
	taken   int
}

// expect adds n flows to what the search covers.
func (s *bodySearch) expect(n int) {
	s.mu.Lock()
	s.total += n
	s.mu.Unlock()
}

// report keeps one answer and asks for a frame, so the UI thread can apply it.
func (s *bodySearch) report(r bodyResult) {
	s.mu.Lock()
	wake := len(s.results) == 0
	s.results = append(s.results, r)
	s.mu.Unlock()
	if wake {
		s.notify()
	}
}

// Transfer the batch to the UI without retaining past results for progress.
func (s *bodySearch) take() []bodyResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := s.results
	s.results = nil
	s.taken += len(fresh)
	return fresh
}

// progress is how many answers have come back of how many are expected.
func (s *bodySearch) progress() (done, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taken + len(s.results), s.total
}

// captureViews holds the capture views and the filters saved by name.
type captureViews struct {
	path   string
	views  []*captureView
	active int
	nextID int

	// groups holds the view ids shown in group 1 and group 2. An empty
	// second id means the window has one group. focus says which group's
	// conditions the app's fields mirror.
	groups [2]int
	split  bool
	focus  int
	// refreshing keeps a pass that rebuilds another group from asking for
	// every group again; a filter pass owns that decision. drawing marks the
	// build pass, when the table writes choice and scroll into the view's own
	// fields rather than into the app's mirrored ones.
	refreshing bool
	drawing    bool

	filters []savedCaptureFilter
	// problem is the last failure to read or write the saved filters. It is
	// shown, never turned into a claim that something was saved.
	problem string
	// note is what the saved filter dialog last did.
	note string

	// wrote is what was last put into the app's fields, so sync can tell an
	// edit from what the widgets were given.
	wrote captureConditions
	// rows is how many rows the last applyFilter left, so a frame that finds
	// another count knows something else rebuilt them without the body
	// condition.
	rows int

	// filterOpen edits the active view's status, header and body conditions.
	filterOpen bool
	editStatus string
	editHeader string
	editBody   string
	editTriage captureTriage
	editMatch  string

	// savedOpen edits the filters saved by name.
	savedOpen bool
	savedName string
	renaming  string
	// renamingView is the view whose row was double-clicked, and viewName
	// what the dialog holds meanwhile.
	renamingView int
	viewName     string

	// slotsCh bounds the body readers; it is made on the UI thread, before
	// any worker starts.
	slotsCh      chan struct{}
	mountedHits  map[*ui.Signal[captureHit]]hitBinding
	sourceCounts *ui.Signal[struct{}]
	// search is the reader the workers use; nil is the real one. Tests set it
	// to hold a search or fail it.
	search func(ctx context.Context, job bodyJob, needle string) (bool, error)
}

// init loads the saved filters from path and opens the first view. A file that
// cannot be read is reported in problem, not fatal: the window still works,
// without the filters it held.
func (v *captureViews) init(a *app, path string) {
	if len(v.views) > 0 {
		return
	}
	// No view's row has been double-clicked yet: 0 is a row.
	v.renamingView = -1
	v.path = path
	v.load(a)
	v.newView(a)
	if v.groups[0] == 0 {
		v.groups[0] = v.views[0].id
	}
	// The first view's row is at the top of the list: there is nothing to
	// scroll into view, and revealing it would scroll the scopes away in a
	// short window.
	v.views[0].reveal = false
}

// load reads the saved filters from the file.
func (v *captureViews) load(a *app) {
	v.filters = nil
	if v.path == "" {
		return
	}
	list, err := loadCaptureFilters(a.file(v.path))
	if err != nil {
		v.problem = locales.SavedCaptureFiltersProblem(err.Error())
		return
	}
	v.filters = list
}

// activeView is the view the app's fields belong to.
func (v *captureViews) activeView() *captureView {
	if v.active < 0 || v.active >= len(v.views) {
		return nil
	}
	return v.views[v.active]
}

// drawsRows says whether the sidebar lists the views. A lone view with no
// name, preset or conditions is the default view: "All requests" already
// names it, so its "View 1" row would only repeat the scope above it. Rows
// appear as soon as a second view exists or the one view is named or narrowed.
func (v *captureViews) drawsRows() bool {
	if len(v.views) != 1 {
		return true
	}
	view := v.views[0]
	return view.name != "" || view.preset != "" || view.summary() != ""
}

// label names a view: the name the user gave it, the filter it came from, or
// what it narrows to. A view that narrows to nothing is its place, since every
// other name would be the same on every empty view.
func (v *captureViews) label(i int) string {
	if i < 0 || i >= len(v.views) {
		return ""
	}
	view := v.views[i]
	if view.name != "" {
		return view.name
	}
	if view.preset != "" {
		return view.preset
	}
	if name := view.summary(); name != "" {
		return name
	}
	return locales.ViewNumber(i + 1)
}

func trafficScopeName(scope string) string {
	switch scope {
	case "errors":
		return locales.Errors()
	case "slow":
		return locales.Slow()
	case "pinned":
		return locales.Pinned()
	}
	return scope
}

// summary names a view by what it shows, in the order the field above the table
// reads it, as "api.example.com · 4xx". It is what a view is called until the
// user names it.
func (v *captureView) summary() string {
	c := v.captureConditions
	var parts []string
	if c.triage.Field.Name != "" {
		parts = append(parts, c.triage.Field.label())
	}
	if query := strings.TrimSpace(c.query); query != "" {
		parts = append(parts, query)
	}
	switch {
	case c.filter == "errors", c.filter == "slow", c.filter == "pinned":
		parts = append(parts, trafficScopeName(c.filter))
	default:
		if host, ok := strings.CutPrefix(c.filter, "host:"); ok {
			parts = append(parts, host)
		} else if client, ok := strings.CutPrefix(c.filter, "client:"); ok {
			parts = append(parts, client)
		}
	}
	for _, part := range []string{c.triage.Expression, c.status, c.header, c.triage.Host, c.triage.Endpoint, c.triage.Folder, c.triage.Client, v.body} {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	if c.triage.Duration != "" {
		parts = append(parts, locales.Duration()+" "+c.triage.Duration+" ms")
	}
	if c.chip != 0 && c.chip < len(captureKinds) {
		parts = append(parts, captureKinds[c.chip])
	}
	if c.activity.active() {
		parts = append(parts, c.activity.label())
	}
	name := strings.Join(parts, " · ")
	// A row is one line: a long search is shortened here, and the whole of
	// it stays in the view's own tooltip.
	if r := []rune(name); len(r) > 40 {
		name = string(r[:39]) + "…"
	}
	return name
}

// conditionsOf is what the app's fields say now.
func conditionsOf(a *app) captureConditions {
	return captureConditions{
		query: a.query, mode: a.queryMode, filter: a.filter, chip: a.chip,
		status: a.filterStatus, header: a.filterHeader, sort: a.sort,
		triage: a.filterTriage, any: a.filterAny, activity: a.activity,
	}
}

func (v *captureViews) rememberMatch(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	if len(a.flows) == 0 || !a.filtersActive() {
		view.lastMatch, view.lastBody = captureConditions{}, ""
	} else if len(a.visible) > 0 {
		view.lastMatch, view.lastBody = conditionsOf(a), view.body
	}
}

func (view *captureView) canRestoreMatch(now captureConditions) bool {
	if view == nil {
		return false
	}
	last := view.lastMatch
	last.sort = now.sort
	return last.filter != "" && (last != now || view.lastBody != view.body)
}

func (v *captureViews) restoreMatch(a *app) {
	view := v.activeView()
	view.captureConditions, view.body = view.lastMatch, view.lastBody
	view.sort, view.preset = a.sort, ""
	v.bind(a)
	v.applyFilter(a)
	v.persistWorkbench(a)
}

// bind puts the active view's conditions in the app's fields, so the widgets
// show them.
func (v *captureViews) bind(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	a.query, a.filter, a.chip = view.query, view.filter, view.chip
	a.queryMode = view.mode
	a.queryProblem = ""
	a.filterStatus, a.filterHeader = view.status, view.header
	a.filterTriage = view.triage
	a.filterAny = view.any
	a.activity = view.activity
	a.sort, a.picked = view.sort, view.picked
	a.pickedID = view.pickedID
	// The app's own body filter would match the 64 KiB heads only: the view
	// owns the deep one.
	a.filterBody = ""
	v.wrote = view.captureConditions
}

// sync takes what the widgets changed into the active view and, when that
// narrows the table differently, rebuilds the rows. Call it once a frame,
// before the view is drawn.
func (v *captureViews) sync(a *app) {
	if v.activeView() == nil {
		v.init(a, v.path)
	}
	view := v.activeView()
	if view == nil {
		return
	}
	now := conditionsOf(a)
	// A body typed into the app's own filter dialog belongs to this view; it
	// never reaches the app's head-only matching.
	body := a.filterBody
	a.filterBody = ""
	changed := now != v.wrote
	if body != "" && body != view.body {
		view.body = body
		changed = true
	}
	// Another pass over the rows, the app's own filter for one, would drop the
	// body condition: its count says so.
	if !changed && view.hasBodyFilter() && len(a.visible) != v.rows {
		changed = true
	}
	if !changed {
		view.sort, view.picked = a.sort, a.picked
		view.pickedID = a.pickedID
		return
	}
	view.captureConditions = now
	view.sort, view.picked = a.sort, a.picked
	v.wrote = now
	v.applyFilter(a)
	view.picked = a.picked
	view.pickedID = a.pickedID
}

// capture keeps what the widgets show in the active view, after the frame has
// drawn them. Call it once a frame, after the view.
func (v *captureViews) capture(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	view.captureConditions = conditionsOf(a)
	view.sort, view.picked = a.sort, a.picked
	if f, ok := a.current(); ok {
		a.pickedID = f.id
	} else {
		a.pickedID = 0
	}
	view.pickedID = a.pickedID
}

// activate makes view i the one the app's fields belong to.
func (v *captureViews) activate(a *app, i int) {
	if i < 0 || i >= len(v.views) || i == v.active {
		return
	}
	from := v.activeView()
	v.rememberScroll(from)
	v.active = i
	view := v.views[i]
	view.reveal = true
	v.bind(a)
	v.applyFilter(a)
	v.restoreScroll(view, from)
}

func (view *captureView) scrollToEnd() {
	if view != nil && view.rows != nil {
		view.rows.ScrollToEnd()
	}
}

// rememberScroll keeps where the view's list is before another shows it.
func (v *captureViews) rememberScroll(view *captureView) {
	if view == nil || view.rows == nil || !view.rows.Valid() {
		return
	}
	first, _ := view.rows.Visible()
	view.topRow, view.hasTop = first, true
}

// restoreScroll puts a view back where it was, or at the latest traffic
// when it has no place of its own yet: the list is one element across views,
// so another view's offset would otherwise show.
func (v *captureViews) restoreScroll(view, from *captureView) {
	if view == nil {
		return
	}
	// The list is one element whichever view draws it, and a view that has
	// not drawn yet has no handle: the list the last view drew is the one
	// to move.
	rows := view.rows
	if rows == nil || !rows.Valid() {
		if from == nil || from.rows == nil || !from.rows.Valid() {
			return
		}
		rows = from.rows
	}
	view.rows = rows
	if view.hasTop {
		rows.ScrollTo(view.topRow, style.Start)
		return
	}
	rows.ScrollToEnd()
}

// newView adds a view with nothing narrowed and makes it the active one.
func (v *captureViews) newView(a *app) {
	from := v.activeView()
	v.rememberScroll(from)
	view := v.addView(a, savedCaptureFilter{Filter: "all"}, "")
	view.captureConditions.sort = a.sort
	v.bind(a)
	v.applyFilter(a)
	v.restoreScroll(view, from)
}

// addView appends a view carrying the conditions of filter and makes it the
// active one. Split-right uses it to copy the current view; new view calls it
// with an unfiltered set.
func (v *captureViews) addView(a *app, filter savedCaptureFilter, body string) *captureView {
	v.nextID++
	view := &captureView{
		id:                v.nextID,
		reveal:            true,
		chosen:            ui.NewSet[int](),
		captureConditions: conditionsFromFilter(filter, a.sort),
		body:              body,
	}
	if view.filter == "" {
		view.filter = "all"
	}
	v.views = append(v.views, view)
	v.active = len(v.views) - 1
	return view
}

// savedFilter names a view's conditions by its stable id, the form the
// workbench keeps them in settings.json.
func (v *captureView) savedFilter() savedCaptureFilter {
	f := v.saved(strconv.Itoa(v.id))
	f.Name = strconv.Itoa(v.id)
	return f
}

// closeView drops view i. The last view stays: the table always has one.
func (v *captureViews) closeView(a *app, i int) {
	if len(v.views) <= 1 || i < 0 || i >= len(v.views) {
		return
	}
	v.capture(a)
	v.stopViewSearch(v.views[i])
	v.views = slices.Delete(v.views, i, i+1)
	if i < v.active {
		v.active--
	}
	if v.active >= len(v.views) {
		v.active = len(v.views) - 1
	}
	v.views[v.active].reveal = true
	v.bind(a)
	v.applyFilter(a)
}

// applyFilter rebuilds the visible rows with the app's own fast conditions,
// which stay exactly as they were, and then with the active view's body
// condition.
func (v *captureViews) applyFilter(a *app) {
	if v.activeView() == nil {
		a.applyFilter()
		return
	}
	// The app's own body filter matches the 64 KiB heads only: the view owns
	// the deep one, so the app never sees it.
	a.filterBody = ""
	a.applyFilter()
	v.narrowBorrowed(a)
}

// narrow drops the rows the active view's body condition rules out from the
// rows the app's own filter built, and starts reading the bodies it does not
// know yet. Rows whose bodies are still being read stay hidden until the
// answer comes back, so the table never shows a row that does not match.
//
// Hook it at the end of app.applyFilter: every pass over the rows then keeps
// the body condition, and a fast condition that changes does not show the
// rows the body rules out for a frame.
func (v *captureViews) narrow(a *app) {
	a.visible = v.narrowView(a, v.activeView(), a.visible)
	v.rows = len(a.visible)
}

func (view *captureView) hasBodyFilter() bool {
	return view != nil && (strings.TrimSpace(view.body) != "" || view.triage.Field.body())
}

// narrowView filters candidates in place. An annotation supplies just the
// edited rows, sharing the full pass's cache and outstanding reads.
func (v *captureViews) narrowView(a *app, view *captureView, rows []int) []int {
	if view == nil {
		return rows
	}
	defer v.publishHits(view)
	terms := a.captureTerms(view)
	if terms.free == "" && !terms.hasBody() {
		v.stopViewSearch(view)
		view.cache = bodyCache{}
		return rows
	}
	if view.cache.terms != terms {
		v.stopViewSearch(view)
		view.cache = bodyCache{terms: terms, hits: make(map[int]captureHit), matches: make(map[int]bool), errs: make(map[int]string)}
		if terms.free != "" || terms.expr != nil {
			view.cache.pending = make(map[int]uint8, len(rows))
		}
	}
	kept := rows[:0]
	var jobs []bodyJob
	// All rows share the same immutable search except for two conditions
	// that may already have matched in metadata. Cache just their mask.
	const (
		contentHit uint8 = 1 << iota
		freeHit
	)
	variants := [4]captureTerms{terms, terms, terms, terms}
	for i := range variants {
		if uint8(i)&contentHit != 0 {
			variants[i].body, variants[i].field = "", fieldMatch{}
		}
		if uint8(i)&freeHit != 0 {
			variants[i].free = ""
		}
	}
	anyContent := terms.any && (terms.body != "" || terms.field.body())
	// Body-only comparisons use ReadBody. Do not build or retain an
	// exchange per flow when none of its metadata is used.
	var empty condition.Exchange
	metadata, reqHeaders, resHeaders := false, false, false
	if e := terms.expr; e != nil {
		metadata = slices.ContainsFunc(condition.Fields, func(f condition.Field) bool { return !f.Body && e.UsesField(f.Path) })
		reqHeaders, resHeaders = e.UsesField("request.header."), e.UsesField("response.header.")
	}
	// Resolve tiny captures during the same keystroke, but never read a
	// file here or let the amount scanned grow with the size of a session.
	inlineBytes := 32 << 10
	for _, at := range rows {
		f := &a.flows[at]
		var mask uint8
		if anyContent {
			if matched, _ := a.matchesContent(f); matched {
				mask |= contentHit
			}
		}
		if terms.free != "" {
			if hit := metadataHit(f, terms.free); hit.field != "" {
				view.cache.hits[f.id] = hit
				mask |= freeHit
			}
		}
		pending := &variants[mask]
		if pending.free == "" && !pending.hasBody() {
			kept = append(kept, at)
			continue
		}
		// Editing a note or another filter can change which terms still
		// need a body match, even when the search text stays the same.
		if view.run != nil && view.run.inflight[f.id] {
			continue
		}
		if pending.free != "" && !pending.hasBody() && f.reqFile == "" && f.resFile == "" && f.reqSize == 0 && f.resSize == 0 && f.reqBody == "" && f.resBody == "" && f.reqError == "" && f.resError == "" {
			continue
		}
		if view.cache.pending != nil {
			if old, known := view.cache.pending[f.id]; known && old != mask {
				delete(view.cache.matches, f.id)
				delete(view.cache.errs, f.id)
			}
			view.cache.pending[f.id] = mask
		}
		if matched, known := view.cache.matches[f.id]; known {
			if matched {
				kept = append(kept, at)
			}
			continue
		}
		if _, unreadable := view.cache.errs[f.id]; unreadable {
			continue
		}
		job := bodyJobOf(f)
		job.terms = pending
		if metadata {
			x := exchangeOf(f)
			if f.live && reqHeaders {
				x.RequestHeader = x.RequestHeader.Clone()
			}
			if f.live && resHeaders {
				x.ResponseHeader = x.ResponseHeader.Clone()
			}
			job.exchange = &x
		} else if pending.expr != nil {
			job.exchange = &empty
		}
		if pending.free != "" && !pending.hasBody() && job.reqFile == "" && job.resFile == "" && len(rows) <= 64 && len(job.reqHead)+len(job.resHead) <= inlineBytes {
			inlineBytes -= len(job.reqHead) + len(job.resHead)
			hit, err := job.match(context.Background())
			if err != nil {
				view.cache.errs[f.id] = err.Error()
			} else if hit.field != "" {
				view.cache.hits[f.id] = hit
				kept = append(kept, at)
			}
			continue
		}
		if jobs == nil {
			jobs = make([]bodyJob, 0, len(rows))
		}
		jobs = append(jobs, job)
	}
	v.startSearch(a, view, view.body, jobs)
	return kept
}

// Drain only a ready batch. Hidden views keep their cache but must not
// publish into the current pane. A row may already match via a new note.
func (v *captureViews) drain(a *app) {
	for _, view := range v.views {
		s := view.run
		if s == nil {
			continue
		}
		var rows []int
		for _, r := range s.take() {
			delete(s.inflight, r.id)
			i, ok := a.flowPosition(r.id)
			if !ok {
				continue
			}
			rows = append(rows, i)
			if _, current := view.cache.pending[r.id]; view.cache.pending != nil && !current {
				continue // the annotation changed while this snapshot was being read
			}
			if r.err != "" {
				view.cache.errs[r.id] = r.err
				continue
			}
			view.cache.matches[r.id] = r.matched
			if r.hit.field != "" {
				view.cache.hits[r.id] = r.hit
			}
		}
		if len(rows) == 0 || view.body != s.query || !slices.Contains(v.groupViews(), view) {
			continue
		}
		v.withView(a, view, func() {
			match, order := a.captureSearch(), a.rowOrder()
			rows = slices.DeleteFunc(rows, func(i int) bool {
				_, visible := slices.BinarySearchFunc(a.activityRows, i, order)
				return visible || !a.shows(&a.flows[i], match)
			})
			if hits := v.narrowView(a, view, rows); len(hits) > 0 {
				a.mergeVisibleRows(hits)
			}
		})
		// withView writes back only borrowed groups. The focused table also
		// reads its own slice, whose length just changed.
		if v.split && view == v.activeView() {
			v.captureGroupFields(a, view)
		}
		v.rows = len(a.visible)
	}
}

// stopSearch cancels the searches in flight. Their answers are dropped.
func (v *captureViews) stopSearch() {
	for _, view := range v.views {
		v.stopViewSearch(view)
	}
}

func (v *captureViews) stopViewSearch(view *captureView) {
	if view == nil {
		return
	}
	if view.run != nil {
		view.run.cancel()
		view.run = nil
	}
}

// slots is the readers' semaphore, made before the workers start.
func (v *captureViews) slots() chan struct{} {
	if v.slotsCh == nil {
		v.slotsCh = make(chan struct{}, bodyWorkers)
	}
	return v.slotsCh
}

// startSearch reads the bodies the active view still needs an answer for, at
// most bodyWorkers files at a time, cancellable by the next query.
func (v *captureViews) startSearch(a *app, view *captureView, query string, jobs []bodyJob) {
	if len(jobs) == 0 || view == nil {
		return
	}
	s := view.run
	if s == nil || s.query != query {
		v.stopViewSearch(view)
		ctx, cancel := context.WithCancel(context.Background())
		s = &bodySearch{query: query, ctx: ctx, cancel: cancel, inflight: make(map[int]bool, len(jobs)),
			notify: func() { a.workerReady(captureSearchReady) }}
		view.run = s
	}
	for i := range jobs {
		s.inflight[jobs[i].id] = true
	}
	s.expect(len(jobs))
	slots := v.slots()
	debounce := view.cache.terms.free != "" || view.cache.terms.expr != nil
	var next atomic.Int64
	a.pruneFinishedWorkers()
	for range min(len(jobs), bodyWorkers) {
		done := make(chan struct{})
		a.closingWorkers = append(a.closingWorkers, done)
		go guarded(func() {
			defer close(done)
			if debounce {
				select {
				case <-time.After(180 * time.Millisecond):
				case <-s.ctx.Done():
					return
				}
			}
			for {
				i := int(next.Add(1)) - 1
				if i >= len(jobs) || s.ctx.Err() != nil {
					return
				}
				job := jobs[i]
				hit, err := v.read(s.ctx, job, query, slots)
				if s.ctx.Err() != nil {
					// The query changed under us: the answer is not wanted.
					return
				}
				result := bodyResult{id: job.id, matched: hit.field != "", hit: hit}
				if err != nil {
					result.err = err.Error()
				}
				s.report(result)
			}
		})
	}
}

// read searches one flow's bodies, holding one of the readers' slots.
func (v *captureViews) read(ctx context.Context, job bodyJob, needle string, slots chan struct{}) (captureHit, error) {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return captureHit{}, ctx.Err()
	}
	defer func() { <-slots }()
	if v.search != nil {
		ok, err := v.search(ctx, job, needle)
		if ok {
			return captureHit{"body", needle}, nil
		}
		return captureHit{}, err
	}
	return job.match(ctx)
}

// searchBody reports whether either side of the exchange holds needle. The
// sides are searched one after the other, never joined: a needle that straddles
// the end of the request and the start of the response does not match.
func searchBody(ctx context.Context, job bodyJob, needle string) (bool, error) {
	job.terms = &captureTerms{body: needle}
	hit, err := job.match(ctx)
	return hit.field != "", err
}

// bodySideContains searches one side of the exchange. A spilled side is read
// from its file, all of it; the head is not a fallback when the file is gone,
// because it is not the body the user filtered for, and a head that is shorter
// than the body it stands for is reported rather than searched.
func bodySideContains(ctx context.Context, head, file string, size int, needle string, chunk int) (bool, error) {
	switch {
	case file != "":
		info, err := os.Stat(file)
		if err != nil {
			return false, err
		}
		if info.Size() < int64(size) {
			return false, errors.New(locales.ProblemBodyFilePartial(int(info.Size()), size))
		}
		return fileContains(ctx, file, needle, chunk)
	case size > len(head):
		return false, errors.New(locales.ProblemBodyPartial(len(head), size))
	}
	return bytes.Contains(fold(nil, []byte(head)), fold(nil, []byte(needle))), nil
}

// fileContains reports whether the whole file holds needle, read in chunks of
// chunk bytes: no preview limit applies, so a match may sit past any of them.
func fileContains(ctx context.Context, path, needle string, chunk int) (bool, error) {
	if needle == "" {
		return true, nil
	}
	if chunk <= 0 {
		chunk = bodyChunk
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	folded := fold(nil, []byte(needle))
	// A match may span two reads: keep enough of the tail, in the bytes of the
	// file, for the longest match and for the rune a read may cut. A needle of
	// n bytes folds from at most n runes of at most four bytes each.
	overlap := 4*len(needle) + 8
	buf := make([]byte, chunk)
	var carry, window, scratch []byte
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n, err := f.Read(buf)
		if n > 0 {
			window = append(append(window[:0], carry...), buf[:n]...)
			end := wholeRunes(window)
			scratch = fold(scratch, window[:end])
			if bytes.Contains(scratch, folded) {
				return true, nil
			}
			start := max(0, end-overlap)
			for start < end && !utf8.RuneStart(window[start]) {
				start++
			}
			carry = bytes.Clone(window[start:])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
	}
}

// fold lowercases src one rune at a time, so a needle matches the same way
// wherever a chunk boundary falls, and non-ASCII letters match in either case.
func fold(dst, src []byte) []byte {
	dst = dst[:0]
	for len(src) > 0 {
		r, size := utf8.DecodeRune(src)
		src = src[size:]
		dst = utf8.AppendRune(dst, unicode.ToLower(r))
	}
	return dst
}

// wholeRunes is where the whole runes of b end: a read that cut one leaves it
// to the next window.
func wholeRunes(b []byte) int {
	for i := 1; i <= utf8.UTFMax && i <= len(b); i++ {
		if !utf8.RuneStart(b[len(b)-i]) {
			continue
		}
		if r, size := utf8.DecodeRune(b[len(b)-i:]); r == utf8.RuneError && size == 1 {
			return len(b) - i
		}
		return len(b)
	}
	return len(b)
}

// status is what the capture header says about the body search: what it is
// reading, or what it could not read, and whether that is a failure. Empty
// when there is nothing to say.
func (v *captureViews) status() (text string, failure bool) {
	return bodySearchStatus(v.views)
}

func bodySearchStatus(views []*captureView) (text string, failure bool) {
	var errors int
	for _, view := range views {
		if s := view.run; s != nil {
			if done, total := s.progress(); done < total {
				return locales.SearchingBodies(done, total), false
			}
		}
		errors += len(view.cache.errs)
	}
	if errors > 0 {
		return locales.BodiesNotReadInFull(errors), true
	}
	return "", false
}

// bodyFilter is the active view's body condition, for a status bar that says
// what is narrowing the table.
func (v *captureViews) bodyFilter() string {
	if view := v.activeView(); view != nil {
		return view.body
	}
	return ""
}

// clearFilters drops the active view's content conditions, the body included,
// which the app's own clear cannot reach.
func (v *captureViews) clearFilters(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	view.status, view.header, view.body = "", "", ""
	view.triage = captureTriage{}
	view.any = false
	v.bind(a)
	v.applyFilter(a)
	v.persistWorkbench(a)
	a.done(locales.FiltersCleared(

	// resetFilters clears every condition in this view, not in other views or
	// in the saved filter library. Sorting and the view itself stay in place.
	))
}

func (v *captureViews) resetFilters(a *app) {
	if view := v.activeView(); view != nil {
		view.focus, view.fixedDepth = nil, 0
	}
	a.query, a.filter, a.chip = "", "all", 0
	a.queryMode = ""
	a.queryProblem = ""
	a.activity = activityRange{}
	v.capture(a)
	v.clearFilters(a)
}

// Header filtering has the same case-insensitive contains contract as the
// dialog. Never move a credential into the always-visible, saveable chips.
func (a *app) headerFilterMenu(m *ui.Menu, cc customColumn, selected string, values []string) {
	m.EditItems()
	name := cc.Name
	if name == "" || strings.ContainsAny(name, " :\r\n{}") {
		return
	}
	m.Item(locales.MatchesRequestOrResponseHeaders()).Disabled(true)
	filter := func(expr string) {
		a.openPageTab(pageLive, tabOpen{})
		a.filterHeader = expr
	}
	m.Item(locales.HeaderExistsNamed(name)).OnClick(act(func() { filter(name) }))
	if !a.safeField(name, selected) {
		m.Item(locales.CredentialValuesAreNotAdded()).Disabled(true)
		return
	}
	for i, value := range values {
		if value != "" && (value == selected || a.safeField(name, value)) {
			m.Item(locales.ContainsValue(i+1, clamp(value, 50))).OnClick(act(func() { filter(name + ": " + value) }))
		}
	}
	if strings.TrimSpace(selected) != "" {
		a.valueFilters(m, cc, selected)
	}
	a.fieldColumn(m, cc)
}

// statusDetail says why a body could not be read, for a tooltip.
func (v *captureViews) statusDetail() string {
	return bodySearchDetail(v.views)
}

func bodySearchDetail(views []*captureView) string {
	var parts []string
collect:
	for _, view := range views {
		for _, err := range view.cache.errs {
			parts = append(parts, err)
			if len(parts) == 3 {
				break collect
			}
		}
	}
	slices.Sort(parts)
	return strings.Join(parts, "\n")
}

// openFilter shows the active view's content conditions.
func (v *captureViews) openFilter(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	v.editStatus, v.editHeader, v.editBody = view.status, view.header, view.body
	v.editTriage = view.triage
	v.editMatch = "All (AND)"
	if view.any {
		v.editMatch = "Any (OR)"
	}
	v.filterOpen = true
}

// openSaved shows the saved filters, and the name they are saved under.
func (v *captureViews) openSaved(a *app) {
	v.capture(a)
	v.savedOpen = true
	v.problem = ""
	v.note = ""
	v.renaming = ""
	v.savedName = v.label(v.active)
}

// rows is the saved-views part of the sidebar, in the traffic region: the
// views of this session, the filters saved by name, and the two actions that
// manage them. They narrow the list above rather than choose a place in the
// window, so the view that is on carries an accent mark and no selection.
func (v *captureViews) sidebar(t *ui.Theme, a *app) {
	if v.activeView() == nil {
		v.init(a, v.path)
	}
	// Views have their own heading, as Sources and Sessions do. The rows below it choose a
	// view and take the source rows' height; there is no "New view" row
	// that reads like a view.
	uikit.SidebarHeading(locales.Views(), nil, func() {
		ui.Show(derive(a.filtersActive).Get, func() {
			uikit.RowIconButton(locales.SaveFilter(), locales.SaveFilter(), saveIcon).OnClick(act(func() { v.openSaved(a) }))
		})
		uikit.RowIconButton(locales.NewView(), locales.ANewViewWithIts(), plusIcon).OnClick(act(func() {
			v.capture(a)
			v.newView(a)
		}))
	})
	// A view's row follows its name, its place among the views and whether
	// it is the one on; the list itself is made anew as views come and go.
	ui.For(collectionValues(func() []*captureView {
		if !v.drawsRows() {
			return nil
		}
		return v.views
	}), func(view *captureView) string {
		// The name is part of the key: a renamed view, or one whose
		// default name moved with its place, makes its row again.
		return strconv.Itoa(view.id) + ":" + v.label(v.index(view))
	}, func(view *captureView) {
		name := v.label(v.index(view))
		chosen := derive(func() bool { return v.activeView() == view }).Get
		b := uikit.SidebarButton(name, locales.IndependentFiltersSelectionAndScroll(), layersIcon, chosen).
			Label(locales.CaptureViewNamed(name))
		// The way out of a view is the row's own: it shows under the
		// pointer or the keyboard's focus, and keeps its room so the
		// name never moves when it comes and goes.
		b.OnClick(act(func() {
			if i := v.index(view); i >= 0 {
				v.capture(a)
				v.activate(a, i)
			}
		}))
		// A double click names the view: the row already says what it
		// narrows to, so the name is only needed when the user has one.
		b.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
				act(func() { v.renamingView, v.viewName = v.index(view), view.name })()
			}
		})
		// A view new or chosen by the keys is brought into sight once.
		ui.Watch(observeField(&view.reveal).Get, func(on, _ bool) {
			if !on {
				return
			}
			view.reveal = false
			b.ScrollIntoView(ui.ScrollIntoViewOptions{})
		})
		// The way out comes with the second view and goes with the last.
		b.Children(func() {
			ui.Show(observeValue(func() bool { return len(v.views) > 1 }), func() {
				close := uikit.RowIconButton(locales.CloseViewNamed(name), locales.CloseThisView(), closeIcon)
				// The chosen view keeps its close action in sight: the row
				// is the one being worked in, and a control that waits for
				// the pointer would hide from the keyboard.
				hovered := ui.NewSignal(false)
				b.OnHover(hovered.Set)
				close.Style(style.Dynamic(func() style.Attr {
					if chosen() || hovered.Get() || b.FocusWithin() {
						return style.Attr{}
					}
					return style.Opacity(0)
				}))
				close.OnClick(act(func() {
					v.capture(a)
					if i := v.index(view); i >= 0 {
						v.closeView(a, i)
					}
				}))
			})
		})
	})
	ui.Show(observeValue(func() bool { return len(v.filters) > 0 }).Get, func() {
		uikit.Label(locales.SavedFilters2()).Style(style.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)))
	})
	ui.For(collectionValues(func() []savedCaptureFilter { return v.filters }), func(f savedCaptureFilter) string { return f.Name }, func(f savedCaptureFilter) {
		name := f.Name
		active := derive(func() bool {
			view := v.activeView()
			return view != nil && view.saved(name) == f
		}).Get

		b := uikit.SidebarButton(name, locales.ApplySavedConditions(), filterIcon, active).
			Label(locales.QuickFilterNamed(name))
		b.OnClick(act(func() {
			if active() {
				v.resetFilters(a)
				return
			}
			v.applySaved(a, name)
		}))
	})
	if note, _ := v.status(); note != "" {
		uikit.Tip(uikit.Caption(derive(func() string { n, _ := v.status(); return n }).Get).Style(style.Dynamic(func() style.Attr {
			_, fail := v.status()
			if fail {
				return style.TextColor(style.Palette.Danger)
			}
			return style.TextColor(style.Palette.TextMuted)
		})), v.statusDetail()).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
	}
}

// modals draws the view's two dialogs: the conditions of the view being
// filtered, and the filters saved by name. Call it once a frame, beside the
// app's other dialogs.
func (v *captureViews) modals(t *ui.Theme, a *app) {
	v.filterModal(t, a)
	v.savedModal(t, a)
	v.renameViewModal(t)
}

// Keep the expression editable as written, including pasted comparisons and
// compound text queries. Only offer a prefix change for a single operand.
func filterOperator(value *string, name, fallback string, operators []string) *ui.Signal[string] {
	compound := func(raw string) bool {
		return fallback != "" && (strings.HasPrefix(raw, "!") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "^") || len(tokenizeQuery(raw)) > 1)
	}
	parts := func(raw string) (string, string) {
		if compound(raw) {
			return "", raw
		}
		for _, op := range operators {
			if rest, ok := strings.CutPrefix(raw, op); ok && rest != "" && !strings.ContainsAny(rest[:1], "=~<>") {
				return op, rest
			}
		}
		return "", raw
	}
	op, rest := parts(*value)
	input := ui.NewSignal(rest)
	selected := ui.NewSignal(op)
	def := cmp.Or(fallback, "=")
	choice := following(func() string {
		raw := input.Get()
		if compound(raw) {
			return ""
		}
		if typed, _ := parts(raw); typed != "" {
			return typed
		}
		return cmp.Or(selected.Get(), def)
	}, func(op string) {
		_, rest := parts(input.Peek())
		input.Set(rest)
		selected.Set(op)
	})
	ui.Watch(func() string {
		raw := input.Get()
		if raw == "" || compound(raw) {
			return raw
		}
		if typed, _ := parts(raw); typed != "" {
			return raw
		}
		return selected.Get() + raw
	}, func(expr, _ string) {
		if *value != expr {
			*value = expr
			changed()
		}
	})
	uikit.SelectLabels(choice, operators, func(op string) string {
		switch op {
		case "":
			return locales.Matches()
		case "~":
			return locales.Contains()
		case "=":
			return locales.Equals()
		case ">=":
			return "≥"
		case "<=":
			return "≤"
		}
		return op
	}).Label(name+": "+locales.Matches()).Disabled(func() bool { return compound(input.Get()) }).Style(style.MinWidth(0), style.Width(uikit.WidthFieldWide/2))
	return input
}

// filterModal narrows the active view by status, header and body, beside the
// search box which matches the URL. The body is searched in full, on both
// sides, spilled bodies included.
func (v *captureViews) filterModal(t *ui.Theme, a *app) {
	open := bindField(&v.filterOpen)
	uikit.Modal(open, locales.FilterNamed(v.label(v.active)), func() {
		// The reset confirmation can cover Apply on short windows.
		ui.Current().CloseToast(locales.FiltersCleared())
		// Everything the dialog edits is read as the reader types; only the
		// profile itself decides what the form offers.
		problem := func() string {
			bad := ""
			if folder := v.editTriage.Folder; folder != "" {
				if issue := checkFolder(folder); issue != "" {
					return issue
				}
			}
			if operation := strings.TrimSpace(v.editTriage.Operation); operation != "" {
				bad = checkOperation(operation)
			}
			for _, expr := range []string{v.editTriage.Host, v.editTriage.Client, v.editTriage.Note} {
				if _, text := parseTextExpr(expr, '='); text != "" {
					bad = text
				}
			}
			for _, value := range []string{v.editTriage.Duration, v.editTriage.Size} {
				if _, valid := numericCondition(0, value); !valid {
					bad = locales.UseANonNegativeInteger()
				}
			}
			for part := range strings.SplitSeq(v.editStatus, ",") {
				if strings.TrimSpace(part) != "" {
					if _, _, ok := statusBounds(part); !ok {
						bad = locales.UseHttpStatusCodes100()
						break
					}
				}
			}
			return bad
		}
		size := ui.Current().Size()
		ui.Column().Style(style.Width(func() float32 {
			return min(560, size.Get().Width-2*(uikit.WindowMargin+uikit.DialogPadding))
		}), style.MaxHeight(func() float32 { return size.Get().Height - 2*(uikit.WindowMargin+uikit.DialogPadding) }), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				title := locales.FilterNamed(v.label(v.active))
				uikit.Tip(uikit.DialogTitle(title), title).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				match := uikit.SelectLabels(bindField(&v.editMatch), []string{"All (AND)", "Any (OR)"}, optionLabel).Label(locales.FilterCombination())
				uikit.Tip(match, locales.MatchPopulatedFields()).Style(style.Width(uikit.WidthPicker), style.NoShrink(true))
			})
			issue := derive(problem)
			hint := uikit.Meta(func() string { return cmp.Or(issue.Get(), locales.SearchSidebarProtocolAndTime()) })
			uikit.Tip(hint, locales.HostAndAppMatchExactly()).Style(style.When(func() bool { return issue.Get() != "" }, style.TextColor(style.Palette.Danger)))
			uikit.PaneScroll().Style(style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				q := &v.editTriage
				for _, field := range []struct {
					name, label, op, example string
					value                    *string
				}{
					{locales.Status(), locales.FilterStatus(), locales.Matches(), locales.N4xx5xx(), &v.editStatus},
					{locales.Method(), locales.FilterMethod(), locales.Matches(), "GET, POST", &q.Method},
					{locales.Host(), locales.FilterHost(), "=", "api.example.com", &q.Host},
					{locales.CapturePathScope(), locales.CapturePathScope(), "path", "api.example.com/v1/", &q.Endpoint},
					{locales.App(), locales.FilterApp(), "=", locales.Browser(), &q.Client},
					{locales.Header(), locales.Header(), locales.Contains(), "content-type: json", &v.editHeader},
					{locales.Body(), locales.BodyContains(), locales.Contains(), `"error":`, &v.editBody},
					{locales.Duration() + " · ms", "Duration (ms)", "", "500", &q.Duration},
					{locales.ResponseSize() + " (B)", "Response size (bytes)", "", "1024", &q.Size},
					{locales.Note(), locales.FilterNote(), "~", locales.CaseInsensitiveText(), &q.Note},
					{locales.GraphqlOperation(), locales.FilterGraphqlOperation(), locales.Equals(), locales.Search2(), &q.Operation},
				} {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.NoShrink(true)).Children(func() {
						label := uikit.Body(field.name).Style(style.Width(uikit.WidthWide/2), style.SingleLine(true))
						if field.value == &q.Operation {
							uikit.Tip(label.Label(locales.GraphqlOperationExactCaseSensitive()), locales.OnlyVerifiedSelectedOperationsMatch())
						}
						var input *ui.Signal[string]
						switch field.op {
						case "":
							input = filterOperator(field.value, field.name, "", []string{">=", "<=", ">", "<", "="})
						case "=", "~":
							input = filterOperator(field.value, field.name, field.op, []string{"=", "~"})
						case "path":
							initial := locales.CaptureExactMode()
							if q.Folder != "" {
								initial = locales.CaptureFolderMode()
							}
							mode := ui.NewSignal(initial)
							uikit.Select(mode, []string{locales.CaptureExactMode(), locales.CaptureFolderMode()}).Label(field.name+": "+locales.Matches()).Style(style.MinWidth(0), style.Width(uikit.WidthFieldWide/2))
							input = ui.NewSignal(cmp.Or(q.Folder, q.Endpoint))
							ui.Watch(func() [2]string { return [2]string{mode.Get(), strings.TrimSpace(input.Get())} }, func(pair, _ [2]string) {
								if pair[0] == locales.CaptureFolderMode() {
									q.Folder, q.Endpoint = pair[1], ""
								} else {
									q.Endpoint, q.Folder = pair[1], ""
								}
								changed()
							})
						case locales.Matches():
							input = bindField(field.value)
							choices := []string{"1xx", "2xx", "3xx", "4xx", "5xx", ">=400"}
							if field.value == &q.Method {
								choices = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
							}
							preset := uikit.ToolbarSelect(locales.Choose(), func(m *ui.Menu) {
								for _, choice := range choices {
									m.Item(choice).Checked(input.Peek() == choice).OnClick(func() { input.Set(choice) })
								}
							}).Label(locales.CapturePresets(field.name))
							uikit.FieldFace(preset).Style(style.Width(uikit.WidthFieldWide/2), style.Justify(style.SpaceBetween), style.Padding(0, t.Space(uikit.SpaceM)))
						default:
							input = bindField(field.value)
							uikit.Meta(field.op).Style(style.Width(uikit.WidthFieldWide/2), style.Padding(0, t.Space(uikit.SpaceM)))
						}
						uikit.Input(input).Placeholder(field.example).Label(field.label).Style(style.Grow(1), style.MinWidth(0))
						uikit.RowIconButton(locales.QueryRemoveLabel(field.name), locales.RemoveCondition(), closeIcon).
							Disabled(func() bool { return input.Get() == "" }).OnClick(func() { input.Set("") })
					})
				}
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.NoShrink(true)).Children(func() {
					uikit.Body(locales.Color()).Style(style.Width(uikit.WidthWide / 2))
					colors := []string{"Any", "Marked"}
					for _, color := range uikit.MarkColors {
						colors = append(colors, color.Name)
					}
					chosen := following(func() string { return cmp.Or(q.Color, "Any") }, func(color string) {
						if color == "Any" {
							color = ""
						}
						q.Color = color
					})
					uikit.SelectLabels(chosen, colors, optionLabel).Label(locales.FilterColor()).Style(style.Grow(1))
					uikit.RowIconButton(locales.QueryRemoveLabel(locales.Color()), locales.RemoveCondition(), closeIcon).
						Disabled(observeValue(func() bool { return q.Color == "" }).Get).OnClick(act(func() { q.Color = "" }))
				})
			})
			if note, _ := v.status(); note != "" {
				uikit.Tip(uikit.Caption(derive(func() string { n, _ := v.status(); return n }).Get).Style(style.Dynamic(func() style.Attr {
					_, fail := v.status()
					if fail {
						return style.TextColor(style.Palette.Danger)
					}
					return style.TextColor(style.Palette.TextMuted)
				})), v.statusDetail())
			}
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Justify(style.End)).Children(func() {
				uikit.SecondaryButton(locales.Clear()).OnClick(act(func() {
					v.editStatus, v.editHeader, v.editBody = "", "", ""
					v.editTriage = captureTriage{}
					v.editMatch = "All (AND)"
					v.commitFilter(a)
					v.filterOpen = false
				}))
				ui.Spacer()
				uikit.SecondaryButton(locales.SaveFilter()).Disabled(func() bool { return issue.Get() != "" }).OnClick(act(func() {
					v.commitFilter(a)
					v.filterOpen = false
					v.openSaved(a)
				}))
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { v.filterOpen = false }))
				uikit.PrimaryButton(locales.Apply()).Disabled(func() bool { return issue.Get() != "" }).
					OnClick(act(func() {
						v.commitFilter(a)
						v.filterOpen = false
					}))
			})
		})
	})
}

// commitFilter puts the conditions the dialog holds in the active view.
func (v *captureViews) commitFilter(a *app) {
	view := v.activeView()
	if view == nil {
		return
	}
	view.status = strings.TrimSpace(v.editStatus)
	view.header = strings.TrimSpace(v.editHeader)
	view.body = v.editBody
	view.triage = v.editTriage
	view.any = v.editMatch == "Any (OR)"
	view.triage.Host = strings.TrimSpace(view.triage.Host)
	view.triage.Client = strings.TrimSpace(view.triage.Client)
	view.triage.Method = strings.TrimSpace(view.triage.Method)
	view.triage.Operation = strings.TrimSpace(view.triage.Operation)
	v.bind(a)
	v.applyFilter(a)
	v.persistWorkbench(a)
	if strings.TrimSpace(view.body) != "" {
		a.inform(locales.BodyFilter(strconv.Quote(strings.TrimSpace(view.body))))
	}
}

// savedModal lists the filters saved by name: each can be applied to the
// active view, renamed or deleted, and the active view's conditions can be
// saved under the name typed.
func (v *captureViews) savedModal(t *ui.Theme, a *app) {
	open := bindField(&v.savedOpen)
	// A dialog closed by Escape or a press outside must forget the filter it
	// was renaming, as closing it by its button does.
	first := true
	ui.Watch(open.Get, func(on, _ bool) {
		if first {
			first = false
			return
		}
		if !on {
			v.renaming = ""
			changed()
		}
	})
	uikit.Modal(open, locales.SavedCaptureFilters(), func() {
		size := ui.Current().Size()
		ui.Column().Style(style.Width(func() float32 {
			return min(560, size.Get().Width-2*(uikit.WindowMargin+uikit.DialogPadding))
		}), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.DialogTitle(locales.SavedCaptureFilters())
			uikit.Meta(locales.AFilterKeepsThisView())
			if len(v.filters) == 0 {
				uikit.Meta(locales.NoSavedFiltersYet())
			}
			ui.For(collectionValues(func() []savedCaptureFilter { return v.filters }), func(f savedCaptureFilter) string { return f.Name }, func(f savedCaptureFilter) {
				name := f.Name
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Tip(uikit.Body(name).Style(style.Grow(1), style.SingleLine(true)), name)
					uikit.CompactButton(locales.Apply()).Label(locales.ApplyNamed(strconv.Quote(name))).
						OnClick(act(func() { v.applySaved(a, name) }))
					uikit.CompactButton(locales.Rename()).Label(locales.RenameNamed(strconv.Quote(name))).
						OnClick(act(func() {
							v.renaming = name
							v.savedName = name
						}))
					uikit.CompactButton(locales.Delete()).Label(locales.DeleteNamed(strconv.Quote(name))).
						OnClick(act(func() { v.deleteSaved(a, name) }))
				})
			})
			ui.Field(locales.FilterName(), func() {
				uikit.Input(bindField(&v.savedName)).Placeholder(locales.NameThisViewSConditions())
			})
			ui.Show(observeValue(func() bool { return v.renaming != "" }), func() {
				uikit.Meta(locales.RenamingFilter(strconv.Quote(v.renaming)))
			})
			ui.Show(observeValue(func() bool { return v.problem != "" }).Get, func() {
				uikit.ErrorText(observeField(&v.problem).Get)
			})
			ui.Show(observeValue(func() bool { return v.note != "" }).Get, func() {
				uikit.Meta(observeField(&v.note).Get)
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Justify(style.End)).Children(func() {
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() {
					v.savedOpen = false
					v.renaming = ""
				}))
				ui.Show(observeValue(func() bool { return v.renaming != "" }), func() {
					uikit.SecondaryButton(locales.RenameFilter()).OnClick(act(func() { v.renameSaved(a) }))
				})
				uikit.PrimaryButton(locales.SaveFilter2()).OnClick(act(func() { v.saveCurrent(a) }))
			})
		})
	})
}

// renameViewModal names the view whose row was double-clicked. An empty name
// takes the user's name away, and the row says what the view narrows to again.
func (v *captureViews) renameViewModal(t *ui.Theme) {
	// The dialog shows while a row is being renamed, and closes with the
	// rename as Cancel does.
	open := ui.NewSignal(v.renamingView >= 0)
	ui.Watch(observeValue(func() bool { return v.renamingView >= 0 }).Get, func(on, _ bool) { open.Set(on) })
	first := true
	ui.Watch(open.Get, func(on, _ bool) {
		if first {
			first = false
			return
		}
		if !on {
			v.renamingView = -1
			changed()
		}
	})
	uikit.Modal(open, locales.RenameView(), func() {
		ui.Column().Style(style.Width(420), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.DialogTitle(locales.RenameView())
			ui.Field(locales.FilterName(), func() {
				uikit.Input(bindField(&v.viewName)).Placeholder(locales.NameThisViewSConditions()).
					OnSubmit(act(func() { v.nameView("") })).Label(locales.FilterName())
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Justify(style.End)).Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { v.renamingView = -1 }))
				uikit.PrimaryButton(locales.Rename()).OnClick(act(func() { v.nameView("") }))
			})
		})
	})
}

// nameView gives the view being renamed the name in the dialog.
func (v *captureViews) nameView(_ string) {
	if v.renamingView >= 0 && v.renamingView < len(v.views) {
		v.views[v.renamingView].name = strings.TrimSpace(v.viewName)
	}
	v.renamingView = -1
}

// applySaved puts a saved filter's conditions in the active view, which keeps
// its place in the tabs.
func (v *captureViews) applySaved(a *app, name string) {
	view := v.activeView()
	at := slices.IndexFunc(v.filters, func(f savedCaptureFilter) bool { return f.Name == name })
	if view == nil || at < 0 {
		return
	}
	f := v.filters[at]
	v.capture(a)
	conditions := conditionsFromFilter(f, view.sort)
	conditions.activity = view.activity
	view.captureConditions, view.body = conditions, f.Body
	view.preset = f.Name
	view.reveal = true
	v.bind(a)
	v.applyFilter(a)
	v.persistWorkbench(a)
	v.problem = ""
	v.note = locales.CaptureFilterApplied(strconv.Quote(name))
	a.inform(locales.FilterApplied(name))
}

// saveCurrent saves the active view's conditions under the name typed,
// replacing the filter of that name.
func (v *captureViews) saveCurrent(a *app) {
	view := v.activeView()
	name := strings.TrimSpace(v.savedName)
	switch {
	case view == nil:
		return
	case name == "":
		v.problem = locales.SavedFilterNeedsName()
		return
	}
	f := view.saved(name)
	list := slices.Clone(v.filters)
	replaced := false
	for i := range list {
		if list[i].Name == name {
			list[i], replaced = f, true
		}
	}
	if !replaced {
		list = append(list, f)
	}
	if err := writeCaptureFilters(a.file(v.path), list); err != nil {
		v.problem = locales.CouldNotSaveFilters(err.Error())
		return
	}
	v.filters = list
	v.problem = ""
	view.preset = name
	v.note = locales.CaptureFilterSaved(strconv.Quote(name))
	a.done(locales.SavedCaptureFilter(name))
}

func (v *captureView) saved(name string) savedCaptureFilter {
	mode := v.mode
	// An absent mode predates shortcuts and literal URL parameters. Only
	// distinguish new automatic searches where the old syntax can differ.
	if mode == legacySearch {
		mode = ""
	} else if mode == "" && strings.ContainsAny(v.query, "?@") && !isExpression(v.query) {
		mode = "auto"
	}
	return savedCaptureFilter{Name: name, Query: v.query, Mode: mode, Filter: v.filter, Chip: v.chip,
		Status: v.status, Header: v.header, Body: v.body, Triage: v.triage, Any: v.any}
}

// renameSaved renames the filter the dialog is renaming to the name typed.
func (v *captureViews) renameSaved(a *app) {
	from := v.renaming
	to := strings.TrimSpace(v.savedName)
	switch {
	case from == "":
		return
	case to == "":
		v.problem = locales.SavedFilterNeedsName()
		return
	case to != from && slices.ContainsFunc(v.filters, func(f savedCaptureFilter) bool { return f.Name == to }):
		v.problem = locales.CaptureFilterExists(strconv.Quote(to))
		return
	}
	list := slices.Clone(v.filters)
	for i := range list {
		if list[i].Name == from {
			list[i].Name = to
		}
	}
	if err := writeCaptureFilters(a.file(v.path), list); err != nil {
		v.problem = locales.CouldNotSaveFilters(err.Error())
		return
	}
	v.filters = list
	for _, view := range v.views {
		if view.preset == from {
			view.preset = to
		}
	}
	v.renaming = ""
	v.problem = ""
	v.note = locales.CaptureFilterRenamed(strconv.Quote(from), strconv.Quote(to))
	a.done(locales.RenamedCaptureFilter(to))
}

// deleteSaved drops the filter of that name. The views it was applied to keep
// the conditions they show.
func (v *captureViews) deleteSaved(a *app, name string) {
	list := slices.DeleteFunc(slices.Clone(v.filters), func(f savedCaptureFilter) bool { return f.Name == name })
	if err := writeCaptureFilters(a.file(v.path), list); err != nil {
		v.problem = locales.CouldNotSaveFilters(err.Error())
		return
	}
	v.filters = list
	for _, view := range v.views {
		if view.preset == name {
			view.preset = ""
		}
	}
	v.problem = ""
	v.note = locales.CaptureFilterDeleted(strconv.Quote(name))
	a.done(locales.DeletedCaptureFilter(name))
}
