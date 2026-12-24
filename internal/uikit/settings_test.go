package uikit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The modified marker belongs to its own row: a card with one modified setting
// must not mark the settings around it.
func TestModifiedMarkerStaysInItsRow(t *testing.T) {
	changed := SettingsCardRowOptions{Modified: func() bool { return true }, ResetMenu: func(*ui.Menu) {}}
	tt := ui.NewTester(func() {
		SettingsCard("", func() {
			SettingsCardRow("Above", "", nil)
			SettingsCardRow("Changed row", "", nil, changed)
			SettingsCardBlock("Changed block", "", nil, changed)
			SettingsCardRow("Below", "", nil)
		})
	}, 400, 4*SettingsRowHeight+40)
	defer tt.Close()
	tt.Frame()
	img := tt.Image()
	// The marker is the only thing drawn between the card's edge and its text.
	marked := func(title string) bool {
		label, ok := tt.Find(title)
		if !ok {
			t.Fatalf("%q is missing; texts=%q", title, tt.Texts())
		}
		y := int(label.Y + label.H/2)
		return img.RGBAAt(2, y) != img.RGBAAt(8, y)
	}
	for title, want := range map[string]bool{"Above": false, "Changed row": true, "Changed block": true, "Below": false} {
		if got := marked(title); got != want {
			t.Errorf("%s: marked = %v, want %v", title, got, want)
		}
	}
}
