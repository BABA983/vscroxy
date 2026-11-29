package uikit

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TestTimingBarIsCumulativeAndProportional checks the card's staircase: each
// bar starts where the one before it ended, and both its place and its width
// are the phase's share of the total. The phases are asymmetric on purpose, so
// a bar measured from the wrong edge or scaled by the wrong total shows.
func TestTimingBarIsCumulativeAndProportional(t *testing.T) {
	total := time.Second
	const track float32 = 600
	phases := []TimingPhase{
		{Start: 0, Duration: 100 * time.Millisecond},
		{Start: 100 * time.Millisecond, Duration: 300 * time.Millisecond},
		{Start: 400 * time.Millisecond, Duration: 600 * time.Millisecond},
	}
	want := []struct{ x, w float32 }{{0, 60}, {60, 180}, {240, 360}}
	var previousEnd float32
	for i, phase := range phases {
		x, w := timingBar(phase, total, track)
		if math.Abs(float64(x-want[i].x)) > 0.01 || math.Abs(float64(w-want[i].w)) > 0.01 {
			t.Fatalf("phase %d at (%v, %v), want (%v, %v)", i, x, w, want[i].x, want[i].w)
		}
		if math.Abs(float64(x-previousEnd)) > 0.01 {
			t.Fatalf("phase %d starts at %v, want the previous bar's end %v", i, x, previousEnd)
		}
		previousEnd = x + w
	}
	// A phase too short to see keeps a 2-point tick at its start, even at the
	// end of the track.
	for _, phase := range []TimingPhase{{Start: 0}, {Start: total}} {
		x, w := timingBar(phase, total, track)
		if w != 2 || x < 0 || x+w > track {
			t.Fatalf("zero phase at %v drew (%v, %v) in a %v track", phase.Start, x, w, track)
		}
	}
}

// TestStatusClassIconAndInk checks the class a status reads with: 2xx success,
// 3xx accent, 4xx warning, 5xx danger, and the same information icon in the
// quiet ink for a status outside them.
func TestStatusClassIconAndInk(t *testing.T) {
	th := Theme(false)
	for _, tc := range []struct {
		status int
		class  StatusClass
		icon   *ui.SVG
		ink    ui.Color
	}{
		{200, StatusSuccess, lucide.CircleCheck(), th.Success},
		{301, StatusRedirect, lucide.Info(), th.Accent},
		{404, StatusClientError, lucide.TriangleAlert(), th.Warning},
		{503, StatusServerError, lucide.CircleX(), th.Danger},
		{101, StatusOther, lucide.Info(), th.TextMuted},
	} {
		if got := ClassifyStatus(tc.status); got != tc.class {
			t.Fatalf("%d classified as %v, want %v", tc.status, got, tc.class)
		}
		if got := tc.class.Icon(); got != tc.icon {
			t.Fatalf("%v drew icon %p, want %p", tc.class, got, tc.icon)
		}
		if got := tc.class.Ink(th); got != tc.ink {
			t.Fatalf("%v inked %v, want %v", tc.class, got, tc.ink)
		}
	}
}

// TestByteSizeKeepsTwoDecimals checks the cards' byte format: whole bytes, then
// KB and MB with two decimals so a size that differs by a hundredth of a unit
// does not read as the same size.
func TestByteSizeKeepsTwoDecimals(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want string
	}{
		{0, "0 B"},
		{43, "43 B"},
		{1023, "1023 B"},
		{1024, "1.00 KB"},
		{729*1024 + 133, "729.13 KB"},
		{1226834, "1.17 MB"},
	} {
		if got := ByteSize(tc.n); got != tc.want {
			t.Fatalf("ByteSize(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}
