package app

import (
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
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
	if len(h) != 20 || h[0] != flows[20].timing || h[19] != flows[1].timing {
		t.Fatal("wrong history window")
	}
	if got := timingMedian(h, "Wait"); got != 11500*time.Microsecond {
		t.Fatalf("wait median = %v", got)
	}
	if got := timingMedian(h[:3], ""); got != 21*time.Millisecond {
		t.Fatalf("total median = %v", got)
	}
	h[0].Phases = append(h[0].Phases, capture.TimingPhase{Name: "Wait"})
	if timingMedian(h, "Wait") >= 0 || timingMedian(h, "TLS") >= 0 {
		t.Fatal("ambiguous or missing baseline")
	}
}
