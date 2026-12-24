// Package uikit is vscroxy's design system: the tokens, themes and
// components every screen is built from. It depends only on MyGo; screens
// name roles and variants here instead of colors and sizes.
package uikit

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared metrics. Container geometry stays with each screen; these describe
// controls, not a new layout for the shell or inspector.
//
// Units: heights, insets, widths and radii are points the kit fixes. Spacing
// is the one exception: the Space names are multiples of the theme's grid,
// read through t.Space, so a local theme can tighten a dense table.
const (
	// Sizes follow the text scale: 11/12/13/16/20 at the usual
	// font size, with two weights (400 and 500). Monospace is only for wire
	// data: paths, header values, numbers and bodies.
	WeightMedium = 500
	TextMeta     = 11 // counts, timestamps and sizes
	TextData     = 12 // monospace data in rows and fields
	TextSmall    = 12 // secondary interface text and popover descriptions
	TextBody     = 13 // prose, labels and controls
	TextTitle    = 16 // a dialog, a pane or the request an inspector shows
	TextDisplay  = 20 // a first-run title or a command palette's heading
	// Line heights are multiples of the font size, pinned to the text
	// scale: 11/13.6, 12/16, 13/20, 16/24 and 20/28. Prose uses
	// the body's 20/13 leading.
	LineMeta    = 13.6 / 11.0
	LineSmall   = 16.0 / 12.0
	LineBody    = 20.0 / 13.0
	LineProse   = LineBody
	LineTitle   = 24.0 / 16.0
	LineDisplay = 28.0 / 20.0

	// SpaceGrid is the default theme's grid in points, which every Space name
	// multiplies. A local theme may tighten it, as a dense table does.
	SpaceGrid = 4

	// Spacing names, as multiples of the grid (4 points under the default
	// theme). Screens use these names, never a bare number, so a gap means
	// the same thing in every pane.
	SpaceHair    = 0.5 // 2: a hairline between two marks
	SpaceXS      = 1   // 4: an icon and its label, tabs in a row
	SpaceS       = 1.5 // 6: inside a control, between a title and its meta
	SpaceM       = 2   // 8: controls in one row
	SpaceCompact = 2.5 // 10: a tip's and a toast's inner gap
	SpaceL       = 3   // 12: a panel's padding and the gap inside a group
	SpaceXL      = 4   // 16: between groups
	SpaceXXL     = 5   // 20: a large group's gap
	Space2XL     = 6   // 24: between sections
	Space3XL     = 8   // 32: between the parts of a page

	// GridCellPadding is the room a key/value grid cell's content keeps from
	// the dividers on each side. A screen that measures a column's content
	// adds twice it to know the column's width.
	GridCellPadding = SpaceM

	// Bar heights, as in Proxyman and Xcode: the title bar, a pane header or
	// filter bar, and the one-row strip that holds a sidebar heading or the
	// activity line.
	HeightBar  = 40
	HeightTabs = 32
	// HeightDocumentTabs is the strip over the page: SpaceXS of shell, then an
	// open tab of 32 that stands on the page's top edge. HeightPageRow is a row
	// across the page or a column beside it: the breadcrumb, the address, a
	// toolbar, a pane's tabs. A row inside a pane is HeightTabs.
	HeightDocumentTabs = 36
	HeightPageRow      = 40
	HeightStatus       = 24 // the activity strip's one row and a sidebar section heading
	// HeightFooter is the footer bar under the window: its actions, counts and
	// the tools that are on.
	HeightFooter = 28
	// Heights of what a person presses, types in or picks. HeightControl is
	// the default for forms, toolbars and primary actions; HeightControlSmall
	// is for inline actions, pane tabs and the footer. HeightRow is a table
	// row, a list row or a sidebar item.
	HeightControl      = 28
	HeightControlSmall = 22
	HeightBadge        = 18 // an h-4.5 status badge
	HeightRow          = 24
	// HeightGridRow is one row of a key/value grid, header included. It sits
	// between a 24-point list row and a 28-point control, as Postman's dense
	// Params and Headers tables do.
	HeightGridRow     = 26
	HeightSearchField = 32            // a page's own search, as Settings has
	HeightPaneSearch  = HeightControl // a filter inside a pane or a sidebar, level with its row's buttons
	// HeightRowAction is an icon action or a ⋯ inside a row, a sidebar
	// heading or a pane header. It is centered, so it leaves RowActionInset
	// above and below in a 24-point row; its corner is RadiusInner, which is
	// the row's RadiusControl less that inset.
	HeightRowAction = 20
	RowActionInset  = (HeightRow - HeightRowAction) / 2
	// HeightChip is a query chip in a search field: the field is HeightRow
	// (24) tall, the chip is centered in it and leaves 3 above and below, and
	// its corners are RadiusInner. The field's sides take SpaceM, as
	// SearchField's do, so the first chip clears the edge.
	HeightChip = 18
	// Insets: the padding a surface gives its content. A component builds its
	// own from these; a screen never pads a control itself.
	ControlPaddingX      = 12 // a default control, left and right
	ControlPaddingXSmall = 8  // a small control, a chip, a row's sides
	PanelPadding         = 12 // a panel's content and a pane header's sides
	// PageIconInset is what a row leaves before or after a RowIconButton so
	// the glyph, not its button, lies on the PanelPadding line.
	PageIconInset        = PanelPadding - (HeightRowAction-IconInline)/2
	TipPaddingX          = 4
	TipPaddingY          = 2
	ToastPaddingX        = 16
	ToastPaddingY        = 8
	ToastWidth           = 480 // a toast is at most this wide
	CardTipWidth         = 320 // a w-80 hover card
	CardTipPaddingX      = 12  // a hover card, left and right
	CardTipPaddingY      = 12  // top
	CardTipPaddingBottom = 12  // bottom; the card's inset is even on all four sides
	// A settings card row's padding: the horizontal inset controls and the
	// card's edge share, and the vertical room that keeps a two-line title
	// and description off the row's top and bottom edges.
	CardPaddingX    = SpaceXL * SpaceGrid // 16
	CardRowPaddingY = SpaceL * SpaceGrid  // 12
	// Corners stay concentric: something nested in a padded container takes
	// the container's radius less the padding, which is RadiusInner. The
	// workspace stops at RadiusPanel. What floats takes one of three steps:
	// a menu or a hover card RadiusMenu, a floating panel RadiusCard, and a
	// dialog or a toast RadiusDialog. A menu's 4-point padding leaves its
	// items RadiusInner; the palette's leaves its rows RadiusPanel.
	RadiusTight   = 3 // a toggle 3 points inside a field, a mark on text
	RadiusInner   = 4
	RadiusControl = 6
	RadiusPanel   = 8
	RadiusMenu    = 8
	RadiusCard    = 12
	RadiusDialog  = 16
	// RadiusRound makes a dot, a disc or a bar's ends round at any size: a
	// corner is never drawn larger than half its box.
	RadiusRound = 999
	// HairlineWidth is the one-point edge every hairline, field edge and
	// separator is drawn with.
	HairlineWidth = 1
	// DividerWidth is the line a dragged divider or a drop shows.
	DividerWidth = 2
	IconMark     = 12
	IconInline   = 14
	IconLarge    = 16
	// Widths for the fields and pickers a form lays out. A screen picks one
	// of these instead of writing its own number.
	WidthNarrow    = 120
	WidthPicker    = 140
	WidthField     = 160
	WidthFieldWide = 200
	WidthWide      = 240 // a wide field, a popover or a timing card
	WidthNumber    = 88  // a number field: a port, a status, a count
	DialogSmall    = 480
	DialogMedium   = 640
	DialogLarge    = 840
	// DialogConfirm is a confirmation's narrower panel: a question, a few
	// lines about it and the buttons that answer it, not a form.
	DialogConfirm = 400
	// The floating scale. The workspace keeps its 24-point rows and 28/22
	// controls; menus, popovers, dialogs, toasts and Settings use these.
	MenuRowHeight     = 28
	PopoverPadding    = 16
	DialogPadding     = 24
	DialogGap         = 16
	SettingsWidth     = 620
	SettingsPageWidth = 760 // a settings page's readable column, left-aligned
	SettingsRowHeight = 48
	// WindowMargin is the space a modal, a toast or a popover keeps from the
	// window's edge, on each side.
	WindowMargin            = 16
	CompletionWidth         = 400 // the list of completions under a text area
	TipMaxWidth             = 450 // a tip wraps at this width
	CardKeyWidth            = 72  // a card's key column
	DotSize                 = 6   // a status or a legend dot
	HeightInlineKbd         = 19  // a shortcut keycap in a menu or command row
	KbdPaddingX             = 4
	SettingsControlHeight   = 36
	CommandPaletteWidth     = 720
	CommandPaletteInputRow  = 48
	CommandPaletteInputSize = 16
	CommandPaletteRow       = 40
	CommandPaletteRowSize   = 14
	CommandPaletteRowInset  = 4
	// FontUI and FontMono are per platform: font_darwin.go, font_other.go.
)

// Shadow is the kit's floating elevation. Its layers map to --shadow-sm/md/lg
// and the shadow-popover ring; a menu takes a deeper Dark variant. The
// workspace has no shadow.
type shadowLayer struct {
	x, y, blur, spread float32
	light, dark        style.Color
}

type Shadow struct {
	layers []shadowLayer
}

var (
	ShadowKbd = Shadow{layers: []shadowLayer{
		{0, 0, 0, HairlineWidth, style.RGBA(0, 0, 0, 0.1), style.RGBA(255, 255, 255, 0.1)},
		{0, 1, 3, 0, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
		{0, 1, 2, -1, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
	}}
	ShadowPopover = Shadow{layers: []shadowLayer{
		{0, 0, 0, HairlineWidth, style.RGBA(0, 0, 0, 0.08), style.RGBA(255, 255, 255, 0.1)},
		{0, 4, 6, -1, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
		{0, 2, 4, -2, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
	}}
	ShadowDialog = Shadow{layers: []shadowLayer{
		{0, 10, 15, -3, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
		{0, 4, 6, -4, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.1)},
	}}
	ShadowMenu = Shadow{layers: []shadowLayer{
		{0, 0, 0, HairlineWidth, style.RGBA(0, 0, 0, 0.08), style.RGBA(255, 255, 255, 0.1)},
		{0, 4, 6, -1, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.8)},
		{0, 2, 4, -2, style.RGBA(0, 0, 0, 0.1), style.RGBA(0, 0, 0, 0.6)},
	}}
)

// Attr is the shadow as a style attribute: its layers under the element,
// each in a color that follows the window's theme as it paints, so Dark's
// white ring and deeper menu layers need no binding. A style holds one
// shadow list, so an element's other shadows, as an inset hairline, come in
// extra.
func (sh Shadow) Attr(extra ...style.BoxShadow) style.Attr {
	layers := make([]style.BoxShadow, 0, len(sh.layers)+len(extra))
	layers = append(layers, extra...)
	for _, layer := range sh.layers {
		layers = append(layers, style.BoxShadow{X: layer.x, Y: layer.y, Blur: layer.blur, Spread: layer.spread,
			Color: style.LightDark(layer.light, layer.dark)})
	}
	return style.Shadow(layers)
}

// Apply styles e with Attr. The colors follow the window's theme as it
// paints, so dark is no longer read.
func (sh Shadow) Apply(e ui.Element, dark bool) ui.Element {
	return e.Style(sh.Attr())
}

// TextScale follows the desktop's text size, as the theme's own font size does:
// a control that names one of the sizes above asks for it through here, so the
// four sizes keep their proportions at any scale.
var textScale float32 = 1

// SetTextScale makes the sizes follow the desktop's text size: 1 is usual, 1.5
// half again as large. It is one value for the process, which is what a desktop
// has: every window of the app follows the same setting, and a theme cannot
// carry its own scale because a size is asked for where a control is built,
// without the theme at hand.
func SetTextScale(scale float32) {
	if scale <= 0 {
		scale = 1
	}
	textScale = scale
}

// TextScale is the scale the desktop asks for, 1 at the usual size.
func TextScale() float32 { return textScale }

// Scaled is a size from the scale the desktop asks for.
func Scaled(size float32) float32 {
	return float32(math.Round(float64(size * textScale)))
}
