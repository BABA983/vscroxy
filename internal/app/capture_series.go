package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func (a *app) captureSeries(index int) inspect.Series {
	current := &a.flows[index]
	return inspect.AnalyzeSeries(index, func(i int) inspect.Exchange {
		f := &a.flows[i]
		if f.live != current.live || f.session != current.session || f.kind != "" || f.status == 0 {
			return inspect.Exchange{}
		}
		return inspect.Exchange{ID: f.id, Status: f.status, Scheme: f.scheme, Host: f.host, Method: f.method, Path: f.path, Process: f.process,
			At: f.at, Elapsed: time.Duration(f.millis) * time.Millisecond, Request: f.reqHeader, Response: f.respHeader, Body: f.reqBody,
			Partial: f.reqFile != "" || f.reqError != "" || f.reqSize > len(f.reqBody)}
	})
}

func (a *app) seriesPosition(f flow) int {
	i, ok := a.flowPosition(f.id)
	if !ok || f.session != a.captureGeneration || f.debugKey != a.flows[i].debugKey {
		return -1
	}
	return i
}

// Appends leave the selected row's position unchanged. Deleting or evicting
// predecessors rebuilds the page without keeping a second history index.
func (a *app) captureInsights(f flow, r *capture.Flow, width float32, jump insightJump) {
	type window struct{ position, depth int }
	key := derive(func() window {
		i := a.seriesPosition(f)
		return window{a.tally.base + i, min(i, inspect.SeriesLookback)}
	})
	ui.DynamicOn(key.Get, func(window) {
		i := a.seriesPosition(f)
		if i < 0 || r.Status == 0 {
			a.responseInsights(r, width, jump)
			return
		}
		history := a.captureSeries(i)
		cards, req := responseTopics(r)
		if n := len(history.Points); n > 1 {
			card := &insight{key: "history", sentence: locales.LearnHistory(strconv.Itoa(n - 1)), kind: locales.FindingCalculated()}
			summary := locales.SeriesCounts(strconv.Itoa(history.Repeats), strconv.Itoa(n-1-history.Repeats))
			card.describe(lucide.Activity(), locales.SeriesTitle(), summary, "", uikit.P.Info, func(*fieldLinks) { a.seriesView(f, history) })
			cards = append(cards, card)
		}
		a.insightPage(width, cards, req, r.ResponseHeader, r.Status, jump)
	})
}

func seriesInterval(d time.Duration) string {
	if d > 0 && d < time.Millisecond {
		return "<1ms"
	}
	return d.Round(time.Millisecond).String()
}

func (a *app) seriesView(current flow, history inspect.Series) {
	gap := uikit.SpaceS
	points := history.Points
	start := points[0].At
	span := current.at.Sub(start)
	if span > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
			uikit.Meta(start.Format("15:04:05"))
			ui.Box().Style(s.Grow(1), s.Height(uikit.IconLarge)).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: uikit.HairlineWidth}, s.Palette.Border, 0)
				for _, point := range points {
					x := r.X + (r.W-uikit.DotSize)*float32(point.At.Sub(start))/float32(span)
					h := r.H
					if point.Similar {
						h /= 2
					}
					p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: uikit.DotSize, H: h}, uikit.P.StatusColor(point.Status), uikit.RadiusInner)
				}
			})
			uikit.Meta("+" + seriesInterval(span))
		})
	}
	if history.Period > 0 {
		uikit.Small(locales.SeriesPoll(seriesInterval(history.Period))).Style(s.TextColor(uikit.P.Info))
	}
	if history.OK+history.Unmodified > 0 {
		uikit.BodyStrong(fmt.Sprintf("200 × %d   ·   304 × %d", history.OK, history.Unmodified))
		uikit.Meta(locales.SeriesCache())
	}
	for _, point := range slices.Backward(points) {
		ui.Divider()
		ui.Column().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
				uikit.Badge(strconv.Itoa(point.Status), uikit.P.StatusColor(point.Status))
				label := locales.SeriesRepeat()
				if point.Similar {
					label = locales.SeriesSimilar()
				}
				if point.ID == current.id {
					label = locales.Current()
				}
				uikit.Small(fmt.Sprintf("#%d · %s", point.ID, label)).Style(s.Grow(1), s.MinWidth(0))
				uikit.Meta("+" + seriesInterval(point.At.Sub(start)))
				if point.ID != current.id {
					open := locales.CaptureNumber(point.ID)
					uikit.RowIconButton(open, open, lucide.ArrowUpRight()).OnClick(act(func() { a.seriesAction(current, point.ID, false) }))
					uikit.CompactButton(locales.Compare(), compareIcon).Label(locales.Compare() + " · " + open).OnClick(act(func() { a.seriesAction(current, point.ID, true) }))
				}
			})
			if point.Similar {
				switch {
				case point.QueryChanged:
					uikit.Meta(locales.SeriesQuery())
				case point.BodyUnknown:
					uikit.Meta(locales.SeriesUnknown())
				default:
					uikit.Meta(locales.SeriesDifferent())
				}
			}
			if point.After != 0 {
				label := locales.SeriesRetry()
				if point.PriorStatus == 429 {
					label = locales.SeriesLimit()
				}
				line := fmt.Sprintf("%s · #%d (%d) → +%s", label, point.After, point.PriorStatus, seriesInterval(point.Gap))
				if point.RetryAfter >= 0 {
					line += " · Retry-After: " + seriesInterval(point.RetryAfter)
				}
				uikit.Small(line)
			}
			if text := seriesCacheText(point); text != "" {
				uikit.Meta(text)
			}
			if i, ok := a.flowPosition(point.ID); ok {
				for _, e := range cacheSignals(a.flows[i].respHeader) {
					if e.result != "" {
						uikit.Meta(e.field + ": " + e.result)
					}
				}
			}
		})
	}
	ui.Divider()
	uikit.Meta(locales.SeriesScope())
	uikit.Meta(locales.SeriesGap())
	if history.Limited {
		uikit.Meta(locales.SeriesBound())
	}
}

func seriesCacheText(p inspect.SeriesPoint) string {
	var parts []string
	switch {
	case p.SameTag:
		parts = append(parts, locales.SeriesTag())
	case p.ChangedTag:
		parts = append(parts, locales.SeriesChanged())
	case p.HasTag:
		parts = append(parts, "ETag")
	}
	if p.ValidatorMatch {
		parts = append(parts, locales.SeriesValidator())
	}
	switch {
	case p.VaryStar:
		parts = append(parts, "Vary: *")
	case p.VaryChanged:
		parts = append(parts, locales.SeriesVary())
	case p.Vary:
		parts = append(parts, "Vary")
	}
	if len(parts) > 0 && p.CacheBase != 0 {
		parts = append(parts, fmt.Sprintf("↔ #%d", p.CacheBase))
	}
	return strings.Join(parts, " · ")
}

func (a *app) seriesAction(current flow, id int, compare bool) {
	i, ok := a.flowPosition(id)
	if !ok || a.seriesPosition(current) <= i {
		a.warn(locales.CaptureIsNoLongerIn())
		return
	}
	if compare {
		a.compareTwo(flowTarget(a.flows[i]), flowTarget(current))
		return
	}
	a.inspectCapture(id)
}
