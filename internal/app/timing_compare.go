package app

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func serverTiming(t *ui.Theme, headers, trailers http.Header) {
	metrics, limited := inspect.ServerTiming(headers, trailers)
	if len(metrics) == 0 {
		return
	}
	var peak time.Duration
	for _, m := range metrics {
		peak = max(peak, m.Duration)
	}
	ui.Divider()
	uikit.BodyStrong(locales.TimingServer())
	uikit.Meta(locales.TimingServerNote())
	for _, m := range metrics {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Small(m.Name).Style(s.Width(timingTabLabelWidth), s.SingleLine(true))
			ui.Box().Style(s.Grow(1), s.Height(uikit.DotSize)).Draw(func(p *ui.Painter, r ui.Rect) {
				if m.Duration > 0 {
					r.W *= float32(m.Duration) / float32(peak)
					p.Fill(r, uikit.P.Socket, uikit.RadiusInner)
				}
			})
			value := "—"
			if m.Duration >= 0 {
				value = uikit.FormatTiming(m.Duration, true)
			}
			uikit.Small(value).Style(s.Width(timingTabValueWidth), s.TextAlign(s.End), s.FontFeatures("tnum"))
		})
		if m.Description != "" {
			uikit.Meta(m.Description).Style(s.MaxLines(2))
		}
	}
	if limited {
		uikit.Hint(locales.TimingServerLimit())
	}
}

func comparableTrace(f *flow) bool {
	tr := f.timing
	if f.status == 0 || f.conn.error != "" || tr == nil || tr.Truncated || len(tr.Phases) == 0 || !validTiming(tr) {
		return false
	}
	for _, p := range tr.Phases {
		if p.Incomplete || p.Failed {
			return false
		}
	}
	return true
}

// Use retained capture order, not the filtered or sorted table. Only earlier
// exchanges can be part of the baseline when reading a historical request.
func timingHistory(flows []flow, f flow) []*capture.Timing {
	if !comparableTrace(&f) {
		return nil
	}
	at := len(flows) - 1
	for at >= 0 && flows[at].id != f.id {
		at--
	}
	path, _, _ := strings.Cut(f.path, "?")
	var history []*capture.Timing
	for i := at - 1; i >= 0 && len(history) < 20; i-- {
		prev := &flows[i]
		if prev.status != f.status || prev.method != f.method || prev.scheme != f.scheme || !strings.EqualFold(prev.host, f.host) {
			continue
		}
		prevPath, _, _ := strings.Cut(prev.path, "?")
		if prevPath != path || !comparableTrace(prev) || prev.timing.Reused != f.timing.Reused || prev.at.After(f.at) {
			continue
		}
		history = append(history, prev.timing)
	}
	return history
}

// Repeated attempts have no stable pairing across requests. Neither sum
// overlapping attempts nor silently substitute zero for a missing phase.
func singlePhase(trace *capture.Timing, name string) time.Duration {
	if name == "" {
		return time.Duration(trace.TotalNS)
	}
	var duration time.Duration = -1
	for _, p := range trace.Phases {
		if p.Name == name {
			if duration >= 0 {
				return -1
			}
			duration = time.Duration(p.DurationNS)
		}
	}
	return duration
}

func timingMedian(history []*capture.Timing, name string) time.Duration {
	values := make([]time.Duration, len(history))
	for i, tr := range history {
		values[i] = singlePhase(tr, name)
		if values[i] < 0 {
			return -1
		}
	}
	slices.Sort(values)
	lo, hi := values[(len(values)-1)/2], values[len(values)/2]
	return lo + (hi-lo)/2
}

func timingComparison(t *ui.Theme, flows []flow, f flow) {
	history := timingHistory(flows, f)
	if len(history) < 3 {
		return
	}
	ui.Divider()
	uikit.BodyStrong(locales.TimingHistory(len(history)))
	uikit.Meta(locales.TimingMatch())
	total, baseline := time.Duration(f.timing.TotalNS), timingMedian(history, "")
	peak := max(total, baseline)
	row := func(label string, now, median time.Duration) {
		current, base, delta := locales.Current(), locales.TimingMedian(), locales.TimingDelta()
		ink := t.TextMuted
		if now >= 0 {
			current, base, delta = uikit.FormatTiming(now, true), uikit.FormatTiming(median, true), "="
			if now > median {
				delta, ink = "+"+uikit.FormatTiming(now-median, true), t.Danger
			} else if now < median {
				delta, ink = "−"+uikit.FormatTiming(median-now, true), s.Palette.Success
			}
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			uikit.Small(label).Style(s.Width(timingTabLabelWidth), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			ui.Box().Style(s.Grow(1), s.Height(uikit.DotSize)).Draw(func(p *ui.Painter, r ui.Rect) {
				if now < 0 || peak <= 0 || r.W < uikit.DotSize {
					return
				}
				bar := r
				bar.W *= float32(median) / float32(peak)
				p.Fill(bar, uikit.P.Faint, uikit.RadiusInner)
				bar.Y += r.H / 4
				bar.H = r.H / 2
				bar.W = r.W * float32(now) / float32(peak)
				p.Fill(bar, uikit.P.Socket, uikit.RadiusInner)
			})
			for i, text := range []string{current, base, delta} {
				color := t.Text
				if i == 1 {
					color = t.TextMuted
				} else if i == 2 {
					color = ink
				}
				uikit.Small(text).Style(s.Width(timingTabValueWidth), s.NoShrink(true), s.TextColor(color), s.TextAlign(s.End), s.SingleLine(true), s.FontFeatures("tnum"))
			}
		})
	}
	row(locales.TimingPhase(), -1, -1)
	row(locales.Total(), total, baseline)
	for _, phase := range f.timing.Phases {
		if phase.Name == "" || singlePhase(f.timing, phase.Name) < 0 {
			continue
		}
		if median := timingMedian(history, phase.Name); median >= 0 {
			row(timingPhaseName(phase.Name), time.Duration(phase.DurationNS), median)
		}
	}
}
