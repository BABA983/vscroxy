// Package gallery is vscroxy's design gallery: every foundation token, every
// uikit component in every state it has, and every app screen, drawn from the
// real code with fake data. cmd/vscroxy-gallery shows it in a window; the
// export test writes one plate per entry and theme to a directory on request.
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

	// build draws the plate once, as every view does; what changes in it is
	// a signal its components bind to.
	build func()
}

// Gallery is the window: a catalog on the left, the chosen plate on the
// right, and the appearance and text size above the plate. What changes while
// it is open is a signal, so the window follows it.
type Gallery struct {
	groups  []*Group
	entries []*Entry
	choice  *ui.Signal[string]
	// dark is 0 for Light and 1 for Dark, as the appearance control reads.
	dark *ui.Signal[int]
	// scale is 0 for the usual text size and 1 for 1.35×.
	scale *ui.Signal[int]
	// catalogOpen shows the catalog as a drawer over a screen. A screen is
	// the app's own window, and the app lays it out at the window's size, so
	// the catalog cannot sit beside it: the app would draw a column of its
	// own where the catalog is, and size every pane as if that column were
	// the window's.
	catalogOpen *ui.Signal[bool]

	screens map[string]*app.Gallery
}

// New builds the catalog. Nothing is drawn until View runs.
func New() *Gallery {
	g := &Gallery{
		choice:      ui.NewSignal("palette"),
		dark:        ui.NewSignal(0),
		scale:       ui.NewSignal(0),
		catalogOpen: ui.NewSignal(false),
		screens:     make(map[string]*app.Gallery),
	}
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
			g.choice.Set(id)
		}
	}
	// VSCROXY_GALLERY_DARK opens in the dark appearance, as
	// VSCROXY_GALLERY_ENTRY opens a plate.
	g.SetDark(os.Getenv("VSCROXY_GALLERY_DARK") != "")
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
	g.choice.Set(id)
	g.catalogOpen.Set(false)
}

// SetDark chooses the appearance.
func (g *Gallery) SetDark(dark bool) {
	if dark {
		g.dark.Set(1)
		return
	}
	g.dark.Set(0)
}

// Dark reports the appearance.
func (g *Gallery) Dark() bool { return g.dark.Peek() == 1 }

// SetTextScale chooses the text size the plates build at: 1 or 1.35.
func (g *Gallery) SetTextScale(scale float32) {
	if scale > 1 {
		g.scale.Set(1)
		return
	}
	g.scale.Set(0)
}

// TextScale is the text size the plates build at.
func (g *Gallery) TextScale() float32 {
	if g.scale.Peek() == 1 {
		return 1.35
	}
	return 1
}

// Close stops every screen the gallery built.
func (g *Gallery) Close() {
	for _, s := range g.screens {
		s.Close()
	}
	clear(g.screens)
}

// View draws the window. The plate, the appearance and the text size are the
// values a plate is built with, so they are the view's key: one of them
// changing makes the view anew. The drawer is a Show of its own, so opening
// it does not remount the screen under it.
func (g *Gallery) View() {
	c := ui.Current()
	c.SetMenuPresentation(ui.PopoverMenus)
	// The window follows the appearance control; a plate that draws a
	// concrete theme color is made anew by the view below.
	ui.Effect(func() { c.SetTheme(uikit.Theme(g.dark.Get() == 1)) })
	type viewKey struct {
		choice string
		dark   bool
		scale  int
	}
	ui.DynamicOn(func() viewKey {
		return viewKey{choice: g.choice.Get(), dark: g.dark.Get() == 1, scale: g.scale.Get()}
	}, func(k viewKey) {
		uikit.SetTextScale(g.TextScale())
		g.frame(k.choice, k.dark)
	})
	uikit.Toasts()
}

// frame draws the shell around the chosen plate: the catalog beside it, or
// over a screen as a drawer.
func (g *Gallery) frame(choice string, dark bool) {
	entry := g.Entry(choice)
	screen := entry != nil && entry.Group == "screens"
	if screen {
		// The app's view is the screen, at the window's size: the bar above
		// it takes height, and the catalog comes over it as a drawer.
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(uikit.P.Window)).Children(func() {
			g.bar(entry)
			g.canvas(entry, dark)
		})
		ui.Show(g.catalogOpen, func() { g.drawer() })
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(uikit.P.Window)).Children(func() {
		g.catalog(false)
		ui.Divider()
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
			g.bar(entry)
			g.canvas(entry, dark)
		})
	})
}

// drawer is the catalog over a screen: the same rows, on the chrome, with a
// shadow and a Close button, so the screen can have the whole window.
func (g *Gallery) drawer() {
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(268),
		style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 28, Spread: 0, Color: uikit.P.Shadow}),
		style.Background(uikit.P.Window)).Children(func() { g.catalog(true) })
}

// catalog is the left column: the three groups and their plates. In the
// drawer it takes the full width and offers its own Close button.
func (g *Gallery) catalog(inDrawer bool) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	width := float32(248)
	if inDrawer {
		width = 268
	}
	ui.Column().Style(style.Width(width), style.NoShrink(true), style.Height(style.Fill), style.Background(uikit.P.Window)).Children(func() {
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
				ui.Text("vscroxy").Style(style.FontSize(uikit.Scaled(uikit.TextTitle)), style.FontWeight(500))
				uikit.Meta("design gallery")
			})
			if inDrawer {
				ui.Spacer()
				uikit.SecondaryButton("Close").OnClick(func() { g.catalogOpen.Set(false) })
			}
		})
		ui.ScrollView().Style(style.Grow(1), style.Padding(0, t.Space(uikit.SpaceM), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))).Children(func() {
			uikit.SidebarList("gallery", "Gallery", g.choice, g.Choose, func() {
				for _, group := range g.groups {
					uikit.SidebarHeading(group.Title, nil, func() { uikit.Meta(fmt.Sprint(len(group.Entries))) })
					for _, e := range group.Entries {
						uikit.SidebarItem(e.ID, nil, e.Title, func() bool { return g.choice.Get() == e.ID }, true)
					}
				}
			})
		})
	})
}

// bar is the strip above the plate: what it is, and how it is drawn.
func (g *Gallery) bar(entry *Entry) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	title, note := "", ""
	if entry != nil {
		title, note = entry.Title, entry.Note
	}
	ui.Row().Style(style.Height(48), style.NoShrink(true), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.Background(uikit.P.Window)).Children(func() {
		ui.Column().Style(style.Gap(0), style.MinWidth(0)).Children(func() {
			ui.Text(title).Style(style.FontSize(uikit.Scaled(uikit.TextBody)), style.FontWeight(500), style.SingleLine(true))
			if note != "" {
				uikit.Meta(note).Style(style.SingleLine(true))
			}
		})
		if entry != nil && entry.Group == "screens" {
			ui.Show(g.catalogOpen,
				func() {
					uikit.SecondaryButton("Hide catalog").OnClick(func() { g.catalogOpen.Set(false) })
				},
				func() {
					uikit.SecondaryButton("Catalog").OnClick(func() { g.catalogOpen.Set(true) })
				})
		}
		ui.Spacer()
		uikit.Label("Appearance")
		uikit.Segmented(g.dark, "Light", "Dark").Style(style.Width(uikit.WidthNarrow)).Label("Appearance")
		uikit.Label("Text")
		uikit.Segmented(g.scale, "1.0×", "1.35×").Style(style.Width(112)).Label("Text size")
	})
}

// canvas is the plate itself. A screen is the app's own view, drawn live; a
// foundation or a component scrolls on the gallery's canvas.
func (g *Gallery) canvas(entry *Entry, dark bool) {
	c := ui.Current()
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(uikit.P.Background)).Children(func() {
		if entry == nil {
			return
		}
		if entry.Group == "screens" {
			screen := g.screen(entry.ID)
			if screen == nil {
				return
			}
			screen.SetDark(dark)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() { screen.View() })
			return
		}
		if entry.build == nil {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
			return
		}
		ui.ScrollView().Style(style.Grow(1), style.Padding(32)).Children(func() {
			ui.Column().Style(style.MaxWidth(1120), style.Gap(ui.Untrack(c.Theme).Space(uikit.Space2XL))).Children(func() { entry.build() })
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
