package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/locales"
)

// TestClearCapturedUndoAndDropsSpills covers the clear action taking the
// delete path: one Undo restores the unpinned rows, and the spill files stay
// until the undo element is dropped.
func TestClearCapturedUndoAndDropsSpills(t *testing.T) {
	a := workspaceApp()
	a.flows[0].pinned = true
	dir := t.TempDir()
	body := filepath.Join(dir, "response.bin")
	message := filepath.Join(dir, "message.bin")
	for _, path := range []string{body, message} {
		if err := os.WriteFile(path, []byte("kept body"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a.flows[1].resFile = body
	a.frames = map[int][]frame{2: {{file: message}}}
	a.recount()

	a.clearCaptured()
	if got := flowIDs(a); len(got) != 1 || got[0] != 1 {
		t.Fatalf("clear left flows %v, want the pinned flow 1", got)
	}
	if len(a.notices) == 0 || a.notices[len(a.notices)-1].action != locales.Undo() {
		t.Fatalf("clear notice = %+v, want an Undo action", a.notices)
	}
	if _, err := os.Stat(body); err != nil {
		t.Fatal("clear dropped the spill while Undo could still restore it")
	}
	a.undo()
	if got := flowIDs(a); len(got) != 2 {
		t.Fatalf("undo restored flows %v, want both", got)
	}
	if _, err := os.Stat(body); err != nil {
		t.Fatal("undo lost the restored spill")
	}
	a.redo()
	if got := flowIDs(a); len(got) != 1 {
		t.Fatalf("redo left flows %v, want the pinned flow only", got)
	}

	// Opening a session or quitting drops the capture undo; its files and
	// messages go with it.
	a.undoHistory().Clear(undoCaptureResource)
	for _, path := range []string{body, message} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("dropped undo left %s: %v", path, err)
		}
	}
	if _, ok := a.frames[2]; ok {
		t.Fatal("dropped undo left the flow's messages")
	}
}
