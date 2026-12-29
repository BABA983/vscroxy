package app

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type corsRule struct {
	field, value, explanation string
	plain, credentialed       bool
}

type corsAnalysis struct {
	stage, description string
	rules              []corsRule
}

func corsTokens(h http.Header, field string) []string {
	var tokens []string
	for _, line := range h.Values(field) {
		for token := range strings.SplitSeq(line, ",") {
			if token = strings.TrimSpace(token); token != "" {
				tokens = append(tokens, token)
			}
		}
	}
	return tokens
}

// Fetch credentials mode isn't a wire field. Evaluate both modes independently.
func analyzeCORS(method, target string, status int, req, res http.Header) corsAnalysis {
	var a corsAnalysis
	if status == 0 {
		return a
	}
	origin := strings.TrimSpace(req.Get("Origin"))
	requested := strings.TrimSpace(req.Get("Access-Control-Request-Method"))
	preflight := method == "OPTIONS" && requested != "" && origin != ""
	if !preflight {
		if mode := req.Get("Sec-Fetch-Mode"); mode != "" && mode != "cors" {
			return a
		}
		from, err := url.Parse(origin)
		to, targetErr := url.Parse(target)
		if err == nil && targetErr == nil && from.Host != "" && diagnosticOrigin(from) == diagnosticOrigin(to) {
			return a
		}
	}
	allowed := strings.TrimSpace(strings.Join(res.Values("Access-Control-Allow-Origin"), ","))
	if origin == "" {
		if allowed != "" {
			a.stage = locales.CorsResponse()
			a.description = locales.CorsNoOrigin()
		}
		return a
	}
	a.stage, a.description = locales.CorsResponse(), locales.CorsActual()
	if preflight {
		a.stage, a.description = locales.CorsPreflight()+" · OPTIONS → "+requested, locales.CorsIntro()
		ok := status >= 200 && status < 300
		a.rules = append(a.rules, corsRule{"OPTIONS", strconv.Itoa(status), locales.CorsStatusRule(), ok, ok})
	}
	exact := allowed == origin && len(res.Values("Access-Control-Allow-Origin")) == 1 && !strings.Contains(origin, ",")
	a.rules = append(a.rules, corsRule{"Allow-Origin", origin + " → " + cmp.Or(allowed, locales.CorsMissing()), locales.CorsOriginRule(), exact || allowed == "*", exact})
	if preflight {
		methods := corsTokens(res, "Access-Control-Allow-Methods")
		ok := requested == "GET" || requested == "HEAD" || requested == "POST" || slices.Contains(methods, requested)
		a.rules = append(a.rules, corsRule{"Allow-Methods", requested + " → " + cmp.Or(strings.Join(methods, ", "), locales.CorsMissing()), locales.CorsMethodRule(), ok || slices.Contains(methods, "*"), ok})
		names := corsTokens(req, "Access-Control-Request-Headers")
		if len(names) > 0 {
			fields := corsTokens(res, "Access-Control-Allow-Headers")
			listed := make(map[string]bool, len(fields))
			for _, field := range fields {
				listed[strings.ToLower(field)] = true
			}
			plain, with := true, true
			for _, name := range names {
				if !listed[strings.ToLower(name)] {
					with = false
					if !listed["*"] || strings.EqualFold(name, "Authorization") {
						plain = false
					}
				}
			}
			a.rules = append(a.rules, corsRule{"Allow-Headers", strings.Join(names, ", ") + " → " + cmp.Or(strings.Join(fields, ", "), locales.CorsMissing()), locales.CorsHeadersRule(), plain, with})
		}
	}
	creds := strings.TrimSpace(strings.Join(res.Values("Access-Control-Allow-Credentials"), ","))
	a.rules = append(a.rules, corsRule{"Allow-Credentials", cmp.Or(creds, locales.CorsMissing()), locales.CorsCredentialsRule(), true, creds == "true"})
	return a
}

func (card *insight) corsView(method, target string, status int, req, res http.Header) {
	a := analyzeCORS(method, target, status, req, res)
	if a.stage == "" {
		return
	}
	plain, with := true, true
	for _, r := range a.rules {
		plain = plain && r.plain
		with = with && r.credentialed
	}
	verdict, ink := locales.CorsMatch(), s.Palette.Success
	card.sentence, card.kind = locales.LearnCorsYes(), locales.FindingCalculated()
	switch {
	case len(a.rules) == 0:
		verdict, ink = locales.Unknown(), s.Palette.TextMuted
		card.sentence, card.kind = "", locales.FindingUnknown()
	case !plain:
		verdict, ink = locales.CorsMismatch(), s.Palette.Danger
		card.sentence = locales.LearnCorsNo()
	case !with:
		verdict, ink = locales.CorsDepends(), s.Palette.Warning
		card.sentence = locales.LearnCorsPlain()
	}
	card.describe(globeIcon, "CORS", a.stage, verdict, ink, func(links *fieldLinks) {
		uikit.Small(a.description).Style(s.Width(s.Fill))
		if len(a.rules) == 0 {
			return
		}
		result := func(ok bool) (string, s.Color) {
			if ok {
				return "✓  " + locales.CorsMatch(), s.Palette.Success
			}
			return "×  " + locales.CorsMismatch(), s.Palette.Danger
		}
		ruleResult := func(r corsRule, credentialed bool) (string, s.Color, *ui.SVG) {
			if !credentialed && r.field == "Allow-Credentials" {
				return "—", s.Palette.TextMuted, checkWaitIcon
			}
			pass := r.plain
			if credentialed {
				pass = r.credentialed
			}
			label, ink := result(pass)
			if pass {
				return label, ink, checkPassIcon
			}
			return label, ink, checkFailIcon
		}
		mode := ui.NewSignal(false)
		fields := make([]*fieldLink, len(a.rules))
		reveal := make([]func(), len(a.rules))
		requests := map[string]string{"Allow-Origin": "Origin", "Allow-Methods": "Access-Control-Request-Method", "Allow-Headers": "Access-Control-Request-Headers"}
		for j, r := range a.rules {
			if r.field == "OPTIONS" {
				continue
			}
			name := "Access-Control-" + r.field
			fields[j] = links.fields(requests[r.field], name)
			if fields[j] == nil {
				fields[j] = &fieldLink{name: name, value: locales.CorsMissing()}
			}
		}
		gap := uikit.SpaceM
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			for i, name := range []string{locales.CorsNoCredentials(), locales.CorsWithCredentials()} {
				active := func() bool { return mode.Get() == (i == 1) }
				label, color := result([]bool{plain, with}[i])
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					uikit.RowButton(name).Checked(active).Style(s.Direction(s.Vertical), s.Gap(gap), s.Padding(gap), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Palette.Border), s.When(active, s.Background(uikit.P.Window), s.BorderColor(s.Palette.TextMuted)), s.Hover(s.Background(uikit.WashHover))).OnClick(func() { mode.Set(i == 1) }).Children(func() {
						uikit.Small(name)
						ui.Row().Style(s.Width(s.Fill), s.MaxWidth(uikit.WidthPicker), s.Justify(s.Center)).Children(func() {
							for j, r := range a.rules {
								if j > 0 {
									ui.Box().Style(s.Grow(1), s.MaxWidth(uikit.HeightTabs), s.Height(uikit.HairlineWidth), s.Background(s.Palette.Border))
								}
								verdict, ink, icon := ruleResult(r, i == 1)
								uikit.RowIconButton(name+" · "+r.field, r.field+" · "+verdict, icon).Style(s.TextColor(ink), s.Hover(s.TextColor(ink))).OnHover(links.preview(fields[j])).OnClick(func() { mode.Set(i == 1); reveal[j]() })
							}
						})
						uikit.BodyStrong(label).Style(s.TextColor(color))
					})
				})
			}
		})
		for j, r := range a.rules {
			reveal[j] = links.row(r.field, fields[j], func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					uikit.BodyStrong(r.field).Style(s.SingleLine(true), s.Ellipsis("…"))
					uikit.Tip(uikit.Meta(r.value).Style(s.SingleLine(true), s.Ellipsis("…")), r.value)
				})
				ui.DynamicOn(mode.Get, func(credentialed bool) {
					label, color, _ := ruleResult(r, credentialed)
					uikit.Badge(label, color)
				})
			}, func() {
				uikit.Small(r.explanation).Style(s.Width(s.Fill))
			})
		}
	})
}
