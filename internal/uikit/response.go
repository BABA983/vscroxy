package uikit

import (
	"fmt"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TimingPhase is one part of a response's time, as the Timing tab colors it.
type TimingPhase struct {
	Name   string
	Millis int
	Color  ui.Color
}

// Timing is how a response's time divides into its phases, in order, and
// what the phases cannot name, as a reused connection; no phases for an
// exchange that never reached a server.
type Timing struct {
	Phases []TimingPhase
	Note   string
}

// ResponseMeta is what a response reports in its pane header, at the end of
// the row: how long it took, then its size and type. Narrow panes elide it,
// with the full text on hover; the duration's hover card splits it into its
// phases.
func ResponseMeta(c *ui.Context, duration, detail string, timing Timing) ui.Element {
	t := c.Theme()
	return ui.Row(c).MinWidth(0).Shrink(1).AlignItems(ui.Center).Label(locales.ResponseResult()).Children(func() {
		d := Tip(c, Meta(c, duration).FontFeatures("tnum").FixedLineHeight(responseMetaLine).Shrink(0), duration)
		if len(timing.Phases) > 0 {
			d.Description(locales.TimingHoverHelp())
			ui.TooltipBase(c, d, func(tip ui.Element) {
				tip.AttachTo(d, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(t.Space(SpaceS), 0, 0, 0)
				timingCard(c, tip, duration, timing)
			})
		}
		if detail != "" {
			Tip(c, Meta(c, " · "+detail).FontFeatures("tnum").FixedLineHeight(responseMetaLine).
				SingleLine().Shrink(1).MinWidth(0), detail)
		}
	})
}

// ResponseTime is the duration item of Postman's status row, with the timing
// breakdown under it: DNS, connect, TLS, upload, waiting and download, then
// the total and what the phases leave out.
func ResponseTime(c *ui.Context, duration string, timing Timing) ui.Element {
	e := Meta(c, duration).Label(locales.ResponseTimeValue(duration)).FontFeatures("tnum").FixedLineHeight(responseMetaLine).SingleLine().Shrink(0)
	if len(timing.Phases) == 0 {
		return Tip(c, e, duration)
	}
	e.Description(locales.TimingHoverHelp())
	return DetailTip(c, e, func(panel ui.Element) {
		panel.Children(func() {
			Meta(c, locales.ResponseTime()).FontWeight(WeightMedium).TextColor(c.Theme().Text)
			timingRows(c, duration, timing)
		})
	})
}

// SizeFacts are how a response and its request divide into headers and body.
// Uncompressed is the response body after its content encoding was undone,
// which is what the reader's size shows when it differs from the wire.
type SizeFacts struct {
	ResponseHeaders, ResponseBody, ResponseUncompressed int
	RequestHeaders, RequestBody                         int
}

// ResponseSize is the size item of Postman's status row, with the response's
// and the request's headers and bodies under it.
func ResponseSize(c *ui.Context, size string, facts SizeFacts) ui.Element {
	e := Meta(c, size).Label(locales.ResponseSizeValue(size)).FontFeatures("tnum").FixedLineHeight(responseMetaLine).SingleLine().Shrink(0)
	return DetailTip(c, e, func(panel ui.Element) {
		panel.Children(func() {
			sizeRows(c, locales.ResponseSize(), facts.ResponseHeaders, facts.ResponseBody, facts.ResponseUncompressed)
			ui.Divider(c)
			sizeRows(c, locales.RequestSize(), facts.RequestHeaders, facts.RequestBody, 0)
		})
	})
}

// sizeRows is one side of the size card: its name and its header, body and
// uncompressed bytes. A zero uncompressed is not shown, for a request or a
// body whose encoding was never undone.
func sizeRows(c *ui.Context, title string, headers, body, uncompressed int) {
	Meta(c, title).FontWeight(WeightMedium).TextColor(c.Theme().Text)
	detailRow(c, locales.Headers(), byteSize(headers))
	detailRow(c, locales.Body(), byteSize(body))
	if uncompressed > 0 {
		detailRow(c, locales.Uncompressed(), byteSize(uncompressed))
	}
}

// NetworkFacts are the protocol, the two ends and the TLS a response ran
// over, when the capture kept them. Warning is why an upstream certificate is
// not trusted, as a self-signed one or one this host's allow list accepted.
type NetworkFacts struct {
	Version, Local, Remote     string
	TLSProtocol, Cipher        string
	CertCN, Issuer, ValidUntil string
	Warning                    string
}

// HasAny reports whether there is a network fact to show.
func (f NetworkFacts) HasAny() bool {
	return f.Version != "" || f.Local != "" || f.Remote != "" ||
		f.TLSProtocol != "" || f.Cipher != "" || f.CertCN != "" || f.Issuer != "" || f.ValidUntil != ""
}

// ResponseNetwork is the small network item of a status row: the HTTP version
// it ran over, or Network when only the addresses were kept, with a danger dot
// when the certificate was not trusted. Its card lists the protocol and
// addresses, then TLS and the peer certificate, and ends with the warning.
func ResponseNetwork(c *ui.Context, label string, facts NetworkFacts) ui.Element {
	t, p := c.Theme(), Colors(c.Theme())
	item := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(SpaceXS))
	item.Children(func() {
		if facts.Warning != "" {
			ui.Box(c).Size(DotSize, DotSize).Radius(DotSize / 2).Background(p.Danger).Shrink(0)
		}
		Meta(c, label).Label(locales.NetworkValue(label)).FontFeatures("tnum").FixedLineHeight(responseMetaLine).SingleLine().Shrink(0)
	})
	return DetailTip(c, item, func(panel ui.Element) {
		panel.Children(func() {
			Meta(c, locales.Network()).FontWeight(WeightMedium).TextColor(t.Text)
			if facts.Version != "" {
				detailRow(c, locales.HttpVersion(), facts.Version)
			}
			if facts.Local != "" {
				detailRowWrapped(c, locales.LocalAddress(), facts.Local)
			}
			if facts.Remote != "" {
				detailRowWrapped(c, locales.RemoteAddress(), facts.Remote)
			}
			if facts.TLSProtocol != "" || facts.Cipher != "" {
				ui.Divider(c)
				if facts.TLSProtocol != "" {
					detailRow(c, locales.TlsProtocol(), facts.TLSProtocol)
				}
				if facts.Cipher != "" {
					detailRowWrapped(c, locales.CipherName(), facts.Cipher)
				}
			}
			if facts.CertCN != "" || facts.Issuer != "" || facts.ValidUntil != "" {
				ui.Divider(c)
				if facts.CertCN != "" {
					detailRowWrapped(c, locales.CertificateCN(), facts.CertCN)
				}
				if facts.Issuer != "" {
					detailRowWrapped(c, locales.IssuerCN(), facts.Issuer)
				}
				if facts.ValidUntil != "" {
					detailRow(c, locales.ValidUntil(), facts.ValidUntil)
				}
			}
			if facts.Warning != "" {
				ui.Divider(c)
				ui.Row(c).FillWidth().Gap(t.Space(SpaceS)).AlignItems(ui.Start).Radius(RadiusControl).
					Background(p.Warning.Alpha(0.12)).Padding(t.Space(SpaceS), t.Space(SpaceM)).Children(func() {
					ui.Icon(c, lucide.TriangleAlert()).Size(IconInline, IconInline).TextColor(t.Warning).Shrink(0)
					Small(c, facts.Warning).TextColor(t.Warning).Grow(1).MinWidth(0)
				})
			}
		})
	})
}

// detailRow is one key and value of a status card: the key quiet at a fixed
// column, the value in tabular type, both on one baseline.
func detailRow(c *ui.Context, key, value string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(t.Space(SpaceM)).AlignItems(ui.Center).Children(func() {
		Meta(c, key).Width(detailKeyWidth).Shrink(0)
		DataMeta(c, value).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
	})
}

// detailKeyWidth is the room a card's label needs: Certificate CN and Issuer
// CN are the longest, and a label that wraps mid-word reads as broken text.
const detailKeyWidth = 88

// detailRowWrapped is detailRow for a value that may be longer than the card,
// as a cipher name or an address: it wraps at the card's edge rather than
// losing its end to an ellipsis.
func detailRowWrapped(c *ui.Context, key, value string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(t.Space(SpaceM)).AlignItems(ui.Start).Children(func() {
		Meta(c, key).Width(detailKeyWidth).Shrink(0).Padding(0, 0, HairlineWidth, 0)
		Mono(c, breakTip(value)).TextColor(t.Text).Grow(1).MinWidth(0)
	})
}

// byteSize prints a response or request size, including a zero body, which a
// card says as 0 B where a table cell would leave it out.
func byteSize(n int) string {
	switch {
	case n <= 0:
		return "0 B"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// timingCard lists the phases of a response's time: a bar of their shares,
// then each with its milliseconds, the total and what the phases leave out.
func timingCard(c *ui.Context, card ui.Element, total string, timing Timing) {
	PopoverPanel(c, card).Width(WidthWide).Padding(PopoverPadding).Gap(c.Theme().Space(SpaceS)).Children(func() {
		timingRows(c, total, timing)
	})
}

// timingRows is the inside of a timing card: a bar of the phases' shares, one
// row each with its milliseconds, the total, and what the phases leave out.
func timingRows(c *ui.Context, total string, timing Timing) {
	t, pal := c.Theme(), Colors(c.Theme())
	sum := 0
	for _, p := range timing.Phases {
		sum += max(p.Millis, 0)
	}
	ui.Row(c).FillWidth().Height(timingBarHeight).Radius(timingBarHeight / 2).Background(pal.Muted).Children(func() {
		for _, p := range timing.Phases {
			if p.Millis > 0 {
				ui.Box(c).Grow(float32(p.Millis)).FillHeight().Background(p.Color)
			}
		}
		if sum == 0 {
			ui.Spacer(c)
		}
	})
	row := func(dot ui.Color, name, value string, strong bool) {
		ui.Row(c).FillWidth().Gap(t.Space(SpaceM)).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(DotSize, DotSize).Radius(DotSize / 2).Background(dot)
			label := ui.Text(c, name).FontSize(Scaled(TextMeta)).TextColor(t.Text).Grow(1)
			v := ui.Text(c, value).Font(FontMono).FontSize(Scaled(TextMeta)).FontFeatures("tnum").TextColor(t.Text)
			if strong {
				label.FontWeight(WeightMedium)
				v.FontWeight(WeightMedium)
			}
		})
	}
	for _, p := range timing.Phases {
		row(p.Color, p.Name, fmt.Sprintf("%d ms", p.Millis), false)
	}
	ui.Divider(c)
	row(ui.Color{}, "Total", total, true)
	if timing.Note != "" {
		Meta(c, timing.Note)
	}
}

// Sparkline draws counts oldest first as a smooth line over a soft shade
// that fades to the baseline, scaled to the largest, in a box the size of
// a line of meta text; no counts draws it flat.
func Sparkline(c *ui.Context, counts []int, ink ui.Color) ui.Element {
	peak := 1
	for _, n := range counts {
		peak = max(peak, n)
	}
	return ui.Box(c).Size(sparklineWidth, sparklineHeight).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		const stroke = 1.25
		bottom, height := r.Y+r.H-stroke/2, r.H-stroke
		if len(counts) < 2 {
			p.Line(r.X, bottom, r.X+r.W, bottom, stroke, ink)
			return
		}
		x := func(i int) float32 { return r.X + r.W*float32(i)/float32(len(counts)-1) }
		y := func(i int) float32 { return bottom - height*float32(counts[i])/float32(peak) }
		// Through the midpoints between samples, with each sample as the
		// control point: a curve that never overshoots below zero.
		var line ui.Path
		line.MoveTo(x(0), y(0))
		for i := 1; i < len(counts)-1; i++ {
			line.QuadTo(x(i), y(i), (x(i)+x(i+1))/2, (y(i)+y(i+1))/2)
		}
		last := len(counts) - 1
		line.LineTo(x(last), y(last))
		shade := line
		shade.LineTo(x(last), r.Y+r.H).LineTo(x(0), r.Y+r.H).Close()
		p.FillPathGradient(&shade, ui.LinearGradient{From: ink.Alpha(0.45), To: ink.Alpha(0.04), Angle: 180})
		p.StrokePath(&line, stroke, ink)
	})
}
