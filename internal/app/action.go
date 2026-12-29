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
	if key := x.shortcut.String(); key != "" {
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
	return ui.Untrack(func() []action {
		ctx := commandSnapshot(a, a.requestCommands(a.requestDocument))
		picked := make([]action, 0, len(ids))
		for _, id := range ids {
			if x := ctx.lookup(id); x.id != "" {
				picked = append(picked, x)
			}
		}
		return picked
	})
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
		if key := x.shortcut.String(); key != "" || x.icon != nil {
			// Draw the shortcut as a keycap in the item's label column.
			// MyGo's own Shortcut would print plain text after it, so the
			// keycap replaces that text; the app still owns the keys. A
			// drawn menu takes the icon in the same column, at the size the
			// app's own icons use rather than the platform's 16-point box.
			item.Content(func(content ui.MenuItemContent) {
				// The menu paints the row's own face; the icon and the label
				// keep the app's palette colors, brighter while the row is
				// the one the pointer or the keys are on.
				ink := func(muted style.Color) style.Attr {
					return style.Dynamic(func() style.Attr {
						if content.Highlighted.Get() {
							return style.TextColor(style.Palette.Text)
						}
						return style.TextColor(muted)
					})
				}
				ui.Row().Style(style.Width(style.Fill), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					if x.icon != nil {
						ui.Icon(x.icon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.NoShrink(true),
							ink(style.Palette.TextMuted))
					}
					uikit.Body(x.label).Style(style.TextColor(style.Palette.Text), style.Grow(1), style.SingleLine(true))
					if key != "" {
						uikit.Kbd(key)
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
		if x.run != nil {
			item.OnClick(act(x.run))
		}
	}
}

func (a *app) primaryActionButton(id, label string) ui.Element {
	return a.globalActionButton(id, label, uikit.PrimaryButton[string])
}

func (a *app) actionButton(id, label string) ui.Element {
	return a.globalActionButton(id, label, uikit.SecondaryButton[string])
}

// Share presentation only. A click resolves its target in the current context.
func (a *app) globalActionButton(id, label string, button func(string, ...*ui.SVG) ui.Element) ui.Element {
	type presentation struct {
		visible, enabled bool
		tip              string
		shortcut         shortcut
		icon             *ui.SVG
	}
	state := derive(func() presentation {
		x := a.globalAction(id)
		tip, _ := x.tip()
		return presentation{x.id != "", x.enabled, tip, x.shortcut, x.buttonIcon()}
	})
	initial := state.Peek()
	if !initial.visible {
		return ui.Element{}
	}
	var keys []string
	if key := initial.shortcut.String(); key != "" {
		keys = []string{key}
	}
	b := uikit.TipKeys(button(label, initial.icon), func() string { return state.Get().tip }, keys...)
	b.Disabled(func() bool { return !state.Get().enabled })
	b.OnClick(act(func() { a.runAction(id) }))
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
	return textOwnsKey(x, takesText) || takesText && altGrChord(key.mods, goos)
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

// runAction runs the enabled action with id, if it has one, and ticks the
// model: every path that runs a command goes through here or act.
func (a *app) runAction(id string) {
	if x := a.globalAction(id); x.enabled && x.run != nil {
		x.run()
		a.updates.publish()
	}
}

// shortcutDecision is safe to inspect locally. Keep the key, target, dynamic
// label and executable closure out of it. There is no event history.
type shortcutDecision struct {
	id, owner, reason string
	alternate         bool
}

// resolveShortcut returns the handler separately so dispatch never looks up
// the winner again by id (grouped actions can share one). If none can run,
// explain the first matching binding in registry order.
func resolveShortcut(actions []action, key shortcut, takesText bool, goos string) (shortcutDecision, func()) {
	var match *action
	for i := range actions {
		x := &actions[i]
		if key.key == 0 || x.shortcut != key && x.altShortcut != key {
			continue
		}
		if x.enabled && x.run != nil {
			match = x
			break
		}
		if match == nil {
			match = x
		}
	}
	if match == nil {
		return shortcutDecision{owner: "unbound"}, nil
	}
	d := match.commandDecision()
	d.alternate = match.shortcut != key
	if textOwnsShortcut(*match, key, takesText, goos) {
		d.owner, d.reason = "text", "text-owned binding"
		if !match.textOwned {
			d.reason = "Windows AltGr"
		}
	}
	if d.owner == "command" {
		return d, match.run
	}
	return d, nil
}

func (x action) commandDecision() shortcutDecision {
	if !x.enabled {
		return shortcutDecision{id: x.id, owner: "disabled", reason: x.why()}
	}
	if x.run == nil {
		return shortcutDecision{id: x.id, owner: "disabled", reason: "no handler"}
	}
	return shortcutDecision{id: x.id, owner: "command"}
}

func (a *app) runShortcutKey(key shortcut) {
	candidates := a.shortcutActions(key)
	_, run := resolveShortcut(candidates, key, ui.Current().FocusTakesText(), runtime.GOOS)
	if run != nil {
		act(run)()
	}
}

// actionShortcuts binds one command per key, for as long as the view lasts.
// A key can be owned by several mutually exclusive commands, such as Start
// and Stop capture: the press picks the first enabled one in registry order.
func (a *app) actionShortcuts() {
	for key := range globalCommands().byKey {
		ui.Shortcut(key.mods, key.key, func() { a.runShortcutKey(key) })
	}
}

// MyGo holds window shortcuts behind a modal. Only native callbacks need
// the content check: a window key can arrive with no focused element.
func (a *app) nativeMenuDecision(x action) shortcutDecision {
	if a.page == pageSettings && a.toolsOpen {
		if x.id == "request.save" {
			if _, ok := a.profileToSave(); ok {
				return shortcutDecision{id: x.id, owner: "tool"}
			}
		}
		return shortcutDecision{id: x.id, owner: "disabled", reason: "tool in front"}
	}
	if !a.workbench.content.FocusWithin() {
		return shortcutDecision{id: x.id, owner: "outside-content", reason: "focus outside main content"}
	}
	return x.commandDecision()
}

// Focus changes affect accelerators across the menu. Within one request,
// typing can only change Send's host check and Close Saved's dirty check.
type menuInputs struct {
	within, text, needsHost, dirty bool
}

func (a *app) menuInputs() menuInputs {
	c := a.uiContext.Load()
	in := menuInputs{within: a.workbench.content.FocusWithin(), text: c.FocusTakesText()}
	if d := a.requestDocument; d != nil {
		in.needsHost = d.protocol == "" && requestURLNeedsHost(d.composeURL)
		in.dirty = d.tabState != nil && d.tabState.Peek().dirty
	}
	return in
}

func (a *app) syncRequestMenu(d *requestDocument) {
	w := &a.workbench
	if len(w.menuItems) == 0 || !w.content.Valid() {
		return
	}
	prev, next := w.menuState, a.menuInputs()
	if prev == next {
		return
	}
	if prev.within != next.within || prev.text != next.text {
		a.refreshNativeMenu()
		return
	}
	w.menuState = next
	x := commandContext{a: a, requestCommandState: a.requestCommands(d), needsHost: next.needsHost}
	if prev.needsHost != next.needsHost {
		a.syncMenuItem(x.action("request.send"))
		a.syncMenuItem(x.action("request.send-download"))
	}
	if prev.dirty != next.dirty {
		a.syncMenuItem(x.action("request.close-saved"))
	}
}

// Resolve a queued native click against the current target and modal focus.
func (a *app) nativeMenuActions() {
	w := &a.workbench
	if len(w.menuItems) == 0 || a.uiContext.Load() == nil || !w.content.Valid() {
		return
	}
	if pending := w.menuAction; pending != "" {
		w.menuAction = ""
		x := a.globalAction(pending)
		if a.nativeMenuDecision(x).owner == "command" {
			x.run()
			a.invalidate()
		}
	}
	a.refreshNativeMenu()
}

func (a *app) refreshNativeMenu() {
	w := &a.workbench
	w.menuState = a.menuInputs()
	if a.updates.trace != nil {
		a.updates.trace.menuScans++
	}
	for _, x := range a.matchingActions(func(def *command) bool { return def.nativeSource || w.menuItems[def.id] != nil }) {
		a.syncMenuItem(x)
	}
}

func (a *app) syncMenuItem(x action) {
	item := a.workbench.menuItems[x.id]
	if item == nil {
		return
	}
	decision := a.nativeMenuDecision(x)
	available := decision.owner == "command" || decision.owner == "tool"
	if item.IsEnabled() != available {
		item.SetEnabled(available)
	}
	if accel := nativeAccelerator(x, a.workbench.menuState.text); item.Accelerator != accel {
		item.SetAccelerator(accel)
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

func (s shortcut) String() string { return s.spelled(runtime.GOOS) }

// spelled is the shortcut as every hint, keycap and menu row on goos shows
// it: symbols on macOS, words elsewhere.
func (s shortcut) spelled(goos string) string {
	// Native accelerators name the arrow keys; visible hints draw arrows.
	text := strings.NewReplacer("+Left", "+←", "+Right", "+→", "+Up", "+↑", "+Down", "+↓").Replace(s.accelerator())
	if goos != "darwin" {
		return strings.ReplaceAll(text, "CmdOrCtrl", "Ctrl")
	}
	return strings.NewReplacer(
		"CmdOrCtrl+", "⌘",
		"Ctrl+", "⌃",
		"Alt+", "⌥",
		"Shift+", "⇧",
		"Enter", "↩",
		"Tab", "⇥",
		"Backspace", "⌫",
		"Delete", "⌦",
	).Replace(text)
}
