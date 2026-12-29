package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func (card *insight) transferView(r *capture.Flow) {
	coding := strings.TrimSpace(strings.Join(r.ResponseHeader.Values("Content-Encoding"), ", "))
	chunked := slices.Contains(splitHeaderList(strings.ToLower(strings.Join(r.ResponseHeader.Values("Transfer-Encoding"), ","))), "chunked")
	encoded := coding != "" && !strings.EqualFold(coding, "identity")
	if !encoded && !chunked {
		return
	}
	summary := coding
	if chunked {
		if summary != "" {
			summary += " · "
		}
		summary += "chunked"
	}
	wire, decoded := r.Bytes, r.ResponseBodySize
	// Some transports and imported records fill both sizes with the same raw count.
	compare := encoded && wire > 0 && decoded > 0 && wire != decoded && !r.ResponseBodyBinary && r.ResponseBodyError == ""
	ink, badge := s.Palette.TextMuted, ""
	if compare {
		card.wire, card.decoded = wire, decoded
		diff := decoded - wire
		action := locales.TransferSaving()
		ink = s.Palette.Success
		if diff < 0 {
			diff = -diff
			action = locales.TransferGrowth()
			ink = s.Palette.Warning
		}
		badge = fmt.Sprintf("%s %.1f%%", action, 100*float64(diff)/float64(decoded))
	}
	card.sentence = locales.LearnCoding(summary)
	if card.decoded > card.wire {
		card.kind = locales.FindingCalculated()
		card.sentence = locales.LearnSaved(fmt.Sprintf("%.1f%%", 100*float64(decoded-wire)/float64(decoded)))
	}
	card.describe(lucide.ArrowDownToLine(), locales.TransferTitle(), summary, badge, ink, func(links *fieldLinks) {
		if !compare && wire > 0 && r.ResponseBodyError == "" {
			uikit.BodyStrong(locales.TransferWire() + " · " + uikit.ByteSize(wire))
		}
		if compare {
			field := links.fields("", card.fields)
			if links.jump.field == "Content-Encoding" {
				field = links.resolve(field)
			}
			uikit.RowButton(locales.TransferTitle()+" · "+field.name).Style(s.Padding(0), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Transparent), s.Radius(uikit.RadiusPanel), s.Hover(s.BorderColor(s.Palette.TextMuted)), s.When(func() bool { return links.pinned.Get() == field }, s.BorderColor(s.Palette.TextMuted))).OnHover(links.preview(field)).OnClick(func() { links.pinned.Set(field) }).Children(func() { card.transferRibbon() })
			larger, smaller := max(wire, decoded), min(wire, decoded)
			links.row(locales.InsightCalculation(), links.fields("", "Content-Length Content-Encoding Transfer-Encoding"), func() {
				uikit.BodyStrong(locales.InsightCalculation()).Style(s.Grow(1))
				uikit.BodyStrong(uikit.ByteSize(larger - smaller)).Style(s.TextColor(ink))
			}, func() {
				uikit.Mono(fmt.Sprintf("%d B − %d B = %d B", larger, smaller, larger-smaller)).Style(s.Width(s.Fill)).Selectable()
				uikit.Mono(fmt.Sprintf("%d ÷ %d × 100 ≈ %.1f%%", larger-smaller, decoded, 100*float64(larger-smaller)/float64(decoded))).Style(s.Width(s.Fill)).Selectable()
			})
		}
		if encoded {
			note := locales.TransferUnknown()
			if compare {
				note = locales.TransferHint()
			}
			uikit.Small(note).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
		}
		if chunked {
			uikit.Small(locales.TransferChunks()).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
		}
	})
}

// Thickness at each end uses the same bytes-per-point scale. Individual
// strands subdivide the body visually; they are not transport chunks.
func (card *insight) transferRibbon() {
	from, to := uikit.P.Info, card.ink
	end := func(title string, n int, color s.Color, align s.Alignment) {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(align)).Children(func() {
			uikit.Meta(title).Style(s.SingleLine(true), s.Ellipsis("…"))
			uikit.Tip(uikit.Display(uikit.ByteSize(n)).Style(s.FontFeatures("tnum"), s.TextColor(color)), strconv.Itoa(n)+" B")
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Background(uikit.P.Window), s.Radius(uikit.RadiusPanel), s.Padding(uikit.SpaceL), s.Gap(uikit.SpaceM)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			end(locales.TransferDecoded(), card.decoded, from, s.Start)
			ui.Icon(lucide.ArrowRight()).Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.TextColor(s.Palette.TextMuted))
			end(locales.TransferWire(), card.wire, to, s.End)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(3*uikit.HeightRow)).Draw(func(p *ui.Painter, r ui.Rect) {
			scale := (r.H - 2*uikit.HairlineWidth) / float32(max(card.wire, card.decoded))
			left, right := float32(card.decoded)*scale, float32(card.wire)*scale
			x, y, w := r.X, r.Y+r.H/2, r.W
			// The bands of one flow, told apart only by their opacity.
			const bands = 12
			for i := range bands {
				a := float32(i)/bands - .5
				b := a + .8/bands
				var path ui.Path
				path.MoveTo(x, y+a*left).CubeTo(x+.44*w, y+a*left, x+.56*w, y+a*right, x+w, y+a*right).LineTo(x+w, y+b*right).CubeTo(x+.56*w, y+b*right, x+.44*w, y+b*left, x, y+b*left).Close()
				alpha := .28 + float32(i)*.045
				p.FillPathGradient(&path, ui.LinearGradient{From: from.Alpha(alpha), To: to.Alpha(alpha), Angle: 90})
			}
			p.Fill(ui.Rect{X: x, Y: y - left/2, W: 3 * uikit.HairlineWidth, H: left}, from, uikit.RadiusInner)
			p.Fill(ui.Rect{X: x + w - 3*uikit.HairlineWidth, Y: y - right/2, W: 3 * uikit.HairlineWidth, H: right}, to, uikit.RadiusInner)
		})
	})
}
