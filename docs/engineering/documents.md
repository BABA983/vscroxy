# Request working copies

`requestDocument` owns one editable request. As in VS Code's Working Copies,
switching editors changes the view, not the owner of unsaved work. Pass the
target document to an operation that may finish after a tab switch. The app's
embedded `requestDocument` is only the current selection.

| Question | Identity |
| --- | --- |
| Which tab in this window? | `id`, used by `requestTabID`. Reopen keeps it. |
| Which draft made this send or checkpoint? | `debugKey`, retained through first save and recovery. |
| Which library request can this document update? | `assetID` and its library lookup `savedKey`. A duplicate gets neither until saved. |

Two blank drafts can have identical values. Never infer identity from a title,
URL, body, tab position, or empty key. History includes the draft's own sends
and sends linked to its saved asset. Opening the originating draft requires an
exact draft key.

## Dirty tracks authored edits

`dirty()` compares `value()` with `baseline`. The editor normalizes values on
load and snapshots mutable rows so an in-place edit cannot change the baseline,
library, or another draft. New blank requests start clean. Replacing content
keeps the previous baseline. A successful save advances only the target's
baseline. The last send has its own comparison, `changedSinceSend()`.

Focus, pane selection, filters and responses do not enter `value()`. The tab
group owns order, pinning, preview and focus. Its dirty flag mirrors the document.

## Reopen and restart preserve distinct edits

Reopen consumes a bounded in-memory copy without restarting connections. A
clean copy of an already open asset selects its current tab. A conflicting
closed edit comes back unsaved, so saving it cannot overwrite the open asset.

At restart, the tab strip restores saved assets first. Checkpoints match an
open draft key before trying the saved key. An edit can fill a clean restored
tab in place. If the asset already has another edit, recovery detaches the
incoming copy and preserves both. The selected checkpoint refers to the
resulting document even when multiple entries resolve to one tab.

The existing tab file stores references and layout only. Draft values and
baselines stay in the existing experiment checkpoint format, including its
shared-schema encoding. Keep request contents and credentials out of logs.

Run `go test ./internal/app -run 'Test(WorkingCopy|RestartMergesDrafts|Reopen|DebugHistory)'`
for the document contracts.
