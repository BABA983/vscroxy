package app

import (
	"slices"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// linkPrompt is one link awaiting a decision. It is never filled from a link's
// label: the raw destination is what the dialog shows and what Open passes to
// the system.
type linkPrompt struct {
	open   bool
	raw    string
	target linkTarget
	trust  bool
}

// openCapturedLink is the entry point for every URL a captured body or an
// imported description put in front of the person. A previous approval for
// this exact scheme, host and port is the only way past the dialog.
func (a *app) openCapturedLink(raw string) {
	c := ui.Current()
	target := classifyLink(raw)
	if target.trusted(a.trustedLinkHosts) {
		c.OpenURL(raw)
		return
	}
	a.linkPrompt = linkPrompt{open: true, raw: raw, target: target}
	a.invalidate()
}

// linkModal shows the whole destination before anything opens it. Blocked
// schemes get an explanation instead of an Open button; unusual destinations
// get a stronger warning and never offer a trust shortcut.
func (a *app) linkModal() {
	c := ui.Current()
	p := &a.linkPrompt
	open := bindField(&p.open)
	title := func() string {
		if p.target.block != linkBlockNone {
			return locales.BlockedLinkTitle()
		}
		return locales.ExternalLinkConfirmationTitle()
	}
	uikit.Modal(open, derive(title).Get, func() {
		blocked := p.target.block != linkBlockNone
		trust := bindField(&p.trust)
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(title())
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.MinHeight(0), s.MaxHeight(130)).Children(func() {
				uikit.Mono(p.raw).Selectable().Style(s.Grow(1))
			})
			if blocked {
				uikit.Callout(uikit.CalloutDanger, blockedLinkMessage(p.target.block), nil)
			} else if p.target.risk == 0 {
				uikit.Prose(locales.ExternalLinkFromContent())
			} else {
				uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkUnusual(), nil)
				if p.target.risk&linkRiskUserinfo != 0 {
					uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkUserinfoWarning(), nil)
				}
				if p.target.risk&linkRiskScheme != 0 {
					uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkSchemeWarning(), nil)
				}
				if p.target.risk&linkRiskAddress != 0 {
					uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkAddressWarning(), nil)
				}
				if p.target.risk&linkRiskNoHost != 0 {
					uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkNoHostWarning(), nil)
				}
				if p.target.risk&linkRiskMalformedHost != 0 {
					uikit.Callout(uikit.CalloutDanger, locales.ExternalLinkNumericHostWarning(), nil)
				}
			}
			if p.target.trustKey != "" {
				uikit.Checkbox(trust, locales.TrustThisHost())
			}
			uikit.DialogFooter().Children(func() {
				if !blocked {
					uikit.PrimaryButton(locales.OpenExternalLink(), openIcon).AutoFocus().OnClick(act(func() {
						if trust.Get() && p.target.trustKey != "" && !slices.Contains(a.trustedLinkHosts, p.target.trustKey) {
							a.trustedLinkHosts = append(a.trustedLinkHosts, p.target.trustKey)
							a.persistSettings()
							a.done(locales.TrustedLinkHosts())
						}
						target := p.raw
						open.Set(false)
						c.OpenURL(target)
					}))
				}
				uikit.SecondaryButton(locales.CopyLink(), copyIcon).OnClick(act(func() {
					c.WriteClipboard(p.raw)
					a.done(locales.LinkCopied())
				}))
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
			})
		})
	})
}

func blockedLinkMessage(block linkBlock) string {
	switch block {
	case linkBlockScript:
		return locales.BlockedScriptLink()
	case linkBlockFile:
		return locales.BlockedFileLink()
	case linkBlockData:
		return locales.BlockedDataLink()
	default:
		return ""
	}
}
