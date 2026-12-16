package event

import (
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/lifecycle"
)

func TestSubscriptionOutlivesOwnerOnlyWhenDetached(t *testing.T) {
	t.Parallel()
	var e Emitter[int]
	t.Cleanup(e.Dispose)
	owner := lifecycle.NewDisposableStore()
	var owned, detached []int
	owner.Add(e.Event(func(n int) { owned = append(owned, n) }))
	sub := owner.Add(e.Event(func(n int) { detached = append(detached, n) }))
	e.Fire(1)
	owner.DeleteAndLeak(sub)
	owner.Dispose()

	// Keep the source live so closing it cannot hide a missed unsubscribe.
	e.Fire(2)
	if !slices.Equal(owned, []int{1}) || !slices.Equal(detached, []int{1, 2}) || !e.HasListeners() {
		t.Fatalf("after owner closed: owned = %v, detached = %v, want [1] and [1 2]", owned, detached)
	}
	sub.Dispose()
	e.Fire(3)
	if e.HasListeners() || len(owned) != 1 || len(detached) != 2 {
		t.Fatalf("after unsubscribe: owned = %v, detached = %v, listeners = %t", owned, detached, e.HasListeners())
	}
}

func TestDisposedSubscriptionsLeaveNoSlots(t *testing.T) {
	var e Emitter[int]
	for range 1000 {
		e.Event(func(int) {}).Dispose()
	}
	if len(e.listeners) != 0 {
		t.Fatalf("%d listener slots remain after 1000 subscribe/dispose cycles", len(e.listeners))
	}
	if e.HasListeners() {
		t.Fatal("an emitter with no listeners reports listeners")
	}
}
