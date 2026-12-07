package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The SSE dialog names itself once: the state is a pill beside the title,
// not part of the title. A live session offers Reconnect and Stop, never a
// disabled Connect, and copying an event's ID is an icon on its meta line.
func TestSSESessionTitleStateAndActions(t *testing.T) {
	a := workspaceApp()
	a.sse.open = true
	a.sse.session = &sseSession{state: "Connected"}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("SSE session") || !tt.HasText("Connected") {
		t.Fatalf("title or state missing: %v", tt.Texts())
	}
	if tt.HasText("SSE session · Connected") {
		t.Fatalf("the state is still part of the title: %v", tt.Texts())
	}
	if _, ok := tt.Find("Connect SSE"); ok {
		t.Fatalf("a connected session still offers Connect SSE: %v", tt.Texts())
	}
	for _, label := range []string{"Reconnect", "Stop SSE"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("a connected session does not offer %q: %v", label, tt.Texts())
		}
	}
}

// The SSE dialog keeps its actions inside the window at the two sizes the
// protocol's panes are checked at. A wider panel or an unwrapped intro used to
// push Reconnect and Stop past the right edge.
func TestSSEDialogActionsStayInsideTheWindow(t *testing.T) {
	for _, size := range [][2]int{{1280, 800}, {1024, 700}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			a := workspaceApp()
			a.sse.open = true
			a.sse.url = "https://api.example.com/events"
			a.sse.session = &sseSession{state: "Connected"}
			tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
			tt.Frame()
			tt.Frame()
			for _, label := range []string{"Reconnect", "Stop SSE", "Copy shown SSE data", "Stop & close"} {
				rect, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%q is not in the dialog: %v", label, tt.Texts())
				}
				if rect.X < 0 || rect.X+rect.W > float32(size[0]) || rect.Y < 0 || rect.Y+rect.H > float32(size[1]) {
					t.Fatalf("%q at %v is outside the %dx%d window", label, rect, size[0], size[1])
				}
			}
		})
	}
}
