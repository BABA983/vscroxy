package app

import (
	"fmt"
	"slices"

	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// A missing key means the run didn't include the request. A skipped attempt
// is present but doesn't contribute to the failure rate.
func failureColumn(items []runner.Attempt) map[string]reportCounts {
	cells := make(map[string]reportCounts)
	for _, item := range items {
		key := trendKey(item)
		c := cells[key]
		switch {
		case item.Skipped:
			c.skipped++
		case item.Failed:
			c.failed++
		default:
			c.passed++
		}
		cells[key] = c
	}
	return cells
}

const heatPage = 8

type failureGrid struct {
	columns          []map[string]reportCounts
	rows             []string
	rowPage, colPage *ui.Signal[int]
}

func newFailureGrid(history []pastRun, columns []int, ids []string, current int) failureGrid {
	g := failureGrid{rows: slices.Clone(ids), rowPage: ui.NewSignal(0), colPage: ui.NewSignal(slices.Index(columns, current) / heatPage)}
	failures := map[string]int{}
	for _, index := range columns {
		col := failureColumn(history[index].report.Results)
		g.columns = append(g.columns, col)
		for id, c := range col {
			if c.failed > 0 {
				failures[id]++
			}
		}
	}
	slices.SortStableFunc(g.rows, func(a, b string) int { return failures[b] - failures[a] })
	return g
}

func heatPager(title string, page *ui.Signal[int], total int) {
	if total <= heatPage {
		return
	}
	last := (total - 1) / heatPage
	i := page.Peek()
	uikit.Meta(fmt.Sprintf("%s %d/%d", title, i+1, last+1))
	back, next := title+" · "+locales.GoBack(), title+" · "+locales.GoForward()
	uikit.RowIconButton(back, back, lucide.ChevronLeft()).Disabled(i == 0).OnClick(func() { page.Set(i - 1) })
	uikit.RowIconButton(next, next, statusMoreIcon).Disabled(i == last).OnClick(func() { page.Set(i + 1) })
}

func (g failureGrid) view(runs []trendRun, labels map[string]string, request, baseline *ui.Signal[string], hot *ui.Signal[int], current string) {
	if len(g.rows) == 0 {
		return
	}
	ui.DynamicOn(func() [2]int { return [2]int{g.rowPage.Get(), g.colPage.Get()} }, func(page [2]int) {
		first, start := page[0]*heatPage, page[1]*heatPage
		end := min(len(runs), start+heatPage)
		ui.Column().Style(style.Gap(uikit.SpaceS)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(uikit.SpaceM)).Children(func() {
				uikit.BodyStrong(locales.FailureHeatmap())
				uikit.Meta(locales.HeatHint())
				ui.Spacer()
				heatPager(locales.Request(), g.rowPage, len(g.rows))
				heatPager(locales.Runs(), g.colPage, len(runs))
			})
			// A cell's opacity is its value, the share of requests that failed,
			// so it is written here and is not one of the kit's washes.
			row := func(id string) {
				ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceS)).Children(func() {
					name := labels[id]
					if id == "" {
						name = locales.RequestName()
					}
					uikit.Tip(uikit.Small(name).Style(style.Width(style.Percent(22)), style.SingleLine(true)), name)
					for i := start; i < end; i++ {
						run := runs[i]
						box := ui.Column().Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Justify(style.Center))
						if id == "" {
							stamp := run.stamp
							if run.key == current {
								stamp = locales.Current()
							} else if run.key == baseline.Peek() {
								stamp = locales.Baseline()
							}
							uikit.Tip(box, run.label).Children(func() { uikit.Meta(stamp).Style(style.SingleLine(true)) })
							continue
						}
						c := g.columns[i][id]
						sent := c.failed + c.passed
						text, desc, fill := "—", locales.HeatAbsent(), uikit.P.Muted
						if sent > 0 {
							text = fmt.Sprintf("%d/%d", c.failed, sent)
							desc = locales.ErrorsCount(c.failed) + " · " + locales.RequestsCount(sent)
							fill = style.Palette.Success.Alpha(.18)
							if c.failed > 0 {
								fill = style.Palette.Danger.Alpha(.22 + .38*float32(c.failed)/float32(sent))
							}
						} else if c.skipped > 0 {
							text, desc, fill = "↷", locales.ReportSkipped(), style.Palette.Warning.Alpha(.2)
						}
						if c.skipped > 0 {
							desc += " · " + locales.SkippedChecks(c.skipped)
						}
						label := name + " · " + run.label + " · " + desc
						box.Label(label).Style(style.Height(uikit.HeightControl), style.Radius(uikit.RadiusInner), style.Background(fill), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(fill.Alpha(0)), style.When(func() bool {
							return hot.Get() == i || request.Peek() == id && (run.key == current || run.key == baseline.Peek())
						}, style.BorderColor(uikit.P.Primary)))
						if sent > 0 {
							box.Focusable().Role(ui.RoleButton).Style(style.Cursor(style.CursorPointer)).OnHover(func(in bool) {
								if in {
									hot.Set(i)
								} else if hot.Peek() == i {
									hot.Set(-1)
								}
							}).OnClick(func() {
								if run.key != current {
									baseline.Set(run.key)
								}
								request.Set(id)
							})
						}
						uikit.Tip(box, label).Children(func() { uikit.Small(text).Style(style.FontFeatures("tnum"), style.SingleLine(true)) })
					}
				})
			}
			row("")
			for _, id := range g.rows[first:min(first+heatPage, len(g.rows))] {
				row(id)
			}
		})
	})
}
