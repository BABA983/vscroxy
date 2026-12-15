package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
)

func TestTimingHistoryMatchesOnlyEarlierComparableRequests(t *testing.T) {
	var flows []flow
	for i := range 32 {
		flows = append(flows, flow{id: i + 1, method: "GET", scheme: "https", host: "shop.test", path: "/items?page=1", status: 200,
			timing: &capture.Timing{TotalNS: int64(i+2) * 1e6, Phases: []capture.TimingPhase{{Name: "Wait", DurationNS: int64(i+1) * 1e6}}}})
	}
	flows[21].method = "POST"
	flows[22].host = "other.test"
	flows[23].scheme = "http"
	flows[24].path = "/items/1"
	flows[25].status = 404
	flows[26].timing.Reused = true
	flows[27].timing.Truncated = true
	flows[28].timing.Phases[0].Incomplete = true
	flows[29].timing.Phases[0].Failed = true
	flows[30].path = "/items?page=2"
	h := timingHistory(flows, flows[30])
	if len(h) != 20 || h[0].id != 2 || h[19].id != 21 || h[19].Timing != flows[20].timing {
		t.Fatal("wrong history window")
	}
	if got := timingMedian(h, "Wait"); got != 11500*time.Microsecond {
		t.Fatalf("wait median = %v", got)
	}
	if got := timingMedian(h[:3], ""); got != 4*time.Millisecond {
		t.Fatalf("total median = %v", got)
	}
	h[0].Phases = append(h[0].Phases, capture.TimingPhase{Name: "Wait"})
	if timingMedian(h, "Wait") >= 0 || timingMedian(h, "TLS") >= 0 {
		t.Fatal("ambiguous or missing baseline")
	}
}

func TestTimingEvidence(t *testing.T) {
	var samples []timingSample
	for i, ms := range []int64{100, 300, 200, 400} {
		f := flow{bytes: []int{100, 300, 800, 4000}[i], respHeader: http.Header{"Server-Timing": {"db;dur=10, cache;dur=0"}}, timing: &capture.Timing{Phases: []capture.TimingPhase{{Name: "Receive", DurationNS: ms * 1e6}}}}
		if i == 1 {
			f.resTrailer = http.Header{"Server-Timing": {"db;dur=1"}}
		}
		if i == 3 {
			f.respHeader.Set("Server-Timing", "db;dur=30, cache;dur=12, other;dur=50")
		}
		samples = append(samples, sampleTiming(&f))
	}
	if changes := serverChanges(samples); len(changes) != 1 || changes[0] != (timingChange{"cache", 0, 12 * time.Millisecond}) {
		t.Fatalf("metrics: %v", changes)
	}
	if change := changedPhase(samples, inspect.TooFew); change != (timingChange{"Receive", 200 * time.Millisecond, 400 * time.Millisecond}) {
		t.Fatalf("phase: %v", change)
	}
	if lines := transferEvidence(samples); len(lines) != 3 || !strings.Contains(lines[1], humanBytes(1000)+"/s → "+humanBytes(10000)+"/s") {
		t.Fatalf("rates: %v", lines)
	}
	samples[0].Phases[0].DurationNS = 0
	if len(transferEvidence(samples)) != 2 {
		t.Fatal("zero-duration rate")
	}
	samples[0].Phases = nil
	if changedPhase(samples, inspect.TooFew).name != "" {
		t.Fatal("attribution despite missing phase")
	}
}

func TestTimingPhaseUsesDiagnosisWindow(t *testing.T) {
	var samples []timingSample
	for _, ms := range []int64{500, 400, 300, 200, 60, 70, 90, 140} {
		samples = append(samples, timingSample{Timing: &capture.Timing{Phases: []capture.TimingPhase{
			{Name: "Wait", DurationNS: ms * 1e6},
		}}})
	}
	for kind, want := range map[inspect.TrendKind]timingChange{
		inspect.Recovered: {"Wait", 350 * time.Millisecond, 80 * time.Millisecond},
		inspect.Variable:  {"Wait", 80 * time.Millisecond, 350 * time.Millisecond},
		inspect.Slowing:   {}, // The last point is faster than the first of the last five.
		inspect.Spike:     {},
	} {
		if got := changedPhase(samples, kind); got != want {
			t.Errorf("kind %d: got %v, want %v", kind, got, want)
		}
	}
}
