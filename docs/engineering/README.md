# Desktop checks

## What the headless tests cannot hear

Run `go run ./cmd/vscroxy` with a disposable profile. Save a request containing
`token` twice in a collection named `Shop`. No network traffic is needed.
Repeat in English and 简体中文 at 100% and 150% system text size. Record the OS,
scale, input method and screen reader (VoiceOver, NVDA or Orca).

1. Press Cmd/Ctrl+Shift+F, search for `token` and Shift+Tab to Toggle Replace.
   Check the focus ring and listen for the state as Space expands and Enter
   collapses it. Reopen with Cmd/Ctrl+Shift+U.
2. Enter `scope` in Replace with and activate Replace All. Listen for the dialog
   name and initial focus on Replace. Tab and Shift+Tab should wrap inside.
   Escape and Cancel should each restore focus to the opener without edits.
3. Rename `Shop` to `New`, then compose `dian` with a Chinese IME. Accept `店`
   with Enter if supported. The editor must stay open with `New店` until a
   separate Enter saves it. Reopen to verify. Record the actual candidate key.

## Reproduce a layout failure

```sh
VSCROXY_UI_FAILURE_DIR="$PWD/.amp/in/orb-backup/ui-failures" \
  go test ./internal/app -count=1 -run 'PaletteLongPath|InsightTiles|SidebarRelatedSources'
```

Only failing `newLayoutTester` cases save a local `frame.png` and log its path.
The frame includes the whole window. Use synthetic data only.

## Compare performance budgets

```sh
go test ./internal/app -run '^TestModelRevBudget$' -v -count=5
```

Run serially on both revisions with the same Go version, fonts and tags.
Compare model ticks per action, then bindings, nodes created and nodes painted.
Repainting can cost a frame without rerunning bindings. The test measures work,
not GPU time.

## Trace one model update

`capture_annotations.go` is the reference for a UI command and a control
command sharing one writer. Resolve delayed targets by session and identity,
commit counts and order, then publish only the changed rows. A table position
is not an identity. `capture_rows.go` shares one read-only signal per mounted
row; its last reader releases it. The model does not emit a second event for
the same state.

Use a noun for a snapshot, `observe…` for a mounted reader and a verb for a
command. For ordered facts with independent consumers, expose `OnDid…` as an
`event.Event`, keep its emitter private and dispose the subscription with its
owner. Listeners run synchronously on the publisher's goroutine. Post worker
results to the UI and check the target's lifetime before applying them.

`TestAnnotationReadersFollowOnlyTheirRow` counts computations, not just visible
changes. `BenchmarkPin100k` measures pinning and unpinning without drawing a
frame. Run both alongside `TestWorkspaceSubscriptions` in `internal/arch`.
