package uikit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A toast sits above the footer, not over the notification bell and the
// tools that stay reachable there.
func TestToastsSitAboveTheFooter(t *testing.T) {
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Spacer()
			ui.Row().Style(s.Height(HeightFooter)).Label("Footer")
		})
		ToastsAbove(0)
		c.AddToast(ui.Toast{ID: "copied", Title: "Copied as cURL"})
	}, 800, 600)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	toast, ok := tt.Find("Copied as cURL")
	if !ok {
		t.Fatalf("toast is not drawn: %q", tt.Texts())
	}
	footer, ok := tt.Find("Footer")
	if !ok {
		t.Fatalf("footer is not drawn: %q", tt.Texts())
	}
	if gap := footer.Y - (toast.Y + toast.H); gap < 8 {
		t.Fatalf("toast bottom %.0f is %.0f from the footer top %.0f, want a spacing token", toast.Y+toast.H, gap, footer.Y)
	}
}
