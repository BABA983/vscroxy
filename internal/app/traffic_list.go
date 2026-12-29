package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type trafficGroup int

const (
	trafficFlat trafficGroup = iota
	trafficEndpoint
	trafficDomain
	trafficApp
	trafficMinute
)

type trafficMode struct {
	group     trafficGroup
	waterfall bool
}

// Only presentation changes. Filters, exports, Overview and the inspector
// continue to address the original visible slice, including folded members.
type trafficPresentation struct {
	mode     trafficMode
	folded   map[string]bool
	revision uint64
	rows     []int
}

func (p *trafficPresentation) groupActions() []action {
	var groups []action
	for i, name := range trafficLabels() {
		group := trafficGroup(i)
		groups = append(groups, do("traffic.group."+strconv.Itoa(i), name, func() {
			if group != p.mode.group {
				p.mode.group = group
				p.folded = nil
				p.rows = nil
			}
		}).checked(radio(group == p.mode.group)))
	}
	return groups
}

func (p *trafficPresentation) actions() []action {
	return []action{
		submenu(locales.TrafficGroup(), p.groupActions()...).in("presentation"),
		do("traffic.waterfall", locales.TrafficWaterfall(), func() { p.mode.waterfall = !p.mode.waterfall }).checked(checkbox(p.mode.waterfall)).in("presentation"),
	}
}

func trafficLabels() []string {
	return []string{locales.TrafficFlat(), locales.TrafficEndpoint(), locales.Domain(), locales.App(), locales.TrafficMinute()}
}

func (g trafficGroup) key(f *flow) string {
	switch g {
	case trafficEndpoint:
		if f.host == "" || f.method == "" {
			return ""
		}
		separator := ""
		if f.scheme != "" {
			separator = "://"
		}
		return f.method + " " + f.scheme + separator + strings.ToLower(f.host) + cmp.Or(f.sourcePath(), "/")
	case trafficDomain:
		return strings.ToLower(f.host)
	case trafficApp:
		return f.process
	case trafficMinute:
		if !f.at.IsZero() {
			return f.at.Local().Format("2006-01-02 15:04 -0700")
		}
	}
	return ""
}

func (p *trafficPresentation) expand(f *flow) {
	if len(p.folded) > 0 {
		delete(p.folded, p.mode.group.key(f))
		p.revision++
	}
}

func (p *trafficPresentation) position(visible []int, row int) int {
	if p.mode.group != trafficFlat && row >= 0 && row < len(visible) {
		return slices.Index(p.rows, visible[row])
	}
	return row
}

type trafficSection struct {
	name          string
	count, errors int
	folded        bool
}

type trafficLayout struct {
	rows       []int // flow indexes; ^section for a disclosure row
	sections   []trafficSection
	start, end time.Time
}

// capture.Flow.At records completion, not the time the request started.
func (f *flow) waterfallStart() time.Time {
	if f.at.IsZero() || f.millis < 0 {
		return time.Time{}
	}
	return f.at.Add(-time.Duration(f.millis) * time.Millisecond)
}

func (p *trafficPresentation) layout(flows []flow, visible []int) trafficLayout {
	var l trafficLayout
	var groups []int
	if p.mode.group != trafficFlat {
		groups = make([]int, len(visible))
	}
	byName := make(map[string]int)
	for row, at := range visible {
		f := &flows[at]
		if p.mode.waterfall && !f.at.IsZero() && f.millis >= 0 {
			start := f.waterfallStart()
			if l.start.IsZero() || start.Before(l.start) {
				l.start = start
			}
			if l.end.IsZero() || f.at.After(l.end) {
				l.end = f.at
			}
		}
		if p.mode.group == trafficFlat {
			continue
		}
		name := p.mode.group.key(f)
		i, ok := byName[name]
		if !ok {
			i = len(l.sections)
			byName[name] = i
			l.sections = append(l.sections, trafficSection{name: name, folded: p.folded[name]})
		}
		groups[row] = i
		section := &l.sections[i]
		section.count++
		if f.failed() || f.reqError != "" || f.resError != "" {
			section.errors++
		}
	}
	if p.mode.group == trafficFlat {
		l.rows = visible
		return l
	}
	// Lay out the headers first, then scatter members in table order. A
	// thousand distinct endpoints no longer need a thousand member slices.
	next := make([]int, len(l.sections))
	l.rows = make([]int, len(visible)+len(l.sections))
	n := 0
	for i, g := range l.sections {
		l.rows[n] = ^i
		n++
		if !g.folded {
			next[i] = n
			n += g.count
		}
	}
	l.rows = l.rows[:n]
	for row, i := range groups {
		if !l.sections[i].folded {
			l.rows[next[i]] = visible[row]
			next[i]++
		}
	}
	return l
}

func (l trafficLayout) bar(f *flow) (left, width float32) {
	span := l.end.Sub(l.start)
	start := f.waterfallStart()
	if start.IsZero() || span <= 0 {
		return 0, 0
	}
	return float32(start.Sub(l.start)) / float32(span), float32(f.at.Sub(start)) / float32(span)
}

func (a *app) trafficList(view *captureView, visible func() []int, picked *ui.Signal[int], chosen *ui.Set[int], width int) {
	p := &view.traffic
	mode := p.mode
	order, revision := observeField(&a.rowOrderVersion), observeField(&p.revision)
	layout := ui.NewMemoFunc(func() trafficLayout {
		order.Get()
		revision.Get()
		l := p.layout(a.flows, visible())
		if mode.group != trafficFlat {
			p.rows = l.rows
		}
		return l
	}, nil)
	toggle := func(at int) {
		name := layout.Peek().sections[^at].name
		if p.folded == nil {
			p.folded = make(map[string]bool)
		}
		if p.folded[name] {
			delete(p.folded, name)
		} else {
			p.folded[name] = true
		}
		p.revision++
	}
	gap := uikit.SpaceM
	ui.Row().Style(s.Height(uikit.HeightControl), s.Align(s.Center), s.Padding(0, gap), s.Gap(gap), s.BorderWidth(0, 0, uikit.HairlineWidth, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		uikit.ToolbarSelect(trafficLabels()[mode.group], func(m *ui.Menu) { a.focusCaptureView(view); actionMenu(m, p.groupActions()) })
		if mode.waterfall {
			uikit.Hint(func() string {
				l := layout.Get()
				if l.start.IsZero() {
					return locales.TrafficMissingTime()
				}
				return locales.TrafficScale(l.end.Sub(l.start).Round(time.Millisecond).String())
			}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		} else {
			ui.Box().Style(s.Grow(1))
		}
		uikit.CompactButton(locales.TrafficTable(), trafficIcon).OnClick(a.groupAction(view, func() { *p = trafficPresentation{} }))
	})
	// A Shift range can cross disclosure rows. Never send those keys to bulk actions.
	if mode.group != trafficFlat {
		ui.WatchFunc(chosen.Keys, func(keys, _ []int) {
			for _, key := range keys {
				if key < 0 {
					chosen.Delete(key)
				}
			}
		}, slices.Equal)
	}
	ui.Themed(func() *ui.Theme { return uikit.ListTheme(ui.Current().Theme(), true) }).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		list := ui.List(func() []int { return layout.Get().rows }, func(at int) int {
			if at < 0 {
				return at
			}
			return a.flows[at].id
		}, func(at int, r ui.ListRow) {
			if at < 0 {
				ui.DynamicOn(func() trafficSection {
					sections := layout.Get().sections
					if ^at >= len(sections) {
						return trafficSection{}
					}
					return sections[^at]
				}, func(g trafficSection) {
					if g.count == 0 {
						return
					}
					arrow := "▾"
					if g.folded {
						arrow = "▸"
					}
					ui.Row().Style(s.Height(uikit.HeightRow), s.Width(s.Fill), s.Align(s.Center), s.Background(uikit.P.Muted), s.Padding(0, gap), s.Gap(gap), s.Cursor(s.CursorPointer)).OnClick(a.groupAction(view, func() { toggle(at) })).Children(func() {
						name := cmp.Or(g.name, locales.Unknown())
						uikit.Tip(uikit.Small(arrow+"  "+name).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1)), name)
						uikit.Meta(locales.RequestsCount(g.count)).Style(s.NoShrink(true))
						if g.errors > 0 {
							uikit.Meta(locales.ErrorsCount(g.errors)).Style(s.TextColor(s.Palette.Danger), s.NoShrink(true))
						}
					})
				})
				return
			}
			id := a.flows[at].id
			r.Element().ContextMenu(func(m *ui.Menu) {
				if at < len(a.flows) && a.flows[at].id == id {
					actionMenu(m, a.flowActions(a.flows[at]))
				}
			})
			ui.Dynamic(func() {
				l := layout.Get()
				if at >= len(a.flows) || a.flows[at].id != id {
					return
				}
				f := &a.flows[at]
				ink := f.statusColor()
				ui.Row().Style(s.Height(uikit.HeightRow), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, gap), s.Gap(gap)).Children(func() {
					if width >= 560 {
						uikit.Meta(strconv.Itoa(id)).Style(s.Width(2 * uikit.HeightRow))
					}
					status := "—"
					if f.status > 0 {
						status = strconv.Itoa(f.status)
					}
					uikit.Mono(status).Style(s.Width(uikit.HeightControl), s.TextColor(ink))
					name := f.method + "  " + f.host + f.path
					uikit.Tip(uikit.Small(name).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")).TruncateMiddle(), name)
					if mode.waterfall {
						track := ui.Box().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(uikit.IconInline))
						l.drawBar(track, f, ink)
					}
					ms := "—"
					if f.millis >= 0 {
						ms = fmt.Sprintf("%d ms", f.millis)
					}
					uikit.Mono(ms).Style(s.Width(3*uikit.HeightRow), s.SingleLine(true), s.TextAlign(s.End))
				})
			})
		})
		list.RowHeight(uikit.HeightRow).Select(picked).SelectMany(chosen).OnActivate(func(at int) {
			if at < 0 {
				act(func() { toggle(at) })()
				return
			}
			a.workbench.inspector.Focus()
		})
		list.RowLabel(func(at int) string {
			if at < 0 {
				groups := layout.Peek().sections
				if ^at < len(groups) {
					return cmp.Or(groups[^at].name, locales.Unknown())
				}
				return ""
			}
			f := &a.flows[at]
			return fmt.Sprintf("%d %d %s %s", f.id, f.status, f.method, f.url)
		})
		list.Style(s.Grow(1), s.MinHeight(0)).Label(locales.CapturedRequests()).Ref(&a.captureTable)
		view.list, view.rows = list.Element, list
		list.FollowEnd()
		ui.Current().Post(func() {
			if !list.Valid() {
				return
			}
			if view.hasTop {
				list.ScrollTo(view.topRow, s.Start)
				return
			}
			if at, ok := a.flowPosition(picked.Peek()); ok {
				if row := slices.Index(layout.Peek().rows, at); row >= 0 {
					list.ScrollTo(row, s.Center)
				}
			}
		})
	})
}

func (l trafficLayout) drawBar(track ui.Element, f *flow, ink s.Color) {
	start := f.waterfallStart()
	if start.IsZero() {
		track.Children(func() { uikit.Meta(locales.TrafficMissingTime()).Style(s.SingleLine(true), s.Ellipsis("…")) })
		return
	}
	left, w := l.bar(f)
	uikit.Tip(track, "+"+start.Sub(l.start).Round(time.Millisecond).String()).Draw(func(p *ui.Painter, r ui.Rect) {
		for i := range 5 {
			p.Fill(ui.Rect{X: r.X + r.W*float32(i)/4, Y: r.Y, W: uikit.HairlineWidth, H: r.H}, s.Palette.Border, 0)
		}
		p.Fill(ui.Rect{X: r.X + min(r.W-uikit.HairlineWidth, r.W*left), Y: r.Y + r.H/4, W: max(uikit.HairlineWidth, r.W*w), H: r.H / 2}, ink, uikit.HairlineWidth)
	})
}
