package app

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cacheDecision struct {
	summary, condition, provider, outcome string
	evidence                              []cacheEvidence
	notes                                 []string
	age                                   int64
	windows                               []cacheWindow
}

type cacheEvidence struct {
	field, provider, result, note string
	layers                        []cacheLayer
}

// Keep only recognized labels and interpretations. A trace identifier or an
// arbitrary cache name from the wire must not become a label in the diagram.
func cacheSignals(res http.Header) []cacheEvidence {
	var evidence []cacheEvidence
	for _, field := range []string{"CF-Cache-Status", "X-Vercel-Cache", "X-Cache", "Cache-Status", "CF-Ray", "X-Vercel-Id", "X-Amz-Cf-Id", "Server", "Age"} {
		value := strings.TrimSpace(strings.Join(res.Values(field), ","))
		if value == "" {
			continue
		}
		e := cacheEvidence{field: field}
		switch field {
		case "Cache-Status":
			e.layers = parseCacheLayers(res.Values(field))
			e.result, e.note = cacheLayerSummary(e.layers)
		case "CF-Ray", "X-Vercel-Id", "X-Amz-Cf-Id":
			e.provider = map[string]string{"CF-Ray": "Cloudflare", "X-Vercel-Id": "Vercel", "X-Amz-Cf-Id": "CloudFront"}[field]
			e.note = locales.CacheTrace()
		case "Server":
			if !strings.EqualFold(value, "cloudflare") {
				continue
			}
			e.provider, e.note = "Cloudflare", locales.CacheServerLabel()
		case "Age":
			e.note = (headerContext{}).interpret("age", value)
			if e.note == "" {
				continue
			}
		default:
			result := strings.ToUpper(value)
			switch field {
			case "CF-Cache-Status":
				e.provider = "Cloudflare"
			case "X-Vercel-Cache":
				e.provider = "Vercel"
			case "X-Cache":
				if result == "HIT FROM CLOUDFRONT" || result == "MISS FROM CLOUDFRONT" {
					e.provider = "CloudFront"
					result = strings.TrimSuffix(result, " FROM CLOUDFRONT")
				}
			}
			e.result, e.note = cacheReport(result)
			if e.result == "" {
				e.result, e.note = locales.CacheUnclear(), locales.CacheMultiple()
			}
		}
		evidence = append(evidence, e)
	}
	return evidence
}

type cacheWindow struct {
	scope          string
	lifetime, left int64
}

// A missing or ambiguous lifetime is different from an explicit zero.
func cacheLifetime(parts []string, key string) (int64, bool) {
	var found bool
	var seconds int64
	for _, part := range parts {
		name, value, _ := strings.Cut(part, "=")
		if strings.TrimSpace(name) != key {
			continue
		}
		n, err := strconv.ParseUint(value, 10, 63)
		if found || err != nil {
			return -1, true
		}
		seconds, found = int64(n), true
	}
	return seconds, found
}

func analyzeCache(method string, status int, req, res http.Header) cacheDecision {
	var d cacheDecision
	if status == 0 || (method != "GET" && method != "HEAD") {
		return d
	}
	switch {
	case req.Get("If-None-Match") != "":
		d.condition = "If-None-Match"
	case req.Get("If-Modified-Since") != "":
		d.condition = "If-Modified-Since"
	}
	requestPolicy := splitHeaderList(strings.ToLower(strings.Join(req.Values("Cache-Control"), ",")))
	stop := slices.Contains(requestPolicy, "no-store")
	if stop {
		d.notes = append(d.notes, locales.CacheRequestStop())
	} else if slices.Contains(requestPolicy, "no-cache") {
		d.notes = append(d.notes, locales.CacheRequestCheck())
	}
	d.evidence = cacheSignals(res)
	var reports int
	var reportNote string
	var mixed bool
	for _, e := range d.evidence {
		if e.provider != "" {
			mixed = mixed || (d.provider != "" && d.provider != e.provider)
			d.provider = e.provider
		}
		if e.result != "" {
			reports++
			d.outcome, reportNote = e.result, e.note
			// A generic result cannot be attributed to a separate provider hint.
			mixed = mixed || e.provider == ""
		}
	}
	if mixed {
		d.provider = ""
	}
	if reports > 1 {
		d.outcome, reportNote = locales.CacheUnclear(), locales.CacheReports()
	}
	if reports > 0 {
		d.notes = append(d.notes, reportNote)
	} else if d.provider != "" {
		d.notes = append(d.notes, locales.CacheSignal())
	}
	policy := strings.Join(res.Values("Cache-Control"), ",")
	parts := splitHeaderList(strings.ToLower(policy))
	has := func(key string) bool { return slices.Contains(parts, key) }
	targeted := res.Get("CDN-Cache-Control") != "" || res.Get("Cloudflare-CDN-Cache-Control") != "" || res.Get("Surrogate-Control") != ""
	validator := res.Get("ETag") != "" || res.Get("Last-Modified") != ""
	if status != 304 && d.condition == "" && len(d.evidence) == 0 && len(d.notes) == 0 && !validator && !targeted && policy == "" && res.Get("Expires") == "" {
		return d
	}
	d.summary = locales.CachePolicy()
	if stop {
		d.summary = locales.CacheNoStorage()
	}
	switch {
	case has("no-store"):
		d.summary = locales.CacheNoStorage()
		d.notes = append(d.notes, locales.FieldNoStore())
	case has("no-cache"):
		d.summary = locales.CacheCheck()
		d.notes = append(d.notes, locales.FieldNoCache())
	case has("private"):
		d.summary = locales.CachePrivateOnly()
		d.notes = append(d.notes, locales.FieldPrivate())
	}
	if status == 304 {
		d.summary = locales.CacheNotModified()
		d.notes = append(d.notes, locales.CacheValidated())
	} else if validator && !stop && !has("no-store") && d.outcome == "" {
		d.notes = append(d.notes, locales.CacheValidator())
	}
	if targeted {
		d.notes = append(d.notes, locales.CacheOtherPolicy())
	}
	if res.Get("Vary") == "*" {
		d.notes = append(d.notes, locales.FieldVaryAll())
	}
	if len(d.notes) == 0 {
		d.notes = append(d.notes, locales.CacheNoProof())
	}
	// Compare the age reported on the wire, not elapsed wall time since capture.
	age, err := strconv.ParseUint(strings.TrimSpace(strings.Join(res.Values("Age"), ",")), 10, 63)
	if err != nil || stop || has("no-store") || has("no-cache") || res.Get("Vary") == "*" || (status != 200 && status != 304) {
		if err != nil && !stop && !has("no-store") && !has("no-cache") && !has("private") {
			if note := cacheDirectives(policy, false); note != "" {
				d.notes = append(d.notes, note)
			}
		}
		return d
	}
	d.age = int64(age)
	add := func(scope string, n int64, ok bool) {
		if ok && n >= 0 {
			d.windows = append(d.windows, cacheWindow{scope, n, max(0, n-d.age)})
		}
	}
	n, ok := cacheLifetime(parts, "max-age")
	add(locales.CachePrivateScope(), n, ok)
	if !targeted && !has("private") {
		if shared, present := cacheLifetime(parts, "s-maxage"); present {
			n, ok = shared, true
		}
		add(locales.CacheSharedScope(), n, ok)
	}
	return d
}

func (card *insight) cacheDecisionView(method string, status int, req, res http.Header) {
	d := analyzeCache(method, status, req, res)
	if d.summary == "" {
		return
	}
	gap := uikit.SpaceM
	pal := &uikit.P
	ink := pal.Info
	switch d.outcome {
	case "HIT", "REVALIDATED":
		ink = pal.Success
	case "MISS", "STALE", "BYPASS":
		ink = s.Palette.Warning
	case "":
		ink = s.Palette.TextMuted
	}
	for _, e := range d.evidence {
		card.fields += " " + e.field
		if len(e.layers) > 0 {
			card.layers = e.layers
		}
	}
	card.sentence, card.kind = d.headline(res)
	if d.summary == locales.CachePolicy() {
		card.preview = card.sentence
		if len(d.windows) > 0 {
			card.preview = locales.CacheLeft(strconv.FormatInt(d.windows[0].left, 10))
		}
	}
	card.describe(layersIcon, locales.CacheDecision(), d.summary, d.outcome, ink, func(links *fieldLinks) {
		links.cacheRoute(d, method, status, req, res, ink)
		if len(d.windows) == 0 {
			return
		}
		uikit.Meta(locales.CacheFreshness() + " · " + strconv.FormatInt(d.age, 10) + " s").Style(s.Width(s.Fill))
		for _, w := range d.windows {
			field := links.fields("", "Cache-Control Age")
			uikit.RowButton(w.scope).Style(s.Padding(0), s.Gap(gap), s.Hover(s.Background(uikit.WashHover))).OnHover(links.preview(field)).OnClick(func() { links.pinned.Set(field) }).Children(func() {
				uikit.Small(w.scope)
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(uikit.SpaceS), s.Background(s.Palette.Border), s.Radius(uikit.RadiusInner)).Children(func() {
					if w.left > 0 {
						ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(100*float32(w.left)/float32(w.lifetime))), s.Radius(uikit.RadiusInner), s.Background(pal.Success))
					}
				})
				left := locales.CacheExpired()
				if w.left > 0 {
					left = locales.CacheLeft(strconv.FormatInt(w.left, 10))
				}
				ui.Row().Style(s.Width(uikit.WidthNarrow), s.Justify(s.End)).Children(func() {
					label := left + " / " + strconv.FormatInt(w.lifetime, 10) + " s"
					uikit.Tip(uikit.Small(label).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.Shrink(1), s.Ellipsis("…")), label)
				})
			})
		}
	})
}

func (d cacheDecision) headline(res http.Header) (string, string) {
	observed := locales.FindingObserved()
	switch d.summary {
	case locales.CacheNotModified():
		return locales.Learn304(), observed
	case locales.CacheNoStorage():
		return locales.LearnStore(), observed
	case locales.CacheCheck():
		return locales.LearnCheck(), observed
	case locales.CachePrivateOnly():
		return locales.LearnPrivate(), observed
	}
	if len(d.windows) > 0 && d.windows[0].scope == locales.CachePrivateScope() {
		w := d.windows[0]
		if w.left > 0 {
			return locales.LearnFresh(strconv.FormatInt(w.left, 10)), locales.FindingCalculated()
		}
		return locales.LearnStale(strconv.FormatInt(w.lifetime, 10)), locales.FindingCalculated()
	}
	switch d.outcome {
	case "HIT":
		return locales.LearnHit(), observed
	case "MISS":
		return locales.LearnMiss(), observed
	}
	if n, ok := cacheLifetime(splitHeaderList(strings.ToLower(strings.Join(res.Values("Cache-Control"), ","))), "max-age"); ok && n >= 0 {
		return locales.LearnLifetime(strconv.FormatInt(n, 10)), observed
	}
	if res.Get("ETag") != "" {
		return locales.LearnTag(), observed
	}
	return locales.LearnPolicyOnly(), locales.FindingUnknown()
}
