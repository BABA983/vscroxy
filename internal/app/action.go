package app

import (
	"cmp"
	"runtime"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// An action is one command. The menu bar, context and ⋯ menus, the command
// palette, shortcuts and buttons are all built from actions, so a command has
// one label, one shortcut and one rule for when it can run, wherever it shows.
//
// Actions are built with the state they act on and read once, in the same
// build pass: enabled is decided when the action is made.
type action struct {
	// id is stable, "area.verb", and is how the menu bar, and later the
	// command line and MCP, ask for the command. Commands that differ only by
	// their target, such as one column of many, share an id.
	id          string
	label       string
	group       string // menus draw a line between groups
	shortcut    shortcut
	altShortcut shortcut // a second key for the same command, such as Ctrl+Y
	// textOwned says the focused field or editor, not the window, owns this
	// command's key while it takes text: the field's history, or a key the
	// editor runs or types.
	textOwned bool
	enabled   bool
	reason    string // why it cannot run, when not enabled
	check     check
	icon      *ui.SVG  // a 14-point glyph before the label in a drawn menu
	items     []action // a submenu's actions
	run       func()
}

// check is how a menu marks an action that shows a setting.
type check uint8

const (
	noCheck check = iota
	checkOff
	checkOn
	radioOff
	radioOn
)

func checkbox(on bool) check {
	if on {
		return checkOn
	}
	return checkOff
}

func radio(on bool) check {
	if on {
		return radioOn
	}
	return radioOff
}

// do makes an action that can run.
func do(id, label string, run func()) action {
	return action{id: id, label: label, enabled: true, run: run}
}

// note is a menu line that explains rather than runs.
func note(label string) action {
	return action{label: label}
}

// submenu groups actions under label.
func submenu(label string, items ...action) action {
	return action{label: label, enabled: true, items: items}
}

// when makes the action unavailable unless ok, saying why for the palette
// and tooltips.
func (x action) when(ok bool, reason string) action {
	x.enabled = x.enabled && ok
	if !ok && x.reason == "" {
		x.reason = reason
	}
	return x
}

func (x action) keys(mods ui.Modifiers, key ui.Key) action {
	x.shortcut = shortcut{mods, key}
	return x
}

func (x action) in(group string) action {
	x.group = group
	return x
}

func (x action) checked(c check) action {
	x.check = c
	return x
}

// withIcon puts a 14-point glyph before the action's label in a menu drawn in
// the window. The system's menus ignore it and show the label alone.
func (x action) withIcon(icon *ui.SVG) action {
	x.icon = icon
	return x
}

// as relabels an action for one menu, where its surroundings say the rest:
// "cURL" under Copy.
func (x action) as(label string) action {
	x.label = label
	return x
}

func (x action) why() string {
	return cmp.Or(x.reason, locales.UnavailableForWhatIsShown())
}

func (x action) hint() string {
	text := x.label
	if key := x.shortcut.String(); key != "" {
		text += " · " + key
	}
	if !x.enabled {
		text += " · " + x.why()
	}
	return text
}

// tip is the action's tooltip without its shortcut, and the shortcut as one
// keycap: a tip draws the key as a Kbd instead of spelling it in the
// sentence. A disabled action keeps the reason in the sentence.
func (x action) tip() (string, []string) {
	text := x.label
	if !x.enabled {
		text += " · " + x.why()
	}
	if key := x.shortcut.keycap(); key != "" {
		return text, []string{key}
	}
	return text, nil
}

// pick finds the action with id, or none.
func pick(actions []action, id string) action {
	for _, x := range actions {
		if x.id == id {
			return x
		}
	}
	return action{}
}

// pickActions finds the global actions with ids, in that order.
func (a *app) pickActions(ids ...string) []action {
	all := a.actions()
	picked := make([]action, 0, len(ids))
	for _, id := range ids {
		if x := pick(all, id); x.id != "" {
			picked = append(picked, x)
		}
	}
	return picked
}

// actionMenu fills a menu with actions, a line between groups. Unavailable
// actions stay, disabled, so a menu keeps its shape.
func actionMenu(m *ui.Menu, actions []action) {
	m.MaxWidth(420)
	for i, x := range actions {
		if x.label == "" {
			continue
		}
		if i > 0 && x.group != actions[i-1].group {
			m.Separator()
		}
		if x.items != nil {
			m.Submenu(x.label, func(m *ui.Menu) { actionMenu(m, x.items) })
			continue
		}
		item := m.Item(x.label).Disabled(!x.enabled)
		if key := x.shortcut.keycap(); key != "" || x.icon != nil {
			// Draw the shortcut as a keycap in the item's label column.
			// MyGo's own Shortcut would print plain text after it, so the
			// keycap replaces that text; the app still owns the keys. A
			// drawn menu takes the icon in the same column, at the size the
			// app's own icons use rather than the platform's 16-point box.
			item.Content(func(content ui.MenuItemContent) {
				ctx := content.Context
				// TODO(mygo 1.0): .Gap(ctx.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row(ctx).Style(style.Width(style.Fill), style.Gap(ctx.Theme().Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					if x.icon != nil {
						// TODO(mygo 1.0): .TextColor(content.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(ctx, x.icon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(content.Muted), style.NoShrink(true))
					}
					uikit.Body(ctx, x.label).TextColor(content.Text).Grow(1).SingleLine()
					if key != "" {
						uikit.Kbd(ctx, key)
					}
				})
			})
		}
		if x.group == "danger" {
			item.Danger()
		}
		if !x.enabled {
			item.Tooltip(x.hint())
		}
		switch x.check {
		case checkOff, checkOn:
			item.Checked(x.check == checkOn)
		case radioOff, radioOn:
			item.Radio(x.check == radioOn)
		}
		if item.Chosen() && x.run != nil {
			x.run()
		}
	}
}

// actionButton is a button for the global action id, labelled for its place.
// primaryActionButton is the one filled action a screen is for, such as
// Send. It keeps the same enabled state and hint as actionButton.
func (a *app) primaryActionButton(id, label string) ui.Element {
	x := pick(a.actions(), id)
	if x.id == "" {
		return ui.Element{}
	}
	text, keys := x.tip()
	b := uikit.TipKeys(uikit.PrimaryButton(label).Disabled(!x.enabled), text, keys...)
	if b.Clicked() {
		x.run()
	}
	return b
}

func (a *app) actionButton(id, label string) ui.Element {
	x := pick(a.actions(), id)
	if x.id == "" {
		return ui.Element{}
	}
	text, keys := x.tip()
	b := uikit.TipKeys(uikit.SecondaryButton(label).Disabled(!x.enabled), text, keys...)
	if b.Clicked() {
		x.run()
	}
	return b
}

// textOwnsKey says the focused field or editor, not the window, owns this
// command's key in this frame: its own undo/redo history, or a key it runs or
// types. It is the one rule shared by the window shortcut, the menu bar and
// the test that keeps typing and commenting intact.
func textOwnsKey(x action, takesText bool) bool {
	return takesText && x.textOwned
}

// altGrChord reports a Windows AltGr chord. Windows reports AltGr as
// Ctrl+Alt, so a layout that types Ł with AltGr+Shift+L arrives as the same
// modifiers as Map Local's shortcut. The terminal plugin handles this case
// the same way: the character belongs to the focused text field.
func altGrChord(mods ui.Modifiers, goos string) bool {
	return goos == "windows" && mods&(ui.Ctrl|ui.Alt) == ui.Ctrl|ui.Alt
}

// textOwnsShortcut says one key belongs to the focused text field or editor,
// for either an explicitly text-owned command or a Windows AltGr chord.
func textOwnsShortcut(x action, key shortcut, takesText bool, goos string) bool {
	return takesText && (x.textOwned || altGrChord(key.mods, goos))
}

// nativeAccelerator is the menu bar's keyboard shortcut for x. A text-owned
// key has none while a field or editor takes text: the system claims menu key
// equivalents before the focused content sees the key, so Cmd+/ shown there
// would open this sheet instead of toggling a comment.
func nativeAccelerator(x action, takesText bool) string {
	if textOwnsShortcut(x, x.shortcut, takesText, runtime.GOOS) {
		return ""
	}
	return x.shortcut.accelerator()
}

// actionShortcuts binds one command per key. A key can be owned by several
// mutually exclusive commands, such as Start and Stop capture: only the first
// enabled command in registry order is subscribed, so a key never runs two
// handlers.
func (a *app) actionShortcuts() {
	c := ui.Current()
	type binding struct {
		run      func()
		shortcut shortcut
	}
	var bindings []binding
	seen := make(map[shortcut]bool)
	for _, x := range a.actions() {
		if !x.enabled {
			continue
		}
		// A field or editor owns these keys while it takes text, including a
		// Windows AltGr chord. The commands remain enabled for the palette
		// and menus; only the window shortcut is withheld.
		for _, key := range []shortcut{x.shortcut, x.altShortcut} {
			if key.key == 0 || seen[key] || textOwnsShortcut(x, key, c.FocusTakesText(), runtime.GOOS) {
				continue
			}
			seen[key] = true
			bindings = append(bindings, binding{x.run, key})
		}
	}
	for _, b := range bindings {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(b.shortcut.mods, b.shortcut.key, b.run)
	}
}

// Native menu callbacks enter the next build, rather than retaining a Context
// or invoking commands behind a modal. Modal focus is outside content.
func (a *app) nativeMenuActions() {
	c := ui.Current()
	w := &a.workbench
	pending := w.menuAction
	w.menuAction = ""
	_, toolsSave := a.profileToSave()
	for _, x := range a.actions() {
		available := x.enabled && w.content.FocusWithin()
		if a.page == pageSettings && a.toolsOpen {
			// A tool in front has one menu command of its own: Save.
			available = x.id == "request.save" && toolsSave
		}
		if item := w.menuItems[x.id]; item != nil {
			if item.IsEnabled() != available {
				item.SetEnabled(available)
			}
			if accel := nativeAccelerator(x, c.FocusTakesText()); item.Accelerator != accel {
				item.SetAccelerator(accel)
			}
		}
		if pending == x.id && available {
			x.run()
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
	}
}

type shortcut struct {
	mods ui.Modifiers
	key  ui.Key
}

// accelerator is the spelling of native accelerators; String, of visible
// shortcut hints.
func (s shortcut) accelerator() string {
	if s.key == 0 {
		return ""
	}
	text := ""
	if s.mods&ui.Cmd != 0 {
		text += "CmdOrCtrl+"
	} else if s.mods&ui.Ctrl != 0 {
		text += "Ctrl+"
	}
	if s.mods&ui.Alt != 0 {
		text += "Alt+"
	}
	if s.mods&ui.Shift != 0 {
		text += "Shift+"
	}
	switch {
	case s.key >= ui.KeyA && s.key <= ui.KeyZ:
		return text + string('A'+rune(s.key-ui.KeyA))
	case s.key >= ui.Key0 && s.key <= ui.Key9:
		return text + string('0'+rune(s.key-ui.Key0))
	case s.key == ui.KeyEnter:
		return text + "Enter"
	case s.key == ui.KeyTab:
		return text + "Tab"
	case s.key == ui.KeyBackspace:
		return text + "Backspace"
	case s.key == ui.KeyDelete:
		return text + "Delete"
	case s.key == ui.KeyComma:
		return text + ","
	case s.key == ui.KeyPeriod:
		return text + "."
	case s.key == ui.KeyBracketLeft:
		return text + "["
	case s.key == ui.KeyBracketRight:
		return text + "]"
	case s.key == ui.KeyBackslash:
		return text + `\`
	case s.key == ui.KeyLeft:
		return text + "Left"
	case s.key == ui.KeyRight:
		return text + "Right"
	case s.key == ui.KeyUp:
		return text + "Up"
	case s.key == ui.KeyDown:
		return text + "Down"
	case s.key == ui.KeyMinus:
		return text + "-"
	case s.key == ui.KeyEqual:
		return text + "="
	case s.key == ui.KeySlash:
		return text + "/"
	case s.key >= ui.KeyF1 && s.key <= ui.KeyF12:
		return text + "F" + strconv.Itoa(int(s.key-ui.KeyF1)+1)
	}
	return ""
}

func (s shortcut) String() string {
	modifier := "Ctrl"
	if runtime.GOOS == "darwin" {
		modifier = "Cmd"
	}
	text := strings.ReplaceAll(s.accelerator(), "CmdOrCtrl", modifier)
	// Native accelerators name the arrow keys; visible hints draw arrows.
	return strings.NewReplacer("+Left", "+←", "+Right", "+→", "+Up", "+↑", "+Down", "+↓").Replace(text)
}

// keycap spells the shortcut as a keycap: symbols on macOS, words elsewhere.
func (s shortcut) keycap() string {
	text := s.String()
	if runtime.GOOS != "darwin" {
		return text
	}
	return strings.NewReplacer(
		"Cmd+", "⌘",
		"Ctrl+", "⌃",
		"Alt+", "⌥",
		"Shift+", "⇧",
		"Enter", "↩",
		"Tab", "⇥",
	).Replace(text)
}
