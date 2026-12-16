# Check disposal at the end of each scenario

An idle listener can retain a capture without leaving a goroutine behind.
Keep the package-level `internal/leakcheck` checks for workers, and check
ownership in the test that creates each resource. Like VS Code's
`ensureNoDisposablesAreLeakedInTestSuite`, these checks identify the failing
scenario. They cover only the resources the test observes. No global tracker
or production hook runs when a disposable is created.

## Observe both sides of the boundary

1. Establish that the resource works before closing its owner. Keep an
   independent probe, such as a callback count or the original search context.
2. Exercise the real close or replacement path. Check the probe **before**
   any fallback cleanup can hide a missed release.
3. Keep the event source alive and fire again. Check both delivery and
   `HasListeners`: a closed emitter can suppress delivery while retaining a
   callback. An earlier `Fire` may still finish its snapshot.

`TestDisposableOwnershipTransfer` keeps named counters per parallel subtest.
`DeleteAndLeak` transfers responsibility to the caller. The forgotten case
must report only `detached:0` before explicit disposal. Both cases must end
with exactly one disposal per resource. `TestSubscriptionOutlivesOwnerOnlyWhenDetached`
shows the consequence: the detached listener still receives the next event.

## Cancellation precedes completion

`TestSessionLifetimeCancelPrecedesWorkerCompletion` blocks a real SSE worker
in its first notification. The local HTTP server observes cancellation while
the session still reports `Stopping` and `done` remains open. Only after the
test releases the worker can it wait for `done` and check `Stopped`.
Use channel handshakes for ordering and timeouts only to bound failures.

`TestReplaceSessionReleasesEachCaptureSubscription` reuses one emitter across
ten captures. Every replacement cancels the old message search and removes
its listener. Each new capture must receive its own event exactly once.

```sh
go test -race -shuffle=on -count=10 ./internal/lifecycle ./internal/event
go test -race -shuffle=on -count=10 ./internal/app -run 'Test(SessionLifetime|FirstReplaceSession|ReplaceSession)'
```
