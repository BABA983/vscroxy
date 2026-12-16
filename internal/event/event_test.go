package event_test

import (
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/event"
	"github.com/baba983/vscroxy/internal/lifecycle"
)

func TestEmitterDeliversAndUnsubscribes(t *testing.T) {
	var e event.Emitter[int]
	store := lifecycle.NewDisposableStore()
	var got []int
	store.Add(e.Event(func(n int) { got = append(got, n) }))
	e.Fire(1)
	// A listener can drop itself while another listener still runs.
	var self lifecycle.Disposable
	self = e.Event(func(n int) {
		got = append(got, n*10)
		self.Dispose()
	})
	store.Add(self)
	store.Add(e.Event(func(n int) { got = append(got, n*100) }))
	e.Fire(2)
	e.Fire(3)
	if !slices.Equal(got, []int{1, 2, 20, 200, 3, 300}) {
		t.Fatalf("delivered = %v", got)
	}
	if !e.HasListeners() {
		t.Fatal("two subscriptions should remain")
	}
	store.Dispose()
	if e.HasListeners() {
		t.Fatal("disposing the store should release every listener")
	}
	e.Fire(4)
	if !slices.Equal(got, []int{1, 2, 20, 200, 3, 300}) {
		t.Fatalf("disposed listeners still ran: %v", got)
	}
}

func TestEmitterDispose(t *testing.T) {
	var e event.Emitter[string]
	var got []string
	listen := func(value string) { got = append(got, value) }
	subscription := e.Event(listen)
	defer subscription.Dispose()
	e.Fire("live")
	e.Dispose()
	e.Fire("too late")
	if e.HasListeners() || !slices.Equal(got, []string{"live"}) {
		t.Fatalf("after emitter disposal: delivered = %v, listeners = %t", got, e.HasListeners())
	}
	late := e.Event(listen)
	defer late.Dispose()
	e.Fire("still too late")
	if e.HasListeners() || !slices.Equal(got, []string{"live"}) {
		t.Fatalf("after late registration: delivered = %v, listeners = %t", got, e.HasListeners())
	}
}
