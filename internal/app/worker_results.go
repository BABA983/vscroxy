package app

import "sync/atomic"

// Coalesce wakeups per producer, not the messages in its queue. The UI
// callback owns the data and decides if a wider workspace update is needed.
func (a *app) progressWake(source uint32, apply func()) func() {
	var posted atomic.Bool
	return func() {
		c := a.uiContext.Load()
		if c == nil {
			a.workerReady(source)
			return
		}
		if posted.CompareAndSwap(false, true) {
			c.Post(func() {
				posted.Store(false)
				if a.uiContext.Load() == c {
					apply()
				}
			})
			a.wakeTester()
		}
	}
}

// Workers enqueue their data before setting a bit. Only wakeups coalesce:
// the individual queues retain their ordering and cancellation semantics.
const (
	searchReady uint32 = 1 << iota
	compareReady
	upstreamReady
	grpcReady
	graphqlReady
	socketIOReady
	mqttReady
	mcpReady
	replayReady
	certificateReady
	proxyReady
	clientSetupReady
	runnerReady
	loadRunnerReady
	hostsReady
	messageSearchReady
	captureSearchReady
)

func (a *app) workerReady(source uint32) {
	a.readyWorkers.Or(source)
	a.invalidate()
}

// On the UI thread, after capture and search have established the current
// document. A signal arriving during a drain belongs to the next batch.
func (a *app) applyWorkerResults(ready uint32) {
	if ready&upstreamReady != 0 {
		a.drainUpstream()
	}
	if ready&grpcReady != 0 {
		a.drainGRPC()
	}
	if ready&graphqlReady != 0 {
		a.drainGraphQL()
	}
	if ready&socketIOReady != 0 {
		a.drainSocketIO()
	}
	if ready&mqttReady != 0 {
		a.drainMQTT()
	}
	if ready&mcpReady != 0 {
		a.drainMCP()
	}
	if ready&replayReady != 0 {
		a.drainReplay()
	}
	if ready&certificateReady != 0 {
		a.drainCertificate()
	}
	if ready&proxyReady != 0 {
		a.drainSystemProxy()
	}
	if ready&clientSetupReady != 0 {
		a.drainClientSetup()
	}
	if ready&runnerReady != 0 {
		a.drainRunner()
	}
	if ready&loadRunnerReady != 0 {
		a.drainLoadRunner()
	}
	if ready&hostsReady != 0 {
		a.drainHosts()
	}
	if ready&messageSearchReady != 0 {
		a.messageUI.drainSearch()
	}
	if ready&captureSearchReady != 0 {
		a.views.drain(a)
	}
}
