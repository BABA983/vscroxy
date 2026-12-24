package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tab is one tab of a Tabs row that says more than its label. Count is a quiet
// number after the label, as in "Headers 3"; an empty or zero one is left
// out. Ink colors the count when it reports a state, as Checks does; the zero
// color keeps it muted. Dot marks a view that has content, as Postman marks
// Params and Scripts. A dot is a signal, not a count, so a tab uses one or the
// other. Neither is part of the tab's accessible name.
type Tab struct {
	Label string
	Count string
	Ink   s.Color
	Dot   bool
}

// Tabs is a row of text tabs, each a label or a Tab; the chosen one is a soft
// ink wash under its word, as Postman's request tabs are: a small inner
// radius, a compact chip height and ink text, with a lighter wash under the
// pointer. It is never an underline, a raised chip or green: a tab is a
// filter, not a selection of data. A row inside what another row chose looks
// the same. The prefix names each tab for assistive technology, so a screen
// with two tab rows of the same labels can name the one it means.
func Tabs[T string | Tab](selected *ui.Signal[int], prefix string, tabs ...T) ui.Element {
	row := make([]Tab, len(tabs))
	for i, tab := range tabs {
		switch tab := any(tab).(type) {
		case string:
			row[i].Label = tab
		case Tab:
			row[i] = tab
		}
	}
	return tabRow(selected, prefix, row)
}

// TabDot marks content in a tab or in a collapsed group of tabs.
func TabDot() {
	ui.Box().Style(s.Width(DotSize), s.Height(DotSize), s.Radius(DotSize/2), s.Background(s.Palette.Success), s.NoShrink(true))
}

func tabRow(selected *ui.Signal[int], prefix string, tabs []Tab) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	group := ui.TabsBase(selected)
	// Postman's tab rows sit a few points apart: wide enough that the
	// chosen wash reads as its own chip, tight enough that a pane's
	// full set keeps its room.
	gap := t.Space(SpaceXS)
	// One row of words; the padding belongs to each tab, so neighbours stay
	// apart without a visible rule between them.
	group.List.Style(s.Gap(gap)).Children(func() {
		for _, tab := range tabs {
			name := tab.Label
			if prefix != "" {
				name = prefix + ": " + tab.Label
			}
			// TabsBase checks the chosen tab, and Checked draws over the
			// pointer's faces, so the choice always reads first. Every
			// level is the same chip Postman's rows use: 24 high, the
			// chosen wash when chosen, a lighter wash under the pointer,
			// and a press deeper still, so the row never shows a stronger
			// box than the choice it is holding.
			face := s.Of(
				s.Hover(s.Background(WashHover), s.TextColor(s.Palette.Text)),
				s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)),
				s.Checked(s.Background(WashChosen), s.TextColor(s.Palette.Text)),
			)
			chip := group.Tab().Label(name).Style(s.Height(HeightRow), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceXS)),
				s.Radius(RadiusInner), s.Align(s.Center), s.TextColor(s.Palette.TextMuted), face)
			chip.Children(func() {
				ui.Text(tab.Label).Style(s.FontSize(Scaled(TextSmall)))
				if tab.Dot {
					TabDot()
				}
				if tab.Count != "" && tab.Count != "0" {
					ink := s.Palette.TextMuted
					if tab.Ink != (s.Color{}) {
						ink = tab.Ink
					}
					Meta(tab.Count).Style(s.FontFeatures("tnum"), s.TextColor(ink))
				}
			})
		}
	})
	return group.List
}

// TabStrip scrolls a row of tabs sideways in a narrow pane. An edge that
// hides more tabs fades into the surface behind them, so a cut-off tab reads
// as more to scroll rather than a clipped label. The caller sizes it.
func TabStrip(tabs func()) ui.Element {
	return tabStripOn(s.Palette.Background, tabs)
}

// tabStripOn is TabStrip on a surface other than the canvas: its edges fade
// into fill.
func tabStripOn(fill s.Color, tabs func()) ui.Element {
	strip := ui.Box().Style(s.MinWidth(0), s.Overflow(s.Clip))
	scroll := ui.NewScrollState()
	return strip.Children(func() {
		scroller := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll).Scrollbars(false)
		scroller.OnScroll(func(ev ui.ScrollEvent) bool {
			// A mouse wheel's ordinary gesture is vertical, while this row
			// only goes sideways: turn a bare vertical notch into horizontal
			// travel toward the end. Shift+wheel keeps MyGo's own mapping.
			if ev.Mods != 0 || ev.DX != 0 || ev.DY == 0 {
				return false
			}
			x := scroll.X()
			next := max(0, min(x+ev.DY, scroll.MaxX()))
			if next == x {
				return false
			}
			scroll.ScrollTo(next, scroll.Y())
			return true
		}).Children(func() {
			// The strip is often taller than the tabs (a pane header):
			// centre the row in the viewport instead of leaving it at
			// the top, beside the header's own centred controls.
			ui.Row().Style(s.Height(s.Fill), s.Align(s.Center)).Children(tabs)
		})
		ui.Show(func() bool { return scroll.X() > 0.5 }, func() { edgeFade(true, fill) })
		// The trailing fade says which side hides more tabs. A row whose
		// tabs end inside its strip hides none, and fading them would read
		// as a cut-off label where the tab row keeps its whole width. MaxX
		// follows the layout, so the fade comes as the row is first laid
		// out too wide.
		ui.Show(func() bool { return scroll.X() < scroll.MaxX()-0.5 }, func() { edgeFade(false, fill) })
	})
}
