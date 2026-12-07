package gallery

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// The samples the export puts the pointer on and tabs to. The entry and the
// plate name them from the same constant, so a plate that moves a sample
// fails the export instead of quietly photographing the wrong state.
const (
	hoverButtons     = "Hover Buttons"
	focusButtons     = "Focus Buttons"
	hoverQuiet       = "Hover Quiet"
	focusQuiet       = "Focus Quiet"
	hoverInputs      = "Hover Inputs"
	focusInputs      = "Focus Inputs"
	hoverTabs        = "Hover Tabs"
	focusTabs        = "Focus Tabs"
	hoverSegmented   = "Hover Segmented"
	focusSegmented   = "Focus Segmented"
	hoverMenus       = "Hover Menus"
	focusMenus       = "Focus Menus"
	hoverPanes       = "Hover Panes"
	focusPanes       = "Focus Panes"
	hoverSidebar     = "Hover Sidebar"
	hoverActivity    = "Hover Activity"
	focusActivity    = "Focus Activity"
	hoverStatus      = "Hover Status"
	focusStatus      = "Focus Status"
	hoverPanels      = "Hover Panels"
	focusPanels      = "Focus Panels"
	hoverSettings    = "Hover Settings"
	focusSettings    = "Focus Settings"
	hoverToasts      = "Hover Toasts"
	focusToasts      = "Focus Toasts"
	hoverLists       = "Hover Lists"
	hoverTooltip     = "Hover Tooltip"
	hoverCard        = "Hover Card"
	hoverSidebarCard = "Hover Sidebar card"
	hoverQueryChip   = "Hover Query chip"
	hoverChecks      = "Hover Checks"
	focusChecks      = "Focus Checks"
)

// components is the state every component plate keeps across frames: the
// values its fields and choices bind to.
type components struct {
	host, empty, search, searchChrome string
	invalid                           string
	bypass                            string
	format, pick, labels              string
	query, flow                       string
	notes, port, badPort              string
	disabledNotes, combo              string
	portValue, badPortValue           float64
	tab, counted, sub, segment        int
	sidebar                           string
	range_                            uikit.ActivityRange
	open                              bool
	on, off, check, hovered, focused  bool
	choice                            string
	icon                              ui.ImageSource
}

// componentsGroup is the kit's public components, one plate per family, each
// listing the states it has. Hover and pressed are drawn by the pointer: the
// window shows them as the pointer crosses them, and the export puts the
// tester's pointer on the named sample.
func (g *Gallery) components() *Group {
	k := &components{host: "api.example.com", choice: "Medium", bypass: "localhost\n*.internal.test\n10.0.0.0/8", format: "Pretty", pick: "all", labels: "Pretty", query: "", flow: "20000", notes: "api.example.com\nlocalhost:3000", disabledNotes: "localhost:3000", combo: "Medium", port: "8080", portValue: 8080, badPort: "80", badPortValue: 80, on: true, sidebar: "projects", range_: uikit.ActivityRange{From: 22, To: 34}}
	k.icon = iconBitmap()
	return &Group{ID: "components", Title: "Components", Entries: []*Entry{
		{ID: "text", Title: "Text", Note: "Nine roles, including the error sentence and multi-line data; a text has no states", Height: 520, build: k.textPlate},
		{ID: "buttons", Title: "Buttons", Note: "Primary, secondary, destructive and compact, with their faces", Height: 440, Hover: hoverButtons, Focus: focusButtons, build: k.buttonPlate},
		{ID: "buttons-quiet", Title: "Quiet buttons", Note: "Toolbar, footer, icon, chip, row and swatch", Height: 560, Hover: hoverQuiet, Focus: focusQuiet, build: k.quietPlate},
		{ID: "inputs", Title: "Inputs", Note: "Fields, focus, invalid, search and the two selects", Height: 680, Hover: hoverInputs, Focus: focusInputs, build: k.inputPlate},
		{ID: "tabs", Title: "Tabs", Note: "Tabs, counted tabs, sub-tabs and a scrolling strip", Height: 440, Hover: hoverTabs, Focus: focusTabs, build: k.tabPlate},
		{ID: "segmented", Title: "Segmented", Note: "Small sidebar controls and the large settings-scope size", Height: 340, Hover: hoverSegmented, Focus: focusSegmented, build: k.segmentedPlate},
		{ID: "menus", Title: "Menus", Note: "A 28-point row, the menu shadow and keycaps", Height: 560, Hover: hoverMenus, Focus: focusMenus, Tip: true, build: k.menuPlate},
		{ID: "checks", Title: "Checkbox and radio", Note: "Boxes wear a control face: rest, hover, checked, focus and disabled", Height: 420, Hover: hoverChecks, Focus: focusChecks, build: k.checkPlate},
		{ID: "feedback", Title: "Feedback", Note: "Spinner, progress, callouts, badges and a primary button while it is busy", Height: 600, build: k.feedbackPlate},
		{ID: "kbd", Title: "Kbd", Note: "Transparent inline keycaps with a 10% ring and shadow-sm", Height: 280, build: k.kbdPlate},
		{ID: "tooltip", Title: "Tooltip", Note: "The one tip face: small text, a shortcut as Kbd, a long URL", Height: 380, Hover: hoverTooltip, Tip: true, build: k.tooltipPlate},
		{ID: "hover-card", Title: "Hover card", Note: "A title, one meta line and key/value rows over a capture row", Height: 340, Hover: hoverCard, Tip: true, build: k.hoverCardPlate},
		{ID: "sidebar-hover-card", Title: "Sidebar hover card", Note: "A sidebar request's card opens beside the sidebar; its ⋯ is the row-action size", Height: 360, Hover: hoverSidebarCard, Tip: true, build: k.sidebarCardPlate},
		{ID: "query-chips", Title: "Query chips", Note: "Chips inside the search field: centred, with the field's inset and a keycap-height remove", Height: 300, Hover: hoverQueryChip, build: k.queryChipPlate},
		{ID: "query-chip-options", Title: "Query chip options", Note: "Three ways to give the chips room at the field's start; the chosen one is the query chips plate", Height: 340, build: k.queryChipOptionsPlate},
		{ID: "select-open", Title: "Open select", Note: "A select's popup open under its trigger, with the chosen option checked", Height: 400, Click: "Format", build: k.openSelectPlate},
		{ID: "menu-select-open", Title: "Open menu select", Note: "A menu select's menu open under its trigger", Height: 400, Click: "Environment", build: k.openMenuSelectPlate},
		{ID: "long-menu", Title: "Long menu", Note: "A menu taller than the window takes the 6-point overlay scroll bar, not the editor's 14-point block", Height: 400, Click: "Long menu", Hover: "Command 1", build: k.longMenuPlate},
		{ID: "panes", Title: "Pane headers", Note: "A title, its tabs and what the pane reports", Height: 380, Hover: hoverPanes, Focus: focusPanes, Tip: true, build: k.panePlate},
		{ID: "sidebar", Title: "Sidebar", Note: "Rows, headings, letters and the action row", Height: 600, Hover: hoverSidebar, build: k.sidebarPlate},
		{ID: "activity", Title: "Activity strip", Note: "Rest and a brushed range; drag the plot to brush", Height: 300, Hover: hoverActivity, Focus: focusActivity, build: k.activityPlate},
		{ID: "status", Title: "Status and methods", Note: "Pills, method inks, response meta, sparkline, chip", Height: 560, Hover: hoverStatus, Focus: focusStatus, build: k.statusPlate},
		{ID: "empty", Title: "Empty state", Note: "One icon, a title, a sentence and the actions", Height: 340, build: k.emptyPlate},
		{ID: "panels", Title: "Panels and dialogs", Note: "Popover, 12/16-point panels and the dialog scrim", Height: 520, Hover: hoverPanels, Focus: focusPanels, build: k.panelPlate},
		{ID: "dialog", Title: "Dialog", Note: "The modal open: title, scrim and the dialog shadow", Height: 520, Click: "Open dialog", build: k.dialogPlate},
		{ID: "command-palette-loose", Title: "Command palette", Note: "720 wide, a 48-point input and 40-point result rows", Height: 620, build: k.commandPalettePlate},
		{ID: "settings", Title: "Settings form", Note: "A page, its groups, SettingsRow and its multiline row", Height: 560, Hover: hoverSettings, Focus: focusSettings, build: k.settingsPlate},
		{ID: "settings-cards", Title: "Settings cards", Note: "The 620-wide card skeleton with 44-point rows", Height: 640, build: k.settingsCardPlate},
		{ID: "toasts", Title: "Toasts", Note: "16-point corners, the popover shadow and a live action", Height: 320, Hover: hoverToasts, Focus: focusToasts, build: k.toastPlate},
		{ID: "lists", Title: "List selection", Note: "Selected rows, the marker and a list's theme", Height: 440, Hover: hoverLists, build: k.listPlate},
	}}
}

// stateRow is one state of a plate: its name in the margin, then the sample.
// The sample that is hovered or focused carries the label the export finds,
// so the pointer and the keyboard land on the control itself.
func stateRow(state string, sample func()) {
	c := ui.Current()
	t := c.Theme()
	// A row reserves a control's height and a gap below it, so the controls of
	// one state never overrun the next. The caption and the samples each take
	// that height and centre their content, so a one-line caption shares the
	// first control's centre line; a taller sample starts at the row's top.
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Padding(0, 0, t.Space(uikit.SpaceS), 0), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Start)).Children(func() {
		ui.Row().Style(style.MinHeight(uikit.HeightControl), style.Align(style.Center)).Children(func() {
			uikit.Meta(state).Width(96).Shrink(0).Padding(0, 0, 0, 0)
		})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Grow(1), style.MinHeight(uikit.HeightControl), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(sample)
	})
}

// link is the kit's LinkButton, which paints its own label.
func link(label string) ui.Element {
	return uikit.LinkButton(label)
}

// addLink is the LinkButton with the same plus a table's add row uses.
func addLink(label string) ui.Element {
	return uikit.LinkButton(label, lucide.Plus())
}

// labelled names a sample for the export's pointer and keyboard.
func labelled(e ui.Element, label string) ui.Element { return e.Label(label) }

// tipRoom leaves the height a tooltip needs above the row under the pointer,
// so the plate does not hide the row above it.
func tipRoom() {
	ui.Box().Style(style.Height(uikit.HeightControl), style.NoShrink(true))
}

func caption(s string) {
	uikit.Hint(s)
}

func (k *components) textPlate() {
	c := ui.Current()
	rows := []struct {
		role   string
		sample func()
	}{
		{"Heading", func() { uikit.Heading("POST /v1/projects") }},
		{"Body", func() { uikit.Body("The request was replayed with the draft's headers.") }},
		{"Prose", func() {
			uikit.Prose("A paragraph takes the looser leading long sentences and Chinese need; a body label keeps the font's own.")
		}},
		{"Mono", func() { uikit.Mono("https://api.example.com/v1/projects?id=42") }},
		{"Hint", func() { uikit.Hint("Captured traffic appears here once the proxy is on.") }},
		{"Meta", func() { uikit.Meta("12 ms · 4.2 KB · 15:04:05") }},
		{"Label", func() { uikit.Label("Headers") }},
		{"ErrorText", func() { uikit.ErrorText("The proxy could not bind 127.0.0.1:7890.") }},
		{"Code", func() { uikit.Code("Content-Type: application/json\nX-Request-Id: 7f3a9c") }},
	}
	for _, row := range rows {
		// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.MinHeight(40), style.Gap(c.Theme().Space(uikit.SpaceXL)), style.Align(style.Center), style.BorderColor(style.Palette.
			Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			uikit.Meta(row.role).Width(96)
			row.sample()
		})
	}
	caption("No states: a text is a role, not a control.")
}

func (k *components) buttonPlate() {
	stateRow("Rest", func() {
		uikit.PrimaryButton("Send")
		uikit.SecondaryButton("Copy as cURL")
		uikit.CompactButton("Copy")
		addLink("Add property")
	})
	// The plate draws the pointer faces itself, so they are visible before the
	// pointer arrives; the export still puts the pointer on Hover.
	stateRow("Hover", func() { labelled(uikit.PrimaryButtonState("Send", uikit.ButtonHover), hoverButtons) })
	stateRow("Pressed", func() { uikit.PrimaryButtonState("Send", uikit.ButtonPressed) })
	stateRow("Focus", func() { labelled(uikit.PrimaryButton("Send"), focusButtons) })
	stateRow("Link", func() {
		addLink("Add property")
		link("Reset to the saved value")
	})
	stateRow("Disabled", func() {
		uikit.PrimaryButton("Send").Disabled(true)
		uikit.SecondaryButton("Copy as cURL").Disabled(true)
		uikit.CompactButton("Copy").Disabled(true)
		addLink("Add property").Disabled(true)
	})
	caption("Three heights: 28 for forms, toolbars and the one primary action, 26 for the outlined secondary button, 22 for inline actions, chips and the footer. A secondary button is clear until a 5% ink hover; focus needs the keyboard (Tab). No loading state: the kit has none, so a screen disables the button and shows progress beside it.")
}

func (k *components) quietPlate() {
	c := ui.Current()
	stateRow("Rest", func() {
		uikit.ToolbarButton("Breakpoints", "Pause matching requests", false).Children(func() { ui.Text("Breakpoints") })
		uikit.FooterButton("Clear", "Clear the capture", false)
		uikit.IconButton("Settings", "Settings", lucide.Settings())
		uikit.ChipButton("Commands", "Search every action").Children(func() {
			ui.Icon(lucide.Search()).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(style.Palette.TextMuted))
			uikit.Meta("⌘K")
		})
		ui.Column().Style(style.Width(280)).Children(func() {
			uikit.RowButton("List projects").Justify(style.Start).Children(func() { uikit.Body("List projects") })
		})
		uikit.SwatchButton("Mark red", uikit.MarkColors[0].Color, false)
	})
	tipRoom()
	stateRow("Hover", func() {
		labelled(uikit.ToolbarButton("Breakpoints", "Pause matching requests", false).Children(func() {
			ui.Text("Breakpoints")
		}), hoverQuiet)
	})
	stateRow("Pressed", func() {
		uikit.ToolbarButton("Breakpoints", "Pause matching requests", false).Children(func() { ui.Text("Breakpoints") })
	})
	stateRow("Focus", func() {
		labelled(uikit.ToolbarButton("Breakpoints", "Pause matching requests", false).Children(func() {
			ui.Text("Breakpoints")
		}), focusQuiet)
	})
	stateRow("On", func() {
		uikit.ToolbarButton("Breakpoints on", "Pause matching requests", true).Children(func() { ui.Text("Breakpoints on") })
		uikit.FooterButton("Auto-follow", "Follow the newest request", true)
		uikit.SidebarButton("Show all domains", "", lucide.ChevronRight(), false)
	})
	stateRow("Selected", func() {
		ui.Column().Style(style.Width(280)).Children(func() {
			uikit.RowButton("List projects").Justify(style.Start).Children(func() { uikit.Body("List projects") })
		})
		uikit.SwatchButton("Mark red", uikit.MarkColors[0].Color, true)
		uikit.SwatchButton("Mark green", uikit.MarkColors[3].Color, false)
	})
	stateRow("Disabled", func() {
		// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Disabled(true).Style(style.Gap(c.Theme().Space(uikit.SpaceM))).Children(func() {
			uikit.ToolbarButton("Breakpoints", "Unavailable", false).Children(func() { ui.Text("Breakpoints") })
			uikit.IconButton("Settings", "Unavailable", lucide.Settings())
			uikit.CompactButton("Copy")
		})
	})
	caption("A row button has no face at rest or under the pointer, as a macOS list row: it only shows the press. The swatch shows a check when chosen and an outline under the pointer.")
}

func (k *components) inputPlate() {
	c := ui.Current()
	stateRow("Rest", func() {
		uikit.Input(&k.host).Label("Host").Placeholder("api.example.com").Width(uikit.WidthWide)
		uikit.SearchField(&k.search, "Search host or path", "Search…", false).Width(uikit.WidthWide)
		uikit.Select(&k.format, []string{"Pretty", "Raw", "Preview"}).Width(uikit.WidthPicker)
		uikit.SelectLabels(&k.labels, []string{"Pretty", "Raw"}, func(s string) string { return s }).Width(uikit.WidthPicker)
	})
	stateRow("Hover", func() {
		labelled(uikit.Input(&k.host).Label("Host").Width(uikit.WidthWide), hoverInputs)
	})
	stateRow("Focus", func() {
		// A field's focus face is uikit's, drawn from the field's own state:
		// force it here so the plate shows the edge and ring without the
		// keyboard, and Tab shows the same face when it reaches the field.
		labelled(uikit.FieldFace(uikit.InputControl(&k.host).Label("Host"), true).Width(uikit.WidthWide), focusInputs)
	})
	stateRow("Empty", func() {
		uikit.Input(&k.empty).Label("Empty").Placeholder("Search host or path").Width(uikit.WidthWide)
	})
	stateRow("Invalid", func() {
		ui.Form(func() {
			uikit.FormRow("Port", "Blank is automatic; 1024–65535.", "Port must be 1024–65535.", func() {
				uikit.InputState(&k.invalid, true).Width(uikit.WidthWide)
			})
		})
	})
	stateRow("Disabled", func() {
		uikit.Input(&k.host).Label("Disabled").Width(uikit.WidthWide).Disabled(true)
		uikit.Combobox(&k.combo, []string{"Medium", "High"}).Label("Disabled combobox").Width(uikit.WidthWide).Disabled(true)
		uikit.TextArea(&k.disabledNotes).Label("Disabled notes").Height(64).Width(uikit.WidthWide).Disabled(true)
	})
	stateRow("Text area", func() {
		uikit.TextArea(&k.notes).Label("Notes").Placeholder("One host per line").Height(64).Width(uikit.WidthWide)
	})
	stateRow("Number", func() {
		uikit.NumberField(&k.port, &k.portValue, 1024, 65535, 1, "", "Port", "", nil)
	})
	stateRow("Number invalid", func() {
		uikit.NumberField(&k.badPort, &k.badPortValue, 1024, 65535, 1, "", "Port", "", nil)
	})
	stateRow("On chrome", func() {
		// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(uikit.Colors(c.Theme()).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(280), style.Padding(c.Theme().Space(uikit.SpaceM)), style.Radius(uikit.RadiusPanel), style.Background(uikit.Colors(c.Theme()).Window)).Children(func() {
			uikit.SearchField(&k.searchChrome, "Search collections", "Search…", true)
		})
	})
	caption("A field is a near-white Background face on both canvas and chrome: 6-point corners for text, 8 for selects and search. Every field has a 15% ink edge; focus adds one Ring point outside it, and an invalid field uses Danger. FormRow binds its description and error to the control. A field has no hover face.")
}

func (k *components) tabPlate() {
	c := ui.Current()
	stateRow("Rest", func() {
		uikit.Tabs(&k.tab, "Request", "Params", "Headers", "Body", "Auth")
	})
	stateRow("Counted", func() {
		uikit.CountedTabs(&k.counted, "Response", []string{"Body", "Headers", "Cookies", "Timing"}, []string{"", "5", "", ""})
	})
	stateRow("Sub-tabs", func() {
		uikit.SubTabs(&k.sub, "Body", "Pretty", "Raw", "Preview")
	})
	stateRow("Hover", func() {
		labelled(uikit.Tabs(&k.tab, "Request", "Params", "Headers", "Body", "Auth"), hoverTabs)
	})
	stateRow("Pressed", func() {
		uikit.Tabs(&k.tab, "Request", "Params", "Headers", "Body", "Auth")
	})
	stateRow("Focus", func() {
		labelled(uikit.Tabs(&k.tab, "Request", "Params", "Headers", "Body", "Auth"), focusTabs)
	})
	stateRow("Scrolling", func() {
		uikit.TabStrip(func() {
			for _, label := range []string{"Body", "Headers", "Cookies", "Timing", "Raw", "Checks", "Console"} {
				uikit.Body(label).Padding(0, c.Theme().Space(uikit.SpaceM))
			}
		}).Width(320)
	})
	caption("Pane tabs are 24-point ink-washed chips: the chosen one takes a 5% ink wash, a 4-point inner corner and ink text, and the pointer lightens an unchosen one to 3%. A counted tab keeps the same face with a quiet number. A sub-tab is ink text with a rule only. The strip fades the edge that hides more tabs.")
}

func (k *components) segmentedPlate() {
	stateRow("Rest", func() {
		uikit.Segmented(&k.segment, "Apps", "Domains")
		uikit.Segmented(&k.segment, "All", "HTTP", "HTTPS", "WS", "SSE")
	})
	stateRow("Hover", func() { labelled(uikit.Segmented(&k.segment, "Apps", "Domains"), hoverSegmented) })
	stateRow("Pressed", func() { uikit.Segmented(&k.segment, "Apps", "Domains") })
	stateRow("Focus", func() { labelled(uikit.Segmented(&k.segment, "Apps", "Domains"), focusSegmented) })
	stateRow("Large", func() {
		uikit.SegmentedLarge(&k.segment, "Personal Settings", "Workspace Settings")
	})
	caption("A segmented control chooses a mode; tabs switch what a pane shows. Small is the 24-point sidebar control, Large is the 38-point settings scope.")
}

func (k *components) menuPlate() {
	c := ui.Current()
	stateRow("Menu select", func() {
		uikit.MenuSelect("Pretty", func(m *ui.Menu) {
			m.Item("Pretty").ID("pretty")
			m.Item("Raw").ID("raw")
			m.Item("Preview").ID("preview")
		}).Width(uikit.WidthPicker)
		uikit.MenuSelect("Local", func(m *ui.Menu) {
			m.Item("Local").ID("local")
			m.Item("Staging").ID("staging")
		}).Width(uikit.WidthPicker)
	})
	stateRow("Open menu", func() {
		uikit.MenuPanel(ui.Column()).Width(236).Padding(c.Theme().Space(uikit.SpaceXS)).Gap(0).Children(func() {
			menuRow("Copy as cURL", "⌘C", false, false)
			menuRow("Copy as fetch", "⇧⌘C", false, false)
			menuRow("Replay", "⌘R", true, false)
			menuRow("Delete", "⌫", false, true)
		})
	})
	stateRow("Hover", func() {
		uikit.MenuSelect("Pretty", func(m *ui.Menu) { m.Item("Pretty").ID("pretty") }).Width(uikit.WidthPicker)
	})
	stateRow("Pressed", func() {
		uikit.MenuSelect("Pretty", func(m *ui.Menu) { m.Item("Pretty").ID("pretty") }).Width(uikit.WidthPicker)
	})
	stateRow("Focus", func() {
		labelled(uikit.MenuSelect("Pretty", func(m *ui.Menu) { m.Item("Pretty").ID("pretty") }).Width(uikit.WidthPicker), focusMenus)
	})
	stateRow("⋯ buttons", func() {
		uikit.MoreButton("More actions", "More actions", func(m *ui.Menu) { m.Item("Export").ID("export") })
		uikit.MoreMenu("Pane options", func(m *ui.Menu) { m.Item("Copy").ID("copy") })
		uikit.TabMenu("More", "More tabs", func(m *ui.Menu) { m.Item("Raw").ID("raw") })
	})
	tipRoom()
	stateRow("Tooltip", func() {
		labelled(uikit.Tip(uikit.SecondaryButton("Hover for a tip"), "Copy as cURL · Ctrl+C").Width(180), hoverMenus)
	})
	caption("A menu is a 6-point canvas panel on the three-layer shadow-popover; its rows are 28 points with 4-point corners and a 7% ink highlight. The shortcut is a Kbd, not plain muted text. Tooltips keep their inverse face and wait for the pointer.")
}

// longMenuPlate opens a menu taller than its plate. Its panel is MyGo's own
// scroll container, as every drawn menu is, so the plate shows the bar the kit
// chooses for menus: the thin overlay thumb, not the editor's square block.
func (k *components) longMenuPlate() {
	uikit.MoreMenu("Long menu", func(m *ui.Menu) {
		for i := 1; i <= 40; i++ {
			m.Item(fmt.Sprintf("Command %d", i)).ID(fmt.Sprintf("command-%d", i))
		}
	})
	caption("A menu that outgrows the window scrolls its items under a 6-point overlay thumb: no square track at the panel's edge, and the panel's corners stay round.")
}

// menuRow is a drawn menu's row in the gallery: the real menus are MyGo's,
// and this is the face their items take when the app draws them.
func menuRow(label, shortcut string, selected, danger bool) {
	c := ui.Current()
	t, p := c.Theme(), uikit.Colors(c.Theme())
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Height(uikit.MenuRowHeight), style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusInner), style.Align(style.Center))
	color := style.Palette.Text
	if danger {
		color = p.Danger
	}
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(p.Accent)
	}
	row.Children(func() {
		ui.Text(label).Style(style.FontSize(uikit.Scaled(uikit.TextSmall)), style.TextColor(color), style.Grow(1), style.SingleLine(true))
		uikit.Kbd(shortcut)
	})
}

func (k *components) kbdPlate() {
	c := ui.Current()
	t, p := c.Theme(), uikit.Colors(c.Theme())
	stateRow("On canvas", func() {
		for _, key := range []string{"⌘K", "⇧⌘Z", "↩", "⌥←", "esc"} {
			uikit.Kbd(key)
		}
	})
	stateRow("On chrome", func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusControl), style.Background(p.Window), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			for _, key := range []string{"⌘K", "⇧⌘Z", "⌥←"} {
				uikit.Kbd(key)
			}
		})
	})
	stateRow("In a row", func() {
		ui.Column().Style(style.Width(300)).Children(func() {
			menuRow("Open command palette", "⌘K", false, false)
			menuRow("Copy as cURL", "⌘C", true, false)
		})
	})
	caption("A Kbd is 19 points high with 4-point corners, a transparent face, a 10% ring and shadow-sm. It carries an 11-point label with ss06/ss07 symbol features and sits beside a menu item or command.")
}

func (k *components) tooltipPlate() {
	tipRoom()
	stateRow("Text", func() {
		uikit.Tip(uikit.SecondaryButton("Hover for a tip"), "Captured traffic appears here once the proxy is on.").Width(uikit.WidthWide)
	})
	stateRow("Shortcut", func() {
		labelled(uikit.TipKeys(uikit.SecondaryButton("Hide sidebar"), "Hide sidebar", "⌘", "B"), hoverTooltip)
	})
	stateRow("Long URL", func() {
		uikit.Tip(uikit.SecondaryButton("Hover a long URL"), "https://api.example.com/v1/projects?include=members&page=2&per_page=50").Width(uikit.WidthWide)
	})
	caption("A tip is a square canvas panel on the three-layer shadow-popover, 4×2 of padding: 12-point text at the normal ink, up to 450 wide, with a shortcut as muted text (⌘B). It waits 120ms and does not wait again when the pointer moves to its neighbour.")
}

func (k *components) hoverCardPlate() {
	c := ui.Current()
	tipRoom()
	stateRow("Capture row", func() {
		// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(uikit.Colors(c.Theme()).Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, c.Theme().Space(uikit.SpaceM)), style.Gap(c.Theme().Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl), style.Background(uikit.Colors(c.Theme()).Muted)).Children(func() {
			uikit.MethodLabel("GET")
			uikit.Body("List projects").SingleLine()
		})
		labelled(uikit.CardTip(row, uikit.HoverCard{
			Title: "GET /v1/projects",
			Meta:  "200 · 47 ms · 1.2 KB",
			Rows: []uikit.HoverCardRow{
				{Key: "URL", Value: "https://api.example.com/v1/projects?include=members&page=2"},
				{Key: "Host", Value: "api.example.com"},
				{Key: "Client", Value: "Safari"},
			},
		}), hoverCard)
	})
	// The card hangs below the row; leave it room so the caption stays clear.
	ui.Box().Style(style.Height(uikit.WidthField), style.NoShrink(true))
	caption("A rich card adds a title, one meta line and key/value rows to the 320-point hover-card face. It is still tooltip semantics, waits about 650ms, and is for what a row's width cannot show: the full URL, method, status and client of a captured request, or a saved request's address.")
}

func (k *components) sidebarCardPlate() {
	c := ui.Current()
	t, p := c.Theme(), uikit.Colors(c.Theme())
	stateRow("Request row", func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(300), style.Padding(t.Space(uikit.SpaceXS)), style.Background(p.Window), style.Radius(uikit.RadiusPanel)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			row := ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceS)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			card := uikit.CardTipBeside(row, uikit.HoverCard{Title: "List projects", Meta: "GET · Workspace", Rows: []uikit.HoverCardRow{{Key: "URL", Value: "https://api.example.com/v1/projects?page=2"}}})
			labelled(card, hoverSidebarCard)
			card.Children(func() {
				uikit.MethodLabel("GET")
				uikit.Body("List projects").SingleLine().Grow(1)
				uikit.MoreMenu("List projects actions", func(m *ui.Menu) { m.Item("Copy as cURL").ID("curl") }).
					Absolute().Right(uikit.RowActionInset).Top(uikit.RowActionInset).Background(p.Window)
			})
		})
	})
	ui.Box().Style(style.Height(uikit.WidthField), style.NoShrink(true))
	caption("Hover the row: its card opens to the right, beside the sidebar, and does not cover the rows above. The ⋯ is a 20-point row action with a 2-point inset in the 24-point row.")
}

// queryField is the search field with three query chips in it, at the height
// and side inset the capture bar gives it. hover names the first chip for the
// export's pointer.
func queryField(height, side float32, hover string) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Width(uikit.WidthWide*2), style.Height(height), style.Padding(0, side), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center))
	uikit.FieldFace(row, false).Children(func() {
		first := uikit.QueryChip(`app:"Spotify Helper"`, func() {}, func() {})
		if hover != "" {
			labelled(first, hover)
		}
		uikit.QueryChip("status:>=400", func() {}, func() {})
		uikit.QueryChip("slow", nil, func() {})
	})
}

func (k *components) queryChipPlate() {
	c := ui.Current()
	t := c.Theme()
	stateRow("Chips", func() { queryField(uikit.HeightRow, t.Space(uikit.SpaceM), "") })
	stateRow("Hover", func() { queryField(uikit.HeightRow, t.Space(uikit.SpaceM), hoverQueryChip) })
	caption("A chip is 18 points high with 4-point corners, centred in the field's 24 points, which leave 3 above and below. The field's sides are 8 points, SearchField's inset, so the first chip and the placeholder clear its edge. Its × is the same height as the chip.")
}

// queryChipOptionsPlate compares the three ways the design considered for the
// chips' start room. The chosen one is the query chips plate's.
func (k *components) queryChipOptionsPlate() {
	c := ui.Current()
	t := c.Theme()
	stateRow("A: 4 from the edge (before)", func() { queryField(uikit.HeightRow, t.Space(uikit.SpaceXS), "") })
	stateRow("B: 8, SearchField's inset (chosen)", func() { queryField(uikit.HeightRow, t.Space(uikit.SpaceM), "") })
	stateRow("C: a 28-point field", func() { queryField(uikit.HeightControl, t.Space(uikit.SpaceXS), "") })
	caption("B gives the first chip and the placeholder 8 points of field before them, as SearchField does, and keeps the 24-point field beside the 24-point protocol tabs. A makes the chips cramped against the edge. C is taller than the tabs in the same bar, so the row would not line up.")
}

func (k *components) openSelectPlate() {
	stateRow("Open", func() {
		uikit.Select(&k.format, []string{"Pretty", "Raw", "Preview"}).Label("Format").Width(uikit.WidthPicker)
	})
	ui.Box().Style(style.Height(uikit.WidthField), style.NoShrink(true))
	caption("The popup opens under the trigger, on the popover shadow, with rows of 28 points. The chosen option carries a check; the highlight is a 7% ink wash and follows the keyboard.")
}

func (k *components) openMenuSelectPlate() {
	stateRow("Open", func() {
		uikit.MenuSelect("Local", func(m *ui.Menu) {
			m.Item("Local").ID("local")
			m.Item("Staging").ID("staging")
		}).Label("Environment").Width(uikit.WidthPicker)
	})
	ui.Box().Style(style.Height(uikit.WidthField), style.NoShrink(true))
	caption("A menu select uses the same field face as Select: a 15% ink edge that does not change under the pointer, with a Ring point on keyboard focus.")
}

func (k *components) panePlate() {
	c := ui.Current()
	stateRow("Pane header", func() {
		ui.Column().Style(style.Width(680), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
			uikit.PaneHeader(func() {
				uikit.PaneTitle("Request", "Request pane", style.Color{}, style.Palette.Text, nil)
				uikit.CountedTabs(&k.tab, "Request pane", []string{"Params", "Headers", "Body", "Auth"}, []string{"5"})
			}, func() {
				uikit.TabMenu("More", "Request pane options", func(m *ui.Menu) { m.Item("Raw").ID("raw") })
			})
			uikit.PaneHeader(func() {
				uikit.PaneTitle("500 Internal Server Error", "Response pane", uikit.StatusColor(500, c.Theme()), style.Palette.Danger, nil)
				uikit.CountedTabs(&k.counted, "Response pane", []string{"Body", "Headers", "Cookies", "Timing"}, nil)
			}, func() {
				uikit.ResponseMeta("1242 ms", "1.8 KB · JSON", uikit.Timing{Total: 1242 * time.Millisecond, Phases: []uikit.TimingPhase{
					{Name: "DNS", Start: 0, Duration: 3 * time.Millisecond, Color: uikit.Colors(c.Theme()).Info},
					{Name: "Connect", Start: 3 * time.Millisecond, Duration: 41 * time.Millisecond, Color: uikit.Colors(c.Theme()).Socket},
					{Name: "Waiting", Start: 44 * time.Millisecond, Duration: 1180 * time.Millisecond, Color: uikit.Colors(c.Theme()).Warning},
					{Name: "Download", Start: 1224 * time.Millisecond, Duration: 18 * time.Millisecond, Color: uikit.Colors(c.Theme()).MethodPost},
				}})
			})
		})
	})
	tipRoom()
	stateRow("Hover", func() {
		labelled(ui.Column().Style(style.Width(680), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
			uikit.PaneHeader(func() {
				uikit.PaneTitle("Request", "Request pane", style.Color{}, style.Palette.Text, func() {})
			}, nil)
		}), hoverPanes)
	})
	stateRow("Focus", func() {
		labelled(ui.Column().Style(style.Width(680)).Children(func() {
			uikit.PaneHeader(func() {
				uikit.PaneTitle("Request", "Request pane", style.Color{}, style.Palette.Text, nil)
			}, nil)
		}), focusPanes)
	})
	caption("One row per pane: a title, its tabs, then what it reports at the far end. Hover the title to see its quiet face; a click focuses the pane.")
}

func (k *components) sidebarPlate() {
	c := ui.Current()
	open := true
	// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(c.Theme().Space(uikit.SpaceXL)), style.Align(style.Start)).Children(func() {
		// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(uikit.Colors(c.Theme()).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(uikit.WidthWide), style.Padding(c.Theme().Space(uikit.SpaceXS)), style.Gap(0), style.Height(300), style.Background(uikit.Colors(c.Theme()).Window)).Children(func() {
			uikit.SidebarList("gallery-sidebar", "Traffic", &k.sidebar, func(string) {}, func() {
				uikit.SidebarHeading("Traffic", &open, nil)
				uikit.SidebarItem("projects", lucide.LayoutList(), "All requests", k.sidebar == "projects", true).Children(func() { uikit.Meta("1,159") })
				uikit.SidebarItem("errors", lucide.CircleAlert(), "Errors", k.sidebar == "errors", true).Children(func() { uikit.Meta("73") })
				uikit.SidebarItem("slow", lucide.Clock(), "Slow", k.sidebar == "slow", true).Children(func() { uikit.Meta("35") })
				uikit.SidebarItem("api", lucide.Globe(), "api.example.com", k.sidebar == "api", true).Children(func() { uikit.Meta("12") })
				uikit.SidebarItemImage("app", k.icon, "Safari", k.sidebar == "app", true)
				uikit.SidebarHeading("Sources", &open, nil)
				uikit.SidebarButton("Show all domains", "", lucide.ChevronRight(), false)
			})
		})
		// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.Gap(c.Theme().Space(uikit.SpaceM))).Children(func() {
			caption("Hover a row to see it take the body color; the chosen row keeps the tint when the window is behind, and the neutral fill when it is not.")
			stateRow("Chosen", func() {
				ui.Column().Style(style.Width(220)).Children(func() {
					uikit.SidebarItem("row", lucide.LayoutList(), "All requests", true, false).Children(func() { uikit.Meta("1,159") })
				})
			})
			stateRow("Hover", func() {
				labelled(ui.Column().Style(style.Width(220)).Children(func() {
					uikit.SidebarItem("row2", lucide.LayoutList(), "All requests", false, true)
				}), hoverSidebar)
			})
			caption("The list moves with the arrows, Home, End and the first letters of a row; it scrolls with the region around it. No focus state: the list draws no ring, as in the sidebar, and the keyboard shows on the chosen row.")
		})
	})
}

func (k *components) activityPlate() {
	buckets := make([]uikit.ActivityBucket, 60)
	for i := range buckets {
		switch {
		case i%17 == 3:
			buckets[i] = uikit.ActivityBucket{2, 0, 1, 1, 0}
		case i%9 == 0:
			buckets[i] = uikit.ActivityBucket{0, 1, 0, 0, 0}
		case i%5 == 0:
			buckets[i] = uikit.ActivityBucket{3, 0, 0, 0, 1}
		case i%3 == 0:
			buckets[i] = uikit.ActivityBucket{5, 0, 0, 0, 0}
		}
	}
	stateRow("Rest", func() {
		ui.Column().Style(style.Width(640)).Children(func() {
			var none uikit.ActivityRange
			uikit.ActivityStrip(buckets, &none, "20:09:30", func() {})
		})
	})
	stateRow("Brushed", func() {
		ui.Column().Style(style.Width(640)).Children(func() {
			uikit.ActivityStrip(buckets, &k.range_, "20:09:30", func() {})
		})
	})
	stateRow("Hover", func() {
		labelled(ui.Column().Style(style.Width(640)).Children(func() {
			var none uikit.ActivityRange
			uikit.ActivityStrip(buckets, &none, "20:09:30", func() {})
		}), hoverActivity)
	})
	stateRow("Focus", func() {
		labelled(ui.Column().Style(style.Width(640)).Children(func() {
			var none uikit.ActivityRange
			uikit.ActivityStrip(buckets, &none, "20:09:30", func() {})
		}), focusActivity)
	})
	caption("The axis is always the last five minutes. Drag the plot to brush a range, drag a handle to resize it, and press Escape to clear it. The bars stack normal, 3xx, 4xx, 5xx and slow.")
}

func (k *components) statusPlate() {
	c := ui.Current()
	t := c.Theme()
	stateRow("Status", func() {
		for _, s := range []struct {
			label  string
			status int
		}{{"200 OK", 200}, {"304", 304}, {"302 Found", 302}, {"404 Not Found", 404}, {"500 Error", 500}} {
			uikit.StatusPill(s.label, uikit.StatusColor(s.status, t))
		}
	})
	stateRow("Methods", func() {
		for _, m := range []string{"GET", "POST", "PUT", "DELETE", "PATCH", "WS", "HEAD"} {
			uikit.MethodLabel(m)
		}
	})
	stateRow("Response meta", func() {
		ui.Column().Style(style.Width(260)).Children(func() { uikit.ResponseMeta("1242 ms", "1.8 KB · JSON", uikit.Timing{}) })
		ui.Column().Style(style.Width(uikit.WidthField)).Children(func() { uikit.ResponseMeta("47 ms", "83 B", uikit.Timing{}) })
	})
	stateRow("Sparkline", func() {
		uikit.Sparkline([]int{2, 5, 3, 8, 4, 6, 9, 3, 7}, style.Palette.TextMuted)
		uikit.Sparkline([]int{1, 2, 2, 3, 5, 8, 13, 21, 34}, style.Palette.Success)
	})
	stateRow("Glyph", func() {
		uikit.Glyph(lucide.Search())
		uikit.Glyph(lucide.CircleAlert())
		uikit.Body("a quiet mark beside a label")
	})
	stateRow("Chips", func() {
		uikit.QueryChip("host:api.example.com", func() {}, func() {})
		uikit.QueryChip("status:4xx", nil, func() {})
		uikit.QueryChip("method:POST", func() {}, func() {})
	})
	tipRoom()
	stateRow("Hover", func() {
		labelled(uikit.QueryChip("host:api.example.com", func() {}, func() {}), hoverStatus)
	})
	stateRow("Focus", func() {
		labelled(uikit.QueryChip("method:POST", func() {}, func() {}), focusStatus)
	})
	caption("Status and method colors only ink text; nothing is filled. A query chip is a neutral face because a filter is not a selection.")
}

func (k *components) emptyPlate() {
	c := ui.Current()
	ui.Row().Children(func() {
		ui.Column().Style(style.Width(520), style.Height(240), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
			uikit.EmptyState("No requests yet", "Enable the system proxy to start capturing.", func() {
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(c.Theme().Space(uikit.SpaceM))).Children(func() {
					uikit.PrimaryButton("Enable system proxy")
					uikit.SecondaryButton("Client setup")
				})
			})
		})
	})
	caption("The icon is 16 points and unframed; the title is a heading, the sentence a hint, and the actions are the screen's own.")
}

func (k *components) panelPlate() {
	c := ui.Current()
	stateRow("Popover", func() {
		uikit.PopoverPanel(ui.Column()).Padding(uikit.PopoverPadding).Width(260).Gap(c.Theme().Space(uikit.SpaceXS)).Children(func() {
			uikit.Body("Popover panel")
			uikit.Small("12-point corners and a 16-point inset")
		})
	})
	stateRow("Dialog", func() {
		p := uikit.Colors(c.Theme())
		// TODO(mygo 1.0): .Background(p.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .InsetShadow(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		panel := ui.Column().Style(style.Width(420), style.Padding(uikit.DialogPadding), style.Gap(uikit.DialogGap), style.Radius(uikit.RadiusDialog), style.Background(p.Background), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: p.Border, Inset: true}))
		uikit.ShadowDialog.Apply(panel, c.Theme().Dark).Children(func() {
			uikit.DialogTitle("Delete 3 requests?")
			uikit.Hint("They leave this collection; captured traffic is not touched.")
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton("Cancel")
				uikit.DestructiveButton("Delete")
			})
		})
	})
	stateRow("Modal", func() {
		labelled(uikit.SecondaryButton("Open dialog"), hoverPanels).OnClick(func() { k.open = true })
		uikit.Modal(&k.open, "Delete 3 requests?", func() {
			uikit.DialogColumn(uikit.DialogSmall).Children(func() {
				uikit.DialogTitle("Delete 3 requests?")
				uikit.Hint("They leave this collection; captured traffic is not touched.")
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton("Cancel")
				})
			})
		})
	})
	stateRow("Focus", func() {
		labelled(uikit.SecondaryButton("Open dialog"), focusPanels)
	})
	caption("Modal adds the 35% scrim, the focus trap and Escape; the column, title and footer are the kit's. The dialog is 16-point cornered on the dialog shadow.")
}

func (k *components) dialogPlate() {
	// The open state belongs to this tester, not to the plate's shared
	// components: the light export must not leave the dark one with a
	// dialog already open.
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(c.Root(), "dialog-open", func() bool { return false })
	stateRow("Confirm", func() {
		labelled(uikit.SecondaryButton("Open dialog"), "Open dialog").OnClick(func() { *open = true })
		if uikit.ConfirmDialog(open, uikit.ConfirmOptions{
			Title:     "Save changes to Draft A?",
			Message:   "Your changes will be lost if you don't save them.",
			Severity:  uikit.SeverityWarning,
			Primary:   "Save",
			Secondary: "Don't Save",
			Cancel:    "Cancel",
		}) != uikit.ConfirmNone {
			*open = false
		}
	})
	caption("ConfirmDialog asks one question: a severity icon, a body-strong title, the message and an optional muted detail. The primary is filled, a secondary is outlined and Cancel is quiet; Escape cancels.")
}

func (k *components) commandPalettePlate() {
	c := ui.Current()
	t, p := c.Theme(), uikit.Colors(c.Theme())
	key := func(key string) string {
		if runtime.GOOS == "darwin" {
			return "⌘" + key
		}
		return "Ctrl+" + key
	}
	enter, open := "Ctrl+Enter", "Enter"
	if runtime.GOOS == "darwin" {
		enter, open = "⌘↩", "↩"
	}
	ui.Row().Children(func() {
		uikit.PopoverPanel(ui.Column()).Width(uikit.CommandPaletteWidth).Padding(0).Gap(0).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				ui.Icon(lucide.Search()).Size(uikit.IconLarge, uikit.IconLarge).Style(style.TextColor(style.Palette.TextMuted))
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep k.query in a *ui.Signal and pass it
				ui.TextInput(&k.query).
					Placeholder("Search commands, requests and environments").Style(style.Height(uikit.CommandPaletteInputRow), style.Padding(0), style.FontSize(uikit.Scaled(uikit.CommandPaletteInputSize)), style.Grow(1), style.MinWidth(0), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).FocusRing(false).
					Label("Find a command")
				uikit.Kbd("esc")
			})
			ui.Divider()
			ui.Column().Style(style.Padding(uikit.CommandPaletteRowInset), style.Gap(0)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, item := range []struct {
					label, detail, key string
				}{
					{"Send the draft", "Request editor", enter},
					{"Open Settings", "Appearance, proxy, certificates", key(",")},
					{"Copy as cURL", "The chosen capture, with its headers", key("C")},
					{"Replay 3 requests", "The selection in the capture table", key("R")},
				} {
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					row := ui.Row().Style(style.Height(uikit.CommandPaletteRow), style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusControl), style.Align(style.Center))
					if i == 0 {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						row.Background(p.Accent)
					}
					row.Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
							ui.Text(item.label).Style(style.FontSize(uikit.Scaled(uikit.CommandPaletteRowSize)), style.LineHeight(20.0/14.0), style.TextColor(style.Palette.
								Text), style.SingleLine(true))
							uikit.Small(item.detail).TextColor(style.Palette.TextMuted).SingleLine()
						})
						uikit.Kbd(item.key)
					})
				}
			})
			ui.Divider()
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(40), style.Padding(0, t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Kbd("↑")
				uikit.Kbd("↓")
				uikit.Small("Choose")
				uikit.Kbd(open)
				uikit.Small("Open")
				uikit.Kbd("esc")
				uikit.Small("Close")
			})
		})
	})
	caption("The command palette is 720 points wide: a 48-point input at 16 points, then 40-point rows at 14. The chosen row is inset 4 points and takes RadiusControl, so the highlight never touches the panel edge.")
}

func (k *components) settingsCardPlate() {
	uikit.SettingsCardPage("Capture", "What the proxy keeps and what it drops.", func() {
		uikit.SettingsCard("Storage", func() {
			uikit.SettingsCardRow("Flow limit", "Rows kept before the oldest spill to disk.", func() {
				uikit.Input(&k.flow).Placeholder("20000").Width(uikit.WidthField)
			})
			uikit.SettingsCardRow("Memory limit", "Bodies above this are read from disk.", func() {
				uikit.Input(&k.empty).Placeholder("512 MB").Width(uikit.WidthField)
			})
		})
		uikit.SettingsCard("Behavior", func() {
			uikit.SettingsCardRow("Keep traffic", "Captured requests stay in this window.", func() {
				uikit.SettingsSwitch(&k.on, "Keep traffic")
			})
			uikit.SettingsCardRow("Pause on start", "Open with the proxy stopped until Send.", func() {
				uikit.SettingsSwitch(&k.off, "Pause on start")
			})
		})
	})
	caption("The Settings skeleton is 620 points wide. Each group is one canvas card with a hairline, and each row is at least 44 points: title and one description line on the left, control on the right.")
}

func (k *components) settingsPlate() {
	c := ui.Current()
	uikit.SettingsPage("Capture", "What the proxy keeps and what it drops.", func() {
		uikit.SettingsGroup("Storage", func() {
			uikit.SettingsRow("Flow limit", func() ui.Element {
				return labelled(uikit.Input(&k.flow).Placeholder("20000").Width(uikit.WidthField), hoverSettings)
			}, "Rows kept before the oldest spill to disk.")
			uikit.SettingsRow("Memory limit", func() ui.Element {
				return uikit.Input(&k.empty).Placeholder("512 MB").Width(uikit.WidthField)
			}, "Bodies above this are read from disk.")
		})
		uikit.SettingsGroup("Behavior", func() {
			uikit.SettingsRow("Keep traffic", func() ui.Element {
				return uikit.Switch(&k.on).Label("Keep traffic")
			}, "")
			uikit.SettingsRowMultiline("Bypass list", func() ui.Element {
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				return ui.Column().Style(style.Gap(c.Theme().Space(uikit.SpaceM))).Children(func() {
					// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep k.check in a *ui.Signal and pass it
					labelled(ui.Checkbox(&k.check, "Pause on start"), focusSettings)
					uikit.TextArea(&k.bypass).Height(54).Font(uikit.FontMono).FontSize(uikit.Scaled(uikit.TextBody)).Radius(uikit.RadiusControl).Disabled(true)
				})
			}, "One host per line; these connect directly.")
		})
	})
	caption("A settings page keeps a reading width; its groups are headings and rules, not cards. A row lines its label up with the control, and a multiline row with the control's first line.")
}

func (k *components) toastPlate() {
	// Toasts belong to a window, not to the plate builder: the light and dark
	// exports each get their own root and their own three toasts.
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	added := ui.Local(c.Root(), "gallery-toasts", func() bool { return false })
	if !*added {
		*added = true
		c.AddToast(ui.Toast{Title: "Request deleted", Action: "Undo", Type: "success", Timeout: -1})
		c.AddToast(ui.Toast{Title: "Certificate is not trusted", Description: "Install it to read HTTPS.", Type: "warning"})
		c.AddToast(ui.Toast{Title: "The proxy stopped", Description: "Port 7890 is in use.", Type: "error", Timeout: -1})
	}
	stateRow("Add", func() {
		labelled(uikit.SecondaryButton("Show a toast"), hoverToasts).OnClick(func() {
			c.AddToast(ui.Toast{Title: "Saved to the collection", Type: "success"})
		})
		labelled(uikit.SecondaryButton("Show an error"), focusToasts).OnClick(func() {
			c.AddToast(ui.Toast{Title: "The request failed", Description: "dial tcp: connection refused", Type: "error"})
		})
	})
	caption("A toast is a popover panel above the footer, with an icon in its kind's signal color. An action is a quiet link on the message's row; three show at once, and the pointer or the keyboard holds them.")
}

func (k *components) listPlate() {
	c := ui.Current()
	row := func(focused bool, label string) {
		theme := uikit.ListTheme(c.Theme(), focused)
		ui.Themed(theme).Style(style.Background(style.Transparent), style.Width(style.Fill)).Children(func() {
			// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Row().Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Padding(0, c.Theme().Space(uikit.SpaceM)), style.Align(style.Center), style.Gap(c.Theme().Space(uikit.SpaceM)), style.Background(style.Palette.
				Accent))
			if label != "" {
				box.Label(label)
			}
			uikit.RowMarker(focused)
			box.Children(func() {
				uikit.MethodLabel("GET")
				uikit.Mono("/v1/projects").Grow(1)
				uikit.Meta("200 · 47 ms")
			})
		})
	}
	stateRow("Focused", func() {
		ui.Column().Style(style.Width(560)).Children(func() {
			row(true, "")
			// TODO(mygo 1.0): .Background(uikit.Colors(c.Theme()).Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Background(uikit.Colors(c.Theme()).Background)).Children(func() {
				uikit.KVRow(func() {
					ui.Text("Accept").Style(style.Font(uikit.FontMono), style.Width(uikit.WidthPicker), style.TextColor(style.Palette.TextMuted))
					ui.Text("application/json").Style(style.Font(uikit.FontMono))
				})
			})
		})
	})
	stateRow("Unfocused", func() {
		ui.Column().Style(style.Width(560)).Children(func() { row(false, "") })
	})
	stateRow("Hover", func() {
		ui.Column().Style(style.Width(560)).Children(func() { row(true, hoverLists) })
	})
	stateRow("Selected row", func() {
		ui.Column().Style(style.Width(uikit.WidthWide)).Children(func() {
			uikit.Selected(uikit.RowButton("Row"), true).Children(func() { uikit.Body("Chosen row") })
			uikit.Selected(uikit.RowButton("Row behind"), false).Children(func() { uikit.Body("Chosen, window behind") })
		})
	})
	caption("A data row takes a 2-point marker at its leading edge and the list's tint; a chosen place is a rounded block. Unfocused rows keep the shape and turn neutral.")
}

// iconBitmap is a small app-icon stand-in for SidebarItemImage: a bitmap with
// the app icon's proportions, so the row shows the real code path.
func iconBitmap() ui.ImageSource {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: uint8(20 + x*6), G: uint8(90 + y*4), B: 180, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(fmt.Errorf("gallery icon: %w", err))
	}
	bmp, err := ui.DecodeBitmap(b.Bytes())
	if err != nil {
		panic(fmt.Errorf("gallery icon: %w", err))
	}
	return bmp
}

func (k *components) checkPlate() {
	c := ui.Current()
	stateRow("Rest", func() {
		uikit.Checkbox(&k.off, "Sync across devices")
		uikit.Checkbox(&k.on, "Checked")
	})
	stateRow("Hover", func() {
		labelled(uikit.Checkbox(&k.hovered, "Hover"), hoverChecks)
	})
	stateRow("Focus", func() {
		labelled(uikit.Checkbox(&k.focused, "Focus"), focusChecks)
	})
	stateRow("Disabled", func() {
		uikit.Checkbox(&k.off, "Disabled").Disabled(true)
		uikit.Checkbox(&k.on, "Disabled and checked").Disabled(true)
	})
	stateRow("Radio", func() {
		uikit.RadioGroup(func() {
			for _, size := range []string{"Small", "Medium", "Large"} {
				uikit.Radio(&k.choice, size, size)
			}
		}).Row().Gap(c.Theme().Space(uikit.SpaceL))
	})
	caption("A box is outlined: unchecked is clear with a Primary edge, checked is a Primary fill with a pale mark; hover and press leave it alone.")
}

func (k *components) feedbackPlate() {
	c := ui.Current()
	t := c.Theme()
	stateRow("Spinner", func() {
		uikit.Spinner("Loading messages")
		uikit.Hint("Work of unknown length")
	})
	stateRow("Progress", func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(uikit.WidthWide+uikit.WidthField)).Children(func() {
			for _, bar := range []struct {
				name  string
				value float64
			}{{"Uploading", 0.4}, {"Connecting", -1}} {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					uikit.Meta(bar.name).Width(uikit.WidthNarrow)
					uikit.ProgressBar(bar.value, bar.name).Grow(1)
				})
			}
		})
	})
	stateRow("Callouts", func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Width(uikit.WidthWide+uikit.WidthField)).Children(func() {
			uikit.Callout(uikit.CalloutInfo, "Capture is paused; new requests are not recorded.", nil)
			uikit.Callout(uikit.CalloutSuccess, "The certificate is trusted by this system.", nil)
			uikit.Callout(uikit.CalloutWarning, "The export contains 3 unredacted headers.", nil)
			uikit.Callout(uikit.CalloutDanger, "The proxy could not bind 127.0.0.1:7890.", func() {
				uikit.LinkButton("Try again")
			})
		})
	})
	stateRow("Badges", func() {
		uikit.Badge("12", style.Palette.TextMuted)
		uikit.Badge("2xx", uikit.Colors(t).Success)
		uikit.Badge("5xx", uikit.Colors(t).Danger)
	})
	stateRow("Busy", func() {
		uikit.PrimaryButton("Save")
		uikit.PrimaryButtonBusy("Save", true)
	})
}
