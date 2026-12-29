package app

import (
	"bytes"
	"net/http"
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

func sendChange(old, current *experimentRecord) string {
	x, y := old.Exchange, current.Exchange
	if x == nil || y == nil || x.Status == 0 || y.Status == 0 {
		return ""
	}
	if x.Status != y.Status {
		return locales.SendStatus(strconv.Itoa(x.Status), strconv.Itoa(y.Status))
	}
	limit := func(h http.Header) (int64, bool) {
		return cacheLifetime(splitHeaderList(strings.ToLower(strings.Join(h.Values("Cache-Control"), ","))), "max-age")
	}
	before, okBefore := limit(x.ResponseHeader)
	after, okAfter := limit(y.ResponseHeader)
	if okBefore && okAfter && before >= 0 && after >= 0 && before != after {
		return locales.SendFreshness(strconv.FormatInt(before, 10), strconv.FormatInt(after, 10))
	}
	const origin = "Access-Control-Allow-Origin"
	if (x.ResponseHeader.Get(origin) == "") != (y.ResponseHeader.Get(origin) == "") {
		if y.ResponseHeader.Get(origin) != "" {
			return locales.SendOriginAdded()
		}
		return locales.SendOriginRemoved()
	}
	// Never read spill files or echo arbitrary values into the hint.
	switch {
	case x.ResponseBodySize != y.ResponseBodySize || old.ResponseBodyFile == "" && current.ResponseBodyFile == "" && !bytes.Equal(old.ResponseBody, current.ResponseBody):
		return locales.SendResponseChanged()
	case stableHeaders(x.ResponseHeader) != stableHeaders(y.ResponseHeader):
		return locales.SendHeadersChanged()
	case x.RequestBodySize != y.RequestBodySize || old.RequestBodyFile == "" && current.RequestBodyFile == "" && !bytes.Equal(old.RequestBody, current.RequestBody):
		return locales.SendRequestBodyChanged()
	case redactReproHeaders(stableHeaders(x.RequestHeader)) != redactReproHeaders(stableHeaders(y.RequestHeader)):
		return locales.SendRequestHeadersChanged()
	}
	return ""
}

func (a *app) sendHint(d *requestDocument) (string, func()) {
	if d == nil || d.sentRun == "" || d.composeWaiting || d.response == nil {
		return "", nil
	}
	current := a.experiments.record(d.experimentID)
	if current == nil || current.RunKey != d.sentRun {
		return "", nil
	}
	for i := range a.experiments.log.Records {
		old := &a.experiments.log.Records[i]
		if old.ID < current.ID && old.belongsTo(current.DraftKey, current.Draft.ID) {
			left, right := runTarget(*old), runTarget(*current)
			return sendChange(old, current), func() { a.compareTwo(left, right) }
		}
	}
	return "", nil
}

func hintButton(text, tip string, icon *ui.SVG, click func()) {
	uikit.Tip(uikit.RowButton(text), tip).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Height(uikit.HeightRow), s.Padding(0, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Hover(s.Background(uikit.WashHover))).OnClick(act(click)).Children(func() {
		ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(uikit.P.Info))
		uikit.Small(text).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		ui.Icon(lucide.ChevronRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
	})
}

func responseHint(lesson string, open func(), change string, compare func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(uikit.HeightRow), s.Background(uikit.P.Window)).Children(func() {
		if change != "" {
			hintButton(change, locales.CompareTwo()+" · "+change, lucide.GitCompare(), compare)
		}
		hintButton(lesson, lesson, lucide.Lightbulb(), open)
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
			uikit.CompactButton(label, hintIcon).OnClick(act(func() { a.openLesson(prefix) }))
		}
		uikit.LinkButton(locales.LearnRead(), openIcon).OnClick(func() { ui.Current().OpenURL(reading.url) })
	})
	if card.finding != nil {
		uikit.BodyStrong(locales.LearnMore())
		uikit.Small(locales.NextStep(card.finding.next)).Style(s.Width(s.Fill))
	}
}
