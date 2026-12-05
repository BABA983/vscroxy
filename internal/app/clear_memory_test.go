package app

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heapInUseMiB is what the app holds after two collections, as the release
// budget measures it: live bytes, not the high-water mark RSS keeps.
func heapInUseMiB() float64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapInuse) / (1 << 20)
}

// clearMemoryFlows is the macOS budget's 10,000-row mix: mostly a small JSON
// response, every tenth a 100 KiB one. Each large body is its own string, so
// the measurement does not share one backing array.
func clearMemoryFlows(first, n int) []flow {
	small := strings.Repeat(`{"ok":true}`, 18)
	at := time.Now().Add(-time.Hour)
	flows := make([]flow, n)
	for i := range flows {
		body := small
		if i%10 == 0 {
			body = strings.Repeat(fmt.Sprintf("%07d", first+i), 100<<10/7)
		}
		flows[i] = flow{
			id: first + i + 1, debugKey: fmt.Sprintf("k%d", first+i), live: true,
			method: "GET", scheme: "http", host: "127.0.0.1:18080",
			path: fmt.Sprintf("/item/%d", first+i), url: fmt.Sprintf("http://127.0.0.1:18080/item/%d", first+i),
			status: 200, bytes: len(body), millis: 3,
			reqHeaders: "Host: 127.0.0.1:18080\r\nUser-Agent: bench\r\nAccept: */*\r\n",
			resHeaders: "Content-Type: application/json\r\nContent-Length: 11\r\nServer: test\r\n",
			resBody:    body,
			reqHeader:  http.Header{"User-Agent": {"bench"}, "Accept": {"*/*"}},
			respHeader: http.Header{"Content-Type": {"application/json"}},
			at:         at.Add(time.Duration(first+i) * time.Millisecond),
			process:    "curl", processPath: "/usr/bin/curl",
		}
	}
	return flows
}

// TestClearKeepsHeapWithinTheUndoBudget is the release budget's Clear check:
// 10,000 rows go away, one Undo may keep them, and four more clears grow
// nothing. Before the undo snapshot counted against retention, and each clear
// also kept a whole-capture before/after copy, every Clear added the capture
// again (144.8 MiB, then +129.5 MiB per round in the same harness).
func TestClearKeepsHeapWithinTheUndoBudget(t *testing.T) {
	if raceEnabled {
		t.Skip("heap snapshots of a 10,000-row capture take minutes under -race")
	}
	a := workspaceApp()
	a.flows, a.frames = nil, map[int][]frame{}
	a.recount()
	a.applyFilter()
	baseline := heapInUseMiB()

	a.flowLimit = 100_000
	a.memoryLimit = 4096
	const rows = 10_000
	var after []float64
	for round := range 5 {
		a.flows = clearMemoryFlows(round*rows*2, rows)
		a.recount()
		a.applyFilter()
		a.clearCaptured()
		if a.bulkUndo.count != rows {
			t.Fatalf("clear %d kept %d undo rows, want %d", round+1, a.bulkUndo.count, rows)
		}
		after = append(after, heapInUseMiB())
		t.Logf("clear %d: %.1f MiB after GC, undo %.1f MiB", round+1, after[round], float64(a.bulkUndo.memory)/(1<<20))
		if elements := captureDeleteElements(a); elements != 1 {
			t.Fatalf("clear %d left %d capture undo elements, want only the newest", round+1, elements)
		}
	}

	// The undo budget is what the rows themselves keep: the same estimate the
	// live table holds them under. Allow the measured 20% for allocator slack.
	budget := baseline + float64(a.bulkUndo.memory)/(1<<20)
	if after[0] > budget*1.2 {
		t.Fatalf("after Clear heap %.1f MiB > 20%% over baseline %.1f MiB + undo budget %.1f MiB",
			after[0], baseline, float64(a.bulkUndo.memory)/(1<<20))
	}
	low, high := after[0], after[0]
	for _, heap := range after[1:] {
		low, high = min(low, heap), max(high, heap)
	}
	if high > low*1.1 {
		t.Fatalf("repeated clears grew heap from %.1f MiB to %.1f MiB: %v", low, high, after)
	}

	a.undo()
	if got := len(a.flows); got != rows {
		t.Fatalf("Undo after Clear restored %d rows, want %d", got, rows)
	}
}

// captureDeleteElements counts the capture-delete elements still on the undo
// stack. A bulk clear releases the previous one as it records the next.
func captureDeleteElements(a *app) int {
	n := 0
	for _, element := range a.undoHistory().Past() {
		if element.Code() == "capture.delete" {
			n++
		}
	}
	return n
}

// TestClearUndoKeepsSpilledBodiesOnDisk is the snapshot's memory side: a body
// already spilled stays in its file while Undo can restore the row, and the
// undo budget counts only the head it keeps in memory.
func TestClearUndoKeepsSpilledBodiesOnDisk(t *testing.T) {
	a := workspaceApp()
	a.flows, a.frames = nil, map[int][]frame{}
	dir := t.TempDir()
	body := dir + "/body.bin"
	if err := writeSpillFile(body, 4<<20); err != nil {
		t.Fatal(err)
	}
	a.flows = []flow{{id: 1, live: true, method: "GET", scheme: "http", host: "a.test", path: "/big",
		resFile: body, resSize: 4 << 20, resBody: ""}}
	a.recount()
	a.applyFilter()
	a.clearCaptured()
	if got := a.bulkUndo.memory; got >= 1<<20 {
		t.Fatalf("undo budget counts a spilled body as %.1f MiB", float64(got)/(1<<20))
	}
	if !fileExists(body) {
		t.Fatal("Clear deleted a spilled body while its Undo was reachable")
	}
	a.undo()
	restored, ok := a.current()
	if !ok || restored.resFile != body || restored.resBody != "" {
		t.Fatalf("Undo reloaded or lost the spilled body: %+v %v", restored, ok)
	}
}

func writeSpillFile(path string, n int) error {
	return os.WriteFile(path, []byte(strings.Repeat("x", n)), 0o600)
}
