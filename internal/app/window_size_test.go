package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// A short display fits the main window to its work area instead of opening
// the 1280x800 default below the screen, and never below the window minimum.
func TestMainWindowFitsTheWorkArea(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		width, height, workW, workH int
		wantW, wantH                int
	}{
		{"large display keeps the default", 1280, 800, 1920, 1080, 1280, 800},
		{"1366x768", 1280, 800, 1366, 768, 1280, 688},
		{"1280x720", 1280, 800, 1280, 720, 1200, 640},
		{"too small for the margin stops at the minimum", 1280, 800, 1024, 600, 960, 600},
		{"no work area keeps the default", 1280, 800, 0, 0, 1280, 800},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h := fitMainWindow(tc.width, tc.height, tc.workW, tc.workH)
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("fitMainWindow(%d, %d, %d, %d) = %dx%d, want %dx%d",
					tc.width, tc.height, tc.workW, tc.workH, w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

// At the height a 1280x720 screen gives the window, the HTTPS decryption
// dialog's footer stays inside the window.
func TestHTTPSDialogFooterFitsAShortWindow(t *testing.T) {
	_, height := fitMainWindow(1280, 800, 1280, 720)
	a := workspaceApp()
	a.sslOpen = true
	// A long list keeps its fixed height; it must not push the footer out.
	hosts := make([]string, 50)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("host%d.example.com", i)
	}
	a.sslHosts, a.sslExclude, a.sslUntrusted = strings.Join(hosts, "\n"), "", ""
	a.sslApps = nil
	tt := newTester(t, a.view, 1280, float32(height))
	setLocale(t, tt, "en-US")
	tt.Frame()
	var saves, cancels []ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleButton {
			continue
		}
		switch info.Name {
		case locales.Save():
			saves = append(saves, info)
		case locales.Cancel():
			cancels = append(cancels, info)
		}
	}
	if len(saves) == 0 || len(cancels) == 0 {
		t.Fatalf("the dialog has no Save/Cancel: saves %v, cancels %v", saves, cancels)
	}
	// The dialog's footer is the lowest Save and Cancel on screen.
	save, cancel := saves[0], cancels[0]
	for _, info := range saves {
		if info.Bounds.Y > save.Bounds.Y {
			save = info
		}
	}
	for _, info := range cancels {
		if info.Bounds.Y > cancel.Bounds.Y {
			cancel = info
		}
	}
	for _, info := range []ui.AccessInfo{save, cancel} {
		if info.Bounds.Y < 0 || info.Bounds.Y+info.Bounds.H > float32(height) {
			t.Errorf("%q at %v is outside the %d-point window", info.Name, info.Bounds, height)
		}
	}
}
