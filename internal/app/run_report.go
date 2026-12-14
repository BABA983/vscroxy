package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (r *collectionRunner) historyPicker() {
	keys := make([]string, len(r.history))
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	selected := ui.NewSignal(r.viewKey)
	ui.Watch(see(func() string { return r.viewKey }), func(key, _ string) { selected.Set(key) })
	ui.Watch(selected.Get, func(key, _ string) {
		if i, err := strconv.Atoi(key); !r.running && key != r.viewKey && err == nil && i >= 0 && i < len(r.history) {
			r.showRun(i)
			r.picked = 0
			changed()
		}
	})
	uikit.SelectLabels(selected, keys, r.runLabel).Label(locales.PastRuns()).Style(style.Width(style.Fill))
}

func (a *app) openRunReport() {
	a.runner.open = false
	a.openPageTab(pageRunReport, tabOpen{})
}

func (a *app) runReportView(t *ui.Theme) {
	r := &a.runner
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Heading(locales.RunReport())
			ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.DynamicOn(seeing(func() int { return len(r.history) }).Get, func(n int) {
					if n > 0 {
						ui.Show(see(func() bool { return !r.running }), r.historyPicker)
					}
				})
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Disabled(see(func() bool { return r.running || len(r.history) == 0 })).Children(func() {
				uikit.Tip(uikit.SecondaryButton(locales.ExportHtml()), locales.RunnerExportScope()).OnClick(func() { a.exportRunReport(locales.ExportHtml(), "html", r.report.HTML) })
				uikit.Tip(uikit.SecondaryButton(locales.ExportRunJSON()), locales.RunnerExportScope()).OnClick(func() { a.exportRunReport(locales.ExportRunJSON(), "json", r.report.JSON) })
				uikit.Tip(uikit.SecondaryButton(locales.ExportRunJUnit()), locales.RunnerExportScope()).OnClick(func() { a.exportRunReport(locales.ExportRunJUnit(), "xml", r.report.JUnit) })
			})
			uikit.PrimaryButton(locales.CollectionRunner()).OnClick(act(func() {
				if r.iterations == "" {
					r.prepare(a.requests)
				}
				r.open = true
			}))
		})
		ui.Show(see(func() bool { return r.running }), func() {
			uikit.EmptyState(locales.RunningCollection(), locales.CompletedRequestsWillAppearHere(), nil)
		}, func() {
			tab := ui.NewSignal(0)
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.Tabs(tab, "", locales.Overview(), locales.ReportTrends(), locales.ReportPerformance(), locales.ReportManage())
				ui.Show(see(func() bool {
					i, err := strconv.Atoi(r.viewKey)
					return tab.Get() != 3 && err == nil && i >= 0 && i < len(r.history) && r.history[i].restored
				}), func() { uikit.Meta(locales.ReportRestored()).Style(style.SingleLine(true), style.MinWidth(0)) })
			})
			ui.DynamicOn(seeing(func() int { return len(r.history) }).Get, func(_ int) {
				ui.DynamicOn(tab.Get, func(section int) {
					if section == 3 {
						a.manageReports(t, tab)
						return
					}
					ui.DynamicOn(seeing(func() string { return r.viewKey }).Get, func(_ string) {
						if section == 1 {
							r.reportTrends(t)
							return
						}
						if len(r.report.Results) == 0 {
							uikit.EmptyState(locales.NoResultsYet(), cmp.Or(r.status, locales.RunTheSelectedRequestsTo()), nil)
							return
						}
						if section == 2 {
							reportPerformance(t, r.report.Results)
							return
						}
						a.reportResults(t, r.report, r.rows)
					})
				})
			})
		})
	})
}

func (a *app) manageReports(t *ui.Theme, tab *ui.Signal[int]) {
	r := &a.runner
	limit := ui.NewSignal(strconv.Itoa(cmp.Or(r.reportLimit, defaultPastRuns)))
	confirm := ui.NewSignal(false)
	var options uikit.ConfirmOptions
	change := func(title string, first, end, keep int) {
		apply := act(func() {
			confirm.Set(false)
			if err := r.editHistory(first, end, keep); err != nil {
				a.fail(locales.ReportSaveFailed(), err)
			}
		})
		if first == end {
			apply()
			return
		}
		options = uikit.ConfirmOptions{Title: title, Message: locales.ReportErase(), Severity: uikit.SeverityDanger,
			Primary: locales.Delete(), PrimaryDanger: true, Cancel: locales.Cancel(), OnPrimary: apply}
		confirm.Set(true)
	}
	uikit.ConfirmDialog(confirm, func() uikit.ConfirmOptions { return options })
	n := len(r.history)
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.BodyStrong(locales.ReportKeep())
		uikit.Select(limit, []string{"5", "10", "20", "50"}).Label(locales.ReportKeep()).Style(style.Width(3 * uikit.HeightRow))
		uikit.PrimaryButton(locales.Apply()).Disabled(see(func() bool { return limit.Get() == strconv.Itoa(cmp.Or(r.reportLimit, defaultPastRuns)) })).OnClick(func() {
			keep, _ := strconv.Atoi(limit.Get())
			remove := max(0, n-keep)
			change(locales.ReportTrim(remove), 0, remove, keep)
		})
		ui.Spacer()
		uikit.DestructiveButton(locales.ReportClear()).Disabled(n == 0).OnClick(func() {
			change(locales.ReportClear(), 0, n, r.reportLimit)
		})
	})
	if r.reportsPath == "" {
		uikit.Hint(locales.ReportLoadFailed())
	}
	if n == 0 {
		uikit.EmptyState(locales.NoResultsYet(), locales.RunTheSelectedRequestsTo(), nil)
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).ScrollbarStyle(uikit.OverlayScrollbar(t)).Children(func() {
		for i, run := range slices.Backward(r.history) {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM)), style.BorderColor(uikit.P.Border), style.BorderWidth(0, 0, uikit.HairlineWidth, 0)).Children(func() {
				ui.Show(see(func() bool { return r.viewKey == strconv.Itoa(i) }), func() { uikit.Badge(locales.Current(), uikit.P.Primary) })
				uikit.Body(run.label).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				uikit.Meta(reportTime(run.report.DurationMillis))
				uikit.CompactButton(locales.Open()).OnClick(act(func() { r.showRun(i); r.picked = 0; tab.Set(0) }))
				uikit.CompactButton(locales.Delete2()).OnClick(func() { change(locales.DeleteConfirm(run.label), i, i+1, r.reportLimit) })
			})
		}
	})
}

type reportCounts struct{ passed, failed, skipped int }

func (n reportCounts) distribution(t *ui.Theme, title string) {
	ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
			uikit.BodyStrong(title)
			ui.Spacer()
			uikit.Small(locales.PassedChecks(n.passed)).Style(style.TextColor(style.Palette.Success))
			uikit.Small(locales.FailedChecks(n.failed)).Style(style.TextColor(style.Palette.Danger))
			uikit.Small(locales.SkippedChecks(n.skipped)).Style(style.TextColor(style.Palette.TextMuted))
		})
		ui.Row().Style(style.Height(t.Space(uikit.SpaceM)), style.Background(uikit.P.Muted), style.Radius(uikit.RadiusInner), style.Overflow(style.Clip)).Children(func() {
			for _, part := range []struct {
				count int
				color style.Color
			}{{n.passed, style.Palette.Success}, {n.failed, style.Palette.Danger}, {n.skipped, style.Palette.TextMuted}} {
				if part.count > 0 {
					ui.Box().Style(style.Height(style.Fill), style.Grow(float32(part.count)), style.Background(part.color))
				}
			}
		})
	})
}

func reportTime(ms int64) string {
	return uikit.FormatTiming(time.Duration(ms)*time.Millisecond, false)
}

func reportOutcome(item runner.Attempt) (string, style.Color) {
	if item.Skipped {
		return locales.ReportSkipped(), style.Palette.TextMuted
	}
	if item.Failed {
		return locales.Failed(), style.Palette.Danger
	}
	return locales.ReportPassed(), style.Palette.Success
}

type reportMetrics struct {
	requests, checks        reportCounts
	duration, average, peak int64
	rate                    float64
}

func measureReport(report runner.Report) reportMetrics {
	m := reportMetrics{duration: report.DurationMillis, rate: -1, average: -1}
	var total int64
	for _, item := range report.Results {
		switch {
		case item.Skipped:
			m.requests.skipped++
		case item.Failed:
			m.requests.failed++
		default:
			m.requests.passed++
		}
		if !item.Skipped {
			total += item.DurationMillis
			m.peak = max(m.peak, item.DurationMillis)
		}
		for _, test := range item.Tests {
			switch {
			case test.Skipped:
				m.checks.skipped++
			case test.Pass:
				m.checks.passed++
			default:
				m.checks.failed++
			}
		}
	}
	if sent := m.requests.passed + m.requests.failed; sent > 0 {
		m.rate = 100 * float64(m.requests.passed) / float64(sent)
		m.average = total / int64(sent)
	}
	return m
}

type reportStat struct{ label, value, tip string }

func reportStats(t *ui.Theme, stats ...reportStat) {
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		for _, stat := range stats {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.Padding(t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusPanel), style.Background(uikit.P.Muted), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				label := uikit.Small(stat.label).Style(style.TextColor(style.Palette.TextMuted))
				if stat.tip != "" {
					uikit.Tip(label, stat.tip)
				}
				uikit.Display(stat.value).Style(style.FontFeatures("tnum"))
			})
		}
	})
}

func reportOverview(t *ui.Theme, report runner.Report) int64 {
	m := measureReport(report)
	reportStats(t,
		reportStat{locales.ReportPassRate(), m.rateText(), locales.ReportRateHint()},
		reportStat{locales.QuickAccessRequests(), strconv.Itoa(len(report.Results)), ""},
		reportStat{locales.Failed(), strconv.Itoa(report.Failed), ""},
		reportStat{locales.Duration(), reportTime(report.DurationMillis), ""},
		reportStat{locales.ReportAverage(), m.averageText(), ""},
	)
	ui.Row().Style(style.Gap(t.Space(uikit.Space3XL)), style.Padding(t.Space(uikit.SpaceM), 0)).Children(func() {
		m.requests.distribution(t, locales.QuickAccessRequests())
		m.checks.distribution(t, locales.Checks())
	})
	return m.peak
}

func (a *app) reportResults(t *ui.Theme, report runner.Report, rows []runnerRow) {
	results := report.Results
	peak := reportOverview(t, report)
	ui.Divider()
	query, failed, slow := ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal(false)
	// Only the tail has local diagnostics. Summary, filtering and timing use the full report.
	first := len(results) - len(rows)
	items := ui.NewMemoFunc(func() []int {
		q, onlyFailed := strings.ToLower(strings.TrimSpace(query.Get())), failed.Get()
		var indices []int
		for i, item := range results {
			if onlyFailed && !item.Failed {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(item.Name), q) && !(item.Status != 0 && strings.Contains(strconv.Itoa(item.Status), q)) && !(i >= first && rows[i-first].matches(q)) {
				continue
			}
			indices = append(indices, i)
		}
		if slow.Get() {
			slices.SortStableFunc(indices, func(i, j int) int {
				if results[i].Skipped != results[j].Skipped {
					if results[i].Skipped {
						return 1
					}
					return -1
				}
				return cmp.Compare(results[j].DurationMillis, results[i].DurationMillis)
			})
		}
		return indices
	}, slices.Equal[[]int])
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
		uikit.SearchField(query, locales.RunnerSearchResults(), locales.RunnerSearchResults(), false).Style(style.Grow(1), style.MinWidth(0))
		uikit.Meta(func() string { return fmt.Sprintf("%d / %d", len(items.Get()), len(results)) })
		uikit.Checkbox(failed, locales.RunnerOnlyFailed())
		uikit.Checkbox(slow, locales.ReportSlowFirst())
	})
	picked := ui.NewSignal(1)
	ui.WatchFunc(items.Get, func(indices, _ []int) {
		if len(indices) == 0 {
			picked.Set(0)
		} else {
			picked.Set(indices[0] + 1)
		}
	}, slices.Equal[[]int])
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel), style.Overflow(style.Clip)).Children(func() {
		ui.Column().Style(style.Grow(2), style.Basis(0), style.MinWidth(0)).Children(func() {
			line := func() ui.Element {
				return ui.Row().Style(style.Height(uikit.HeightTabs), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.BorderWidth(0, 0, uikit.HairlineWidth, 0), style.BorderColor(uikit.P.Border))
			}
			line().Children(func() {
				uikit.Label(locales.RequestName()).Style(style.Grow(1))
				uikit.Label(locales.Status()).Style(style.Width(uikit.WidthNumber))
				uikit.Label(locales.Duration()).Style(style.Width(uikit.WidthFieldWide))
			})
			ui.Show(func() bool { return len(items.Get()) == 0 }, func() { uikit.Hint(locales.NoMatches()).Style(style.Padding(t.Space(uikit.SpaceL))) })
			uikit.DataList(items, func(i int) int { return i + 1 }, func(i int, _ ui.ListRow) {
				item := results[i]
				line().Children(func() {
					name := locales.IterationName(item.Iteration, item.Name)
					uikit.Tip(uikit.Body(name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)), name)
					status, ink := reportOutcome(item)
					uikit.Small(status).Style(style.Width(uikit.WidthNumber), style.TextColor(ink))
					ui.Row().Style(style.Width(uikit.WidthFieldWide), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Row().Style(style.Width(uikit.WidthNarrow), style.Height(t.Space(uikit.SpaceS)), style.Background(uikit.P.Muted), style.Radius(uikit.RadiusInner), style.Overflow(style.Clip)).Children(func() {
							if peak > 0 && !item.Skipped {
								ui.Box().Style(style.Height(style.Fill), style.Width(style.Percent(100*float32(item.DurationMillis)/float32(peak))), style.Background(ink))
							}
						})
						uikit.Meta(reportTime(item.DurationMillis))
					})
				})
			}).Select(picked).Label(locales.RunReport()).Style(style.Grow(1), style.MinHeight(0))
		})
		ui.Divider()
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
			ui.DynamicOn(picked.Get, func(key int) {
				if key == 0 {
					return
				}
				i := key - 1
				item := results[i]
				ui.ScrollView().ScrollbarStyle(uikit.OverlayScrollbar(t)).Style(style.Grow(1), style.Padding(t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(item.Collection)
					uikit.Heading(locales.IterationName(item.Iteration, item.Name))
					status, ink := reportOutcome(item)
					uikit.BodyStrong(status + " · " + locales.ClientElapsedTime(reportTime(item.DurationMillis))).Style(style.TextColor(ink))
					if i < first {
						uikit.Hint(locales.ReportNoDetails())
						return
					}
					row := rows[i-first]
					uikit.Body(row.summary).Selectable()
					if len(row.tests) > 0 {
						overviewSection(t, locales.Checks())
					}
					for _, test := range row.tests {
						testResultRow(test, a.openTestDiff)
					}
					if len(row.console) > 0 {
						overviewSection(t, locales.Console())
					}
					for _, entry := range row.console {
						uikit.Body(entry.Phase + " · " + entry.Kind + " · " + entry.Text).Selectable()
					}
					if row.recordID != 0 {
						uikit.SecondaryButton(locales.InspectRetainedRun()).OnClick(act(func() { a.inspectRunnerRow(row) }))
					}
				})
			})
		})
	})
}
