package app

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func (a *app) insightPage(t *ui.Theme, width float32, cards []*insight, req, res http.Header, status int, jump insightJump) {
	gap, pad := t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)
	if len(cards) == 0 {
		uikit.Hint(locales.InsightsEmpty()).Style(s.Width(s.Fill), s.Padding(pad))
		return
	}
	var initial *insight
	for _, card := range cards {
		if card.title == jump.topic {
			initial = card
			break
		}
	}
	selected := ui.NewSignal(initial)
	layer := ui.NewSignal(0)
	ui.DynamicOn(selected.Get, func(card *insight) {
		if card == nil {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(uikit.P.Window), s.Padding(gap), s.PaddingEnd(max(gap, t.ScrollbarStyle.TrackWidth)), s.Gap(gap)).Children(func() {
				var charts, tiles []*insight
				for _, item := range cards {
					if item.finding != nil {
						item.highlight(t, item.title, item.finding.kind, item.summary, item.preview, func() { selected.Set(item) })
					} else if len(item.layers) > 0 || item.decoded > item.wire {
						charts = append(charts, item)
					} else {
						tiles = append(tiles, item)
					}
				}
				if len(charts)+len(tiles) == len(cards) && len(cards) > 1 {
					lead := cards[0]
					for _, item := range cards {
						ink := t.Resolve(item.ink)
						if ink == t.Danger || ink == t.Warning && t.Resolve(lead.ink) != t.Danger {
							lead = item
						}
					}
					kind := locales.FindingObserved()
					if lead.wire > 0 || lead.title == "CORS" {
						kind = locales.FindingCalculated()
					}
					if lead.badge == locales.RedirectProposed() {
						kind = locales.FindingInferred()
					}
					if lead.badge == locales.Unknown() {
						kind = locales.FindingUnknown()
					}
					lead.highlight(t, locales.LearnMore()+" · "+lead.title, kind, cmp.Or(lead.preview, lead.summary, locales.NegotiationMissing()), lead.badge, func() { selected.Set(lead) })
				}
				if len(cards) > 1 && len(charts)+len(tiles) > 0 {
					uikit.Meta(locales.FindingExplore())
				}
				grid := func(items []*insight, columns int) {
					for row := range slices.Chunk(items, columns) {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(gap)).Children(func() {
							for _, item := range row {
								item.tile(t, len(row) == 1 && width >= 360, layer, func() { selected.Set(item) })
							}
						})
					}
				}
				if width >= 560 {
					grid(charts, 2)
				} else {
					grid(charts, 1)
				}
				cols := max(1, min(4, int((width-gap)/(150+gap))))
				if cols == 3 && len(tiles) == 4 {
					cols = 2
				}
				grid(tiles, cols)
			})
			return
		}
		a.insightDetail(t, card, cards, width, req, res, status, selected, jump)
		jump = insightJump{}
	})
}

func (item *insight) highlight(t *ui.Theme, label, kind, summary, detail string, open func()) {
	gap := t.Space(uikit.SpaceM)
	uikit.RowButton(label).Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceL)), s.Gap(gap), s.Background(s.Palette.Background), s.Radius(uikit.RadiusPanel), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(uikit.EdgeStatus(item.ink)), s.Hover(s.Background(uikit.WashHover))).OnClick(open).Children(func() {
		ui.Icon(item.icon).Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.TextColor(item.ink))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			uikit.Meta(kind+" · "+label).Style(s.Width(s.Fill), s.TextColor(item.ink))
			uikit.Heading(summary).Style(s.Width(s.Fill))
			if detail != "" {
				uikit.Small(detail).Style(s.Width(s.Fill))
			}
		})
		ui.Icon(lucide.ChevronRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
	})
}

func (item *insight) tile(t *ui.Theme, wide bool, layer *ui.Signal[int], open func()) {
	gap, pad := t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)
	grow := float32(1)
	if len(item.layers) > 0 {
		grow = 1.75
	}
	panel := ui.Column().Style(s.Grow(grow), s.Basis(0), s.MinWidth(0), s.Background(s.Palette.Background), s.Radius(uikit.RadiusPanel), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	panel.Children(func() {
		button := uikit.RowButton(item.title).Style(s.Grow(1), s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start),
			s.Padding(gap, pad), s.Gap(t.Space(uikit.SpaceS)), s.Radius(uikit.RadiusPanel), s.Hover(s.Background(uikit.WashHover))).OnClick(open)
		button.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
				ui.Icon(item.icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(item.ink))
				uikit.Small(item.title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
				ui.Icon(lucide.ChevronRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
			})
			switch {
			case len(item.layers) > 0:
				caption := item.summary
				if len(item.layers) > 1 {
					caption = locales.CacheChain()
					if item.layers[len(item.layers)-1].result == "FWD" && slices.ContainsFunc(item.layers, func(l cacheLayer) bool { return l.result == "HIT" }) {
						caption = locales.InsightUpstreamHit()
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
					uikit.BodyStrong(caption).Style(s.Grow(1), s.MinWidth(0))
					if len(item.layers) > 1 {
						uikit.Meta(locales.InsightLayerOrder())
					}
				})
			case item.decoded > item.wire:
				item.gauge(t, wide)
			default:
				uikit.Tip(uikit.BodyStrong(cmp.Or(item.preview, item.summary, locales.NegotiationMissing())).Style(s.SingleLine(true), s.Ellipsis("…")), item.summary)
				if len(item.weights) > 0 {
					ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.End)).Children(func() {
						for _, v := range item.weights {
							q, _ := strconv.ParseFloat(v, 32)
							ui.Box().Style(s.Width(t.Space(uikit.SpaceXS)), s.Height(float32(q)*uikit.IconInline), s.Radius(uikit.RadiusInner), s.Background(item.ink))
						}
						uikit.Meta("q   "+strings.Join(item.weights, " / ")).Style(s.TextColor(item.ink), s.FontFeatures("tnum"), s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"))
					})
				} else if item.badge != "" {
					uikit.Tip(uikit.Small(item.badge).Style(s.SingleLine(true), s.Ellipsis("…"), s.TextColor(item.ink)), item.badge)
				}
			}
		})
		if len(item.layers) > 0 {
			cacheDiagram(t, item.layers, layer)
		}
	})
}

func (a *app) insightDetail(t *ui.Theme, card *insight, cards []*insight, width float32, req, res http.Header, status int, selected *ui.Signal[*insight], jump insightJump) {
	gap, pad := t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)
	request, response := card.related(req), card.related(res)
	links := &fieldLinks{request: request, response: response, jump: jump, hover: ui.NewSignal[*fieldLink](nil), previewEnabled: ui.NewSignal(jump.field == "")}
	links.pinned = ui.NewSignal(links.fields("", jump.field))
	all := &fieldLink{request: request, response: response}
	hasFields := len(request)+len(response)+len(card.hops) > 0
	evidence := ui.NewSignal[*fieldLink](nil)
	showing := func() bool { return evidence.Get() != nil }
	ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightTabs), s.Gap(t.Space(uikit.SpaceS)), s.Padding(0, gap)).Children(func() {
		if jump.back != nil {
			uikit.IconButton(locales.Back()+" · "+locales.ResponseHeadersLabel(), locales.ResponseHeadersLabel(), lucide.ArrowLeft()).OnClick(act(jump.back))
			uikit.RowIconButton(locales.Overview(), locales.Overview(), lucide.LayoutGrid()).OnClick(func() { selected.Set(nil) })
		} else {
			uikit.IconButton(locales.Overview(), locales.Overview(), lucide.ArrowLeft()).OnClick(func() { selected.Set(nil) })
		}
		uikit.BodyStrong(card.title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		if width >= max(380, 240+float32(len(cards))*(uikit.HeightRow+gap)) && len(cards) > 1 {
			for _, other := range cards {
				uikit.RowIconButton(other.title, other.title, other.icon).Checked(other == card).Style(s.When(other == card, s.Background(uikit.WashChosen))).OnClick(func() { selected.Set(other) })
			}
		}
		if hasFields || card.finding != nil {
			caption := locales.InsightEvidence()
			if card.finding != nil {
				caption = locales.FindingEvidence()
			}
			ui.DynamicOn(showing, func(show bool) {
				label := caption
				if show {
					label = locales.Back()
				}
				uikit.CompactButton(label).Style(s.MinWidth(paneTextWidth(caption, uikit.TextSmall, 500) + 2*gap)).OnClick(func() {
					if show {
						evidence.Set(nil)
					} else {
						evidence.Set(all)
					}
				})
			})
		}
	})
	ui.Divider()
	// Reserve the strip above the chart, then populate it once the chart has
	// matched the incoming field to a specific rule, cache layer or cookie.
	strip := ui.Column().Style(s.Width(s.Fill))
	// Keep the current explanation, selection and scroll position while reading the fields.
	// A jump can put a different row under the stationary pointer. Keep the
	// requested field visible until the reader actually moves over the chart.
	gutter := t.ScrollbarStyle.TrackWidth
	ui.ScrollView().Hidden(showing).OnPointerMove(func(_, _ float32) { links.previewEnabled.Set(true) }).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(gap), s.Padding(pad), s.PaddingEnd(max(pad, gutter))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			ui.Icon(card.icon).Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.TextColor(card.ink))
			uikit.Heading(cmp.Or(card.summary, locales.NegotiationMissing())).Style(s.Grow(1), s.MinWidth(0))
			if card.badge != "" {
				uikit.Badge(card.badge, card.ink)
			}
		})
		card.body(links)
		links.jump = insightJump{}
	})
	if hasFields {
		strip.Children(func() { links.strip(t, showing, evidence.Set, all) })
	}
	ui.DynamicOn(evidence.Get, func(fields *fieldLink) {
		if fields == nil {
			return
		}
		request := fields.request
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(gap), s.Padding(pad, 0), s.PaddingEnd(gutter)).Children(func() {
			if fields == all {
				if card.finding != nil {
					uikit.BodyStrong("HTTP " + strconv.Itoa(status)).Style(s.Padding(0, pad))
					for _, line := range card.finding.evidence {
						uikit.Mono(line).Style(s.Width(s.Fill), s.Padding(0, pad)).Selectable()
					}
				}
				for _, hop := range card.hops {
					a.hopTable(hop, pad)
				}
			}
			if len(request) > 0 {
				uikit.BodyStrong(locales.RequestHeadersLabel()).Style(s.Padding(0, pad))
				a.headerTable(request, headerContext{request: true, status: status, bothValidators: req.Get("If-None-Match") != "" && req.Get("If-Modified-Since") != ""}, false, "insight-req", sourceRequestHeader, nil)
			}
			if fields.hop > 0 {
				a.hopTable(fields, pad)
			} else if len(fields.response) > 0 {
				uikit.BodyStrong(locales.ResponseHeadersLabel()).Style(s.Padding(0, pad))
				a.headerTable(fields.response, headerContext{status: status}, false, "insight-res", sourceResponseHeader, nil)
			}
		})
	})
}

func (a *app) hopTable(f *fieldLink, pad float32) {
	label := fmt.Sprintf("#%d · %d", f.hop, f.status)
	uikit.BodyStrong(locales.ResponseHeadersLabel() + " · " + label).Style(s.Padding(0, pad))
	a.headerTable(f.response, headerContext{status: f.status}, false, "insight-hop-"+label, "", nil)
}

// Preview only sanitized headers. A temporary hover wins
// over a pinned disclosure without changing the scroll viewport's height.
type fieldLinks struct {
	jump              insightJump
	previewEnabled    *ui.Signal[bool]
	request, response http.Header
	hover, pinned     *ui.Signal[*fieldLink]
}

type fieldLink struct {
	index             int
	request, response http.Header
	name, value       string
	hop, status       int
}

func (l *fieldLinks) fields(req, res string) *fieldLink {
	f := &fieldLink{}
	match := func(src http.Header, names string) http.Header {
		dst := make(http.Header)
		for key := range strings.FieldsSeq(names) {
			if values := src.Values(key); len(values) > 0 {
				dst[http.CanonicalHeaderKey(key)] = values
				if f.name == "" {
					f.name, f.value = key, strings.Join(values, ", ")
				}
			}
		}
		return dst
	}
	f.response = match(l.response, res)
	f.request = match(l.request, req)
	if f.name == "" {
		return nil
	}
	return f
}

// Resolve the initial header to a single occurrence before binding its row
// and the evidence strip. Both use the same pointer for selection.
func (l *fieldLinks) resolve(f *fieldLink) *fieldLink {
	if target := l.pinned.Peek(); target != nil {
		*target = *f
		return target
	}
	return f
}

func (l *fieldLinks) preview(f *fieldLink) func(bool) {
	return func(in bool) {
		if in {
			l.hover.Set(f)
		} else if l.hover.Peek() == f {
			l.hover.Set(nil)
		}
	}
}

func (l *fieldLinks) active() *fieldLink {
	if l.previewEnabled.Get() && l.hover.Get() != nil {
		return l.hover.Get()
	}
	return l.pinned.Get()
}

func (l *fieldLinks) strip(t *ui.Theme, hidden func() bool, open func(*fieldLink), all *fieldLink) {
	gap := t.Space(uikit.SpaceM)
	ui.Row().Hidden(hidden).Style(s.Width(s.Fill), s.Height(uikit.HeightTabs), s.Padding(0, gap), s.Gap(gap), s.Background(uikit.P.Window), s.BorderWidth(0, 0, uikit.HairlineWidth, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.DynamicOn(l.active, func(f *fieldLink) {
			if f == nil {
				names := slices.Sorted(maps.Keys(l.response))
				if len(names) == 0 {
					names = slices.Sorted(maps.Keys(l.request))
				}
				if len(names) == 0 {
					names = []string{"Location"}
				}
				text := strings.Join(names, "   ·   ")
				uikit.RowButton(text).Style(s.Hover(s.Background(uikit.WashHover))).OnClick(func() { open(all) }).Children(func() {
					ui.Icon(lucide.Link2()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
					uikit.Meta(text).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
				})
				return
			}
			label := locales.ResponseHeadersLabel()
			if len(f.response) == 0 && len(f.request) > 0 {
				label = locales.RequestHeadersLabel()
			}
			if f.hop > 0 {
				label += " #" + strconv.Itoa(f.hop)
			}
			uikit.RowButton(label+" · "+f.name).Disabled(len(f.request)+len(f.response) == 0).DimDisabled(false).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Hover(s.Background(uikit.WashHover))).OnClick(func() { open(f) }).Children(func() {
				uikit.Meta(label)
				uikit.BodyStrong(f.name).Style(s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"))
				uikit.Tip(uikit.Mono(f.value).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), f.value)
				if len(f.request)+len(f.response) > 0 {
					ui.Icon(lucide.ArrowUpRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
				}
			})
		})
		ui.Show(func() bool { return l.pinned.Get() != nil }, func() {
			uikit.RowIconButton(locales.Clear(), locales.Clear(), lucide.X()).OnClick(func() { l.pinned.Set(nil) })
		})
	})
}

// The rail stretches with an open explanation. A dashed leg is a proposed
// redirect, not an observed network hop.
func insightStop(t *ui.Theme, i, count int, proposed bool, ink s.Color, content func()) {
	gap := t.Space(uikit.SpaceM)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(gap)).Children(func() {
		ui.Column().Style(s.Width(uikit.HeightRow), s.Padding(gap, 0, 0)).Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+r.W/2, r.Y+gap+r.W/2
			leg := func(end float32, dashed bool) {
				var line ui.Path
				line.MoveTo(x, y).LineTo(x, end)
				if dashed {
					line.Dash(0, gap/2, gap/2)
				}
				p.StrokePath(&line, 2*uikit.HairlineWidth, s.Palette.Border)
			}
			if i > 0 {
				leg(r.Y, proposed && i == count-1)
			}
			if i+1 < count {
				leg(r.Y+r.H, proposed && i == count-2)
			}
			var circle ui.Path
			circle.Circle(x, y, r.W/2-uikit.HairlineWidth)
			p.FillPath(&circle, s.Palette.Background)
			p.FillPath(&circle, uikit.WashStatus(ink))
			p.StrokePath(&circle, uikit.HairlineWidth, uikit.EdgeStatus(ink))
		}).Children(func() {
			ui.Row().Style(s.Height(uikit.HeightRow), s.Justify(s.Center)).Children(func() { uikit.Small(strconv.Itoa(i+1)).Style(s.TextColor(ink), s.FontFeatures("tnum")) })
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 0, gap)).Children(content)
	})
}

// The whole row is a keyboard-accessible disclosure. The explanation stays
// inside its border so the next row never looks like part of the answer.
func (l *fieldLinks) row(t *ui.Theme, label string, f *fieldLink, summary, explain func()) func() {
	focused := f != nil && f.hop == 0 && l.jump.field != "" && strings.EqualFold(l.jump.field, f.name) && l.jump.index == f.index
	open := ui.NewSignal(focused)
	if focused {
		f = l.resolve(f)
	}
	gap := t.Space(uikit.SpaceM)
	panel := ui.Column().Style(s.Width(s.Fill), s.Radius(uikit.RadiusPanel), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Palette.Border), s.When(func() bool { return f != nil && l.active() == f }, s.BorderColor(s.Palette.TextMuted)), s.Overflow(s.Clip))
	if focused {
		panel.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true, Align: s.Center})
	}
	panel.Children(func() {
		uikit.RowButton(label).Checked(open.Get).OnHover(l.preview(f)).Style(s.Padding(gap), s.Gap(gap), s.Hover(s.Background(uikit.WashHover)), s.When(open.Get, s.Background(uikit.P.Window))).OnClick(func() {
			open.Set(!open.Peek())
			if open.Peek() {
				l.pinned.Set(f)
			} else if l.pinned.Peek() == f {
				l.hover.Set(nil)
				l.pinned.Set(nil)
			}
		}).Children(func() {
			summary()
			ui.DynamicOn(open.Get, func(on bool) {
				icon := lucide.ChevronRight()
				if on {
					icon = lucide.ChevronDown()
				}
				ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Show(open.Get, func() {
			ui.Divider()
			ui.Column().Style(s.Width(s.Fill), s.Padding(gap), s.Gap(t.Space(uikit.SpaceS))).Children(explain)
		})
	})
	return func() {
		open.Set(true)
		l.pinned.Set(f)
		panel.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true, Align: s.Center})
	}
}

func (card *insight) related(headers http.Header) http.Header {
	result := make(http.Header)
	for name := range strings.FieldsSeq(card.fields) {
		for _, v := range headers.Values(name) {
			switch name {
			case "Location":
				v, _, _ = strings.Cut(v, "?")
				v, _, _ = strings.Cut(v, "#")
				if strings.Contains(v, "@") {
					v = locales.MaskedValue()
				}
			case "Cache-Status":
				// Preserve the reporting order and public parameters, never
				// opaque cache names, keys, or debug strings.
				var entries []string
				for _, layer := range parseCacheLayers([]string{v}) {
					entries = append(entries, layer.publicEntry())
				}
				v = cmp.Or(strings.Join(entries, ", "), locales.MaskedValue())
			case "Authorization", "WWW-Authenticate", "Proxy-Authenticate", "CF-Ray", "X-Vercel-Id", "X-Amz-Cf-Id", "Set-Cookie":
				v = locales.MaskedValue()
			}
			result.Add(name, v)
		}
	}
	return result
}

func (card *insight) gauge(t *ui.Theme, wide bool) {
	gap := t.Space(uikit.SpaceM)
	ratio := float64(card.decoded-card.wire) / float64(card.decoded)
	container := ui.Column().Style(s.Width(s.Fill), s.Gap(gap))
	if wide {
		container = container.Style(s.Direction(s.Horizontal), s.Align(s.Center))
	}
	container.Children(func() {
		dial := ui.Column().Style(s.Height(4*uikit.HeightRow), s.Align(s.Center), s.Justify(s.Center), s.Padding(t.Space(uikit.SpaceL), 0, 0))
		if wide {
			dial = dial.Style(s.Grow(1), s.Basis(0))
		}
		dial.Draw(func(p *ui.Painter, r ui.Rect) {
			rad := min(r.W*.47, r.H*.74)
			const ticks = 52
			for i := range ticks {
				a := (.89 + 1.22*float64(i)/(ticks-1)) * math.Pi
				x, y := float32(math.Cos(a)), float32(math.Sin(a))
				cx, cy := r.X+r.W/2, r.Y+r.H*.75
				ink := s.Palette.Border
				if float64(i)+.5 <= ratio*ticks {
					ink = card.ink
				}
				var line ui.Path
				line.MoveTo(cx+x*rad*.8, cy+y*rad*.8).LineTo(cx+x*rad, cy+y*rad)
				p.StrokePath(&line, 2*uikit.HairlineWidth, ink)
			}
		}).Children(func() {
			uikit.Display(fmt.Sprintf("%.1f%%", ratio*100)).Style(s.FontFeatures("tnum"))
			uikit.Meta(locales.TransferSaving() + " " + uikit.ByteSize(card.decoded-card.wire))
		})
		ui.Column().Style(s.Gap(t.Space(uikit.SpaceS)), s.Grow(1), s.MinWidth(0)).Children(func() {
			row := func(label string, n int) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
					uikit.Small(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
					uikit.BodyStrong(uikit.ByteSize(n)).Style(s.FontFeatures("tnum"))
				})
			}
			row(locales.TransferDecoded(), card.decoded)
			ui.Divider()
			row(card.summary, card.wire)
		})
	})
}

func cacheDiagram(t *ui.Theme, layers []cacheLayer, selected *ui.Signal[int]) {
	gap := t.Space(uikit.SpaceM)
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, gap, gap), s.Gap(gap)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			for i, l := range layers[:min(3, len(layers))] {
				if i > 0 {
					ui.Icon(lucide.ArrowRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted), s.MarginBottom(uikit.HeightTabs))
				}
				ink := s.Palette.TextMuted
				if l.result == "HIT" {
					ink = s.Palette.Success
				} else if l.result == "FWD" {
					ink = s.Palette.Warning
				}
				label := locales.CacheLayerIndex(strconv.Itoa(i + 1))
				active := func() bool { return selected.Get() == i }
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					uikit.RowButton(label).Checked(active).Style(s.Direction(s.Vertical), s.Gap(0), s.Padding(t.Space(uikit.SpaceXS), 0), s.When(active, s.Background(uikit.P.Window)), s.Hover(s.Background(uikit.WashHover))).OnClick(func() { selected.Set(i) }).Children(func() {
						ui.Box().Style(s.Width(s.Fill), s.Height(2*uikit.HeightRow)).Draw(func(p *ui.Painter, r ui.Rect) {
							x, y, d := r.X+r.W/2, r.Y+r.H*.32, min(r.W*.42, r.H*.46)
							// A drawn stack of tiles: each is fainter than the one above.
							for j := 2; j >= 0; j-- {
								cy := y + float32(j)*d*.37
								var tile ui.Path
								tile.MoveTo(x-d, cy).LineTo(x, cy-d*.51).LineTo(x+d, cy).LineTo(x, cy+d*.51).Close()
								p.FillPath(&tile, s.Palette.Background)
								p.FillPath(&tile, ink.Alpha(.2-float32(j)*.07))
								p.StrokePath(&tile, uikit.HairlineWidth, ink)
							}
							var mark ui.Path
							if l.result == "HIT" {
								mark.MoveTo(x-d*.34, y).LineTo(x-d*.1, y+d*.16).LineTo(x+d*.34, y-d*.18)
							} else if l.result == "FWD" {
								mark.MoveTo(x-d*.34, y).LineTo(x+d*.3, y).MoveTo(x, y-d*.18).LineTo(x+d*.3, y).LineTo(x, y+d*.18)
							}
							if l.result != "" {
								p.StrokePath(&mark, 2*uikit.HairlineWidth, ink)
							}
						})
						uikit.Small(label).Style(s.SingleLine(true))
						value := cmp.Or(l.result, locales.Unknown())
						if l.hasTTL {
							value += " · " + strconv.FormatInt(l.ttl, 10) + " s"
						}
						uikit.Tip(uikit.Meta(value).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontFeatures("tnum")), value)
					})
				})
			}
		})
		ui.DynamicOn(selected.Get, func(i int) {
			l := layers[i]
			_, note := cacheLayerSummary([]cacheLayer{l})
			if l.reason != "" {
				note = l.reason + " · " + note
			}
			uikit.Small(note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted), s.Background(uikit.P.Window), s.Radius(uikit.RadiusControl), s.Padding(gap))
		})
		if len(layers) > 3 {
			uikit.Meta(locales.InsightLayerOrder() + " · 3 / " + strconv.Itoa(len(layers)))
		}
	})
}
