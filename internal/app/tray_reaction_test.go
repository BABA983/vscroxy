package app

import (
	"github.com/egoist/mygo/ui"
	"math"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/traycat"
)

func newTrayReaction() *trayReaction {
	r := &trayReaction{}
	r.init()
	r.rand = func() float64 { return 0 } // the next steady flick in 3 seconds
	return r
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestTrafficStartFlicksThreeTimes(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, true)
	r.traffic(10, 1)
	r.advance(10)
	if len(r.impulses) != 3 {
		t.Fatalf("impulses = %+v, want three flicks", r.impulses)
	}
	want := []struct {
		at  float64
		amp float64
	}{{10, -.4}, {10.55, .34}, {11.1, -.4}} // alternating sides, as flick() does
	for i, w := range want {
		if !near(r.impulses[i].at, w.at) || !near(r.impulses[i].amp, w.amp) {
			t.Fatalf("impulse %d = %+v, want at %v amp %v", i, r.impulses[i], w.at, w.amp)
		}
	}
	if !r.deciding {
		t.Fatal("a first flow must wait for a second before the start is called traffic")
	}
	if r.pupil == 0 || r.target <= 0 {
		t.Fatalf("pupils did not open: pupil %v target %v", r.pupil, r.target)
	}
}

func TestSteadyTrafficDoesNotRestartTheStart(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, true)
	r.traffic(10, 1)
	r.advance(10)
	r.traffic(10.2, 1) // the second flow confirms traffic
	if !r.sustained || r.deciding {
		t.Fatalf("second flow: sustained %v deciding %v, want traffic", r.sustained, r.deciding)
	}
	for _, at := range []float64{10.2, 10.4, 10.8} {
		r.traffic(at, 1)
		r.advance(at)
	}
	if len(r.impulses) != 3 {
		t.Fatalf("impulses = %+v, want only the start's three", r.impulses)
	}
	for _, p := range r.impulses {
		if p.at > 11.1 {
			t.Fatalf("steady traffic added a start flick at %v", p.at)
		}
	}
	if r.nextFlick < 13 || r.nextFlick > 17 {
		t.Fatalf("next steady flick = %v, want 3 to 7 seconds after the start", r.nextFlick)
	}
}

func TestSteadyTrafficFlicksEveryThreeToSevenSeconds(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, true)
	r.traffic(10, 1)
	r.traffic(10.2, 1)
	for at := 10.5; at <= 13; at += .5 {
		r.traffic(at, 1)
		r.advance(at)
	}
	r.advance(13)
	var flicks []trayImpulse
	for _, p := range r.impulses {
		if near(p.at, 13) {
			flicks = append(flicks, p)
		}
	}
	if len(flicks) != 1 || !near(math.Abs(flicks[0].amp), .36) {
		t.Fatalf("steady flick = %+v, want one at 13 with amp .36", flicks)
	}
	if r.nextFlick != 16 {
		t.Fatalf("next flick = %v, want 3 seconds later", r.nextFlick)
	}
}

func TestSingleRequestAfterIdle(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, true)
	r.traffic(10, 1)
	r.advance(10)
	// Tick at the icon's rate: the decision at half a second comes before
	// the second flick at 0.55.
	for at := 10.0 + 1.0/12; at <= 10.6; at += 1.0 / 12 {
		r.advance(at)
	}
	if len(r.impulses) != 1 || !near(r.impulses[0].at, 10) {
		t.Fatalf("impulses = %+v, want the first flick only", r.impulses)
	}
	if !near(r.hold, .5) {
		t.Fatalf("hold = %v, want half-open pupils", r.hold)
	}
	if !math.IsInf(r.nextFlick, 1) {
		t.Fatalf("next flick = %v, want none after a single request", r.nextFlick)
	}
	// The wait is one second, then the pupils narrow over about three.
	for at := 11.0; at <= 17; at += 1.0 / 12 {
		r.advance(at)
	}
	if r.target != 0 {
		t.Fatalf("target = %v after the last flow, want closed pupils", r.target)
	}
	if r.pupil != 0 || r.busy(17) {
		t.Fatalf("pupil = %v busy = %v, want a still cat", r.pupil, r.busy(17))
	}
}

func TestBreakpointPouncesHoldsAndReturns(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, true)
	r.traffic(1, 1)
	r.setMode(trayRecording, 1, 5, true)
	if r.mode != trayBreakpoint {
		t.Fatalf("mode = %v, want the breakpoint", r.mode)
	}
	if len(r.impulses) != 3 {
		t.Fatalf("impulses = %+v, want the pounce's three flick", r.impulses)
	}
	if f := r.frame(5); f.Body != traycat.BodyPose(0) {
		t.Fatalf("body = %v at the pause, want the crouch", f.Body)
	}
	r.advance(6.6)
	if f := r.frame(6.6); f.Body != traycat.BodyPose(9) {
		t.Fatalf("body = %v after a second, want the hold", f.Body)
	}
	if at, ok := r.nextEvent(6.6); !ok || !near(at, 7.5) {
		t.Fatalf("next event = %v %v, want the hold flick at 7.5", at, ok)
	}
	r.setMode(trayRecording, 0, 8, true)
	if r.mode != trayRecording || r.bpAt != 0 || len(r.impulses) != 0 {
		t.Fatalf("after the last breakpoint: mode %v bpAt %v impulses %+v", r.mode, r.bpAt, r.impulses)
	}
}

func TestBreakpointHoldsWithFlicks(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayBreakpoint, 1, 0, true)
	r.advance(2.5)
	var held []trayImpulse
	for _, p := range r.impulses {
		if near(p.at, 2.5) {
			held = append(held, p)
		}
	}
	if len(held) != 1 || !near(math.Abs(held[0].amp), .2) {
		t.Fatalf("held flick = %+v, want one at 2.5 with amp .2", held)
	}
}

func TestStoppedAndPausedAreStill(t *testing.T) {
	for _, mode := range []trayMode{trayStopped, trayPaused} {
		r := newTrayReaction()
		r.setMode(mode, 0, 0, true)
		r.traffic(1, 5) // traffic is ignored while paused
		r.advance(1)
		if r.busy(1) {
			t.Fatalf("mode %v is busy", mode)
		}
		if r.pupil != 0 {
			t.Fatalf("mode %v pupil = %v, want 0", mode, r.pupil)
		}
	}
}

// TestClosedBreakpointEndsTheCatchWithoutAFrame catches the menu bar's hold
// outliving its pause. A timeout or a decision from another client closes
// Done; the queue only drops such an entry when a frame drains it, which a
// hidden window never does. The count the reaction sees must already skip it.
func TestClosedBreakpointEndsTheCatchWithoutAFrame(t *testing.T) {
	done := make(chan struct{})
	a := &app{chosen: ui.NewSet[int](), bps: []capture.Breakpoint{{ID: 1, Done: done}}}
	r := newTrayReaction()
	r.setMode(trayRecording, a.pendingBreakpoints(), 0, true)
	if r.mode != trayBreakpoint {
		t.Fatalf("mode = %v with a queued pause, want breakpoint", r.mode)
	}
	close(done)
	// This is the Done watcher's update, with no frame drain in between.
	r.setMode(trayRecording, a.pendingBreakpoints(), .1, true)
	if r.mode != trayRecording || r.frame(.2).Body != [3]float64{} {
		t.Fatalf("mode %v body %v after Done closed, want recording without the pose", r.mode, r.frame(.2).Body)
	}
	// The one on screen is counted by the same rule.
	current := make(chan struct{})
	a.bp = &capture.Breakpoint{ID: 2, Done: current}
	if got := a.pendingBreakpoints(); got != 1 {
		t.Fatalf("pending with an open on-screen pause = %d, want 1", got)
	}
	close(current)
	if got := a.pendingBreakpoints(); got != 0 {
		t.Fatalf("pending after the on-screen pause ended = %d, want 0", got)
	}
}

func TestReduceMotionJumpsToTheTarget(t *testing.T) {
	r := newTrayReaction()
	r.setMode(trayRecording, 0, 0, false)
	r.traffic(1, 1)
	r.advance(1)
	if len(r.impulses) != 0 {
		t.Fatalf("reduce motion added flicks: %+v", r.impulses)
	}
	if r.pupil != r.target || r.busy(1) {
		t.Fatalf("reduce motion pupil %v target %v busy %v, want an instant still", r.pupil, r.target, r.busy(1))
	}
	r.setMode(trayRecording, 1, 2, false)
	if f := r.frame(2); f.Body != traycat.BodyPose(9) {
		t.Fatalf("reduce motion body = %v, want the held pose", f.Body)
	}
	if r.busy(2) {
		t.Fatal("reduce motion is busy")
	}
}
