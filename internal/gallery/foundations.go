package gallery

import (
	"fmt"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// foundations is the token plates: the palette in both themes, the four text
// sizes, spacing and corners, the two icon sizes and the kit's durations.
func (g *Gallery) foundations() *Group {
	return &Group{ID: "foundations", Title: "Foundations", Entries: []*Entry{
		{ID: "palette", Title: "Palette", Note: "Every Palette field, Light and Dark side by side", Height: 1120, build: palettePlate},
		{ID: "type", Title: "Type", Note: "Five sizes, two weights; monospace is wire data only", Height: 620, build: typePlate},
		{ID: "space", Title: "Space, corners and sizes", Note: "Named spacing, six radii, bar, control and row heights, and field widths", Height: 1000, build: spacePlate},
		{ID: "insets", Title: "Insets", Note: "The padding each surface gives its content", Height: 560, build: insetPlate},
		{ID: "elevation", Title: "Elevation", Note: "Three shadows and the dialog scrim, Light and Dark", Height: 520, build: elevationPlate},
		{ID: "icons", Title: "Icons", Note: "16 inline with a label, 14 inline in text", Height: 420, build: iconPlate},
		{ID: "motion", Title: "Motion", Note: "No decorative transition; what still moves is state or the user's own drag", Height: 360, build: motionPlate},
	}}
}

// paletteFields is every semantic role, in the order the Palette declares them.
var paletteFields = []struct {
	name  string
	color func(*uikit.Palette) style.Color
}{
	{"Window", func(p *uikit.Palette) style.Color { return p.Window }},
	{"Background", func(p *uikit.Palette) style.Color { return p.Background }},
	{"Input", func(p *uikit.Palette) style.Color { return p.Input }},
	{"Border", func(p *uikit.Palette) style.Color { return p.Border }},
	{"Muted", func(p *uikit.Palette) style.Color { return p.Muted }},
	{"MutedHover", func(p *uikit.Palette) style.Color { return p.MutedHover }},
	{"MutedPressed", func(p *uikit.Palette) style.Color { return p.MutedPressed }},
	{"Foreground", func(p *uikit.Palette) style.Color { return p.Foreground }},
	{"MutedForeground", func(p *uikit.Palette) style.Color { return p.MutedForeground }},
	{"Faint", func(p *uikit.Palette) style.Color { return p.Faint }},
	{"Primary", func(p *uikit.Palette) style.Color { return p.Primary }},
	{"PrimaryHover", func(p *uikit.Palette) style.Color { return p.PrimaryHover }},
	{"PrimaryPressed", func(p *uikit.Palette) style.Color { return p.PrimaryPressed }},
	{"PrimaryForeground", func(p *uikit.Palette) style.Color { return p.PrimaryForeground }},
	{"Accent", func(p *uikit.Palette) style.Color { return p.Accent }},
	{"Ring", func(p *uikit.Palette) style.Color { return p.Ring }},
	{"Success", func(p *uikit.Palette) style.Color { return p.Success }},
	{"Info", func(p *uikit.Palette) style.Color { return p.Info }},
	{"Warning", func(p *uikit.Palette) style.Color { return p.Warning }},
	{"Danger", func(p *uikit.Palette) style.Color { return p.Danger }},
	{"MethodGet", func(p *uikit.Palette) style.Color { return p.MethodGet }},
	{"MethodPost", func(p *uikit.Palette) style.Color { return p.MethodPost }},
	{"MethodPatch", func(p *uikit.Palette) style.Color { return p.MethodPatch }},
	{"Socket", func(p *uikit.Palette) style.Color { return p.Socket }},
	{"Inverse", func(p *uikit.Palette) style.Color { return p.Inverse }},
	{"InverseText", func(p *uikit.Palette) style.Color { return p.InverseText }},
	{"Scrim", func(p *uikit.Palette) style.Color { return p.Scrim }},
	{"Shadow", func(p *uikit.Palette) style.Color { return p.Shadow }},
}

func palettePlate() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.Space2XL)), style.Align(style.Start)).Children(func() {
		for _, theme := range []struct {
			name string
			dark bool
		}{{"Light", false}, {"Dark", true}} {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Themed(uikit.Theme(theme.dark)).Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusPanel)).Children(func() {
				uikit.Label(theme.name)
				ui.Column().Style(style.Gap(0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, field := range paletteFields {
						pal := uikit.Colors(c.Theme())
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Height(32), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.BorderColor(style.Palette.
							Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
							ui.Text(field.name).Style(style.FontSize(uikit.Scaled(uikit.TextBody)), style.Grow(1), style.SingleLine(true))
							swatch(field.color(pal), pal)
							uikit.Mono(colorHex(field.color(pal))).Width(150).TextColor(style.Palette.TextMuted)
						})
					}
				})
			})
		}
	})
}

// swatch is one color over the surface it is used on, edged so a light color
// on a light canvas still has an edge.
func swatch(color style.Color, pal *uikit.Palette) {
	// TODO(mygo 1.0): .Background(pal.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(pal.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Size(20, 20).Style(style.NoShrink(true), style.Radius(uikit.RadiusInner), style.Background(pal.Background), style.BorderWidth(1), style.BorderColor(pal.Border)).Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(uikit.RadiusInner), style.Background(color))
	})
}

// colorHex is a color as CSS writes it, with its alpha when it has one.
func colorHex(color style.Color) string {
	hex := fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B)
	if color.A < 255 {
		return fmt.Sprintf("%s · %d%%", hex, int(float32(color.A)/255*100+0.5))
	}
	return hex
}

func typePlate() {
	c := ui.Current()
	t := c.Theme()
	rows := []struct {
		role   string
		size   float32
		sample func(*ui.Context, string) ui.Element
		text   string
	}{
		{"Meta", uikit.TextMeta, uikit.Meta, "12 ms · 4.2 KB · 15:04:05 · 1,159 requests"},
		{"Data", uikit.TextData, uikit.Mono, "GET /v1/projects?page=2&limit=50"},
		{"Small", uikit.TextSmall, uikit.Small, "The certificate is checked against the system roots."},
		{"Body", uikit.TextBody, uikit.Body, "The request was replayed with the draft's headers."},
		{"Title", uikit.TextTitle, uikit.Heading, "Request editor"},
		{"Display", uikit.TextDisplay, uikit.Display, "Choose where to start"},
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		for _, row := range rows {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.MinHeight(44), style.Gap(t.Space(uikit.SpaceXL)), style.Align(style.Center), style.BorderColor(style.Palette.
				Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(style.Width(uikit.WidthNarrow), style.Gap(0)).Children(func() {
					uikit.Label(row.role)
					uikit.Meta(fmt.Sprintf("%g px · %g at 1.35×", row.size, uikit.Scaled(row.size)))
				})
				row.sample(row.text).Grow(1).SingleLine()
			})
		}
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
		uikit.Body("Body 400").Grow(1)
		ui.Text("Body 500").Style(style.FontSize(uikit.Scaled(uikit.TextBody)), style.FontWeight(500), style.Grow(1))
		uikit.Mono("Mono 400 · 0O1lI").Grow(1)
	})
}

func spacePlate() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Label("Spacing · each name is a multiple of the 4-point grid")
		for _, s := range []struct {
			name string
			n    float32
		}{{"SpaceHair", uikit.SpaceHair}, {"SpaceXS", uikit.SpaceXS}, {"SpaceS", uikit.SpaceS}, {"SpaceM", uikit.SpaceM}, {"SpaceCompact", uikit.SpaceCompact}, {"SpaceL", uikit.SpaceL}, {"SpaceXL", uikit.SpaceXL}, {"SpaceXXL", uikit.SpaceXXL}, {"Space2XL", uikit.Space2XL}, {"Space3XL", uikit.Space3XL}} {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Meta(s.name).Width(uikit.WidthNarrow)
				// TODO(mygo 1.0): .Width(t.Space(s.n)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(uikit.Colors(t).MutedPressed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(12), style.Width(t.Space(s.n)), style.Radius(2), style.Background(uikit.Colors(t).MutedPressed))
				uikit.Meta(fmt.Sprintf("%g px", t.Space(s.n)))
			})
		}
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Label("Corners")
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
			for _, r := range []struct {
				name   string
				radius float32
			}{{"RadiusInner", uikit.RadiusInner}, {"RadiusControl", uikit.RadiusControl}, {"RadiusPanel", uikit.RadiusPanel}, {"RadiusMenu", uikit.RadiusMenu}, {"RadiusCard", uikit.RadiusCard}, {"RadiusDialog", uikit.RadiusDialog}} {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					// TODO(mygo 1.0): .Radius(r.radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(uikit.Colors(t).Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Size(96, 56).Style(style.Radius(r.radius), style.Background(uikit.Colors(t).Muted), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(style.Palette.
						Border))
					uikit.Label(r.name)
					uikit.Meta(fmt.Sprintf("%g px", r.radius))
				})
			}
		})
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Label("Bars, controls and rows")
		for _, h := range []struct {
			name   string
			height float32
		}{{"HeightBar", uikit.HeightBar}, {"HeightTabs", uikit.HeightTabs}, {"HeightStatus", uikit.HeightStatus}, {"HeightFooter", uikit.HeightFooter}, {"HeightControl", uikit.HeightControl}, {"HeightControlSmall", uikit.HeightControlSmall}, {"HeightRow", uikit.HeightRow}} {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Meta(h.name).Width(uikit.WidthNarrow)
				// TODO(mygo 1.0): .Height(h.height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(uikit.Colors(t).Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(h.height), style.Width(uikit.WidthField), style.Radius(2), style.Background(uikit.Colors(t).Muted))
				uikit.Meta(fmt.Sprintf("%g px", h.height))
			})
		}
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Label("Widths for fields and pickers")
		for _, w := range []struct {
			name  string
			width float32
		}{{"WidthNarrow", uikit.WidthNarrow}, {"WidthPicker", uikit.WidthPicker}, {"WidthField", uikit.WidthField}, {"WidthFieldWide", uikit.WidthFieldWide}, {"WidthWide", uikit.WidthWide}} {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Meta(w.name).Width(uikit.WidthNarrow)
				// TODO(mygo 1.0): .Width(w.width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(uikit.Colors(t).Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(uikit.HeightControlSmall), style.Width(w.width), style.Radius(2), style.Background(uikit.Colors(t).Muted))
				uikit.Meta(fmt.Sprintf("%g px", w.width))
			})
		}
	})
}

// insetPlate shows each inset: the padding a surface gives its content, drawn
// as the surface with a block of content inside it.
func insetPlate() {
	c := ui.Current()
	t, p := c.Theme(), uikit.Colors(c.Theme())
	insets := []struct {
		name string
		x, y float32
	}{
		{"ControlPaddingX · default control", uikit.ControlPaddingX, 0},
		{"ControlPaddingXSmall · small control, chip", uikit.ControlPaddingXSmall, 0},
		{"PanelPadding · panel and pane header", uikit.PanelPadding, uikit.PanelPadding},
		{"PopoverPadding · popover", uikit.PopoverPadding, uikit.PopoverPadding},
		{"DialogPadding · dialog", uikit.DialogPadding, uikit.DialogPadding},
		{"TipPadding · tooltip", uikit.TipPaddingX, uikit.TipPaddingY},
		{"CardTipPadding · hover card", uikit.CardTipPaddingX, uikit.CardTipPaddingY},
		{"ToastPadding · toast", uikit.ToastPaddingX, uikit.ToastPaddingY},
		{"CardPadding · settings row", uikit.CardPaddingX, uikit.CardRowPaddingY},
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Label("Insets · the padding a surface gives its content, in points")
		for _, in := range insets {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Meta(fmt.Sprintf("%s · %g × %g", in.name, in.x, in.y)).Width(300)
				// TODO(mygo 1.0): .Padding(in.y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .InsetShadow(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(in.y, in.x), style.Background(p.Window), style.Radius(uikit.RadiusPanel), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: uikit.HairlineWidth, Color: p.Border, Inset: true})).Children(func() {
					// TODO(mygo 1.0): .Background(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Size(72, 12).Style(style.Radius(uikit.RadiusInner), style.Background(p.Muted))
				})
			})
		}
	})
}

// elevationPlate shows the three floating shadows and the scrim in both
// themes, each on the canvas it would cover.
func elevationPlate() {
	c := ui.Current()
	// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(c.Theme().Space(uikit.Space2XL)), style.Align(style.Start)).Children(func() {
		for _, theme := range []struct {
			name string
			dark bool
		}{{"Light", false}, {"Dark", true}} {
			// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Themed(uikit.Theme(theme.dark)).Style(style.Width(480), style.Padding(c.Theme().Space(uikit.Space2XL)), style.Gap(c.Theme().Space(uikit.SpaceXL)), style.Radius(uikit.RadiusCard)).Children(func() {
				uikit.Label(theme.name)
				for _, s := range []struct {
					name   string
					shadow uikit.Shadow
					radius float32
				}{
					{"ShadowPopover · RadiusCard", uikit.ShadowPopover, uikit.RadiusCard},
					{"ShadowDialog · RadiusDialog", uikit.ShadowDialog, uikit.RadiusDialog},
				} {
					// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Radius(s.radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(uikit.Colors(c.Theme()).Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(uikit.Colors(c.Theme()).Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					s.shadow.Apply(ui.Column().Style(style.Height(58), style.Padding(c.Theme().Space(uikit.SpaceM), c.Theme().Space(uikit.SpaceL)), style.Radius(s.radius), style.Background(uikit.Colors(c.Theme()).Background), style.BorderWidth(1), style.BorderColor(uikit.Colors(c.Theme()).Border)), theme.dark).Children(func() {
						uikit.Meta(s.name).SingleLine()
					})
				}
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(c.Theme().Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					swatch(uikit.Colors(c.Theme()).Scrim, uikit.Colors(c.Theme()))
					uikit.Mono("Scrim · black 35%")
					uikit.Hint("dims the screen under a dialog")
				})
			})
		}
	})
}

func iconPlate() {
	c := ui.Current()
	t := c.Theme()
	icons := []struct {
		name string
		icon *ui.SVG
	}{
		{"LayoutList", lucide.LayoutList()},
		{"Search", lucide.Search()},
		{"Settings", lucide.Settings()},
		{"CircleAlert", lucide.CircleAlert()},
		{"Clock", lucide.Clock()},
		{"ChevronDown", lucide.ChevronDown()},
		{"X", lucide.X()},
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Label("Size").Width(uikit.WidthNarrow)
		uikit.Label("16 · IconLarge").Width(uikit.WidthField)
		uikit.Label("14 · IconInline").Width(uikit.WidthField)
	})
	ui.Column().Style(style.Gap(0)).Children(func() {
		for _, i := range icons {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(36), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderColor(style.Palette.
				Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				uikit.Mono(i.name).Width(uikit.WidthNarrow)
				ui.Icon(i.icon).Size(uikit.IconLarge, uikit.IconLarge).Style(style.Width(uikit.WidthField), style.TextColor(style.Palette.Text))
				ui.Icon(i.icon).Size(uikit.IconInline, uikit.IconInline).Style(style.Width(uikit.WidthField), style.TextColor(style.Palette.Text))
			})
		}
	})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Hint("An icon takes the ink of the text it sits in:").Width(uikit.WidthFieldWide)
		uikit.Body("Search").TextColor(style.Palette.Text)
		ui.Icon(lucide.Search()).Size(uikit.IconInline, uikit.IconInline)
		uikit.Meta("12 results")
	})
}

func motionPlate() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		uikit.Heading("No decorative motion")
		uikit.Prose("A hover face, a tip, a menu, a toast, a dialog and a sidebar region arrive and leave at once. The kit has no transition tokens: a screen cannot name a duration, because there is none to name.")
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(uikit.Colors(t).Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(uikit.Colors(t).Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusPanel), style.Background(uikit.Colors(t).Background), style.BorderWidth(1), style.BorderColor(uikit.Colors(t).Border)).Children(func() {
			for _, line := range []string{
				"Removed: hover fades, popover rises, toast entrances, dialog fades, region collapse and pane springs.",
				"Kept: the recording dot's pulse, which reports a state rather than a transition.",
				"Kept: the user's own drags, splitter moves and scrolling.",
			} {
				uikit.Body(line)
			}
		})
		uikit.Hint("Reduced motion is still respected by MyGo for the scrolling it animates; the app has no transition left for it to end.")
	})
}
