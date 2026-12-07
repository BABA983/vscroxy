// Package gallery is vscroxy's design gallery: every foundation token, every
// uikit component in every state it has, and every app screen, drawn from the
// real code with fake data. cmd/vscroxy-gallery shows it in a window; the
// export test writes one plate per entry and theme to docs/design.
package gallery

import (
	"fmt"
	"os"

	"github.com/baba983/vscroxy/internal/app"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Group is one section of the catalog.
type Group struct {
	ID      string
	Title   string
	Entries []*Entry
}

// Entry is one plate: a foundation, a component with its states, or a screen.
type Entry struct {
	Group string
	ID    string
	Title string
	// Note says what the plate shows, or what it cannot.
	Note string
	// Height is the plate's height in the export. Zero takes the group's
	// default.
	Height int
	// Width overrides the export width for a plate that needs more room, as
	// a screen does.
	Width int
	// Hover names the sample the exporter puts the pointer on, Focus the one
	// it tabs to, and Click the one it presses before either, so the plate
	// can show an open menu or dialog as the window does.
	Hover string
	Focus string
	Click string
	// Tip lets the pointer rest long enough for a tooltip, for the plates
	// whose point is the tip.
	Tip bool

	build func(*ui.Context)
}

// Gallery is the window: a catalog on the left, the chosen plate on the
// right, and the appearance and text size above the plate.
type Gallery struct {
	groups  []*Group
	entries []*Entry
	choice  string
	dark    bool
	scale   float32
	// catalogOpen shows the catalog as a drawer over a screen. A screen is
	// the app's own window, and the app lays it out at the window's size, so
	// the catalog cannot sit beside it: the app would draw a column of its
	// own where the catalog is, and size every pane as if that column were
	// the window's.
	catalogOpen bool

	screens map[string]*app.Gallery
}

// New builds the catalog. Nothing is drawn until View runs.
func New() *Gallery {
	g := &Gallery{choice: "palette", scale: 1, screens: make(map[string]*app.Gallery)}
	g.groups = []*Group{
		g.foundations(),
		g.components(),
		g.screensGroup(),
	}
	for _, group := range g.groups {
		for _, e := range group.Entries {
			e.Group = group.ID
			g.entries = append(g.entries, e)
		}
	}
	// VSCROXY_GALLERY_ENTRY opens a plate by id, for a screenshot or a link
	// straight to the screen under review.
	if id := os.Getenv("VSCROXY_GALLERY_ENTRY"); id != "" {
		if g.Entry(id) != nil {
			g.choice = id
		}
	}
	// VSCROXY_GALLERY_DARK opens in the dark appearance, as
	// VSCROXY_GALLERY_ENTRY opens a plate.
	g.dark = os.Getenv("VSCROXY_GALLERY_DARK") != ""
	return g
}

// Entry finds a plate by its id.
func (g *Gallery) Entry(id string) *Entry {
	for _, e := range g.entries {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// Entries is every plate, in catalog order.
func (g *Gallery) Entries() []*Entry { return g.entries }

// Choose shows a plate and closes the drawer: the plate takes the window
// back, and a screen has the catalog only when it is asked for.
func (g *Gallery) Choose(id string) {
	g.choice = id
	g.catalogOpen = false
}

// SetDark chooses the appearance.
func (g *Gallery) SetDark(dark bool) { g.dark = dark }

// Dark reports the appearance.
func (g *Gallery) Dark() bool { return g.dark }

// SetTextScale chooses the text size the plates build at: 1 or 1.35.
func (g *Gallery) SetTextScale(scale float32) {
	if scale <= 0 {
		scale = 1
	}
	g.scale = scale
}

// TextScale is the text size the plates build at.
func (g *Gallery) TextScale() float32 { return g.scale }

// Close stops every screen the gallery built.
func (g *Gallery) Close() {
	for _, s := range g.screens {
		s.Close()
	}
	clear(g.screens)
}

// View draws the window.
func (g *Gallery) View() {
	c := ui.Current()
	uikit.SetTextScale(g.scale)
	c.SetTheme(uikit.Theme(g.dark))
	c.SetMenuPresentation(ui.PopoverMenus)
	pal := uikit.Colors(c.Theme())
	entry := g.Entry(g.choice)
	screen := entry != nil && entry.Group == "screens"
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if screen {
		// The app's view is the screen, at the window's size: the bar above
		// it takes height, and the catalog comes over it as a drawer.
		// TODO(mygo 1.0): .Background(pal.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.Window)).Children(func() {
			g.bar()
			g.canvas()
		})
		if g.catalogOpen {
			g.drawer()
		}
	} else {
		// TODO(mygo 1.0): .Background(pal.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.Window)).Children(func() {
			g.catalog(false)
			ui.Divider()
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				g.bar()
				g.canvas()
			})
		})
	}
	uikit.Toasts()
}

// drawer is the catalog over a screen: the same rows, on the chrome, with a
// shadow and a Close button, so the screen can have the whole window.
func (g *Gallery) drawer() {
	c := ui.Current()
	pal := uikit.Colors(c.Theme())
	// TODO(mygo 1.0): .Shadow(pal.Shadow) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(pal.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(268), style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 28, Spread: 0, Color: pal.Shadow}), style.Background(pal.Window)).Children(func() { g.catalog(true) })
}

// catalog is the left column: the three groups and their plates. In the
// drawer it takes the full width and offers its own Close button.
func (g *Gallery) catalog(inDrawer bool) {
	c := ui.Current()
	t := c.Theme()
	width := float32(248)
	if inDrawer {
		width = 268
	}
	// TODO(mygo 1.0): .Background(uikit.Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(width), style.NoShrink(true), style.Height(style.Fill), style.Background(uikit.Colors(t).Window)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
				ui.Text("vscroxy").Style(style.FontSize(uikit.Scaled(uikit.TextTitle)), style.FontWeight(500))
				uikit.Meta("design gallery")
			})
			if inDrawer {
				ui.Spacer()
				if uikit.SecondaryButton("Close").Clicked() {
					g.catalogOpen = false
				}
			}
		})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Grow(1), style.Padding(0, t.Space(uikit.SpaceM), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))).Children(func() {
			uikit.SidebarList("gallery", "Gallery", &g.choice, g.Choose, func() {
				for _, group := range g.groups {
					uikit.SidebarHeading(group.Title, nil, func() { uikit.Meta(fmt.Sprint(len(group.Entries))) })
					for _, e := range group.Entries {
						uikit.SidebarItem(e.ID, nil, e.Title, g.choice == e.ID, true)
					}
				}
			})
		})
	})
}

// bar is the strip above the plate: what it is, and how it is drawn.
func (g *Gallery) bar() {
	c := ui.Current()
	t := c.Theme()
	entry := g.Entry(g.choice)
	title, note := "", ""
	if entry != nil {
		title, note = entry.Title, entry.Note
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(uikit.Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(48), style.NoShrink(true), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.Background(uikit.Colors(t).Window)).Children(func() {
		ui.Column().Style(style.Gap(0), style.MinWidth(0)).Children(func() {
			ui.Text(title).Style(style.FontSize(uikit.Scaled(uikit.TextBody)), style.FontWeight(500), style.SingleLine(true))
			if note != "" {
				uikit.Meta(note).SingleLine()
			}
		})
		if entry != nil && entry.Group == "screens" {
			label := "Catalog"
			if g.catalogOpen {
				label = "Hide catalog"
			}
			if uikit.SecondaryButton(label).Clicked() {
				g.catalogOpen = !g.catalogOpen
			}
		}
		ui.Spacer()
		uikit.Label("Appearance")
		dark := 0
		if g.dark {
			dark = 1
		}
		uikit.Segmented(&dark, "Light", "Dark").Width(uikit.WidthNarrow).Label("Appearance")
		if (dark == 1) != g.dark {
			g.SetDark(dark == 1)
			g.syncScreens()
		}
		uikit.Label("Text")
		scale := 0
		if g.scale > 1 {
			scale = 1
		}
		uikit.Segmented(&scale, "1.0×", "1.35×").Width(112).Label("Text size")
		if (scale == 1) != (g.scale > 1) {
			if scale == 1 {
				g.SetTextScale(1.35)
			} else {
				g.SetTextScale(1)
			}
		}
	})
}

// canvas is the plate itself. A screen is the app's own view, drawn live; a
// foundation or a component scrolls on the gallery's canvas.
func (g *Gallery) canvas() {
	c := ui.Current()
	pal := uikit.Colors(c.Theme())
	entry := g.Entry(g.choice)
	// TODO(mygo 1.0): .Background(pal.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(pal.Background)).Children(func() {
		if entry == nil {
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if entry.Group == "screens" {
			screen := g.screen(entry.ID)
			if screen == nil {
				return
			}
			screen.SetDark(g.dark)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() { screen.View() })
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if entry.build == nil {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
			return
		}
		ui.ScrollView().Style(style.Grow(1), style.Padding(32)).Children(func() {
			// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.MaxWidth(1120), style.Gap(c.Theme().Space(uikit.Space2XL))).Children(func() { entry.build() })
		})
	})
}

// screen is the app screen for a plate, built the first time it is shown.
func (g *Gallery) screen(id string) *app.Gallery {
	if s, ok := g.screens[id]; ok {
		return s
	}
	s := app.NewGallery(id)
	if s != nil {
		g.screens[id] = s
	}
	return s
}

// syncScreens hands the chosen appearance to the screens already built.
func (g *Gallery) syncScreens() {
	for _, s := range g.screens {
		s.SetDark(g.dark)
	}
}
