package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/egoist/mygo/ui"
)

// steadyCaptureFlow is one request as the soak's proxy publishes it: thirty
// headers and a small JSON response. The headers matter: each header row is a
// variable-aware field, so a new document per selected flow used to bind and
// key one handle per row on every arrival.
func steadyCaptureFlow(i int) capture.Flow {
	headers := http.Header{}
	raw := &strings.Builder{}
	for h := range 30 {
		name, value := fmt.Sprintf("X-Test-%02d", h), strings.Repeat("v", 32)
		headers.Set(name, value)
		fmt.Fprintf(raw, "%s: %s\r\n", name, value)
	}
	resp := http.Header{"Content-Type": {"application/json"}}
	return capture.Flow{
		ID: i + 1, Method: "GET", Scheme: "http", Host: "127.0.0.1:18080",
		Path: fmt.Sprintf("/item/%d", i), URL: fmt.Sprintf("http://127.0.0.1:18080/item/%d", i),
		Status: 200, Bytes: 512, Millis: 2,
		RequestHeaders: raw.String(), ResponseHeaders: "Content-Type: application/json\r\n",
		RequestHeader: headers, ResponseHeader: resp,
		ResponseBody: `{"ok":true}`,
	}
}

// TestAutoSelectHeapStaysFlatAtTheLimit appends 2,000 requests through the
// normal arrival path with the table at its 500-flow limit, one frame each, as
// auto-select does during a soak. Before the live document was reused, every
// selected flow built a new document and left its MyGo handle bindings and
// variable handles behind: this test grew 24% at 30 headers per flow, and the
// Linux soak grew 42.5 MiB per 10 minutes on the same path. At the limit the
// heap must be flat.
func TestAutoSelectHeapStaysFlatAtTheLimit(t *testing.T) {
	if raceEnabled {
		t.Skip("2,000 frames and their heap snapshots take minutes under -race")
	}
	a := workspaceApp()
	a.flows, a.frames = nil, map[int][]frame{}
	a.flowLimit, a.memoryLimit = 500, 512
	a.autoSelect = true
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.recount()
	a.applyFilter()
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()

	var samples []float64
	for i := range 2000 {
		a.mu.Lock()
		a.pending = append(a.pending, steadyCaptureFlow(i))
		a.mu.Unlock()
		a.drain()
		tt.Frame()
		switch i + 1 {
		case 500, 1000, 1500, 2000:
			heap := heapInUseMiB()
			samples = append(samples, heap)
			t.Logf("%d arrivals: %.1f MiB, %d rows, %d open documents", i+1, heap, len(a.flows), len(a.documents))
		}
	}
	if len(a.flows) != 500 {
		t.Fatalf("table holds %d rows, want its 500-flow limit", len(a.flows))
	}
	if len(a.documents) != 0 {
		t.Fatalf("auto-selection opened %d documents", len(a.documents))
	}
	// The first sample is warm-up: earlier tests' text and layout caches are
	// still being released. The limit is reached by then, so the later
	// samples compare the same 500 rows.
	low, high := samples[1], samples[1]
	for _, heap := range samples[2:] {
		low, high = min(low, heap), max(high, heap)
	}
	if high > low*1.1 {
		t.Fatalf("heap grew from %.1f MiB to %.1f MiB across 2,000 arrivals: %v", low, high, samples)
	}
}
