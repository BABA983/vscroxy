package app

import (
	"os"
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func queuedModal(open *ui.Signal[bool], title string) {
	uikit.Modal(open, title, func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(title)
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Done()).OnClick(func() { open.Set(false) })
			})
		})
	})
}

func TestAutoDialogsShowOneAtATimeInArrivalOrder(t *testing.T) {
	a := workspaceApp()
	first, second := ui.NewSignal(false), ui.NewSignal(false)
	candidates := func() []autoDialog {
		return []autoDialog{
			{id: "first", open: first.Get, draw: func() { queuedModal(first, "First queued dialog") }},
			{id: "second", open: second.Get, draw: func() { queuedModal(second, "Second queued dialog") }},
		}
	}
	tt := newTester(t, func() {
		queue := seeing(func() string { return a.dialogs.front(candidates()) })
		ui.DynamicOn(queue.Get, func(id string) {
			for _, d := range candidates() {
				if d.id == id {
					d.draw()
					return
				}
			}
		})
	}, 1000, 700)
	first.Set(true)
	a.dialogs.arrive("first")
	tt.Frame()
	if !tt.HasText("First queued dialog") || tt.HasText("Second queued dialog") {
		t.Fatalf("first frame texts = %v", tt.Texts())
	}
	second.Set(true)
	a.dialogs.arrive("second")
	tt.Frame()
	if !tt.HasText("First queued dialog") || tt.HasText("Second queued dialog") {
		t.Fatalf("second arrival texts = %v", tt.Texts())
	}
	// Answering the first dialog promotes the second without an idle frame.
	if err := tt.Click(locales.Done()); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("First queued dialog") || !tt.HasText("Second queued dialog") {
		t.Fatalf("after answer texts = %v", tt.Texts())
	}
}

func breakpointOverSocketApp() *app {
	a := workspaceApp()
	a.socket.open = true
	a.bp = &capture.Breakpoint{
		ID: 1, Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket",
		Direction: "out", MessageType: "text", Done: make(chan struct{}),
	}
	a.bpOpen, a.bpBody = true, "original"
	return a
}

// A breakpoint holds live traffic, so it must draw above a session dialog
// the reader opened earlier. view() draws the queue last for this reason.
func TestQueuedBreakpointDrawsAboveUserModal(t *testing.T) {
	a := breakpointOverSocketApp()
	tt := newTester(t, a.view, 1180, 760)
	tt.Frame()
	texts := tt.Texts()
	session := slices.Index(texts, locales.WebsocketSessionState(locales.NotConnected()))
	pause := slices.Index(texts, locales.BreakpointWebSocketPaused())
	if session < 0 || pause < 0 {
		t.Fatalf("both dialogs should be built: %v", texts)
	}
	if pause < session {
		t.Fatalf("the breakpoint drew below the session dialog: %v", texts)
	}
	if _, ok := tt.Find("Message payload"); !ok {
		t.Fatalf("the queued breakpoint is not actionable: %v", texts)
	}
}

// TestTitleDialogQueueScreenshots captures the breakpoint over the session
// dialog in both themes. Set VSCROXY_TITLE_DIALOG_SCREENSHOTS to a directory.
func TestTitleDialogQueueScreenshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_TITLE_DIALOG_SCREENSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_TITLE_DIALOG_SCREENSHOTS to an output directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		appearance := "light"
		if dark {
			appearance = "dark"
		}
		t.Run(appearance, func(t *testing.T) {
			a := breakpointOverSocketApp()
			tt := newTester(t, a.view, 1180, 760)
			tt.SetDark(dark)
			tt.SetScale(2)
			tt.Frame()
			texts := tt.Texts()
			session := slices.Index(texts, locales.WebsocketSessionState(locales.NotConnected()))
			pause := slices.Index(texts, locales.BreakpointWebSocketPaused())
			if session < 0 || pause < session {
				t.Fatalf("breakpoint did not draw over the session: %v", texts)
			}
			writeFeatureScreenshot(t, dir, "queue-above-user-"+appearance+".png", tt.Image())
		})
	}
}
