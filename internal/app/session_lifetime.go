package app

import (
	"context"
	"slices"
	"time"

	"github.com/baba983/vscroxy/internal/lifecycle"
)

// Closing a tab never waits. Keep only unfinished workers so quitting just
// after a close can still join them without retaining the document.
func (a *app) stopDocumentWorkers(d *requestDocument) {
	if d.composeWaiting {
		d.cancelSend()
		d.composeWaiting, d.sendCancelling, d.downloadAfterSend = false, false, false
		d.sendCancel = nil
		d.publishSend()
	}
	d.structured.stop()
	a.pruneFinishedWorkers()
	track := func(done <-chan struct{}) {
		if done != nil {
			a.closingWorkers = append(a.closingWorkers, done)
		}
	}
	track(d.sendDone)
	d.sendDone = nil
	if g := d.graphqlUI; g != nil {
		track(g.loadingDone)
		d.stopGraphQL()
	}
	if u := d.grpcUI; u != nil {
		track(u.loadingDone)
		u.stop()
		if u.session != nil {
			track(u.session.done)
		}
	}
	if u := d.socketIOUI; u != nil {
		u.stop()
		if u.session != nil {
			track(u.session.done)
		}
	}
	if u := d.mqttUI; u != nil {
		u.stop()
		if u.session != nil {
			track(u.session.done)
		}
	}
}

func (a *app) pruneFinishedWorkers() {
	a.closingWorkers = slices.DeleteFunc(a.closingWorkers, func(done <-chan struct{}) bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
}

// All workers share one shutdown deadline, even with many open tabs.
func waitDocumentWorkers(workers []<-chan struct{}, timeout time.Duration) {
	if len(workers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for _, done := range workers {
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

// newCaptureSessionStore owns the workers that live with one loaded capture.
// The first capture and every replacement get the same three stops, in the
// order replaceSession has always released them.
func newCaptureSessionStore(a *app) *lifecycle.DisposableStore {
	store := lifecycle.NewDisposableStore()
	store.Add(lifecycle.ToDisposable(a.views.stopSearch))
	store.Add(lifecycle.ToDisposable(a.messageUI.stopSearch))
	store.Add(lifecycle.ToDisposable(a.protobuf.stop))
	return store
}

// newSessionLifetime puts a session's cancellation function under lifecycle's
// idempotent ownership, so a document close, a modal dismissal and quit can
// all ask the same session to stop without racing to cancel it.
//
// A session's done channel is deliberately not added: it reports that the
// worker has finished, not that someone asked it to stop. Closing it at stop
// would let waiters mistake a still-running stream for a finished one and
// change the message the session records for a local close. The worker closes
// it when it actually returns.
func newSessionLifetime(cancel context.CancelFunc) *lifecycle.DisposableStore {
	store := lifecycle.NewDisposableStore()
	store.Add(lifecycle.ToDisposable(cancel))
	return store
}

// stopSessionLifetime cancels a session through its store. Fixtures and
// saved-session snapshots can carry a bare cancel function, so that still
// works when there is no store.
func stopSessionLifetime(store *lifecycle.DisposableStore, cancel context.CancelFunc) {
	if store != nil {
		store.Dispose()
		return
	}
	if cancel != nil {
		cancel()
	}
}
