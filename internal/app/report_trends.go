package app

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

func (m reportMetrics) rateText() string {
	if m.rate < 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", m.rate)
}

func (m reportMetrics) averageText() string {
	if m.average < 0 {
		return "—"
	}
	return reportTime(m.average)
}

type trendRun struct {
	key, label, stamp string
	metrics           reportMetrics
	latency           [3]int64
}

func runPercentiles(items []runner.Attempt) [3]int64 {
	var g latencyGroup
	for _, item := range items {
		if !item.Skipped {
			g.samples = append(g.samples, item.DurationMillis)
		}
	}
	if len(g.samples) == 0 {
		return [3]int64{-1, -1, -1}
	}
	slices.Sort(g.samples)
	return [3]int64{g.percentile(50), g.percentile(95), g.percentile(99)}
}

func trendKey(item runner.Attempt) string {
	if item.ID != "" {
		return "id:" + item.ID
	}
	return "name:" + item.Collection + "\x00" + item.Name
}

// A request's elapsed time excludes delays and other requests in the run.
func trendReport(report runner.Report, key string) runner.Report {
	if key == "" {
		return report
	}
	var scoped runner.Report
	for _, item := range report.Results {
		if trendKey(item) == key {
			scoped.Results = append(scoped.Results, item)
			if !item.Skipped {
				scoped.DurationMillis += item.DurationMillis
			}
		}
	}
	return scoped
}

func failureChange(now, before reportMetrics) (string, style.Color) {
	switch {
	case now.rate < 0 || before.rate < 0:
		return locales.ReportMissing(), style.Palette.TextMuted
	case now.requests.failed > 0 && before.requests.failed == 0:
		return locales.ReportRegression(), style.Palette.Danger
	case now.requests.failed > 0:
		return locales.ReportPersistent(), style.Palette.Warning
	case before.requests.failed > 0:
		return locales.ReportRecovery(), style.Palette.Success
	default:
		return locales.ReportStable(), style.Palette.Success
	}
}

func (r *collectionRunner) reportTrends(t *ui.Theme) {
	current, err := strconv.Atoi(r.viewKey)
	if err != nil || current < 0 || current >= len(r.history) {
		uikit.EmptyState(locales.NoResultsYet(), locales.RunTheSelectedRequestsTo(), nil)
		return
	}
	requests := []string{""}
	labels := map[string]string{"": locales.AllRequests()}
	details := make(map[string]string)
	counts := make(map[string]int)
	var choices []string
	var columns []int
	var previous string
	for i, run := range r.history {
		if run.collection != r.history[current].collection {
			continue
		}
		columns = append(columns, i)
		for _, item := range run.report.Results {
			id := trendKey(item)
			if _, seen := labels[id]; !seen {
				requests = append(requests, id)
			}
			labels[id] = cmp.Or(item.Name, item.ID, locales.Request())
			details[id] = cmp.Or(item.ID, item.Collection, locales.Unfiled())
		}
		if i != current {
			key := strconv.Itoa(i)
			choices = append(choices, key)
			if i < current || previous == "" {
				previous = key
			}
		}
	}
	if len(choices) == 0 {
		uikit.EmptyState(locales.ReportTrends(), locales.ReportNeedRuns(), nil)
		return
	}
	baseline := ui.NewSignal(previous)
	request := ui.NewSignal("")
	metric := ui.NewSignal(0)
	for _, name := range labels {
		counts[name]++
	}
	for _, id := range requests[1:] {
		if counts[labels[id]] > 1 {
			labels[id] += " · " + details[id]
		}
	}
	grid := newFailureGrid(r.history, columns, requests[1:], current)
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.BodyStrong(locales.Request())
		uikit.SelectLabels(request, requests, func(id string) string { return labels[id] }).Label(locales.Request()).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		uikit.BodyStrong(locales.ReportBaseline())
		uikit.SelectLabels(baseline, choices, r.runLabel).Label(locales.ReportBaseline()).Style(style.Grow(2), style.Basis(0), style.MinWidth(0))
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL))).ScrollbarStyle(uikit.OverlayScrollbar(t)).Children(func() {
		ui.DynamicOn(request.Get, func(id string) {
			var runs []trendRun
			var peak int64
			for _, i := range columns {
				run := r.history[i]
				scoped := trendReport(run.report, id)
				metrics := measureReport(scoped)
				peak = max(peak, metrics.average)
				runs = append(runs, trendRun{strconv.Itoa(i), run.label, run.report.StartedAt.Local().Format("15:04:05"), metrics, runPercentiles(scoped.Results)})
			}
			ui.DynamicOn(baseline.Get, func(base string) {
				index, _ := strconv.Atoi(base)
				selected := trendReport(r.history[current].report, id).Results
				reference := trendReport(r.history[index].report, id).Results
				samePlan := slices.EqualFunc(selected, reference, func(a, b runner.Attempt) bool {
					return trendKey(a) == trendKey(b) && a.Iteration == b.Iteration && a.Skipped == b.Skipped
				})
				var now, before reportMetrics
				var currentLatency, baseLatency [3]int64
				for _, run := range runs {
					switch run.key {
					case r.viewKey:
						now = run.metrics
						currentLatency = run.latency
					case base:
						before = run.metrics
						baseLatency = run.latency
					}
				}
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					if id != "" {
						label, ink := failureChange(now, before)
						uikit.Badge(label, ink)
						if now.rate >= 0 && before.rate >= 0 && (now.requests.failed > 0 || before.requests.failed > 0) {
							uikit.BodyStrong(locales.Failed()+" · "+locales.ResponseStatus()+"   "+failedStatuses(reference)+" → "+failedStatuses(selected)).Style(style.SingleLine(true), style.MinWidth(0))
						}
					} else {
						uikit.Meta(locales.ReportScope())
					}
					if !samePlan && (id == "" || now.rate >= 0 && before.rate >= 0) {
						ui.Spacer()
						uikit.Small(locales.ReportDifferentPlan()).Style(style.TextColor(style.Palette.Warning))
					}
				})
				percentileComparison(t, currentLatency, baseLatency)
				hot := ui.NewSignal(-1)
				rate := locales.ReportPassRate()
				if id != "" {
					rate = locales.ReportFailureRatio()
				}
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true)).Children(func() {
					uikit.Segmented(metric, locales.LatencyBand(), rate, locales.ReportAverage()).Label(locales.ReportMetric())
					ui.Spacer()
					uikit.Meta(locales.ReportPickPoint())
				})
				ui.DynamicOn(metric.Get, func(view int) {
					switch {
					case view == 0:
						latencyBand(t, runs, r.viewKey, baseline, hot)
					case view == 2:
						reportChart(t, runs, r.viewKey, baseline, hot, locales.ReportAverage(), uikit.P.Socket, peak, func(m reportMetrics) (float64, string) {
							return float64(m.average) / float64(max(1, peak)), m.averageText()
						})
					case id == "":
						reportChart(t, runs, r.viewKey, baseline, hot, rate, style.Palette.Success, -1, func(m reportMetrics) (float64, string) { return m.rate / 100, m.rateText() })
					default:
						reportChart(t, runs, r.viewKey, baseline, hot, rate, style.Palette.Danger, -1, func(m reportMetrics) (float64, string) {
							if m.rate < 0 {
								return -1, "—"
							}
							return 1 - m.rate/100, fmt.Sprintf("%d/%d", m.requests.failed, m.requests.failed+m.requests.passed)
						})
					}
				})
				grid.view(t, runs, labels, request, baseline, hot, r.viewKey)
				ui.Column().Style(style.Gap(0)).Children(func() { compareReports(t, now, before, id != "") })
			})
		})
	})
}

func percentileComparison(t *ui.Theme, now, before [3]int64) {
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		uikit.Meta(locales.PercentileComparison())
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL)), style.Wrap(true)).Children(func() {
			for i, label := range []string{"P50", "P95", "P99"} {
				n, b := now[i], before[i]
				ink, delta := uikit.P.MutedForeground, "—"
				if n >= 0 && b >= 0 {
					delta = fmt.Sprintf("%+d ms", n-b)
					if n > b {
						ink = style.Palette.Danger
					} else if n < b {
						ink = style.Palette.Success
					}
				}
				ui.Column().Style(style.Grow(1), style.Basis(uikit.WidthPicker), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					ui.Row().Style(style.Align(style.Center)).Children(func() {
						uikit.BodyStrong(label)
						ui.Spacer()
						uikit.BodyStrong(delta).Style(style.TextColor(ink), style.FontFeatures("tnum"))
					})
					for j, v := range []int64{n, b} {
						color, text := uikit.P.Socket, "—"
						if j == 1 {
							color = uikit.P.Faint
						}
						if v >= 0 {
							text = reportTime(v)
						}
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Grow(1), style.Height(uikit.DotSize)).Draw(func(p *ui.Painter, r ui.Rect) {
								if v > 0 {
									r.W *= float32(v) / float32(max(n, b))
									p.Fill(r, color, uikit.RadiusInner)
								}
							})
							uikit.Small(text).Style(style.Width(uikit.WidthNumber), style.TextAlign(style.End), style.FontFeatures("tnum"))
						})
					}
				})
			}
		})
	})
}

func failedStatuses(items []runner.Attempt) string {
	counts := make(map[int]int)
	for _, item := range items {
		if item.Failed && !item.Skipped {
			counts[item.Status]++
		}
	}
	var parts []string
	for _, code := range slices.Sorted(maps.Keys(counts)) {
		label := strconv.Itoa(code)
		if code == 0 {
			label = locales.NoResponse()
		}
		parts = append(parts, fmt.Sprintf("%s × %d", label, counts[code]))
	}
	return cmp.Or(strings.Join(parts, ", "), "—")
}

func reportChart(t *ui.Theme, runs []trendRun, current string, baseline *ui.Signal[string], hot *ui.Signal[int], title string, ink style.Color, peakMillis int64, metric func(reportMetrics) (float64, string)) {
	base := baseline.Peek()
	xs, ys := make([]float32, len(runs)), make([]float32, len(runs))
	values := make([]string, len(runs))
	var selected int
	for i, run := range runs {
		if run.key == current {
			selected = i
		}
		fraction, text := metric(run.metrics)
		xs[i], ys[i], values[i] = (float32(i)+.5)/float32(len(runs)), float32(fraction), text
		// Missing observations break both the line and the area.
		if fraction < 0 {
			ys[i] = float32(math.NaN())
		}
	}
	chartPanel(t).Style(style.Basis(style.Auto), style.Grow(0)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			uikit.BodyStrong(title)
			ui.Spacer()
			uikit.BodyStrong(func() string {
				if i := hot.Get(); i >= 0 {
					return runs[i].stamp + " · " + values[i]
				}
				return locales.Current() + " · " + values[selected]
			}).Style(style.TextColor(ink), style.FontFeatures("tnum"))
		})
		ui.Row().Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
			if peakMillis < 0 {
				chartScale("100%", "50%", "0%")
			} else if peakMillis > 0 {
				chartScale(reportTime(peakMillis), fmt.Sprintf("%g ms", float64(peakMillis)/2), "0")
			}
			trendPlot(runs, current, baseline, hot, xs, [][]float32{ys}, []style.Color{ink})
		})
		trendLabels(t, runs, current, base, values, ink)
	})
}

func trendPlot(runs []trendRun, current string, baseline *ui.Signal[string], hot *ui.Signal[int], xs []float32, series [][]float32, inks []style.Color) {
	base := baseline.Peek()
	plot := ui.Row().Style(style.Height(5*uikit.HeightRow), style.Grow(1))
	ui.Effect(func() {
		hot.Get()
		plot.Repaint()
	})
	plot.Draw(func(p *ui.Painter, rect ui.Rect) {
		const dot = uikit.DotSize
		rect.Y += dot
		rect.H -= 2 * dot
		for i := range 3 {
			y := rect.Y + rect.H*float32(i)/2
			p.Line(rect.X, y, rect.X+rect.W, y, uikit.HairlineWidth, uikit.P.Border)
		}
		// The area under a line fades to its baseline, and stacked areas let
		// the grid show through: the chart's own opacities.
		if len(series) == 1 {
			p.FillPathGradient(chart.Area(rect, xs, nil, series[0], chart.CurveLinear), ui.LinearGradient{From: inks[0].Alpha(.18), To: inks[0].Alpha(.01), Angle: 180})
		} else {
			for j := 1; j < len(series); j++ {
				p.FillPath(chart.Area(rect, xs, series[j-1], series[j], chart.CurveLinear), inks[j].Alpha(.2))
			}
		}
		if i := hot.Peek(); i >= 0 {
			x := chart.X(rect, xs[i])
			p.Line(x, rect.Y, x, rect.Y+rect.H, uikit.HairlineWidth, uikit.P.Primary)
		}
		for j, ys := range series {
			ink := inks[j]
			p.StrokePath(chart.Line(rect, xs, ys, chart.CurveLinear), 2*uikit.HairlineWidth, ink)
			for i, run := range runs {
				x := chart.X(rect, xs[i])
				if math.IsNaN(float64(ys[i])) {
					continue
				}
				y := chart.Y(rect, ys[i])
				size := float32(dot)
				if run.key == current || run.key == base || hot.Peek() == i {
					size *= 1.5
				}
				p.Fill(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, ink, size/2)
				if run.key == base {
					p.Fill(ui.Rect{X: x - size/4, Y: y - size/4, W: size / 2, H: size / 2}, uikit.P.Background, size/4)
				}
			}
		}
	}).Children(func() {
		for i, run := range runs {
			point := ui.Box().Style(style.Grow(1), style.Basis(0), style.Height(style.Fill)).OnHover(func(in bool) {
				if in {
					hot.Set(i)
				} else if hot.Peek() == i {
					hot.Set(-1)
				}
			})
			if run.key != current {
				point.Style(style.Cursor(style.CursorPointer)).OnClick(func() { baseline.Set(run.key) })
			}
		}
	})
}

func latencyBand(t *ui.Theme, runs []trendRun, current string, baseline *ui.Signal[string], hot *ui.Signal[int]) {
	var peak int64
	var selected int
	for i, run := range runs {
		peak = max(peak, run.latency[2])
		if run.key == current {
			selected = i
		}
	}
	inks := []style.Color{uikit.P.Faint, uikit.P.Socket, uikit.P.Foreground}
	labels := []string{"P50", "P95", "P99"}
	xs := make([]float32, len(runs))
	ys := make([][]float32, 3)
	for i, run := range runs {
		xs[i] = (float32(i) + .5) / float32(len(runs))
		for j, ms := range run.latency {
			y := float32(ms) / float32(max(1, peak))
			if ms < 0 {
				y = float32(math.NaN())
			}
			ys[j] = append(ys[j], y)
		}
	}
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceS)), style.Padding(t.Space(uikit.SpaceL)), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL)), style.Wrap(true)).Children(func() {
			uikit.BodyStrong(locales.LatencyBand())
			uikit.Meta(func() string {
				if i := hot.Get(); i >= 0 {
					return runs[i].stamp
				}
				return locales.Current()
			})
			ui.Spacer()
			for j, label := range labels {
				uikit.BodyStrong(func() string {
					i := hot.Get()
					if i < 0 {
						i = selected
					}
					ms := runs[i].latency[j]
					if ms < 0 {
						return label + "  —"
					}
					return label + "  " + reportTime(ms)
				}).Style(style.TextColor(inks[j]), style.FontFeatures("tnum"), style.MinWidth(uikit.WidthNumber))
			}
		})
		ui.Row().Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
			if peak > 0 {
				chartScale(reportTime(peak), fmt.Sprintf("%g ms", float64(peak)/2), "0")
			}
			trendPlot(runs, current, baseline, hot, xs, ys, inks)
		})
		ui.Row().Children(func() {
			uikit.Meta(runs[0].stamp)
			ui.Spacer()
			uikit.Meta(locales.BandHint())
			ui.Spacer()
			uikit.Meta(runs[len(runs)-1].stamp)
		})
	})
}

func trendLabels(t *ui.Theme, runs []trendRun, current, base string, values []string, ink style.Color) {
	ui.Row().Children(func() {
		if len(runs) > 4 {
			uikit.Tip(uikit.Meta(runs[0].stamp), runs[0].label)
			ui.Spacer()
			for i, run := range runs {
				if run.key == base {
					uikit.Tip(uikit.Caption(locales.Baseline()+" · "+values[i]).Style(style.TextColor(ink)), run.label)
				}
			}
			ui.Spacer()
			last := runs[len(runs)-1]
			uikit.Tip(uikit.Meta(last.stamp), last.label)
			return
		}
		for i, run := range runs {
			text := values[i]
			stamp := run.stamp
			switch run.key {
			case current:
				stamp = locales.Current()
			case base:
				stamp = locales.Baseline()
			}
			col := ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS)))
			uikit.Tip(col, run.label+" · "+text)
			col.Children(func() {
				uikit.Caption(text).Style(style.TextColor(ink), style.SingleLine(true))
				uikit.Meta(stamp).Style(style.SingleLine(true))
			})
		}
	})
}

func compareReports(t *ui.Theme, now, before reportMetrics, single bool) {
	row := func(label, base, value, delta string, improvement float64) {
		ink := style.Palette.TextMuted
		if improvement > 0 {
			ink = style.Palette.Success
		} else if improvement < 0 {
			ink = style.Palette.Danger
		}
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceL)), style.BorderWidth(0, 0, uikit.HairlineWidth, 0), style.BorderColor(uikit.P.Border)).Children(func() {
			for i, text := range []string{label, base, value, delta} {
				cell := uikit.Body(text).Style(style.Grow(1), style.Basis(0), style.FontFeatures("tnum"))
				if i == 3 {
					cell.Style(style.TextColor(ink))
				}
			}
		})
	}
	row(locales.ReportMetric(), locales.Baseline(), locales.Current(), locales.ReportDelta(), 0)
	rateDelta, change := "—", 0.0
	if now.rate >= 0 && before.rate >= 0 {
		change = now.rate - before.rate
		rateDelta = locales.ReportPoints(fmt.Sprintf("%+.1f", change))
	}
	row(locales.ReportPassRate(), before.rateText(), now.rateText(), rateDelta, change)
	count := func(label string, b, n int, failures bool) {
		delta := n - b
		score := 0
		if failures {
			if single && (now.rate < 0 || before.rate < 0) {
				row(label, observedCount(b, before), observedCount(n, now), "—", 0)
				return
			}
			score = -delta
		}
		row(label, strconv.Itoa(b), strconv.Itoa(n), fmt.Sprintf("%+d", delta), float64(score))
	}
	count(locales.QuickAccessRequests(), before.requests.passed+before.requests.failed+before.requests.skipped, now.requests.passed+now.requests.failed+now.requests.skipped, false)
	count(locales.Failed(), before.requests.failed, now.requests.failed, true)
	count(locales.ReportSkipped(), before.requests.skipped, now.requests.skipped, false)
	count(locales.RunnerFailureChecks(), before.checks.failed, now.checks.failed, true)
	timing := func(label string, b, n int64) {
		if b < 0 || n < 0 || single && (now.rate < 0 || before.rate < 0) {
			base, value := "—", "—"
			if before.rate >= 0 {
				base = reportTime(b)
			}
			if now.rate >= 0 {
				value = reportTime(n)
			}
			row(label, base, value, "—", 0)
			return
		}
		row(label, reportTime(b), reportTime(n), fmt.Sprintf("%+d ms", n-b), float64(b-n))
	}
	timing(locales.ReportAverage(), before.average, now.average)
	if single {
		timing(locales.ReportPeak(), before.peak, now.peak)
		timing(locales.ReportTotal(), before.duration, now.duration)
	} else {
		timing(locales.Duration(), before.duration, now.duration)
	}
}

func observedCount(n int, m reportMetrics) string {
	if m.rate < 0 {
		return "—"
	}
	return strconv.Itoa(n)
}
