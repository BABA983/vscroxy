package uikit

import (
	"github.com/egoist/mygo/ui"
)

// Tabs is a row of text tabs; the chosen one is a soft ink wash under its
// word, as Postman's request tabs are: a small inner radius, a compact chip
// height and ink text, with a lighter wash under the pointer. It is never an
// underline, a raised chip or green: a tab is a filter, not a selection of
// data. The prefix names each tab for assistive technology, so a screen with
// two tab rows of the same labels can name the one it means.
func Tabs(c *ui.Context, selected *int, prefix string, labels ...string) ui.Element {
	return tabs(c, selected, prefix, labels, nil, nil, nil, -1, false)
}

// CountedTabs is Tabs with a quiet count after each label, as in "Headers 3".
// A count is presentation, not part of the tab's accessible name; an empty
// or zero count is left out.
func CountedTabs(c *ui.Context, selected *int, prefix string, labels, counts []string) ui.Element {
	return tabs(c, selected, prefix, labels, counts, nil, nil, -1, false)
}

// CountedTabsWithDots is CountedTabs with a status dot after a label whose
// view has content, as Postman marks Params and Scripts. A dot is a signal,
// not a count, so a tab uses one or the other.
func CountedTabsWithDots(c *ui.Context, selected *int, prefix string, labels, counts []string, dots []bool) ui.Element {
	return tabs(c, selected, prefix, labels, counts, dots, nil, -1, false)
}

// CountedTabsWithDotsAndLink is CountedTabsWithDots with one view left out of
// the tab row while staying in its order, as Postman keeps Cookies beside its
// request tabs: the screen draws that view as a link and can still select it
// by index. link is -1 for none.
func CountedTabsWithDotsAndLink(c *ui.Context, selected *int, prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(c, selected, prefix, labels, counts, dots, nil, link, false)
}

// SubTabs is a row of tabs inside what another tab row chose, or at the head
// of a list beside an editor: the words alone carry the choice, and the chosen
// one is underlined in the primary ink. It has no chip, so a second level never
// looks like the row that holds it.
func SubTabs(c *ui.Context, selected *int, prefix string, labels ...string) ui.Element {
	return tabs(c, selected, prefix, labels, nil, nil, nil, -1, true)
}

// CountedSubTabsWithDotsAndLink is SubTabs with CountedTabsWithDotsAndLink's
// quiet counts, status dots and one linked view: a pane whose tabs are its
// name keeps the same words on the underlined row the response pane uses.
func CountedSubTabsWithDotsAndLink(c *ui.Context, selected *int, prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(c, selected, prefix, labels, counts, dots, nil, link, true)
}

// CountedSubTabsWithCountColors is CountedSubTabsWithDotsAndLink's row with an
// ink for each count, so a count that reports a state, as Checks does, carries
// the state's color. An empty color keeps the muted count.
func CountedSubTabsWithCountColors(c *ui.Context, selected *int, prefix string, labels, counts []string, inks []ui.Color) ui.Element {
	return tabs(c, selected, prefix, labels, counts, nil, inks, -1, true)
}
func tabs(c *ui.Context, selected *int, prefix string, labels, counts []string, dots []bool, inks []ui.Color, link int, sub bool) ui.Element {
	t, p := c.Theme(), Colors(c.Theme())
	group := ui.TabsBase(c, selected, len(labels))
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
	group.List.Gap(gap).Children(func() {
		for i, label := range labels {
			if i == link {
				// Keep the view's place in the tab order without drawing
				// a chip: the screen draws it as a link. A disabled,
				// zero-size tab lets the arrows step over it instead of
				// choosing an index with nothing on screen.
				group.Tab(i).Disabled(true).Width(0).Height(0).Padding(0).Shrink(0)
				continue
			}
			name := label
			if prefix != "" {
				name = prefix + ": " + label
			}
			chosen := i == *selected
			height := float32(HeightRow)
			inset := t.Space(SpaceS)
			radius := float32(RadiusInner)
			if sub {
				// A second level is words with an underline, so it keeps the
				// tighter hit area and inset that fit beside an editor.
				height, inset, radius = HeightControlSmall, t.Space(SpaceS), 0
			}
			tab := group.Tab(i).Label(name).Height(height).Padding(0, inset).Gap(t.Space(SpaceXS)).
				Radius(radius).AlignItems(ui.Center).TextColor(t.TextMuted)
			if sub {
				// The chosen word is ink over its rule; hover only darkens the
				// word, so a second level never shows a box.
				if chosen || tab.Pressed() || tab.Hovered() {
					tab.TextColor(t.Text)
				}
			} else {
				// The chosen tab is a 5% ink wash; hover is lighter, and a press
				// deepens it, so the row never shows a stronger box than the
				// choice it is holding.
				switch {
				case chosen:
					tab.Background(p.Foreground.Alpha(0.05)).TextColor(t.Text)
				case tab.Pressed():
					tab.Background(p.Muted).TextColor(t.Text)
				case tab.Hovered():
					tab.Background(p.Foreground.Alpha(0.03)).TextColor(t.Text)
				}
			}
			tab.Children(func() {
				ui.Text(c, label).FontSize(Scaled(TextSmall))
				if i < len(dots) && dots[i] {
					ui.Box(c).Size(DotSize, DotSize).Radius(DotSize / 2).Background(t.Success).Shrink(0)
				}
				if i < len(counts) && counts[i] != "" && counts[i] != "0" {
					ink := t.TextMuted
					if i < len(inks) && inks[i] != (ui.Color{}) {
						ink = inks[i]
					}
					Meta(c, counts[i]).FontFeatures("tnum").TextColor(ink)
				}
				if chosen && sub {
					// The rule spans the word, not the tab's hit area, so
					// it starts where the word does.
					ui.Box(c).Absolute().Left(inset).Right(inset).Bottom(0).
						Height(TabRuleHeight).Background(p.Primary)
				}
			})
		}
	})
	return group.List
}

// TabStrip scrolls a row of tabs sideways in a narrow pane. An edge that
// hides more tabs fades into the surface behind them, so a cut-off tab reads
// as more to scroll rather than a clipped label. The caller sizes it.
func TabStrip(c *ui.Context, tabs func()) ui.Element {
	return tabStripOn(c, c.Theme().Background, tabs)
}

// tabStripOn is TabStrip on a surface other than the canvas: its edges fade
// into fill.
func tabStripOn(c *ui.Context, fill ui.Color, tabs func()) ui.Element {
	strip := ui.Box(c).MinWidth(0).Clip()
	scroll := ui.Local(strip, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	// MaxX is what the frame laid out, so the frame that builds a strip for
	// the first time cannot know whether its tabs end inside it. That frame
	// keeps the fade, as a cut-off row needs it, and asks for the one that
	// can tell: a fade drawn over a row that fits tints its last letters.
	laidOut := ui.Local(strip, "laid-out", func() bool { return false })
	measured := *laidOut
	if !measured {
		*laidOut = true
		c.Invalidate()
	}
	return strip.Children(func() {
		scroller := ui.ScrollHorizontal(c).TrackScroll(scroll).Fill().Scrollbars(false)
		scroller.HandleInput(func(ev ui.InputEvent) bool {
			// A mouse wheel's ordinary gesture is vertical, while this row
			// only goes sideways: turn a bare vertical notch into horizontal
			// travel toward the end. Shift+wheel keeps MyGo's own mapping.
			if ev.Kind != ui.InputScroll || ev.Mods != 0 || ev.DX != 0 || ev.DY == 0 {
				return false
			}
			next := max(0, min(scroll.X+ev.DY, scroll.MaxX))
			if next == scroll.X {
				return false
			}
			scroll.X = next
			c.Invalidate()
			return true
		}).Children(tabs)
		if scroll.X > 0.5 {
			EdgeFade(c, true, fill)
		}
		// The trailing fade says which side hides more tabs. A row whose
		// tabs end inside its strip hides none, and fading them would read
		// as a cut-off label where the tab row keeps its whole width.
		if !measured || scroll.X < scroll.MaxX-0.5 {
			EdgeFade(c, false, fill)
		}
	})
}
