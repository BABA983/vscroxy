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
// of a list beside an editor: the words alone carry the choice, and the chosen
// one is underlined in the primary ink. It has no chip, so a second level never
// looks like the row that holds it.
func SubTabs(selected *ui.Signal[int], prefix string, labels ...string) ui.Element {
	return tabs(selected, prefix, labels, nil, nil, nil, -1, true)
}

// CountedSubTabsWithDotsAndLink is SubTabs with CountedTabsWithDotsAndLink's
// quiet counts, status dots and one linked view: a pane whose tabs are its
// name keeps the same words on the underlined row the response pane uses.
func CountedSubTabsWithDotsAndLink(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, link, true)
}

// CountedSubTabsWithCountColors is CountedSubTabsWithDotsAndLink's row with an
// ink for each count, so a count that reports a state, as Checks does, carries
// the state's color. An empty color keeps the muted count.
func CountedSubTabsWithCountColors(selected *ui.Signal[int], prefix string, labels, counts []string, inks []s.Color) ui.Element {
	return tabs(selected, prefix, labels, counts, nil, inks, -1, true)
}
func tabs(selected *ui.Signal[int], prefix string, labels, counts []string, dots []bool, inks []s.Color, link int, sub bool) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	group := ui.TabsBase(selected)
	gap := t.Space(SpaceHair)
	if sub {
		// A second level reads as words: the words keep a gap that tells
		// them apart, and the rule below them is the only mark of the
		// chosen one. The gap stays tighter than a control row's, so a
		// pane's full set of tabs keeps its room.
		gap = t.Space(SpaceS)
	}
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
			height := float32(HeightRow)
			inset := t.Space(SpaceS)
			radius := float32(RadiusInner)
			if sub {
				// A second level is words with an underline, so it keeps the
				// tighter hit area and inset that fit beside an editor.
				height, inset, radius = HeightControlSmall, t.Space(SpaceS), 0
			}
			// TabsBase checks the chosen tab, and Checked draws over the
			// pointer's faces, so the choice always reads first.
			face := s.Of(
				// The chosen word is ink over its rule; hover only darkens
				// the word, so a second level never shows a box.
				s.Hover(s.TextColor(s.Palette.Text)),
				s.Pressed(s.TextColor(s.Palette.Text)),
				s.Checked(s.TextColor(s.Palette.Text)),
			)
			if !sub {
				// The chosen tab is a 5% ink wash; hover is lighter, and a
				// press deepens it, so the row never shows a stronger box
				// than the choice it is holding.
				face = s.Of(
					s.Hover(s.Background(P.Foreground.Alpha(0.03)), s.TextColor(s.Palette.Text)),
					s.Pressed(s.Background(P.Muted), s.TextColor(s.Palette.Text)),
					s.Checked(s.Background(P.Foreground.Alpha(0.05)), s.TextColor(s.Palette.Text)),
				)
			}
			tab := group.Tab().Label(name).Style(s.Height(height), s.Padding(0, inset), s.Gap(t.Space(SpaceXS)),
				s.Radius(radius), s.Align(s.Center), s.TextColor(s.Palette.TextMuted), face)
			tab.Children(func() {
				if sub {
					// The rule spans the word alone, not the dot or count
					// after it: it lives inside the word's own box, so
					// it starts and ends where the word does.
					ui.Box().Style(s.Position(s.Relative)).Children(func() {
						ui.Text(label).Style(s.FontSize(Scaled(TextSmall)))
						ui.Show(func() bool { return selected.Get() == i }, func() {
							// Two points below the word's box: flush under
							// the glyphs the rule crowds the descenders.
							ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(-2), s.Height(TabRuleHeight), s.Background(P.Primary))
						})
					})
				} else {
					ui.Text(label).Style(s.FontSize(Scaled(TextSmall)))
				}
				if i < len(dots) && dots[i] {
					ui.Box().Style(s.Width(DotSize), s.Height(DotSize), s.Radius(DotSize/2), s.Background(s.Palette.Success), s.NoShrink(true))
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
