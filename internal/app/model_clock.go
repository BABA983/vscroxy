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
	// lastWindow is the window last made, whose context a tick posted
	// from outside any window (a test's body) runs in.
	lastWindow atomic.Pointer[ui.Context]
)

// beforeTick is the app's work that must happen before the view sees a
// change: draining what workers queued, settling derived state. It took
// the first part of every frame in 0.11; now it runs once per tick. The
// app sets it once at startup; it must not call changed.
var beforeTick func()

// ticking keeps a beforeTick that changes the model from ticking again.
var ticking bool

// changed ticks the model's clock, after beforeTick. It runs on the UI
// thread with the window current: in a handler, in a Post or
// Window.Update. A test posts it (step).
func changed() {
	if ticking {
		return
	}
	ticking = true
	if beforeTick != nil {
		beforeTick()
	}
	ticking = false
	modelRev.Set(modelRev.Peek() + 1)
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

// sizeReader keeps the size reader of an element a field refers to. Each
// Element.Size call makes a new reader, zero until the next frame, so a
// binding that called it every run would never see a size and would leave
// the old reader behind on each tick.
type sizeReader struct {
	el   ui.Element
	size ui.Reader[ui.Size]
}

// of returns el's size reader, made again only when el is another element.
func (r *sizeReader) of(el ui.Element) ui.Reader[ui.Size] {
	if r.size == nil || r.el != el {
		r.el, r.size = el, el.Size()
	}
	return r.size
}

// paneWidth is a pane's measured width, or estimate until the pane has
// been laid out. A view keyed on it in steps then starts from the estimate
// and is made again only when the measured width lands in another step.
func paneWidth(size ui.Reader[ui.Size], estimate float32) (key func() int, now func() float32) {
	const step = 40
	width := func(w float32) float32 {
		if w <= 0 {
			return estimate
		}
		return w
	}
	return func() int { return int(width(size.Get().Width)) / step },
		func() float32 { return width(size.Peek().Width) }
}
