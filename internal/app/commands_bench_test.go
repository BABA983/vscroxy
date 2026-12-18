package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func BenchmarkPaletteShortcut(b *testing.B) {
	a := workspaceApp()
	key := shortcut{ui.Cmd, ui.KeyK}
	b.ReportAllocs()
	for b.Loop() {
		_ = a.shortcutActions(key)
	}
}

// BenchmarkActionsInFrame measures the command work one UI frame asks for:
// the palette, the native menu state, buttons and the shortcut dispatcher all
// need the active commands.
func BenchmarkActionsInFrame(b *testing.B) {
	a := workspaceApp()
	all := []string{"request.send", "request.save", "capture.stop", "capture.start", "app.palette"}
	for b.Loop() {
		a.updates.publish()
		_ = a.pickActions(all...)
		for _, x := range a.actions() {
			if x.enabled && x.shortcut.key != 0 {
				_ = x.shortcut.accelerator()
			}
		}
		_ = a.actions()
	}
}
