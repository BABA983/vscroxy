package uikit

import (
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TimingPhase is one part of a response's time, as the time card and the
// Timing tab place it on their waterfall.
type TimingPhase struct {
	Name string
	// Detail is what the phase covered, for its tip in the Timing tab.
	Detail string
	// Start is where the phase begins after the exchange began, and Duration
	// how long it took. A card's phases follow one another; a trace's may
	// overlap.
	Start, Duration time.Duration
	// Precise is whether the source measured below a millisecond: its value
	// then reads 96.14 ms, where a whole-millisecond source reads 96 ms.
	Precise bool
	Color   ui.Color
	// Failed and Incomplete are a trace's marks: a phase that failed, and one
	// that was still running when the capture ended.
	Failed, Incomplete bool
}

// Timing is how a response's time divides into its phases, in order, and what
// the phases cannot name, as a reused connection; no phases for an exchange
// that never reached a server. Precise says whether Total was measured below
// a millisecond.
type Timing struct {
	Total   time.Duration
	Precise bool
	Phases  []TimingPhase
	Note    string
}

// FormatTiming prints a phase's or a total's time as the cards and the
// Timing tab read it: seconds with two decimals from a second, then
// milliseconds with two decimals when the source has sub-millisecond
// precision, whole milliseconds otherwise.
func FormatTiming(d time.Duration, precise bool) string {
	if d < 0 {
		d = 0
	}
	if d >= time.Second {
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
	if precise {
		return fmt.Sprintf("%.2f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%d ms", d/time.Millisecond)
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
// breakdown under it: DNS, the TCP and TLS handshakes, the upload, the wait
// for the first byte and the download, as a staircase across the exchange.
func ResponseTime(c *ui.Context, duration string, timing Timing) ui.Element {
	e := Small(c, duration).Label(locales.ResponseTimeValue(duration)).FontFeatures("tnum").SingleLine().Shrink(0)
	if len(timing.Phases) == 0 {
		return Tip(c, e, duration)
	}
	e.Description(locales.TimingHoverHelp())
	return DetailTip(c, e, timeCardWidth, func(panel ui.Element) {
		timeCard(c, panel, totalText(duration, timing), timing)
	})
}

// totalText is a timing's total as its header reads it: the measured total
// when there is one, and the row's own text otherwise.
func totalText(fallback string, timing Timing) string {
	if timing.Total > 0 {
		return FormatTiming(timing.Total, timing.Precise)
	}
	return fallback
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
	e := Small(c, size).Label(locales.ResponseSizeValue(size)).FontFeatures("tnum").SingleLine().Shrink(0)
	return DetailTip(c, e, sizeCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			sizeRows(c, lucide.ArrowDown(), c.Theme().Accent, locales.ResponseSize(),
				facts.ResponseHeaders, facts.ResponseBody, facts.ResponseUncompressed)
			cardDivider(c)
			sizeRows(c, lucide.ArrowUp(), c.Theme().Warning, locales.RequestSize(),
				facts.RequestHeaders, facts.RequestBody, 0)
		})
	})
}

// sizeRows is one side of the size card: its icon, name and total, then its
// header and body bytes and, when it differs, the body after its content
// encoding was undone.
func sizeRows(c *ui.Context, icon *ui.SVG, ink ui.Color, title string, headers, body, uncompressed int) {
	cardHeader(c, icon, ink, title, ByteSize(headers+body))
	cardRows(c, func() {
		detailRow(c, locales.Headers(), ByteSize(headers))
		detailRow(c, locales.Body(), ByteSize(body))
		if uncompressed > 0 && uncompressed != body {
			detailRow(c, locales.Uncompressed(), ByteSize(uncompressed))
		}
	})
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
	var labelEl ui.Element
	item.Children(func() {
		if facts.Warning != "" {
			ui.Box(c).Size(DotSize, DotSize).Radius(DotSize / 2).Background(p.Danger).Shrink(0)
		}
		labelEl = Small(c, label).Label(locales.NetworkValue(label)).FontFeatures("tnum").SingleLine().Shrink(0)
	})
	DetailTip(c, labelEl, networkCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			cardHeader(c, lucide.Globe(), t.TextMuted, locales.Network(), "")
			cardRows(c, func() {
				if facts.Version != "" {
					networkRow(c, locales.HttpVersion(), facts.Version, false)
				}
				if facts.Local != "" {
					networkRow(c, locales.LocalAddress(), facts.Local, true)
				}
				if facts.Remote != "" {
					networkRow(c, locales.RemoteAddress(), facts.Remote, true)
				}
				if facts.TLSProtocol != "" || facts.Cipher != "" {
					cardDivider(c)
					if facts.TLSProtocol != "" {
						networkRow(c, locales.TlsProtocol(), facts.TLSProtocol, false)
					}
					if facts.Cipher != "" {
						networkRow(c, locales.CipherName(), facts.Cipher, true)
					}
				}
				if facts.CertCN != "" || facts.Issuer != "" || facts.ValidUntil != "" {
					cardDivider(c)
					if facts.CertCN != "" {
						networkRow(c, locales.CertificateCN(), facts.CertCN, false)
					}
					if facts.Issuer != "" {
						networkRow(c, locales.IssuerCN(), facts.Issuer, false)
					}
					if facts.ValidUntil != "" {
						networkRow(c, locales.ValidUntil(), facts.ValidUntil, false)
					}
				}
				if facts.Warning != "" {
					cardDivider(c)
					ui.Row(c).FillWidth().Gap(t.Space(SpaceS)).AlignItems(ui.Start).Radius(RadiusControl).
						Background(p.Warning.Alpha(0.12)).Padding(t.Space(SpaceS), t.Space(SpaceM)).Children(func() {
						ui.Icon(c, lucide.TriangleAlert()).Size(IconInline, IconInline).TextColor(t.Warning).Shrink(0)
						Small(c, facts.Warning).TextColor(t.Warning).Grow(1).MinWidth(0)
					})
				}
			})
		})
	})
	return item
}

// cardHeader is the first row of a response card: the section's icon and name,
// then its total at the far edge.
func cardHeader(c *ui.Context, icon *ui.SVG, ink ui.Color, title, total string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(cardHeaderHeight).AlignItems(ui.Center).Gap(t.Space(SpaceM)).Children(func() {
		ui.Icon(c, icon).Size(IconInline, IconInline).TextColor(ink).Shrink(0)
		Body(c, title).FontWeight(WeightMedium).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
		if total != "" {
			Body(c, total).FontWeight(WeightMedium).TextColor(t.Text).FontFeatures("tnum").SingleLine().Shrink(0)
		}
	})
}

// cardRows sets a section's rows down 6 points from its header.
func cardRows(c *ui.Context, build func()) {
	ui.Column(c).FillWidth().Padding(c.Theme().Space(SpaceS), 0, 0, 0).Children(build)
}

// cardDivider parts two sections of a card, 8 points above and below.
func cardDivider(c *ui.Context) {
	ui.Column(c).FillWidth().Padding(c.Theme().Space(SpaceM), 0).Children(func() {
		ui.Divider(c)
	})
}

// detailRow is one key and value of a response card: the key quiet and the
// value in tabular type at the far edge, both indented under the title.
func detailRow(c *ui.Context, key, value string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(detailRowHeight).Padding(0, 0, 0, detailIndent).AlignItems(ui.Center).Children(func() {
		Small(c, key).TextColor(t.TextMuted).SingleLine().Shrink(0)
		ui.Spacer(c)
		Small(c, value).TextColor(t.Text).FontFeatures("tnum").SingleLine().Shrink(1).MinWidth(0)
	})
}

// networkRow is a network card's row: its key at a fixed column, and a value
// left-aligned beside it. Only a cipher and an address wrap; an address or a
// cipher longer than one line grows the row rather than losing its end. Both
// texts start at the row's top, so the key reads beside the value's first
// line rather than against the middle of the two it wrapped to; the padding
// keeps a one-line row where centring put it.
func networkRow(c *ui.Context, key, value string, wrap bool) {
	t := c.Theme()
	pad := max(0, (detailRowHeight-Scaled(TextSmall)*LineSmall)/2)
	row := ui.Row(c).FillWidth().MinHeight(detailRowHeight).Padding(0, 0, 0, detailIndent).AlignItems(ui.Start)
	row.Children(func() {
		Small(c, key).TextColor(t.TextMuted).Width(detailKeyWidth).Shrink(0).SingleLine().Padding(pad, 0, 0, 0)
		text := value
		if wrap {
			text = breakNetwork(value)
		}
		v := Small(c, text).TextColor(t.Text).FontFeatures("tnum").Grow(1).MinWidth(0).Padding(pad, 0, 0, 0)
		if !wrap {
			v.SingleLine()
		}
	})
}

// breakNetwork gives a network value the places it may wrap: a TLS cipher
// after its underscores and an address after its colons, so a name breaks
// between its parts and never inside one, as the engine cut SHA3|84. A
// cipher written with hyphens breaks there, and a value with none of these
// takes breakTip's rule.
func breakNetwork(s string) string {
	var divider byte
	switch {
	case strings.Contains(s, "_"):
		divider = '_'
	case strings.Contains(s, ":"):
		divider = ':'
	case strings.Contains(s, "-"):
		divider = '-'
	default:
		return breakTip(s)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] == divider && i+1 < len(s) {
			b.WriteRune('\u200b')
		}
	}
	return b.String()
}

// ByteSize prints a response or request size, including a zero body, which a
// card says as 0 B where a table cell would leave it out.
func ByteSize(n int) string {
	switch {
	case n <= 0:
		return "0 B"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.2f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.2f MB", float64(n)/(1024*1024))
	}
}

// timeCard is the inside of the time card: its header, the waterfall of the
// phases, and what the phases leave out.
func timeCard(c *ui.Context, panel ui.Element, total string, timing Timing) {
	panel.Children(func() {
		cardHeader(c, lucide.Clock(), c.Theme().TextMuted, locales.ResponseTime(), total)
		cardRows(c, func() { TimingWaterfall(c, timing, waterfallLabel, waterfallValue) })
		if timing.Note != "" {
			cardDivider(c)
			Meta(c, timing.Note).MaxLines(2)
		}
	})
}

// timingCard is the time card for a caller that owns its tooltip, as the
// response meta's duration does.
func timingCard(c *ui.Context, card ui.Element, total string, timing Timing) {
	card = PopoverPanel(c, card)
	width, _ := c.Size()
	if width > 0 {
		card.Width(max(1, min(timeCardWidth, width-2*WindowMargin)))
	} else {
		card.Width(timeCardWidth)
	}
	card.Padding(c.Theme().Space(SpaceL))
	timeCard(c, card, totalText(total, timing), timing)
}

// TimingWaterfall draws a timing's phases as Postman's waterfall: one row per
// phase, its name at a fixed column, its bar at its place in the exchange, and
// its value at the far edge. The card and the Timing tab share it with the
// widths each has room for; the track's two edge guides run through every row.
func TimingWaterfall(c *ui.Context, timing Timing, labelWidth, valueWidth float32) ui.Element {
	t := c.Theme()
	total := timing.Total
	if total <= 0 {
		for _, phase := range timing.Phases {
			total += phase.Duration
		}
	}
	return ui.Column(c).FillWidth().Children(func() {
		for i, phase := range timing.Phases {
			c.Key(i)
			ui.Row(c).FillWidth().Height(waterfallRowHeight).Gap(t.Space(SpaceM)).AlignItems(ui.Center).Children(func() {
				label := phase.Name
				labelInk := t.TextMuted
				if phase.Failed {
					labelInk = t.Danger
				}
				Small(c, label).TextColor(labelInk).Width(labelWidth).Shrink(0).SingleLine()
				rowLabel := locales.TimingPhaseLabel(i+1, phase.Name)
				if phase.Failed {
					rowLabel += " · " + locales.Failed()
				}
				if phase.Incomplete {
					rowLabel += " · " + locales.Open()
				}
				track := ui.Box(c).Grow(1).Height(waterfallRowHeight).Label(rowLabel)
				track.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Line(r.X+HairlineWidth/2, r.Y, r.X+HairlineWidth/2, r.Y+r.H, HairlineWidth, t.Border)
					p.Line(r.X+r.W-HairlineWidth/2, r.Y, r.X+r.W-HairlineWidth/2, r.Y+r.H, HairlineWidth, t.Border)
					x, width := timingBar(phase, total, r.W)
					bar := ui.Rect{X: r.X + x, Y: r.Y + (r.H-waterfallBarHeight)/2, W: width, H: waterfallBarHeight}
					p.Fill(bar, phase.Color, waterfallBarRadius)
					if phase.Incomplete {
						p.Line(bar.X+bar.W-1, bar.Y, bar.X+bar.W-1, bar.Y+bar.H, 2, t.Text)
					}
				})
				if detail := phaseTip(phase); detail != "" {
					track = Tip(c, track, detail)
				}
				Small(c, FormatTiming(phase.Duration, phase.Precise)).TextColor(t.Text).FontFeatures("tnum").
					Width(valueWidth).TextAlign(ui.End).Shrink(0).SingleLine()
			})
		}
	})
}

// timingBar places a phase's bar in a track: the phase starts and lasts in
// proportion to the total, and a phase too short to see keeps a 2-point tick.
func timingBar(phase TimingPhase, total time.Duration, track float32) (x, width float32) {
	if track <= 0 {
		return 0, 0
	}
	if total <= 0 {
		total = 1
	}
	x = track * float32(float64(phase.Start)/float64(total))
	width = track * float32(float64(phase.Duration)/float64(total))
	if width < 2 {
		width = 2
	}
	if width > track {
		width = track
	}
	if x < 0 {
		x = 0
	}
	if x > track-width {
		x = track - width
	}
	return x, width
}

// phaseTip is what a phase's hover says in the Timing tab: what it covered,
// and whether it failed or was still open when the capture ended.
func phaseTip(phase TimingPhase) string {
	parts := make([]string, 0, 2)
	if phase.Detail != "" {
		parts = append(parts, phase.Detail)
	}
	if phase.Failed {
		parts = append(parts, locales.Failed())
	}
	if phase.Incomplete {
		parts = append(parts, locales.Open())
	}
	return strings.Join(parts, " · ")
}

// StatusClass is the class an HTTP status falls in, which chooses the icon and
// ink a response's status reads with.
type StatusClass uint8

const (
	StatusOther StatusClass = iota
	StatusSuccess
	StatusRedirect
	StatusClientError
	StatusServerError
)

// ClassifyStatus reads a status's class: 2xx success, 3xx redirect, 4xx the
// client's error and 5xx the server's.
func ClassifyStatus(status int) StatusClass {
	switch {
	case status >= 200 && status < 300:
		return StatusSuccess
	case status >= 300 && status < 400:
		return StatusRedirect
	case status >= 400 && status < 500:
		return StatusClientError
	case status >= 500 && status < 600:
		return StatusServerError
	default:
		return StatusOther
	}
}

// Icon is the class's mark: a check, information, a warning triangle or a
// cross.
func (class StatusClass) Icon() *ui.SVG {
	switch class {
	case StatusSuccess:
		return lucide.CircleCheck()
	case StatusRedirect:
		return lucide.Info()
	case StatusClientError:
		return lucide.TriangleAlert()
	case StatusServerError:
		return lucide.CircleX()
	default:
		return lucide.Info()
	}
}

// Ink is the class's color: success, accent, warning or danger, and the quiet
// ink for a status that is not one of the classes.
func (class StatusClass) Ink(t *ui.Theme) ui.Color {
	switch class {
	case StatusSuccess:
		return t.Success
	case StatusRedirect:
		return t.Accent
	case StatusClientError:
		return t.Warning
	case StatusServerError:
		return t.Danger
	default:
		return t.TextMuted
	}
}

// ResponseStatusWidth is the width a status pill takes for title: its text in
// the pill's size and weight, and its padding. A caller that has room only for
// the code can measure both and choose before the pill ever has to cut a word.
func ResponseStatusWidth(c *ui.Context, title string) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: title, Size: Scaled(TextSmall), Weight: WeightMedium})
	return w + 2*statusPillPadX
}

// ResponseStatus is the status item of Postman's status row: the status in its
// class's color on a tint of it, with the code's meaning in a card under it.
// label is what the pill prints, which the caller may narrow to the code; the
// card keeps title, the whole status.
func ResponseStatus(c *ui.Context, status int, label, title, meaning string) ui.Element {
	t := c.Theme()
	class := ClassifyStatus(status)
	ink := class.Ink(t)
	var text ui.Element
	pill := ui.Row(c).Shrink(0).AlignItems(ui.Center).Radius(RadiusInner).
		Background(ink.Alpha(0.12)).Padding(statusPillPadY, statusPillPadX).Children(func() {
		text = Small(c, label).FontWeight(WeightMedium).TextColor(ink).SingleLine().Shrink(0)
	})
	if meaning == "" {
		return pill
	}
	text.Description(meaning)
	DetailTip(c, text, statusCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			cardHeader(c, class.Icon(), ink, title, "")
			Small(c, meaning).TextColor(t.TextMuted).FixedLineHeight(statusMeaningLine).
				Padding(t.Space(SpaceXS), 0, 0, detailIndent)
		})
	})
	return pill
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
