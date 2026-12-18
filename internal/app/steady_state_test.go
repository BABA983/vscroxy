// MyGo's inspector records every remake for the lifetime of a Tester. Measure
// the release build so that history isn't counted as retained traffic.
//go:build mygo_noinspector

package app

import (
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
)

// steadyCaptureFlow is one request as the soak's proxy publishes it: thirty
// headers and a small JSON response. The headers matter: each header row is a
// variable-aware field, so a new document per selected flow used to bind and
// key one handle per row on every arrival.
func steadyCaptureFlow(i, endpoints int) capture.Flow {
	headers := http.Header{}
	raw := &strings.Builder{}
	for h := range 30 {
		name, value := fmt.Sprintf("X-Test-%02d", h), strings.Repeat("v", 32)
		headers.Set(name, value)
		fmt.Fprintf(raw, "%s: %s\r\n", name, value)
	}
	resp := http.Header{"Content-Type": {"application/json"}}
	// Cycle through the same endpoints after warm-up so MyGo's text cache
	// stops growing. IDs stay unique: every arrival still replaces a row.
	path := fmt.Sprintf("/item/%d", i%endpoints)
	return capture.Flow{
		ID: i + 1, Method: "GET", Scheme: "http", Host: "127.0.0.1:18080",
		Path: path, URL: "http://127.0.0.1:18080" + path,
		Status: 200, Bytes: 512, Millis: 2,
		RequestHeaders: raw.String(), ResponseHeaders: "Content-Type: application/json\r\n",
		RequestHeader: headers, ResponseHeader: resp,
		ResponseBody: `{"ok":true}`,
	}
}

// TestAutoSelectHeapStaysFlatAtTheLimit appends 3,000 requests through the
// normal arrival path with the table at its 500-flow limit, one frame each, as
// auto-select does during a soak. Before the live document was reused, every
// selected flow built a new document and left its MyGo handle bindings and
// variable handles behind: this test grew 24% at 30 headers per flow, and the
// Linux soak grew 42.5 MiB per 10 minutes on the same path. At the limit the
// heap must be flat.
func TestAutoSelectHeapStaysFlatAtTheLimit(t *testing.T) {
	if raceEnabled {
		t.Skip("3,000 frames and their heap snapshots take minutes under -race")
	}
	a := workspaceApp()
	a.flows, a.frames = nil, map[int][]frame{}
	a.flowLimit, a.memoryLimit = 500, 512
	a.autoSelect = true
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()

	var live, spans []float64
	for i := range 3000 {
		a.mu.Lock()
		a.pending = append(a.pending, steadyCaptureFlow(i, a.flowLimit))
		a.mu.Unlock()
		a.drain()
		step(tt)
		if a.pickedID != i+1 {
			t.Fatalf("auto-selected flow %d, want %d", a.pickedID, i+1)
		}
		if (i+1)%a.flowLimit == 0 {
			inUse := heapInUseMiB() // forces two collections
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			allocated := float64(m.HeapAlloc) / (1 << 20)
			// Track live objects after the first turnover. HeapInuse also
			// counts unused space in spans: MyGo's style table can still
			// expand during the next turnover. Measure spans for three more.
			if i+1 >= 2*a.flowLimit {
				live = append(live, allocated)
			}
			if i+1 >= 3*a.flowLimit {
				spans = append(spans, inUse)
			}
			t.Logf("%d arrivals: %.1f MiB live, %.1f MiB in use, %d rows, %d open documents", i+1, allocated, inUse, len(a.flows), len(a.documents))
		}
	}
	if len(a.flows) != 500 {
		t.Fatalf("table holds %d rows, want its 500-flow limit", len(a.flows))
	}
	if len(a.documents) != 0 {
		t.Fatalf("auto-selection opened %d documents", len(a.documents))
	}
	// The limit is reached by the first sample; the later ones compare the
	// same 500 rows. Earlier tests' caches can still be settling, so the test
	// is that the heap comes back to its minimum and does not trend up, not
	// that every early sample is already low. Before the fix it rose at every
	// sample (38.5 -> 73.7 MiB).
	for name, samples := range map[string][]float64{"live heap": live, "heap spans": spans} {
		low, last := slices.Min(samples), samples[len(samples)-1]
		if last > low*1.1 {
			t.Errorf("%s rose from its %.1f MiB minimum to %.1f MiB: %v", name, low, last, samples)
		}
	}
}
