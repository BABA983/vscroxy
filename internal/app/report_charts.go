package app

import (
	"fmt"
	"strconv"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

func chartPanel(t *ui.Theme) ui.Element {
	return ui.Column().Style(style.Grow(1), style.Basis(uikit.WidthWide+uikit.WidthNumber), style.MinWidth(0),
		style.BorderWidth(uikit.HairlineWidth), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusPanel),
		style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)))
}

func chartScale(top, middle, bottom string) {
	ui.Column().Style(style.Align(style.End)).Children(func() {
		uikit.Meta(top)
		ui.Spacer()
		uikit.Meta(middle)
		ui.Spacer()
		uikit.Meta(bottom)
	})
}

type chartPart struct {
	label string
	count int
	ink   style.Color
}

// Keep counts and shares readable without relying on color or hovering.
func distributionRing(t *ui.Theme, title string, parts []chartPart, size float32) {
	var total int
	values := make([]float64, len(parts))
	for i, part := range parts {
		total += part.count
		values[i] = float64(part.count)
	}
	segments := chart.Pie(values, 0)
	hot := ui.NewSignal(-1)
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Center)).Children(func() {
		radius := size / 2
		inner := radius * .72
		ring := ui.Column().Label(title)
		ui.Effect(func() {
			hot.Get()
			ring.Repaint()
		})
		ring.Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).
			OnPointerMove(func(x, y float32) {
				if i, ok := chart.SliceAt(segments, x-radius, y-radius, inner, radius); ok && total > 0 {
					hot.Set(i)
				} else {
					hot.Set(-1)
				}
			}).OnHover(func(in bool) {
			if !in {
				hot.Set(-1)
			}
		}).Draw(func(p *ui.Painter, r ui.Rect) {
			if total == 0 {
				p.FillPath(chart.Sector(r.X+radius, r.Y+radius, inner, radius, chart.Pie([]float64{1}, 0)[0]), uikit.P.Muted)
				return
			}
			for i, segment := range segments {
				if parts[i].count == 0 {
					continue
				}
				ink := parts[i].ink
				// The other slices fade back while one is under the pointer.
				if selected := hot.Peek(); selected >= 0 && selected != i {
					ink = ink.Alpha(.25)
				}
				p.FillPath(chart.Sector(r.X+radius, r.Y+radius, inner, radius, segment), ink)
			}
		}).Children(func() {
			uikit.Heading(func() string {
				if i := hot.Get(); i >= 0 {
					return strconv.Itoa(parts[i].count)
				}
				return strconv.Itoa(total)
			}).Style(style.FontFeatures("tnum"))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			for i, part := range parts {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusInner),
					style.When(func() bool { return hot.Get() == i }, style.Background(uikit.P.Muted))).
					OnHover(func(in bool) {
						if in {
							hot.Set(i)
						} else {
							hot.Set(-1)
						}
					}).Children(func() {
					ui.Box().Style(style.Width(uikit.DotSize), style.Height(uikit.DotSize), style.Radius(uikit.DotSize/2), style.Background(part.ink))
					uikit.Small(part.label).Style(style.Grow(1), style.SingleLine(true))
					uikit.BodyStrong(strconv.Itoa(part.count)).Style(style.FontFeatures("tnum"))
					share := "—"
					if total > 0 {
						share = fmt.Sprintf("%.0f%%", 100*float64(part.count)/float64(total))
					}
					uikit.Meta(share).Style(style.Width(uikit.HeightBar), style.TextAlign(style.End), style.FontFeatures("tnum"))
				})
			}
		})
	})
}
