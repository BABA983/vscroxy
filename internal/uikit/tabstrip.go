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
// The strip lies on the shell and has no surface or rule of its own: the page
// below it is a card with an outline (DocumentPage), and the open tab takes the
// card's surface, breaks its top edge and carries its outline around itself.
// The new-tab button follows the last tab, as it does in VS Code and Postman;
// the list of open tabs and the optional document control keep the strip's end.
func DocumentTabs(o DocumentTabsOptions) ui.Element {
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
	var open ui.Element
	return ui.Row().Style(s.NoShrink(true), s.Height(HeightDocumentTabs), s.Width(s.Fill), s.Align(s.Stretch), s.Gap(SpaceHair), s.ZIndex(1)).Children(func() {
		ui.For(placed(true), same, func(p placedTab) { documentTab(p.tab, p.index, o, &open) })
		tabStripOn(P.Window, func() {
			ui.Row().Style(s.Height(HeightDocumentTabs), s.Align(s.Stretch), s.Gap(SpaceHair), s.Padding(0, tabFoot)).Children(func() {
				ui.For(placed(false), same, func(p placedTab) { documentTab(p.tab, p.index, o, &open) })
				if o.OnNew != nil {
					newDocumentTab(o)
				}
			})
		}).Style(s.Grow(1), s.Height(s.Fill), s.Margin(0, 0, 0, -tabFoot)) // the strip clips, so it leaves the first tab's foot its room
		if o.OnOverflow != nil {
			ui.Show(func() bool {
				return o.HasHistory != nil && o.HasHistory() || slices.ContainsFunc(o.Tabs(), func(tab DocumentTab) bool { return !tab.Fixed })
			}, func() {
				overflowTabs(o)
			})
		}
		if o.Trailing != nil {
			ui.Row().Style(s.Height(HeightDocumentTabs), s.NoShrink(true), s.Align(s.Center), s.Padding(SpaceXS, PageIconInset, 0, SpaceM)).Children(o.Trailing)
		}
	})
}

// placedTab is a tab and its index in Tabs: the key a tab is made under.
type placedTab struct {
	index int
	tab   DocumentTab
}

// documentTab draws one tab of the strip. open is the strip's handle on the
// open tab, for the keyboard to go to as the focused one closes.
func documentTab(item DocumentTab, index int, o DocumentTabsOptions, open *ui.Element) {
	// A tab is as wide as its name: the strip holds several short documents
	// side by side instead of one long empty cell each, as VS Code's tabs.
	// The floor keeps the close mark and the dirty dot in the same place on
	// every tab; the ceiling cuts a long name with an ellipsis.
	minWidth := float32(80)
	if item.Fixed {
		// Live is one short word with its icon: it takes what it needs.
		minWidth = 0
	}
	// A quiet tab's face is a row's height in the middle of the open tab's.
	inset := SpaceXS
	face := s.Of(s.Height(HeightRow), s.Margin(2*inset, 0, inset, 0), s.Radius(RadiusControl), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(WashHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
	if item.Active {
		face = s.Of(s.Height(HeightDocumentTabs-inset), s.Margin(inset, 0, 0, 0), s.Radius(RadiusPanel, RadiusPanel, 0, 0), s.TextColor(s.Palette.Text))
	}
	// The icon starts on the page's own left line. A close mark brings its own
	// room at the other end.
	end := SpaceL
	if item.Closable {
		end = SpaceM
	}
	// The tab is a group, so its close mark shows under the pointer on the
	// tab, not only on the mark.
	tab := ui.ButtonBase().Label(item.Title).Group().Style(s.MinWidth(minWidth), s.MaxWidth(WidthFieldWide), s.NoShrink(true), s.Padding(0, end, 0, SpaceL), s.Gap(SpaceS), s.Align(s.Center), s.BorderWidth(0), s.BorderColor(s.Transparent),
		face, s.Italic(item.Preview))
	if item.Active {
		*open = tab
		tab.Draw(func(p *ui.Painter, r ui.Rect) { drawOpenTab(p, r, index == 0 && item.Fixed) })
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
		if item.Reveal {
			// What scrolls into view is the tab with its feet and the
			// strip's fade on either side: flush with a cut edge, it would
			// lose its outline under the fade.
			beside := Space2XL + tabFoot
			ui.Box().Style(s.Position(s.Absolute), s.Left(-beside), s.Right(-beside), s.Top(0), s.Bottom(0)).PassThrough(true).ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		if movable {
			ui.Show(dropLine, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(SpaceXS), s.Bottom(SpaceXS), s.Width(2), s.Background(s.Palette.Accent),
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
		ui.Text(item.Title).Style(s.FontSize(Scaled(TextSmall)), s.LineHeight(LineSmall), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Italic(item.Preview))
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
	if item.Closable && o.OnClose != nil {
		// Backspace is the key a Mac's keyboard calls Delete.
		tab.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 || ev.Key != ui.KeyDelete && ev.Key != ui.KeyBackspace {
				return false
			}
			o.OnClose(index)
			// The keyboard goes on from the tab that shows now. One that
			// asks about its changes first is still here, and keeps it.
			ui.Current().Post(func() {
				if !tab.Valid() && open.Valid() {
					open.Focus(ui.FocusOptions{FocusVisible: true})
				}
			})
			return true
		})
	}
}

// documentTabClose is a tab's close mark. The open tab shows it; another
// keeps it out of the strip until the tab is under the pointer or keyboard. A
// dirty tab's dot stays visible, and becomes the mark under the pointer. The tab
// is read as one button, so the mark is the pointer's: the keyboard closes the
// focused tab with Delete, or from its menu.
func documentTabClose(item DocumentTab) ui.Element {
	shown := s.Of(s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
	close := ui.ButtonBase().TabStop(false).Label(locales.CloseTabNamed(item.Title)).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Radius(RadiusInner), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(P.MutedHover)))
	if !item.Dirty && !item.Active {
		close.Style(s.Opacity(0), shown)
	}
	close.Children(func() {
		icon := ui.Icon(closeIcon).Style(s.Width(IconMark), s.Height(IconMark), s.TextColor(s.Palette.TextMuted))
		if item.Dirty {
			icon.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
			ui.Box().Style(s.Position(s.Absolute), s.Left(4.5), s.Top(4.5), s.Width(7), s.Height(7), s.Radius(RadiusRound), s.Background(s.Palette.Text),
				s.GroupHover(s.Opacity(0))).PassThrough(true)
		}
	})
	return close
}

func newDocumentTab(o DocumentTabsOptions) {
	label := o.NewLabel
	if label == "" {
		label = locales.NewRequest()
	}
	button := ui.ButtonBase().Label(label).Style(s.Width(HeightRow), s.Height(HeightRow), s.Margin(SpaceM, 0, SpaceXS, 0), s.Radius(RadiusControl), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
	button.Children(func() {
		ui.Icon(lucide.Plus()).Style(s.Width(IconInline), s.Height(IconInline))
	})
	button.OnClick(o.OnNew)
	Tip(button, label)
}

func overflowTabs(o DocumentTabsOptions) {
	count := func() string { return strconv.Itoa(len(o.Tabs())) }
	tip := func() string {
		if o.OverflowLabel != "" {
			return o.OverflowLabel + " (" + count() + ")"
		}
		return locales.AllOpenTabsCount(len(o.Tabs()))
	}
	button := ui.ButtonBase().Label(tip).Style(s.Height(HeightControlSmall), s.MinWidth(HeightControlSmall), s.Margin(SpaceM+1, 0, 0, 0),
		s.Padding(0, SpaceXS), s.Gap(SpaceHair), s.Radius(RadiusControl), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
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

// tabFoot is how far an open tab's feet curve out over the page's top edge.
const tabFoot = 7

// drawOpenTab paints the open tab as part of the page: the card's surface up to
// the tab's top and one outline that leaves the card's edge, goes around the
// tab and comes back. The first tab shares the card's left edge, so that side
// runs straight down into it.
func drawOpenTab(p *ui.Painter, r ui.Rect, first bool) {
	const half = HairlineWidth / 2.0
	const round = RadiusPanel - half
	const k = 0.4477 // a quarter circle as a cubic curve
	l, e, y, b := r.X+half, r.X+r.W-half, r.Y+half, r.Y+r.H-half
	outline := func() *ui.Path {
		var o ui.Path
		if first {
			o.MoveTo(l, r.Y+r.H)
		} else {
			o.MoveTo(l-tabFoot, b).CubeTo(l-tabFoot*k, b, l, b-tabFoot*k, l, b-tabFoot)
		}
		return o.LineTo(l, y+round).CubeTo(l, y+round*k, l+round*k, y, l+round, y).
			LineTo(e-round, y).CubeTo(e-round*k, y, e, y+round*k, e, y+round).
			LineTo(e, b-tabFoot).CubeTo(e, b-tabFoot*k, e+tabFoot*k, b, e+tabFoot, b)
	}
	from := l - tabFoot
	if first {
		from = l
	}
	p.FillPath(outline().LineTo(e+tabFoot, r.Y+r.H).LineTo(from, r.Y+r.H).Close(), P.Background)
	p.StrokePath(outline().Cap(ui.ButtCap), HairlineWidth, P.Border)
}

// DocumentPageOptions say what lies around the page, which decides its corners.
type DocumentPageOptions struct {
	// FirstOpen: the strip's first tab is open and shares the left edge.
	FirstOpen func() bool
	// ShellAtEnd: a column follows, so the page ends in round corners of its
	// own instead of the window's edge.
	ShellAtEnd func() bool
	// PanelBelow: a panel continues the card under the page.
	PanelBelow func() bool
}

// DocumentPage is the card the open tab of DocumentTabs belongs to. It goes
// straight under the strip, and its top edge lies under the strip's last point,
// where the open tab breaks it.
func DocumentPage(o DocumentPageOptions, content func()) ui.Element {
	return ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Margin(-HairlineWidth, 0, 0, 0), s.Background(P.Background), s.Overflow(s.Clip), s.BorderColor(P.Border),
		s.Dynamic(func() s.Attr {
			radii := [4]float32{RadiusPanel, 0, 0, RadiusPanel}
			end, bottom := float32(0), float32(HairlineWidth)
			if o.ShellAtEnd() {
				radii[1], radii[2], end = RadiusPanel, RadiusPanel, HairlineWidth
			}
			if o.FirstOpen() {
				radii[0] = 0
			}
			if o.PanelBelow() {
				radii[2], radii[3], bottom = 0, 0, 0
			}
			return s.Of(s.Radius(radii[0], radii[1], radii[2], radii[3]), s.BorderWidth(HairlineWidth, end, bottom, HairlineWidth))
		})).Children(content)
}
