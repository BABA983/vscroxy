package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// timingView draws the Timing tab: the phases a request went through as the
// same waterfall rows the status row's time card uses, at the pane's width.
func (a *app) timingView(f flow) {
	c := ui.Current()
	if f.timing != nil {
		timingWaterfall(f.timing)
		return
	}
	t := c.Theme()
	if f.wait == 0 && f.download == 0 {
		uikit.Hint(locales.NoTimingForThisFlow()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	timing := aggregateTiming(t, f)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceM)), s.Padding(t.Space(uikit.SpaceXL))).Children(func() {
		uikit.Hint(locales.AggregateTimingOnlyNoRequest())
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			uikit.BodyStrong(locales.Total()).TextColor(s.Palette.Text).Grow(1)
			uikit.BodyStrong(uikit.FormatTiming(timing.Total, false)).FontFeatures("tnum").TextColor(s.Palette.Text)
		})
		uikit.TimingWaterfall(timing, timingTabLabelWidth, timingTabValueWidth)
		ui.Divider()
		uikit.Meta(timing.Note)
	})
}

// The Timing tab has more room than the card: longer phase names and a value
// column that holds a whole second.
const (
	timingTabLabelWidth = 160
	timingTabValueWidth = 80
)

// phaseMillis is how long the proxy-observed trace spent in the named phase.
func (f flow) phaseMillis(name string) (int, bool) {
	if f.timing == nil {
		return 0, false
	}
	for _, p := range f.timing.Phases {
		if p.Name == name && !p.Incomplete {
			return int(p.DurationNS / int64(time.Millisecond)), true
		}
	}
	return 0, false
}

// latencyMillis is the wait from the request being written to the first
// response byte, or the aggregate for a capture without a trace.
func (f flow) latencyMillis() (int, bool) {
	if millis, ok := f.phaseMillis("Wait"); ok {
		return millis, true
	}
	return f.wait, f.wait > 0 || f.download > 0
}

// requestMillis is the time spent writing the request upstream.
func (f flow) requestMillis() (int, bool) { return f.phaseMillis("Send") }

// responseMillis is the time from the first response byte to the capture.
func (f flow) responseMillis() (int, bool) {
	if millis, ok := f.phaseMillis("Receive"); ok {
		return millis, true
	}
	return f.download, f.wait > 0 || f.download > 0
}

// headlineTiming summarizes the duration without adding overlapping phases.
// Captures without a trace retain their aggregate wait/download breakdown.
func headlineTiming(t *ui.Theme, f flow) uikit.Timing {
	if f.timing != nil {
		if timing, ok := tracedTiming(t, f.timing); ok {
			return timing
		}
	}
	return aggregateTiming(t, f)
}

// tracedTiming is the status card's reading of a trace: the lookup, the two
// handshakes, the upload, the wait for the first byte and the download, laid
// end to end. Connection and Proxy overlap the others, so they stay in the
// Timing tab's waterfall rather than being added up here.
func tracedTiming(t *ui.Theme, timing *capture.Timing) (uikit.Timing, bool) {
	sums := map[string]time.Duration{}
	for _, p := range timing.Phases {
		if p.Name != "Connection" && p.Name != "Proxy" {
			sums[p.Name] += time.Duration(p.DurationNS)
		}
	}
	pal := uikit.Colors(t)
	order := []struct {
		name, label string
		ink         s.Color
	}{
		{"DNS", locales.TimingDNSLookup(), pal.MethodPatch},
		{"TCP", locales.TimingTCPHandshake(), pal.MethodPost},
		{"TLS", locales.TimingTLSHandshake(), pal.MethodGet},
		{"Send", locales.TimingRequestUpload(), pal.MutedForeground},
		{"Wait", locales.TimingWaitingTTFB(), pal.Info},
		{"Receive", locales.TimingDownload(), pal.Socket},
	}
	var phases []uikit.TimingPhase
	var at time.Duration
	measured := false
	for _, p := range order {
		duration := sums[p.name]
		if duration > 0 {
			measured = true
		}
		phases = append(phases, uikit.TimingPhase{
			Name: p.label, Start: at, Duration: duration, Precise: true, Color: p.ink,
		})
		at += duration
	}
	if !measured {
		return uikit.Timing{}, false
	}
	total := max(time.Duration(timing.TotalNS), at)
	return uikit.Timing{Total: total, Precise: true, Phases: phases, Note: locales.TimingPhasesMayOverlap()}, true
}

// aggregateTiming is the card's and the tab's reading of a capture without a
// trace: the lookup, the wait for the first byte and the download, laid end
// to end.
func aggregateTiming(t *ui.Theme, f flow) uikit.Timing {
	if f.wait == 0 && f.download == 0 {
		return uikit.Timing{}
	}
	pal := uikit.Colors(t)
	total := time.Duration(max(f.millis, f.wait+f.download)) * time.Millisecond
	var phases []uikit.TimingPhase
	var at time.Duration
	wait := f.wait
	if f.conn.dnsFresh && f.conn.resolved != "" {
		lookup := min(f.conn.lookupMs, wait)
		phases = append(phases, uikit.TimingPhase{
			Name: locales.TimingDNSLookup(), Start: at, Duration: time.Duration(lookup) * time.Millisecond,
			Detail: fmt.Sprintf("%s → %s", hostOnly(f.host), f.conn.resolved), Color: pal.MethodPatch,
		})
		at += time.Duration(lookup) * time.Millisecond
		wait -= lookup
	}
	// The wait covers the dial and the server's own time; a lookup the flow
	// made itself is the part of it that can be named.
	phases = append(phases,
		uikit.TimingPhase{Name: locales.TimingWaitingTTFB(), Start: at, Duration: time.Duration(wait) * time.Millisecond,
			Detail: locales.RequestSentFirstByteBack(), Color: pal.Info},
		uikit.TimingPhase{Name: locales.TimingDownload(), Start: at + time.Duration(wait)*time.Millisecond,
			Duration: time.Duration(f.download) * time.Millisecond, Detail: locales.RestOfTheResponseBody(), Color: pal.Socket})
	note := connectionNote(f)
	if f.conn.dnsFresh && f.conn.resolved != "" {
		// The card lists the lookup on its own row.
		note = strings.TrimSpace(strings.TrimPrefix(note, "The DNS lookup is the first part of the wait."))
	}
	return uikit.Timing{Total: total, Phases: phases, Note: note}
}

// timingWaterfall keeps all bars on the same request-local axis. Acquisition
// and individual dial attempts can overlap, as can a duplex send and receive.
// Geometry uses the recorded offsets, never a cumulative sum of durations;
// the rows and their track are the card's own.
func timingWaterfall(timing *capture.Timing) {
	c := ui.Current()
	t := c.Theme()
	valid := timing.TotalNS >= 0 && len(timing.Phases) <= 129
	for _, p := range timing.Phases {
		valid = valid && p.StartNS >= 0 && p.StartNS <= timing.TotalNS && p.DurationNS >= 0 && p.DurationNS <= timing.TotalNS-p.StartNS && len(p.Name) <= 64 && len(p.Detail) <= 1024
	}
	if !valid {
		uikit.Hint(locales.InvalidTimingDataRecordedOffsets()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	total := time.Duration(timing.TotalNS)
	phases := make([]uikit.TimingPhase, 0, len(timing.Phases))
	for _, p := range timing.Phases {
		status := ""
		if p.Incomplete {
			status = " · unfinished at capture"
		}
		if p.Failed {
			status += " · failed"
		}
		interval := locales.TimingSpan(timingDuration(p.StartNS), timingDuration(p.StartNS+p.DurationNS), status)
		phases = append(phases, uikit.TimingPhase{
			Name:     timingPhaseName(p.Name),
			Detail:   locales.TimingExactOffset(p.Name, p.Detail, interval, time.Duration(p.StartNS).String(), time.Duration(p.DurationNS).String()),
			Start:    time.Duration(p.StartNS),
			Duration: time.Duration(p.DurationNS),
			Precise:  true,
			Color:    timingPhaseColor(t, p),
			Failed:   p.Failed, Incomplete: p.Incomplete,
		})
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Body(locales.TimingWaterfall()).Grow(1)
			uikit.Small(uikit.FormatTiming(total, true)).FontWeight(uikit.WeightMedium).FontFeatures("tnum").TextColor(s.Palette.Text)
			// The two readings of the numbers live behind the info button
			// instead of under the waterfall, where they pushed the rows
			// up and read as part of the trace.
			info := uikit.ToolbarButton(locales.Info(), "", false).Size(24, 24).Padding(0).Justify(s.Center).Shrink(0)
			info.Children(func() { ui.Icon(infoIcon).Size(uikit.IconInline, uikit.IconInline) })
			uikit.DetailTip(info, locales.Info(), 320, func(panel ui.Element) {
				panel.Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.Small(locales.PhasesMayOverlapDoNot()).TextColor(s.Palette.TextMuted)
						uikit.Small(locales.ProxyObservedOnlyPreRequest()).TextColor(s.Palette.TextMuted)
					})
				})
			})
		})
		uikit.Meta(locales.RequestHeadersCapturePublicationOffsets())
		uikit.TimingWaterfall(uikit.Timing{Total: total, Precise: true, Phases: phases},
			timingTabLabelWidth, timingTabValueWidth)
		ui.Divider()
		if timing.Reused {
			uikit.Meta(locales.UpstreamConnectionReusedPreviousSetup())
		}
		if timing.Truncated {
			uikit.Hint(locales.TraceLimitReachedSomeObservations())
		}
	})
}

// timingPhaseName is the name a phase reads as: the six phases the status
// card names take their words, and a trace's own phases keep theirs.
func timingPhaseName(name string) string {
	switch name {
	case "DNS":
		return locales.TimingDNSLookup()
	case "TCP":
		return locales.TimingTCPHandshake()
	case "TLS":
		return locales.TimingTLSHandshake()
	case "Send":
		return locales.TimingRequestUpload()
	case "Wait":
		return locales.TimingWaitingTTFB()
	case "Receive":
		return locales.TimingDownload()
	default:
		return name
	}
}

// timingPhaseColor is a phase's hue: the same six colors the status card uses,
// with a trace's setup and its failures their own.
func timingPhaseColor(t *ui.Theme, p capture.TimingPhase) s.Color {
	pal := uikit.Colors(t)
	color := pal.Info
	switch p.Name {
	case "Proxy", "Connection":
		color = t.TextMuted
	case "DNS":
		color = pal.MethodPatch
	case "TCP":
		color = pal.MethodPost
	case "TLS":
		color = pal.MethodGet
	case "Send":
		color = pal.MutedForeground
	case "Receive":
		color = pal.Socket
	}
	if p.Failed {
		color = t.Danger
	}
	return color
}

func timingDuration(ns int64) string {
	if ns > 0 && ns < 10_000 {
		return "<0.01 ms"
	}
	return fmt.Sprintf("%.2f ms", float64(ns)/1e6)
}

// connectionNote says what the wait covers besides the server's own time: the
// lookup and the connection, when this request paid for them.
func connectionNote(f flow) string {
	var parts []string
	if f.conn.dnsFresh && f.conn.resolved != "" {
		parts = append(parts, "The DNS lookup is the first part of the wait.")
	}
	switch {
	case f.conn.flows > 1:
		parts = append(parts, locales.ReusedConnection(f.conn.flows))
	case f.conn.flows == 1 && f.conn.tls != "":
		parts = append(parts, "New connection: connect and TLS are inside the wait.")
	case f.conn.flows == 1:
		parts = append(parts, "New connection: the connect is inside the wait.")
	}
	return strings.Join(parts, " ")
}
