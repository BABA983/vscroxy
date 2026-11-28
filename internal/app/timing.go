package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// timingView draws the Timing tab: the phases a request went through as rows,
// each with a bar placed where it happened in the exchange.
func (a *app) timingView(c *ui.Context, f flow) {
	if f.timing != nil {
		timingWaterfall(c, f.timing)
		return
	}
	t := c.Theme()
	if f.wait == 0 && f.download == 0 {
		uikit.Hint(c, locales.NoTimingForThisFlow()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	total := max(f.millis, 1)
	// The phases are hues, not verdicts: green is reserved for a pass or a
	// recording, so what arrives takes the socket's teal.
	dns := uikit.Colors(t).MethodPatch
	wait := uikit.Colors(t).Info
	download := uikit.Colors(t).Socket
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Gap(t.Space(uikit.SpaceM)).Padding(t.Space(uikit.SpaceXL)).Children(func() {
		uikit.Hint(c, locales.AggregateTimingOnlyNoRequest())
		if f.conn.dnsFresh && f.conn.resolved != "" {
			waterfallRow(c, t, locales.TimingDNSLookup(), fmt.Sprintf("%s → %s", hostOnly(f.host), f.conn.resolved),
				f.conn.lookupMs, 0, total, dns)
		}
		// The wait covers the dial and the server's own time; a lookup the
		// flow made itself is the part of it that can be named.
		waterfallRow(c, t, locales.TimingWaiting(), locales.RequestSentFirstByteBack(), f.wait, 0, total, wait)
		waterfallRow(c, t, locales.TimingDownload(), locales.RestOfTheResponseBody(), f.download, f.wait, total, download)
		ui.Divider(c)
		ui.Row(c).FillWidth().Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Padding(t.Space(uikit.SpaceXS), 0).Children(func() {
			uikit.BodyStrong(c, locales.Total()).TextColor(t.Text).Shrink(0)
			target := f.method + " " + f.host + f.path
			uikit.Tip(c, uikit.Meta(c, target).Grow(1).Shrink(1).MinWidth(0).SingleLine(), target)
			uikit.DataMeta(c, fmt.Sprintf("%d ms", f.millis)).FontFeatures("tnum").FontWeight(500).TextColor(t.Text).Shrink(0)
		})
		uikit.Meta(c, connectionNote(f)).Padding(t.Space(uikit.SpaceXS), 0, 0, 0)
	})
}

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
		// The status row's card names the phases a reader looks for: the
		// lookup, the connection, TLS, the upload, the wait for the first
		// byte and the download. Connection and Proxy overlap the others, so
		// they stay in the Timing tab's waterfall rather than being added up
		// here.
		sums := map[string]int{}
		for _, p := range f.timing.Phases {
			if p.Name != "Connection" && p.Name != "Proxy" {
				sums[p.Name] += int(p.DurationNS / int64(time.Millisecond))
			}
		}
		pal := uikit.Colors(t)
		order := []struct {
			name, label string
			ink         ui.Color
		}{
			{"DNS", locales.TimingDNSLookup(), pal.MethodPatch},
			{"TCP", locales.TimingTCPConnect(), pal.MethodPost},
			{"TLS", locales.TimingTLSHandshake(), pal.MethodGet},
			{"Send", locales.TimingRequestUpload(), pal.MutedForeground},
			{"Wait", locales.TimingWaiting(), pal.Info},
			{"Receive", locales.TimingDownload(), pal.Socket},
		}
		var phases []uikit.TimingPhase
		for _, p := range order {
			if ms := sums[p.name]; ms > 0 {
				phases = append(phases, uikit.TimingPhase{Name: p.label, Millis: ms, Color: p.ink})
			}
		}
		if len(phases) > 0 {
			return uikit.Timing{Phases: phases, Note: locales.TimingPhasesMayOverlap()}
		}
	}
	if f.wait == 0 && f.download == 0 {
		return uikit.Timing{}
	}
	var phases []uikit.TimingPhase
	wait := f.wait
	if f.conn.dnsFresh && f.conn.resolved != "" {
		lookup := min(f.conn.lookupMs, wait)
		phases = append(phases, uikit.TimingPhase{Name: locales.TimingDNSLookup(), Millis: lookup, Color: uikit.Colors(t).MethodPatch})
		wait -= lookup
	}
	phases = append(phases,
		uikit.TimingPhase{Name: locales.TimingWaiting(), Millis: wait, Color: uikit.Colors(t).Info},
		uikit.TimingPhase{Name: locales.TimingDownload(), Millis: f.download, Color: uikit.Colors(t).Socket})
	note := connectionNote(f)
	if f.conn.dnsFresh && f.conn.resolved != "" {
		// The card lists the lookup on its own row.
		note = strings.TrimSpace(strings.TrimPrefix(note, "The DNS lookup is the first part of the wait."))
	}
	return uikit.Timing{Phases: phases, Note: note}
}

// timingWaterfall keeps all bars on the same request-local axis. Acquisition
// and individual dial attempts can overlap, as can a duplex send and receive.
// Geometry uses the recorded offsets, never a cumulative sum of durations.
func timingWaterfall(c *ui.Context, timing *capture.Timing) {
	t := c.Theme()
	valid := timing.TotalNS >= 0 && len(timing.Phases) <= 129
	for _, p := range timing.Phases {
		valid = valid && p.StartNS >= 0 && p.StartNS <= timing.TotalNS && p.DurationNS >= 0 && p.DurationNS <= timing.TotalNS-p.StartNS && len(p.Name) <= 64 && len(p.Detail) <= 1024
	}
	if !valid {
		uikit.Hint(c, locales.InvalidTimingDataRecordedOffsets()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceXS)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(uikit.SpaceM)).Children(func() {
			uikit.Body(c, locales.TimingWaterfall()).Grow(1)
			uikit.Meta(c, timingDuration(timing.TotalNS)).Font(uikit.FontMono).FontFeatures("tnum")
		})
		uikit.Meta(c, locales.RequestHeadersCapturePublicationOffsets())
		ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Children(func() {
			for i := range 5 {
				offset := timing.TotalNS/4*int64(i) + timing.TotalNS%4*int64(i)/4
				uikit.Meta(c, timingDuration(offset)).Font(uikit.FontMono).MinWidth(0).Shrink(1).SingleLine()
			}
		})
		for i, p := range timing.Phases {
			c.Key(i)
			color := uikit.Colors(t).Info
			switch p.Name {
			case "Proxy", "Connection":
				color = t.TextMuted
			case "DNS", "TLS":
				color = uikit.Colors(t).MethodPatch
			case "TCP", "Send":
				color = uikit.Colors(t).Warning
			case "Receive":
				color = uikit.Colors(t).Socket
			}
			status := ""
			if p.Incomplete {
				status = " · unfinished at capture"
			}
			if p.Failed {
				color, status = t.Danger, status+" · failed"
			}
			interval := locales.TimingSpan(timingDuration(p.StartNS), timingDuration(p.StartNS+p.DurationNS), status)
			description := locales.TimingExactOffset(p.Name, p.Detail, interval, time.Duration(p.StartNS).String(), time.Duration(p.DurationNS).String())
			ui.Column(c).FillWidth().Gap(t.Space(uikit.SpaceXS)).Padding(t.Space(uikit.SpaceXS), 0).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(uikit.SpaceM)).Children(func() {
					uikit.Body(c, p.Name).Grow(1).MinWidth(0).Shrink(1).SingleLine()
					if p.Failed {
						uikit.Meta(c, locales.Failed()).TextColor(t.Danger)
					}
					if p.Incomplete {
						uikit.Tip(c, uikit.Meta(c, locales.Open()), locales.UnfinishedAtCapture())
					}
					uikit.Meta(c, timingDuration(p.DurationNS)).Font(uikit.FontMono).FontFeatures("tnum")
				})
				uikit.Tip(c, ui.Box(c).FillWidth().Height(8).Radius(4).Background(t.Border.Alpha(0.3)).
					Label(locales.TimingPhaseLabel(i+1, p.Name)).Description(description), description).
					Draw(func(painter *ui.Painter, r ui.Rect) {
						total := float64(max(timing.TotalNS, 1))
						for tick := 1; tick < 4; tick++ {
							x := r.X + r.W*float32(tick)/4
							painter.Line(x, r.Y, x, r.Y+r.H, 1, t.Border)
						}
						x := r.X + r.W*float32(float64(p.StartNS)/total)
						width := r.W * float32(float64(p.DurationNS)/total)
						if width < 1 {
							// A hairline marks a zero/subpixel observation, not an
							// invented minimum duration. Text keeps the exact time.
							x = min(x, r.X+r.W-1)
							width = 1
						}
						painter.Fill(ui.Rect{X: x, Y: r.Y, W: width, H: r.H}, color, 0)
						if p.Incomplete {
							painter.Line(x+width-1, r.Y, x+width-1, r.Y+r.H, 2, t.Text)
						}
					})
			})
		}
		ui.Divider(c)
		if timing.Reused {
			uikit.Meta(c, locales.UpstreamConnectionReusedPreviousSetup())
		}
		if timing.Truncated {
			uikit.Hint(c, locales.TraceLimitReachedSomeObservations())
		}
		uikit.Meta(c, locales.PhasesMayOverlapDoNot())
		uikit.Meta(c, locales.ProxyObservedOnlyPreRequest())
	})
}

func timingDuration(ns int64) string {
	if ns > 0 && ns < 10_000 {
		return "<0.01 ms"
	}
	return fmt.Sprintf("%.2f ms", float64(ns)/1e6)
}

// waterfallRow is one phase: its name, what it was, its time, and a bar at its
// place in the exchange.
func waterfallRow(c *ui.Context, t *ui.Theme, label, detail string, ms, offset, total int, color ui.Color) {
	// The name and milliseconds lead, the detail gives way in a narrow
	// inspector, and the bar takes the full width below them.
	ui.Column(c).FillWidth().Gap(t.Space(uikit.SpaceXS)).Padding(t.Space(uikit.SpaceXS), 0).Children(func() {
		ui.Row(c).FillWidth().Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
			uikit.Body(c, label).TextColor(t.Text).Shrink(0)
			uikit.Tip(c, uikit.Meta(c, detail).Grow(1).Shrink(1).MinWidth(0).SingleLine(), detail)
			uikit.Meta(c, fmt.Sprintf("%d ms", ms)).Font(uikit.FontMono).FontFeatures("tnum").Shrink(0)
		})
		ui.Row(c).FillWidth().Height(8).Children(func() {
			if offset > 0 {
				ui.Spacer(c).Grow(float32(offset))
			}
			ui.Box(c).Grow(float32(max(ms, 1))).Height(8).Radius(4).Background(color)
			if rest := total - offset - ms; rest > 0 {
				ui.Spacer(c).Grow(float32(rest))
			}
		})
	})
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
