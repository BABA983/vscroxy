package app

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func (links *fieldLinks) cacheRoute(t *ui.Theme, d cacheDecision, method string, status int, req, res http.Header, ink s.Color) {
	gap := t.Space(uikit.SpaceXS)
	const clientFields = "If-None-Match If-Modified-Since Cache-Control"
	const policyFields = "Cache-Control ETag Last-Modified Vary Expires CDN-Cache-Control Cloudflare-CDN-Cache-Control Surrogate-Control"
	// Multi-layer reports already show the individual disclosures below the
	// diagram. Selecting the edge instead would replace those rows.
	initial := ""
	policy := links.fields("", policyFields)
	if policy != nil && len(policy.response.Values(links.jump.field)) > 0 {
		initial = locales.CacheServer()
		if len(d.evidence) > 0 {
			initial = locales.CacheUpstream()
		}
	}
	edge := cmp.Or(d.provider, locales.CacheEdge())
	var signals []string
	for _, e := range d.evidence {
		signals = append(signals, e.field)
		if strings.EqualFold(e.field, links.jump.field) && len(e.layers) <= 1 {
			initial = edge
		}
	}
	selected := ui.NewSignal(initial)
	node := func(icon *ui.SVG, title, value string, color s.Color, field *fieldLink) {
		active := func() bool { return selected.Get() == title }
		ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0)).Children(func() {
			uikit.RowButton(title).Checked(active).OnHover(links.preview(field)).Style(s.Padding(t.Space(uikit.SpaceS), 0), s.Background(uikit.WashNote(color)),
				s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Transparent), s.Hover(s.Background(uikit.WashStatus(color))), s.When(active, s.BorderColor(color))).OnClick(func() {
				if selected.Peek() == title {
					selected.Set("")
					links.hover.Set(nil)
					links.pinned.Set(nil)
				} else {
					selected.Set(title)
					links.pinned.Set(field)
				}
			}).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Icon(icon).Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.TextColor(color), s.MarginBottom(gap))
					uikit.Small(title).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(uikit.WeightMedium))
					uikit.Meta(value).Style(s.SingleLine(true), s.Ellipsis("…"), s.TextColor(color))
				})
			})
		})
	}
	// The cache can report an upstream validation, but not the identity of that upstream.
	known := d.outcome != "" && d.outcome != locales.CacheUnclear() && d.outcome != locales.CacheChain()
	client := method
	if d.condition != "" {
		client = locales.CacheConditional()
	}
	hasEdge := len(d.evidence) > 0
	if hasEdge {
		client += " · " + strconv.Itoa(status)
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap)).Children(func() {
		node(lucide.MonitorSmartphone(), locales.Client(), client, uikit.P.Info, links.fields(clientFields, ""))
		if !hasEdge {
			cacheLink(t, true, true, "", s.Palette.TextMuted)
			node(lucide.Server(), locales.CacheServer(), strconv.Itoa(status)+" "+http.StatusText(status), s.Palette.Text, policy)
			return
		}
		cacheLink(t, known, true, "", ink)
		node(lucide.Cloud(), edge, cmp.Or(d.outcome, locales.CacheUnreported()), ink, links.fields("", strings.Join(signals, " ")))
		caption := ""
		if d.outcome == "REVALIDATED" {
			caption = locales.CacheUpstreamCheck()
		}
		cacheLink(t, false, caption != "" || d.outcome == "MISS" || d.outcome == "BYPASS" || d.outcome == "FWD", caption, s.Palette.TextMuted)
		node(lucide.Server(), locales.CacheUpstream(), locales.CacheUnconfirmed(), s.Palette.TextMuted, policy)
	})
	ui.DynamicOn(selected.Get, func(title string) {
		if title == "" {
			uikit.Small(strings.Join(d.notes, " ")).Style(s.Width(s.Fill))
			for _, e := range d.evidence {
				if len(e.layers) > 1 {
					if d.outcome != locales.CacheChain() {
						uikit.Meta(locales.CacheChainOrder()).Style(s.Width(s.Fill))
					}
					links.cacheLayerView(t, e.layers)
				}
			}
			if hasEdge {
				uikit.Meta(locales.CacheRouteHint()).Style(s.Width(s.Fill))
			} else {
				uikit.Meta(locales.CacheEndpoints()).Style(s.Width(s.Fill))
			}
			return
		}
		hint := locales.CacheOriginFields()
		headers := res
		context := headerContext{status: status}
		fields := policyFields
		switch title {
		case locales.Client():
			headers = req
			context.request = true
			context.bothValidators = req.Get("If-Modified-Since") != "" && req.Get("If-None-Match") != ""
			fields = clientFields
			hint = locales.CacheClientNote()
		case locales.CacheServer(), locales.CacheUpstream():
			if hasEdge {
				hint = locales.CacheOriginNote() + " " + hint
			}
		default:
			links.cacheEvidenceView(t, d)
			return
		}
		uikit.Small(hint).Style(s.Width(s.Fill))
		for name := range strings.FieldsSeq(fields) {
			if headers.Get(name) == "" {
				continue
			}
			value := strings.TrimSpace(strings.Join(headers.Values(name), ","))
			note := context.interpret(strings.ToLower(name), value)
			if name == d.condition {
				note = headerDoc(name)
			}
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				context.tip(uikit.BodyStrong(name), name, value)
				uikit.Small(cmp.Or(note, headerDoc(name))).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

func (links *fieldLinks) cacheEvidenceView(t *ui.Theme, d cacheDecision) {
	hint := locales.CacheAnonymous()
	for _, e := range d.evidence {
		if e.provider != "" {
			hint = locales.CacheSignal()
			break
		}
	}
	uikit.BodyStrong(locales.CacheEvidence())
	uikit.Small(hint).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	for _, e := range d.evidence {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
				uikit.BodyStrong(e.field).Style(s.SingleLine(true), s.Shrink(1))
				if e.provider != "" {
					uikit.Badge(e.provider, s.Palette.TextMuted)
				}
				if e.result != "" {
					uikit.Badge(e.result, s.Palette.Text)
				}
			})
			uikit.Small(e.note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			if len(e.layers) > 0 {
				links.cacheLayerView(t, e.layers)
			}
		})
	}
}

func cacheLink(t *ui.Theme, solid, arrows bool, caption string, ink s.Color) {
	ui.Box().Style(s.Width(s.Percent(15)), s.Height(uikit.HeightBar), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
		step := min(t.Space(uikit.SpaceXS), r.W/5)
		if step <= 0 {
			return
		}
		line := func(y float32, back bool, color s.Color) {
			if solid {
				p.Line(r.X, y, r.X+r.W, y, uikit.HairlineWidth, color)
			} else {
				for x := float32(0); x < r.W; x += 2 * step {
					p.Line(r.X+x, y, r.X+min(x+step, r.W), y, uikit.HairlineWidth, color)
				}
			}
			if arrows {
				x, dx := r.X+r.W, -step
				if back {
					x, dx = r.X, step
				}
				var tip ui.Path
				tip.MoveTo(x+dx, y-step)
				tip.LineTo(x, y)
				tip.LineTo(x+dx, y+step)
				p.StrokePath(&tip, uikit.HairlineWidth, color)
			}
		}
		if !arrows {
			// A hop that was not observed is a drawn line, fainter than the
			// ones that were.
			line(r.Y+r.H/2, false, s.Palette.TextMuted.Alpha(.55))
			return
		}
		forward := s.Palette.TextMuted
		if solid {
			forward = uikit.P.Info
		}
		line(r.Y+r.H/5, false, forward)
		line(r.Y+r.H*4/5, true, ink)
	}).Children(func() {
		if caption != "" {
			uikit.Meta(caption).Style(s.SingleLine(true), s.Ellipsis("…"))
		}
	})
}
