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
	"github.com/egoist/mygo/ui/chart"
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

type timingSample struct {
	id     int
	at     time.Time
	bytes  int
	server map[string]time.Duration
	*capture.Timing
}

func sampleTiming(f *flow) timingSample {
	sample := timingSample{id: f.id, at: f.at, bytes: f.bytes, Timing: f.timing}
	metrics, limited := inspect.ServerTiming(f.respHeader, f.resTrailer)
	if !limited && len(metrics) > 0 {
		sample.server = make(map[string]time.Duration)
		for _, m := range metrics {
			if _, seen := sample.server[m.Name]; seen {
				sample.server[m.Name] = -1
			} else {
				sample.server[m.Name] = m.Duration
			}
		}
	}
	return sample
}

// Use retained capture order, not the filtered or sorted table. Only earlier
// exchanges can be part of the baseline when reading a historical request.
func timingHistory(flows []flow, f flow) []timingSample {
	if !comparableTrace(&f) {
		return nil
	}
	at := len(flows) - 1
	for at >= 0 && flows[at].id != f.id {
		at--
	}
	path, _, _ := strings.Cut(f.path, "?")
	var history []timingSample
	for i := at - 1; i >= 0 && len(history) < 20; i-- {
		prev := &flows[i]
		if prev.status != f.status || prev.method != f.method || prev.scheme != f.scheme || !strings.EqualFold(prev.host, f.host) {
			continue
		}
		prevPath, _, _ := strings.Cut(prev.path, "?")
		if prevPath != path || !comparableTrace(prev) || prev.timing.Reused != f.timing.Reused || prev.at.After(f.at) {
			continue
		}
		history = append(history, sampleTiming(prev))
	}
	slices.Reverse(history)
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

func timingMedian(history []timingSample, name string) time.Duration {
	values := timingSeries(history, name)
	if slices.Contains(values, -1) {
		return -1
	}
	return inspect.Median(values)
}

func timingComparison(t *ui.Theme, flows []flow, f flow) {
	history := timingHistory(flows, f)
	if len(history) < 3 {
		if comparableTrace(&f) {
			uikit.Meta(locales.TrendFew())
		}
		return
	}
	samples := append(history, sampleTiming(&f))
	selected := ui.NewSignal("")
	var chartPanel ui.Element
	ui.Divider()
	timingDiagnosis(t, samples, func(name string) {
		selected.Set(name)
		chartPanel.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
	ui.Divider()
	uikit.BodyStrong(locales.TimingHistory(len(history)))
	uikit.Meta(locales.TimingMatch())
	total, baseline := time.Duration(f.timing.TotalNS), timingMedian(history, "")
	peak := max(total, baseline)
	row := func(name, label string, now, median time.Duration) {
		current, base, delta := locales.Current(), locales.TimingMedian(), locales.TimingDelta()
		ink := s.Palette.TextMuted
		if now >= 0 {
			current, base, delta = uikit.FormatTiming(now, true), uikit.FormatTiming(median, true), "="
			if now > median {
				delta, ink = "+"+uikit.FormatTiming(now-median, true), s.Palette.Danger
			} else if now < median {
				delta, ink = "−"+uikit.FormatTiming(median-now, true), s.Palette.Success
			}
		}
		line := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS)), s.Padding(0, t.Space(uikit.SpaceXS)))
		if now >= 0 {
			line.Style(s.MinHeight(uikit.HeightRow), s.Radius(uikit.RadiusControl), s.Cursor(s.CursorPointer), s.Hover(s.Background(uikit.WashHover))).OnClick(func() { selected.Set(name) })
			ui.Effect(func() {
				if selected.Get() == name {
					line.Style(s.Background(uikit.WashChosen))
				} else {
					line.Style(s.Background(s.Transparent))
				}
			})
		}
		line.Children(func() {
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
				color := s.Palette.Text
				if i == 1 {
					color = s.Palette.TextMuted
				} else if i == 2 {
					color = ink
				}
				uikit.Small(text).Style(s.Width(timingTabValueWidth), s.NoShrink(true), s.TextColor(color), s.TextAlign(s.End), s.SingleLine(true), s.FontFeatures("tnum"))
			}
		})
	}
	row("", locales.TimingPhase(), -1, -1)
	row("", locales.Total(), total, baseline)
	for _, phase := range f.timing.Phases {
		if phase.Name == "" || singlePhase(f.timing, phase.Name) < 0 {
			continue
		}
		if median := timingMedian(history, phase.Name); median >= 0 {
			row(phase.Name, timingPhaseName(phase.Name), time.Duration(phase.DurationNS), median)
		}
	}
	chartPanel = ui.Box().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceXS)), s.NoShrink(true))
	chartPanel.Children(func() {
		ui.DynamicOn(selected.Get, func(name string) {
			timingTrend(t, samples, name, timingMedian(history, name))
		})
	})
}

func timingTrend(t *ui.Theme, samples []timingSample, name string, median time.Duration) {
	label := locales.Total()
	if name != "" {
		label = timingPhaseName(name)
	}
	n := len(samples)
	values := timingSeries(samples, name)
	finding := inspect.AnalyzeDurations(values)
	xs, ys := make([]float32, n), make([]float32, n)
	var peak time.Duration
	for i, d := range values {
		peak = max(peak, d)
		xs[i] = (float32(i) + .5) / float32(n)
		ys[i] = float32(d)
	}
	scale := float32(max(1, peak))
	for i := range ys {
		ys[i] /= scale
	}
	hot := ui.NewSignal(n - 1)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS)), s.Wrap(true)).Children(func() {
		uikit.BodyStrong(locales.TimingTrend() + " · " + label)
		ui.Spacer()
		ui.DynamicOn(hot.Get, func(i int) {
			sample := samples[i]
			text := locales.CaptureNumber(sample.id)
			if i == n-1 {
				text = locales.Current() + " · " + text
			}
			if !sample.at.IsZero() {
				text += " · " + sample.at.Local().Format("15:04:05.000")
			}
			uikit.Small(text + "   " + uikit.FormatTiming(values[i], true)).Style(s.FontFeatures("tnum"))
		})
	})
	plot := ui.Row().Style(s.Width(s.Fill), s.Height(3*uikit.HeightRow), s.NoShrink(true))
	ui.Effect(func() { hot.Get(); plot.Repaint() })
	// The chart's own opacities: a band under the bars it marks, and an area
	// that fades to its baseline.
	plot.Draw(func(p *ui.Painter, r ui.Rect) {
		r.Y += uikit.DotSize
		r.H -= 2 * uikit.DotSize
		ink := uikit.P.Socket
		if finding.Start >= 0 {
			band := r
			band.X += r.W * float32(finding.Start) / float32(n)
			band.W = r.X + r.W - band.X
			color := s.Palette.Warning
			if finding.Kind == inspect.Recovered {
				color = s.Palette.Success
			}
			p.Fill(band, color.Alpha(.10), uikit.RadiusInner)
		}
		for _, v := range []float32{0, 1} {
			y := chart.Y(r, v)
			p.Line(r.X, y, r.X+r.W, y, uikit.HairlineWidth, uikit.P.Border)
		}
		y := chart.Y(r, float32(median)/scale)
		p.Line(r.X, y, r.X+r.W, y, uikit.HairlineWidth, uikit.P.Faint)
		p.FillPathGradient(chart.Area(r, xs, nil, ys, chart.CurveLinear), ui.LinearGradient{From: ink.Alpha(.22), To: ink.Alpha(.01), Angle: 180})
		p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2*uikit.HairlineWidth, ink)
		for i, v := range ys {
			x, y := chart.X(r, xs[i]), chart.Y(r, v)
			d := float32(uikit.DotSize)
			if i == hot.Peek() {
				p.Line(x, r.Y, x, r.Y+r.H, uikit.HairlineWidth, uikit.P.Faint)
				d *= 1.5
			}
			point := ink
			if finding.Outliers[i] {
				point = s.Palette.Danger
				d *= 1.25
			}
			p.Fill(ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}, point, d/2)
			if i == n-1 {
				p.Fill(ui.Rect{X: x - d/4, Y: y - d/4, W: d / 2, H: d / 2}, uikit.P.Background, d/4)
			}
		}
	}).Children(func() {
		for i := range samples {
			ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill)).OnHover(func(in bool) {
				if in {
					hot.Set(i)
				} else if hot.Peek() == i {
					hot.Set(n - 1)
				}
			})
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		uikit.Meta(locales.TimingMedian() + "  " + uikit.FormatTiming(median, true))
		ui.Spacer()
		uikit.Meta(locales.ReportPeak() + "  " + uikit.FormatTiming(peak, true))
	})
	if finding.Start >= 0 {
		uikit.Meta(trendTitle(finding.Kind) + " · " + locales.TrendBand())
	}
	if slices.Contains(finding.Outliers, true) {
		uikit.Meta(locales.TrendDots())
	}
	uikit.Meta(locales.TimingTrendHint())
}
