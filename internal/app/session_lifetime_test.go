package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/event"
	"github.com/baba983/vscroxy/internal/request"
)

type countingDisposable struct{ calls int }

func (d *countingDisposable) Dispose() { d.calls++ }

func TestSessionLifetimeCancelPrecedesWorkerCompletion(t *testing.T) {
	canceled := make(chan struct{})
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(canceled)
	}))
	t.Cleanup(proxy.Close)

	// Hold the worker in its Connected notification. Dispose also notifies
	// synchronously, so only the first notification may block.
	connected, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	var first atomic.Bool
	s := openSSESession(proxy.Listener.Addr().String(), &request.Prepared{URL: "http://example.test/events"}, nil, certs.Settings{}, nil, false, func() {
		if first.CompareAndSwap(false, true) {
			close(connected)
			<-release
		}
	})
	t.Cleanup(s.cancel)
	t.Cleanup(resume)
	awaitChan(t, connected, "SSE worker did not notify")
	if state, _, _, _ := s.snapshot(); state != "Connected" {
		t.Fatalf("initial state = %s, want Connected", state)
	}
	s.Dispose()
	s.Dispose()
	awaitChan(t, canceled, "disposing the session did not cancel the HTTP request")
	select {
	case <-s.done:
		t.Fatal("cancellation reported completion while the worker was blocked")
	default:
	}
	if state, finished, _, _ := s.snapshot(); state != "Stopping" || finished {
		t.Fatalf("blocked worker: state = %s, finished = %t", state, finished)
	}
	resume()
	awaitChan(t, s.done, "SSE worker did not finish after cancellation")
	if state, finished, _, _ := s.snapshot(); state != "Stopped" || !finished {
		t.Fatalf("completed worker: state = %s, finished = %t", state, finished)
	}
}

func TestReplaceSessionReleasesEachCaptureSubscription(t *testing.T) {
	a := newApp()
	t.Cleanup(func() { _ = a.srv.Close() })
	t.Cleanup(func() { a.sessionStore.Dispose() })
	var source event.Emitter[int]
	t.Cleanup(source.Dispose)
	for generation := range 10 {
		a.messageUI.query = "needle"
		a.messageUI.searchMessages(a, nil)
		search := a.messageUI.searchContext
		t.Cleanup(a.messageUI.searchCancel)
		calls := 0
		a.sessionStore.Add(source.Event(func(n int) {
			calls++
			if n != generation {
				t.Errorf("capture %d received event %d", generation, n)
			}
		}))
		source.Fire(generation)
		if calls != 1 || search.Err() != nil {
			t.Fatalf("capture %d not live: calls = %d, search = %v", generation, calls, search.Err())
		}
		a.replaceSession(nil, nil)
		source.Fire(-1)
		if source.HasListeners() || calls != 1 || search.Err() != context.Canceled {
			t.Fatalf("capture %d after replacement: listeners = %t, calls = %d, search = %v", generation, source.HasListeners(), calls, search.Err())
		}
	}
}

func TestFirstReplaceSessionStopsLiveSearches(t *testing.T) {
	a := newApp()
	t.Cleanup(func() { _ = a.srv.Close() })

	// Both searches are live on the traffic the replacement is about to
	// discard. The message search is the important one: applying the filter
	// after the replacement also stops a body search on its own.
	a.messageUI.query = "needle"
	a.messageUI.searchMessages(a, []messageView{{seq: 1, data: "other"}})
	messages := a.messageUI.searchContext
	if messages == nil || messages.Err() != nil {
		t.Fatal("message search did not start")
	}

	a.views.init(a, "")
	view := a.views.activeView()
	a.views.search = func(ctx context.Context, _ bodyJob, _ string) (bool, error) {
		<-ctx.Done()
		return false, ctx.Err()
	}
	a.views.startSearch(a, view, "needle", []bodyJob{{id: 1}})
	body := view.run
	if body == nil {
		t.Fatal("body search did not start")
	}
	t.Cleanup(body.cancel)

	a.replaceSession(nil, nil)

	if messages.Err() == nil {
		t.Error("first replacement left the message search running")
	}
	if body.ctx.Err() == nil {
		t.Error("first replacement left the body search running")
	}
	if view.run != nil {
		t.Error("first replacement left a body search on the new capture")
	}
}

func TestReplaceSessionDisposesOwnedResourcesOnceAndStartsAFreshStore(t *testing.T) {
	a := newApp()
	t.Cleanup(func() { _ = a.srv.Close() })
	owned := make([]*countingDisposable, 3)
	for i := range owned {
		owned[i] = new(countingDisposable)
		a.sessionStore.Add(owned[i])
	}

	a.replaceSession(nil, nil)

	for i, d := range owned {
		if d.calls != 1 {
			t.Errorf("owned[%d] disposed %d times, want 1", i, d.calls)
		}
	}
	if a.sessionStore == nil || a.sessionStore.IsDisposed() {
		t.Fatal("replaceSession left no usable store for the next capture")
	}

	next := new(countingDisposable)
	a.sessionStore.Add(next)
	a.replaceSession(nil, nil)
	for i, d := range owned {
		if d.calls != 1 {
			t.Errorf("owned[%d] disposed %d times after the next replacement, want 1", i, d.calls)
		}
	}
	if next.calls != 1 {
		t.Errorf("next capture's resource disposed %d times, want 1", next.calls)
	}
}
