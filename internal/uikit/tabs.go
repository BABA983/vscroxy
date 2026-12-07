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
func Tabs(selected *int, prefix string, labels ...string) ui.Element {
	return tabs(selected, prefix, labels, nil, nil, nil, -1, false)
}

// CountedTabs is Tabs with a quiet count after each label, as in "Headers 3".
// A count is presentation, not part of the tab's accessible name; an empty
// or zero count is left out.
func CountedTabs(selected *int, prefix string, labels, counts []string) ui.Element {
	return tabs(selected, prefix, labels, counts, nil, nil, -1, false)
}

// CountedTabsWithDots is CountedTabs with a status dot after a label whose
// view has content, as Postman marks Params and Scripts. A dot is a signal,
// not a count, so a tab uses one or the other.
func CountedTabsWithDots(selected *int, prefix string, labels, counts []string, dots []bool) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, -1, false)
}

// CountedTabsWithDotsAndLink is CountedTabsWithDots with one view left out of
// the tab row while staying in its order, as Postman keeps Cookies beside its
// request tabs: the screen draws that view as a link and can still select it
// by index. link is -1 for none.
func CountedTabsWithDotsAndLink(selected *int, prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, link, false)
}

// SubTabs is a row of tabs inside what another tab row chose, or at the head
// of a list beside an editor: the words alone carry the choice, and the chosen
// one is underlined in the primary ink. It has no chip, so a second level never
// looks like the row that holds it.
func SubTabs(selected *int, prefix string, labels ...string) ui.Element {
	return tabs(selected, prefix, labels, nil, nil, nil, -1, true)
}

// CountedSubTabsWithDotsAndLink is SubTabs with CountedTabsWithDotsAndLink's
// quiet counts, status dots and one linked view: a pane whose tabs are its
// name keeps the same words on the underlined row the response pane uses.
func CountedSubTabsWithDotsAndLink(selected *int, prefix string, labels, counts []string, dots []bool, link int) ui.Element {
	return tabs(selected, prefix, labels, counts, dots, nil, link, true)
}

// CountedSubTabsWithCountColors is CountedSubTabsWithDotsAndLink's row with an
// ink for each count, so a count that reports a state, as Checks does, carries
// the state's color. An empty color keeps the muted count.
func CountedSubTabsWithCountColors(selected *int, prefix string, labels, counts []string, inks []s.Color) ui.Element {
	return tabs(selected, prefix, labels, counts, nil, inks, -1, true)
}
func tabs(selected *int, prefix string, labels, counts []string, dots []bool, inks []s.Color, link int, sub bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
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
	group.List.Gap(gap).Children(func() {
		for i, label := range labels {
			if i == link {
				// Keep the view's place in the tab order without drawing
				// a chip: the screen draws it as a link. A disabled,
				// zero-size tab lets the arrows step over it instead of
				// choosing an index with nothing on screen.
				// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				group.Tab().Disabled(true).Width(0).Height(0).Padding(0).Shrink(0)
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
			// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			tab := group.Tab().Label(name).Height(height).Padding(0, inset).Gap(t.Space(SpaceXS)).
				Radius(radius).AlignItems(s.Center).TextColor(s.Palette.TextMuted)
			if sub {
				// The chosen word is ink over its rule; hover only darkens the
				// word, so a second level never shows a box.
				if chosen || tab.Pressed() || tab.Hovered() {
					tab.TextColor(s.Palette.Text)
				}
			} else {
				// The chosen tab is a 5% ink wash; hover is lighter, and a press
				// deepens it, so the row never shows a stronger box than the
				// choice it is holding.
				switch {
				case chosen:
					tab.Background(p.Foreground.Alpha(0.05)).TextColor(s.Palette.Text)
				case tab.Pressed():
					tab.Background(p.Muted).TextColor(s.Palette.Text)
				case tab.Hovered():
					tab.Background(p.Foreground.Alpha(0.03)).TextColor(s.Palette.Text)
				}
			}
			tab.Children(func() {
				ui.Text(label).Style(s.FontSize(Scaled(TextSmall)))
				if i < len(dots) && dots[i] {
					ui.Box().Size(DotSize, DotSize).Style(s.Radius(DotSize/2), s.Background(s.Palette.Success), s.NoShrink(true))
				}
				if i < len(counts) && counts[i] != "" && counts[i] != "0" {
					ink := s.Palette.TextMuted
					if i < len(inks) && inks[i] != (s.Color{}) {
						ink = inks[i]
					}
					Meta(counts[i]).Style(s.FontFeatures("tnum"), s.TextColor(ink))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if chosen && sub {
					// The rule spans the word, not the tab's hit area, so
					// it starts where the word does.
					// TODO(mygo 1.0): .Left(inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Right(inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Right(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(p.Primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Position(s.Absolute), s.Left(inset), s.Right(inset), s.Bottom(0), s.Height(TabRuleHeight), s.Background(p.Primary))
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
	c := ui.Current()
	strip := ui.Box().Style(s.MinWidth(0), s.Overflow(s.Clip))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	scroll := ui.Local(strip, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	// MaxX is what the frame laid out, so the frame that builds a strip for
	// the first time cannot know whether its tabs end inside it. That frame
	// keeps the fade, as a cut-off row needs it, and asks for the one that
	// can tell: a fade drawn over a row that fits tints its last letters.
	laidOut := ui.Local(strip, "laid-out", func() bool { return false })
	measured := *laidOut
	if !measured {
		*laidOut = true
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return strip.Children(func() {
		scroller := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll).Scrollbars(false)
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		scroller.HandleInput(func(ev ui.InputEvent) bool {
			// A mouse wheel's ordinary gesture is vertical, while this row
			// only goes sideways: turn a bare vertical notch into horizontal
			// travel toward the end. Shift+wheel keeps MyGo's own mapping.
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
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
			EdgeFade(true, fill)
		}
		// The trailing fade says which side hides more tabs. A row whose
		// tabs end inside its strip hides none, and fading them would read
		// as a cut-off label where the tab row keeps its whole width.
		if !measured || scroll.X < scroll.MaxX-0.5 {
			EdgeFade(false, fill)
		}
	})
}
