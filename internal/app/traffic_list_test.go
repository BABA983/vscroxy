package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/locales"
)

func TestTrafficWaterfallUsesCompletions(t *testing.T) {
	base := time.Unix(1700000000, 0)
	flows := []flow{
		{at: base.Add(600 * time.Millisecond), millis: 200},
		{at: base.Add(800 * time.Millisecond), millis: 800},
		{at: base.Add(time.Second), millis: 0},
		{millis: 9000}, {at: base.Add(time.Hour), millis: -1},
	}
	p := trafficPresentation{mode: trafficMode{waterfall: true}}
	l := p.layout(flows, []int{2, 0, 4, 1, 3})
	if !l.start.Equal(base) || l.end.Sub(base) != time.Second {
		t.Fatalf("axis %v to %v", l.start, l.end)
	}
	for i, want := range [][2]float32{{.4, .2}, {0, .8}, {1, 0}, {}, {}} {
		x, w := l.bar(&flows[i])
		if x != want[0] || w != want[1] {
			t.Errorf("row %d: (%v,%v), want %v", i, x, w, want)
		}
	}
	if single := p.layout(flows, []int{0}); single.end.Sub(single.start) != 200*time.Millisecond {
		t.Fatal("filtered axis still includes excluded requests")
	}
	if empty := p.layout(flows, []int{3, 4}); !empty.start.IsZero() || !empty.end.IsZero() {
		t.Fatal("invented a start")
	}
}

func TestTrafficImportedStarts(t *testing.T) {
	a := galleryApp()
	entry := harEntry{StartedDateTime: "2026-01-01T12:00:00Z", Time: 725, Request: harRequest{URL: "https://example.org/"}}
	f, ok := harFlow(entry)
	if !ok {
		t.Fatal("HAR rejected")
	}
	a.addHARFlows([]flow{f})
	last := a.flows[len(a.flows)-1:]
	if got := harFromFlows(last).Log.Entries[0].StartedDateTime; got != entry.StartedDateTime {
		t.Fatalf("round trip start %s", got)
	}
	imported, _ := captureFlow(imports.CaptureFlow{At: f.at, Millis: 725})
	if !imported.waterfallStart().Equal(f.at) || !last[0].waterfallStart().Equal(f.at) {
		t.Fatal("import duration subtracted twice")
	}
}

func TestTrafficGroupsKeepOrderAndScope(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 59, 0, time.Local)
	flows := []flow{
		{host: "api.test", method: "GET", path: "/items?id=1", process: "App", at: start},
		{host: "cdn.test", method: "GET", path: "/items", process: "App", at: start.Add(time.Second)},
		{host: "api.test", method: "POST", path: "/items", status: 500, process: "CLI", at: start},
		{host: "api.test", method: "GET", path: "/items?id=2", status: 401},
	}
	visible := []int{3, 1, 2, 0}
	for group, want := range map[trafficGroup][]int{
		trafficEndpoint: {-1, 3, 0, -2, 1, -3, 2}, trafficDomain: {-1, 3, 2, 0, -2, 1}, trafficApp: {-1, 3, -2, 1, 0, -3, 2}, trafficMinute: {-1, 3, -2, 1, -3, 2, 0},
	} {
		p := trafficPresentation{mode: trafficMode{group: group}}
		if got := p.layout(flows, visible); !slices.Equal(got.rows, want) {
			t.Errorf("group %v: %v want %v", group, got.rows, want)
		}
	}
	p := trafficPresentation{mode: trafficMode{group: trafficDomain}, folded: map[string]bool{"api.test": true}}
	l := p.layout(flows, visible)
	if !slices.Equal(l.rows, []int{-1, -2, 1}) || l.sections[0].errors != 2 || len(l.sections[0].members) != 3 {
		t.Fatalf("folded %+v", l)
	}
	if got := p.layout(flows, visible[2:]); got.sections[0].errors != 1 || len(got.sections[0].members) != 2 {
		t.Fatal("stale group summary")
	}
}

func TestTrafficMenuSelectionAndOverview(t *testing.T) {
	a := galleryApp()
	a.views.init(a, "")
	tt := newTester(t, a.view, 1500, 850)
	tt.Frame()
	tt.Frame()
	v := a.views.activeView()
	if err := pickMenu(tt, locales.MoreCaptureOptions(), locales.TrafficWaterfall()); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.TrafficFlat(), locales.Domain()); err != nil {
		t.Fatal(err)
	}
	if !v.traffic.mode.waterfall || v.traffic.mode.group != trafficDomain {
		t.Fatal(v.traffic.mode)
	}
	if err := tt.Click("POST  api.example.com/v1/login"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.pickedID != 2 || !a.chosen.Has(2) {
		t.Fatalf("picked %d chosen %v", a.pickedID, a.chosen.Keys())
	}
	if err := tt.Click("▾  api.example.com"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	a.overviewScope = overviewFiltered
	if !v.traffic.folded["api.example.com"] || len(a.visible) != 6 || a.liveOverview(overviewWindow{}).captures != 6 || a.pickedID != 2 {
		t.Fatal("fold changed the active scope or selection")
	}
	a.openOverview()
	step(tt)
	a.inspectCapture(6)
	step(tt)
	tt.Frame()
	if v.traffic.folded["api.example.com"] || a.pickedID != 6 || !tt.HasText("DELETE  api.example.com/v1/projects/12") {
		t.Fatal("Overview failed to reveal a folded request")
	}
	if err := tt.Click(locales.TrafficTable()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.traffic.mode != (trafficMode{}) || a.pickedID != 6 {
		t.Fatal("return to table lost selection")
	}
}

func TestTrafficSplitIsolation(t *testing.T) {
	a := splitTestApp(t)
	left, right := a.views.groupViews()[0], a.views.groupViews()[1]
	left.traffic.mode = trafficMode{group: trafficDomain, waterfall: true}
	left.traffic.folded = map[string]bool{"api.example.com": true}
	tt := newTester(t, a.view, 1500, 900)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("▸  api.example.com") || right.traffic.mode != (trafficMode{}) {
		t.Fatal("split inherited sibling layout")
	}
	groupFilter(a, 1, "all", "health")
	step(tt)
	tt.Frame()
	if !slices.Equal(groupIDs(a, 1), []int{4}) || !slices.Equal(left.traffic.rows, []int{-1, -2, 3}) {
		t.Fatalf("left %v right %v", left.traffic.rows, groupIDs(a, 1))
	}
}

func TestTrafficVirtualRows(t *testing.T) {
	a := galleryApp()
	seed := a.flows
	a.flows = make([]flow, 10000)
	for i := range a.flows {
		a.flows[i] = seed[i%len(seed)]
		a.flows[i].id = i + 1
	}
	a.recount()
	a.applyFilter()
	a.views.init(a, "")
	v := a.views.activeView()
	v.traffic.mode = trafficMode{group: trafficDomain, waterfall: true}
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, target := range []int{0, 10002, 0} {
		v.rows.ScrollTo(target, 0)
		tt.Frame()
		tt.Frame()
		first, end := v.rows.Visible()
		made := 0
		for _, text := range tt.Texts() {
			if strings.HasSuffix(text, " ms") {
				made++
			}
		}
		t.Logf("target %d visible [%d,%d) duration texts %d", target, first, end, made)
		if target < first || target >= end || end-first > 80 || made < 10 || made > 80 {
			t.Fatal("list did not virtualize or reveal the target")
		}
	}
}
