package datadir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// resetMarker in the data root asks the next launch to start from an empty
// root. The app writes it only after its shutdown released the system proxy
// and saved everything, so a quit that was cancelled never leaves it behind.
const resetMarker = "factory-reset"

var (
	resetMu    sync.Mutex
	movedAside string
)

// RequestReset asks the next launch on root to start as a fresh install.
func RequestReset(root string) error {
	return os.WriteFile(filepath.Join(root, resetMarker), nil, 0o600)
}

// ApplyReset moves root aside when a reset was requested, before anything
// opens a file in it, and returns where it went; "" means no reset was asked
// for. Nothing is deleted: the old folder sits beside the new one, so moving
// it back undoes the reset. The instance that asked may still be exiting and,
// on Windows, holding files open, so the move is retried for a few seconds.
func ApplyReset(root string) (string, error) {
	if _, err := os.Stat(filepath.Join(root, resetMarker)); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	aside := root + ".before-reset-" + time.Now().Format("20060102-150405")
	var err error
	for range 50 {
		if err = os.Rename(root, aside); err == nil {
			// Moved back by hand, the folder must not reset again.
			_ = os.Remove(filepath.Join(aside, resetMarker))
			resetMu.Lock()
			movedAside = aside
			resetMu.Unlock()
			return aside, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", err
}

// MovedAside is where ApplyReset moved the data root in this process, or ""
// when this launch did not reset.
func MovedAside() string {
	resetMu.Lock()
	defer resetMu.Unlock()
	return movedAside
}
