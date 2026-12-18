package app

import (
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/egoist/mygo/ui"
)

type clockProbe struct {
	*async.FakeClock
	armed chan time.Duration
}

func (c *clockProbe) AfterFunc(d time.Duration, f func()) async.Timer {
	timer := c.FakeClock.AfterFunc(d, f)
	select {
	case c.armed <- d:
	default:
	}
	return timer
}

// TestTickActivityUsesAppClock drives the recording ticker with a fake clock: no
// wall clock passes before the callback runs and arms the next tick.
func TestTickActivityUsesAppClock(t *testing.T) {
	a := workspaceApp()
	clock := &clockProbe{FakeClock: async.NewFakeClock(), armed: make(chan time.Duration, 2)}
	a.clock = clock
	a.lastFlow.Store(clock.Now().Unix())
	a.tally.latest = time.Time{}
	tt := newTester(t, func() {
		currentUpdates().settle = a.settleWorkspace
		a.uiContext.Store(ui.Current())
		a.activityInline(false)
	}, 640, 80)
	tt.Frame()

	done := make(chan struct{})
	finished := make(chan struct{})
	go guarded(func() {
		defer close(finished)
		a.tickActivity(done)
	})

	for range int(activityStep / time.Second) {
		// The goroutine arms its first timer after it starts: advance only
		// once it has, or the fake clock has moved past the tick it waits
		// for.
		select {
		case d := <-clock.armed:
			if d != time.Second {
				t.Fatalf("tick interval = %v, want 1s", d)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the injected clock did not arm the ticker")
		}
		clock.Advance(time.Second)
		tt.Frame()
	}
	close(done)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("tickActivity did not stop")
	}
	if want := clock.Now().Add(activityStep).Local().Format("15:04:05"); !tt.HasText(want) {
		t.Fatalf("activity axis did not advance to %s: %q", want, tt.Texts())
	}
}
