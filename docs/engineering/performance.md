# Desktop performance: the model clock

A quiet window does no work. A single `modelRev` tick with no user edit
still runs 407 bindings and effects and creates 330 nodes. Conversely, MyGo
can repaint 1,161 nodes without running any bindings. Counting frames alone
would miss both the cost of the tick and the difference between the two paths.

## Reproduce the baseline

```sh
go test ./internal/app -run '^TestModelRevBudget$' -v -count=5
```

Each subtest mounts the full `app.view` in a fresh 1280 × 800 MyGo tester
with 1,000 synthetic requests across 200 hosts. It advances the virtual clock
one second and exercises a pair of actions before taking the first snapshot.
The table gives means **per action** over 20 actions, including both directions
of each edit. `testing.AllocsPerRun` excludes its first pair, so allocations
cover the last 18 actions and are rounded here. No network or native window
is needed.

Baseline: `b9748f95`, Linux amd64, Go 1.27.4, MyGo v1.0.0-beta.12, default build tags.

| Action | Ticks | Bindings | Nodes made | Nodes painted | Active frames | Allocs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Idle: advance one frame | 0 | 0 | 0 | 0 | 0 | 0 |
| Paint: force paint at unchanged scale | 0 | 0 | 0 | 1,161 | 1 | 18 |
| Tick: post `changed` without an edit | 1 | 407 | 330 | 794 | 1 | 5,672 |
| Append: add 10 requests at the limit | 2 | 1,258.35 | 1,007.10 | 952.25 | 1 | 13,355 |
| Select: Down or Up between the first two rows | 2 | 942 | 797 | 874 | 1 | 12,127 |
| Query: type `9` after `items/` or backspace | 1 | 423 | 335.50 | 824 | 1 | 8,978 |

Append includes generating the batch, draining it and evicting the oldest
requests. The test checks the newest ID and table length, the selected row,
and the query's 111 and 1,000 matches so a lost input cannot look faster.

## Read the counters separately

`modelRev.Peek()` counts clock advances. MyGo's `Tester.Stats()` reports
`Bindings` (reactive effect and watch executions, including initial runs on
new nodes), `Made` (new nodes), `Painted` (nodes painted anew, excluding
reused subtrees) and `Frames` (frames with layout or paint work). `Bindings`
is a process-wide proxy for evaluation, not a count of individual memo calls.
Run these tests serially. `Made` measures the amount of rebuilding, not how
many times the entire window was built. None of these counts measures GPU time.

## Review a budget failure

`TestModelRevBudget` enforces upper bounds in the ordinary test suite. Idle
and Paint allow no model ticks, binding runs or node creation. Active cases
allow roughly 20–30% variation in node and binding counts, with more room for
process-wide allocations. There is no wall-clock threshold. Compare ticks
first: both Append and Select currently advance the model twice for one
active frame. If ticks stay flat, compare bindings and new nodes before
attributing a change to painting.

Repeat the same command on the base and proposed revision with the same
toolchain, fonts and build tags. If the extra work is intentional, record
the reason and new measurements here and adjust only the affected limits
in `internal/app/model_rev_perf_test.go`. Keep the separate large-capture
benchmarks for scaling and timing comparisons:

```sh
go test ./internal/app -run '^$' -bench '^(BenchmarkArrival100k|BenchmarkSearch100k)$' -benchmem -benchtime=10x
```
