package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// MenuSelect is Select for choices built as a menu: a button naming the
// current one, with the same field face and chevron, that opens the menu.
func MenuSelect(current string, menu func(*ui.Menu)) ui.Element {
	b := ui.ButtonBase().Label(current)
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(b, "menu-open", func() bool { return false })
	PopoverMenuButton(b, menu, ui.PopoverMenuButtonOptions{Open: open})
	b.Children(func() {
		ui.Text(current).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true))
		chevron()
	})
	return selectTrigger(b, *open).Style(s.Justify(s.SpaceBetween), s.TextColor(s.Palette.Text))
}

// ToolbarSelect is MenuSelect without a field's well: the current choice and
// its chevron at toolbar height, a face only under the pointer. It is for a
// choice that sits among a pane's tabs and tools, where a filled field would
// be the one heavy thing on a quiet row.
func ToolbarSelect(current string, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(current, nil, menu)
}

// ToolbarSelectIcon is ToolbarSelect with an icon that names the choice's
// kind before its label, as a body view keeps its format's mark.
func ToolbarSelectIcon(current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelect(current, icon, menu)
}

// ToolbarSelectSmallIcon is ToolbarSelectIcon at the small control height with
// the tighter inset a row of body tools uses, where the full toolbar height
// would stand taller than the text it sits beside.
func ToolbarSelectSmallIcon(current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	c := ui.Current()
	return toolbarSelectSized(current, icon, menu, HeightControlSmall, c.Theme().Space(SpaceS))
}

func toolbarSelect(current string, icon *ui.SVG, menu func(*ui.Menu)) ui.Element {
	return toolbarSelectSized(current, icon, menu, HeightControl, Scaled(ControlPaddingXSmall))
}

func toolbarSelectSized(current string, icon *ui.SVG, menu func(*ui.Menu), height, padX float32) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	b := ui.ButtonBase().Label(current)
	PopoverMenuButton(b, menu)
	b.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if icon != nil {
			ui.Icon(icon).Size(IconInline, IconInline).Style(s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(current).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true))
		chevron()
	})
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	b.Height(height).Padding(0, padX).Gap(t.Space(SpaceXS)).
		Radius(RadiusControl).AlignItems(s.Center).Shrink(0).TextColor(s.Palette.Text)
	// TODO(mygo 1.0): IsDisabled is gone: a drawing reads p.Disabled(), true while the element or one it is inside is disabled
	if !b.IsDisabled() {
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case b.Pressed():
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.MutedPressed)
		case b.Hovered():
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.MutedHover)
		}
	} else {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		b.TextColor(s.Palette.TextMuted)
	}
	return b
}

// popoverFace gives a menu's floating panel the kit's chrome: the canvas on
// the menu shadow, edged by a hairline. A menu's panel comes from MyGo, so
// the face is applied here instead of in PopoverPanel.
func popoverFace(panel ui.Element) {
	MenuPanel(panel.NoShadow())
}

// MenuPanel is the chrome of a drawn menu: a 6-point panel on the
// shadow-popover's three layers. MyGo builds the items; this is the face
// they sit on. The 1-point ring is part of the shadow, not a Border token.
func MenuPanel(panel ui.Element) ui.Element {
	c := ui.Current()
	p := Colors(c.Theme())
	overlayShown()
	// The panel itself is the scroll container, so a menu long enough to run
	// past the window takes the kit's thin overlay thumb rather than the
	// editor's square 14-point bar. Every drawn menu comes through here,
	// submenus included, so this is the one place the bar is chosen.
	e := panel.Border(0, s.Color{}).Radius(RadiusMenu).Background(p.Background).
		ScrollbarStyle(OverlayScrollbar(c.Theme()))
	return ShadowMenu.Apply(e, c.Theme().Dark)
}

// menuTheme scopes a menu's items to the menu face: a 7% ink highlight with
// ink text, a 4-point item corner and 12-point type. MyGo reads these from
// the theme while it builds the menu, so the wrapper must be around that
// build, not around the button that opens it.
func menuTheme(build func()) {
	c := ui.Current()
	t := c.Theme()
	p := Colors(t)
	face := *t
	face.Accent, face.AccentHover, face.AccentPressed = p.Accent, p.Accent, p.Accent
	face.AccentText = s.Palette.Text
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
func PopoverMenuButton(el ui.Element, build func(*ui.Menu), opts ...ui.PopoverMenuButtonOptions) ui.Element {
	var o ui.PopoverMenuButtonOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	o.Panel = func(panel ui.Element) { MenuPanel(panel) }
	menuTheme(func() { el.PopoverMenuButton(build, o) })
	return el
}

// SelectBaseOpen is MyGo's select for a popup the app fills itself. Pair it
// with SelectPopup: MyGo reads a popup's highlight from the theme it is built
// under, so a bare select highlights in the primary ink.
func SelectBaseOpen[T comparable](selected *T, open *bool) ui.SelectParts[T] {
	return ui.SelectBaseOpen(selected, open)
}

// SelectPopup shows a select's options in the kit's menu face: the item wash,
// row radius and type of a menu, on the menu panel. build fills the panel and
// its options with sel.Item.
func SelectPopup[T comparable](sel ui.SelectParts[T], build func(panel ui.Element)) {
	menuTheme(func() {
		sel.Popup(func(panel ui.Element) {
			popoverFace(panel)
			build(panel)
		})
	})
}

// ComboboxBase is SelectBaseOpen for a combobox whose suggestions the app
// fills itself; ComboboxPopup gives them the menu face. uikit.Combobox is the
// same face for MyGo's default suggestions.
func ComboboxBase(value *string) ui.ComboboxParts {
	return ui.ComboboxBase(value)
}

// ComboboxPopup is SelectPopup for a combobox: the suggestions take the menu
// face instead of the theme's solid highlight.
func ComboboxPopup(cb ui.ComboboxParts, build func(panel ui.Element)) {
	menuTheme(func() {
		cb.Popup(func(panel ui.Element) {
			popoverFace(panel)
			build(panel)
		})
	})
}

// ContextMenuBase is the kit's version of MyGo's drawn menu without a button,
// for a menu the app opens at a point of its own (a caret): the panel is
// MenuPanel and the items take the menu face. build fills the panel and its
// items, and must be safe to run on every frame the menu shows.
func ContextMenuBase(anchor ui.Element, open *bool, build func(menu ui.MenuParts, panel ui.Element)) {
	menu := ui.ContextMenuBase(anchor, open)
	menuTheme(func() {
		menu.Popup(func(panel ui.Element) {
			popoverFace(panel)
			build(menu, panel)
		})
	})
}

// TODO(mygo 1.0): ui.PopoverMenuOptions is gone: el.PopoverMenu(build) takes none; style the menu in build: Panel is m.Style(...), Item is m.ItemStyle(...)
// MenuOptions gives a PopoverMenu the kit's menu face, so a right-click menu
// and the app's menu buttons look alike.
func MenuOptions() ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Panel: func(panel ui.Element) { MenuPanel(panel) }}
}

// ContextMenu gives el a right-click menu with the kit's item face. MyGo
// reads a drawn menu's highlight, radius and type from the theme active while
// PopoverMenu is called, so the scope has to cover that call: without it a
// menu built under the base theme highlights in the primary ink instead of
// the menu's 7% wash.
func ContextMenu(el ui.Element, build func(*ui.Menu)) ui.Element {
	return ContextMenuOn(el, nil, build)
}

// ContextMenuOn is ContextMenu with onOpen called as the menu builds, before
// its items: a row the menu acts on can mark itself as the chosen one, so it
// stays identifiable after the pointer leaves it for the menu. The menu
// builds once as it opens and again after an item is chosen; onOpen should
// be safe to call both times.
func ContextMenuOn(el ui.Element, onOpen func(), build func(*ui.Menu)) ui.Element {
	menuTheme(func() {
		el.PopoverMenu(func(m *ui.Menu) {
			if onOpen != nil {
				onOpen()
			}
			build(m)
		}, MenuOptions())
	})
	return el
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
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	ghost := *t
	ghost.Surface, ghost.SurfaceHover, ghost.SurfacePressed = s.Color{}, p.MutedHover, p.MutedPressed
	ghost.Border = s.Color{}
	c.SetTheme(&ghost)
	// A button of our own with a menu on it, not the library's menu button:
	// that one draws a chevron after its label, and a ⋯ already says a menu
	// opens. The menu itself is the library's, panel and motion included.
	b := ui.ButtonBase().Label(label)
	PopoverMenuButton(b, menu)
	// ButtonBase is a row with no look: the icon has to be a child, or the
	// row's menu is an empty strip with nothing to click.
	b.Children(func() { ui.Icon(lucide.Ellipsis()).Size(IconInline, IconInline) })
	c.SetTheme(t)
	return Tip(b, label).Size(HeightRowAction, HeightRowAction).Style(s.NoShrink(true), s.Padding(0), s.Radius(RadiusInner), s.Justify(s.Center), s.Align(s.Center), s.TextColor(s.Palette.
		TextMuted))
}

// TabMenu is a tab that opens a menu instead of choosing a view: where a pane
// keeps the views it has beyond the tabs in its row, so it never needs a
// second row of them.
func TabMenu(label, name string, menu func(*ui.Menu)) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	ghost := *t
	ghost.Surface, ghost.SurfaceHover, ghost.SurfacePressed = s.Color{}, p.MutedHover, p.MutedPressed
	ghost.Border = s.Color{}
	c.SetTheme(&ghost)
	b := ui.ButtonBase().Label(label)
	PopoverMenuButton(b, menu)
	// ButtonBase paints nothing of its own: the tab's words are its child.
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.SingleLine(true)) })
	c.SetTheme(t)
	// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return Tip(b.Label(name), name).Style(s.Height(HeightTabs), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusControl), s.Align(s.Center), s.Gap(t.Space(SpaceXS)), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.
		TextMuted))
}
