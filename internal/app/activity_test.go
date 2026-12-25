package app

import (
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestActivityBrushFiltersWithoutLosingContext(t *testing.T) {
	a := workspaceApp()
	start := time.Date(2026, 1, 15, 10, 30, 0, 0, time.UTC)
	// The strip labels its window in local time, as the inspector does.
	clock := func(offset time.Duration) string { return start.Add(offset).Local().Format("15:04:05") }
	a.flows = nil
	for i, offset := range []time.Duration{-1, 50*time.Second - 1, 50 * time.Second, 150*time.Second - 1, 150 * time.Second, 299 * time.Second} {
		a.flows = append(a.flows, flow{id: i + 1, at: start.Add(offset), host: "example.test", method: "GET", status: 200})
	}
	a.flows = append(a.flows, flow{id: 7, at: start.Add(100 * time.Second), host: "other.test"})
	a.applyFilter()
	tt := newTester(t, a.view, 1920, 800)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	tt.Type("example")
	check := func(ids ...int) {
		t.Helper()
		if got := visibleIDs(a); !slices.Equal(got, ids) {
			t.Fatalf("visible %v, want %v", got, ids)
		}
	}
	plot, ok := tt.Find("Activity time range")
	strip, _ := tt.Find("Activity strip")
	if !ok || strip.H < uikit.HeightStatus || strip.H > uikit.HeightTabs {
		t.Fatalf("missing the toolbar overview: %v, %v", strip, tt.Texts())
	}
	x := func(bucket float32) float32 { return plot.X + plot.W*bucket/60 }
	y := plot.Y + plot.H/2
	// Start in an empty bucket: the inspector must not collapse or change
	// the plot's coordinates before the drag reaches a populated interval.
	tt.Press(ui.Point{X: x(6), Y: y}, 0)
	check()
	if moved, _ := tt.Find("Activity time range"); moved != plot {
		t.Fatalf("empty selection moved the plot from %v to %v", plot, moved)
	}
	tt.MoveTo(ui.Point{X: x(29.2), Y: y})
	tt.Release(ui.Point{X: x(29.2), Y: y})
	check(2, 3, 4)
	if err := tt.Click("Clear activity range"); err != nil {
		t.Fatal(err)
	}
	// Reverse selection has the same half-open bucket boundaries: exactly
	// 10:30:50 is included, exactly 10:32:30 is not.
	tt.Press(ui.Point{X: x(29.2), Y: y}, 0)
	tt.MoveTo(ui.Point{X: x(10.2), Y: y})
	tt.Release(ui.Point{X: x(10.2), Y: y})
	check(3, 4)
	if !tt.HasText("Time: "+clock(50*time.Second)+"–"+clock(150*time.Second)) || !a.filtersActive() {
		t.Fatalf("range summary or active filter was lost: %q active=%v", tt.Texts(), a.filtersActive())
	}
	// Both handles resize rather than starting a new selection.
	tt.Press(ui.Point{X: x(10), Y: y}, 0)
	tt.MoveTo(ui.Point{X: x(20), Y: y})
	tt.Release(ui.Point{X: x(20), Y: y})
	check(4)
	tt.Press(ui.Point{X: x(30), Y: y}, 0)
	tt.MoveTo(ui.Point{X: x(40), Y: y})
	tt.Release(ui.Point{X: x(40), Y: y})
	check(4, 5)
	// The deep body condition and the time brush intersect. Body results
	// outside the selected interval still contribute to the overview.
	a.flows[4].resBody, a.flows[5].resBody = "needle", "needle"
	a.views.activeView().body = "needle"
	a.applyFilter()
	settle(t, a, &a.views)
	step(tt)
	check(5)
	if !tt.HasText("Time: " + clock(100*time.Second) + "–" + clock(200*time.Second)) {
		t.Fatal("body results did not narrow the selected interval")
	}
	if err := tt.Click("Remove condition: body:needle"); err != nil {
		t.Fatal(err)
	}
	check(4, 5)
	// New data cannot slide the selected window, or hide its context.
	a.flows = append(a.flows, flow{id: 8, host: "example.test", at: start.Add(10 * time.Minute)})
	a.applyFilter()
	step(tt)
	check(4, 5)
	if !tt.HasText("Time: "+clock(100*time.Second)+"–"+clock(200*time.Second)) || !tt.HasText(locales.LastRequest(clock(300*time.Second))) {
		t.Fatal("new traffic moved the selected timeline")
	}
	follow, ok := tt.Find("Follow new requests")
	if !ok {
		t.Fatal("missing follow control")
	}
	for _, tc := range []struct {
		count int
		label string
	}{{1, "+1"}, {99, "+99"}, {100, "99+"}} {
		a.newRows = tc.count
		step(tt)
		button, _ := tt.Find("Follow new requests")
		bars, _ := tt.Find("Activity time range")
		if !tt.HasText(locales.AutoSelectNew(tc.label)) {
			t.Fatalf("missing follow count %s", tc.label)
		}
		if button != follow || bars != plot || !tt.HasText(locales.LastRequest(clock(300*time.Second))) {
			t.Fatalf("%d arrivals moved follow %v to %v or timeline %v to %v", tc.count, follow, button, plot, bars)
		}
	}
	// A narrow capture gives the search field and protocol filters their room
	// before the timeline: the plot yields instead of growing or clipping them.
	tt.Resize(960, 600)
	if strip, ok := tt.Find("Activity strip"); ok {
		t.Fatalf("narrow toolbar kept a %v-high activity strip over its filters", strip.H)
	}
	tt.Resize(1920, 800)
	tt.Frame() // lay out the plot after the list regains its measured width
	if err := tt.Click("Activity time range"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	check(1, 2, 3, 4, 5, 6, 8)
	if a.query != "example" || a.activity.active() {
		t.Fatal("clearing time removed another filter or failed to resume the window")
	}
}

func TestActivityToolbarKeepsProtocolsReachable(t *testing.T) {
	for _, tc := range []struct {
		width        float32
		layout       string
		spread, plot bool
	}{
		{960, "bottom", true, false},
		{1024, "bottom", false, false},
		{1024, "bottom", true, true},
		{1120, "bottom", true, true},
		{1280, "bottom", true, true},
		{1280, "right", true, false},
	} {
		a := snapshotApp()
		if tc.spread {
			snapshotActivity(a)
		}
		a.workbench.layout = tc.layout
		tt := newTester(t, a.view, tc.width, 800)
		tt.Frame()
		if _, ok := tt.Find("Activity time range"); ok != tc.plot {
			t.Errorf("%g %s: timeline visible = %v", tc.width, tc.layout, ok)
		}
		if err := tt.Click(locales.ProtocolAndContentType("HTTPS")); err != nil || a.chip != 2 {
			t.Errorf("%g %s: HTTPS click: %v, kind %d", tc.width, tc.layout, err, a.chip)
		}
	}
}

func TestActivityRangeIsViewLocalAndTransient(t *testing.T) {
	a := snapshotApp()
	a.flows[1].at = a.flows[0].at.Add(activityStep)
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 800)
	if err := tt.Click("Activity time range"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyLeft)
	if !a.activity.active() {
		t.Fatal("keyboard did not select an interval")
	}
	selection := a.activity
	a.views.newView(a)
	step(tt)
	if a.activity.active() {
		t.Fatal("new view inherited the time range")
	}
	a.views.activate(a, 0)
	step(tt)
	if a.activity != selection {
		t.Fatal("view lost its time range")
	}
	if err := tt.Click("Reset all"); err != nil {
		t.Fatal(err)
	}
	if a.activity.active() || len(a.visible) != 2 {
		t.Fatal("Reset all kept the time filter")
	}
	tt.Click("Activity time range")
	a.views.newView(a)
	step(tt)
	a.replaceSession(a.flows, nil)
	a.views.activate(a, 0)
	step(tt)
	if a.activity.active() {
		t.Fatal("replacement session inherited the previous session's time range")
	}
}

// The plot draws the last five minutes whatever the traffic: a bucket keeps
// its place, so bars do not jump as each request arrives and the times a brush
// picks stay the ones it was drawn on.
func TestActivityAxisKeepsItsBucketsInPlace(t *testing.T) {
	a := workspaceApp()
	now := time.Now().Truncate(time.Second)
	end := now.Add(10 * time.Second).Truncate(activityStep).Add(activityStep)
	a.flows = nil
	for i := range 6 {
		a.flows = append(a.flows, flow{id: i + 1, at: now.Add(time.Duration(i) * time.Second), host: "example.test", method: "GET", status: 200, live: true})
	}
	a.applyFilter()
	start, used := a.activityAxis(end)
	if span := end.Sub(start); span != activitySpan || used != activityBuckets {
		t.Fatalf("axis spans %v in %d buckets, want the whole %v", span, used, activitySpan)
	}
	first := int(a.flows[0].at.Sub(start) / activityStep)
	// Older traffic arriving later must not move the bars already drawn.
	a.flows = append([]flow{{id: 7, at: now.Add(-4 * time.Minute), host: "example.test", method: "GET", status: 200, live: true}}, a.flows...)
	a.applyFilter()
	start2, used2 := a.activityAxis(end)
	if !start2.Equal(start) || used2 != used {
		t.Fatalf("the axis moved to %v (%d buckets) as traffic arrived", start2, used2)
	}
	if got := int(a.flows[1].at.Sub(start2) / activityStep); got != first {
		t.Fatalf("the request moved from bucket %d to %d", first, got)
	}
	// A brush keeps the axis it was drawn on: the selected times come from it.
	brush := activityRange{end: end, from: start.Add(time.Duration(first) * activityStep), to: start.Add(time.Duration(first+1) * activityStep), frozen: true}
	if from, _ := brush.bounds(); !from.Equal(start.Add(time.Duration(first) * activityStep)) {
		t.Fatalf("brush starts at %v, want the bucket it was drawn on", from)
	}
	if band := brush.band(start); band != (uikit.ActivityRange{From: first, To: first + 1}) {
		t.Fatalf("the brush draws as %+v, want its own bucket", band)
	}
}

// A brush is one window: the chip, the rows it keeps and the band the strip
// draws all name the same traffic. When the strip's clock moves on, the band
// goes with the bars instead of sliding off them.
func TestActivityBrushKeepsItsWindowWhenTheAxisMoves(t *testing.T) {
	a := workspaceApp()
	now := time.Now().Truncate(activityStep)
	a.flows = nil
	for i := range 6 {
		at := now.Add(-time.Duration(6-i) * activityStep)
		a.flows = append(a.flows, flow{id: i + 1, at: at, host: "example.test", method: "GET", status: 200, live: true})
	}
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 800)
	step(tt)
	plot, ok := tt.Find("Activity time range")
	if !ok {
		t.Fatal("no activity strip")
	}
	// Brush the buckets the six requests sit in: the right sixth of the axis.
	tt.Press(ui.Point{X: plot.X + plot.W*0.9, Y: plot.Y + plot.H/2}, 0)
	tt.MoveTo(ui.Point{X: plot.X + plot.W, Y: plot.Y + plot.H/2})
	tt.Release(ui.Point{X: plot.X + plot.W, Y: plot.Y + plot.H/2})
	tt.Frame()
	if len(a.visible) != 6 {
		t.Fatalf("%d rows in the brushed window, want all 6", len(a.visible))
	}
	from, to := a.activity.bounds()
	// The strip's clock moves on, as a live capture's does.
	a.activity.end = a.activity.end.Add(40 * time.Second)
	step(tt)
	if got, _ := a.activity.bounds(); !got.Equal(from) {
		t.Fatalf("the window moved from %v to %v", from, got)
	}
	if _, got := a.activity.bounds(); !got.Equal(to) {
		t.Fatalf("the window ends at %v, want %v", got, to)
	}
	if len(a.visible) != 6 {
		t.Fatalf("%d rows after the axis moved, want the same 6", len(a.visible))
	}
	if !tt.HasText("Time: " + a.activity.label()) {
		t.Fatalf("the chip no longer names the window: %q", tt.Texts())
	}
	// The band is drawn from the window on the axis the bars are drawn on,
	// so every row the chip keeps sits inside it.
	start, _ := a.activityAxis(a.activity.end)
	band := a.activity.band(start)
	for _, at := range a.visible {
		bucket := int(a.flows[at].at.Sub(start) / activityStep)
		if bucket < band.From || bucket >= band.To {
			t.Fatalf("the row at %v sits in bucket %d, outside the band %+v", a.flows[at].at.Format("15:04:05"), bucket, band)
		}
	}
}

func TestActivityPausedCaptureShowsOnlyRecentTraffic(t *testing.T) {
	a := workspaceApp()
	var err error
	a.srv, err = capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.srv.Close() })
	a.recordingPaused = true
	now := time.Now().Truncate(5 * time.Second)
	a.flows[0].at, a.flows[0].live = now.Add(-6*time.Minute), true
	a.flows[1].at, a.flows[1].live = now.Add(-time.Second), true
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 800)
	step(tt)
	if a.activityCounts.total != 1 {
		t.Fatalf("paused capture counted %d requests in the window, want only the recent one", a.activityCounts.total)
	}
}
