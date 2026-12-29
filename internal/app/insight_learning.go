package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/playground"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// Only the selected exchange participates. Never load a body, decode a token,
// or search earlier captures to decide whether to show a hint.
func responseLesson(r *capture.Flow) (string, string) {
	if r == nil || r.Status == 0 {
		return "", ""
	}
	method, target, req := finalRequest(r)
	res := r.ResponseHeader
	code := strconv.Itoa(r.Status)
	switch r.Status {
	case 401, 407:
		return "auth", locales.LearnAuth(code)
	case 304:
		return "conditional", locales.Learn304()
	case 412:
		return "conditional", locales.Learn412()
	case 428:
		return "conditional", locales.Learn428()
	}
	if res.Get("Retry-After") != "" {
		clock, _ := inspect.ResponseClock(res, r.At)
		if delay, _, ok := inspect.RetryDelay(res, clock); ok {
			return "ratelimit", locales.LearnRetry(code, strconv.FormatInt(delay, 10))
		}
	}
	if r.Status == 429 {
		return "ratelimit", locales.FindingLimited()
	}
	var card insight
	if redirectRule(r.Status) != "" || len(r.Redirects) > 0 {
		card.redirectView(method, target, r.Status, res, r.Redirects)
		if card.body != nil {
			return "redirects", card.sentence
		}
	}
	if req.Get("Origin") != "" {
		card.corsView(method, target, r.Status, req, res)
		if card.sentence != "" {
			return "cors", card.sentence
		}
	}
	for _, name := range []string{"If-Match", "If-Unmodified-Since", "If-None-Match", "If-Modified-Since"} {
		if req.Get(name) != "" {
			return "conditional", locales.LearnCondition(name)
		}
	}
	if r.Status == 206 || r.Status == 416 {
		if span := inspect.ByteRanges(method, r.Status, req, res).Span; span != nil {
			return "range", rangeSentence(span)
		}
		return "range", locales.LearnRangeStatus(code)
	}
	if res.Get("Cache-Control") != "" || res.Get("ETag") != "" || res.Get("Cache-Status") != "" || res.Get("CF-Cache-Status") != "" || res.Get("X-Cache") != "" || res.Get("X-Vercel-Cache") != "" {
		if d := analyzeCache(method, r.Status, req, res); d.summary != "" {
			if text, kind := d.headline(res); kind != locales.FindingUnknown() {
				return "cache", text
			}
		}
	}
	if res.Get("Set-Cookie") != "" {
		card.cookieScopeView(target, res)
		if card.body != nil {
			return "cookies", card.sentence
		}
	}
	if r.Status >= 200 && r.Status != 204 && r.Status != 205 && method != "HEAD" && method != "CONNECT" {
		if res.Get("Content-Encoding") != "" {
			card.transferView(r)
			if card.body != nil {
				return "compression", card.sentence
			}
		}
		if res.Get("Content-Language") != "" || strings.Contains(req.Get("Accept"), ";q=") {
			card.negotiationView(req, res)
			if card.body != nil && card.summary != "" {
				return "negotiation", card.sentence
			}
		}
	}
	if policy := inspect.BrowserPolicies(target, res); len(policy.Rules) > 0 {
		return "policy", locales.LearnPolicy(strconv.Itoa(len(policy.Rules)))
	}
	if e := r.Conn.Security; e != nil && (e.Client != nil || e.Server != nil || e.Direct != nil) {
		return "tls", locales.LearnTls()
	}
	if r.Timing != nil && r.Timing.Reused {
		return "connection", locales.LearnReused()
	}
	return "", ""
}

func (a *app) responseHint(r *capture.Flow, open func(string)) {
	if a.hideInsightHints {
		return
	}
	key, text := responseLesson(r)
	if text == "" {
		return
	}
	uikit.RowButton(text).Style(s.Width(s.Fill), s.Height(uikit.HeightRow), s.Padding(0, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Background(uikit.P.Window), s.Hover(s.Background(uikit.WashHover))).OnClick(act(func() { open(key) })).Children(func() {
		ui.Icon(lucide.Lightbulb()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(uikit.P.Info))
		uikit.Tip(uikit.Small(text).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), text)
		ui.Icon(lucide.ChevronRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
	})
}

var insightReading = map[string]struct {
	why func() string
	url string
}{
	"cache":       {locales.WhyCache, "https://www.rfc-editor.org/rfc/rfc9111.html#section-4.2"},
	"conditional": {locales.WhyConditional, "https://www.rfc-editor.org/rfc/rfc9110.html#section-13"},
	"cors":        {locales.WhyCors, "https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS"},
	"cookies":     {locales.WhyCookies, "https://www.rfc-editor.org/rfc/rfc6265.html#section-5.3"},
	"redirects":   {locales.WhyRedirects, "https://www.rfc-editor.org/rfc/rfc9110.html#section-15.4"},
	"compression": {locales.WhyCompression, "https://www.rfc-editor.org/rfc/rfc9110.html#section-8.4"},
	"negotiation": {locales.WhyNegotiation, "https://www.rfc-editor.org/rfc/rfc9110.html#section-12"},
	"auth":        {nil, "https://www.rfc-editor.org/rfc/rfc9110.html#section-11"},
	"connection":  {locales.WhyConnection, "https://www.rfc-editor.org/rfc/rfc9110.html#section-7.3"},
	"range":       {locales.WhyRange, "https://www.rfc-editor.org/rfc/rfc9110.html#section-14"},
	"policy":      {locales.WhyPolicy, "https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CSP"},
	"ratelimit":   {nil, "https://www.rfc-editor.org/rfc/rfc6585.html#section-4"},
	"tls":         {locales.WhyTls, "https://www.rfc-editor.org/rfc/rfc8446.html#section-2"},
	"quic":        {locales.WhyQuic, "https://www.rfc-editor.org/rfc/rfc9000.html#section-1"},
	"history":     {locales.WhyHistory, "https://www.rfc-editor.org/rfc/rfc9110.html#section-9.2.2"},
	"graphql":     {nil, "https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Status/200"},
}

func (a *app) insightActions(card *insight) {
	reading, ok := insightReading[card.key]
	if !ok {
		return
	}
	ui.Divider()
	uikit.BodyStrong(locales.LearnWhy())
	if card.finding != nil {
		uikit.Small(card.finding.learn).Style(s.Width(s.Fill))
	} else if reading.why != nil {
		uikit.Small(reading.why()).Style(s.Width(s.Fill))
	}
	prefix := playground.IDPrefix + "learn-" + card.key + "-"
	label := ""
	if slices.ContainsFunc(a.requests, func(r savedRequest) bool { return strings.HasPrefix(r.ID, prefix) }) {
		label = locales.LearnTry()
	} else if _, loaded := a.playgroundPath(); !loaded && slices.ContainsFunc(playgroundOrder(), func(id string) bool { return strings.HasPrefix(id, prefix) }) {
		label = locales.LearnAdd()
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceM), s.Wrap(true)).Children(func() {
		if label != "" {
			uikit.CompactButton(label).OnClick(act(func() { a.openLesson(prefix) }))
		}
		uikit.LinkButton(locales.LearnRead()).OnClick(func() { ui.Current().OpenURL(reading.url) })
	})
	if card.finding != nil {
		uikit.BodyStrong(locales.LearnMore())
		uikit.Small(locales.NextStep(card.finding.next)).Style(s.Width(s.Fill))
	}
}
