package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Feedback tells a person that work is under way or that something needs
// reading. Each one is quiet: a spinner and a bar are text-colored, and a
// callout marks its kind with an icon, never a filled card.

// progressHeight is a pill: twelve points tall, fully rounded.
const progressHeight = 12

// Spinner is work of unknown length, in the muted text color, named by label.
func Spinner(label string) ui.Element {
	return ui.Spinner().Label(label).Style(s.TextColor(s.Palette.TextMuted))
}

// ProgressBar shows work as a fraction from 0 to 1 over the muted track; a
// value outside that shows activity of unknown length, a segment sliding
// across. value is a number, or a function, signal or memo of one, which the
// bar follows. It is named by label.
func ProgressBar[V ui.FloatValue](value V, label string) ui.Element {
	read := floatOf(value)
	bar := ui.ProgressBar(value).Label(label).Style(s.Height(progressHeight), s.Radius(progressHeight/2))
	// The bar paints itself: a translucent fill over a translucent track would
	// darken where they overlap, so both are composited against the panel
	// before painting.
	bar.Draw(func(painter *ui.Painter, r ui.Rect) {
		p := Colors(painter.Theme())
		track := p.MutedForeground.Alpha(0.2).Over(p.Background)
		fill := p.Success.Alpha(0.7).Over(track)
		painter.Fill(r, track, r.H/2)
		v := float64(read())
		if v < 0 || v > 1 {
			// Activity of unknown length: a third of the track crosses it
			// every 1.4 seconds.
			painter.RepaintNext()
			phase := float32(painter.Now().UnixMilli()%1400) / 1400
			w := r.W * 0.3
			x := r.X - w + (r.W+w)*phase
			painter.Clip(r, r.H/2, func() { painter.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, fill, r.H/2) })
			return
		}
		w := float32(v) * r.W
		if w <= 0 {
			return
		}
		part := ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}
		if w >= r.W {
			// A finished bar is the track's pill, not a square-ended fill.
			painter.Fill(part, fill, r.H/2)
			return
		}
		// Until then the fill rounds only its left cap; its right edge is
		// flat where the rest of the track begins.
		painter.FillRadii(part, [4]float32{r.H / 2, 0, 0, r.H / 2}, fill)
	})
	// A drawing follows nothing it reads: paint again as the value moves.
	ui.Effect(func() {
		read()
		bar.Repaint()
	})
	return bar
}

// CalloutKind is what a callout says about its subject.
type CalloutKind int

const (
	CalloutInfo CalloutKind = iota
	CalloutSuccess
	CalloutWarning
	CalloutDanger
)

// calloutIconTop puts a 16-point icon's center on the first 20-point line of
// body text: (20 - 16) / 2.
const calloutIconTop = (LineBody*TextBody - IconLarge) / 2

// Callout states one thing a person must read where it applies: a line of
// text with its kind's icon, and optionally the actions that answer it at the
// far end. It has no face of its own, so it sits in the flow of its section.
// text is a string, or a binding the callout follows.
func Callout[T ui.StringValue](kind CalloutKind, text T, actions func()) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	icon, ink := infoIcon, P.Info
	switch kind {
	case CalloutSuccess:
		icon, ink = successIcon, P.Success
	case CalloutWarning:
		icon, ink = warningIcon, P.Warning
	case CalloutDanger:
		icon, ink = errorIcon, P.Danger
	}
	// The icon is centered on the first line, so a wrapped sentence keeps its
	// mark beside the start of the text rather than between its lines.
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceS)), s.Align(s.Start))
	row.Children(func() {
		ui.Icon(icon).Style(s.Width(IconLarge), s.Height(IconLarge), s.TextColor(ink), s.NoShrink(true), s.Margin(calloutIconTop, 0, 0, 0))
		Body(text).Style(s.Grow(1), s.MinWidth(0)).Selectable()
		if actions != nil {
			ui.Row().Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center), s.NoShrink(true)).Children(actions)
		}
	})
	return row
}

// Badge is a count or a short status. Its 18-point small badge is tinted
// with 10% of the signal color, so ink colors both the label and its face.
// label is a string, or a binding the badge follows.
func Badge[L ui.StringValue](label L, ink s.Color) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	return ui.Text(label).Style(s.FontSize(Scaled(TextMeta)), s.FontWeight(s.Weight(WeightMedium)), s.FontFeatures("tnum"), s.TextColor(ink), s.Background(ink.Alpha(0.10)), s.Radius(RadiusInner), s.Padding(0, t.Space(SpaceS)), s.Height(HeightBadge), s.Align(s.Center), s.Justify(s.Center), s.SingleLine(true), s.NoShrink(true))
}
