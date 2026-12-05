package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestRetentionEstimateCoversHeadersAndFrames is the Linux 100k finding: the
// old estimate counted only body text and a flat 512 B, so 2048 MiB of flows
// with many headers and stream messages reached 2.9 GiB of RSS. Here 400
// flows carry a 4 KiB body, 300 short headers and 100 short messages against
// an 8 MiB limit; the headers' map overhead and the message structs were what
// the old text-only estimate left out.
func TestRetentionEstimateCoversHeadersAndFrames(t *testing.T) {
	a := workspaceApp()
	a.flows, a.frames = nil, map[int][]frame{}
	a.recount()
	a.applyFilter()
	baseline := heapInUseMiB()

	a.flowLimit = 100_000
	a.memoryLimit = 8
	body := strings.Repeat("x", 4<<10)
	value := "1"
	for i := range 400 {
		raw := &strings.Builder{}
		headers := http.Header{}
		for h := range 300 {
			name := fmt.Sprintf("X-%03d", h)
			headers.Set(name, value)
			fmt.Fprintf(raw, "%s: %s\r\n", name, value)
		}
		frames := make([]frame, 100)
		for j := range frames {
			frames[j] = frame{seq: j + 1, direction: "in", kind: "text", data: strings.Repeat("m", 256)}
		}
		a.flows = append(a.flows, flow{
			id: i + 1, debugKey: fmt.Sprintf("flow-%d", i+1), live: true,
			method: "GET", scheme: "http", host: "a.test", path: fmt.Sprintf("/%d", i),
			url: fmt.Sprintf("http://a.test/%d", i), status: 200,
			reqHeaders: raw.String(), resHeaders: raw.String(),
			reqHeader: headers, respHeader: headers.Clone(), resBody: body,
		})
		a.frames[i+1] = frames
		a.count(&a.flows[len(a.flows)-1], 1)
	}
	a.trimFlows()
	a.applyFilter()

	limit := int64(a.memoryLimit) << 20
	if a.tally.memory > limit {
		t.Fatalf("estimate %.1f MiB over the %d MiB limit", float64(a.tally.memory)/(1<<20), a.memoryLimit)
	}
	if len(a.flows) == 0 || len(a.flows) == 400 {
		t.Fatalf("retention kept %d of 400 flows; it neither trimmed nor kept a range", len(a.flows))
	}
	var content int64
	for i := range a.flows {
		f := &a.flows[i]
		content += int64(len(f.resBody)) + int64(len(f.reqHeaders)) + int64(len(f.resHeaders))
		for name, values := range f.reqHeader {
			content += int64(len(name))
			for _, v := range values {
				content += int64(len(v))
			}
		}
		for _, m := range a.frames[f.id] {
			content += int64(len(m.data))
		}
	}
	if a.tally.memory < content {
		t.Fatalf("estimate %.1f MiB is below the %.1f MiB of kept content",
			float64(a.tally.memory)/(1<<20), float64(content)/(1<<20))
	}
	growth := heapInUseMiB() - baseline
	if growth > float64(limit)/(1<<20)*1.5 {
		t.Fatalf("heap grew %.1f MiB for an 8 MiB limit (%d flows kept)", growth, len(a.flows))
	}
	t.Logf("kept %d flows, estimate %.1f MiB, heap growth %.1f MiB", len(a.flows),
		float64(a.tally.memory)/(1<<20), growth)
}
