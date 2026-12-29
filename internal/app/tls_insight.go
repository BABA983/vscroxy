package app

import (
	"cmp"
	"strconv"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func tlsInsight(e *capture.TLSEvidence) *insight {
	card := &insight{key: "tls"}
	title, note := locales.TlsDirect(), locales.TlsPartial()
	if e.Direct != nil {
		note = locales.TlsDirectNote()
	} else if e.Client != nil && e.Server != nil {
		title, note = locales.TlsPair(), locales.TlsPairNote()
	}
	legs := []struct {
		label string
		data  *capture.TLSLeg
	}{{locales.TlsClientLeg(), e.Client}, {locales.TlsServerLeg(), e.Server}, {locales.TlsDirectLeg(), e.Direct}}
	card.describe(lockIcon, locales.Tls(), title, "", uikit.P.Info, func(*fieldLinks) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceS), s.Align(s.Stretch)).Children(func() {
			for _, l := range legs {
				if l.data == nil {
					continue
				}
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(uikit.SpaceM), s.Gap(uikit.SpaceXS), s.Background(uikit.WashChosen), s.Radius(uikit.RadiusPanel)).Children(func() {
					uikit.BodyStrong(l.label).Style(s.TextColor(uikit.P.Info))
					version := l.data.Version
					if l.data.ALPN != "" {
						version += " · " + l.data.ALPN
					}
					uikit.Small(version)
					if l.data.Skipped {
						uikit.Small(locales.TlsSkipped()).Style(s.TextColor(uikit.P.Warning))
					}
				})
			}
		})
		uikit.Small(note).Style(s.Width(s.Fill))
	})
	card.details = func(*fieldLinks) {
		for _, l := range legs {
			leg := l.data
			if leg == nil {
				continue
			}
			ui.Divider()
			uikit.BodyStrong(l.label+" · "+locales.TlsChain()).Style(s.Width(s.Fill), s.TextColor(uikit.P.Info))
			for i, c := range leg.Chain {
				ui.Column().Style(s.Width(s.Fill), s.Gap(uikit.SpaceXS), s.Padding(0, uikit.SpaceM), s.BorderWidth(0, 0, 0, uikit.HairlineWidth), s.BorderColor(s.Palette.Border)).Children(func() {
					uikit.BodyStrong(strconv.Itoa(i+1) + "  " + cmp.Or(c.Subject, locales.Unknown())).Selectable()
					uikit.Small(locales.TlsIssuer(cmp.Or(c.Issuer, locales.Unknown()), c.Until)).Style(s.TextColor(s.Palette.TextMuted)).Selectable()
					if c.Expired {
						uikit.Small(locales.TlsExpired()).Style(s.TextColor(uikit.P.Danger))
					}
					if c.Future {
						uikit.Small(locales.TlsFuture()).Style(s.TextColor(uikit.P.Warning))
					}
					if c.SelfSigned {
						uikit.Small(locales.TlsSelf()).Style(s.TextColor(uikit.P.Warning))
					}
				})
			}
			if leg.Truncated {
				uikit.Hint(locales.TlsTrimmed())
			}
			if leg.Verified {
				uikit.Small(locales.TlsVerified()).Style(s.TextColor(uikit.P.Success))
			} else if !leg.Skipped {
				uikit.Hint(locales.TlsExternal())
			}
			if leg.ClientCertificate {
				uikit.Small(locales.TlsMutual())
			}
			for _, rule := range inspect.TLSDetails(leg) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(uikit.SpaceXS)).Children(func() {
					uikit.BodyStrong(rule.Label).Selectable()
					uikit.Small(rule.Detail).Style(s.TextColor(s.Palette.TextMuted)).Selectable()
				})
			}
		}
	}
	return card
}
