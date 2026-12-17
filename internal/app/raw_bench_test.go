package app

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Select and Switch measure a round trip. Close includes opening the tab;
// run each size in a separate process with -benchtime=1x for one post-GC
// delta including Reopen history, without prior windows' garbage.
func BenchmarkRaw(b *testing.B) {
	for _, tc := range []struct {
		name   string
		size   int
		ending string
	}{
		{"1MiB", 1, "\n"}, {"4MiB", 4, "\n"}, {"8MiB", 8, "\n"}, {"Single1MiB", 1, ""},
	} {
		for _, action := range []string{"Type", "Select", "Switch", "Search", "Cancel", "Close"} {
			b.Run(tc.name+"/"+action, func(b *testing.B) {
				benchmarkRawAction(b, tc.size<<20, tc.ending, action)
			})
		}
	}
}

func benchmarkRawAction(b *testing.B, size int, ending, action string) {
	a := workspaceApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://example.org"}, "draft:small")
	small := a.requestDocument
	tt := newTester(b, a.view, 1280, 800)
	tt.Frame()
	var before, after runtime.MemStats
	if action == "Close" {
		runtime.GC()
		runtime.ReadMemStats(&before)
	}
	open := func() *requestDocument {
		line := strings.Repeat("a", 128-len(ending)) + ending
		body := strings.Repeat(line, size/len(line))
		body = body[:len(body)-6] + "needle"
		a.addDocument(savedRequest{Method: "POST", URL: "https://example.org", Body: body}, "draft:large")
		d := a.requestDocument
		d.composeTab = composeTabBody
		step(tt)
		if d.bodyEditor == nil || len(d.composeBody) != size {
			b.Fatal("Raw did not mount")
		}
		return d
	}
	b.ReportAllocs()
	if action == "Close" {
		for b.Loop() {
			a.closeDocument(open())
			step(tt)
			if len(a.documents) != 1 {
				b.Fatal("tab did not close")
			}
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		runtime.KeepAlive(a)
		b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)), "B/live-delta")
		return
	}
	d := open()
	d.unicodeHandle("body").Focus()
	tt.Frame()
	switch action {
	case "Type":
		for b.Loop() {
			tt.Type("x")
		}
		if len(d.composeBody) != size+b.N {
			b.Fatal("typing missed Raw")
		}
	case "Select":
		for b.Loop() {
			tt.Key(ui.Shift, ui.KeyRight)
			if d.bodyEditor.Cursor() != 1 {
				b.Fatal("selection did not move")
			}
			tt.Key(ui.Shift, ui.KeyLeft)
		}
	case "Switch":
		for b.Loop() {
			a.activateDocument(small)
			step(tt)
			if a.requestDocument != small {
				b.Fatal("did not switch away")
			}
			a.activateDocument(d)
			step(tt)
			if a.requestDocument != d {
				b.Fatal("did not return to Raw")
			}
		}
	case "Search", "Cancel":
		if action == "Cancel" {
			// Cancel on the first streamed URL match as the worker enters
			// the body. A fixed sleep can outlast the entire scan.
			d.composeURL += "/needle"
		}
		q, _ := compileSearchQuery("needle", nil)
		s := a.searchSnapshot(q, searchScopeRequests)
		if action == "Cancel" {
			s.batch = 1
		}
		var tail time.Duration
		var canceled int
		for b.Loop() {
			sink := make(chan searchBatch, 2)
			if action == "Search" {
				scanSearch(b.Context(), s, 1, sink, nil)
				if len(sink) != 2 || len((<-sink).results) != 1 {
					b.Fatal("missing match")
				}
				continue
			}
			ctx, cancel := context.WithCancel(b.Context())
			done := make(chan struct{})
			go func() { scanSearch(ctx, s, 1, sink, nil); close(done) }()
			first := <-sink
			start := time.Now()
			cancel()
			<-done
			tail += time.Since(start)
			if len(first.results) != 1 || first.results[0].target.code != problemFieldURL {
				b.Fatal("missing initial URL match")
			}
			if len(sink) == 0 {
				canceled++
			}
		}
		if action == "Cancel" {
			b.ReportMetric(float64(tail.Nanoseconds())/float64(b.N), "ns/cancel")
			b.ReportMetric(float64(canceled)/float64(b.N), "no-late-batch/op")
		}
	}
}
