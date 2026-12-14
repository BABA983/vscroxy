package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type latencyGroup struct {
	name    string
	samples []int64
	failed  int
}

// Nearest rank on the sorted observations, including actual zero millisecond sends.
func (g latencyGroup) percentile(p int) int64 {
	return g.samples[(len(g.samples)*p-1)/100]
}

// Use the redacted outcome, not session-only exception text. One reason per failure.
func reportReason(item runner.Attempt) string {
	switch item.Outcome {
	case "Network error":
		return locales.ReportNetwork()
	case "Timed out":
		return locales.Timeout()
	case "Cancelled":
		return locales.CancelledStatus()
	case request.StagePreRequestScript:
		return locales.PreRequestScript()
	case request.StagePostResponseScript:
		return locales.PostResponseScript()
	case "Access token failed", "Digest authentication failed":
		return locales.ReportAuth()
	case "Request setup failed":
		return locales.ReportSetup()
	case "Execution failed":
		return locales.RunnerFailureError()
	}
	if slices.ContainsFunc(item.Tests, func(test runner.Assertion) bool { return !test.Pass && !test.Skipped }) {
		return locales.RunnerFailureChecks()
	}
	if item.Status >= 400 {
		return "HTTP " + strconv.Itoa(item.Status)
	}
	return locales.RunnerFailureError()
}

func analyzePerformance(items []runner.Attempt) (latencyGroup, []latencyGroup, map[string]int) {
	var all latencyGroup
	var groups []latencyGroup
	indices := make(map[string]int)
	reasons := make(map[string]int)
	for _, item := range items {
		if item.Skipped {
			continue
		}
		key := trendKey(item)
		i, exists := indices[key]
		if !exists {
			i = len(groups)
			indices[key] = i
			groups = append(groups, latencyGroup{name: cmp.Or(item.Name, item.ID, locales.Request())})
		}
		groups[i].samples = append(groups[i].samples, item.DurationMillis)
		all.samples = append(all.samples, item.DurationMillis)
		if item.Failed {
			groups[i].failed++
			all.failed++
			reasons[reportReason(item)]++
		}
	}
	slices.Sort(all.samples)
	for _, g := range groups {
		slices.Sort(g.samples)
	}
	slices.SortStableFunc(groups, func(a, b latencyGroup) int { return cmp.Compare(b.percentile(95), a.percentile(95)) })
	return all, groups[:min(10, len(groups))], reasons
}

// Fixed millisecond boundaries keep the bins comparable across runs.
var latencyCuts = [...]int64{50, 100, 250, 500, 1000, 3000}

func latencyCounts(sorted []int64) [len(latencyCuts) + 1]int {
	var counts [len(latencyCuts) + 1]int
	for i, limit := range latencyCuts {
		counts[i], _ = slices.BinarySearch(sorted, limit)
		sorted = sorted[counts[i]:]
	}
	counts[len(latencyCuts)] = len(sorted)
	return counts
}

func reportPerformance(t *ui.Theme, items []runner.Attempt) {
	all, ranking, reasons := analyzePerformance(items)
	if len(all.samples) == 0 {
		uikit.EmptyState(locales.NoResultsYet(), locales.ReportSampleHint(), nil)
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL))).ScrollbarStyle(uikit.OverlayScrollbar(t)).Children(func() {
		reportStats(t,
			reportStat{locales.ReportSamples(), strconv.Itoa(len(all.samples)), ""},
			reportStat{"P50", reportTime(all.percentile(50)), ""},
			reportStat{"P95", reportTime(all.percentile(95)), ""},
			reportStat{"P99", reportTime(all.percentile(99)), ""},
			reportStat{locales.Failed(), strconv.Itoa(all.failed), ""},
		)
		uikit.Meta(locales.ReportSampleHint())
		bar := func(fraction float32, ink style.Color) {
			ui.Row().Style(style.Grow(1), style.Basis(0), style.Height(t.Space(uikit.SpaceS)), style.Background(uikit.P.Muted), style.Radius(uikit.RadiusInner), style.Overflow(style.Clip)).Children(func() {
				ui.Box().Style(style.Height(style.Fill), style.Width(style.Percent(100*fraction)), style.Background(ink))
			})
		}
		counts := latencyCounts(all.samples)
		peak := slices.Max(counts[:])
		uikit.BodyStrong(locales.ReportLatencyDistribution() + " · ms")
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			var start int64
			for i, count := range counts {
				label := fmt.Sprintf("≥%d", start)
				if i < len(latencyCuts) {
					label = fmt.Sprintf("%d–%d", start, latencyCuts[i]-1)
					start = latencyCuts[i]
				}
				ui.Column().Style(style.Grow(1), style.Basis(0), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
					uikit.Small(strconv.Itoa(count))
					ui.Column().Style(style.Width(style.Fill), style.Height(2*uikit.HeightRow), style.Justify(style.End), style.Background(uikit.P.Muted), style.Radius(uikit.RadiusInner), style.Overflow(style.Clip)).Children(func() {
						ui.Box().Style(style.Width(style.Fill), style.Height(style.Percent(100*float32(count)/float32(peak))), style.Background(uikit.P.Socket))
					})
					uikit.Meta(label)
				})
			}
		})
		ui.Row().Style(style.Wrap(true), style.Align(style.Start), style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
			ui.Column().Style(style.Grow(3), style.Basis(5*uikit.CardKeyWidth+uikit.WidthWide), style.MinWidth(0), style.Gap(0)).Children(func() {
				uikit.BodyStrong(locales.ReportRanking()).Style(style.Margin(0, 0, t.Space(uikit.SpaceM), 0))
				for i := -1; i < len(ranking); i++ {
					ui.Row().Style(style.Height(uikit.HeightTabs), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL)), style.BorderColor(uikit.P.Border), style.BorderWidth(0, 0, uikit.HairlineWidth, 0)).Children(func() {
						cells := []string{locales.ReportSamples(), "P50", "P95", "P99", locales.Failed()}
						if i < 0 {
							uikit.Meta(locales.RequestName()).Style(style.Grow(1))
						} else {
							g := ranking[i]
							uikit.Tip(uikit.Body(fmt.Sprintf("%d   %s", i+1, g.name)).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.SingleLine(true)), g.name)
							bar(float32(g.percentile(95))/float32(max(1, ranking[0].percentile(95))), uikit.P.Primary)
							cells = []string{strconv.Itoa(len(g.samples)), reportTime(g.percentile(50)), reportTime(g.percentile(95)), reportTime(g.percentile(99)), strconv.Itoa(g.failed)}
						}
						for _, cell := range cells {
							uikit.Small(cell).Style(style.Width(uikit.CardKeyWidth), style.FontFeatures("tnum"), style.SingleLine(true))
						}
					})
				}
			})
			ui.Column().Style(style.Grow(1), style.Basis(uikit.WidthWide), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.BodyStrong(locales.ReportReasons())
				if all.failed == 0 {
					uikit.Hint(locales.ReportNoFailures())
				}
				labels := slices.Sorted(maps.Keys(reasons))
				slices.SortStableFunc(labels, func(a, b string) int { return reasons[b] - reasons[a] })
				for _, label := range labels {
					share := float32(reasons[label]) / float32(all.failed)
					ui.Column().Style(style.Gap(t.Space(uikit.SpaceS))).Children(func() {
						ui.Row().Children(func() {
							uikit.Body(label).Style(style.Grow(1))
							uikit.Meta(fmt.Sprintf("%d · %.1f%%", reasons[label], 100*share))
						})
						ui.Row().Children(func() { bar(share, style.Palette.Danger) })
					})
				}
			})
		})
	})
}
