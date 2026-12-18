package app

import "github.com/egoist/mygo/ui"

// Plain-field bindings still need a publication boundary. Main and detached
// inspector windows share one workspace; unrelated windows never wake it.
type workspaceUpdates struct {
	revision   *ui.Signal[uint64]
	settle     func()
	publishing bool
	actions    []action
}

// Only the UI thread mounts windows and resolves their handlers. Capture
// the owner when making bindings: lazy memos can run in another window.
var windowUpdates = make(map[*ui.Context]*workspaceUpdates)

func (u *workspaceUpdates) mount() {
	c := ui.Current()
	if u.revision == nil {
		u.revision = ui.NewSignal(uint64(0))
	}
	windowUpdates[c] = u
	ui.OnCleanup(func() { delete(windowUpdates, c) })
}

func currentUpdates() *workspaceUpdates { return windowUpdates[ui.Current()] }

func changed() { currentUpdates().publish() }

func (u *workspaceUpdates) publish() {
	if u.publishing {
		return
	}
	u.publishing = true
	defer func() { u.publishing = false }()
	if u.settle != nil {
		u.settle()
	}
	u.actions = nil
	if u.revision != nil {
		u.revision.Set(u.revision.Peek() + 1)
	}
}

// act is a handler that changes the model: fn, then a tick.
func act(fn func()) func() {
	u := currentUpdates()
	return func() { fn(); u.publish() }
}

// act1 is act for handlers given a value, as OnChange and OnSubmit are.
func act1[T any](fn func(T)) func(T) {
	u := currentUpdates()
	return func(v T) { fn(v); u.publish() }
}

// see is a binding over the model: fn, run again on every tick.
func see[T any](fn func() T) func() T {
	revision := currentUpdates().revision
	return func() T { revision.Get(); return fn() }
}

// seeing is a memo over the model for a value a section's shape depends
// on: it reads the model on every tick but tells its readers only when
// the value changes, as ui.DynamicOn and ui.Show need.
func seeing[T comparable](fn func() T) *ui.Memo[T] {
	return ui.NewMemo(see(fn))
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
