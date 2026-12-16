# Reactivity in MyGo views

A component body runs once. Decide what should change before reading a value.

- **Snapshot:** `ChipButton` takes its spacing from `ui.Untrack(c.Theme)` at construction. Its palette colors still follow the theme at paint time. Use `Peek` for a single signal snapshot.
- **Binding:** pass the signal or a function that reads it. For plain app fields, `see` follows the model clock. A `DynamicOn` key must include everything that changes the subtree: the inspector follows the chosen IDs, since replacing one row can leave the count unchanged.
- **Custom drawing:** `Draw` does not subscribe. `paintBool` watches a live value and repaints, but never watches a literal. `ProgressBar` already has a MyGo binding that repaints it.
- **Writes:** change signals in handlers or a watch's apply callback. Keep the compute step read-only. `Untrack` does not make a write safe.

Run `go test ./internal/gallery -run '^TestGalleryReactivity$' -count=1` with the inspector enabled. Each English light plate draws twice and closes before the test checks `Untracked`, `OwnedWrites`, `StaticEffects`, `StoreWrites` and `DisposedMemos`. Remove resolved exceptions from the plate and delete unused sites. For a binding, also change the signal after mounting and check the result, as in `TestDrawingBindings`.
