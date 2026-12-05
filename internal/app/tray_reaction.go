package app

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/baba983/vscroxy/internal/traycat"
)

// trayMode is what the cat is doing: asleep with capture stopped, watching
// with recording paused, reacting to traffic, or holding a paused request.
type trayMode int

const (
	trayStopped trayMode = iota
	trayPaused
	trayRecording
	trayBreakpoint
)

const (
	trayIdleGap    = 2.0 // seconds without a flow before traffic counts as starting
	trayDecide     = 0.5 // seconds a start waits for a second flow to call it traffic
	trayRelax      = 1.0 // seconds the pupils hold after the last flow
	trayFlickEvery = 3.0 // steady traffic flicks every 3 to 7 seconds
	trayHoldEvery  = 2.5 // the breakpoint's held pose flicks this often
	trayImpulseLen = 2.0 // seconds an impulse is drawn; the prototype's filter
)

// trayReaction is the menu bar cat's state machine, ported from the approved
// prototype (tray-tail.html). It owns no timer: callers pass the time and ask
// busy or nextEvent. Times are seconds since the tray was installed.
type trayReaction struct {
	mode    trayMode
	animate bool

	pupil  float64
	target float64
	// hold is the pupil target that waits for relaxAt: the rate when traffic
	// last arrived, or the half-open pupils of a single request.
	hold float64
	// flows are the arrivals in the last second, so the rate is the
	// prototype's requests per second.
	flows    []float64
	rate     float64
	lastFlow float64
	haveFlow bool

	impulses []trayImpulse
	side     float64 // flicks alternate sides; the prototype starts at 1

	nextFlick float64
	relaxAt   float64

	deciding  bool
	decideAt  float64
	sustained bool

	bpAt     float64
	nextHold float64

	// rand draws steady traffic's 3 to 7 seconds; tests set it.
	rand func() float64
}

// trayImpulse is one flick, with the time it starts.
type trayImpulse struct {
	at      float64
	amp     float64
	weights [9]float64
}

func (r *trayReaction) init() {
	r.side = 1
	r.nextFlick = math.Inf(1)
	r.nextHold = math.Inf(1)
	if r.rand == nil {
		r.rand = rand.Float64
	}
}

// setMode applies the app's state. A pending breakpoint takes over at 0 to
// more than 0, holds while any remain, and gives way to base when none do.
// Calling it with the state it already has changes nothing.
func (r *trayReaction) setMode(base trayMode, pending int, now float64, animate bool) {
	r.animate = animate
	switch {
	case pending > 0:
		if r.mode == trayBreakpoint {
			return
		}
		r.mode = trayBreakpoint
		r.bpAt = now
		r.nextHold = now + trayHoldEvery
		r.impulses = nil
		r.deciding = false
		r.nextFlick = math.Inf(1)
		r.relaxAt = 0
		if animate {
			r.flick(now, .24, traycat.TipWeights)
			r.flick(now+.2, .24, traycat.TipWeights)
			r.flick(now+.8, .16, traycat.AllWeights)
		}
	case r.mode == trayBreakpoint:
		r.leaveBreakpoint(base, now)
	case base != r.mode:
		r.enter(base, now)
	}
}

// leaveBreakpoint returns to the app's mode when the last paused request is
// answered; it does not celebrate traffic that was already flowing.
func (r *trayReaction) leaveBreakpoint(base trayMode, now float64) {
	r.bpAt = 0
	r.nextHold = math.Inf(1)
	r.impulses = nil
	r.mode = base
	r.deciding = false
	r.relaxAt = 0
	switch base {
	case trayStopped, trayPaused:
		r.hold, r.target = 0, 0
	case trayRecording:
		r.hold = r.rateTarget()
	}
}

// enter changes the app's mode: the cat sleeps when capture stops, watches
// when recording pauses, and reacts when recording resumes during traffic.
func (r *trayReaction) enter(mode trayMode, now float64) {
	r.mode = mode
	r.impulses = nil
	r.deciding = false
	r.nextFlick = math.Inf(1)
	r.relaxAt = 0
	switch mode {
	case trayStopped, trayPaused:
		r.hold, r.target = 0, 0
	case trayRecording:
		if r.haveFlow && now-r.lastFlow < trayIdleGap {
			r.start(now)
		} else {
			r.hold, r.target = 0, 0
		}
	}
}

// start is the prototype's trafficStarted: three alternating flicks at 0,
// 0.55 and 1.1 seconds, and a steady flick every 3 to 7 seconds after. The
// pupils widen to the rate; a start that no second flow follows becomes the
// single-request reaction in advance.
func (r *trayReaction) start(now float64) {
	r.hold = r.rateTarget()
	r.deciding, r.decideAt, r.sustained = true, now+trayDecide, false
	r.nextFlick = now + trayFlickEvery + r.rand()*4
	if r.animate {
		r.flick(now, .4, traycat.TipWeights)
		r.flick(now+.55, .34, traycat.TipWeights)
		r.flick(now+1.1, .4, traycat.TipWeights)
	}
}

// traffic records new flows: traffic starts after about two seconds without
// any, widens the pupils to the rate while it continues, and arms the relax
// deadline. Flows while paused, stopped or holding a breakpoint are ignored.
func (r *trayReaction) traffic(now float64, count int) {
	if r.mode != trayRecording || count <= 0 {
		return
	}
	for i := 0; i < count; i++ {
		r.flows = append(r.flows, now)
	}
	r.prune(now)
	r.rate = float64(len(r.flows))
	idle := !r.haveFlow || now-r.lastFlow >= trayIdleGap
	r.lastFlow, r.haveFlow = now, true
	r.relaxAt = now + trayRelax
	if idle {
		r.start(now)
		return
	}
	if r.deciding {
		// A second flow confirms traffic: the three flicks stand.
		r.sustained, r.deciding = true, false
	}
	r.hold = r.rateTarget()
}

// advance moves the pupils, decides a lone request, and adds the steady and
// held flicks that are due.
func (r *trayReaction) advance(now float64) {
	r.prune(now)
	r.rate = float64(len(r.flows))
	if r.deciding && now >= r.decideAt {
		r.deciding = false
		if !r.sustained {
			// One request after idle: only the first flick, half-open
			// pupils, then the same wait and narrowing as any last flow.
			r.impulses = slices.DeleteFunc(r.impulses, func(p trayImpulse) bool { return p.at > now })
			r.nextFlick = math.Inf(1)
			r.hold = .5
		}
	}
	if r.mode == trayRecording && !r.deciding && !math.IsInf(r.nextFlick, 1) && now >= r.nextFlick && now < r.relaxAt {
		if r.animate {
			r.flick(now, .36, traycat.TipWeights)
		}
		r.nextFlick = now + trayFlickEvery + r.rand()*4
	}
	if r.mode == trayBreakpoint && now >= r.nextHold {
		if r.animate {
			r.flick(now, .2, traycat.TipWeights)
		}
		r.nextHold = now + trayHoldEvery
	}
	if r.mode == trayRecording && r.haveFlow && now >= r.relaxAt {
		r.nextFlick = math.Inf(1)
		r.hold = 0
	}
	switch {
	case r.mode == trayBreakpoint:
		r.target = 1
	case r.mode != trayRecording:
		r.target = 0
	case r.deciding:
		r.target = r.hold
	case r.haveFlow && now < r.relaxAt:
		r.target = r.hold
	default:
		r.target = r.rateTarget()
	}
	if r.animate {
		if r.target > r.pupil {
			r.pupil = math.Min(r.target, r.pupil+.34)
		} else {
			r.pupil = math.Max(r.target, r.pupil-.025)
		}
	} else {
		r.pupil = r.target
	}
	if len(r.impulses) > 0 {
		r.impulses = slices.DeleteFunc(r.impulses, func(p trayImpulse) bool { return now-p.at >= trayImpulseLen })
	}
}

// rateTarget is the prototype's pupil size for a rate: a half-open slit at a
// request per second, widest at 40.
func (r *trayReaction) rateTarget() float64 {
	if r.rate <= 0 {
		return 0
	}
	return .55 + math.Min(r.rate, 40)/40*.45
}

// busy reports whether an animation is playing or the pupils are changing, so
// the icon needs frames right now. A still image is not busy.
func (r *trayReaction) busy(now float64) bool {
	if math.Abs(r.pupil-r.target) > 1e-9 {
		return true
	}
	for _, p := range r.impulses {
		if now-p.at < trayImpulseLen {
			return true
		}
	}
	return r.animate && r.mode == trayBreakpoint && now-r.bpAt < 1
}

// nextEvent is when the state machine must wake from a still image: the
// single-request decision, a steady flick, the end of the relax wait, or the
// held breakpoint's flick.
func (r *trayReaction) nextEvent(now float64) (float64, bool) {
	at := math.Inf(1)
	if r.deciding && r.decideAt > now {
		at = math.Min(at, r.decideAt)
	}
	if r.mode == trayRecording {
		if !math.IsInf(r.nextFlick, 1) && r.nextFlick > now {
			at = math.Min(at, r.nextFlick)
		}
		if r.haveFlow && r.relaxAt > now {
			at = math.Min(at, r.relaxAt)
		}
	}
	if r.mode == trayBreakpoint && r.nextHold > now {
		at = math.Min(at, r.nextHold)
	}
	if math.IsInf(at, 1) {
		return 0, false
	}
	return at, true
}

// frame is what to draw now: the tail's impulses, the breakpoint's body pose,
// the pupils and the sleeping eyes. The pupils are drawn in the prototype's
// six steps.
func (r *trayReaction) frame(now float64) traycat.Frame {
	f := traycat.Frame{T: now, Dilation: math.Round(r.pupil*5) / 5, Closed: r.mode == trayStopped}
	if r.mode == trayBreakpoint {
		if r.animate {
			f.Body = traycat.BodyPose(now - r.bpAt)
		} else {
			f.Body = traycat.BodyPose(9)
		}
	}
	for _, p := range r.impulses {
		if now-p.at < trayImpulseLen {
			f.Impulses = append(f.Impulses, traycat.Impulse{At: p.at, Amp: p.amp, Weights: p.weights})
		}
	}
	return f
}

// flick starts one, alternating sides as the prototype does.
func (r *trayReaction) flick(at, amp float64, weights [9]float64) {
	r.side = -r.side
	r.impulses = append(r.impulses, trayImpulse{at: at, amp: amp * r.side, weights: weights})
}

// prune drops flow times older than the rate window.
func (r *trayReaction) prune(now float64) {
	if len(r.flows) == 0 {
		return
	}
	r.flows = slices.DeleteFunc(r.flows, func(t float64) bool { return now-t >= 1 })
}
