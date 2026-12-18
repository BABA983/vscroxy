package app

import "github.com/egoist/mygo/ui"

// Detached inspectors share the main window's mounted field updates.
type workspaceUpdates struct {
	fields          map[*fieldBinding]struct{}
	settle          func()
	publishing      bool
	owner           *app
	mountingDialogs bool
	trace           *updateTrace
}

// Optional per-window counters. Count lazy reads separately from invalidations.
type updateTrace struct {
	scans, syncs, notifications, computations int
}

// Only the UI thread mounts windows and resolves their handlers. Capture
// the owner when making bindings: lazy memos can run in another window.
var windowUpdates = make(map[*ui.Context]*workspaceUpdates)

func (u *workspaceUpdates) mount(a *app) {
	c := ui.Current()
	if u.fields == nil {
		u.fields = make(map[*fieldBinding]struct{})
		if a != nil {
			u.owner = a
			u.settle = a.settleWorkspace
		}
	}
	windowUpdates[c] = u
	ui.OnCleanup(func() { delete(windowUpdates, c) })
}

func currentUpdates() *workspaceUpdates { return windowUpdates[ui.Current()] }

func changed() { currentUpdates().publish() }

func (u *workspaceUpdates) publish() {
	u.publishChange(nil)
}

// Only an edit in the active request tab can skip window work. A pending
// save may open a dialog or change library identity, so settle it normally.
func (u *workspaceUpdates) publishChange(edit *requestDocument) {
	if u.publishing {
		return
	}
	u.publishing = true
	defer func() { u.publishing = false }()
	a := u.owner
	local := edit != nil && a != nil && a.page == pageRequest && a.requestDocument == edit && a.requestSavePending == 0
	if local {
		a.settleRequestEdit(edit)
	} else if u.settle != nil {
		u.settle()
	}
	if u.trace != nil {
		u.trace.scans++
	}
	for binding := range u.fields {
		if local && binding.dialog {
			continue
		}
		if u.trace != nil {
			u.trace.syncs++
		}
		binding.sync()
	}
}

// act publishes the model after a UI command completes.
func act(fn func()) func() {
	u := currentUpdates()
	return func() { fn(); u.publish() }
}

// act1 is act for handlers given a value, as OnChange and OnSubmit are.
func act1[T any](fn func(T)) func(T) {
	u := currentUpdates()
	return func(v T) { fn(v); u.publish() }
}

type fieldBinding struct {
	sync   func()
	dialog bool
}

func onModelChange(sync func()) {
	u := currentUpdates()
	b := &fieldBinding{sync: sync, dialog: u.mountingDialogs}
	u.fields[b] = struct{}{}
	ui.OnCleanup(func() { delete(u.fields, b) })
}

// Mixed expressions must stay lazy: a command can remove the row that owns
// the memo before MyGo unmounts it. Let MyGo track native inputs and compare
// results, even when a new branch initially returns the same value.
func projection[T any](read func() T, equal func(T, T) bool) *ui.Memo[T] {
	input := ui.NewSignal(struct{}{})
	u := currentUpdates()
	onModelChange(func() {
		if u.trace != nil {
			u.trace.notifications++
		}
		input.Notify()
	})
	return ui.NewMemoFunc(func() T {
		input.Get()
		if u.trace != nil {
			u.trace.computations++
		}
		return read()
	}, equal)
}

// Collections may be edited in place. Their consumers (For, WatchFunc)
// own the comparison and row identity.
func collectionValues[T any](read func() T) func() T {
	return projection(read, nil).Get
}

func derive[T comparable](read func() T) *ui.Memo[T] {
	return projection(read, func(a, b T) bool { return a == b })
}

// Plain model expressions have no reactive dependencies. Sample them at
// commit and publish their actual values, not an invalidation token.
func observeValue[T comparable](read func() T) *ui.Signal[T] {
	last := read()
	sig := ui.NewSignal(last)
	onModelChange(func() {
		// An action may run between a control edit and its Watch. Only a
		// real model change can supersede that pending input.
		if next := read(); next != last {
			last = next
			sig.Set(next)
		}
	})
	return sig
}

func observeField[T comparable](p *T) *ui.Signal[T] {
	return observeValue(func() T { return *p })
}

func bindField[T comparable](p *T) *ui.Signal[T] {
	sig := observeField(p)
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
