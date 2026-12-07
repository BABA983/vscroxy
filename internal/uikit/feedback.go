package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// Feedback tells a person that work is under way or that something needs
	// reading. Each one is quiet: a spinner and a bar are text-colored, and a
	// callout marks its kind with an icon, never a filled card.
)

// progressHeight is a pill: twelve points tall, fully rounded.
const progressHeight = 12

// Spinner is work of unknown length, in the muted text color, named by label.
func Spinner(label string) ui.Element {
	return ui.Spinner().Label(label).Style(s.TextColor(s.Palette.TextMuted))
}

// ProgressBar shows work as a fraction from 0 to 1 over the muted track; a
// negative value shows activity of unknown length. It is named by label.
func ProgressBar(value float64, label string) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	bar := ui.ProgressBar(value).Label(label).Style(s.Height(progressHeight), s.Radius(progressHeight/2))
	if value < 0 || value > 1 {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		return bar.TextColor(p.Success.Alpha(0.7)).Background(p.MutedForeground.Alpha(0.2))
	}
	// Composite once against the panel before painting: the track and fill
	// overlap, and translucent layers would darken that seam.
	track := p.MutedForeground.Alpha(0.2).Over(t.Background)
	fill := p.Success.Alpha(0.7).Over(track)
	bar.Draw(func(painter *ui.Painter, r ui.Rect) {
		painter.Fill(r, track, r.H/2)
		w := float32(value) * r.W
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
func Callout(kind CalloutKind, text string, actions func()) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	icon, ink := infoIcon, p.Info
	switch kind {
	case CalloutSuccess:
		icon, ink = successIcon, p.Success
	case CalloutWarning:
		icon, ink = warningIcon, p.Warning
	case CalloutDanger:
		icon, ink = errorIcon, p.Danger
	}
	// The icon is centered on the first line, so a wrapped sentence keeps its
	// mark beside the start of the text rather than between its lines.
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceS)), s.Align(s.Start))
	row.Children(func() {
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Size(IconLarge, IconLarge).Style(s.TextColor(ink), s.NoShrink(true), s.Margin(calloutIconTop, 0, 0, 0))
		Body(text).Style(s.Grow(1), s.MinWidth(0)).Selectable()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if actions != nil {
			// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(SpaceM)), s.Align(s.Center), s.NoShrink(true)).Children(actions)
		}
	})
	return row
}

// Badge is a count or a short status. Its 18-point small badge is tinted
// with 10% of the signal color, so ink colors both the label and its face.
func Badge(label string, ink s.Color) ui.Element {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Background(ink.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(label).Style(s.FontSize(Scaled(TextMeta)), s.FontWeight(s.Weight(WeightMedium)), s.FontFeatures("tnum"), s.TextColor(ink), s.Background(ink.Alpha(0.10)), s.Radius(RadiusInner), s.Padding(0, t.Space(SpaceS)), s.Height(HeightBadge), s.Align(s.Center), s.Justify(s.Center), s.SingleLine(true), s.NoShrink(true))
}
