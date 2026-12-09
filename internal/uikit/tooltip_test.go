package uikit

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tooltip shortcuts are quiet joined text, not a row of Kbd caps.
func TestTooltipShortcutLabel(t *testing.T) {
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"⌘", "B"}, "⌘B"},
		{[]string{"Ctrl", "S"}, "Ctrl S"},
		{[]string{"⌘", "⇧", "Z"}, "⌘⇧Z"},
	} {
		if got := shortcutLabel(tc.keys); got != tc.want {
			t.Errorf("shortcutLabel(%v) = %q, want %q", tc.keys, got, tc.want)
		}
	}
}

// A card's key is one line in a fixed 72-point column: a long one ends in an
// ellipsis instead of wrapping into a column one character wide.
func TestHoverCardKeysNeverWrap(t *testing.T) {
	key := "A very long request name that is not a label at all"
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() {
			CardTip(ui.Text("anchor"), HoverCard{
				Title: "Saved request",
				Meta:  "Workspace/API",
				Rows: []HoverCardRow{
					{Key: key, Value: "https://api.example.com/v1/projects"},
					{Key: "URL", Value: "https://api.example.com/v1/projects/73"},
				},
			})
		})
	}, 600, 400)
	anchor, ok := tt.Find("anchor")
	if !ok {
		t.Fatal("no anchor")
	}
	tt.MoveTo(ui.Point{X: anchor.X + anchor.W/2, Y: anchor.Y + anchor.H/2})
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	box, ok := tt.Find(key)
	if !ok {
		t.Fatalf("the card did not show its long key: %v", tt.Texts())
	}
	if box.W != CardKeyWidth {
		t.Errorf("the key column is %v wide, want %d", box.W, CardKeyWidth)
	}
	if box.H > 18 {
		t.Errorf("the key wrapped into %v points, want one 16-point line", box.H)
	}
}

// A long URL in a tip gets places to wrap; a sentence keeps its words.
func TestTipBreaksALongURL(t *testing.T) {
	url := "https://example.com/" + strings.Repeat("segment", 12)
	broken := breakLong(url)
	if !strings.Contains(broken, "/\u200b") {
		t.Fatalf("a long URL did not break after its slash: %q", broken)
	}
	if strings.Contains(broken, "segmentseg\u200b") {
		t.Fatalf("a path with a slash still broke inside a word: %q", broken)
	}
	if got := breakLong("short"); got != "short" {
		t.Fatalf("short text changed to %q", got)
	}
}
