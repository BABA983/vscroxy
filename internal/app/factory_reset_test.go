package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/locales"
)

// The data folder is marked for a reset only after the quit released the
// proxy and saved everything; a refused quit leaves it as it was, so the next
// ordinary launch does not reset by surprise.
func TestFactoryResetMarksTheDataFolderOnlyAfterTheQuitSucceeds(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"shutdown succeeded", nil},
		{"quit refused", errors.Join(lifecycle.ErrShutdownAborted, errors.New("authorization denied"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.dataDir = filepath.Join(t.TempDir(), "data")
			if err := os.MkdirAll(a.dataDir, 0o700); err != nil {
				t.Fatal(err)
			}
			a.relaunchAfterQuit, a.resetAfterQuit = true, true
			a.quitError = func(error) {}
			relaunches := 0
			a.relaunchApp = func() { relaunches++ }
			a.quitApp = func() { t.Fatal("a reset quit must relaunch, not just quit") }
			a.finishQuit(tc.err)
			moved, err := datadir.ApplyReset(a.dataDir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.err == nil {
				if relaunches != 1 || moved == "" {
					t.Fatalf("relaunches = %d, moved = %q; want one relaunch that resets", relaunches, moved)
				}
				return
			}
			if relaunches != 0 || moved != "" || a.resetAfterQuit {
				t.Fatalf("relaunches = %d, moved = %q, pending = %v; want nothing", relaunches, moved, a.resetAfterQuit)
			}
			if n := a.notices[len(a.notices)-1]; n.text != locales.FactoryResetCancelled() {
				t.Fatalf("notice = %q, want the cancellation", n.text)
			}
		})
	}
}
