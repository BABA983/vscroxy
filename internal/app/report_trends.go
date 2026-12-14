package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	var previous string
	for i, run := range r.history {
		if run.collection != r.history[current].collection {
			continue
		}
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
	for _, name := range labels {
		counts[name]++
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.BodyStrong(locales.Request())
		uikit.SelectLabels(request, requests, func(id string) string {
			if id != "" && counts[labels[id]] > 1 {
				return labels[id] + " · " + details[id]
			}
			return labels[id]
		}).Label(locales.Request()).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
		uikit.BodyStrong(locales.ReportBaseline())
		uikit.SelectLabels(baseline, choices, r.runLabel).Label(locales.ReportBaseline()).Style(style.Grow(2), style.Basis(0), style.MinWidth(0))
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL))).ScrollbarStyle(uikit.OverlayScrollbar(t)).Children(func() {
		ui.DynamicOn(request.Get, func(id string) {
			var runs []trendRun
			var peak int64
			for i, run := range r.history {
				if run.collection != r.history[current].collection {
					continue
				}
				metrics := measureReport(trendReport(run.report, id))
				peak = max(peak, metrics.average)
				runs = append(runs, trendRun{strconv.Itoa(i), run.label, run.report.StartedAt.Local().Format("15:04:05"), metrics})
			}
			ui.DynamicOn(baseline.Get, func(base string) {
				index, _ := strconv.Atoi(base)
				selected := trendReport(r.history[current].report, id).Results
				reference := trendReport(r.history[index].report, id).Results
				samePlan := slices.EqualFunc(selected, reference, func(a, b runner.Attempt) bool {
					return trendKey(a) == trendKey(b) && a.Iteration == b.Iteration && a.Skipped == b.Skipped
				})
				var now, before reportMetrics
				for _, run := range runs {
					switch run.key {
					case r.viewKey:
						now = run.metrics
					case base:
						before = run.metrics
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
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
					if id == "" {
						reportChart(t, runs, r.viewKey, base, locales.ReportPassRate(), style.Palette.Success, func(m reportMetrics) (float64, string) { return m.rate / 100, m.rateText() })
					} else {
						reportChart(t, runs, r.viewKey, base, locales.ReportFailureRatio(), style.Palette.Danger, func(m reportMetrics) (float64, string) {
							if m.rate < 0 {
								return -1, "—"
							}
							return 1 - m.rate/100, fmt.Sprintf("%d/%d", m.requests.failed, m.requests.failed+m.requests.passed)
						})
					}
					reportChart(t, runs, r.viewKey, base, locales.ReportAverage(), uikit.P.Primary, func(m reportMetrics) (float64, string) {
						return float64(m.average) / float64(max(1, peak)), m.averageText()
					})
				})
				ui.Column().Style(style.Gap(0)).Children(func() { compareReports(t, now, before, id != "") })
			})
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

func reportChart(t *ui.Theme, runs []trendRun, current, base, title string, ink style.Color, metric func(reportMetrics) (float64, string)) {
	ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceL)), style.BorderColor(uikit.P.Border), style.BorderWidth(uikit.HairlineWidth), style.Radius(uikit.RadiusPanel)).Children(func() {
		uikit.BodyStrong(title)
		ui.Box().Style(style.Height(3*uikit.HeightRow), style.Width(style.Fill)).Draw(func(p *ui.Painter, rect ui.Rect) {
			const dot = uikit.DotSize
			for i := range 3 {
				y := rect.Y + dot + (rect.H-2*dot)*float32(i)/2
				p.Line(rect.X, y, rect.X+rect.W, y, uikit.HairlineWidth, uikit.P.Border)
			}
			var last [2]float32
			connected := false
			for i, run := range runs {
				fraction, _ := metric(run.metrics)
				// A skipped-only run has no observation; leave a gap instead of drawing a zero.
				if fraction < 0 {
					connected = false
					continue
				}
				x := rect.X + rect.W*(float32(i)+0.5)/float32(len(runs))
				y := rect.Y + dot + (rect.H-2*dot)*(1-float32(fraction))
				point := [2]float32{x, y}
				if connected {
					p.StrokePolyline([][2]float32{last, point}, 2*uikit.HairlineWidth, ink)
				}
				last, connected = point, true
				size := float32(dot)
				if run.key == current || run.key == base {
					size *= 1.5
				}
				p.Fill(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, ink, size/2)
			}
		})
		ui.Row().Children(func() {
			for _, run := range runs {
				if len(runs) > 6 && run.key != current && run.key != base {
					continue
				}
				_, text := metric(run.metrics)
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
