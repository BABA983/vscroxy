package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type capturePoint struct {
	id, index, millis, bytes int
	failed                   bool
	path                     string
	status                   int
}

// Keep the brush in log coordinates so new maxima don't change its meaning.
type scatterBox struct {
	left, right, bottom, top float32
	active                   bool
}

func (b scatterBox) contains(p ui.Point) bool {
	return !b.active || p.X >= b.left && p.X <= b.right && p.Y >= b.bottom && p.Y <= b.top
}

func scatterCoords(ms, bytes int) ui.Point {
	return ui.Point{X: float32(math.Log1p(float64(max(0, ms)))), Y: float32(math.Log1p(float64(max(0, bytes))))}
}

func captureScatter(points []capturePoint, selection timelineSelection, inspect func(overviewRequest)) {
	coords := make([]ui.Point, len(points))
	var ms, size int
	for i, v := range points {
		coords[i] = scatterCoords(v.millis, v.bytes)
		ms = max(ms, v.millis)
		size = max(size, v.bytes)
	}
	limit := scatterCoords(max(ms, 1), max(size, 1))
	hot := ui.NewSignal(-1)
	open := func(i int) {
		v := points[i]
		inspect(overviewRequest{id: v.id, index: v.index})
		changed()
	}
	ui.Row().Style(style.Wrap(true), style.Align(style.Stretch), style.Gap(uikit.SpaceL)).Children(func() {
		chartPanel().Style(style.Grow(3)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(uikit.SpaceS)).Children(func() {
				uikit.BodyStrong(locales.ScatterTitle())
				ui.Spacer()
				uikit.Meta(locales.ScatterHint())
			})
			ui.Row().Style(style.Align(style.Stretch), style.Gap(uikit.SpaceS)).Children(func() {
				ui.Column().Style(style.Align(style.End)).Children(func() { uikit.Meta(sizeName(max(size, 1))); ui.Spacer(); uikit.Meta(sizeName(0)) })
				scatterPlot(points, coords, limit, selection, hot)
			})
			ui.Row().Children(func() {
				uikit.Meta(locales.Millis(0))
				ui.Spacer()
				uikit.Small(func() string {
					if i := hot.Get(); i >= 0 {
						v := points[i]
						return fmt.Sprintf("#%d · %s · %s", v.id, locales.Millis(v.millis), sizeName(v.bytes))
					}
					return locales.OverviewTrafficKey()
				})
				ui.Spacer()
				uikit.Meta(locales.Millis(max(ms, 1)))
			})
		})
		scatterRanking(points, coords, selection, hot, open)
	})
}

func scatterPlot(points []capturePoint, coords []ui.Point, limit ui.Point, selection timelineSelection, hot *ui.Signal[int]) {
	plot := ui.Box().Style(style.Grow(1), style.Height(5*uikit.HeightRow), style.Cursor(style.CursorPointer))
	const d = uikit.DotSize
	pixel := func(v ui.Point, r ui.Rect) ui.Point {
		return ui.Point{X: r.X + d + v.X/limit.X*(r.W-2*d), Y: r.Y + d + (1-v.Y/limit.Y)*(r.H-2*d)}
	}
	local := func() ui.Rect { r := plot.Bounds(); return ui.Rect{W: r.W, H: r.H} }
	nearest := func(x, y float32) int {
		r := local()
		best, dist := -1, float32(4*d*d)
		for i, v := range coords {
			p := pixel(v, r)
			dx, dy := p.X-x, p.Y-y
			if delta := dx*dx + dy*dy; delta <= dist {
				dist, best = delta, i
			}
		}
		return best
	}
	preview := ui.NewSignal(scatterBox{})
	var anchor ui.Point
	ui.Effect(func() { hot.Get(); selection.box.Get(); preview.Get(); plot.Repaint() })
	plot.OnHover(func(in bool) {
		if !in {
			hot.Set(-1)
		}
	}).OnPointerMove(func(x, y float32) { hot.Set(nearest(x, y)) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerCancel {
			selection.dragging.Set(false)
			preview.Set(scatterBox{})
			return
		}
		if e.Button != 0 {
			return
		}
		if e.Kind == ui.PointerPress {
			anchor = ui.Point{X: e.X, Y: e.Y}
			selection.dragging.Set(true)
			hot.Set(-1)
			return
		}
		if !selection.dragging.Peek() {
			return
		}
		r := local()
		x := func(v float32) float32 { return max(0, min(1, (v-d)/(r.W-2*d))) * limit.X }
		y := func(v float32) float32 { return max(0, min(1, 1-(v-d)/(r.H-2*d))) * limit.Y }
		b := scatterBox{x(min(anchor.X, e.X)), x(max(anchor.X, e.X)), y(max(anchor.Y, e.Y)), y(min(anchor.Y, e.Y)), true}
		if e.Kind == ui.PointerMove {
			preview.Set(b)
			return
		}
		if e.Kind == ui.PointerRelease {
			selection.dragging.Set(false)
			preview.Set(scatterBox{})
			if math.Hypot(float64(anchor.X-e.X), float64(anchor.Y-e.Y)) < d {
				if i := nearest(e.X, e.Y); i >= 0 {
					// Keep coincident samples together so each can be inspected.
					v := coords[i]
					selection.selectBox(scatterBox{v.X, v.X, v.Y, v.Y, true})
				} else {
					selection.selectBox(scatterBox{})
				}
			} else {
				selection.selectBox(b)
			}
		}
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		for i := range 5 {
			x, y := r.X+d+(r.W-2*d)*float32(i)/4, r.Y+d+(r.H-2*d)*float32(i)/4
			p.Line(x, r.Y, x, r.Y+r.H, uikit.HairlineWidth, uikit.P.Border)
			p.Line(r.X, y, r.X+r.W, y, uikit.HairlineWidth, uikit.P.Border)
		}
		b := preview.Peek()
		if !b.active {
			b = selection.box.Peek()
		}
		if b.active && (b.left != b.right || b.top != b.bottom) {
			a := pixel(ui.Point{X: min(limit.X, b.left), Y: min(limit.Y, b.top)}, r)
			z := pixel(ui.Point{X: min(limit.X, b.right), Y: min(limit.Y, b.bottom)}, r)
			p.Fill(ui.Rect{X: a.X, Y: a.Y, W: z.X - a.X, H: z.Y - a.Y}, uikit.WashBrush, 0)
			p.StrokePolyline([][2]float32{{a.X, a.Y}, {z.X, a.Y}, {z.X, z.Y}, {a.X, z.Y}, {a.X, a.Y}}, uikit.HairlineWidth, uikit.P.Primary)
		}
		for i, v := range coords {
			pt := pixel(v, r)
			ink := uikit.P.Socket
			if points[i].failed {
				ink = uikit.P.Danger
			}
			// Dots overlap, so their opacity shows density; the ones outside
			// the brush fade back. Neither is one of the kit's washes.
			radius := float32(d) * .72
			opacity := float32(.78)
			if !b.contains(v) {
				opacity = .15
			}
			if hot.Peek() == i || b.active && b.contains(v) {
				radius = d
				opacity = 1
			}
			p.Fill(ui.Rect{X: pt.X - radius, Y: pt.Y - radius, W: radius * 2, H: radius * 2}, ink.Alpha(opacity), radius)
		}
	})
}

func scatterRanking(points []capturePoint, coords []ui.Point, selection timelineSelection, hot *ui.Signal[int], open func(int)) {
	chartPanel().Children(func() {
		order := selection.order.Peek()
		ui.Watch(selection.order.Get, func(next, _ int) {
			if next != order {
				order = next
				selection.start.Set(0)
			}
		})
		type ranking struct {
			box   scatterBox
			order int
		}
		ui.DynamicOn(func() ranking { return ranking{selection.box.Get(), selection.order.Get()} }, func(r ranking) {
			b := r.box
			var ids []int
			for i, v := range coords {
				if b.contains(v) {
					ids = append(ids, i)
				}
			}
			slices.SortFunc(ids, func(i, j int) int {
				size, duration := cmp.Compare(points[j].bytes, points[i].bytes), cmp.Compare(points[j].millis, points[i].millis)
				if r.order == 1 {
					return cmp.Or(duration, size, j-i)
				}
				return cmp.Or(size, duration, j-i)
			})
			const pageSize = 4
			page := selection.start
			ui.DynamicOn(page.Get, func(start int) {
				start = min(start, (len(ids)-1)/pageSize*pageSize)
				ui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(uikit.SpaceS)).Children(func() {
					uikit.Segmented(selection.order, locales.ResponseSize(), locales.Duration()).Label(locales.ScatterTitle())
					if b.active {
						uikit.Meta(fmt.Sprint(len(ids)))
						uikit.CompactButton(locales.Reset(), resetIcon).OnClick(func() { selection.selectBox(scatterBox{}) })
					}
					ui.Spacer()
					if len(ids) > pageSize {
						uikit.Meta(fmt.Sprintf("%d/%d", start/pageSize+1, (len(ids)+pageSize-1)/pageSize))
						uikit.RowIconButton(locales.GoBack(), locales.GoBack(), lucide.ChevronLeft()).Disabled(start == 0).OnClick(func() { page.Set(start - pageSize) })
						uikit.RowIconButton(locales.GoForward(), locales.GoForward(), statusMoreIcon).Disabled(start+pageSize >= len(ids)).OnClick(func() { page.Set(start + pageSize) })
					}
				})
				if len(ids) == 0 {
					uikit.Hint(locales.NoMatchingRequests())
				}
				for _, i := range ids[start:min(start+pageSize, len(ids))] {
					v := points[i]
					ink := uikit.P.Socket
					if v.failed {
						ink = uikit.P.Danger
					}
					ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM), style.When(func() bool { return hot.Get() == i }, style.Background(uikit.P.Muted))).OnHover(func(in bool) {
						if in {
							hot.Set(i)
						} else if hot.Peek() == i {
							hot.Set(-1)
						}
					}).Children(func() {
						uikit.CompactButton(locales.InspectNumbered(v.id), eyeIcon).OnClick(func() { open(i) })
						uikit.Tip(uikit.Small(v.path).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1), style.Basis(0)), v.path)
						if v.status > 0 {
							uikit.Meta(fmt.Sprint(v.status)).Style(style.TextColor(ink))
						}
						primary, secondary := sizeName(v.bytes), locales.Millis(v.millis)
						if r.order == 1 {
							primary, secondary = secondary, primary
						}
						uikit.Small(secondary)
						uikit.BodyStrong(primary).Style(style.TextColor(ink), style.Width(uikit.WidthNumber), style.TextAlign(style.End))
					})
				}
			})
		})
	})
}
