package app

// Benchmarks for a long capture, the regression measures of the performance
// plan: a table of 100,000 requests, scrolled, filtered, searched, and taking
// new traffic. Run them with
//
//	go test -run '^$' -bench . ./internal/app

import (
	"fmt"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/egoist/mygo/ui"
)

const benchFlows = 100_000

// benchApp is a workspace holding n captured requests across 200 hosts and
// 8 apps, each with a small JSON response, as a day of browsing leaves.
func benchApp(n int) *app {
	a := workspaceApp()
	a.flowLimit = n + 1000 // past the largest choice in Settings, on purpose
	a.memoryLimit = 1 << 20
	start := time.Now().Add(-time.Duration(n) * time.Second)
	a.flows = make([]flow, n)
	for i := range a.flows {
		host := fmt.Sprintf("api%d.example.com", i%200)
		path := fmt.Sprintf("/v1/items/%d", i)
		a.flows[i] = flow{
			id: i + 1, method: []string{"GET", "POST", "PUT", "DELETE"}[i%4], scheme: "https",
			host: host, path: path, url: "https://" + host + path,
			status: []int{200, 200, 201, 304, 404, 500}[i%6], millis: i % 1500, bytes: 400 + i%4000,
			process: fmt.Sprintf("App %d", i%8), at: start.Add(time.Duration(i) * time.Second),
			resBody: fmt.Sprintf(`{"id":%d,"name":"item %d","tags":["a","b"]}`, i, i),
		}
	}
	a.recount()
	a.applyFilter()
	return a
}

// newFlows are batch requests the capture core publishes in one frame.
func newFlows(from, batch int) []capture.Flow {
	out := make([]capture.Flow, batch)
	for i := range out {
		id := from + i
		out[i] = capture.Flow{ID: id, Method: "GET", Scheme: "https", Host: "live.example.com", Path: fmt.Sprintf("/%d", id), Status: 200, Kind: "http", At: time.Now()}
	}
	return out
}

// Measure the model operation, including pin-first ordering but no UI frames.
func BenchmarkPin100k(b *testing.B) {
	a := benchApp(benchFlows)
	for b.Loop() {
		a.togglePin(a.flows[benchFlows/2])
	}
}

// BenchmarkFilter100k is the table narrowed by a sidebar choice and a status
// condition, as one click or keystroke does.
func BenchmarkFilter100k(b *testing.B) {
	a := benchApp(benchFlows)
	a.filter, a.filterStatus = "host:api7.example.com", "2xx"
	for b.Loop() {
		a.applyFilter()
	}
	b.ReportMetric(float64(len(a.visible)), "rows")
}

// BenchmarkSearch100k is the search field matching host and path, as each
// typed character does.
func BenchmarkSearch100k(b *testing.B) {
	a := benchApp(benchFlows)
	a.query = "items/99"
	for b.Loop() {
		a.applyFilter()
	}
	b.ReportMetric(float64(len(a.visible)), "rows")
}

// A new keystroke replaces the query before the debounce expires. Measure
// only the work that must finish before the UI can draw that keystroke.
func BenchmarkSearchKeystroke100k(b *testing.B) {
	for _, tc := range []struct{ name, prefix string }{
		{"Text", "item "},
		{"JSON", `response.json.tags[0] = a AND response.json.name:item AND response.json.id = `},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a := benchApp(benchFlows)
			a.views.init(a, "")
			defer a.views.stopSearch()
			i := 0
			for b.Loop() {
				i = 1 - i
				a.query = tc.prefix + []string{"99", "999"}[i]
				a.applyQuery()
				if a.views.activeView().run == nil {
					b.Fatal("no body search")
				}
			}
		})
	}
}

// Include the debounce, full body workers and publishing results. Alternate
// body-only terms so each iteration searches a cold result cache.
func BenchmarkFullTextSearch100k(b *testing.B) {
	a := benchApp(benchFlows)
	a.views.init(a, "")
	i := 0
	for b.Loop() {
		i = 1 - i
		a.query = []string{"item 999", "item 888"}[i]
		a.applyQuery()
		settle(b, a, &a.views)
		if len(a.visible) != 111 {
			b.Fatalf("got %d body hits", len(a.visible))
		}
	}
}

func BenchmarkFullTextArrival100k(b *testing.B) {
	a := benchApp(benchFlows)
	a.views.init(a, "")
	a.query = "@failed item 999"
	a.applyQuery()
	settle(b, a, &a.views)
	rows := make([]int, 50)
	for i := range rows {
		rows[i] = len(a.flows)
		a.flows = append(a.flows, flow{id: len(a.flows) + 1, status: 200 + 300*(i%2), resBody: "item 999"})
	}
	a.recount()
	n := len(a.visible)
	for b.Loop() {
		a.visible, a.activityRows = a.visible[:n], a.activityRows[:n]
		a.showArrivals(rows)
		if len(a.visible) != n+25 {
			b.Fatalf("got %d new hits", len(a.visible)-n)
		}
	}
}

// Expand a narrow search back to all 10,000 endpoints, including the
// disclosure rows and the waterfall, not just the matching pass.
func BenchmarkEndpointFilter10k(b *testing.B) {
	a := benchApp(10_000)
	a.views.init(a, "")
	v := a.views.activeView()
	v.traffic.mode = trafficMode{group: trafficEndpoint, waterfall: true}
	tt := newTester(b, a.view, 1440, 900)
	step(tt)
	for b.Loop() {
		b.StopTimer()
		a.query = "items/9"
		a.applyFilter()
		step(tt)
		tt.Frame()
		b.StartTimer()
		a.query = "items"
		a.applyFilter()
		step(tt)
		tt.Frame()
	}
	if len(v.traffic.rows) != 20_000 {
		b.Fatalf("got %d rows, want 10,000 requests and 10,000 headers", len(v.traffic.rows))
	}
}

// BenchmarkScroll100k is one frame of the table scrolled by a wheel step.
func BenchmarkScroll100k(b *testing.B) {
	a := benchApp(benchFlows)
	tt := newTester(b, a.view, 1280, 800)
	tt.Frame()
	step := float32(240)
	for b.Loop() {
		tt.Scroll(ui.Point{X: 400, Y: 400}, 0, step)
		step = -step // back and forth, never pinned to an end
		tt.Frame()
	}
}

// BenchmarkArrival100k is one frame in which 50 new requests reach a table
// of 100,000 and the oldest leave it: the frame a live capture repeats.
func BenchmarkArrival100k(b *testing.B) {
	a := benchApp(benchFlows)
	a.flowLimit = benchFlows
	tt := newTester(b, a.view, 1280, 800)
	tt.Frame()
	next := benchFlows + 1
	for b.Loop() {
		a.pending = newFlows(next, 50)
		next += 50
		step(tt)
	}
	if len(a.flows) != benchFlows {
		b.Fatalf("table holds %d requests, want %d", len(a.flows), benchFlows)
	}
}
