package app

// Benchmarks for the macOS release budget's large-capture cases. They build
// the app the way the other benchmarks do, then fill a.flows directly: the
// capture itself is not under test, only what one frame or one document sync
// does with 100,000 rows.

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// benchmarkFlowApp is a workspace with n captured rows, already filtered and
// counted as if they had arrived. liveHTTPS makes every tenth row a decrypted
// HTTPS request, or leaves every row plain HTTP so the guide stays open.
func benchmarkFlowApp(n int, liveHTTPS bool) *app {
	a := workspaceApp()
	a.flows = make([]flow, n)
	at := time.Now().Add(-time.Duration(n) * time.Millisecond)
	for i := range a.flows {
		scheme, port := "http", 80
		if liveHTTPS && i%10 == 0 {
			scheme, port = "https", 443
		}
		a.flows[i] = flow{
			id: i + 1, debugKey: fmt.Sprintf("flow-%d", i+1), live: true,
			method: "GET", scheme: scheme, host: fmt.Sprintf("host-%02d.example.com", i%40),
			path: fmt.Sprintf("/api/items/%d", i), url: fmt.Sprintf("%s://host-%02d.example.com:%d/api/items/%d", scheme, i%40, port, i),
			status: 200, bytes: 512, millis: 4, at: at.Add(time.Duration(i) * time.Millisecond),
			process: "Browser", processPath: "/usr/bin/browser",
			reqHeaders: "Accept: application/json\r\n", resHeaders: "Content-Type: application/json\r\n",
		}
	}
	a.frames = map[int][]frame{}
	a.recount()
	a.applyFilter()
	return a
}

// BenchmarkGuideSteps100k measures the guide's per-frame completion check on a
// 100,000-row capture. Before the facts were incremental this walked every
// row, several times a frame.
func BenchmarkGuideSteps100k(b *testing.B) {
	a := benchmarkFlowApp(100_000, false)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = a.guideSteps()
	}
}

// BenchmarkGuideBannerFrame100k builds one full window frame with the setup
// guide's banner open over 100,000 HTTP rows, as a fresh capture looks.
func BenchmarkGuideBannerFrame100k(b *testing.B) {
	a := benchmarkFlowApp(100_000, false)
	a.guide = true
	a.certificate.checked = true
	a.systemProxy.checked = true
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}

// BenchmarkGuideBannerFrame100kClosed is the same frame with the guide
// closed, the budget's other number.
func BenchmarkGuideBannerFrame100kClosed(b *testing.B) {
	a := benchmarkFlowApp(100_000, false)
	a.guide = false
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}

// BenchmarkSyncDocument100k50Drafts is the per-frame registry sync at
// 100,000 rows with 50 edited captures and 50 drawn captured documents. Before
// the ID lookup it scanned every flow twice for each entry.
func BenchmarkSyncDocument100k50Drafts(b *testing.B) {
	a := benchmarkFlowApp(100_000, true)
	a.page = pageSession
	a.flowDrafts = make(map[int]*requestDocument, 50)
	a.capturedRows = make(map[string]*capturedRowHandles, 50)
	for i := range 50 {
		id := (i + 1) * 1000
		a.flowDrafts[id] = &requestDocument{}
		a.capturedRows[fmt.Sprintf("draft-%d", id)] = &capturedRowHandles{}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		a.syncDocument()
	}
}
