package app

import (
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// rowNames are rows that draw their name and a detail beside it, which
// misnamedButtons cannot tell from a name over another text.
var rowNames = map[string]bool{
	"Admin events": true, "Binary events": true, "Denied namespace": true, "List projects": true,
	"Previous recently used request": true, "Send request": true,
}

// TestButtonsSayWhatTheyShow checks every button of every scene: the name a
// screen reader speaks has to hold what the button shows. A name that follows
// the state over a text that does not leaves the reader pressing "Disconnect"
// on a session that is closed.
func TestButtonsSayWhatTheyShow(t *testing.T) {
	snapshotUTC(t)
	for _, state := range snapshotStates(t) {
		t.Run(state.name, func(t *testing.T) {
			tt := snapshotTester(t, state, false, 1280, 800, "right")
			for name, shown := range misnamedButtons(tt) {
				t.Errorf("a button shows %q but is named %q", shown, name)
			}
		})
	}
}

// misnamedButtons maps the names of tt's buttons to what each shows, where
// neither the name nor the value holds any of it. Texts lists an element's label
// before the texts in it, but a label that is all an element shows only once, so
// what follows a name can be a count or a shortcut beside it.
func misnamedButtons(tt *ui.Tester) map[string]string {
	texts := tt.Texts()
	misnamed := map[string]string{}
	for _, a := range tt.AccessAll() {
		if a.Role != ui.RoleButton || a.Name == "" || rowNames[a.Name] || a.Bounds.H == 0 {
			continue
		}
		for i, label := range texts {
			if label != a.Name {
				continue
			}
			held, shown := false, ""
			for j, text := range texts[i+1:] {
				box, ok := tt.Find(text)
				if b := a.Bounds; !ok || box.X < b.X || box.Y < b.Y || box.X+box.W > b.X+b.W || box.Y+box.H > b.Y+b.H {
					break
				}
				held = held || strings.Contains(spoken(a.Name), spoken(text)) || strings.Contains(spoken(a.Value), spoken(text))
				// A label inside that repeats the name, as a tab's own close button.
				held = held || strings.Contains(text, a.Name)
				if shown == "" && !isShortcut(texts[i+j], text) && strings.IndexFunc(text, unicode.IsLetter) == 0 {
					shown = text
				}
			}
			if !held && shown != "" {
				misnamed[a.Name] = shown
			}
		}
	}
	return misnamed
}

// isShortcut reports whether text is a shortcut hint. On a Mac a keycap draws
// its modifiers as a text of their own, before the key.
func isShortcut(before, text string) bool {
	return strings.HasPrefix(text, "Ctrl") || strings.HasPrefix(text, "Cmd+") ||
		before != "" && strings.Trim(before, "⌘⇧⌥⌃") == ""
}

func spoken(text string) string { return strings.ToLower(strings.TrimSuffix(text, "…")) }
