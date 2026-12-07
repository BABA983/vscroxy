package app

// The app's model is plain fields on app, written by handlers and by
// workers through invalidate. MyGo 1.0 runs a view once and updates only
// what follows signals, so the model has one clock, modelRev: whatever
// changes the model ticks it, and every binding that shows the model reads
// it first. A binding runs again on each tick and updates its element only
// when what it returns changed; a part of the view whose shape follows the
// model (a page, a list, a section shown or not) is a ui.DynamicOn or
// ui.Show keyed on the value it depends on, so it is made anew only when
// that value changes, not on every tick. Parts that change often can move
// to signals of their own later without the rest of the view noticing.

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

var (
	modelRev = ui.NewSignal(uint64(0))
	// modelTickPosted coalesces the ticks workers ask for into one.
	modelTickPosted atomic.Bool
)

// beforeTick is the app's work that must happen before the view sees a
// change: draining what workers queued, settling derived state. It took
// the first part of every frame in 0.11; now it runs once per tick. The
// app sets it once at startup; it must not call changed.
var beforeTick func()

// ticking keeps a beforeTick that changes the model from ticking again.
var ticking bool

// tickRequest carries changed() to the window that shows the model, whose
// Watch runs the tick with that window current: beforeTick's work may ask
// for ui.Current wherever changed was called from, a test's body included.
// tickWindow is the window whose Watch answers; before one is made, as in
// a test with no Tester, changed ticks in place.
var (
	tickRequest = ui.NewSignal(uint64(0))
	tickWindow  *ui.Context
)

// changed ticks the model's clock, after beforeTick. It runs on the UI
// thread: in a handler, in a Post or Window.Update, or in a test.
func changed() {
	if ticking {
		return
	}
	if tickWindow != nil {
		tickRequest.Set(tickRequest.Peek() + 1)
		return
	}
	tick()
}

func tick() {
	ticking = true
	if beforeTick != nil {
		beforeTick()
	}
	ticking = false
	modelRev.Set(modelRev.Peek() + 1)
}

// watchTicks makes the window being made the one that runs the ticks.
func watchTicks() {
	c := ui.Current()
	tickWindow = c
	mounted := false
	ui.Watch(tickRequest.Get, func(_, _ uint64) {
		if !mounted {
			mounted = true
			return
		}
		if tickWindow == c {
			tick()
		}
	})
}

// act is a handler that changes the model: fn, then a tick.
func act(fn func()) func() { return func() { fn(); changed() } }

// act1 is act for handlers given a value, as OnChange and OnSubmit are.
func act1[T any](fn func(T)) func(T) { return func(v T) { fn(v); changed() } }

// see is a binding over the model: fn, run again on every tick.
func see[T any](fn func() T) func() T {
	return func() T { modelRev.Get(); return fn() }
}

// seeing is a memo over the model for a value a section's shape depends
// on: it reads the model on every tick but tells its readers only when
// the value changes, as ui.DynamicOn and ui.Show need.
func seeing[T comparable](fn func() T) *ui.Memo[T] {
	return ui.NewMemo(func() T { modelRev.Get(); return fn() })
}

// bound is an input's signal over a field of the model, kept in step both
// ways: it takes the field's value as the model ticks, and writes what the
// user enters back into the field, ticking the model. Make it in the view
// or component that shows the input; it lasts as long as that does.
func bound[T comparable](p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Watch(see(func() T { return *p }), func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if *p != v {
			*p = v
			changed()
		}
	})
	return sig
}

// shared is bound for a field that lives as long as the app, made once and
// kept in *sig: the signal is the field's only writer from then on, and a
// change to it writes the field and ticks the model.
func shared[T comparable](p *T, sig **ui.Signal[T]) *ui.Signal[T] {
	if *sig == nil {
		s := ui.NewSignal(*p)
		*sig = s
		ui.Watch(s.Get, func(v, _ T) {
			if *p != v {
				*p = v
				changed()
			}
		})
	}
	return *sig
}
