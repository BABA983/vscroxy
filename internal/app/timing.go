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
	t := ui.Untrack(ui.Current().Theme)
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		switch {
		case f.timing != nil:
			timingWaterfall(f)
			timingComparison(t, a.flows, f)
		case f.wait == 0 && f.download == 0:
			uikit.Hint(locales.NoTimingForThisFlow())
		default:
			timing := aggregateTiming(t, f)
			uikit.Hint(locales.AggregateTimingOnlyNoRequest())
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				uikit.BodyStrong(locales.Total()).Style(s.Grow(1))
				uikit.BodyStrong(uikit.FormatTiming(timing.Total, false)).Style(s.FontFeatures("tnum"))
			})
			uikit.TimingWaterfall(timing, timingTabLabelWidth, timingTabValueWidth)
			uikit.Meta(timing.Note)
		}
		serverTiming(t, f.respHeader, f.resTrailer)
	})
}

// The Timing tab has more room than the card: longer phase names and a value
// column that holds a whole second.
const (
	timingTabLabelWidth = 124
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
	if f.timing == nil {
		return aggregateTiming(t, f)
	}
	return tracedTiming(t, f.timing)
}

func validTiming(trace *capture.Timing) bool {
	if trace.TotalNS < 0 || len(trace.Phases) > 129 {
		return false
	}
	for _, p := range trace.Phases {
		if p.StartNS < 0 || p.StartNS > trace.TotalNS || p.DurationNS < 0 || p.DurationNS > trace.TotalNS-p.StartNS || len(p.Name) > 64 || len(p.Detail) > 1024 {
			return false
		}
	}
	return true
}

// Keep the same axis in the card and tab, including overlapping attempts.
func tracedTiming(t *ui.Theme, trace *capture.Timing) uikit.Timing {
	if !validTiming(trace) {
		return uikit.Timing{}
	}
	result := uikit.Timing{Total: time.Duration(trace.TotalNS), Precise: true, Note: locales.TimingPhasesMayOverlap()}
	for _, p := range trace.Phases {
		result.Phases = append(result.Phases, uikit.TimingPhase{
			Name: timingPhaseName(p.Name), Start: time.Duration(p.StartNS), Duration: time.Duration(p.DurationNS),
			Precise: true, Color: timingPhaseColor(t, p), Failed: p.Failed, Incomplete: p.Incomplete,
		})
	}
	if trace.Truncated {
		result.Note = locales.TimingPartial()
	}
	_, longest := timingHighlights(trace)
	if longest >= 0 {
		p := result.Phases[longest]
		result.Longest = p.Name + " · " + p.Share(result.Total)
	}
	return result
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
	result := uikit.Timing{Total: total, Phases: phases, Note: note}
	var longest time.Duration
	for _, p := range phases {
		if p.Duration > longest {
			longest = p.Duration
			result.Longest = p.Name + " · " + p.Share(total)
		}
	}
	return result
}

// The start of Receive is evidence even for an open stream. A completed
// Wait also gives the first byte when the trace ends before Receive.
func timingHighlights(trace *capture.Timing) (firstByte time.Duration, longest int) {
	firstByte, longest = -1, -1
	for i, p := range trace.Phases {
		var at int64 = -1
		if p.Name == "Receive" {
			at = p.StartNS
		} else if p.Name == "Wait" && !p.Incomplete && !p.Failed {
			at = p.StartNS + p.DurationNS
		}
		if at >= 0 && (firstByte < 0 || time.Duration(at) < firstByte) {
			firstByte = time.Duration(at)
		}
		// Connection encloses the individual dial attempts.
		if p.Name != "Connection" && !p.Incomplete && p.DurationNS > 0 && (longest < 0 || p.DurationNS > trace.Phases[longest].DurationNS) {
			longest = i
		}
	}
	return firstByte, longest
}

func phaseFacts(f flow, p capture.TimingPhase) string {
	switch p.Name {
	case "Proxy":
		return locales.TimingProxyDetail()
	case "Connection":
		if f.timing.Reused {
			return locales.UpstreamConnectionReusedPreviousSetup()
		}
		return locales.TimingConnectionDetail()
	case "DNS":
		if !p.Failed && !p.Incomplete && f.conn.dnsFresh && f.conn.resolved != "" && p.Detail == hostOnly(f.host) {
			return p.Detail + " → " + f.conn.resolved
		}
	case "TLS":
		if !p.Failed && !p.Incomplete && f.conn.tls != "" {
			return strings.TrimSuffix(f.conn.tls+" · "+f.conn.cipher, " · ")
		}
	case "Wait":
		return locales.TimingWaitDetail()
	case "Send", "Receive":
		label, size, description := locales.RequestBody(), f.reqWire, p.Detail
		if p.Name == "Receive" {
			label, size, description = locales.ResponseBody(), f.bytes, locales.TimingReceiveDetail()
		}
		if size <= 0 || p.Incomplete || p.Failed {
			return description
		}
		text := label + " · " + uikit.ByteSize(size)
		if p.DurationNS > 0 {
			rate := float64(size) / time.Duration(p.DurationNS).Seconds()
			if rate >= 1 && rate < float64(^uint(0)>>1) {
				text += " · ≈ " + uikit.ByteSize(int(rate)) + "/s"
			}
		}
		return text + "\n" + description
	}
	return p.Detail
}

// Prefer an observed failure to a latency heuristic. An unfinished stream
// or a partial trace cannot establish which phase dominated the exchange.
func timingAdvice(trace *capture.Timing) (int, string) {
	partial := trace.Truncated
	for i, p := range trace.Phases {
		if p.Failed {
			return i, locales.TimingFailedAdvice()
		}
		partial = partial || p.Incomplete
	}
	if partial {
		return -1, ""
	}
	for i, p := range trace.Phases {
		if p.Name == "DNS" && time.Duration(p.DurationNS) >= 200*time.Millisecond {
			return i, locales.TimingDNSAdvice()
		}
	}
	for i, p := range trace.Phases {
		if time.Duration(p.DurationNS) < 500*time.Millisecond || p.DurationNS <= trace.TotalNS/2 {
			continue
		}
		switch p.Name {
		case "Wait":
			return i, locales.TimingWaitAdvice()
		case "Send", "Receive":
			return i, locales.TimingTransferAdvice()
		case "TCP", "TLS":
			return i, locales.TimingSetupAdvice()
		}
	}
	return -1, ""
}

// timingWaterfall keeps all bars on the same request-local axis. Acquisition
// and individual dial attempts can overlap, as can a duplex send and receive.
// Geometry uses the recorded offsets, never a cumulative sum of durations;
// the rows and their track are the card's own.
func timingWaterfall(f flow) {
	timing := f.timing
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	chart := tracedTiming(t, timing)
	if !chart.Precise {
		uikit.Hint(locales.InvalidTimingDataRecordedOffsets()).Style(s.Padding(t.Space(uikit.SpaceXL)))
		return
	}
	total := chart.Total
	for i, p := range timing.Phases {
		status := ""
		if p.Incomplete {
			status = " · " + locales.UnfinishedAtCapture()
		}
		interval := locales.TimingSpan(timingDuration(p.StartNS), timingDuration(p.StartNS+p.DurationNS), status)
		phase := &chart.Phases[i]
		phase.Detail = locales.TimingExactOffset(interval, phase.Start.String(), phase.Duration.String())
		phase.Facts = phaseFacts(f, p)
	}
	firstByte, longest := timingHighlights(timing)
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.BodyStrong(locales.TimingWaterfall()).Style(s.Grow(1))
			// The two readings of the numbers live behind the info button
			// instead of under the waterfall, where they pushed the rows
			// up and read as part of the trace.
			info := uikit.ToolbarButton(locales.Info(), "", false).Style(s.Width(24), s.Height(24), s.Padding(0), s.Justify(s.Center), s.Shrink(0))
			info.Children(func() { ui.Icon(infoIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline)) })
			uikit.DetailTip(info, locales.Info(), 320, func(panel ui.Element) {
				panel.Children(func() {
					ui.Column().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.Small(locales.PhasesMayOverlapDoNot()).Style(s.TextColor(s.Palette.TextMuted))
						uikit.Small(locales.ProxyObservedOnlyPreRequest()).Style(s.TextColor(s.Palette.TextMuted))
					})
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceL)), s.PaddingY(t.Space(uikit.SpaceXS))).Children(func() {
			metric := func(label, value string, ink s.Color, weight float32) {
				ui.Column().Style(s.Basis(0), s.Grow(weight), s.MinWidth(0)).Children(func() {
					uikit.Meta(label).Style(s.SingleLine(true))
					uikit.BodyStrong(value).Style(s.MaxLines(2), s.TextColor(ink), s.FontFeatures("tnum"))
				})
			}
			metric(locales.Total(), uikit.FormatTiming(total, true), t.Text, 1)
			if firstByte >= 0 {
				metric(locales.TimingFirstByte(), uikit.FormatTiming(firstByte, true), t.Text, 1)
			}
			if longest >= 0 {
				metric(locales.TimingLongest(), chart.Longest, chart.Phases[longest].Color, 1.7)
			}
		})
		ui.Divider()
		uikit.TimingWaterfall(chart, timingTabLabelWidth, timingTabValueWidth)
		if i, advice := timingAdvice(timing); advice != "" {
			p := chart.Phases[i]
			ui.Divider()
			uikit.BodyStrong(locales.TimingInsights())
			uikit.Small(p.Name + " · " + uikit.FormatTiming(p.Duration, true)).Style(s.TextColor(p.Color))
			uikit.Small(advice)
		}
		ui.Divider()
		uikit.Meta(locales.RequestHeadersCapturePublicationOffsets())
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
	case "Proxy":
		return locales.Proxy()
	case "Connection":
		return locales.Connection()
	case "DNS":
		return locales.TimingDNSLookup()
	case "TCP":
		return locales.TimingTCPHandshake()
	case "TLS":
		return locales.TimingTLSHandshake()
	case "Send":
		return locales.TimingRequestUpload()
	case "Wait":
		return locales.TimingWait()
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
