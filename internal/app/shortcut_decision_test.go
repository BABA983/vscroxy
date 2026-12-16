package app

import (
	"runtime"
	"testing"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestShortcutDecisionWindow(t *testing.T) {
	a, draft, tt, takesText := shortcutHelpApp(t)
	a.menu()
	step(tt)
	check := func(id, owner, reason string) {
		t.Helper()
		actions := actionsInWindow(t, a, tt)
		key := pick(actions, id).shortcut
		got, run := resolveShortcut(actions, key, takesText(), runtime.GOOS)
		if got != (shortcutDecision{id: id, owner: owner, reason: reason}) || (run != nil) != (owner == "command") {
			t.Fatalf("%s: decision %+v, handler=%t", id, got, run != nil)
		}
	}
	check("app.shortcuts", "command", "")
	check("capture.stop", "disabled", locales.CaptureIsNotRunning())
	if a.workbench.menuItems["capture.stop"].IsEnabled() {
		t.Fatal("native Stop enabled without a running capture")
	}
	actions := actionsInWindow(t, a, tt)
	rows := paletteCommandCandidates(actions, false, fuzzy.PrepareQuery(locales.StopCapture()), fuzzy.NewFuzzyScorerCache())
	if len(rows) == 0 || rows[0].action.id != "capture.stop" || rows[0].detail != locales.CaptureIsNotRunning() {
		t.Fatal("palette did not explain the disabled Stop command")
	}
	help := a.workbench.menuItems["app.shortcuts"]
	draft.unicodeHandle("body").Focus()
	step(tt)
	check("app.shortcuts", "text", "text-owned binding")
	check("request.save", "command", "")
	if !help.IsEnabled() || help.Accelerator != "" {
		t.Fatal("editor should suppress the native accelerator but keep the menu item")
	}
	tt.Key(ui.Cmd, ui.KeySlash)
	tt.Frame()
	if a.shortcutsOpen {
		t.Fatal("window stole the editor key")
	}
	help.Click(help, nil)
	step(tt)
	step(tt)
	if !a.shortcutsOpen || !tt.HasText(locales.KeyboardShortcutsHint()) {
		t.Fatal("explicit native click did not open the sheet")
	}
	if got := a.nativeMenuDecision(pick(actionsInWindow(t, a, tt), "request.new")); got.owner != "outside-content" {
		t.Fatalf("native New Request behind the sheet: %+v", got)
	}
	newRequest := a.workbench.menuItems["request.new"]
	if newRequest.IsEnabled() {
		t.Fatal("native New Request enabled behind the sheet")
	}
	newRequest.Click(newRequest, nil) // a pending callback must recheck focus
	step(tt)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if a.requestDocument != draft || !a.shortcutsOpen {
		t.Fatal("a command reached the draft behind the sheet")
	}
}

func TestShortcutDecisionOrder(t *testing.T) {
	key := shortcut{ui.Ctrl | ui.Alt | ui.Shift, ui.KeyL}
	calls := 0
	actions := []action{
		{id: "disabled", shortcut: key, reason: "unavailable"},
		{id: "shared", altShortcut: key, enabled: true, run: func() { calls++ }},
		{id: "shared", shortcut: key, enabled: true, run: func() { t.Fatal("ran later binding") }},
	}
	got, run := resolveShortcut(actions, key, true, "windows")
	if got != (shortcutDecision{id: "shared", alternate: true, owner: "text", reason: "Windows AltGr"}) || run != nil {
		t.Fatalf("AltGr decision = %+v", got)
	}
	got, run = resolveShortcut(actions, key, true, "linux")
	if got != (shortcutDecision{id: "shared", alternate: true, owner: "command"}) || run == nil || calls != 0 {
		t.Fatalf("alternate decision = %+v, calls=%d", got, calls)
	}
	run()
	if calls != 1 {
		t.Fatalf("alternate handler ran %d times", calls)
	}
	for _, missing := range []shortcut{{}, {key: ui.KeyL}} {
		if got, run := resolveShortcut(actions, missing, true, "linux"); got != (shortcutDecision{owner: "unbound"}) || run != nil {
			t.Fatalf("unexpected match: %+v", got)
		}
	}
}
