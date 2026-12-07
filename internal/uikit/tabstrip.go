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
	// Reveal scrolls this tab into view this frame. The screen sets it when
	// the active tab changed, so the reader can still scroll the strip away.
	Reveal bool
}

// DocumentTabsOptions is a document strip: fixed tabs, then the tabs that
// scroll, a new-tab button, the overflow menu and an optional control of the
// open document at the strip's right end. Callbacks receive the tab's index in
// Tabs.
type DocumentTabsOptions struct {
	Tabs          []DocumentTab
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
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.NoShrink(true), s.Height(HeightTabs), s.Width(s.Fill), s.Background(p.Window), s.Align(s.Stretch), s.Gap(t.Space(SpaceXS))).Children(func() {
		// The rule under the strip. Every tab sits above it, as in Postman;
		// the chosen tab's pill does not join the page.
		// TODO(mygo 1.0): .Background(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(HairlineWidth), s.Background(p.Border)).PassThrough(true)
		for i, item := range o.Tabs {
			if item.Fixed {
				documentTab(item, i, o)
			}
		}
		tabStripOn(p.Window, func() {
			// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Height(HeightTabs), s.Align(s.Stretch), s.Gap(t.Space(SpaceXS))).Children(func() {
				for i, item := range o.Tabs {
					if !item.Fixed {
						documentTab(item, i, o)
					}
				}
				if o.OnNew != nil {
					newDocumentTab(o)
				}
			})
		}).Style(s.Grow(1), s.Height(s.Fill))
		// With only the fixed Live tab open, the list would repeat the strip.
		if o.OnOverflow != nil && slices.ContainsFunc(o.Tabs, func(tab DocumentTab) bool { return !tab.Fixed }) {
			overflowTabs(o)
		}
		if o.Trailing != nil {
			// TODO(mygo 1.0): .Padding(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Height(HeightTabs), s.NoShrink(true), s.Align(s.Center), s.Padding(0, t.Space(SpaceM))).Children(o.Trailing)
		}
	})
}

func documentTab(item DocumentTab, index int, o DocumentTabsOptions) {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// A tab is as wide as its name: the strip holds several short documents
	// side by side instead of one long empty cell each, as VS Code's tabs.
	// The floor keeps the close mark and the dirty dot in the same place on
	// every tab; the ceiling cuts a long name with an ellipsis.
	minWidth := float32(80)
	if item.Fixed {
		// Live is one short word with its icon: it takes what it needs.
		minWidth = 0
	}
	// TODO(mygo 1.0): .Height(HeightTabs - 2*t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .MarginY(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginY(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	tab := ui.ButtonBase().Style(s.Height(HeightTabs-2*t.Space(SpaceXS)), s.Margin(t.Space(SpaceXS), 0, t.Space(SpaceXS), 0), s.MinWidth(minWidth), s.MaxWidth(200), s.NoShrink(true), s.Padding(0, t.Space(SpaceS)), s.Gap(t.Space(SpaceXS)), s.Align(s.Center), s.Radius(RadiusControl), s.BorderWidth(0), s.BorderColor(s.Transparent)).Label(item.Title)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case item.Active:
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		tab.Background(p.Foreground.Alpha(0.05)).TextColor(s.Palette.Text)
	case tab.Pressed():
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		tab.Background(p.Muted).TextColor(s.Palette.Text)
	case tab.Hovered():
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		tab.Background(p.Foreground.Alpha(0.03)).TextColor(s.Palette.Text)
	default:
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		tab.TextColor(s.Palette.TextMuted)
	}
	if item.Preview {
		// TODO(mygo 1.0): .Italic is an attribute now: put s.Italic(…) in the element's Style, given a signal or a function of the state
		tab.Italic()
	}
	if item.Reveal {
		// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
		tab.ScrollIntoView()
	}

	// A movable tab takes a drop on either half: the pointer decides whether
	// it goes before or after its target, and a 2-point accent line in the
	// gap, drawn inside the target, says where. Live is fixed and takes none,
	// so it stays first.
	dropLine, dropAfter := false, false
	if !item.Fixed && o.OnMove != nil {
		tab.Drag(index)
		// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
		if tab.Dragging() {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			tab.Style(ui.LiveOpacity(0.6))
		}
		// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
		x, _, over := tab.PointerPosition()
		dropAfter = x >= tab.Bounds().W/2
		// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
		_, dragged := ui.DragOver[int](tab)
		dropLine = dragged && over
	}

	var close ui.Element
	closeSet := false
	tab.Children(func() {
		if dropLine {
			// TODO(mygo 1.0): .Top(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Bottom(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Bottom(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			line := ui.Box().Style(s.Position(s.Absolute), s.Top(t.Space(SpaceXS)), s.Bottom(t.Space(SpaceXS)), s.Width(2), s.Background(s.Palette.
				Accent)).PassThrough(true)
			if dropAfter {
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				line.Right(-3)
			} else {
				// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
				line.Left(-3)
			}
		}
		if item.Method != "" {
			MethodLabel(item.Method).Style(s.FontSize(Scaled(TextMeta)), s.NoShrink(true))
		} else if item.Icon != nil {
			ui.Icon(item.Icon).Size(IconInline, IconInline).Style(s.NoShrink(true))
		}
		// The name takes its own width and gives way only at the ceiling:
		// a short name leaves no empty space after it, and a long one ends in
		// an ellipsis with the whole name in the tab's tip.
		title := ui.Text(item.Title).Style(s.FontSize(Scaled(TextMeta)), s.LineHeight(LineSmall), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		if item.Preview {
			// TODO(mygo 1.0): .Italic is an attribute now: put s.Italic(…) in the element's Style, given a signal or a function of the state
			title.Italic()
		}
		if item.Closable {
			// The close mark keeps the tab's end, whatever the name's length:
			// the spacer takes the room a short name leaves under the min
			// width, and the dirty dot replaces the mark there.
			ui.Spacer()
			close = documentTabClose(item, tab)
			// Postman keeps the close mark out of the strip until the tab is
			// under the pointer or keyboard; a dirty tab's dot stays visible.
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if !item.Dirty && !tab.Hovered() && !tab.FocusWithin() {
				close.Style(ui.LiveOpacity(0))
			}
			closeSet = true
		}
	})

	if o.TabMenu != nil {
		if build := o.TabMenu(index); build != nil {
			ContextMenu(tab, build)
		}
	}
	Tip(tab, item.Title)
	if !item.Fixed && o.OnMove != nil {
		// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if from, ok := ui.Drop[int](tab); ok {
			to := index
			if dropAfter {
				to++
			}
			if from < to {
				to--
			}
			if to != from && from >= 0 && from < len(o.Tabs) {
				o.OnMove(from, to)
			}
		}
	}

	if closeSet && close.Clicked() {
		if o.OnClose != nil {
			o.OnClose(index)
		}
		return
	}
	middle := false
	tab.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && ev.Button == 2 && !ev.Canceled {
			middle = true
		}
	})
	if middle {
		if o.OnClose != nil {
			o.OnClose(index)
		}
		return
	}
	// TODO(mygo 1.0): DoubleClicked() is gone: use .OnPointer and the event's click count
	if tab.DoubleClicked() && item.Preview && o.OnPin != nil {
		o.OnPin(index)
		return
	}
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if tab.Clicked() && o.OnActivate != nil {
		o.OnActivate(index)
	}
}

func documentTabClose(item DocumentTab, tab ui.Element) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	close := ui.ButtonBase().Size(16, 16).Style(s.NoShrink(true), s.Radius(RadiusInner), s.Align(s.Center), s.Justify(s.Center)).Label(locales.CloseTabNamed(item.Title))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if close.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		close.Background(p.MutedHover)
	}
	close.Children(func() {
		if item.Dirty && !tab.Hovered() {
			ui.Box().Size(7, 7).Style(s.Radius(4), s.Background(s.Palette.Text))
			return
		}
		ui.Icon(closeIcon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
	})
	return close
}

func newDocumentTab(o DocumentTabsOptions) {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	label := o.NewLabel
	if label == "" {
		label = locales.NewRequest()
	}
	size := HeightTabs - 2*t.Space(SpaceXS)
	// TODO(mygo 1.0): .MarginY(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginY(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Size(size, size).Style(s.Margin(t.Space(SpaceXS), 0, t.Space(SpaceXS), 0), s.Radius(RadiusControl), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Label(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(p.Foreground.Alpha(0.03))
	}
	button.Children(func() {
		ui.Icon(lucide.Plus()).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
	})
	button.OnClick(func() {
		o.OnNew()
	})
	Tip(button, label)
}

func overflowTabs(o DocumentTabsOptions) {
	c := ui.Current()
	t := c.Theme()
	tip := locales.AllOpenTabsCount(len(o.Tabs))
	if o.OverflowLabel != "" {
		tip = o.OverflowLabel + " (" + strconv.Itoa(len(o.Tabs)) + ")"
	}
	button := ui.ButtonBase().Label(tip)
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MarginY is an attribute now: put s.MarginY(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	button.Height(HeightControlSmall).MinWidth(HeightControlSmall).MarginY((HeightTabs-HeightControlSmall)/2).
		Padding(0, t.Space(SpaceXS)).Gap(t.Space(SpaceHair)).Radius(RadiusControl).Shrink(0).AlignItems(s.Center).Justify(s.Center)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(s.Palette.Border)
	}
	button.Children(func() {
		ui.Icon(chevronIcon).Size(IconLarge, IconLarge).Style(s.TextColor(s.Palette.TextMuted))
		// The count says how many tabs the strip holds, as Postman's list
		// button does; the tip still names the action.
		ui.Text(strconv.Itoa(len(o.Tabs))).Style(s.FontSize(Scaled(TextMeta)), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
	Tip(button, tip)
	o.OnOverflow(button)
}
