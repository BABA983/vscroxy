package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tabs is a row of text tabs; the chosen one is a soft ink wash under its
// word, as Postman's request tabs are: a small inner radius, a compact chip
// height and ink text, with a lighter wash under the pointer. It is never an
// underline, a raised chip or green: a tab is a filter, not a selection of
// data. The prefix names each tab for assistive technology, so a screen with
// two tab rows of the same labels can name the one it means.
func Tabs(selected *ui.Signal[int], prefix string, labels ...string) ui.Element {
	return tabs(selected, prefix, labels, nil, nil, nil, -1, false)
}

// CountedTabs is Tabs with a quiet count after each label, as in "Headers 3".
// A count is presentation, not part of the tab's accessible name; an empty
// or zero count is left out.
func CountedTabs(selected *ui.Signal[int], prefix string, labels, counts []string) ui.Element {
	return tabs(selected, prefix, labels, counts, nil, nil, -1, false)
}

// TabDot marks content in a tab or in a collapsed group of tabs.
func TabDot() {
	ui.Box().Style(s.Width(DotSize), s.Height(DotSize), s.Radius(DotSize/2), s.Background(s.Palette.Success), s.NoShrink(true))
}

// CountedTabsWithDots is CountedTabs with a status dot after a label whose
// view has content, as Postman marks Params and Scripts. A dot is a signal,
// not a count, so a tab uses one or the other.
func CountedTabsWithDots(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, -1, false)
}

// CountedTabsWithDotsAndLink is CountedTabsWithDots with one view left out of
// the tab row while staying in its order, as Postman keeps Cookies beside its
// request tabs: the screen draws that view as a link and can still select it
// by index. link is -1 for none.
func CountedTabsWithDotsAndLink(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, link, false)
}

// SubTabs is a row of tabs inside what another tab row chose, or at the head
// of a list beside an editor: the same chip row as Tabs, kept as its own
// entry point so call sites read by level.
func SubTabs(selected *ui.Signal[int], prefix string, labels ...string) ui.Element {
	return tabs(selected, prefix, labels, nil, nil, nil, -1, true)
}

// CountedSubTabsWithDotsAndLink is SubTabs with CountedTabsWithDotsAndLink's
// quiet counts, status dots and one linked view.
func CountedSubTabsWithDotsAndLink(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, link, true)
}

// CountedSubTabsWithCountColors is CountedSubTabsWithDotsAndLink's row with an
// ink for each count, so a count that reports a state, as Checks does, carries
// the state's color. An empty color keeps the muted count.
func CountedSubTabsWithCountColors(selected *ui.Signal[int], prefix string, labels, counts []string, inks []s.Color) ui.Element {
	return tabs(selected, prefix, labels, counts, nil, inks, -1, true)
}
func tabs(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool, inks []s.Color, link int, _ bool) ui.Element {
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
		for i, label := range labels {
			if i == link {
				// Keep the view's place in the tab order without drawing
				// a chip: the screen draws it as a link. A disabled,
				// zero-size tab lets the arrows step over it instead of
				// choosing an index with nothing on screen.
				group.Tab().Disabled(true).Style(s.Width(0), s.Height(0), s.Padding(0), s.Shrink(0))
				continue
			}
			name := label
			if prefix != "" {
				name = prefix + ": " + label
			}
			// TabsBase checks the chosen tab, and Checked draws over the
			// pointer's faces, so the choice always reads first. Every
			// level is the same chip Postman's rows use: 24 high, a 5%
			// ink wash when chosen, a lighter wash under the pointer,
			// and a press deeper still, so the row never shows a stronger
			// box than the choice it is holding.
			face := s.Of(
				s.Hover(s.Background(P.Foreground.Alpha(0.03)), s.TextColor(s.Palette.Text)),
				s.Pressed(s.Background(P.Muted), s.TextColor(s.Palette.Text)),
				s.Checked(s.Background(P.Foreground.Alpha(0.05)), s.TextColor(s.Palette.Text)),
			)
			tab := group.Tab().Label(name).Style(s.Height(HeightRow), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceXS)),
				s.Radius(RadiusInner), s.Align(s.Center), s.TextColor(s.Palette.TextMuted), face)
			tab.Children(func() {
				ui.Text(label).Style(s.FontSize(Scaled(TextSmall)))
				if i < len(dots) && dots[i] {
					TabDot()
				}
				if i < len(counts) && counts[i] != "" && counts[i] != "0" {
					ink := s.Palette.TextMuted
					if i < len(inks) && inks[i] != (s.Color{}) {
						ink = inks[i]
					}
					Meta(counts[i]).Style(s.FontFeatures("tnum"), s.TextColor(ink))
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
		ui.Show(func() bool { return scroll.X() > 0.5 }, func() { EdgeFade(true, fill) })
		// The trailing fade says which side hides more tabs. A row whose
		// tabs end inside its strip hides none, and fading them would read
		// as a cut-off label where the tab row keeps its whole width. MaxX
		// follows the layout, so the fade comes as the row is first laid
		// out too wide.
		ui.Show(func() bool { return scroll.X() < scroll.MaxX()-0.5 }, func() { EdgeFade(false, fill) })
	})
}
