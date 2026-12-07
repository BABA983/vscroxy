package uikit

import (
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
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
	Color   style.Color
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
func ResponseMeta(duration, detail string, timing Timing) ui.Element {
	c := ui.Current()
	t := c.Theme()
	return ui.Row().Style(style.MinWidth(0), style.Shrink(1), style.Align(style.Center)).Label(locales.ResponseResult()).Children(func() {
		d := Tip(Meta(duration).Style(style.FontFeatures("tnum"), style.FixedLineHeight(responseMetaLine), style.NoShrink(true)), duration)
		if len(timing.Phases) > 0 {
			d.Description(locales.TimingHoverHelp())
			// TODO(mygo 1.0): ui.TooltipBase takes the tip's text in 1.0, which also names the anchor for assistive technology: ui.TooltipBase(anchor, text, fn)
			ui.TooltipBase(d, func(tip ui.Element) {
				tip.AttachTo(d, style.AnchorBottomStart, style.AnchorTopStart).Margin(t.Space(SpaceS), 0, 0, 0)
				timingCard(tip, duration, timing)
			})
		}
		if detail != "" {
			Tip(Meta(" · "+detail).Style(style.FontFeatures("tnum"), style.FixedLineHeight(responseMetaLine), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), detail)
		}
	})
}

// ResponseTime is the duration item of Postman's status row, with the timing
// breakdown under it: DNS, the TCP and TLS handshakes, the upload, the wait
// for the first byte and the download, as a staircase across the exchange.
func ResponseTime(duration string, timing Timing) ui.Element {
	e := Small(duration).Label(locales.ResponseTimeValue(duration)).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
	if len(timing.Phases) == 0 {
		return Tip(e, duration)
	}
	e.Description(locales.TimingHoverHelp())
	return DetailTip(e, timeCardWidth, func(panel ui.Element) {
		timeCard(panel, totalText(duration, timing), timing)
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
func ResponseSize(size string, facts SizeFacts) ui.Element {
	e := Small(size).Label(locales.ResponseSizeValue(size)).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
	return DetailTip(e, sizeCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			sizeRows(lucide.ArrowDown(), style.Palette.Accent, locales.ResponseSize(),
				facts.ResponseHeaders, facts.ResponseBody, facts.ResponseUncompressed)
			cardDivider()
			sizeRows(lucide.ArrowUp(), style.Palette.Warning, locales.RequestSize(),
				facts.RequestHeaders, facts.RequestBody, 0)
		})
	})
}

// sizeRows is one side of the size card: its icon, name and total, then its
// header and body bytes and, when it differs, the body after its content
// encoding was undone.
func sizeRows(icon *ui.SVG, ink style.Color, title string, headers, body, uncompressed int) {
	cardHeader(icon, ink, title, ByteSize(headers+body))
	cardRows(func() {
		detailRow(locales.Headers(), ByteSize(headers))
		detailRow(locales.Body(), ByteSize(body))
		if uncompressed > 0 && uncompressed != body {
			detailRow(locales.Uncompressed(), ByteSize(uncompressed))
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
func ResponseNetwork(label string, facts NetworkFacts) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	item := ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(t.Space(SpaceXS)))
	var labelEl ui.Element
	item.Children(func() {
		if facts.Warning != "" {
			// TODO(mygo 1.0): .Background(p.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Size(DotSize, DotSize).Style(style.Radius(DotSize/2), style.Background(p.Danger), style.NoShrink(true))
		}
		labelEl = Small(label).Label(locales.NetworkValue(label)).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
	})
	DetailTip(labelEl, networkCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			cardHeader(lucide.Globe(), style.Palette.TextMuted, locales.Network(), "")
			cardRows(func() {
				if facts.Version != "" {
					networkRow(locales.HttpVersion(), facts.Version, false)
				}
				if facts.Local != "" {
					networkRow(locales.LocalAddress(), facts.Local, true)
				}
				if facts.Remote != "" {
					networkRow(locales.RemoteAddress(), facts.Remote, true)
				}
				if facts.TLSProtocol != "" || facts.Cipher != "" {
					cardDivider()
					if facts.TLSProtocol != "" {
						networkRow(locales.TlsProtocol(), facts.TLSProtocol, false)
					}
					if facts.Cipher != "" {
						networkRow(locales.CipherName(), facts.Cipher, true)
					}
				}
				if facts.CertCN != "" || facts.Issuer != "" || facts.ValidUntil != "" {
					cardDivider()
					if facts.CertCN != "" {
						networkRow(locales.CertificateCN(), facts.CertCN, false)
					}
					if facts.Issuer != "" {
						networkRow(locales.IssuerCN(), facts.Issuer, false)
					}
					if facts.ValidUntil != "" {
						networkRow(locales.ValidUntil(), facts.ValidUntil, false)
					}
				}
				if facts.Warning != "" {
					cardDivider()
					// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(p.Warning.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(SpaceS)), style.Align(style.Start), style.Radius(RadiusControl), style.Background(p.Warning.Alpha(0.12)), style.Padding(t.Space(SpaceS), t.Space(SpaceM))).Children(func() {
						ui.Icon(lucide.TriangleAlert()).Size(IconInline, IconInline).Style(style.TextColor(style.Palette.Warning), style.NoShrink(true))
						Small(facts.Warning).Style(style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
					})
				}
			})
		})
	})
	return item
}

// cardHeader is the first row of a response card: the section's icon and name,
// then its total at the far edge.
func cardHeader(icon *ui.SVG, ink style.Color, title, total string) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Height(cardHeaderHeight), style.Align(style.Center), style.Gap(t.Space(SpaceM))).Children(func() {
		ui.Icon(icon).Size(IconInline, IconInline).Style(style.TextColor(ink), style.NoShrink(true))
		Body(title).Style(style.FontWeight(style.Weight(WeightMedium)), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if total != "" {
			Body(total).Style(style.FontWeight(style.Weight(WeightMedium)), style.TextColor(style.Palette.Text), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true))
		}
	})
}

// cardRows sets a section's rows down 6 points from its header.
func cardRows(build func()) {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(c.Theme().Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Padding(c.Theme().Space(SpaceS), 0, 0, 0)).Children(build)
}

// cardDivider parts two sections of a card, 8 points above and below.
func cardDivider() {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(c.Theme().Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Padding(c.Theme().Space(SpaceM), 0)).Children(func() {
		ui.Divider()
	})
}

// detailRow is one key and value of a response card: the key quiet and the
// value in tabular type at the far edge, both indented under the title.
func detailRow(key, value string) {
	ui.Row().Style(style.Width(style.Fill), style.Height(detailRowHeight), style.Padding(0, 0, 0, detailIndent), style.Align(style.Center)).Children(func() {
		Small(key).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
		ui.Spacer()
		Small(value).Style(style.TextColor(style.Palette.Text), style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
}

// networkRow is a network card's row: its key at a fixed column, and a value
// left-aligned beside it. Only a cipher and an address wrap; an address or a
// cipher longer than one line grows the row rather than losing its end. Both
// texts start at the row's top, so the key reads beside the value's first
// line rather than against the middle of the two it wrapped to; the padding
// keeps a one-line row where centring put it.
func networkRow(key, value string, wrap bool) {
	pad := max(0, (detailRowHeight-Scaled(TextSmall)*LineSmall)/2)
	row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(detailRowHeight), style.Padding(0, 0, 0, detailIndent), style.Align(style.Start))
	row.Children(func() {
		// TODO(mygo 1.0): .Padding(pad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		Small(key).Style(style.TextColor(style.Palette.TextMuted), style.Width(detailKeyWidth), style.NoShrink(true), style.SingleLine(true), style.Padding(pad, 0, 0, 0))
		text := value
		if wrap {
			text = breakNetwork(value)
		}
		// TODO(mygo 1.0): .Padding(pad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		v := Small(text).Style(style.TextColor(style.Palette.Text), style.FontFeatures("tnum"), style.Grow(1), style.MinWidth(0), style.Padding(pad, 0, 0, 0))
		if !wrap {
			// TODO(mygo 1.0): .SingleLine is an attribute now: put s.SingleLine(…) in the element's Style, given a signal or a function of the state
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
func timeCard(panel ui.Element, total string, timing Timing) {
	panel.Children(func() {
		cardHeader(lucide.Clock(), style.Palette.TextMuted, locales.ResponseTime(), total)
		cardRows(func() { TimingWaterfall(timing, waterfallLabel, waterfallValue) })
		if timing.Note != "" {
			cardDivider()
			Meta(timing.Note).Style(style.MaxLines(2))
		}
	})
}

// timingCard is the time card for a caller that owns its tooltip, as the
// response meta's duration does.
func timingCard(card ui.Element, total string, timing Timing) {
	c := ui.Current()
	card = PopoverPanel(card)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, _ := c.Size()
	if width > 0 {
		card.Width(max(1, min(timeCardWidth, width-2*WindowMargin)))
	} else {
		card.Width(timeCardWidth)
	}
	card.Padding(c.Theme().Space(SpaceL))
	timeCard(card, totalText(total, timing), timing)
}

// TimingWaterfall draws a timing's phases as Postman's waterfall: one row per
// phase, its name at a fixed column, its bar at its place in the exchange, and
// its value at the far edge. The card and the Timing tab share it with the
// widths each has room for; the track's two edge guides run through every row.
func TimingWaterfall(timing Timing, labelWidth, valueWidth float32) ui.Element {
	c := ui.Current()
	t := c.Theme()
	total := timing.Total
	if total <= 0 {
		for _, phase := range timing.Phases {
			total += phase.Duration
		}
	}
	return ui.Column().Style(style.Width(style.Fill)).Children(func() {
		for i, phase := range timing.Phases {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(i)
			// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Height(waterfallRowHeight), style.Gap(t.Space(SpaceM)), style.Align(style.Center)).Children(func() {
				label := phase.Name
				labelInk := style.Palette.TextMuted
				if phase.Failed {
					labelInk = style.Palette.Danger
				}
				Small(label).Style(style.TextColor(labelInk), style.Width(labelWidth), style.NoShrink(true), style.SingleLine(true))
				rowLabel := locales.TimingPhaseLabel(i+1, phase.Name)
				if phase.Failed {
					rowLabel += " · " + locales.Failed()
				}
				if phase.Incomplete {
					rowLabel += " · " + locales.Open()
				}
				track := ui.Box().Style(style.Grow(1), style.Height(waterfallRowHeight)).Label(rowLabel)
				track.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Line(r.X+HairlineWidth/2, r.Y, r.X+HairlineWidth/2, r.Y+r.H, HairlineWidth, style.Palette.Border)
					p.Line(r.X+r.W-HairlineWidth/2, r.Y, r.X+r.W-HairlineWidth/2, r.Y+r.H, HairlineWidth, style.Palette.Border)
					x, width := timingBar(phase, total, r.W)
					bar := ui.Rect{X: r.X + x, Y: r.Y + (r.H-waterfallBarHeight)/2, W: width, H: waterfallBarHeight}
					p.Fill(bar, phase.Color, waterfallBarRadius)
					if phase.Incomplete {
						p.Line(bar.X+bar.W-1, bar.Y, bar.X+bar.W-1, bar.Y+bar.H, 2, style.Palette.Text)
					}
				})
				if detail := phaseTip(phase); detail != "" {
					Tip(track, detail)
				}
				Small(FormatTiming(phase.Duration, phase.Precise)).Style(style.TextColor(style.Palette.Text), style.FontFeatures("tnum"), style.Width(valueWidth), style.TextAlign(style.End), style.NoShrink(true), style.SingleLine(true))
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
func (class StatusClass) Ink(t *ui.Theme) style.Color {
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
func ResponseStatusWidth(title string) float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	w, _ := c.MeasureText(0, ui.Span{Text: title, Style: style.Of(style.FontSize(Scaled(TextSmall)), style.FontWeight(style.Weight(WeightMedium)))})
	return w + 2*statusPillPadX
}

// ResponseStatus is the status item of Postman's status row: the status in its
// class's color on a tint of it, with the code's meaning in a card under it.
// label is what the pill prints, which the caller may narrow to the code; the
// card keeps title, the whole status.
func ResponseStatus(status int, label, title, meaning string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	class := ClassifyStatus(status)
	ink := class.Ink(t)
	var text ui.Element
	// TODO(mygo 1.0): .Background(ink.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	pill := ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Radius(RadiusInner), style.Background(ink.Alpha(0.12)), style.Padding(statusPillPadY, statusPillPadX)).Children(func() {
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		text = Small(label).Style(style.FontWeight(style.Weight(WeightMedium)), style.TextColor(ink), style.SingleLine(true), style.NoShrink(true))
	})
	if meaning == "" {
		return pill
	}
	text.Description(meaning)
	DetailTip(text, statusCardWidth, func(panel ui.Element) {
		panel.Children(func() {
			cardHeader(class.Icon(), ink, title, "")
			// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			Small(meaning).Style(style.TextColor(style.Palette.TextMuted), style.FixedLineHeight(statusMeaningLine), style.Padding(t.Space(SpaceXS), 0, 0, detailIndent))
		})
	})
	return pill
}

// Sparkline draws counts oldest first as a smooth line over a soft shade
// that fades to the baseline, scaled to the largest, in a box the size of
// a line of meta text; no counts draws it flat.
func Sparkline(counts []int, ink style.Color) ui.Element {
	peak := 1
	for _, n := range counts {
		peak = max(peak, n)
	}
	return ui.Box().Size(sparklineWidth, sparklineHeight).Style(style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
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
