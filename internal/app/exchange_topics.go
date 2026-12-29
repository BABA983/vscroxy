package app

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func exchangeTopics(r *capture.Flow, method, target string, req http.Header) []*insight {
	var cards []*insight
	add := func(icon *ui.SVG, title string, topic inspect.HTTPTopic) {
		if topic.Summary == "" {
			return
		}
		card := &insight{}
		var names []string
		for _, rule := range topic.Rules {
			if rule.Request != "" && rule.Request != rule.Response {
				names = append(names, rule.Request)
			}
			if rule.Response != "" {
				names = append(names, rule.Response)
			}
		}
		card.fields = strings.Join(names, " ")
		card.describe(icon, title, topic.Summary, "", uikit.P.Info, func(links *fieldLinks) {
			if topic.Span != nil {
				byteMap(*topic.Span)
			}
			uikit.Small(topic.Note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			for _, rule := range topic.Rules {
				f := links.fields(rule.Request, rule.Response)
				links.row(rule.Label, f, func() {
					uikit.BodyStrong(rule.Label).Style(s.Grow(1), s.MinWidth(0))
					if f != nil {
						uikit.Mono(f.value).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
					}
				}, func() { uikit.Small(rule.Detail).Style(s.Width(s.Fill)).Selectable() })
			}
		})
		cards = append(cards, card)
	}
	res := r.ResponseHeader
	add(lucide.Cable(), locales.ReuseTitle(), inspect.Connections(r.Conn, r.ResponseProto, r.Timing, req, res))
	if e := r.Conn.Security; e != nil && (e.Client != nil || e.Server != nil || e.Direct != nil) {
		cards = append(cards, tlsInsight(e))
	}
	if topic := inspect.QUIC(r.ResponseProto, res); topic.Summary != "" {
		add(lucide.Network(), locales.QuicTitle(), topic)
		cards[len(cards)-1].key = "quic"
	}
	add(lucide.Ruler(), locales.RangeTitle(), inspect.ByteRanges(method, r.Status, req, res))
	add(lucide.PanelsTopLeft(), locales.BrowserPolicies(), inspect.BrowserPolicies(target, res))
	add(lucide.GitCompare(), locales.ConditionTitle(), inspect.Preconditions(method, r.Status, req, res))
	return cards
}

func byteMap(span inspect.ByteSpan) {
	uikit.Mono(fmt.Sprintf("%d–%d B · %.1f%%", span.First, span.Last, 100*float64(span.Last-span.First+1)/float64(span.Total))).Style(s.Width(s.Fill), s.TextColor(uikit.P.Info))
	ui.Box().Style(s.Width(s.Fill), s.Height(uikit.IconInline)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, s.Palette.Border, uikit.RadiusInner)
		scale := float64(r.W) / float64(span.Total)
		w := max(uikit.HairlineWidth, float32(float64(span.Last-span.First+1)*scale))
		r.X += min(r.W-w, float32(float64(span.First)*scale))
		r.W = w
		p.Fill(r, uikit.P.Info, uikit.RadiusInner)
	})
	ui.Row().Style(s.Width(s.Fill)).Children(func() { uikit.Meta("0"); ui.Spacer(); uikit.Meta(fmt.Sprintf("%d B", span.Total-1)) })
}
