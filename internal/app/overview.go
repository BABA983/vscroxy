package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// overviewScope chooses what the overview summarizes.
type overviewScope int

const (
	overviewWholeSession overviewScope = iota
	overviewFiltered
	overviewChosen
)

// overviewCount is one app, domain or status row.
type overviewCount struct {
	name  string
	count int
	bytes int64
}

// overviewStats is everything the dashboard and its report show. Status
// classes 1xx to 5xx take indexes 0 to 4; an exchange without a response is
// counted last, so a failed request is never hidden in a status class.
type overviewStats struct {
	captures   int
	reqBytes   int64
	resBytes   int64
	apps       []overviewCount
	domains    []overviewCount
	statuses   [6]int
	errors     int
	incomplete int
	slowest    []overviewRequest
	points     []capturePoint
	failures   [5]overviewFailure
	start      time.Time
	step       time.Duration
	buckets    []overviewBucket
	window     overviewWindow
}

type overviewRequest struct {
	id, index, millis int
	label             string
	at                time.Time
}

type overviewFailure struct {
	count  int
	latest overviewRequest
}

type overviewBucket struct {
	total, failed, incomplete int
	bytes                     int64
}

func (b overviewBucket) value(metric int) int64 {
	return [...]int64{int64(b.total), b.bytes, int64(b.failed), int64(b.incomplete)}[metric]
}

type overviewWindow struct{ from, until time.Time }

// Each open overview owns its filters. Pointer gestures belong only to the mounted plot.
type overviewState struct {
	metric, order, start int
	window               overviewWindow
	box                  scatterBox
}

type timelineSelection struct {
	metric       *ui.Signal[int]
	window       *ui.Signal[overviewWindow]
	dragging     *ui.Signal[bool]
	box          *ui.Signal[scatterBox]
	order, start *ui.Signal[int]
}

func (s *overviewState) bind() timelineSelection {
	return timelineSelection{
		metric: bindField(&s.metric), window: bindField(&s.window), dragging: ui.NewSignal(false),
		box: bindField(&s.box), order: bindField(&s.order), start: bindField(&s.start),
	}
}

func (s timelineSelection) selectBox(box scatterBox) {
	s.start.Set(0)
	s.box.Set(box)
}

func (s timelineSelection) clearFilters() {
	s.selectBox(scatterBox{})
	s.window.Set(overviewWindow{})
}

func (s overviewStats) interval(a, b int) overviewWindow {
	return overviewWindow{s.start.Add(time.Duration(min(a, b)) * s.step), s.start.Add(time.Duration(max(a, b)+1) * s.step)}
}

func (w overviewWindow) label() string {
	format := "15:04:05"
	if w.from.Local().YearDay() != w.until.Local().YearDay() || w.until.Sub(w.from) >= 24*time.Hour {
		format = "01-02 15:04:05"
	}
	return w.from.Local().Format(format) + " – " + w.until.Local().Format(format)
}

func buildOverview(flows []flow) overviewStats {
	return overviewRowsAt(len(flows), func(i int) flow { return flows[i] }, overviewWindow{})
}

func overviewRowsAt(n int, at func(int) flow, window overviewWindow) overviewStats {
	apps := map[string]*overviewCount{}
	domains := map[string]*overviewCount{}
	s := overviewStats{window: window}
	type event struct {
		at                 time.Time
		failed, incomplete bool
		bytes              int
	}
	events := make([]event, 0, n)
	var end time.Time
	for i := range n {
		f := at(i)
		if !window.from.IsZero() && (f.at.Before(window.from) || !f.at.Before(window.until)) {
			continue
		}
		s.captures++
		requestBytes := f.reqWire
		if requestBytes == 0 {
			requestBytes = len(f.reqBody)
		}
		s.reqBytes += int64(requestBytes)
		s.resBytes += int64(f.bytes)
		app := apps[f.process]
		if app == nil {
			app = &overviewCount{name: f.process}
			apps[f.process] = app
		}
		app.count++
		domain := domains[f.host]
		if domain == nil {
			domain = &overviewCount{name: f.host}
			domains[f.host] = domain
		}
		domain.count++
		domain.bytes += int64(f.bytes)
		switch {
		case f.conn.error == "" && f.status >= 100 && f.status < 600:
			s.statuses[f.status/100-1]++
		default:
			s.statuses[5]++
		}
		incomplete := f.reqError != "" || f.resError != ""
		if incomplete {
			s.incomplete++
		}
		// Count one primary cause per exchange, even when a failed connection
		// also produced a proxy status or interrupted the response body.
		cause := -1
		switch {
		case f.conn.error != "":
			cause = 0
		case f.status >= 500:
			cause = 2
		case f.status >= 400:
			cause = 1
		case f.failed():
			cause = 3
		case f.reqError != "" || f.resError != "":
			cause = 4
		}
		request := func() overviewRequest {
			return overviewRequest{f.id, i, f.millis, strings.TrimSpace(f.method + " " + f.host + f.sourcePath()), f.at}
		}
		if cause >= 0 {
			s.errors++
			group := &s.failures[cause]
			group.count++
			if !f.at.Before(group.latest.at) {
				group.latest = request()
			}
		}
		if f.millis > 0 || f.status > 0 || cause >= 0 {
			s.points = append(s.points, capturePoint{id: f.id, index: i, millis: f.millis, bytes: f.bytes, failed: cause >= 0, path: f.sourcePath(), status: f.status})
			pos := 0
			for pos < len(s.slowest) && s.slowest[pos].millis >= f.millis {
				pos++
			}
			if pos < 5 {
				s.slowest = slices.Insert(s.slowest, pos, request())
				s.slowest = s.slowest[:min(5, len(s.slowest))]
			}
		}
		if !f.at.IsZero() {
			events = append(events, event{f.at, cause >= 0, incomplete, f.bytes})
			if s.start.IsZero() || f.at.Before(s.start) {
				s.start = f.at
			}
			if f.at.After(end) {
				end = f.at
			}
		}
	}
	if len(events) > 0 {
		s.start = s.start.Truncate(time.Second)
		span := end.Sub(s.start)
		s.step = (span/time.Second/24 + 1) * time.Second
		s.buckets = make([]overviewBucket, 1+span/s.step)
		for _, e := range events {
			b := &s.buckets[e.at.Sub(s.start)/s.step]
			b.total++
			b.bytes += int64(e.bytes)
			if e.incomplete {
				b.incomplete++
			}
			if e.failed {
				b.failed++
			}
		}
	}
	s.apps = overviewRows(apps, false)
	s.domains = overviewRows(domains, true)
	return s
}

func overviewRows(rows map[string]*overviewCount, byBytes bool) []overviewCount {
	out := make([]overviewCount, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	slices.SortStableFunc(out, func(a, b overviewCount) int {
		if byBytes && a.bytes != b.bytes {
			return cmp.Compare(b.bytes, a.bytes)
		}
		if a.count != b.count {
			return b.count - a.count
		}
		if a.name == "" {
			return 1
		}
		if b.name == "" {
			return -1
		}
		return strings.Compare(a.name, b.name)
	})
	return out
}

// overviewCache is the last built dashboard. A repaint reuses it until the
// scope, the flow list, the selection size or the newest flow changes; while
// capture is running it is rebuilt at most every 250 ms, since a response can
// complete on any older row without changing the list's length.
type overviewCache struct {
	valid  bool
	key    string
	at     time.Time
	builds int
	stats  overviewStats
}

func (a *app) overviewKey() string {
	key := fmt.Sprintf("%d:%d", a.overviewScope, len(a.flows))
	if a.overviewScope == overviewFiltered {
		key += fmt.Sprintf(":%d:%q:%s", len(a.visible), a.query, a.conditionsKey())
	}
	if a.overviewScope == overviewChosen {
		// An order-independent sum of the chosen IDs catches a swap that
		// keeps the selection's size, without sorting it on every tick.
		var selection uint64
		for _, id := range a.chosen.Keys() {
			selection += uint64(id) * 0x9E3779B97F4A7C15
		}
		key += fmt.Sprintf(":%d", selection)
	}
	if n := len(a.flows); n > 0 {
		last := a.flows[n-1]
		key += fmt.Sprintf(":%d:%d:%d", last.id, last.bytes, last.status)
	}
	return key
}

func (a *app) cachedOverview() overviewStats {
	c := &a.overviewCache
	key, now := a.overviewKey(), time.Now()
	capturing := a.srv != nil && a.srv.Running()
	if c.valid && c.key == key && (!capturing || now.Sub(c.at) < 250*time.Millisecond) {
		return c.stats
	}
	c.stats = a.liveOverview(overviewWindow{})
	c.key, c.at, c.valid = key, now, true
	c.builds++
	return c.stats
}

func (a *app) liveOverview(window overviewWindow) overviewStats {
	if a.overviewScope == overviewFiltered {
		return overviewRowsAt(len(a.visible), func(i int) flow { return a.flows[a.visible[i]] }, window)
	}
	rows := a.flows
	if a.overviewScope == overviewChosen {
		rows = a.selectedFlows()
	}
	return overviewRowsAt(len(rows), func(i int) flow { return rows[i] }, window)
}

func (a *app) openOverview() {
	a.overviewCache.valid = false
	a.openPageTab(pageOverview, tabOpen{})
	a.sidebarChoice = "overview"
}

func (a *app) overviewView(t *ui.Theme) {
	selection := a.overviewState.bind()
	// Don't replace the pointer target or move bucket boundaries mid-drag.
	var displayed string
	ui.DynamicOn(derive(func() string {
		if selection.dragging.Get() {
			return displayed
		}
		return a.overviewKey()
	}).Get,

		func(key string) {
			displayed = key
			c := ui.Current()
			all := a.cachedOverview()
			ui.DynamicOn(selection.window.Get, func(w overviewWindow) {
				stats := all
				if !w.from.IsZero() {
					stats = a.liveOverview(w)
				}
				ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
					ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.MinHeight(uikit.HeightControl), style.Align(style.Center), style.Wrap(true)).Children(func() {
						uikit.Heading(locales.Overview()).Style(style.NoWrap(true))
						scope := ui.NewSignal(int(a.overviewScope))
						ui.Watch(scope.Get, func(v, _ int) {
							if next := overviewScope(v); next != a.overviewScope {
								a.overviewScope = next
								selection.clearFilters()
								changed()
							}
						})
						uikit.Segmented(scope, locales.Session(), locales.Filtered(), locales.Selection())
						ui.Spacer()
						disabled := stats.captures == 0
						uikit.SecondaryButton(locales.CopyReport()).Disabled(disabled).OnClick(act(func() {
							c.Clipboard().SetText(a.overviewReport(stats))
							a.done(locales.CopiedReport())
						}))
						uikit.SecondaryButton(locales.ExportMarkdownReport()).Disabled(disabled).OnClick(act(func() {
							a.exportOverviewReport(stats)
						}))
					})
					ui.Divider()
					if all.captures == 0 && a.overviewScope != overviewWholeSession {
						message := locales.NoMatchingRequests()
						if a.overviewScope == overviewChosen {
							message = locales.SelectCapturedRequestsFirst()
						}
						uikit.Hint(message).Style(style.Padding(t.Space(uikit.SpaceXL)))
						return
					}
					overviewBody(t, all, stats, selection, a.overviewScopeLine(all.captures), func(row overviewRequest) {
						a.inspectCapture(row.id)
						// Live mounts a new table that initially follows the newest request.
						c.Post(func() {
							view := a.views.activeView()
							if a.page == pageLive && a.pickedID == row.id && view != nil && view.rows != nil && view.rows.Valid() {
								view.rows.ScrollTo(view.traffic.position(a.visible, a.picked), style.Center)
							}
						})
					})
				})
			})
		})
}

func overviewBody(t *ui.Theme, all, stats overviewStats, selection timelineSelection, scope string, inspect func(overviewRequest)) {
	p := uikit.Colors(t)
	if all.captures == 0 {
		uikit.Hint(locales.OverviewEmpty()).Style(style.Padding(t.Space(uikit.SpaceXL)))
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		if !stats.window.from.IsZero() {
			scope += "   /   " + stats.window.label() + " · " + locales.ExchangesCount(stats.captures)
		}
		ui.Row().Style(style.Align(style.Center), style.MinHeight(uikit.HeightControl), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Meta(scope).Style(style.FontFeatures("tnum"), style.MinWidth(0), style.SingleLine(true))
			ui.Show(func() bool { return selection.box.Get().active || !stats.window.from.IsZero() }, func() {
				uikit.CompactButton(locales.ClearFilters()).OnClick(selection.clearFilters)
			})
		})
		labels := []string{locales.Captures(), locales.ResponseBytesLabel(), locales.Errors(), locales.IncompleteBodiesLabel()}
		values := []string{fmt.Sprint(stats.captures), fmt.Sprint(stats.resBytes), fmt.Sprint(stats.errors), fmt.Sprint(stats.incomplete)}
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceS)), style.Wrap(true)).Children(func() {
			for i, label := range labels {
				card := ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceHair)), style.Grow(1), style.Basis(uikit.WidthPicker), style.Radius(uikit.RadiusControl))
				if len(all.buckets) > 0 {
					card.Focusable().Role(ui.RoleButton).Label(label+" · "+values[i]).OnClick(func() { selection.metric.Set(i) }).Style(
						style.Cursor(style.CursorPointer), style.BorderWidth(0, 0, 2*uikit.HairlineWidth, 0), style.BorderColor(p.Border),
						style.When(func() bool { return selection.metric.Get() == i }, style.Background(p.Muted), style.BorderColor(p.Primary)))
				}
				card.Children(func() {
					uikit.Meta(label)
					uikit.Heading(values[i]).Style(style.FontFeatures("tnum"))
				})
			}
		})
		pair := func(left, right func()) {
			ui.Row().Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceL)), style.Wrap(true)).Children(func() {
				chartPanel(t).Children(left)
				chartPanel(t).Children(right)
			})
		}
		ui.DynamicOn(selection.metric.Get, func(metric int) {
			overviewTraffic(t, all, selection, labels[metric], metric)
		})
		if stats.captures == 0 {
			uikit.Hint(locales.NoMatchingRequests())
			return
		}
		if len(stats.points) > 0 {
			captureScatter(t, stats.points, selection, inspect)
		}
		overviewDiagnostics(t, stats, inspect)
		pair(func() {
			overviewStatuses(t, stats)
		}, func() {
			uikit.BodyStrong(locales.Bandwidth())
			overviewBandwidth(t, stats)
		})
		pair(func() {
			uikit.BodyStrong(locales.TopDomains())
			overviewBars(t, stats.domains, 8, true, true, p.Socket)
		}, func() {
			uikit.BodyStrong(locales.TopApps())
			overviewBars(t, stats.apps, 8, false, false, p.Primary)
		})
	})
}

func failureLabels() [5]string {
	return [5]string{locales.OverviewConnection(), "HTTP 4xx", "HTTP 5xx", "gRPC", locales.IncompleteBodiesLabel()}
}

func overviewTraffic(t *ui.Theme, stats overviewStats, selection timelineSelection, label string, metric int) {
	window := selection.window
	p := uikit.Colors(t)
	ink := p.Socket
	if metric >= 2 {
		ink = p.Danger
	}
	var peak int64
	for _, b := range stats.buckets {
		peak = max(peak, b.value(metric))
	}
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.BodyStrong(locales.OverviewTraffic() + " · " + label)
			if len(stats.buckets) > 0 {
				uikit.Meta(stats.step.String())
				ui.Spacer()
				uikit.Meta(locales.TimelinePeak() + " · " + fmt.Sprint(peak)).Style(style.TextColor(ink))
				if metric == 0 {
					uikit.Meta(locales.OverviewTrafficKey()).Style(style.TextColor(p.Danger))
				}
			}
		})
		if len(stats.buckets) == 0 {
			uikit.Hint(locales.OverviewNoTimes())
			return
		}
		format := "15:04:05"
		if stats.step >= time.Hour {
			format = "01-02 15:04"
		}
		n := len(stats.buckets)
		xs, ys := make([]float32, n+2), make([]float32, n+2)
		for i, b := range stats.buckets {
			xs[i+1], ys[i+1] = (float32(i)+.5)/float32(n), float32(b.value(metric))/float32(max(1, peak))
		}
		xs[n+1], ys[0], ys[n+1] = 1, ys[1], ys[n]
		var plot ui.Element
		ui.Row().Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
			if peak > 0 {
				chartScale(fmt.Sprint(peak), fmt.Sprintf("%g", float64(peak)/2), "0")
			}
			plot = ui.Box().Style(style.Height(4*uikit.HeightRow), style.Grow(1), style.Cursor(style.CursorResizeEW))
		})
		bucket := func(x float32) int { return min(n-1, max(0, int(x*float32(n)/plot.Bounds().W))) }
		hot := ui.NewSignal(-1)
		preview := ui.NewSignal(window.Peek())
		anchor := -1
		ui.Effect(func() { hot.Get(); preview.Get(); plot.Repaint() })
		plot.OnPointerMove(func(x, _ float32) { hot.Set(bucket(x)) }).OnHover(func(in bool) {
			if !in {
				hot.Set(-1)
			}
		}).OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerCancel {
				anchor = -1
				selection.dragging.Set(false)
				preview.Set(window.Peek())
				return
			}
			if e.Button != 0 {
				return
			}
			i := bucket(e.X)
			if e.Kind == ui.PointerPress {
				anchor = i
				selection.dragging.Set(true)
			}
			if anchor < 0 {
				return
			}
			hot.Set(-1)
			preview.Set(stats.interval(anchor, i))
			if e.Kind == ui.PointerRelease {
				anchor = -1
				selection.start.Set(0)
				window.Set(preview.Peek())
				selection.dragging.Set(false)
			}
		}).Draw(func(paint *ui.Painter, r ui.Rect) {
			r.Y += uikit.DotSize
			r.H -= 2 * uikit.DotSize
			for i := range 5 {
				y := r.Y + r.H*float32(i)/4
				paint.Line(r.X, y, r.X+r.W, y, uikit.HairlineWidth, p.Border)
			}
			// The area fades to its baseline and the failure bars let the line
			// show through: the chart's own opacities.
			paint.FillPathGradient(chart.Area(r, xs, nil, ys, chart.CurveMonotone), ui.LinearGradient{From: ink.Alpha(.35), To: ink.Alpha(.03), Angle: 180})
			paint.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2*uikit.HairlineWidth, ink)
			width := r.W / float32(n)
			for i, b := range stats.buckets {
				x := chart.X(r, xs[i+1])
				y := chart.Y(r, ys[i+1])
				if metric == 0 && b.failed > 0 {
					h := r.H * float32(b.failed) / float32(peak)
					w := min(width*.55, float32(uikit.HeightControl))
					paint.Fill(ui.Rect{X: x - w/2, Y: r.Y + r.H - h, W: w, H: h}, p.Danger.Alpha(.85), uikit.RadiusInner)
				}
				d := float32(uikit.DotSize)
				if hot.Peek() == i {
					paint.Line(x, r.Y, x, r.Y+r.H, uikit.HairlineWidth, p.Primary)
					d *= 1.6
				}
				paint.Fill(ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}, ink, d/2)
			}
			if w := preview.Peek(); !w.from.IsZero() {
				x := func(at time.Time) float32 {
					return r.X + max(0, min(r.W, width*float32(at.Sub(stats.start))/float32(stats.step)))
				}
				l, h := x(w.from), x(w.until)
				paint.Fill(ui.Rect{X: l, Y: r.Y, W: h - l, H: r.H}, uikit.WashBrush, 0)
				for _, edge := range []float32{l, h} {
					paint.Line(edge, r.Y, edge, r.Y+r.H, 2*uikit.HairlineWidth, p.Primary)
				}
			}
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS)), style.Height(uikit.HeightControl)).Children(func() {
			uikit.Meta(stats.start.Local().Format(format))
			uikit.Small(func() string {
				if i := hot.Get(); i >= 0 {
					b := stats.buckets[i]
					if metric != 0 {
						return stats.interval(i, i).from.Local().Format(format) + " · " + label + "  " + fmt.Sprint(b.value(metric))
					}
					return locales.OverviewBucketLabel(stats.interval(i, i).from.Local().Format(format), locales.ExchangesCount(b.total), locales.ErrorsCount(b.failed))
				}
				if w := preview.Get(); !w.from.IsZero() {
					return w.label()
				}
				return locales.TimelineHint()
			}).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextAlign(style.Center))
			uikit.Meta(stats.interval(0, n-1).until.Local().Format(format))
			if !window.Peek().from.IsZero() {
				uikit.CompactButton(locales.Reset()).OnClick(func() {
					selection.start.Set(0)
					window.Set(overviewWindow{})
				})
			}
		})
	})
}

func overviewDiagnostics(t *ui.Theme, stats overviewStats, inspect func(overviewRequest)) {
	ui.Row().Style(style.Align(style.Stretch), style.Gap(t.Space(uikit.SpaceL)), style.Wrap(true)).Children(func() {
		panel := func(title string, rows func()) {
			chartPanel(t).Children(func() {
				uikit.BodyStrong(title)
				rows()
			})
		}
		panel(locales.SlowestRequests(), func() {
			if len(stats.slowest) == 0 {
				uikit.Hint(locales.OverviewNoDurations())
			}
			for _, row := range stats.slowest {
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.CompactButton(locales.InspectNumbered(row.id)).OnClick(act(func() { inspect(row) }))
					uikit.Tip(uikit.Body(row.label).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…")), row.label)
					uikit.BodyStrong(locales.Millis(row.millis)).Style(style.NoShrink(true), style.FontFeatures("tnum"))
				})
			}
		})
		panel(locales.OverviewFailures(), func() {
			if stats.errors == 0 {
				uikit.Hint(locales.OverviewNoFailures())
			}
			labels := failureLabels()
			for i, group := range stats.failures {
				if group.count == 0 {
					continue
				}
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
					uikit.Body(labels[i]).Style(style.Width(uikit.WidthNarrow))
					ui.Row().Style(style.Grow(1), style.Height(uikit.DotSize), style.Radius(uikit.RadiusInner), style.Background(uikit.P.Muted), style.Overflow(style.Clip)).Children(func() {
						ui.Box().Style(style.Height(style.Fill), style.Width(style.Percent(100*float32(group.count)/float32(stats.errors))), style.Background(uikit.P.Danger))
					})
					uikit.BodyStrong(fmt.Sprint(group.count)).Style(style.FontFeatures("tnum"))
					uikit.Tip(uikit.CompactButton(locales.InspectNumbered(group.latest.id)), group.latest.label).OnClick(act(func() { inspect(group.latest) }))
				})
			}
		})
	})
}

// overviewBars lists the busiest rows with a share bar; zero counts draw
// nothing, so a quiet session does not show empty tracks.
func overviewBars(t *ui.Theme, rows []overviewCount, limit int, withBytes, byBytes bool, color style.Color) {
	if len(rows) == 0 {
		uikit.Hint(locales.None())
		return
	}
	var total int64
	for _, row := range rows {
		if byBytes {
			total += row.bytes
			continue
		}
		total += int64(row.count)
	}
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		for _, row := range rows[:min(limit, len(rows))] {
			name := row.name
			if name == "" {
				name = locales.UnknownApp()
			}
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Body(name).Style(style.SingleLine(true), style.Grow(1))
					uikit.Meta(fmt.Sprint(row.count)).Style(style.FontFeatures("tnum"))
					if withBytes {
						uikit.Meta(uikit.ByteSize(int(row.bytes))).Style(style.FontFeatures("tnum"), style.Width(uikit.WidthNumber))
					}
					share := float64(row.count)
					if byBytes {
						share = float64(row.bytes)
					}
					uikit.Meta(fmt.Sprintf("%.0f%%", 100*share/float64(max(1, total)))).Style(style.FontFeatures("tnum"), style.Width(uikit.HeightBar))
				})
				if total > 0 {
					share := float32(row.count)
					if byBytes {
						share = float32(row.bytes)
					}
					if share > 0 {
						ui.Row().Style(style.Height(4), style.Radius(uikit.RadiusRound), style.Background(uikit.P.Muted)).Children(func() {
							ui.Box().Style(style.Grow(share), style.Height(4), style.Radius(uikit.RadiusRound), style.Background(color))
							ui.Box().Style(style.Grow(float32(total)-share), style.Height(4))
						})
					}
				}
			})
		}
	})
}

func overviewStatuses(t *ui.Theme, stats overviewStats) {
	p := uikit.Colors(t)
	colors := [...]style.Color{p.MethodPatch, p.Success, p.Info, p.Warning, p.Danger, p.MutedForeground}
	var parts []chartPart
	for i, count := range stats.statuses {
		if count > 0 {
			label := fmt.Sprintf("%dxx", i+1)
			if i == 5 {
				label = locales.NoResponse()
			}
			parts = append(parts, chartPart{label, count, colors[i]})
		}
	}
	uikit.BodyStrong(locales.StatusCodes())
	distributionRing(t, locales.StatusCodes(), parts, uikit.WidthNarrow)
}

func overviewBandwidth(t *ui.Theme, stats overviewStats) {
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Body(locales.RequestBytes(int(stats.reqBytes))).Style(style.FontFeatures("tnum"))
		uikit.Body(locales.ResponseBytes(int(stats.resBytes))).Style(style.FontFeatures("tnum"))
		uikit.Body(locales.TotalBytes(int(stats.reqBytes+stats.resBytes))).Style(style.FontFeatures("tnum"), style.FontWeight(500))
	})
}

func (a *app) overviewScopeLine(captures int) string {
	if a.overviewScope == overviewFiltered {
		return locales.OverviewFiltered(captures)
	}
	if a.overviewScope == overviewChosen {
		return locales.OverviewScopeSelection(captures)
	}
	return locales.OverviewScopeSession(captures)
}

// overviewReport is the dashboard as a Markdown document.
func (a *app) overviewReport(stats overviewStats) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# %s\n\n", locales.Overview())
	fmt.Fprintf(&out, "- %s\n", locales.OverviewReportScope(a.overviewScopeLine(stats.captures)))
	if !stats.window.from.IsZero() {
		fmt.Fprintf(&out, "- %s: %s\n", locales.OverviewTraffic(), stats.window.label())
	}
	fmt.Fprintf(&out, "- %s\n\n", locales.OverviewReportGenerated(time.Now().UTC().Format("2006-01-02 15:04:05 UTC")))
	// Only local row numbers and timings belong in the shareable summary.
	fmt.Fprintf(&out, "## %s\n\n", locales.SlowestRequests())
	if len(stats.slowest) == 0 {
		fmt.Fprintln(&out, locales.OverviewNoDurations())
	}
	for _, row := range stats.slowest {
		fmt.Fprintf(&out, "- #%d · %s\n", row.id, locales.Millis(row.millis))
	}
	fmt.Fprintf(&out, "\n## %s\n\n", locales.OverviewFailures())
	if stats.errors == 0 {
		fmt.Fprintln(&out, locales.OverviewNoFailures())
	}
	labels := failureLabels()
	for i, group := range stats.failures {
		if group.count > 0 {
			fmt.Fprintf(&out, "- %s: %d · #%d\n", labels[i], group.count, group.latest.id)
		}
	}
	fmt.Fprintln(&out)
	fmt.Fprintf(&out, "## %s\n\n| %s | %s |\n| --- | ---: |\n", locales.TopApps(), locales.ColumnApp(), locales.ColumnCaptures())
	for _, row := range stats.apps[:min(10, len(stats.apps))] {
		fmt.Fprintf(&out, "| %s | %d |\n", overviewCell(row.name, locales.UnknownApp()), row.count)
	}
	fmt.Fprintf(&out, "\n## %s\n\n| %s | %s | %s |\n| --- | ---: | ---: |\n", locales.TopDomains(), locales.ColumnDomain(), locales.ColumnCaptures(), locales.ColumnBytes())
	for _, row := range stats.domains[:min(10, len(stats.domains))] {
		fmt.Fprintf(&out, "| %s | %d | %d |\n", overviewCell(row.name, "—"), row.count, row.bytes)
	}
	fmt.Fprintf(&out, "\n## %s\n\n| %s | %s |\n| --- | ---: |\n", locales.StatusCodes(), locales.ColumnStatus(), locales.ColumnCaptures())
	for i, count := range stats.statuses {
		if count == 0 {
			continue
		}
		label := fmt.Sprintf("%dxx", i+1)
		if i == 5 {
			label = locales.NoResponse()
		}
		fmt.Fprintf(&out, "| %s | %d |\n", overviewCell(label, ""), count)
	}
	fmt.Fprintf(&out, "\n## %s\n\n| %s | %s |\n| --- | ---: |\n", locales.Bandwidth(), locales.ColumnDirection(), locales.ColumnBytes())
	fmt.Fprintf(&out, "| %s | %d |\n", locales.DirectionRequests(), stats.reqBytes)
	fmt.Fprintf(&out, "| %s | %d |\n", locales.DirectionResponses(), stats.resBytes)
	fmt.Fprintf(&out, "| %s | %d |\n", locales.DirectionTotal(), stats.reqBytes+stats.resBytes)
	return out.String()
}

// markdownCell keeps a table intact when a name contains a pipe or a newline.
func overviewCell(value, fallback string) string {
	if value == "" {
		value = fallback
	}
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func (a *app) exportOverviewReport(stats overviewStats) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       locales.ExportMarkdownReport(),
		DefaultPath: brand.Name + "-overview.md",
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := store.WriteFile(path, []byte(a.overviewReport(stats))); err != nil {
		a.fail(locales.ExportMarkdownReport(), err)
		return
	}
	a.done(locales.ExportedMarkdownReport())
}
