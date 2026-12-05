package app

import (
	"testing"

	"github.com/baba983/vscroxy/locales"
)

// TestRetentionNotifiesOnceAndOpensCaptureSettings covers the first trim in a
// run: one information notice with an action, and no repeat after the next
// trim.
func TestRetentionNotifiesOnceAndOpensCaptureSettings(t *testing.T) {
	a := workspaceApp()
	a.flowLimit = 1
	a.flows = append(a.flows, flow{id: 3, method: "GET", scheme: "https", host: "api.example.com", path: "/third", url: "https://api.example.com/third", status: 200})
	a.recount()
	a.trimFlows()
	if len(a.flows) != 1 {
		t.Fatalf("retention left %d flows, want 1", len(a.flows))
	}
	var notices []notice
	for _, n := range a.notices {
		if n.text == locales.RetentionTrimmedTitle() {
			notices = append(notices, n)
		}
	}
	if len(notices) != 1 || notices[0].action != locales.RetentionSettingsAction() {
		t.Fatalf("retention notices = %+v, want one with the Capture settings action", notices)
	}
	notices[0].run()
	if !a.settingsOpen || a.settingsTab != int(settingsCapture) {
		t.Fatalf("retention action opened settings=%v tab=%d, want Capture", a.settingsOpen, a.settingsTab)
	}

	a.flows = append(a.flows, flow{id: 4, method: "GET", scheme: "https", host: "api.example.com", path: "/fourth", url: "https://api.example.com/fourth", status: 200})
	a.recount()
	a.trimFlows()
	for _, n := range a.notices {
		if n.text == locales.RetentionTrimmedTitle() && n.id > notices[0].id {
			t.Fatal("retention notified again in the same run")
		}
	}
}
