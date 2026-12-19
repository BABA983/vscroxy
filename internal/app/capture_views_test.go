package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// captureViewsApp is an app with a views object loaded from a file in a
// temporary directory, and the flows the test cares about.
func captureViewsApp(t *testing.T, flows ...flow) (*app, *captureViews) {
	t.Helper()
	a := workspaceApp()
	if len(flows) > 0 {
		a.flows = flows
		a.recount()
		a.applyFilter()
	}
	v := &captureViews{}
	v.init(a, filepath.Join(t.TempDir(), "views.json"))
	return a, v
}

func TestTrafficShortcutsCombineAndRemoveConditions(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	a.flows = []flow{
		{id: 1, status: 404, millis: 1001},
		{id: 2, status: 500, millis: 999},
		{id: 3, status: 503, millis: 1000},
		{id: 4, status: 200, millis: 1020},
	}
	a.views.init(a, "")
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 800)
	for _, tc := range []struct{ label, ids string }{
		{"4xx", "[1]"}, {"5xx", "[2 3]"}, {"≥1 s", "[3]"}, {"5xx", "[1 3 4]"}, {"≥1 s", "[1 2 3 4]"},
	} {
		if err := tt.Click(locales.QuickFilterNamed(tc.label)); err != nil {
			t.Fatal(err)
		}
		step(tt)
		if got := fmt.Sprint(visibleIDs(a)); got != tc.ids {
			t.Fatalf("after %s: got %s, want %s", tc.label, got, tc.ids)
		}
		if len(a.visible) < 4 && !tt.HasText(fmt.Sprintf("%d / 4", len(a.visible))) {
			t.Fatalf("missing live match count after %s", tc.label)
		}
	}
}

// captureViewsFrame draws what this file owns, the way the app wires it: the
// results come in, the widgets' edits go to the view, the controls draw, and
// the frame's edits go back to the view. The view is drawn once; what ran
// every frame runs when this workspace publishes changes.
func captureViewsFrame(a *app, v *captureViews) func() {
	return func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(a.dark))
		t := c.Theme()
		currentUpdates().settle = func() {
			v.drain(a)
			v.sync(a)
			v.capture(a)
		}
		v.drain(a)
		v.sync(a)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
			v.sidebar(t, a)
			ui.Text(derive(func() string { return fmt.Sprintf("rows: %d", len(a.visible)) }).Get)
			ui.Text(derive(func() string { return "search: " + a.query }).Get)
			ui.Text(derive(func() string { return "filter: " + a.filter }).Get)
		})
		v.modals(t, a)
		v.capture(a)
	}
}

// Workers wake the UI once per batch. Check outstanding rows after draining
// so a final answer joining that batch doesn't leave us waiting for another wake.
func settle(t testing.TB, a *app, v *captureViews) {
	t.Helper()
	check := func() bool {
		v.drain(a)
		s := v.activeView().run
		return s == nil || len(s.inflight) == 0
	}
	waitAppSignal(t, a, check, nil, func() string {
		note, _ := v.status()
		return "the body search did not finish: " + note
	})
}

func visibleIDs(a *app) []int {
	ids := make([]int, 0, len(a.visible))
	for _, at := range a.visible {
		ids = append(ids, a.flows[at].id)
	}
	return ids
}

func TestCaptureShortcutSearch(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{
		{id: 1, status: 503, millis: 1000, resBody: "Order status", respHeader: http.Header{"Content-Type": {"application/problem+json"}}},
		{id: 2, status: 404, millis: 999, path: "/order.png", respHeader: http.Header{"Content-Type": {"image/png"}}},
		{id: 3, kind: "ws", note: "Order status", actions: []string{"Rewrite"}},
		{id: 4, method: "POST", reqBody: `{"query":"{ orders }"}`, reqHeader: http.Header{"Content-Type": {"application/json"}}},
		{id: 5, method: "POST", url: "https://example.test/graphql", reqBody: `{"message":"orders"}`, reqHeader: http.Header{"Content-Type": {"application/json"}}},
		{id: 6, note: "user@failed"},
	}
	a.views.init(a, "")
	for _, tc := range []struct{ query, want string }{
		{"@failed order", "[1 2]"}, {"order @FAILED @slow status", "[1]"}, {"@json @failed", "[1]"},
		{"@image order", "[2]"}, {"@websocket order", "[3]"}, {"@modified", "[3]"},
		{"@graphql orders", "[4]"}, {"user@failed", "[6]"}, {"@pinned @failed", "[]"},
	} {
		a.query = tc.query
		a.applyQuery()
		settle(t, a, &a.views)
		if got := fmt.Sprint(visibleIDs(a)); got != tc.want {
			t.Fatalf("%q: got %s, want %s", tc.query, got, tc.want)
		}
	}
	a.editAnnotations([]int{1, 2}, annotationEdit{pinned: new(true)})
	if got := fmt.Sprint(visibleIDs(a)); got != "[2]" {
		t.Fatalf("pin: %s", got)
	}
	a.editAnnotations([]int{1}, annotationEdit{pinned: new(false)})
	if len(a.visible) != 0 {
		t.Fatal("unpinned row remains")
	}
	if got := shortcutChoices("订单 @fa @slow", 6); len(got) != 1 || got[0].value != "订单 @failed @slow" || got[0].caret != 10 {
		t.Fatalf("choices: %+v", got)
	}
	if got := shortcutChoices("@", 1); len(got) != 8 {
		t.Fatalf("choices: %+v", got)
	}
}

func TestCaptureModeSwitchAndRestore(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 1, host: "api", path: "/api/users?page=1"}, {id: 2, host: "api", path: "/api/usersXpage=1"}}
	v := &a.views
	v.init(a, "")
	a.query = "/api/users?page=1"
	a.applyQuery()
	if got := fmt.Sprint(visibleIDs(a)); got != "[1]" {
		t.Fatal(got)
	}
	current := v.activeView().saved("current")
	v.newView(a)
	a.queryMode, a.query = regexSearch, `(users)Xpage=1$`
	a.applyQuery()
	if got := fmt.Sprint(visibleIDs(a)); got != "[2]" {
		t.Fatal(got)
	}
	v.activate(a, 0)
	if got := fmt.Sprint(visibleIDs(a)); got != "[1]" || a.queryMode != "" {
		t.Fatal(got)
	}
	v.activate(a, 1)
	if got := fmt.Sprint(visibleIDs(a)); got != "[2]" || a.queryMode != regexSearch {
		t.Fatal(got)
	}
	v.filters = []savedCaptureFilter{current, {Name: "old", Query: "api/api/users?page=1"}}
	v.applySaved(a, "old")
	if len(a.visible) != 2 {
		t.Fatal("old ? wildcard lost")
	}
	v.applySaved(a, "current")
	if got := fmt.Sprint(visibleIDs(a)); got != "[1]" {
		t.Fatal(got)
	}
	a.queryMode, a.query = wildcardSearch, "*/users?page=1"
	a.applyQuery()
	if len(a.visible) != 2 {
		t.Fatal("explicit wildcard lost")
	}
	a.queryMode = textSearch
	a.applyQuery()
	if len(a.visible) != 0 {
		t.Fatal("text interpreted as pattern")
	}
}

func TestCaptureSearchAcrossExchange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "response")
	data := strings.Repeat("x", bodyChunk-2) + "订单-428"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ query, want string }{
		{"订单-428", "[1 2 3 4 5]"},
		{"request.body:订单-428", "[2]"},
		{"response.body:订单-428", "[3]"},
		{"request.method = POST AND response.status = 201 AND body:订单-428", "[2]"},
		{`request.body:订单-428 AND response.body:"Order saved"`, "[2]"},
		{"body:订单-428", "[2 3]"},
		{"response.body:订单-428 AND request.body:trace", "[]"},
		{"response.body:订单-428 AND body:428", "[3]"},
		{`response.json.data[0].name = david`, "[7]"},
		{`response.json.data[0].name = David`, "[]"},
		{`response.json.data[1].name = David OR response.status >= 201`, "[2 7]"},
		{`graphql.operation = ListOrders AND response.body:ready`, "[8]"},
		{"TRACE", "[4]"},
		{"201", "[2]"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			a := workspaceApp()
			a.flows = []flow{
				{id: 1, path: "/订单-428"},
				{id: 2, method: "POST", status: 201, reqBody: "订单-428", resBody: "order SAVED"},
				{id: 3, resFile: path, resSize: len(data)},
				{id: 4, reqHeader: http.Header{"X-Trace": {"订单-428"}}},
				{id: 5, respHeader: http.Header{"X-Order": {"订单-428"}}},
				{id: 6, resBody: "订单-428", respHeader: http.Header{"Content-Type": {"image/png"}}},
				{id: 7, resBody: `{"data":[{"name":"david"},{"name":"David"}]}`},
				{id: 8, method: "POST", reqHeader: http.Header{"Content-Type": {"application/json"}}, reqBody: `{"query":"query ListOrders { orders }"}`, resBody: "ready"},
			}
			a.views.init(a, "")
			t.Cleanup(a.views.stopSearch)
			a.query = tc.query
			if !a.commitQuery() {
				a.applyFilter()
			}
			settle(t, a, &a.views)
			if got := fmt.Sprint(visibleIDs(a)); got != tc.want {
				t.Fatalf("shown %s, want %s", got, tc.want)
			}
		})
	}
}

func TestCaptureSearchReplacedDuringArrivals(t *testing.T) {
	a := benchApp(1000)
	v := &a.views
	v.init(a, "")
	t.Cleanup(v.stopSearch)
	a.query = "item 111"
	a.applyQuery()
	old := v.activeView().run
	a.query = "@failed item 995"
	a.applyQuery()
	if old == nil || old.ctx.Err() == nil {
		t.Fatal("the replaced query still owns its readers")
	}
	run := v.activeView().run
	_, before := run.progress()
	a.flows = append(a.flows,
		flow{id: 1001, status: 500, resBody: "item 995"},
		flow{id: 1002, status: 200, resBody: "item 995"},
	)
	a.recount()
	a.showArrivals([]int{1000, 1001})
	if _, total := run.progress(); total != before || !slices.Equal(visibleIDs(a), []int{1001}) {
		t.Fatal("a small live batch must match inline without restarting the pending reads")
	}
	settle(t, a, v)
	if !slices.Equal(visibleIDs(a), []int{996, 1001}) {
		t.Fatalf("late results changed membership: %v", visibleIDs(a))
	}
}

func TestCaptureSearchAnnotationDuringRead(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	t.Cleanup(a.views.stopSearch)
	a.query = `note:review OR response.body:projects`
	a.applyQuery()
	run := a.views.activeView().run
	// Worker snapshots already exist, but their answers haven't been applied.
	a.editAnnotations([]int{1}, annotationEdit{note: new("review")})
	waitAppSignal(t, a, func() bool {
		a.applyWorkerResults(a.readyWorkers.Swap(0))
		return len(a.visible) == 2
	}, nil, func() string { return fmt.Sprint("stale note snapshot: ", visibleIDs(a)) })
	if done, total := run.progress(); done != 3 || total != 3 {
		t.Fatalf("expected two initial reads and only one replacement, got %d/%d", done, total)
	}
	a.markFlows(a.flows, "Blue")
	if _, total := run.progress(); total != 3 || len(a.visible) != 2 {
		t.Fatal("unrelated color edit invalidated the search")
	}
}

func TestCaptureSearchFocusedGroupReceivesBodyResults(t *testing.T) {
	a := splitTestApp(t)
	t.Cleanup(a.views.stopSearch)
	view := a.views.activeView()
	a.query = "response.body:projects"
	a.applyQuery()
	if len(view.visible) != 0 {
		t.Fatal("pending rows should not be visible")
	}
	settle(t, a, &a.views)
	if len(view.visible) != 1 || a.flows[view.visible[0]].id != 1 {
		t.Fatal("the active table did not receive its search results", view.visible)
	}
}

func TestCaptureSearchQuitStopsReaders(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	a.views.activeView().body = "projects"
	started := make(chan struct{}, len(a.flows))
	a.views.search = func(ctx context.Context, _ bodyJob, _ string) (bool, error) {
		started <- struct{}{}
		<-ctx.Done()
		return false, ctx.Err()
	}
	a.applyFilter()
	t.Cleanup(a.views.stopSearch)
	for range a.flows {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("body reader did not start")
		}
	}
	workers := slices.Clone(a.closingWorkers)
	a.cancelQuitRequests()
	if len(workers) != 2 || a.views.activeView().run != nil {
		t.Fatal("shutdown lost track of capture readers")
	}
	for _, done := range workers {
		select {
		case <-done:
		default:
			t.Fatal("quit returned before the cancelled reader finished")
		}
	}
}

func TestCaptureSearchHitsFollowGroupAndUnmount(t *testing.T) {
	a := splitTestApp(t)
	left, right := a.views.groupViews()[0], a.views.groupViews()[1]
	groupFilter(a, 0, "all", "projects")
	groupFilter(a, 1, "all", "application/json")
	var first, second ui.Reader[captureHit]
	tt := newTester(t, func() {
		first = a.views.observeHit(left, 1)
		second = a.views.observeHit(right, 1)
	}, 400, 200)
	tt.Frame()
	if first.Get().field != "url" || second.Get().field != locales.RequestHeader() {
		t.Fatal("same flow should have independent hit locations")
	}
	before := a.rowOrderVersion
	a.query = "Browser"
	a.applyQuery()
	a.views.sync(a)
	tt.Frame()
	if a.rowOrderVersion != before+1 || first.Get().field != "url" || second.Get().field != locales.Client() {
		t.Fatal("one query edit should update only its group in one pass")
	}
	tt.Close()
	if len(a.views.mountedHits) != 0 {
		t.Fatal("unmounted cells retained their search subscriptions")
	}
}

// The search field's syntax carries the three ways it used to match: plain
// words are a substring, a word in slashes is a regular expression, and one
// with * or ? is a wildcard over the whole host and path.
func TestCaptureSearchSyntax(t *testing.T) {
	for _, tc := range []struct {
		name, query, want string
		problem           bool
	}{
		{"literal case insensitive", "LOGIN", "[2 3]", false},
		{"a lone question mark is a one-character wildcard", "?", "[]", false},
		{"wildcard whole host path", "*.EXAMPLE.com/v1/*", "[1 4]", false},
		{"wildcard is anchored", "login*", "[]", false},
		{"wildcard one Unicode character", "*.example.com/v1/?", "[4]", false},
		{"wildcard quotes regex syntax", "*/a.b", "[5]", false},
		{"regex alternation and escapes", `/v[12]/(projects|users)\?/`, "[1]", false},
		{"regex preserves case override", `/(?-i)LOGIN$/`, "[2]", false},
		{"regex uppercase escape", `/\D+$/`, "[2 3 4 5 6]", false},
		{"regex defaults to ignore case", `/LOGIN$/`, "[2 3]", false},
		{"regex beside a chip", `/LOGIN$/`, "[2]", false},
		{"a slash inside a word stays text", "v1/", "[1 4]", false},
		{"regex empty", "//", "[1 2 3 4 5 6]", false},
		{"regex invalid", "/[/", "[]", true},
		{"regex does not support backreferences", `/(a)\1/`, "[]", true},
		{"pattern byte boundary", "/" + strings.Repeat("a", 4096) + "/", "[]", false},
		{"oversize regex", "/" + strings.Repeat("a", 4097) + "/", "[]", true},
		{"oversize wildcard", strings.Repeat("*", 4097), "[]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.flows = []flow{
				{id: 1, host: "api.example.com", path: "/v1/projects?expand=1"},
				{id: 2, host: "api.example.com", path: "/LOGIN", status: 401},
				{id: 3, host: "other.test", path: "/login"},
				{id: 4, host: "api.example.com", path: "/v1/雪"},
				{id: 5, host: "other.test", path: "/literal*/a.b"},
				{id: 6, host: "other.test", path: "/aXb"},
			}
			if tc.name == "regex beside a chip" {
				a.query = "response.status = 401"
				a.commitQuery()
			}
			a.query = tc.query
			a.applyFilter()
			if got := fmt.Sprint(visibleIDs(a)); got != tc.want || (a.searchProblem != "") != tc.problem {
				t.Fatalf("shown %s (want %s), problem %q", got, tc.want, a.searchProblem)
			}
			// Incremental arrivals must use the same matcher, not lowercase
			// the pattern or fall back to literal contains.
			a.visible, a.activityRows = nil, nil
			a.showArrivals([]int{0, 1, 2, 3, 4, 5})
			if got := fmt.Sprint(visibleIDs(a)); got != tc.want {
				t.Fatalf("arrivals shown %s, want %s", got, tc.want)
			}
		})
	}
}

// Capture search and rules use the same expression, including grouping.
func TestTextConditions(t *testing.T) {
	flows := []flow{
		{id: 1, host: "api.example.com", path: "/v1/projects?expand=1", process: "Google Chrome", conn: conn{client: "127.0.0.1:5000", remote: "10.0.0.1"}},
		{id: 2, host: "other.test", path: "/login", process: "curl", conn: conn{client: "10.1.2.3:6000"}},
		{id: 3, host: "api.example.com", path: "/LOGIN?x=2", process: "Safari", conn: conn{client: "[::1]:7000"}},
	}
	for _, tc := range []struct {
		name, query, want string
		problem           bool
	}{
		{"equals ignores host case", "request.host = API.EXAMPLE.COM", "[1 3]", false},
		{"exact excludes subdomains", "request.host = example.com", "[]", false},
		{"explicit wildcard", "request.host = *.example.com", "[1 3]", false},
		{"contains", "request.host:test", "[2]", false},
		{"negated contains", "NOT request.host:example", "[2]", false},
		{"negated equals", "NOT request.host = api.example.com", "[2]", false},
		{"OR", "client.app = curl OR client.app = Safari", "[2 3]", false},
		{"grouped NOT", "NOT (client.app = curl OR client.app = Safari)", "[1]", false},
		{"combined", "request.host:example AND NOT request.path = /LOGIN", "[1]", false},
		{"quoted value keeps its space", `client.app = "Google Chrome"`, "[1]", false},
		{"case insensitive contains", "client.app:CHROME", "[1]", false},
		{"query string is searched", "request.query:x=2", "[3]", false},
		{"named parameter", "request.query.x = 2", "[3]", false},
		{"client without port", "client.ip = 10.1.2.3", "[2]", false},
		{"upstream", "server.ip = 10.0.0.1", "[1]", false},
		{"IPv6", `client.ip = "::1"`, "[3]", false},
		{"incomplete group", "(request.host:x", "[]", true},
		{"missing value", "request.host =", "[]", true},
		{"no flat alias", "host:other.test", "[]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.flows = flows
			a.recount()
			a.query = tc.query
			a.commitQuery()
			a.applyFilter()
			if got := fmt.Sprint(visibleIDs(a)); got != tc.want || (a.queryProblem != "") != tc.problem {
				t.Fatalf("shown %s (want %s), problem %q", got, tc.want, a.queryProblem)
			}
		})
	}
}

// A pattern is the field's text, so views and saved filters carry it as the
// query it was typed as, and a view switch never turns it into words.
func TestCapturePatternSurvivesViewsAndSavedFilters(t *testing.T) {
	a := workspaceApp()
	v := &a.views
	v.init(a, filepath.Join(t.TempDir(), "views.json"))
	a.query, a.filterAny, a.filterStatus = `/(projects|login)$/`, true, "4xx"
	v.capture(a)
	v.savedName = "Pattern"
	v.saveCurrent(a)
	if v.problem != "" {
		t.Fatal(v.problem)
	}
	v.newView(a)
	if a.query != "" {
		t.Fatal("a new view inherited the pattern")
	}
	v.active = 0
	v.bind(a)
	v.applyFilter(a)
	if a.query != `/(projects|login)$/` || len(a.visible) != 1 {
		t.Fatalf("switching views lost the pattern: %q", a.query)
	}
	b := workspaceApp()
	b.views.init(b, v.path)
	b.views.applySaved(b, "Pattern")
	if b.query != a.query || !b.filterAny || len(b.visible) != 1 {
		t.Fatalf("a saved pattern did not survive a restart: %q", b.query)
	}
	b.query = "/[/"
	b.applyFilter()
	if b.searchProblem == "" || len(b.visible) != 0 {
		t.Fatal("an invalid pattern did not fail closed")
	}
	b.views.resetFilters(b)
	if b.query != "" || b.searchProblem != "" || b.filtersActive() || len(b.visible) != 2 {
		t.Fatal("reset did not clear the pattern and its validation")
	}
}

func TestCaptureFilterCombination(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{
		{id: 1, host: "api.test", path: "/one", method: "GET", status: 200},
		{id: 2, host: "api.test", path: "/two", method: "POST", status: 500},
		{id: 3, host: "other.test", path: "/three", method: "GET", status: 404},
		{id: 4, host: "other.test", path: "/four", method: "POST", status: 201},
	}
	a.views.init(a, filepath.Join(t.TempDir(), "views.json"))
	a.filterStatus, a.filterTriage = "5xx", captureTriage{Host: "other.test", Method: "POST"}
	a.applyFilter()
	if got := fmt.Sprint(visibleIDs(a)); got != "[]" {
		t.Fatal("AND did not require every populated field: ", got)
	}
	a.filterAny = true
	a.applyFilter()
	if got := fmt.Sprint(visibleIDs(a)); got != "[2 3 4]" {
		t.Fatal("OR grouped triage fields instead of independent alternatives: ", got)
	}
	a.query = "/two"
	a.applyFilter()
	if got := fmt.Sprint(visibleIDs(a)); got != "[2]" {
		t.Fatal("OR escaped the search scope: ", got)
	}
	a.query, a.filter = "", "errors"
	a.applyFilter()
	if got := fmt.Sprint(visibleIDs(a)); got != "[2 3]" {
		t.Fatal("OR escaped the sidebar scope: ", got)
	}
	a.filter, a.filterStatus, a.filterTriage = "all", "599", captureTriage{}
	a.applyFilter()
	if len(a.visible) != 0 {
		t.Fatal("empty fields became true OR alternatives")
	}
	a.filterStatus = ""
	a.applyFilter()
	if len(a.visible) != 4 {
		t.Fatal("empty OR filter should not hide traffic")
	}
}

func TestResourceAndConditionRowsSaveTogether(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, filepath.Join(t.TempDir(), "views.json"))
	a.flows[0].millis = 500
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Protocol and content type: JSON")
	click("Filters…")
	click("Host: Matches")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	click("Filter host")
	tt.Type("!exclude.test")
	tt.Frame()
	if got := a.views.editTriage.Host; got != "!exclude.test" {
		t.Fatalf("operator rewrote an explicit negation: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("example.com")
	click("Duration · ms: Matches")
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	click("Duration (ms)")
	tt.Type("500")
	click("Save filter…")
	click("Filter name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Slow JSON")
	click("Save filter")
	if len(a.views.filters) != 1 || fmt.Sprint(visibleIDs(a)) != "[1]" {
		t.Fatalf("filters %v, rows %v", a.views.filters, visibleIDs(a))
	}
	f := a.views.filters[0]
	if f.Chip != 5 || f.Triage.Host != "~example.com" || f.Triage.Duration != ">=500" {
		t.Fatalf("saved conditions: %+v", f)
	}
}

func TestCaptureFolderControls(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{
		{id: 1, host: "a:80", path: "/shop/", status: 404},
		{id: 2, host: "a:80", path: "/shop/items/1?q=2", status: 403},
		{id: 3, host: "a:80", path: "/shopping/", status: 404},
		{id: 4, host: "a:81", path: "/shop/", status: 404},
		{id: 5, host: "a:80", path: "/shop%2Fitems/", status: 404},
		{id: 6, host: "a:80", path: "/shop/list", status: 200},
	}
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Filters…")
	click(locales.CapturePresets(locales.Status()))
	if err := chooseMenu(tt, "4xx"); err != nil {
		t.Fatal(err)
	}
	click(locales.CapturePathScope() + ": " + locales.Matches())
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	click(locales.CapturePathScope())
	tt.Type("a:80/shop")
	step(tt)
	if !tt.HasText(locales.QueryKeyFolder()) {
		t.Fatal("missing slash should explain the directory boundary")
	}
	tt.Type("/")
	step(tt)
	click("Apply")
	if fmt.Sprint(visibleIDs(a)) != "[1 2]" {
		t.Fatalf("folder with status: %v", visibleIDs(a))
	}
	a.query = "request.host = a AND request.path = /shop/"
	a.commitQuery()
	if a.filterTriage.Folder != "a:80/shop/" || fmt.Sprint(visibleIDs(a)) != "[1]" {
		t.Fatalf("exact path should narrow the folder: %v", visibleIDs(a))
	}
}

func TestCaptureFilterCombinationControls(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	for _, label := range []string{"Filters…", "Filter method"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Type("GET")
	if err := tt.Click("Filter status"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4xx")
	if err := tt.Click("Filter combination"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("Apply"); err != nil {
		t.Fatal(err)
	}
	if !a.filterAny || fmt.Sprint(visibleIDs(a)) != "[1 2]" || !tt.HasText("Content: OR") {
		t.Fatalf("OR controls did not apply: %v, %v", visibleIDs(a), tt.Texts())
	}
	if err := tt.Click("Remove condition: Content: OR"); err != nil {
		t.Fatal(err)
	}
	if a.filterAny || len(a.visible) != 0 {
		t.Fatal("removing OR did not require both remaining conditions")
	}
	if err := tt.Click("Reset all"); err != nil {
		t.Fatal(err)
	}
	if len(a.visible) != 2 || a.filtersActive() {
		t.Fatal("reset did not restore all requests")
	}
}

func TestCaptureFilterORFullBodyAndViewIsolation(t *testing.T) {
	a := workspaceApp()
	path := filepath.Join(t.TempDir(), "body")
	body := strings.Repeat("padding", 80_000) + "deep-needle"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a.flows = []flow{
		{id: 1, method: "GET", host: "api.test", status: 500, resError: "unreadable"},
		{id: 2, method: "GET", host: "api.test", status: 200, resFile: path, resSize: len(body)},
		{id: 3, method: "GET", host: "api.test", status: 200, resBody: "deep-needle", resSize: 1 << 20},
		{id: 4, method: "GET", host: "api.test", status: 200, resBody: "no match"},
	}
	v := &a.views
	v.init(a, filepath.Join(t.TempDir(), "views.json"))
	t.Cleanup(v.stopSearch)
	v.activeView().any, v.activeView().status, v.activeView().body = true, "5xx", "deep-needle"
	v.bind(a)
	v.applyFilter(a)
	if got := fmt.Sprint(visibleIDs(a)); got != "[1]" {
		t.Fatal("OR must show proven metadata matches while bodies are pending: ", got)
	}
	settle(t, a, v)
	if got := fmt.Sprint(visibleIDs(a)); got != "[1 2]" {
		t.Fatal("OR lost the deep spill match or trusted a truncated preview: ", got)
	}
	v.capture(a)
	v.savedName = "Union"
	v.saveCurrent(a)
	saved, err := loadCaptureFilters(&store.File{Path: v.path})
	if err != nil || len(saved) != 1 || !saved[0].Any || saved[0].Body != "deep-needle" {
		t.Fatalf("saved combination lost: %+v, %v", saved, err)
	}
	v.newView(a)
	if a.filterAny || len(a.visible) != 4 {
		t.Fatal("new view inherited OR or conditions")
	}
	v.applySaved(a, "Union")
	settle(t, a, v)
	if !a.filterAny || fmt.Sprint(visibleIDs(a)) != "[1 2]" {
		t.Fatal("applying saved OR changed its meaning")
	}
	v.clearFilters(a)
	if a.filterAny || len(a.visible) != 4 {
		t.Fatal("Clear did not restore unfiltered AND")
	}
	v.activate(a, 0)
	settle(t, a, v)
	if !a.filterAny || fmt.Sprint(visibleIDs(a)) != "[1 2]" {
		t.Fatal("another view's clear changed the original combination")
	}
}

// TestCaptureViewsKeepTheirOwnConditions checks that narrowing one view leaves
// another as it was, in both directions, and that closing one keeps the rest.
func TestCaptureViewsKeepTheirOwnConditions(t *testing.T) {
	a, v := captureViewsApp(t)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	// The first view narrows to the failing exchange, which it keeps while
	// another view shows everything.
	a.filter = "errors"
	step(tt)
	if got := visibleIDs(a); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the error filter showed %v", got)
	}
	click("New view")
	if a.filter != "all" || a.query != "" {
		t.Fatalf("a new view inherited %q and %q", a.filter, a.query)
	}
	if got := visibleIDs(a); len(got) != 2 {
		t.Fatalf("the new view showed %v", got)
	}
	// The second view gets its own search.
	a.query = "login"
	step(tt)
	if got := visibleIDs(a); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the search showed %v", got)
	}
	// The narrowed view is named by what it shows, not by its place.
	click("Capture view: Errors")
	if a.filter != "errors" || a.query != "" {
		t.Fatalf("switching back gave the first view %q and %q", a.filter, a.query)
	}
	if got := visibleIDs(a); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the first view showed %v after switching back", got)
	}
	click("Capture view: login")
	if a.query != "login" || a.filter != "all" {
		t.Fatalf("the second view came back with %q and %q", a.query, a.filter)
	}
	// Closing the second view leaves the first one's conditions in place.
	click("Close view: login")
	if len(v.views) != 1 || a.filter != "errors" {
		t.Fatalf("closing a view left %d views and %q", len(v.views), a.filter)
	}
	if got := visibleIDs(a); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the remaining view showed %v", got)
	}
}

// TestSavedCaptureFiltersSurviveRestart saves the active view's conditions by
// name, then reads them in a fresh app and applies them.
func TestSavedCaptureFiltersSurviveRestart(t *testing.T) {
	a, v := captureViewsApp(t)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	a.filter = "errors"
	a.filterStatus = "4xx"
	a.filterTriage = captureTriage{Host: "api.example.com", Client: "Browser"}
	step(tt)
	v.openSaved(a)
	step(tt)
	click("Filter name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Failing calls")
	click("Save filter")
	if len(v.filters) != 1 || v.filters[0].Name != "Failing calls" {
		t.Fatalf("saving kept %v", v.filters)
	}
	if !tt.HasText(`Saved "Failing calls".`) {
		t.Fatalf("saving did not report what it did: %v", tt.Texts())
	}
	saved, err := loadCaptureFilters(&store.File{Path: v.path})
	if err != nil || len(saved) != 1 {
		t.Fatalf("the file holds %v (%v)", saved, err)
	}
	if saved[0].Filter != "errors" || saved[0].Status != "4xx" || saved[0].Triage != a.filterTriage {
		t.Fatalf("the saved filter lost its conditions: %+v", saved[0])
	}
	// A restart reads the file back.
	a2 := workspaceApp()
	v2 := &captureViews{}
	v2.init(a2, v.path)
	if len(v2.filters) != 1 || v2.filters[0].Name != "Failing calls" {
		t.Fatalf("the restart kept %v", v2.filters)
	}
	if v2.problem != "" {
		t.Fatalf("the restart reported %q", v2.problem)
	}
	tt2 := newTester(t, captureViewsFrame(a2, v2), 1100, 620)
	click2 := func(label string) {
		t.Helper()
		if err := tt2.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	v2.openSaved(a2)
	step(tt2)
	click2(`Apply "Failing calls"`)
	if a2.filter != "errors" || a2.filterStatus != "4xx" || a2.filterTriage != a.filterTriage {
		t.Fatalf("applying gave %q, %q and %+v", a2.filter, a2.filterStatus, a2.filterTriage)
	}
	if got := visibleIDs(a2); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the applied filter showed %v", got)
	}
	// The tab names the filter it came from, and the filter can be renamed and
	// deleted without touching the view.
	click2(`Rename "Failing calls"`)
	click2("Filter name")
	tt2.Key(ui.Cmd, ui.KeyA)
	tt2.Type("Server errors")
	click2("Rename filter")
	if len(v2.filters) != 1 || v2.filters[0].Name != "Server errors" {
		t.Fatalf("renaming kept %v", v2.filters)
	}
	if !tt2.HasText("Capture view: Server errors") {
		t.Fatalf("the view did not follow the rename: %v", tt2.Texts())
	}
	click2(`Delete "Server errors"`)
	if len(v2.filters) != 0 {
		t.Fatalf("deleting kept %v", v2.filters)
	}
	again, err := loadCaptureFilters(&store.File{Path: v.path})
	if err != nil || len(again) != 0 {
		t.Fatalf("the file holds %v (%v)", again, err)
	}
	if a2.filter != "errors" {
		t.Fatalf("deleting a filter changed the view to %q", a2.filter)
	}
}

// TestSavedCaptureFilterWriteFailureIsVisible checks that a file that cannot be
// written is reported, and never claimed as saved.
func TestSavedCaptureFilterWriteFailureIsVisible(t *testing.T) {
	a, v := captureViewsApp(t)
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	v.path = filepath.Join(blocked, "views.json")
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	v.openSaved(a)
	step(tt)
	click("Filter name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Lost")
	click("Save filter")
	if v.problem == "" || !tt.HasText("Could not save filters") {
		t.Fatalf("a failed write was not reported: %q, %v", v.problem, tt.Texts())
	}
	if tt.HasText(`Saved "Lost".`) {
		t.Fatal("a failed write claimed to have saved the filter")
	}
	if len(v.filters) != 0 {
		t.Fatalf("a failed write changed the filters to %v", v.filters)
	}
}

// TestCaptureViewBodyFilterSearchesWholeSpilledBodies checks that the body
// condition reads a spilled body past the 8 MiB the preview shows, that the
// two sides are never joined, and that a body that cannot be read is reported
// instead of being guessed from its head.
func TestCaptureViewBodyFilterSearchesWholeSpilledBodies(t *testing.T) {
	dir := t.TempDir()
	spilled := filepath.Join(dir, "response.bin")
	// The needle sits past the preview limit, at the end of the file.
	body := append(bytes.Repeat([]byte("padding\n"), 9<<20/(8)), []byte("DeepNeedle")...)
	if err := os.WriteFile(spilled, body, 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.bin")
	a, v := captureViewsApp(t,
		flow{id: 1, method: "GET", host: "api.example.com", path: "/big", url: "https://api.example.com/big", status: 200, resFile: spilled, resSize: len(body)},
		flow{id: 2, method: "GET", host: "api.example.com", path: "/small", url: "https://api.example.com/small", status: 200, resBody: "a small DeepNeedle"},
		flow{id: 3, method: "POST", host: "api.example.com", path: "/split", url: "https://api.example.com/split", status: 200, reqBody: "Deep", resBody: "Needle"},
		flow{id: 4, method: "GET", host: "api.example.com", path: "/gone", url: "https://api.example.com/gone", status: 200, resBody: "a small DeepNeedle", resFile: gone, resSize: 20},
	)
	if strings.Contains(a.flows[0].body(true), "DeepNeedle") {
		t.Fatal("the preview already held the needle, so the search proves nothing")
	}
	v.activeView().body = "deepneedle"
	v.applyFilter(a)
	settle(t, a, v)
	got := visibleIDs(a)
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("the body condition showed %v: the spill file and the head should match, the split sides and the missing file should not", got)
	}
	if note, failure := v.status(); !failure || !strings.Contains(note, "1 body could not be read in full") {
		t.Fatalf("the unreadable body was not reported: %q (%t)", note, failure)
	}
	// The same view's rows come back without reading anything again.
	v.applyFilter(a)
	if got := visibleIDs(a); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("a second pass showed %v", got)
	}
	// A pass that does not know the body condition, as the app's own filter
	// makes on a sort click, is corrected by the next frame.
	a.applyFilter()
	if got := visibleIDs(a); len(got) != 4 {
		t.Fatalf("the app's own pass showed %v", got)
	}
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	step(tt)
	if got := visibleIDs(a); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("the tick after the app's own pass showed %v", got)
	}
	// Hooked at the end of the app's filter, the same pass keeps the body
	// condition without waiting for a frame.
	a.applyFilter()
	v.narrow(a)
	if got := visibleIDs(a); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("narrowed in the app's own pass, the view showed %v", got)
	}
	// The other view is untouched by the body condition.
	v.capture(a)
	v.newView(a)
	if got := visibleIDs(a); len(got) != 4 {
		t.Fatalf("the new view showed %v", got)
	}
	v.activate(a, 0)
	if a.filterBody != "" || v.activeView().body != "deepneedle" {
		t.Fatalf("the body condition did not stay with its view: %q", a.filterBody)
	}
	if got := visibleIDs(a); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("switching back showed %v", got)
	}
	// Clearing the view's conditions reaches the body one too.
	v.clearFilters(a)
	if v.activeView().body != "" || a.filterBody != "" {
		t.Fatalf("clearing left the body condition %q", v.activeView().body)
	}
	if got := visibleIDs(a); len(got) != 4 {
		t.Fatalf("after clearing, the view showed %v", got)
	}
}

// TestCaptureViewBodyFilterReportsATruncatedHead checks that a flow that kept
// only the head of a body, with no file holding the rest, is reported rather
// than matched on what it kept.
func TestCaptureViewBodyFilterReportsATruncatedHead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "incomplete-body")
	if err := os.WriteFile(file, []byte("needle"), 0600); err != nil {
		t.Fatal(err)
	}
	a, v := captureViewsApp(t,
		flow{id: 1, method: "GET", host: "api.example.com", path: "/cut", url: "https://api.example.com/cut", status: 200, resBody: "the needle is in the head", resSize: 1 << 20},
		flow{id: 2, method: "GET", host: "api.example.com", path: "/cut-file", url: "https://api.example.com/cut-file", status: 200, resBody: "needle", resFile: file, resSize: 1 << 20},
	)
	v.activeView().body = "needle"
	v.applyFilter(a)
	settle(t, a, v)
	if got := visibleIDs(a); len(got) != 0 {
		t.Fatalf("the head of a cut body matched: %v", got)
	}
	if note, failure := v.status(); !failure || !strings.Contains(note, "2 bodies could not be read in full") {
		t.Fatalf("the cut body was not reported: %q (%t)", note, failure)
	}
}

func TestCaptureViewControlsAreWiredIntoTheWorkspace(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, filepath.Join(t.TempDir(), "views.json"))
	t.Cleanup(a.views.stopSearch)
	tt := newTester(t, a.view, 1100, 700)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Filters…")
	click("Body contains")
	tt.Type("projects")
	click("Apply")
	settle(t, a, &a.views)
	step(tt)
	if got := visibleIDs(a); len(got) != 1 || got[0] != 1 || !a.filtersActive() {
		t.Fatalf("workspace body filter: %v", got)
	}
	click("New view")
	if len(a.visible) != 2 || a.filtersActive() {
		t.Fatal("new workspace view inherited another view's body filter")
	}
	click("Capture view: projects")
	settle(t, a, &a.views)
	step(tt)
	if len(a.visible) != 1 || !strings.Contains(a.views.bodyFilter(), "projects") {
		t.Fatal("returning to a view lost its body condition")
	}
	a.applyFilter()
	if len(a.visible) != 1 {
		t.Fatal("a table rebuild dropped the view's body filter")
	}
}

// TestCaptureViewBodySearchIsCancellable checks that a new body condition
// cancels the search in flight, that pending rows are not shown as matches,
// and that the answer for the new condition is the one applied.
func TestCaptureViewBodySearchIsCancellable(t *testing.T) {
	a, v := captureViewsApp(t,
		flow{id: 1, method: "GET", host: "api.example.com", path: "/alpha", url: "https://api.example.com/alpha", status: 200, resBody: "alpha"},
		flow{id: 2, method: "GET", host: "api.example.com", path: "/beta", url: "https://api.example.com/beta", status: 200, resBody: "beta"},
	)
	started := make(chan string, 8)
	cancelled := make(chan struct{}, 8)
	bothReaders := make(chan struct{})
	var calls atomic.Int64
	v.search = func(ctx context.Context, job bodyJob, needle string) (bool, error) {
		if calls.Add(1) == 2 {
			close(bothReaders)
		}
		if needle != "alpha" {
			return strings.Contains(job.resHead, needle), nil
		}
		started <- needle
		<-ctx.Done()
		cancelled <- struct{}{}
		return false, ctx.Err()
	}
	v.activeView().body = "alpha"
	v.applyFilter(a)
	// A frame that rebuilds the rows must not hand a body being read to a
	// second reader.
	v.applyFilter(a)
	if note, failure := v.status(); failure || !strings.Contains(note, "Searching bodies…") {
		t.Fatalf("the search in flight was not shown: %q", note)
	}
	if len(a.visible) != 0 {
		t.Fatalf("a row was shown before its body was read: %v", visibleIDs(a))
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("the search never started")
		}
	}
	// Wait for the duplicate reader itself, not for a fixed delay.
	select {
	case <-bothReaders:
	case <-time.After(5 * time.Second):
		t.Fatalf("two flows were handed to the reader %d times", calls.Load())
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("two flows were handed to the reader %d times", n)
	}
	// A new condition cancels the one in flight instead of queueing behind it.
	v.activeView().body = "beta"
	v.applyFilter(a)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the superseded search was not cancelled")
	}
	settle(t, a, v)
	if got := visibleIDs(a); len(got) != 1 || got[0] != 2 {
		t.Fatalf("the new condition showed %v", got)
	}
	if note, failure := v.status(); note != "" || failure {
		t.Fatalf("the finished search still reports %q (%t)", note, failure)
	}
}

// TestBodyFileSearchReadsChunks checks the reader itself: a match that straddles
// two reads, non-ASCII letters in either case, and a read that cuts a rune.
func TestBodyFileSearchReadsChunks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "body.txt")
	if err := os.WriteFile(path, []byte("Ünïcode ÉTÉ payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, chunk := range []int{1, 2, 3, 4, 5, 7, 11, 64} {
		for _, needle := range []string{"été", "ÉTÉ", "ünïcode", "ÜNÏCODE", "code Été pay"} {
			ok, err := fileContains(t.Context(), path, needle, chunk)
			if err != nil || !ok {
				t.Fatalf("chunk %d: %q was not found (%v)", chunk, needle, err)
			}
		}
		if ok, err := fileContains(t.Context(), path, "absent", chunk); err != nil || ok {
			t.Fatalf("chunk %d: found a needle that is not there (%v)", chunk, err)
		}
	}
	// A cancelled search stops reading.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fileContains(ctx, path, "payload", 4); err == nil {
		t.Fatal("a cancelled search kept reading")
	}
}

// TestSearchBodyDoesNotJoinSides checks that a needle spanning the end of the
// request and the start of the response is not a match.
func TestSearchBodyDoesNotJoinSides(t *testing.T) {
	job := bodyJob{reqHead: "the request ends with nee", resHead: "dle and the response starts"}
	if ok, err := searchBody(t.Context(), job, "needle"); err != nil || ok {
		t.Fatalf("the sides were joined: %t (%v)", ok, err)
	}
	if ok, err := searchBody(t.Context(), job, "response"); err != nil || !ok {
		t.Fatalf("a side was not searched: %t (%v)", ok, err)
	}
}

// A lone default view stays out of the sidebar: "All requests" already names
// it. A second view, a name or a condition brings rows back.
func TestLoneDefaultViewDrawsNoRow(t *testing.T) {
	a, v := captureViewsApp(t)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	tt.Frame()
	if tt.HasText(locales.CaptureViewNamed("View 1")) {
		t.Fatalf("the lone default view drew a row: %q", tt.Texts())
	}
	v.views[0].name = "Mine"
	step(tt)
	if !tt.HasText(locales.CaptureViewNamed("Mine")) {
		t.Fatalf("a named single view drew no row: %q", tt.Texts())
	}
	v.views[0].name = ""
	v.newView(a)
	step(tt)
	for _, name := range []string{"View 1", "View 2"} {
		if !tt.HasText(locales.CaptureViewNamed(name)) {
			t.Fatalf("two views left %s without a row: %q", name, tt.Texts())
		}
	}
}

// A view says what it shows rather than where it sits in the list: the row is
// named by the conditions it narrows to, and a double click gives it the user's
// own name, which outranks them until it is cleared.
func TestViewsAreNamedByWhatTheyShowAndCanBeRenamed(t *testing.T) {
	a, v := captureViewsApp(t)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	tt.Frame()
	if tt.HasText("Capture view: View 1") {
		t.Fatalf("a lone default view drew a row: %q", tt.Texts())
	}
	a.filter = "host:api.example.com"
	a.filterStatus = "4xx"
	step(tt)
	if !tt.HasText("Capture view: api.example.com · 4xx") {
		t.Fatalf("the narrowed view is not named by its conditions: %q", tt.Texts())
	}
	// A double click opens the name dialog; the name given wins over the
	// conditions, and an empty one hands the row back to them.
	doubleClick := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no row %q: %v", label, tt.Texts())
		}
		at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		// The engine counts a double click from the target's last press: a
		// first click on the row makes the next one its second.
		tt.ClickAt(at)
		tt.ClickCount(at, 2)
		tt.Frame()
	}
	doubleClick("Capture view: api.example.com · 4xx")
	if err := tt.Click("Filter name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Failing API calls")
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.label(0) != "Failing API calls" || !tt.HasText("Capture view: Failing API calls") {
		t.Fatalf("the view is called %q", v.label(0))
	}
	doubleClick("Capture view: Failing API calls")
	if err := tt.Click("Filter name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.label(0) != "api.example.com · 4xx" {
		t.Fatalf("clearing the name left the view called %q", v.label(0))
	}
}

// A view's close action belongs to the row it closes: inside it and at its
// trailing edge. Created outside the row it takes a line of its own, so the
// views drift apart and a stray close sits in the sidebar's margin.
func TestViewCloseStaysInsideItsRow(t *testing.T) {
	a, v := captureViewsApp(t)
	v.newView(a)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	tt.Frame()
	row, ok := tt.Find(locales.CaptureViewNamed("View 1"))
	if !ok {
		t.Fatalf("no row for View 1: %v", tt.Texts())
	}
	close, ok := tt.Find(locales.CloseViewNamed("View 1"))
	if !ok {
		t.Fatal("no close action for View 1")
	}
	if close.X < row.X || close.Y < row.Y || close.X+close.W > row.X+row.W || close.Y+close.H > row.Y+row.H {
		t.Fatalf("the close action %+v is outside its row %+v", close, row)
	}
}

// The close action inside a row closes its own view and does not also pick it:
// clicking the way out of a view must not make that view the active one first.
func TestViewCloseDoesNotPickItsView(t *testing.T) {
	a, v := captureViewsApp(t)
	v.newView(a)
	tt := newTester(t, captureViewsFrame(a, v), 1100, 620)
	tt.Frame()
	if err := tt.Click(locales.CloseViewNamed("View 2")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(v.views) != 1 || v.active != 0 {
		t.Fatalf("closing View 2 left %d views with %d active", len(v.views), v.active)
	}
	if got := v.label(0); got != "View 1" {
		t.Fatalf("closing View 2 left the other view called %q", got)
	}
}
