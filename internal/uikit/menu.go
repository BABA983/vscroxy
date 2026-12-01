package uikit

import (
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// MenuSelect is Select for choices built as a menu: a button naming the
// current one, with the same field face and chevron, that opens the menu.
func MenuSelect(c *ui.Context, current string, menu func(*ui.Menu)) ui.Element {
	b := ui.ButtonBase(c).Label(current)
	open := ui.Local(b, "menu-open", func() bool { return false })
	PopoverMenuButton(c, b, menu, ui.PopoverMenuButtonOptions{Open: open})
	b.Children(func() {
		ui.Text(c, current).FontSize(Scaled(TextBody)).SingleLine()
		chevron(c)
	})
	return selectTrigger(c, b, *open).Justify(ui.SpaceBetween).TextColor(c.Theme().Text)
}

// ToolbarSelect is MenuSelect without a field's well: the current choice and
// its chevron at toolbar height, a face only under the pointer. It is for a
// choice that sits among a pane's tabs and tools, where a filled field would
// be the one heavy thing on a quiet row.
func ToolbarSelect(c *ui.Context, current string, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(c, current, nil, menu)
}

// ToolbarSelectIcon is ToolbarSelect with an icon that names the choice's
// kind before its label, as a body view keeps its format's mark.
func ToolbarSelectIcon(c *ui.Context, current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(c, current, icon, menu)
}

// ToolbarSelectSmallIcon is ToolbarSelectIcon at the small control height with
// the tighter inset a row of body tools uses, where the full toolbar height
// would stand taller than the text it sits beside.
func ToolbarSelectSmallIcon(c *ui.Context, current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelectSized(c, current, icon, menu, HeightControlSmall, c.Theme().Space(SpaceS))
}

func toolbarSelect(c *ui.Context, current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelectSized(c, current, icon, menu, HeightControl, Scaled(ControlPaddingXSmall))
}

func toolbarSelectSized(c *ui.Context, current string, icon *ui.SVG, menu func(*ui.Menu), height, padX float32) ui.Element {
	t, p := c.Theme(), Colors(c.Theme())
	b := ui.ButtonBase(c).Label(current)
	PopoverMenuButton(c, b, menu)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(IconInline, IconInline).TextColor(t.TextMuted)
		}
		ui.Text(c, current).FontSize(Scaled(TextBody)).SingleLine()
		chevron(c)
	})
	b.Height(height).Padding(0, padX).Gap(t.Space(SpaceXS)).
		Radius(RadiusControl).AlignItems(ui.Center).Shrink(0).TextColor(t.Text)
	if !b.IsDisabled() {
		switch {
		case b.Pressed():
			b.Background(p.MutedPressed)
		case b.Hovered():
			b.Background(p.MutedHover)
		}
	} else {
		b.TextColor(t.TextMuted)
	}
	return b
}

// popoverFace gives a menu's floating panel the kit's chrome: the canvas on
// the menu shadow, edged by a hairline. A menu's panel comes from MyGo, so
// the face is applied here instead of in PopoverPanel.
func popoverFace(c *ui.Context, panel ui.Element) {
	MenuPanel(c, panel.NoShadow())
}

// MenuPanel is the chrome of a drawn menu: a 6-point panel on the
// shadow-popover's three layers. MyGo builds the items; this is the face
// they sit on. The 1-point ring is part of the shadow, not a Border token.
func MenuPanel(c *ui.Context, panel ui.Element) ui.Element {
	p := Colors(c.Theme())
	overlayShown(c)
	// The panel itself is the scroll container, so a menu long enough to run
	// past the window takes the kit's thin overlay thumb rather than the
	// editor's square 14-point bar. Every drawn menu comes through here,
	// submenus included, so this is the one place the bar is chosen.
	e := panel.Border(0, ui.Color{}).Radius(RadiusMenu).Background(p.Background).
		ScrollbarStyle(OverlayScrollbar(c.Theme()))
	return ShadowMenu.Apply(e, c.Theme().Dark)
}

// menuTheme scopes a menu's items to the menu face: a 7% ink highlight with
// ink text, a 4-point item corner and 12-point type. MyGo reads these from
// the theme while it builds the menu, so the wrapper must be around that
// build, not around the button that opens it.
func menuTheme(c *ui.Context, build func()) {
	t := c.Theme()
	p := Colors(t)
	face := *t
	face.Accent, face.AccentHover, face.AccentPressed = p.Accent, p.Accent, p.Accent
	face.AccentText = t.Text
	face.Radius, face.FontSize = RadiusInner, Scaled(TextSmall)
	c.SetTheme(&face)
	build()
	c.SetTheme(t)
}

// PopoverMenuButton gives el the kit's drawn menu: a menu button whose items
// take the menu face and whose panel is MenuPanel. opts place the menu; the
// face and the panel are the wrapper's. MyGo reads a drawn menu's highlight,
// radius and type from the theme when the button is made, not when its menu
// opens, so the scope has to cover that call: without it a menu highlights in
// the primary ink and reads as a pressed button.
func PopoverMenuButton(c *ui.Context, el ui.Element, build func(*ui.Menu), opts ...ui.PopoverMenuButtonOptions) ui.Element {
	var o ui.PopoverMenuButtonOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	o.Panel = func(panel ui.Element) { MenuPanel(c, panel) }
	menuTheme(c, func() { el.PopoverMenuButton(build, o) })
	return el
}

// SelectBaseOpen is MyGo's select for a popup the app fills itself. Pair it
// with SelectPopup: MyGo reads a popup's highlight from the theme it is built
// under, so a bare select highlights in the primary ink.
func SelectBaseOpen[T comparable](c *ui.Context, selected *T, open *bool) ui.SelectParts[T] {
	return ui.SelectBaseOpen(c, selected, open)
}

// SelectPopup shows a select's options in the kit's menu face: the item wash,
// row radius and type of a menu, on the menu panel. build fills the panel and
// its options with sel.Item.
func SelectPopup[T comparable](c *ui.Context, sel ui.SelectParts[T], build func(panel ui.Element)) {
	menuTheme(c, func() {
		sel.Popup(func(panel ui.Element) {
			popoverFace(c, panel)
			build(panel)
		})
	})
}

// ComboboxBase is SelectBaseOpen for a combobox whose suggestions the app
// fills itself; ComboboxPopup gives them the menu face. uikit.Combobox is the
// same face for MyGo's default suggestions.
func ComboboxBase(c *ui.Context, value *string) ui.ComboboxParts {
	return ui.ComboboxBase(c, value)
}

// ComboboxPopup is SelectPopup for a combobox: the suggestions take the menu
// face instead of the theme's solid highlight.
func ComboboxPopup(c *ui.Context, cb ui.ComboboxParts, build func(panel ui.Element)) {
	menuTheme(c, func() {
		cb.Popup(func(panel ui.Element) {
			popoverFace(c, panel)
			build(panel)
		})
	})
}

// ContextMenuBase is the kit's version of MyGo's drawn menu without a button,
// for a menu the app opens at a point of its own (a caret): the panel is
// MenuPanel and the items take the menu face. build fills the panel and its
// items, and must be safe to run on every frame the menu shows.
func ContextMenuBase(c *ui.Context, anchor ui.Element, open *bool, build func(menu ui.MenuParts, panel ui.Element)) {
	menu := ui.ContextMenuBase(c, anchor, open)
	menuTheme(c, func() {
		menu.Popup(func(panel ui.Element) {
			popoverFace(c, panel)
			build(menu, panel)
		})
	})
}

// MenuOptions gives a PopoverMenu the kit's menu face, so a right-click menu
// and the app's menu buttons look alike.
func MenuOptions(c *ui.Context) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Panel: func(panel ui.Element) { MenuPanel(c, panel) }}
}

// ContextMenu gives el a right-click menu with the kit's item face. MyGo
// reads a drawn menu's highlight, radius and type from the theme active while
// PopoverMenu is called, so the scope has to cover that call: without it a
// menu built under the base theme highlights in the primary ink instead of
// the menu's 7% wash.
func ContextMenu(c *ui.Context, el ui.Element, build func(*ui.Menu)) ui.Element {
	return ContextMenuOn(c, el, nil, build)
}

// ContextMenuOn is ContextMenu with onOpen called as the menu builds, before
// its items: a row the menu acts on can mark itself as the chosen one, so it
// stays identifiable after the pointer leaves it for the menu. The menu
// builds once as it opens and again after an item is chosen; onOpen should
// be safe to call both times.
func ContextMenuOn(c *ui.Context, el ui.Element, onOpen func(), build func(*ui.Menu)) ui.Element {
	menuTheme(c, func() {
		el.PopoverMenu(func(m *ui.Menu) {
			if onOpen != nil {
				onOpen()
			}
			build(m)
		}, MenuOptions(c))
	})
	return el
}

// MoreButton is the toolbar's "⋯": an IconButton with the menu on it and no
// chevron, since the three dots already say one opens. The title bar uses it.
func MoreButton(c *ui.Context, label, tip string, menu func(*ui.Menu)) ui.Element {
	b := IconButton(c, label, tip, lucide.Ellipsis())
	return PopoverMenuButton(c, b, menu)
}

// MoreMenu is the "⋯" of a row, a sidebar heading or a pane header, at the
// row-action size: HeightRowAction square with RadiusInner. It draws the same
// Ellipsis icon as MoreButton, has no face until hovered, and keeps its width
// where a row is full.
func MoreMenu(c *ui.Context, label string, menu func(*ui.Menu)) ui.Element {
	t, p := c.Theme(), Colors(c.Theme())
	ghost := *t
	ghost.Surface, ghost.SurfaceHover, ghost.SurfacePressed = ui.Color{}, p.MutedHover, p.MutedPressed
	ghost.Border = ui.Color{}
	c.SetTheme(&ghost)
	// A button of our own with a menu on it, not the library's menu button:
	// that one draws a chevron after its label, and a ⋯ already says a menu
	// opens. The menu itself is the library's, panel and motion included.
	b := ui.ButtonBase(c).Label(label)
	PopoverMenuButton(c, b, menu)
	// ButtonBase is a row with no look: the icon has to be a child, or the
	// row's menu is an empty strip with nothing to click.
	b.Children(func() { ui.Icon(c, lucide.Ellipsis()).Size(IconInline, IconInline) })
	c.SetTheme(t)
	return Tip(c, b, label).Size(HeightRowAction, HeightRowAction).Shrink(0).
		Padding(0).Radius(RadiusInner).Justify(ui.Center).AlignItems(ui.Center).TextColor(t.TextMuted)
}

// TabMenu is a tab that opens a menu instead of choosing a view: where a pane
// keeps the views it has beyond the tabs in its row, so it never needs a
// second row of them.
func TabMenu(c *ui.Context, label, name string, menu func(*ui.Menu)) ui.Element {
	t, p := c.Theme(), Colors(c.Theme())
	ghost := *t
	ghost.Surface, ghost.SurfaceHover, ghost.SurfacePressed = ui.Color{}, p.MutedHover, p.MutedPressed
	ghost.Border = ui.Color{}
	c.SetTheme(&ghost)
	b := ui.ButtonBase(c).Label(label)
	PopoverMenuButton(c, b, menu)
	// ButtonBase paints nothing of its own: the tab's words are its child.
	b.Children(func() { ui.Text(c, label).FontSize(Scaled(TextBody)).SingleLine() })
	c.SetTheme(t)
	return Tip(c, b.Label(name), name).Height(HeightControlSmall).Padding(0, Scaled(ControlPaddingXSmall)).
		Radius(RadiusControl).AlignItems(ui.Center).Gap(t.Space(SpaceXS)).FontSize(Scaled(TextBody)).TextColor(t.TextMuted)
}
