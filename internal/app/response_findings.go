package app

import (
	"cmp"
	"net/http"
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

type finding struct {
	kind, learn, next string
	facts             []string
	evidence          []string
}

func (f *finding) body(*fieldLinks) {
	for _, line := range f.facts {
		uikit.Small(line).Style(s.Width(s.Fill))
	}
	ui.Divider()
	uikit.BodyStrong(locales.LearnMore())
	uikit.Small(f.learn).Style(s.Width(s.Fill))
	uikit.BodyStrong(locales.NextStep(f.next)).Style(s.Width(s.Fill))
}

func responseFindings(t *ui.Theme, r *capture.Flow, method, target string, req http.Header) []*insight {
	var cards []*insight
	res := r.ResponseHeader
	status := "HTTP " + strconv.Itoa(r.Status)
	quota := inspect.QuotaFields(res)
	if r.Status == 429 || len(res.Values("Retry-After")) > 0 || len(quota) > 0 {
		clock, source := inspect.ResponseClock(res, r.At)
		f := &finding{kind: locales.FindingObserved(), learn: locales.FindingRetryLearn(), next: locales.FindingRetryNext()}
		title, summary := locales.FindingRetry(), status+" · Retry-After"
		if r.Status == 429 {
			title, summary = locales.FindingRate(), locales.FindingLimited()
		}
		card := &insight{fields: "Retry-After", finding: f}
		card.preview = locales.FindingNoWait()
		for _, name := range quota {
			card.fields += " " + name
			f.facts = append(f.facts, name+" · "+res.Get(name))
		}
		if delay, calculated, ok := inspect.RetryDelay(res, clock); ok {
			card.preview = locales.FindingWait(strconv.FormatInt(delay, 10))
			if calculated {
				card.fields += " " + source
				f.facts = append(f.facts, cmp.Or(source, locales.FindingClock())+" · "+clock.Format(time.RFC3339))
				f.kind = locales.FindingCalculated()
			}
		} else if r.Status != 429 && len(res.Values("Retry-After")) == 0 {
			title, summary = locales.FindingRate(), status+" · "+locales.FindingRate()
			card.preview = strings.Join(f.facts, "   ·   ")
			f.facts = nil
		} else {
			f.kind = locales.FindingUnknown()
		}
		f.facts = append(f.facts, f.kind+" · "+card.preview)
		card.describe(lucide.Timer(), title, summary, "", s.Palette.Warning, f.body)
		cards = append(cards, card)
	}
	if r.Status == 200 && method != "HEAD" && method != "CONNECT" {
		if graph := graphFinding(t, r, method, target, req); graph != nil {
			cards = append([]*insight{graph}, cards...)
		}
	}
	if auth := authFinding(t, r, req, status); auth != nil {
		if r.Status == 401 || r.Status == 407 {
			cards = append([]*insight{auth}, cards...)
		} else {
			cards = append(cards, auth)
		}
	}
	return cards
}

func graphFinding(t *ui.Theme, r *capture.Flow, method, target string, req http.Header) *insight {
	res := r.ResponseHeader
	body := r.RequestBody
	if len(r.Redirects) > 0 || r.RequestBodyFile != "" || r.RequestBodyError != "" || r.RequestBodySummary || r.RequestBodySize > len(body) {
		body = ""
	}
	incomplete := r.ResponseBodyBinary || r.ResponseBodyError != "" || r.ResponseBodyFile != "" || r.ResponseBodySize > len(r.ResponseBody)
	g := inspect.GraphQLResponse(method, target, req.Get("Content-Type"), body, res.Get("Content-Type"), r.ResponseBody, incomplete)
	if g.Errors > 0 || g.Incomplete {
		f := &finding{kind: locales.FindingObserved(), learn: locales.FindingGraphLearn(), next: locales.FindingGraphNext()}
		if g.Inferred {
			f.kind = locales.FindingInferred()
		}
		summary := locales.FindingGraphErrors()
		card := &insight{fields: "Content-Type", finding: f, preview: "errors · " + strconv.Itoa(g.Errors)}
		if g.Partial {
			summary = locales.FindingGraphPartial()
			card.preview = "data + " + card.preview
		}
		if g.Incomplete {
			summary, card.preview, f.kind = locales.FindingGraphUnknown(), locales.FindingGraphLimit(), locales.FindingUnknown()
		}
		f.evidence = []string{card.preview}
		for i, path := range g.Paths {
			f.evidence = append(f.evidence, "errors["+strconv.Itoa(i)+"].path → "+cmp.Or(path, locales.FindingPathMissing()))
		}
		if g.Errors > len(g.Paths) {
			f.evidence = append(f.evidence, locales.FindingPathLimit())
		}
		f.facts = f.evidence
		card.describe(lucide.Network(), "GraphQL", summary, "", s.Palette.Warning, f.body)
		return card
	}
	return nil
}

func authFinding(t *ui.Theme, r *capture.Flow, req http.Header, status string) *insight {
	res := r.ResponseHeader
	clock, source := inspect.ResponseClock(res, r.At)
	times, jwt := inspect.BearerTimes(req, clock)
	challenge := "WWW-Authenticate"
	if r.Status == 407 {
		challenge = "Proxy-Authenticate"
	}
	required := r.Status == 401 || r.Status == 407
	if !required && len(res.Values(challenge)) == 0 && !jwt {
		return nil
	}
	f := &finding{kind: locales.FindingObserved(), learn: locales.FindingAuthLearn(), next: locales.FindingAuthNext()}
	card := &insight{fields: challenge, finding: f}
	summary := status + " · " + locales.FindingChallenge()
	ink := s.Palette.Warning
	if !required {
		summary = status + " · " + challenge
		ink = uikit.P.Info
	}
	if required || len(res.Values(challenge)) > 0 {
		card.preview = strings.Join(inspect.ChallengeSchemes(res.Values(challenge)), ", ")
		if card.preview == "" {
			card.preview = locales.FindingNoChallenge()
			f.kind = locales.FindingUnknown()
		}
		f.facts = append(f.facts, challenge+" · "+card.preview)
	}
	if jwt {
		card.fields += " Authorization"
		if card.preview == "" {
			summary = locales.FindingJWT()
			card.preview = status
			f.learn = locales.FindingJWTLearn()
		} else {
			card.preview += " · " + locales.FindingJWT()
			f.learn += " " + locales.FindingJWTLearn()
		}
		f.facts = append(f.facts, locales.FindingJWT())
		if !clock.IsZero() {
			card.fields += " " + source
			f.facts = append(f.facts, cmp.Or(source, locales.FindingClock())+" · "+clock.Format(time.RFC3339))
		}
		for _, stamp := range times {
			line := stamp.Claim + " · " + stamp.Time.Format(time.RFC3339)
			f.evidence = append(f.evidence, line)
			f.facts = append(f.facts, line)
			if stamp.Outside {
				note := locales.FindingExpired()
				if stamp.Claim == "nbf" {
					note = locales.FindingEarly()
				}
				f.facts = append(f.facts, locales.FindingCalculated()+" · "+note)
			}
		}
		if len(times) == 0 || clock.IsZero() {
			f.facts = append(f.facts, locales.FindingUnknown()+" · "+locales.FindingJWTMissing())
		}
	}
	card.describe(lucide.ShieldCheck(), locales.Authentication(), summary, "", ink, f.body)
	return card
}
