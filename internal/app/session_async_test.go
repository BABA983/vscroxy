package app

import (
	"context"
	"testing"
)

// TestSessionSaveAndHARBuildOffTheUIThread keeps the spill-file reads out of
// the frame: the conversion finishes on the worker, and only the queued UI
// step applies it.
func TestSessionSaveAndHARBuildOffTheUIThread(t *testing.T) {
	a := workspaceApp()
	var queued []func()
	a.quitOnMain = func(fn func()) { queued = append(queued, fn) }

	sessionRun := a.saveSession()
	if len(a.sessions.items) != 0 {
		t.Fatal("save session applied before its worker finished")
	}
	<-sessionRun.done
	for _, fn := range queued {
		fn()
	}
	if len(a.sessions.items) != 1 {
		t.Fatalf("save session made %d items, want 1", len(a.sessions.items))
	}

	queued = nil
	harRun := a.exportHAR()
	if a.exportUI.open {
		t.Fatal("HAR review opened before its worker finished")
	}
	<-harRun.done
	for _, fn := range queued {
		fn()
	}
	if !a.exportUI.open {
		t.Fatal("HAR review did not open after the worker finished")
	}
}

func TestSessionAndHARBuildHonorCancellation(t *testing.T) {
	flows, frames := workspaceApp().snapshot()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sessionFromContext(ctx, flows, frames); err == nil {
		t.Fatal("cancelled session build succeeded")
	}
	if _, err := harFromFlowsContext(ctx, flows); err == nil {
		t.Fatal("cancelled HAR build succeeded")
	}
}
