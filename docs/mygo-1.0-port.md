# vscroxy → MyGo 1.0.0-beta.4: porting conventions

Branch `mygo-1.0` in /home/user/workspace/repo. `go.mod` already requires
`github.com/egoist/mygo v1.0.0-beta.4`, and `go tool mygo migrate-ui -write`
has already run (commit 7f263087): every file has had its mechanical rewrite
and carries `// TODO(mygo 1.0): …` comments where a decision is needed.
Your job is the decisions: make the file compile, keep its behavior, and
delete every TODO(mygo 1.0) comment you resolved. Never re-run migrate-ui.

MyGo 1.0 source and docs: `$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)`
(docs/ui/*.md, ui/*.go, style/*.go). Read docs/ui/migration.md once; it
lists every renamed/removed API.

## The model: views run once

A view or component function runs ONCE when it is mounted. Plain Go reads
in its body are frozen. Anything that changes must be read inside a
binding (a `func() T` given to a property / `s.Dynamic` / `s.When`), or
decide structure through `ui.Show`, `ui.For`, `ui.DynamicOn`.

### internal/app: the model clock (internal/app/model_clock.go)

The app's state stays plain fields on `*app` (do NOT convert fields to
signals in this pass). One global signal `modelRev` is the model's clock:

- `changed()` ticks it (UI thread only).
- `act(fn) func()` wraps a handler that changes the model: use it for
  every `OnClick`, `OnSubmit`, shortcut, menu action etc. in internal/app
  that writes app state: `.OnClick(act(func() { a.x = 1 }))`.
  `act1(fn)` for handlers taking a value (`OnChange(func(string))`).
- `see(fn) func() T` is a binding over the model: give it to properties:
  `ui.Text(see(func() string { return a.status }))`,
  `.Disabled(see(func() bool { return a.busy }))`,
  `s.Dynamic(see(func() s.Attr { if a.on { return on }; return s.Attr{} }))`.
- `seeing(fn) *ui.Memo[T]` (comparable T) is for structure:
  `ui.Show(seeing(func() bool { return a.open }), func() {...}, func() {...})`,
  `ui.DynamicOn(seeing(func() pageKind { return a.page }).Get, func(p pageKind) { switch p {...} })`.
  A DynamicOn/Show body is made anew only when its key changes. Inside it,
  values that are part of the key may be read plainly; anything else that
  changes still needs `see` bindings.
- Workers keep calling `a.invalidate()`; it now posts `changed()` to the
  UI thread. `win.Invalidate()` no longer rebuilds anything: replace such
  calls with `a.invalidate()`.
- Lists: `ui.For(see(func() []T { ... }), keyFn, rowFn)` or the list
  widgets' new item-based API (`ui.List(items, key, row)`). A row function
  runs once per key: show changing row content through `see` bindings, or
  put a version into the key when the whole row should be remade.
- Choose granularity for keys deliberately: a section containing a text
  input or editor must NOT be remade while the user types into it (it
  would lose focus/caret). Key it on what changes its shape (page, mode,
  selected id), and bind the rest.
- Pointer-bound inputs (`ui.TextInput(&a.draft)`) take a `*ui.Signal[string]`
  now. Use `bound(&a.draft)` (model_clock.go): a signal kept in sync both
  ways with the field.

### internal/uikit: components

- Components drop `c *ui.Context`; use `c := ui.Current()` when you need
  the window's services/theme.
- A parameter that callers may change over time takes a value type of
  MyGo (`[V ui.BoolValue]`, `[V ui.StringValue]`) so callers can pass a
  constant or a binding; read it with `uikit.Bool(v)` / `uikit.String(v)`
  (internal/uikit/adaptive.go), which return `func() T` for bindings. Keep
  plain types for parameters that are constant per mount (icons, sizes).
- Colors: our palette roles are `uikit.P.X` (adaptive LightDark colors that
  follow the theme without bindings). Use `s.Palette.X` for MyGo's own
  roles (Text, TextMuted, Accent, Border…). Replace `Colors(t).X` /
  `p.X` in styles with `P.X`. Concrete `Light`/`Dark` are only for code
  that blends (`Mix`) or must resolve a color; `Colors(t)` stays for that.
- Hover/press/disabled faces: style states, not polls:
  `s.Hover(s.Background(P.MutedHover))`, `s.Pressed(…)`, `s.Disabled(…)`,
  `s.FocusVisible(…)`; state that the caller controls via `s.When(active, …)`.
- `ui.Local` → `ui.NewSignal` in the component body; `ui.Handle` +
  `.Bind` → a `ui.Element` kept with `.Ref(&el)`.
- `.Clicked()` returned to callers is gone: components return the element
  and callers use `.OnClick(fn)`; components that produced a result via a
  poll (e.g. a confirm dialog returning which button) take callbacks.

## Style attrs the codemod flagged

Most `TODO: … became an attribute of a style made once` comments are on
theme constants (`t.Space(SpaceM)`, `s.Palette.X`, sizes): these do not
change while mounted — just delete the TODO. Only when the value comes
from app/component state that changes, make it a binding.

## Rules that still apply (AGENTS.md)

- Screens use uikit roles/components, never raw colors or sizes.
- User text goes through `locales` (no new literal UI strings).
- Never log request contents or credentials.
- Do not change persisted formats. Do not change engine packages.
- Keep comments in the existing prose style; update comments that describe
  frame-by-frame behavior that no longer exists.

## Checking your files

The package won't build until every file is ported. Check only your files:

    go build -gcflags=-e ./internal/uikit 2>&1 | rg '^internal/uikit/(yourfile|...)\.go'
    go vet is not useful until the package builds.

Tests (`*_test.go`) of your files are part of your files: port them too
(`ui.NewTester(view func(), w, h)`, see docs/ui/testing.md). Do not
delete tests to make things compile; if a test checked a poll API that is
gone, test the same behavior through the Tester.

## Learned while porting (read before starting)

- Reference port: internal/uikit/button.go (done). Copy its patterns.
- `s.When(cond, …)` takes style.BoolValue, which is NOT ui.BoolValue: pass
  `s.When(Bool(v), …)` (uikit) or `s.When(see(func() bool {…}), …)` (app).
- The old trick of swapping the window theme around a constructor
  (`face := *t; …; c.SetTheme(&face); build(); c.SetTheme(t)`) is WRONG in
  1.0: SetTheme changes the whole window's theme signal. Style the element
  explicitly with states instead (see faced/DestructiveButton in button.go).
- `el.Size(w, h)` → `.Style(s.Width(w), s.Height(h))`; `el.Size()` now reads.
- `el.InsetShadow(x,y,blur,spread,c)` → `s.Shadow(s.BoxShadow{X:…, Y:…, Blur:…, Spread:…, Color:…, Inset: true})`.
- Generic functions/methods are allowed (Go 1.27): `func X[V ui.BoolValue](on V)`.
- Hover/press faces → `s.Hover(…)`, `s.Pressed(…)`, `s.Disabled(…)` in the
  element's Style; never poll.
- Keep exported uikit function names. Removing the `c` parameter and
  turning state parameters into BoolValue/StringValue generics is expected;
  anything else (a new callback parameter instead of a poll result, a
  changed return type) must be listed in your final report so the app
  port can follow.

## uikit API after the port (what internal/app callers must change)

uikit is fully ported and its tests pass. Every function lost its
`c *ui.Context` parameter. Beyond that:

**State parameters became signals or value generics.** Pointers to app
fields are now `*ui.Signal[T]` (make them with `bound(&a.x)` in the view);
bools and strings a caller may change are `ui.BoolValue` / `ui.StringValue`
(pass a constant or `see(func() T {…})`).

- Text roles (`Heading`, `Body`, `Small`, `Meta`, `Hint`, `Mono`, …),
  `MethodLabel`, `MethodTag`, `Callout`, `Badge`, `Tip`, `TipKeys`,
  `FormRow`, `FormRowTall`: text is a `ui.StringValue`. Used as a function
  value they need instantiating, e.g. `uikit.Meta[string]`.
- `ToolbarButton`, `FooterButton`, `FilterChip`, `SwatchButton`,
  `SidebarItem*`, `SidebarButton`, `RowMarker`, `Selected`,
  `SettingsCardRowWithReset`/`BlockWithReset`, `InputState`,
  `PrimaryButtonBusy`, `SecondaryButtonBusy`: their state bools are
  `ui.BoolValue`. `ProgressBar` takes a `ui.FloatValue`.
- `*ui.Signal`: `Checkbox`, `OutlineCheckbox`, `Radio`, `CompactRadio`,
  `Switch`, `SettingsSwitch`, `Segmented*`, `ModeSwitch`, `Tabs`,
  `CountedTabs*`, `SubTabs`, `CountedSubTabs*`, `SidebarHeading` (open),
  `SidebarList` (chosen), `SidebarPane.Open`/`.Height`, all split
  functions (size/percent), `Input`, `InputControl`, `GridInput`,
  `TextArea`, `Combobox`, `Select`, `SelectLabels`, `SearchField*`,
  `FindField`, `FindToggle.On`, `NumberField` (text and value),
  `SelectBaseOpen`, `ComboboxBase`, `ContextMenuBase` (open),
  `QuickPickOptions.Open`, `ActivityStrip`/`ActivityInline` (selected).
  `.Changed()` on these is gone: use `ui.Watch(sig.Get, …)` or the
  widget's `OnChange`.
- Inputs return `*ui.TextInputElement` / `*ui.TextAreaElement`: call
  their own methods (`Placeholder`, `OnSubmit`, …) before `.Style`.

**Results became callbacks.**
- `Modal` and `ModalFlush` take `(open *ui.Signal[bool], title, content)`
  and return nothing.
- `ConfirmDialog(open *ui.Signal[bool], options func() ConfirmOptions)`
  returns nothing; `ConfirmOptions` has `OnPrimary`, `OnSecondary`,
  `OnCancel` (Escape too). A callback closes the dialog itself with
  `open.Set(false)`. `ConfirmResult` and its constants are gone.
- `Committed(in, commit func())` runs commit on Enter and on blur.
  `Reverted(in, name, saved)` restores `saved` on Escape and returns
  nothing; a commit handler should skip the write when nothing changed.
- `QuickPick` sets its anchor's `OnClick` itself; `QuickPickState` is made
  with `NewQuickPickState()` and holds signals.

**Other shapes.**
- `DataList(items, key, row)` and `DataListIndexed(count, row)` replace the
  `ListState` forms; select with `.Select(sig)` / `.SelectMany(set)`.
- `DocumentTabsOptions.Tabs` is `func() []DocumentTab`.
- `SidebarPanes(available func() float32, …)`.
- `KeyValueTableOptions.Rows` is `func() int`; `.Measure` is `*ui.Element`.
- `SettingRowOptions.Overridden` is `func() bool`; wrap `OnReset` in `act`.
- `InkCat(size, level, finished)` and `Iridescence(e, on)` take value
  generics: pass `see(…)` bindings or nothing animates.
- `DetailTip(e, description, width, body)`: description is required.
- `FieldFace(field)` / `ChromeFieldFace(field)` lost the `focused` bool.
- Split functions return `*ui.SplitElement`; `.SplitReset(x)` is
  `.Reset(x)`, called before `.Style`.

**Removed.** `FrameEnd` (delete the `defer uikit.FrameEnd(c)` in
`app.view`), `CardTips`/`NewCardTips` (call `uikit.CardTip`), `menuTheme`,
`MenuOptions`. Shadows: `ShadowX.Attr()` gives the style attribute.

## internal/app: per-frame work and phases

- `app.view` used to start every frame with drains and syncs (`a.drain()`,
  `a.drainSearch()`, `a.syncProblems()`, `a.views.sync(a)`, …). These move
  into `func (a *app) beforeTick()`, installed once as the package-level
  `beforeTick` hook in model_clock.go: `changed()` runs it before ticking
  the clock. Work that happened after the tree was built (`persistSettings`,
  `checkpoint*`, `reveal*`) moves there too, or into the handler that
  causes it. Do not run it from a binding, a memo or an Effect.
- Phase 1 (now): port the non-test `.go` files only. Test files are phase 2,
  once the package builds, because most tests drive the whole app.

## Phase 2: internal/app tests (and internal/gallery)

Every non-test file of internal/app builds on MyGo 1.0 and the app runs
(branch `mygo-1.0`). Now the `*_test.go` files are ported, in groups, one
group per thread. Edit only the files of your group. Do not commit.

**Checking your files.** The test binary only builds once every group is
done, so check your own files with the type checker:

    go test -c -gcflags=-e -o /dev/null ./internal/app 2>&1 | rg -F -f <(sed 's|^|internal/app/|' LIST)

where LIST is your group's file list. Your group is done when that prints
nothing and `gofmt -l` your files prints nothing. Tests cannot run yet;
the orchestrator merges every group, runs them and sends failures back.

**How a test shows a change it made.** The model is plain fields of `app`
behind one clock (internal/app/model_clock.go). Handlers tick it; a test
that writes fields of `a` by hand must tick it too, or the window keeps
showing the old values:

- after writing fields of `a` (or calling a method that does, outside a
  handler) and before looking at the window: `step(tt)` (step_test.go:
  `changed()` then `tt.Frame()`), instead of `tt.Frame()`.
- after clicks, keys and typing through `tt`: `tt.Frame()` as before.
- a test that never builds a window (no Tester) needs neither.

**Tester API (docs/ui/testing.md has all of it).** `ui.NewTester(a.view,
w, h)` takes float32 sizes. Points are `ui.Point{X: x, Y: y}`:
`tt.ClickAt(p)`, `tt.RightClickAt(p)`, `tt.MoveTo(p)` (was `Move`),
`tt.Press(p, mods)`, `tt.Release(p)`, `tt.Scroll(p, dx, dy)`.
`tt.Resize(w, h)` (was `SetSize`). Modifier clicks: `tt.HoldModifiers(mods)`
then `tt.ClickAt(p)`, then `tt.HoldModifiers(0)` (was `ClickWith`).
Accessibility: `tt.AccessNamed(name)`, `tt.AccessByRole(role, name)`,
`tt.AccessAll()`. `tt.Untracked()` lists reads outside bindings.

**App API changes the tests meet.** `a.actions()` lost its Context.
`a.chosen` is a `*ui.Set[int]` (`Keys`, `Has`, `Len`, `Add`, `Replace`;
`ui.Selection` is gone). Fields that became signals (a few inputs' state)
are read with `.Peek()` in tests and written with `.Set()`. Element refs
read their size with `el.Size().Peek()` and bounds with `el.Bounds()`
(no Context). When the non-test code changed shape (a helper that took
`c`, a field that moved), read it and follow it; do not change non-test
files. If a test needs something the app no longer offers, or you believe
the app is wrong, say so in your report rather than editing app code.

**Keep what tests check.** Do not delete a test or weaken an assertion to
make it compile. A test of a mechanism that is gone (a per-frame poll,
`FrameEnd`, a `c` parameter) tests the same behavior through the Tester.
Only when that is impossible, `t.Skip("mygo 1.0: <why>")` and list it in
your report.

**Shared helpers.** Helpers used across groups keep their signatures; the
group owning the file ports their bodies, everyone else calls them as
they are: `workspaceApp`, `chooseMenu`, `openDraft`, `clickLabel`,
`appearanceOf`, `showCollections`, `openResponseBody` (ui_test.go),
`watchApp`, `waitAppSignal`, `awaitChan`, `waitSignal` (wait_test.go),
`snapshotApp` (snapshots_test.go), `libraryApp`, `loadLibraryRequests`
(library_test.go), `writeFeatureScreenshot`
(vscode_features_screenshot_test.go), `requestProxy`
(request_fields_test.go), `useTempHome` (data_root_test.go),
`openCleanTab` (editor_history_test.go). If one of them must change
signature, say so in your report; do not add a second copy.

**Report** with send_thread_message to the orchestrator thread named in
your prompt: files done, every `t.Skip` you added and why, anything you
believe is wrong in the app, and any shared helper whose signature you
had to change.
