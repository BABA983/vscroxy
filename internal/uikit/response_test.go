package uikit

import (
	"math"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
		ink    s.Color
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

// TestBreakNetworkKeepsNamesWhole checks the places a network value may wrap:
// a cipher only after its underscores and an address only after its colons,
// so a name is never cut through a word as TLS_AES_256_GCM_SHA3|84 was.
func TestBreakNetworkKeepsNamesWhole(t *testing.T) {
	for _, tc := range []struct {
		value   string
		divider byte
	}{
		{"TLS_AES_256_GCM_SHA384", '_'},
		{"2001:db8:85a3:8d3:1319:8a2e:370:7334", ':'},
	} {
		got := breakNetwork(tc.value)
		if strings.ReplaceAll(got, "\u200b", "") != tc.value {
			t.Errorf("breakNetwork(%q) = %q, which is not the same text", tc.value, got)
		}
		for i := 0; i < len(got); i++ {
			if got[i] == ' ' {
				t.Fatalf("breakNetwork(%q) added a space: %q", tc.value, got)
			}
		}
		for _, r := range strings.SplitAfter(got, "\u200b") {
			part := strings.TrimSuffix(r, "\u200b")
			if part == "" {
				continue
			}
			if !strings.Contains(r, "\u200b") {
				continue
			}
			if part[len(part)-1] != tc.divider {
				t.Errorf("breakNetwork(%q) = %q breaks after %q, not after %q", tc.value, got, part[len(part)-1], tc.divider)
			}
		}
	}
	// A value with neither divider keeps the tip's rule: a long hyphenated
	// cipher still gets places to wrap.
	if got := breakNetwork("ECDHE-RSA-AES128-GCM-SHA256"); !strings.Contains(got, "-\u200b") {
		t.Errorf("a hyphenated cipher did not break after its hyphens: %q", got)
	}
}

// TestNetworkCardKeySharesFirstLine checks a network row whose value wraps:
// the key's ink is centred on the value's first line, not on the middle of
// the two lines it grew to.
func TestNetworkCardKeySharesFirstLine(t *testing.T) {
	theme := Theme(false)
	facts := NetworkFacts{
		Version:     "HTTP/2",
		Remote:      "2001:db8:85a3:8d3:1319:8a2e:370:7334",
		TLSProtocol: "TLSv1.3",
		Cipher:      "TLS_AES_256_GCM_SHA384",
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(theme)
		// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Background), s.Padding(24)).Children(func() {
			ResponseNetwork("HTTP/2", facts)
		})
	}, 420, 520)
	tt.SetLocale("en-US")
	tt.Frame()
	label, ok := tt.Find("Network HTTP/2")
	if !ok {
		t.Fatal("the network item is missing")
	}
	tt.Move(label.X+label.W/2, label.Y+label.H/2)
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	key, ok := tt.Find("Remote address")
	if !ok {
		t.Fatalf("the card did not show its remote address")
	}
	value, ok := tt.Find(breakNetwork(facts.Remote))
	if !ok {
		t.Fatalf("the card did not show the address itself")
	}
	if value.H < 30 {
		t.Fatalf("the address took %v points, want two lines", value.H)
	}
	img := tt.Image()
	keyCentre := inkLineCentres(img, key)[0]
	lines := inkLineCentres(img, value)
	if len(lines) < 2 {
		t.Fatalf("the address drew %d lines of ink, want two", len(lines))
	}
	if d := math.Abs(keyCentre - lines[0]); d > 1 {
		t.Errorf("key ink centre %.1f, value first line %.1f: %.1f apart, want within 1", keyCentre, lines[0], d)
	}
}
