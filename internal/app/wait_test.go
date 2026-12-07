package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// watchApp installs the app's test signal. Construction starts workers before
// a test can run, so the signal is published atomically and may be installed
// while they are already running.
func watchApp(a *app) {
	if a.changed.Load() == nil {
		a.changed.CompareAndSwap(nil, &appSignal{ch: make(chan struct{}, 1)})
	}
}

// awaitChan waits for a value the worker actually sends. The timer is only a
// safety net for a worker that never replies.
func awaitChan[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case v := <-ch:
		return v
	case <-timer.C:
		t.Fatal(what)
		var zero T
		return zero
	}
}

// waitSignal waits for a signal from a worker, rechecking a condition on each
// one. An optional done channel also wakes the wait when a session ends.
func waitSignal(t *testing.T, changed, done <-chan struct{}, check func() bool, what func() string) {
	t.Helper()
	if changed == nil {
		if check() {
			return
		}
		t.Fatal("the worker has no change signal")
	}
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		if check() {
			return
		}
		select {
		case <-changed:
		case <-done:
		case <-timer.C:
			t.Fatal(what())
		}
	}
}

// waitAppSignal rechecks a condition only when the app signals a state change.
// settle draws the frame that moves worker results into the state done() reads.
// The timer guards against a worker that never signals; it is not the wait.
func waitAppSignal(t *testing.T, a *app, done func() bool, settle func(), what func() string) {
	t.Helper()
	watchApp(a)
	changed := a.changeSignal()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for !done() {
		select {
		case <-changed:
			if settle != nil {
				settle()
			}
		case <-timer.C:
			t.Fatal(what())
		}
	}
}

// actionsInWindow reads the app's command list from the window's queue. Building
// the list reads the window's own state (ui.Current), which exists only while
// a view, handler, effect or posted function runs, so a test asks from there
// rather than between frames.
func actionsInWindow(t *testing.T, a *app, tt *ui.Tester) []action {
	t.Helper()
	c := a.uiContext.Load()
	if c == nil {
		t.Fatal("the app has no window context")
	}
	var list []action
	c.Post(func() { list = a.actions() })
	tt.Frame()
	return list
}
