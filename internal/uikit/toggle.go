package uikit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Segmented chooses one of a few mutually exclusive modes, as AppKit draws
// one: a recessed groove and a raised thumb, concentric with it. This is
// the 24-point control; SegmentedLarge is the settings-scope size.
func Segmented(selected *ui.Signal[int], labels ...string) ui.Element {
	return segmented(selected, HeightRow, SpaceHair, RadiusControl, RadiusInner, TextMeta, false, false, labels...)
}

// SegmentedFill is Segmented stretched across its row, each segment an equal
// share with its label centered: a switch between two halves of a place, as
// the sidebar's Traffic and Collections are. Its type is one step smaller so
// three words still read whole in a narrow sidebar.
func SegmentedFill(selected *ui.Signal[int], labels ...string) ui.Element {
	return segmented(selected, HeightControl, SpaceHair, RadiusControl, RadiusInner, TextMeta-1, false, true, labels...)
}

// SegmentedLarge is the settings scope tabs: a 38-point Muted track, a
// 30-point raised canvas segment, 12-point medium text and shadow-sm.
func SegmentedLarge(selected *ui.Signal[int], labels ...string) ui.Element {
	return segmented(selected, 38, SpaceXS, RadiusPanel, RadiusInner, TextSmall, true, false, labels...)
}

// segmented draws the groove and its segments. The chosen segment is ink on
// the canvas color, raised by shadow-sm or edged by a hairline; the others
// are muted until the pointer is on them.
func segmented(selected *ui.Signal[int], height, inset, trackRadius, segmentRadius, textSize float32, raised, fill bool, labels ...string) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	parts := ui.SegmentedBase(selected)
	parts.Group.Style(style.Align(style.Stretch), style.Height(height), style.Padding(t.Space(inset)),
		style.Radius(trackRadius), style.Background(P.Muted)).Children(func() {
		padY := float32(0)
		if raised {
			padY = t.Space(SpaceS)
		}
		padX := t.Space(SpaceM)
		if raised {
			padX = t.Space(SpaceL)
		}
		for _, label := range labels {
			seg := parts.Segment().Label(label).Style(style.Radius(segmentRadius), style.Align(style.Center),
				style.FontSize(Scaled(textSize)), style.TextColor(style.Palette.TextMuted),
				style.Hover(style.TextColor(style.Palette.Text)), style.Pressed(style.TextColor(style.Palette.Text)),
				style.Checked(style.TextColor(style.Palette.Text)))
			if fill {
				// Room left over is shared out; a longer label keeps its width.
				// A three-way switch in a narrow sidebar needs every point,
				// so its segments carry no side padding of their own.
				seg.Style(style.Grow(1), style.Justify(style.Center), style.Padding(padY, 0))
			} else {
				seg.Style(style.Padding(padY, padX))
			}
			if raised {
				seg.Style(style.FontWeight(style.Weight(WeightMedium)),
					style.Checked(style.Background(P.Background), ShadowSmall.Attr()))
			} else {
				seg.Style(style.Checked(style.Background(P.Background), style.Shadow(style.BoxShadow{Spread: HairlineWidth, Color: P.Border, Inset: true})))
			}
			seg.Children(func() { ui.Text(label).Style(style.SingleLine(true)) })
		}
	})
	return parts.Group
}

// Selection is a tinted fill with the row's normal text colors. focused is
// whether the list holding the row has the keyboard focus; without it the
// fill turns to the neutral control face, so the row keeps its shape and
// still shows which one is selected without claiming the keyboard.
//
// Rows that pick a place or a thing (sidebars, trees, pick lists) are
// rounded blocks inset from the edges, as in a macOS source list: Selected.
// Rows of data in a MyGo table or list span its width and add a marker line
// at the leading edge, which keeps a selected row apart from a hovered one
// once the fill turns neutral: ListTheme and RowMarker.
// Switch is the kit's 36-by-20 switch. Its off face is a 20% muted-text track
// and a muted thumb. The on track comes from SwitchOn, so Dark can keep a
// readable edge under its knob.
func Switch(on *ui.Signal[bool]) ui.Element {
	c := ui.Current()
	sw := ui.SwitchBase(on).Style(style.Width(SettingsControlHeight), style.Height(switchHeight), style.Radius(switchHeight/2))
	pos, rtl := float32(0), false
	ui.Watch(on.Get, func(v, _ bool) {
		pos = 0
		if v {
			pos = 1
		}
		sw.Repaint()
	})
	ui.Watch(func() bool { return c.Direction() == ui.RightToLeft }, func(v, _ bool) {
		rtl = v
		sw.Repaint()
	})
	sw.Draw(func(painter *ui.Painter, r ui.Rect) {
		th := painter.Theme()
		p := Colors(th)
		// Off is MutedForeground at 20% with a MutedForeground thumb; on it
		// is the ink Primary with a pale thumb. Dark keeps a lighter on track
		// and a white thumb so the knob stays visible.
		off := p.MutedForeground.Alpha(0.2)
		knobOff, knobOn := p.MutedForeground, style.RGB(255, 255, 255)
		if !th.Dark {
			knobOn = p.PrimaryForeground
		}
		in := th.Space(SpaceHair)
		d := r.H - 2*in
		painter.Fill(r, off.Mix(p.SwitchOn, pos), r.H/2)
		at := pos
		if rtl {
			at = 1 - pos
		}
		knob := ui.Rect{X: r.X + in + at*(r.W-r.H), Y: r.Y + in, W: d, H: d}
		painter.Fill(knob, knobOff.Mix(knobOn, pos), d/2)
	})
	return sw
}

// SettingsSwitch is the 36-by-20 switch of the looser Settings skeleton.
func SettingsSwitch(on *ui.Signal[bool], label string) ui.Element {
	return Switch(on).Label(label)
}

// ModeItem is one place a ModeSwitch shows: its icon, the name assistive
// technology and tests read, and the shortcut its tip names.
type ModeItem struct {
	Icon  *ui.SVG
	Label string
	Keys  []string
}

// ModeSwitch chooses which place a sidebar shows with a row of icons, as
// Postman's sidebar and VS Code's activity bar do. The chosen icon sits on
// the chosen wash in ink; the others are muted until hovered. Each tip names
// the place and its shortcut, since the icon is the only thing drawn.
func ModeSwitch(selected *ui.Signal[int], items ...ModeItem) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	row := ui.Row().Style(style.NoShrink(true), style.Gap(t.Space(SpaceXS)), style.Align(style.Center))
	row.Children(func() {
		for i, item := range items {
			on := func() bool { return selected.Get() == i }
			b := ui.ButtonBase().Label(item.Label).Role(ui.RoleTab).Selected(on).
				Style(style.Width(HeightControl), style.Height(HeightControl), style.Padding(0), style.NoShrink(true),
					style.Justify(style.Center), style.Align(style.Center), style.Radius(RadiusControl),
					style.TextColor(style.Palette.TextMuted),
					style.Hover(style.Background(P.MutedHover), style.TextColor(style.Palette.Text)),
					style.Pressed(style.Background(P.MutedPressed), style.TextColor(style.Palette.Text)),
					style.Checked(style.Background(WashChosen), style.TextColor(style.Palette.Text)))
			b.Children(func() { ui.Icon(item.Icon).Style(style.Width(IconInline), style.Height(IconInline)) })
			b.OnClick(func() {
				if selected.Peek() != i {
					selected.Set(i)
				}
			})
			TipKeys(b, item.Label, item.Keys...)
		}
	})
	return row
}
