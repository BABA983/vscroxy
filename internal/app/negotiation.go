package app

import (
	"cmp"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

var qualityValue = regexp.MustCompile(`^(0(\.[0-9]{0,3})?|1(\.0{0,3})?)$`)

// Match the returned representation, not the highest weight in the list.
// An explicit exclusion overrides even a higher-weight wildcard.
func preferenceLabel(field, offered, actual string) string {
	choice, attrs, err := mime.ParseMediaType(actual)
	if err != nil || offered == "" {
		return locales.Unknown()
	}
	best, params, weight := -1, -1, 0.0
	ambiguous := false
	for _, part := range splitHeaderList(offered) {
		if part == "" {
			continue
		}
		token, p, err := mime.ParseMediaType(part)
		if err != nil {
			return locales.Unknown()
		}
		q := 1.0
		if raw, ok := p["q"]; ok {
			if !qualityValue.MatchString(raw) {
				return locales.Unknown()
			}
			q, _ = strconv.ParseFloat(raw, 64)
			delete(p, "q")
		}
		specificity := 0
		switch field {
		case "Accept":
			major, _, ok := strings.Cut(choice, "/")
			if !ok || !strings.Contains(token, "/") {
				return locales.Unknown()
			}
			switch token {
			case choice:
				specificity = 2
			case major + "/*":
				specificity = 1
			case "*/*":
			default:
				continue
			}
			match := true
			for k, v := range p {
				value, exists := attrs[k]
				if !exists || (value != v && !(k == "charset" && strings.EqualFold(value, v))) {
					match = false
					break
				}
			}
			if !match {
				continue
			}
		case "Accept-Language":
			if token != "*" {
				if token != choice && !strings.HasPrefix(choice, token+"-") {
					continue
				}
				specificity = len(token)
			}
		case "Accept-Encoding":
			if token == choice {
				specificity = 1
			} else if token != "*" {
				continue
			}
		}
		if specificity > best || (specificity == best && len(p) > params) {
			best, params, weight, ambiguous = specificity, len(p), q, false
		} else if specificity == best && len(p) == params && weight != q {
			ambiguous = true
		}
	}
	switch {
	case ambiguous:
		return locales.Unknown()
	case field == "Accept-Encoding" && choice == "identity" && (best < 0 || best == 0 && weight > 0):
		return locales.NegotiationImplicit()
	case best < 0:
		return locales.NegotiationOutside()
	case weight == 0:
		return locales.NegotiationExcluded()
	default:
		return "q=" + strconv.FormatFloat(weight, 'f', -1, 64)
	}
}

func (card *insight) negotiationView(req, res http.Header) {
	type pair struct{ request, response, offered, actual, label string }
	var rows []pair
	var summary []string
	for _, keys := range [][2]string{{"Accept", "Content-Type"}, {"Accept-Language", "Content-Language"}, {"Accept-Encoding", "Content-Encoding"}} {
		offered := strings.TrimSpace(strings.Join(req.Values(keys[0]), ", "))
		actual := strings.TrimSpace(strings.Join(res.Values(keys[1]), ", "))
		if keys[0] == "Accept" && (offered == "" || actual == "") {
			continue
		}
		if keys[0] == "Accept-Encoding" && offered == "" && req.Values(keys[0]) != nil {
			offered = "identity"
		}
		if actual == "" && offered == "" {
			continue
		}
		if keys[0] == "Accept-Encoding" && actual == "" {
			actual = "identity"
		}
		label := preferenceLabel(keys[0], offered, actual)
		rows = append(rows, pair{keys[0], keys[1], offered, actual, label})
		if actual != "" {
			short, _, _ := strings.Cut(actual, ";")
			summary = append(summary, short)
		}
	}
	if len(rows) == 0 || len(rows) == 1 && rows[0].offered == "*/*" {
		return
	}
	ink := s.Palette.TextMuted
	for _, r := range rows {
		if after, ok := strings.CutPrefix(r.label, "q="); ok {
			card.weights = append(card.weights, after)
		} else {
			card.weights = nil
			break
		}
	}
	if len(card.weights) > 0 {
		ink = uikit.P.Info
	}
	full := strings.Join(summary, " · ")
	if len(summary) > 0 && strings.EqualFold(summary[0], "application/json") {
		summary[0] = "JSON"
		card.preview = strings.Join(summary, " · ")
	}
	card.sentence = locales.LearnNegotiationMissing()
	if full != "" {
		card.sentence = locales.LearnNegotiation(full)
	} else {
		card.kind = locales.FindingUnknown()
	}
	card.describe(lucide.SlidersHorizontal(), locales.NegotiationTitle(), full, "", ink, func(links *fieldLinks) {
		cell := func(field, value string) {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(uikit.SpaceXS)).Children(func() {
				uikit.Tip(uikit.Meta(field).Style(s.SingleLine(true), s.Ellipsis("…")), headerDoc(field))
				uikit.Tip(uikit.Small(cmp.Or(value, locales.NegotiationMissing())).Style(s.SingleLine(true), s.Ellipsis("…")), value)
			})
		}
		for _, r := range rows {
			label := r.label
			ink := s.Palette.TextMuted
			switch label {
			case locales.NegotiationOutside(), locales.NegotiationExcluded():
				ink = s.Palette.Warning
			case locales.Unknown():
				label = "—"
			default:
				ink = s.Palette.Success
			}
			links.row(r.request+" → "+r.response, links.fields(r.request, r.response), func() {
				cell(r.request, r.offered)
				ui.Column().Style(s.Width(uikit.CardKeyWidth), s.Align(s.Center), s.Gap(uikit.SpaceXS)).Children(func() {
					uikit.Tip(uikit.Meta(label).Style(s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.FontFeatures("tnum")), label)
					if raw, ok := strings.CutPrefix(label, "q="); ok {
						q, _ := strconv.ParseFloat(raw, 32)
						ui.Box().Style(s.Width(s.Fill), s.Height(uikit.IconInline)).Draw(func(p *ui.Painter, box ui.Rect) {
							pitch := (box.W - box.H) / 10
							for i := range 10 {
								r := ui.Rect{X: box.X + float32(i)*pitch, Y: box.Y + box.H*.16, W: pitch * .68, H: box.H * .68}
								p.Fill(r, s.Palette.Border, uikit.RadiusInner)
								if portion := min(1, float32(q*10)-float32(i)); portion > 0 {
									r.W *= portion
									p.Fill(r, ink, uikit.RadiusInner)
								}
							}
							x, y := box.X+box.W-box.H/2, box.Y+box.H/2
							var arrow ui.Path
							arrow.MoveTo(x-box.H*.2, y-box.H*.3).LineTo(x+box.H*.1, y).LineTo(x-box.H*.2, y+box.H*.3)
							p.StrokePath(&arrow, 2*uikit.HairlineWidth, ink)
						})
					} else {
						ui.Icon(lucide.ArrowRight()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink))
					}
				})
				cell(r.response, r.actual)
			}, func() {
				// The comparison can infer identity. Evidence shows only the fields on the wire.
				for _, v := range req.Values(r.request) {
					uikit.Mono(r.request + ": " + v).Style(s.Width(s.Fill)).Selectable()
				}
				for _, v := range res.Values(r.response) {
					uikit.Mono(r.response + ": " + v).Style(s.Width(s.Fill)).Selectable()
				}
				uikit.Small(headerDoc(r.request)).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			})
		}
		if vary := strings.Join(res.Values("Vary"), ", "); vary != "" {
			uikit.Tip(uikit.Small("Vary: "+vary).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.Padding(uikit.SpaceM), s.Background(uikit.P.Window), s.Radius(uikit.RadiusControl)), locales.NegotiationVary()+"\n"+vary)
		}
		note := locales.NegotiationHint()
		if rows[len(rows)-1].actual == "identity" {
			note += " " + locales.NegotiationIdentity()
		}
		uikit.Small(note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	})
}
