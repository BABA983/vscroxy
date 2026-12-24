package uikit

import (
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// DocumentTab is one tab in a document strip. It is a descriptor, not the
// document: the screen maps its own open documents to these fields.
type DocumentTab struct {
	Title string
	// Method is a request's method, printed in its method ink. A tab with no
	// method uses Icon instead.
	Method  string
	Icon    *ui.SVG
	Dirty   bool
	Preview bool
	Active  bool
	// Fixed tabs sit before the scrolling tabs and never move or close. Live
	// is the fixed tab of the main window.
	Fixed    bool
	Closable bool
	// Pinned tabs stay at the start of the scrolling tabs, as VS Code's do;
	// bulk closes skip them.
	Pinned bool
	// Reveal scrolls this tab into view as it is made. The screen sets it
	// when the active tab changed, so the reader can still scroll the strip
	// away.
	Reveal bool
}

// DocumentTabsOptions is a document strip: fixed tabs, then the tabs that
// scroll, a new-tab button, the overflow menu and an optional control of the
// open document at the strip's right end. Callbacks receive the tab's index in
// Tabs.
type DocumentTabsOptions struct {
	// Tabs gives the tabs, which the strip follows: a tab is made anew as
	// its index or any of its fields change.
	Tabs          func() []DocumentTab
	NewLabel      string
	OverflowLabel string
	// Trailing draws a control that belongs to the open document rather than
	// to the window, such as the environment a request sends in. It keeps its
	// place while the tabs scroll.
	Trailing   func()
	OnActivate func(index int)
	OnClose    func(index int)
	OnPin      func(index int)
	OnNew      func()
	// OnOverflow draws the strip's list button and hands it to the screen; the
	// screen anchors a searchable quick pick to it.
	OnOverflow func(anchor ui.Element)
	// HasHistory keeps the picker available after the last document closes.
	HasHistory func() bool
	// TabMenu builds a tab's own menu when it is right-clicked, or nil for
	// none. The strip stays generic: the screen offers only the actions that
	// tab supports, in its own words.
	TabMenu func(index int) func(*ui.Menu)
	// OnMove, when set, lets a tab be dragged to another place. to is the
	// visual index the moved tab ends at; fixed tabs never move and never
	// take a drop.
	OnMove func(from, to int)
}

// DocumentTabs draws a row of document tabs above a content area. The fixed
// tabs stay at the left while the rest scroll, a preview is italic, and a
// dirty tab shows a dot that becomes its close mark under the pointer. A
// middle click closes a tab, as it does in a browser.
//
// The strip is chrome on the shell's surface. The chosen tab is a soft ink
// wash in a rounded box, as Postman draws it, rather than a browser tab that
// joins the page below; no rule separates one tab from the next. The new-tab
// button follows the last tab, as it does in VS Code and Postman; the list of
// open tabs and the optional document control keep the strip's end.
func DocumentTabs(o DocumentTabsOptions) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// The tabs with their places in Tabs, fixed or scrolling.
	placed := func(fixed bool) func() []placedTab {
		return func() []placedTab {
			var out []placedTab
			for i, tab := range o.Tabs() {
				if tab.Fixed == fixed {
					out = append(out, placedTab{i, tab})
				}
			}
			return out
		}
	}
	same := func(p placedTab) placedTab { return p }
	return ui.Row().Style(s.NoShrink(true), s.Height(HeightTabs), s.Width(s.Fill), s.Background(P.Window), s.Align(s.Stretch), s.Gap(t.Space(SpaceXS))).Children(func() {
		// The rule under the strip. Every tab sits above it, as in Postman;
		// the chosen tab's pill does not join the page.
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(HairlineWidth), s.Background(P.Border)).PassThrough(true)
		ui.For(placed(true), same, func(p placedTab) { documentTab(p.tab, p.index, o) })
		tabStripOn(P.Window, func() {
			ui.Row().Style(s.Height(HeightTabs), s.Align(s.Stretch), s.Gap(t.Space(SpaceXS))).Children(func() {
				ui.For(placed(false), same, func(p placedTab) { documentTab(p.tab, p.index, o) })
				if o.OnNew != nil {
					newDocumentTab(o)
				}
			})
		}).Style(s.Grow(1), s.Height(s.Fill))
		if o.OnOverflow != nil {
			ui.Show(func() bool {
				return o.HasHistory != nil && o.HasHistory() || slices.ContainsFunc(o.Tabs(), func(tab DocumentTab) bool { return !tab.Fixed })
			}, func() {
				overflowTabs(o)
			})
		}
		if o.Trailing != nil {
			ui.Row().Style(s.Height(HeightTabs), s.NoShrink(true), s.Align(s.Center), s.Padding(0, t.Space(SpaceM))).Children(o.Trailing)
		}
	})
}

// placedTab is a tab and its index in Tabs: the key a tab is made under.
type placedTab struct {
	index int
	tab   DocumentTab
}

func documentTab(item DocumentTab, index int, o DocumentTabsOptions) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// A tab is as wide as its name: the strip holds several short documents
	// side by side instead of one long empty cell each, as VS Code's tabs.
	// The floor keeps the close mark and the dirty dot in the same place on
	// every tab; the ceiling cuts a long name with an ellipsis.
	minWidth := float32(80)
	if item.Fixed {
		// Live is one short word with its icon: it takes what it needs.
		minWidth = 0
	}
	face := s.Of(s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(WashHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
	if item.Active {
		face = s.Of(s.Background(WashChosen), s.TextColor(s.Palette.Text))
	}
	// The tab is a group, so its close mark shows under the pointer on the
	// tab, not only on the mark.
	tab := ui.ButtonBase().Label(item.Title).Group().Style(s.Height(HeightTabs-2*t.Space(SpaceXS)), s.Margin(t.Space(SpaceXS), 0, t.Space(SpaceXS), 0), s.MinWidth(minWidth), s.MaxWidth(200), s.NoShrink(true), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceXS)), s.Align(s.Center), s.Radius(RadiusControl), s.BorderWidth(0), s.BorderColor(s.Transparent),
		face, s.Italic(item.Preview))
	if item.Reveal {
		tab.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}

	// A movable tab takes a drop on either half: the pointer decides whether
	// it goes before or after its target, and a 2-point accent line in the
	// gap, drawn inside the target, says where. Live is fixed and takes none,
	// so it stays first.
	movable := !item.Fixed && o.OnMove != nil
	dropLine, dropAfter := ui.NewSignal(false), ui.NewSignal(false)
	if movable {
		dragging := ui.NewSignal(false)
		tab.Drag(index).OnDragging(dragging.Set).Style(s.When(dragging, s.Opacity(0.6)))
		tab.OnDragOver(func(_ int, over bool) { dropLine.Set(over) })
		tab.OnDragMove(func(_ int, at ui.Point) {
			b := tab.Bounds()
			dropAfter.Set(at.X-b.X >= b.W/2)
		})
		tab.OnDrop(func(from int, _ ui.Point) {
			to := index
			if dropAfter.Peek() {
				to++
			}
			if from < to {
				to--
			}
			if to != from && from >= 0 && from < len(o.Tabs()) {
				o.OnMove(from, to)
			}
		})
	}

	tab.Children(func() {
		if movable {
			ui.Show(dropLine, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(t.Space(SpaceXS)), s.Bottom(t.Space(SpaceXS)), s.Width(2), s.Background(s.Palette.Accent),
					s.Dynamic(func() s.Attr {
						if dropAfter.Get() {
							return s.Right(-3)
						}
						return s.Left(-3)
					})).PassThrough(true)
			})
		}
		if item.Method != "" {
			MethodLabel(item.Method).Style(s.FontSize(Scaled(TextMeta)), s.NoShrink(true))
		} else if item.Icon != nil {
			ui.Icon(item.Icon).Style(s.Width(IconInline), s.Height(IconInline), s.NoShrink(true))
		}
		// The name takes its own width and gives way only at the ceiling:
		// a short name leaves no empty space after it, and a long one ends in
		// an ellipsis with the whole name in the tab's tip.
		ui.Text(item.Title).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineSmall), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Italic(item.Preview))
		if item.Closable {
			// The close mark keeps the tab's end, whatever the name's length:
			// the spacer takes the room a short name leaves under the min
			// width, and the dirty dot replaces the mark there.
			ui.Spacer()
			documentTabClose(item).OnClick(func() {
				if o.OnClose != nil {
					o.OnClose(index)
				}
			})
		}
	})

	if o.TabMenu != nil {
		if build := o.TabMenu(index); build != nil {
			ContextMenu(tab, build)
		}
	}
	Tip(tab, item.Title)
	tab.OnPointer(func(ev ui.PointerEvent) {
		switch {
		case ev.Kind == ui.PointerRelease && ev.Button == 2:
			// A middle click closes a tab, as it does in a browser.
			if o.OnClose != nil {
				o.OnClose(index)
			}
		case ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && item.Preview && o.OnPin != nil:
			o.OnPin(index)
		}
	})
	if o.OnActivate != nil {
		tab.OnClick(func() { o.OnActivate(index) })
	}
}

// documentTabClose is a tab's close mark. Postman keeps it out of the strip
// until the tab is under the pointer or keyboard; a dirty tab's dot stays
// visible, and becomes the mark under the pointer.
func documentTabClose(item DocumentTab) ui.Element {
	shown := s.Of(s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
	close := ui.ButtonBase().Label(locales.CloseTabNamed(item.Title)).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Radius(RadiusInner), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(P.MutedHover)))
	if !item.Dirty {
		close.Style(s.Opacity(0), shown)
	}
	close.Children(func() {
		icon := ui.Icon(closeIcon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
		if item.Dirty {
			icon.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
			ui.Box().Style(s.Position(s.Absolute), s.Left(4.5), s.Top(4.5), s.Width(7), s.Height(7), s.Radius(RadiusRound), s.Background(s.Palette.Text),
				s.GroupHover(s.Opacity(0))).PassThrough(true)
		}
	})
	return close
}

func newDocumentTab(o DocumentTabsOptions) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	label := o.NewLabel
	if label == "" {
		label = locales.NewRequest()
	}
	size := HeightTabs - 2*t.Space(SpaceXS)
	button := ui.ButtonBase().Label(label).Style(s.Width(size), s.Height(size), s.Margin(t.Space(SpaceXS), 0, t.Space(SpaceXS), 0), s.Radius(RadiusControl), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
	button.Children(func() {
		ui.Icon(lucide.Plus()).Style(s.Width(IconInline), s.Height(IconInline))
	})
	button.OnClick(o.OnNew)
	Tip(button, label)
}

func overflowTabs(o DocumentTabsOptions) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	count := func() string { return strconv.Itoa(len(o.Tabs())) }
	tip := func() string {
		if o.OverflowLabel != "" {
			return o.OverflowLabel + " (" + count() + ")"
		}
		return locales.AllOpenTabsCount(len(o.Tabs()))
	}
	button := ui.ButtonBase().Label(tip).Style(s.Height(HeightControlSmall), s.MinWidth(HeightControlSmall), s.Margin((HeightTabs-HeightControlSmall)/2, 0),
		s.Padding(0, t.Space(SpaceXS)), s.Gap(t.Space(SpaceHair)), s.Radius(RadiusControl), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
	button.Children(func() {
		ui.Icon(chevronIcon).Style(s.Width(IconLarge), s.Height(IconLarge))
		// The count says how many tabs the strip holds, as Postman's list
		// button does; the tip still names the action.
		ui.Text(count).Style(s.FontSize(Scaled(TextMeta)), s.FontFeatures("tnum"), s.SingleLine(true))
	})
	Tip(button, tip)
	o.OnOverflow(button)
}
