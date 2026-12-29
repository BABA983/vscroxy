package app

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type insight struct {
	key                   string
	sentence, kind        string
	details               func(*fieldLinks)
	icon                  *ui.SVG
	title, summary, badge string
	ink                   s.Color
	body                  func(*fieldLinks)
	hops                  []*fieldLink
	layers                []cacheLayer
	wire, decoded         int
	fields                string
	preview               string
	weights               []string
	finding               *finding
}

func (card *insight) describe(icon *ui.SVG, title, summary, badge string, ink s.Color, body func(*fieldLinks)) {
	card.icon, card.title, card.summary, card.badge, card.ink, card.body = icon, title, summary, badge, ink, body
}

type insightJump struct {
	topic, field string
	index        int
	back         func()
}

func (a *app) responseInsights(r *capture.Flow, width float32, jump insightJump) {
	if r == nil || r.Status == 0 {
		uikit.Hint(locales.NoResponseYet()).Style(s.Padding(uikit.SpaceL))
		return
	}
	cards, req := responseTopics(r)
	a.insightPage(width, cards, req, r.ResponseHeader, r.Status, jump)
}

func finalRequest(r *capture.Flow) (string, string, http.Header) {
	if n := len(r.Redirects); n > 0 {
		last := r.Redirects[n-1]
		return last.Method, last.URL, last.PolicyHeader
	}
	return r.Method, r.URL, r.RequestHeader
}

func responseTopics(r *capture.Flow) ([]*insight, http.Header) {
	method, target, req := finalRequest(r)
	status, res, steps := r.Status, r.ResponseHeader, r.Redirects
	cache := insight{key: "cache", fields: "Cache-Control Vary ETag If-None-Match If-Modified-Since Last-Modified Expires CDN-Cache-Control Cloudflare-CDN-Cache-Control Surrogate-Control"}
	transfer := insight{key: "compression", fields: "Content-Encoding Content-Length Transfer-Encoding"}
	cors := insight{key: "cors", fields: "Origin Access-Control-Request-Method Access-Control-Request-Headers Access-Control-Allow-Origin Access-Control-Allow-Credentials Access-Control-Allow-Methods Access-Control-Allow-Headers Access-Control-Max-Age Access-Control-Expose-Headers"}
	negotiation := insight{key: "negotiation", fields: "Accept Accept-Language Accept-Encoding Content-Type Content-Language Content-Encoding Vary"}
	cookie := insight{key: "cookies", fields: "Set-Cookie"}
	redirect := insight{key: "redirects", fields: "Location"}
	cache.cacheDecisionView(method, status, req, res)
	redirect.redirectView(method, target, status, res, steps)
	cors.corsView(method, target, status, req, res)
	cookie.cookieScopeView(target, res)
	if status >= 200 && status != 204 && status != 205 && status != 304 && method != "HEAD" && method != "CONNECT" {
		negotiation.negotiationView(req, res)
		transfer.transferView(r)
	}
	cards := responseFindings(r, method, target, req)
	for _, card := range []*insight{&cache, &transfer, &cors, &negotiation, &cookie, &redirect} {
		if card.body != nil {
			cards = append(cards, card)
		}
	}
	return append(cards, exchangeTopics(r, method, target, req)...), req
}

// Build the index from this exchange's available topics, not a static list of
// header names. An encoding can have both transfer and negotiation evidence.
func responseLinks(r *capture.Flow, navigate func(insightJump)) func(string, string, int, *ui.Menu) {
	if r.Status == 0 {
		return nil
	}
	cards, _ := responseTopics(r)
	byField := make(map[string][]*insight)
	for _, card := range cards {
		for name := range strings.FieldsSeq(card.fields) {
			switch name {
			case "Authorization", "If-Match", "If-Unmodified-Since", "If-Range", "Range", "If-None-Match", "If-Modified-Since", "Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers", "Accept", "Accept-Language", "Accept-Encoding":
				continue
			}
			key := http.CanonicalHeaderKey(name)
			if len(r.ResponseHeader[key]) > 0 {
				byField[key] = append(byField[key], card)
			}
		}
	}
	// Keep the source positions even when search filters out preceding lines.
	type lineKey struct{ name, value string }
	positions := make(map[lineKey][]int)
	for _, name := range []string{"Set-Cookie", "Cache-Status"} {
		pos := 0
		for _, line := range r.ResponseHeader.Values(name) {
			if pos >= 16 {
				break
			}
			count := 1
			if name == "Set-Cookie" {
				if _, err := http.ParseSetCookie(line); err != nil {
					continue
				}
			} else {
				count = len(parseCacheLayers([]string{line}))
			}
			k := lineKey{name, line}
			positions[k] = append(positions[k], pos)
			pos += count
		}
	}
	return func(key, raw string, index int, menu *ui.Menu) {
		for _, card := range byField[http.CanonicalHeaderKey(key)] {
			label := key + " · " + card.title
			if key == "Set-Cookie" || key == "Cache-Status" {
				matches := positions[lineKey{key, raw}]
				if index >= len(matches) {
					continue
				}
				index = matches[index]
				if len(r.ResponseHeader.Values(key)) > 1 {
					label += " #" + strconv.Itoa(index+1)
				}
			} else {
				index = 0
			}
			open := act(func() { navigate(insightJump{topic: card.key, field: key, index: index}) })
			title := locales.ProtocolInsights() + " · " + card.title
			if menu != nil {
				menu.Item(title).OnClick(open)
			} else {
				uikit.RowIconButton(label, title, card.icon).Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text))).OnClick(open)
			}
		}
	}
}

func redirectAddress(base *url.URL, raw string) *url.URL {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	u, err := base.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
	return u
}

func redirectRule(status int) string {
	switch status {
	case 301, 302:
		return locales.RedirectMayChange()
	case 303:
		return locales.RedirectSeeOther()
	case 307, 308:
		return locales.RedirectPreserve()
	}
	return ""
}

func (card *insight) redirectView(method, target string, status int, res http.Header, steps []capture.RedirectStep) {
	rule := redirectRule(status)
	if rule == "" && len(steps) == 0 {
		return
	}
	base := redirectAddress(&url.URL{}, target)
	if base == nil {
		return
	}
	badge, ink, note := locales.RedirectObserved(), s.Palette.Success, locales.RedirectNote()
	if len(steps) == 0 {
		steps = []capture.RedirectStep{{Method: method, URL: base.String(), Status: status}}
	}
	if rule != "" {
		badge, ink, note = locales.RedirectProposed(), s.Palette.Warning, locales.RedirectMissing()
		if locations := res.Values("Location"); len(locations) == 1 {
			if next := redirectAddress(base, locations[0]); next != nil {
				steps = append(steps, capture.RedirectStep{URL: next.String()})
				note = rule + " " + locales.RedirectUnconfirmed()
			}
		}
	}
	var codes []string
	for i, step := range steps {
		if step.Status != 0 {
			codes = append(codes, strconv.Itoa(step.Status))
		}
		if step.Location != "" {
			card.hops = append(card.hops, &fieldLink{name: "Location", value: step.Location, response: http.Header{"Location": {step.Location}}, hop: i + 1, status: step.Status})
		}
	}
	card.sentence = locales.LearnRedirect(strings.Join(codes, " → "))
	if rule != "" {
		card.kind = locales.FindingInferred()
	}
	card.describe(lucide.Route(), locales.Redirects(), strings.Join(codes, " → "), badge, ink, func(links *fieldLinks) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			previous := ""
			for i, step := range steps {
				u, _ := url.Parse(step.URL)
				origin := diagnosticOrigin(u)
				color := s.Palette.TextMuted
				if step.Status != 0 {
					color = consoleStatusColor(step.Status)
				}
				insightStop(i, len(steps), steps[len(steps)-1].Status == 0, color, func() {
					var field *fieldLink
					for _, h := range card.hops {
						if h.hop == i+1 {
							field = h
							break
						}
					}
					if i == len(codes)-1 && len(res.Values("Location")) > 0 {
						field = links.fields("", "Location")
					}
					links.row(strconv.Itoa(i+1)+" · "+step.URL, field, func() {
						if step.Status == 0 {
							uikit.Badge("Location", s.Palette.TextMuted)
						} else {
							uikit.Tip(uikit.Badge(strconv.Itoa(step.Status), color), http.StatusText(step.Status))
							uikit.BodyStrong(step.Method).Style(s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"))
						}
						ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							uikit.Tip(uikit.BodyStrong(step.URL).Style(s.SingleLine(true), s.Ellipsis("…")), step.URL)
							if step.Status != 0 {
								uikit.Meta(http.StatusText(step.Status)).Style(s.SingleLine(true), s.Ellipsis("…"))
							} else {
								uikit.Meta(locales.RedirectProposed())
							}
						})
						if previous != "" && previous != origin {
							uikit.Badge(locales.RedirectOriginChange(), uikit.P.Info)
						}
					}, func() {
						uikit.Mono(step.URL).Style(s.Width(s.Fill)).Selectable()
						if step.Status == 0 {
							uikit.Small(locales.RedirectUnconfirmed()).Style(s.Width(s.Fill))
							return
						}
						if i+1 < len(steps) {
							next := steps[i+1]
							ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceM)).Children(func() {
								ui.Icon(lucide.CornerDownRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
								uikit.Mono(next.URL).Style(s.Grow(1), s.MinWidth(0)).Selectable()
							})
						} else {
							uikit.Small(locales.InsightFinalResponse()).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
						}
						if hint := redirectRule(step.Status); hint != "" {
							if i+1 < len(steps) && steps[i+1].Method != "" {
								hint = step.Method + " → " + steps[i+1].Method + "   ·   " + hint
							}
							uikit.Small(hint).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
				previous = origin
			}
		})
		uikit.Small(note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	})
}

func cookieBoundary(c *http.Cookie, u *url.URL) (host, path, kind string) {
	host, kind = u.Hostname(), locales.CookieHostScope()
	if c.Domain != "" {
		host, kind = strings.TrimPrefix(c.Domain, "."), locales.CookieDomainScope()
	}
	path = c.Path
	if !strings.HasPrefix(path, "/") {
		path, _, _ = strings.CutLast(u.EscapedPath(), "/")
		if path == "" {
			path = "/"
		}
		kind += " · " + locales.CookieDefaultPath()
	}
	return host, path, kind
}

func cookieTree(c *http.Cookie, u *url.URL) {
	host, path, kind := cookieBoundary(c, u)
	gap := uikit.SpaceM
	ink := uikit.P.Info
	branch := func(icon *ui.SVG, label, value string) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink))
			uikit.Tip(uikit.Mono(value).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), value)
			uikit.Meta(label).Style(s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"))
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Background(uikit.WashNote(ink)), s.Radius(uikit.RadiusControl), s.Padding(gap), s.Gap(gap)).Children(func() {
		branch(globeIcon, kind, host)
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			ui.Icon(lucide.CornerDownRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(s.Palette.Background), s.Padding(gap), s.Radius(uikit.RadiusControl)).Children(func() {
				branch(lucide.Folder(), locales.Path(), path)
			})
		})
	})
}

func cookieScope(c *http.Cookie, u *url.URL) (scope, life string) {
	host, path, kind := cookieBoundary(c, u)
	scope = host + path + "  ·  " + kind
	switch {
	case c.MaxAge < 0:
		life = locales.CookieRemoval()
	case c.MaxAge > 0:
		life = "Max-Age · " + strconv.Itoa(c.MaxAge) + " s"
	case !c.Expires.IsZero():
		life = c.Expires.UTC().Format(time.RFC1123)
	default:
		life = locales.CookieSessionLife()
	}
	return scope, life
}

func (card *insight) cookieScopeView(target string, res http.Header) {
	cookies, _ := parseResponseCookies(res)
	if len(cookies) == 0 {
		return
	}
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return
	}
	scope, life := "Set-Cookie", locales.CookieCount(len(cookies))
	if len(cookies) == 1 {
		_, life = cookieScope(cookies[0], u)
		scope = locales.CookieHostScope()
		if cookies[0].Domain != "" {
			scope = locales.CookieDomainScope()
		}
	}
	card.sentence = locales.LearnCookies(locales.CookieCount(len(cookies)))
	card.describe(cookieIcon, locales.CookieScopeTitle(), scope, life, uikit.P.Info, func(links *fieldLinks) {
		for i, c := range cookies {
			if i == 16 {
				uikit.Meta(locales.CookieScopeLimit()).Style(s.Width(s.Fill))
				break
			}
			scope, life := cookieScope(c, u)
			ink, icon := uikit.P.Info, lucide.CalendarClock()
			if c.MaxAge < 0 {
				ink, icon = s.Palette.Warning, clearIcon
			} else if c.MaxAge > 0 {
				icon = lucide.Timer()
			} else if c.Expires.IsZero() {
				ink, icon = s.Palette.TextMuted, lucide.Clock3()
			}
			field := links.fields("", "Set-Cookie")
			field.index = i
			field.value = c.Name + "=" + locales.MaskedValue()
			field.response.Set("Set-Cookie", field.value)
			links.row(c.Name, field, func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(uikit.SpaceXS)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(uikit.SpaceM)).Children(func() {
						uikit.Tip(uikit.BodyStrong(c.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), c.Name)
						ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink))
						uikit.Tip(uikit.Small(life).Style(s.TextColor(ink), s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"), s.FontFeatures("tnum")), life)
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceS)).Children(func() {
						ui.Icon(globeIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
						uikit.Tip(uikit.Small(scope).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), scope)
					})
					var flags []string
					if c.Secure {
						flags = append(flags, "Secure")
					}
					if c.HttpOnly {
						flags = append(flags, "HttpOnly")
					}
					if c.SameSite != 0 {
						flags = append(flags, "SameSite="+cookieSameSite(c.SameSite))
					}
					if c.Partitioned {
						flags = append(flags, "Partitioned")
					}
					if len(flags) > 0 {
						ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceS)).Children(func() {
							ui.Icon(lucide.ShieldCheck()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
							uikit.Meta(strings.Join(flags, "  ·  ")).Style(s.Grow(1), s.MinWidth(0))
						})
					}
				})
			}, func() {
				cookieTree(c, u)
				hint := locales.InsightHostOnly()
				if c.Domain != "" {
					hint = locales.InsightDomain()
				}
				uikit.Small(hint).Style(s.Width(s.Fill))
				if c.Secure {
					uikit.Small(locales.CookieSecure()).Style(s.Width(s.Fill))
				}
				if c.HttpOnly {
					uikit.Small(locales.CookieHttpOnly()).Style(s.Width(s.Fill))
				}
				if c.SameSite != 0 {
					uikit.Small(locales.InsightSameSite()).Style(s.Width(s.Fill))
				}
				if c.Partitioned {
					uikit.Small(locales.InsightPartitioned()).Style(s.Width(s.Fill))
				}
			})
		}
		uikit.Small(locales.CookieScopeNote()).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	})
}
