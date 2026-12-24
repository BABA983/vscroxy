package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// MenuSelect is Select for choices built as a menu: a button naming the
// current one, with the same field face and chevron, that opens the menu.
// current is a string, or a binding the button follows as the choice changes.
func MenuSelect[S ui.StringValue](current S, menu func(*ui.Menu)) ui.Element {
	b := ui.ButtonBase().Label(current)
	PopoverMenuButton(b, menu)
	b.Children(func() {
		ui.Text(current).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true))
		chevron()
	})
	return selectTrigger(b, false).Style(s.Justify(s.SpaceBetween), s.TextColor(s.Palette.Text))
}

// ToolbarSelect is MenuSelect without a field's well: the current choice and
// its chevron at toolbar height, a face only under the pointer. It is for a
// choice that sits among a pane's tabs and tools, where a filled field would
// be the one heavy thing on a quiet row.
func ToolbarSelect[S ui.StringValue](current S, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(current, nil, menu)
}

// ToolbarSelectIcon is ToolbarSelect with an icon that names the choice's
// kind before its label, as a body view keeps its format's mark.
func ToolbarSelectIcon[S ui.StringValue](current S, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(current, icon, menu)
}

// ToolbarSelectSmallIcon is ToolbarSelectIcon at the small control height with
// the tighter inset a row of body tools uses, where the full toolbar height
// would stand taller than the text it sits beside.
func ToolbarSelectSmallIcon[S ui.StringValue](current S, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelectSized(current, icon, menu, HeightControlSmall, ui.Untrack(ui.Current().Theme).Space(SpaceS))
}

func toolbarSelect[S ui.StringValue](current S, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelectSized(current, icon, menu, HeightControl, Scaled(ControlPaddingXSmall))
}

// toolbarSelectSized draws the choice in the text ink with a face only under
// the pointer and the press; a disabled one keeps no face and mutes its ink.
func toolbarSelectSized[S ui.StringValue](current S, icon *ui.SVG, menu func(*ui.Menu), height, padX float32) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	// The choice is the button's text, and so its accessible name when a
	// caller gives it none; a caller that names the control (its prefix, as
	// a protocol editor's "gRPC editor") keeps that name.
	b := ui.ButtonBase()
	PopoverMenuButton(b, menu)
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(current).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true))
		chevron()
	})
	return b.Style(s.Height(height), s.Padding(0, padX), s.Gap(t.Space(SpaceXS)), s.Radius(RadiusControl), s.Align(s.Center),
		s.NoShrink(true), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(P.MutedHover)), s.Pressed(s.Background(P.MutedPressed)),
		s.Disabled(s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)))
}

// popoverFace gives a popup's floating panel the kit's chrome: the canvas on
// the menu shadow, edged by a hairline. A popup's panel comes from MyGo, so
// the face is applied here instead of in PopoverPanel.
func popoverFace(panel ui.Element) {
	MenuPanel(panel)
}

// MenuPanel is the chrome of a drawn menu: an 8-point panel on the
// shadow-popover's three layers. MyGo builds the items; this is the face
// they sit on. The 1-point ring is part of the shadow, not a Border token.
// The panel itself is the scroll container, so a menu long enough to run
// past the window takes the kit's thin overlay thumb rather than the
// editor's square 14-point bar.
func MenuPanel(panel ui.Element) ui.Element {
	return panel.ScrollbarStyle(OverlayScrollbar(ui.Untrack(ui.Current().Theme))).Style(menuPanelStyle())
}

// menuPanelStyle is MenuPanel's chrome as a style, for the panels MyGo draws
// for a Menu, whose elements the kit never holds.
func menuPanelStyle() s.Attr {
	return s.Of(s.BorderWidth(0), s.Radius(RadiusMenu), s.Background(P.Background), ShadowMenu.Attr())
}

// menuItemStyle is the menu face of a drawn Menu's items: a 7% ink wash
// with ink text while highlighted, a 4-point item corner, 12-point type and
// one height, with a shortcut or without.
// The highlighted item holds the focus, and a Focused style draws over
// MyGo's own highlight, the primary ink, which would read as a pressed
// button.
func menuItemStyle() s.Attr {
	return s.Of(s.MinHeight(MenuRowHeight), s.Radius(RadiusInner), s.FontSize(Scaled(TextSmall)),
		s.Focused(s.Background(P.Accent), s.TextColor(s.Palette.Text)))
}

// PopoverMenuButton gives el the kit's drawn menu: a menu button whose items
// take the menu face and whose panel is MenuPanel's. opts place the menu and
// may open it; their Panel and Item styles go over the kit's.
func PopoverMenuButton(el ui.Element, build func(*ui.Menu), opts ...ui.PopoverMenuButtonOptions) ui.Element {
	var o ui.PopoverMenuButtonOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	o.Panel = s.Of(menuPanelStyle(), o.Panel)
	o.Item = s.Of(menuItemStyle(), o.Item)
	return el.PopoverMenuButton(build, o)
}

// SelectBaseOpen is MyGo's select for a popup the app fills itself, open while
// open is true. Pair it with SelectPopup, which gives the popup the menu's
// panel; its options are the caller's to style.
func SelectBaseOpen[T comparable](selected *ui.Signal[T], open *ui.Signal[bool]) *ui.SelectParts[T] {
	return ui.SelectBaseOpen(selected, open)
}

// SelectPopup shows a select's options on the kit's menu panel. build fills
// the panel and its options with sel.Item.
func SelectPopup[T comparable](sel *ui.SelectParts[T], build func(panel ui.Element)) {
	sel.Popup(func(panel ui.Element) {
		popoverFace(panel)
		build(panel)
	})
}

// ComboboxBase is MyGo's combobox for suggestions the app fills itself;
// ComboboxPopup gives them the menu's panel. uikit.Combobox is the same face
// for MyGo's default suggestions.
func ComboboxBase(value *ui.Signal[string]) *ui.ComboboxParts {
	return ui.ComboboxBase(value)
}

// ComboboxPopup is SelectPopup for a combobox.
func ComboboxPopup(cb *ui.ComboboxParts, build func(panel ui.Element)) {
	cb.Popup(func(panel ui.Element) {
		popoverFace(panel)
		build(panel)
	})
}

// ContextMenuBase is the kit's version of MyGo's drawn menu without a button,
// for a menu the app opens at a point of its own (a caret), while open is
// true: the panel is MenuPanel. build fills the panel and its items each time
// the menu opens.
func ContextMenuBase(anchor ui.Element, open *ui.Signal[bool], build func(menu *ui.MenuParts, panel ui.Element)) {
	menu := ui.ContextMenuBase(anchor, open)
	menu.Popup(func(panel ui.Element) {
		popoverFace(panel)
		build(menu, panel)
	})
}

// ContextMenu gives el a right-click menu with the kit's panel and item face,
// so a right-click menu and the app's menu buttons look alike.
func ContextMenu(el ui.Element, build func(*ui.Menu)) ui.Element {
	return ContextMenuOn(el, nil, build)
}

// ContextMenuOn is ContextMenu with onOpen called as the menu builds, before
// its items: a row the menu acts on can mark itself as the chosen one, so it
// stays identifiable after the pointer leaves it for the menu. The menu
// builds each time it opens.
func ContextMenuOn(el ui.Element, onOpen func(), build func(*ui.Menu)) ui.Element {
	return el.PopoverMenu(func(m *ui.Menu) {
		// The face goes first, so the submenus build takes it too.
		m.Style(menuPanelStyle()).ItemStyle(menuItemStyle())
		if onOpen != nil {
			onOpen()
		}
		build(m)
	})
}

// MoreButton is the toolbar's "⋯": an IconButton with the menu on it and no
// chevron, since the three dots already say one opens. The title bar uses it.
func MoreButton(label, tip string, menu func(*ui.Menu)) ui.Element {
	b := IconButton(label, tip, lucide.Ellipsis())
	return PopoverMenuButton(b, menu)
}

// MoreMenu is the "⋯" of a row, a sidebar heading or a pane header, at the
// row-action size: HeightRowAction square with RadiusInner. It draws the same
// Ellipsis icon as MoreButton, has no face until hovered, and keeps its width
// where a row is full.
func MoreMenu(label string, menu func(*ui.Menu)) ui.Element {
	// A button of our own with a menu on it, not the library's menu button:
	// that one draws a chevron after its label, and a ⋯ already says a menu
	// opens. The menu itself is the library's, panel and motion included.
	b := ui.ButtonBase().Label(label)
	PopoverMenuButton(b, menu)
	// ButtonBase is a row with no look: the icon has to be a child, or the
	// row's menu is an empty strip with nothing to click.
	b.Children(func() { ui.Icon(lucide.Ellipsis()).Style(s.Width(IconInline), s.Height(IconInline)) })
	return Tip(b, label).Style(s.Width(HeightRowAction), s.Height(HeightRowAction), s.NoShrink(true), s.Padding(0), s.Radius(RadiusInner),
		s.Justify(s.Center), s.Align(s.Center), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(P.MutedHover), s.TextColor(s.Palette.Text)), s.Pressed(s.Background(P.MutedPressed), s.TextColor(s.Palette.Text)))
}

// TabMenu is a tab that opens a menu instead of choosing a view: where a pane
// keeps the views it has beyond the tabs in its row, so it never needs a
// second row of them. Like MoreMenu it has no face until hovered.
func TabMenu(label, name string, menu func(*ui.Menu)) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	b := ui.ButtonBase().Label(label)
	PopoverMenuButton(b, menu)
	// ButtonBase paints nothing of its own: the tab's words are its child.
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true)) })
	// The button keeps the header's full height as its click area, but
	// its hover face and focus ring are a tab-height pill centred in it: a full-height
	// wash towered over the 22-point tabs and the 24-point row actions
	// beside it. Painted here, since a Hover background fills the box.
	b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		inset := float32(HeightTabs-HeightControlSmall) / 2
		pill := ui.Rect{X: r.X, Y: r.Y + inset, W: r.W, H: r.H - 2*inset}
		switch {
		case p.Pressed():
			p.Fill(pill, P.MutedPressed, RadiusControl)
		case p.Hovered():
			p.Fill(pill, P.MutedHover, RadiusControl)
		}
		if b.FocusVisible() {
			p.FocusRing(pill, RadiusControl)
		}
	}).FocusRing(false)
	return Tip(b.Label(name), name).Style(s.Height(HeightTabs), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusControl), s.Align(s.Center),
		s.Gap(t.Space(SpaceXS)), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
}
