package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/locales"
)

func TestOverviewScatter(t *testing.T) {
	s := buildOverview([]flow{{id: 1}, {id: 9, status: 200, bytes: 1024, path: "/shop?page=1"}, {id: 11, millis: 300, conn: conn{error: "offline"}}})
	if !slices.Equal(s.points, []capturePoint{{id: 9, index: 1, bytes: 1024, status: 200, path: "/shop"}, {id: 11, index: 2, millis: 300, failed: true}}) {
		t.Fatalf("scatter: %v", s.points)
	}
	lo, hi := scatterCoords(0, 512), scatterCoords(100, 1024)
	b := scatterBox{lo.X, hi.X, lo.Y, hi.Y, true}
	if !b.contains(scatterCoords(0, 1024)) || b.contains(scatterCoords(101, 1024)) || b.contains(scatterCoords(100, 511)) {
		t.Fatal("scatter brush bounds")
	}
}

func TestOverviewTimeSelection(t *testing.T) {
	start := time.Unix(100, 0)
	rows := []flow{{at: start}, {at: start.Add(3 * time.Second)}, {at: start.Add(time.Second), status: 500}, {at: start.Add(3*time.Second - time.Nanosecond), status: 200}, {}}
	all := buildOverview(rows)
	w := all.interval(2, 1)
	s := overviewRowsAt(len(rows), func(i int) flow { return rows[i] }, w)
	if s.captures != 2 || s.errors != 1 || s.failures[2].latest.index != 2 || !strings.Contains(workspaceApp().overviewReport(s), w.label()) {
		t.Fatalf("incorrect reverse selection or original index: %+v", s)
	}
}

func TestBuildOverviewCountsAppsDomainsStatusesAndBytes(t *testing.T) {
	flows := []flow{
		{id: 1, process: "Browser", host: "a.example.com", status: 200, bytes: 100, reqWire: 10},
		{id: 2, process: "Browser", host: "a.example.com", status: 404, bytes: 50, reqWire: 5},
		{id: 3, process: "curl", host: "b.example.com", status: 0, reqBody: "abcd", conn: conn{error: "refused"}},
	}
	stats := buildOverview(flows)
	if stats.captures != 3 || stats.reqBytes != 19 || stats.resBytes != 150 || stats.errors != 2 {
		t.Fatalf("totals: %+v", stats)
	}
	if len(stats.apps) != 2 || stats.apps[0].name != "Browser" || stats.apps[0].count != 2 || stats.apps[1].name != "curl" {
		t.Fatalf("apps: %+v", stats.apps)
	}
	if len(stats.domains) != 2 || stats.domains[0].name != "a.example.com" || stats.domains[0].bytes != 150 || stats.domains[1].name != "b.example.com" {
		t.Fatalf("domains: %+v", stats.domains)
	}
	if stats.statuses[1] != 1 || stats.statuses[3] != 1 || stats.statuses[5] != 1 || stats.statuses[0] != 0 {
		t.Fatalf("statuses: %v", stats.statuses)
	}
}

func TestOverviewGroupsFailuresAndRanksAcrossTime(t *testing.T) {
	start := time.Unix(100, 0)
	stats := buildOverview([]flow{
		{id: 1, status: 503, at: start.Add(2 * time.Second), millis: 72},
		{id: 2, status: 503, at: start, millis: 6, bytes: 73},
		{id: 3, status: 502, conn: conn{error: "refused"}, resError: "cut", at: start},
		{id: 4, status: 404, at: start, millis: 50},
		{id: 5, status: 200, path: "/slow?page=1", millis: 1200, at: start.Add(2 * time.Second)},
		{id: 6, status: 200, reqError: "cut", millis: 7},
	})
	if stats.errors != 5 || stats.failures[0].latest.id != 3 || stats.failures[1].latest.id != 4 || stats.failures[2].count != 2 || stats.failures[2].latest.id != 1 || stats.failures[4].count != 1 {
		t.Fatalf("failure groups: %+v", stats.failures)
	}
	if !slices.Equal(stats.buckets, []overviewBucket{{total: 3, failed: 3, incomplete: 1, bytes: 73}, {}, {total: 2, failed: 1}}) {
		t.Fatalf("time buckets: %v", stats.buckets)
	}
	if len(stats.slowest) != 5 || stats.slowest[0].label != "/slow" || stats.slowest[4].id != 2 {
		t.Fatalf("ranking: %v", stats.slowest)
	}
	report := workspaceApp().overviewReport(stats)
	if strings.Contains(report, "/slow") || !strings.Contains(report, "HTTP 5xx: 2") || !strings.Contains(report, "1,200 ms") {
		t.Fatal("report must include aggregate causes and durations without paths")
	}
}

func TestOverviewInspectFilteredAndHistoricalRequests(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click("Search traffic")
	tt.Type("login")
	step(tt)
	click("Overview")
	click("Filtered")
	if !tt.HasText("Current filter · 1 capture") || tt.HasText("Inspect #1") {
		t.Fatalf("filtered scope: %q, visible %v, texts %v", a.query, a.visible, tt.Texts())
	}
	click("Inspect #2")
	if a.page != pageLive || a.pickedID != 2 || a.query != "login" {
		t.Fatal("lost the filtered capture")
	}
	item := a.sessions.keep(sessionFrom([]flow{{id: 2, status: 200}, {id: 1, status: 503, millis: 1200}}, nil))
	a.selectSession(item.key)
	step(tt)
	click("Session overview")
	click("Inspect #1")
	if a.page != pageSession || item.picked != 1 || item.overview || a.pickedID != 2 || a.query != "login" || a.flows[0].status != 200 {
		t.Fatal("historical drill-down changed the live table or selected a live ID")
	}
}

func TestOverviewReportIsMarkdownWithEscapedCells(t *testing.T) {
	a := workspaceApp()
	a.flows[0].process = "Odd | App"
	stats := buildOverview(a.flows)
	report := a.overviewReport(stats)
	for _, want := range []string{"# Overview", "## Top apps", "## Top domains", "## Status codes", "## Bandwidth", "Odd \\| App", "| Requests |"} {
		if !strings.Contains(report, want) {
			t.Fatalf("report lacks %q:\n%s", want, report)
		}
	}
}

func TestOverviewPageShowsSessionAndSelection(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 800)
	if err := tt.Click("Overview"); err != nil {
		t.Fatal(err)
	}
	if a.page != pageOverview || a.sidebarChoice != "overview" || !tt.HasText("Top apps") || !tt.HasText("api.example.com") {
		t.Fatalf("overview page: page=%v texts=%q", a.page, tt.Texts())
	}
	a.chosen.Clear()
	a.chosen.Add(2)
	step(tt)
	if err := tt.Click("Selection"); err != nil {
		t.Fatal(err)
	}
	if a.overviewScope != overviewChosen || !tt.HasText("Selection · 1 capture") {
		t.Fatalf("selection scope: %v %q", a.overviewScope, tt.Texts())
	}
}

func TestOverviewReturnFromInspection(t *testing.T) {
	a := workspaceApp()
	start := time.Unix(100, 0)
	a.flows[0].at, a.flows[1].at = start, start.Add(time.Second)
	a.flows[0].millis, a.flows[1].bytes = 50, 1024
	a.chosen.Replace(1, 2)
	a.overviewScope = overviewChosen
	a.openOverview()
	tt := newTester(t, a.view, 1200, 800)
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click("Errors · 1")
	click("Duration")
	if texts := tt.Texts(); slices.Index(texts, "/projects") < 0 || slices.Index(texts, "/projects") >= slices.Index(texts, "/login") {
		t.Fatalf("slowest request should rank first: %q", texts)
	}
	a.overviewState.window = overviewWindow{start, start.Add(time.Second)}
	v := scatterCoords(50, 0)
	a.overviewState.box = scatterBox{v.X, v.X, v.Y, v.Y, true}
	step(tt)
	click("Inspect #1")
	if a.page != pageLive || a.pickedID != 1 || a.chosen.Len() != 2 {
		t.Fatalf("inspection changed selection: %v, picked %d", a.chosen.Keys(), a.pickedID)
	}
	a.openOverview()
	step(tt)
	if !tt.HasText("Timeline · Errors") || !tt.HasText("Clear filters") || tt.HasText("/login") || a.overviewState.order != 1 {
		t.Fatalf("lost overview state: %q", tt.Texts())
	}
	click("Clear filters")
	if !tt.HasText("/login") || a.overviewState.box.active || !a.overviewState.window.from.IsZero() || a.chosen.Len() != 2 {
		t.Fatal("clear should reset only the chart filters")
	}
	a.closeActiveTab()
	if a.overviewState != (overviewState{}) {
		t.Fatal("closed overview kept its filters")
	}
}

func TestOverviewRankingPageSurvivesInspection(t *testing.T) {
	a := workspaceApp()
	for id := 3; id <= 60; id++ {
		a.flows = append(a.flows, flow{id: id, status: 200, millis: 100 - id})
	}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click("Overview")
	click("Duration")
	click(locales.GoForward())
	click("Inspect #8")
	first, last := a.views.activeView().rows.Visible()
	if a.pickedID != 8 || a.picked < first || a.picked >= last {
		t.Fatalf("picked #%d at %d, visible %d..%d", a.pickedID, a.picked, first, last)
	}
	click("Overview")
	if !tt.HasText("2/15") || !tt.HasText("Inspect #8") {
		t.Fatal("lost ranking page")
	}
	click("Response size")
	if !tt.HasText("1/15") {
		t.Fatal("new sort did not start with largest responses")
	}
}

func TestOverviewRepaintReusesCachedStats(t *testing.T) {
	a := workspaceApp()
	a.cachedOverview()
	if a.overviewCache.builds != 1 {
		t.Fatalf("first build: %d", a.overviewCache.builds)
	}
	a.cachedOverview()
	if a.overviewCache.builds != 1 {
		t.Fatalf("unchanged inputs rebuilt: %d", a.overviewCache.builds)
	}
	a.openOverview()
	tt := newTester(t, a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	builds := a.overviewCache.builds
	tt.Frame()
	tt.Frame()
	if a.overviewCache.builds != builds {
		t.Fatalf("a repaint rebuilt the stats: %d -> %d", builds, a.overviewCache.builds)
	}
	a.flows = append(a.flows, flow{id: 99, host: "new.example.com", status: 200})
	a.cachedOverview()
	if a.overviewCache.builds != builds+1 {
		t.Fatalf("a new flow did not rebuild: %d", a.overviewCache.builds)
	}
	a.overviewScope = overviewChosen
	a.cachedOverview()
	if a.overviewCache.builds != builds+2 {
		t.Fatalf("the chosen scope did not rebuild: %d", a.overviewCache.builds)
	}
	a.chosen.Add(7)
	a.cachedOverview()
	if a.overviewCache.builds != builds+3 {
		t.Fatalf("a selection change did not rebuild: %d", a.overviewCache.builds)
	}
}

func BenchmarkOverviewRepaint(b *testing.B) {
	a := workspaceApp()
	for i := range 100000 {
		a.flows = append(a.flows, flow{id: 1000 + i, process: "Browser", host: "api.example.com", status: 200, bytes: 2048})
	}
	a.cachedOverview()
	b.ReportAllocs()
	for b.Loop() {
		a.cachedOverview()
	}
}
