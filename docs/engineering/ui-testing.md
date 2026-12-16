# MyGo layout regression tests

Run the five capture layout checks from the repository root. They use MyGo's
headless tester and synthetic fixtures. On Linux install the GTK libraries
and fonts listed in `.agents/setup`, including Noto CJK.

```sh copy Run layout checks
cases='^Test(PaletteLongPathPreservesKeycaps|InsightTilesOpenFromTheBottomOfTheRow|CookieManagerRejectsBadInput|SidebarRelatedSources|NarrowTimingPreviewOpensTheSameTrace)$'
go test ./internal/app -count=1 -run "$cases"
```

## Keep failure frames locally

Set an explicit absolute directory for one run. Go runs tests from the
package directory, so a relative path would start in `internal/app`.

```sh copy Save failure frames
VSCROXY_UI_FAILURE_DIR="$PWD/.amp/in/orb-backup/ui-failures" \
  go test ./internal/app -count=1 -run "$cases"
```

Only `newLayoutTester` opts in. A failure logs the path to a unique
`<test>-<suffix>/frame.png` under that directory. A passing run or an unset
variable writes nothing. No upload or golden image update runs. The PNG
contains the **whole test window**. Use only invented fixtures and temporary
stores, never a profile, capture, or request from a user.

## Check the frame the user sees

Use one tester per test or subtest. `newLayoutTester` wraps `newTester` in
`internal/app/step_test.go` and saves the last frame before the window closes.
Call `step(tt)` after changing model fields, `tt.Frame()` after pointer or
keyboard input, and `tt.Advance` for timed effects. Fail at the bad frame
before a click, resize, or redraw replaces it.

- Use `layoutRect` for nonempty controls inside the 1× frame. Compare edges
  and gaps at the normal size and the minimum window (960 × 600). The domain
  field must leave room for Add domain, the source disclosure needs a left
  inset, and the timing hint needs space below its note.
- A mounted label can be invisible. The palette checks all four footer keys
  against the short path in the same run, including glyph contrast inside
  each key. This avoids storing font-dependent reference images.
- A click can work without a hover highlight. Move to the bottom of the
  shorter insight, compare the same pixel before and after, check the
  neighboring card stays unchanged, then click that point.

## Reproduce a failure without editing the checkout

Use `go test -overlay=...` with a local copy of the affected Go source.
For example, apply `Style(style.Opacity(0))` to the footer’s `uikit.Kbd("↑")`
in the copy of `internal/app/workbench.go`. The key keeps its rectangle but
the ink count drops to zero. To isolate hover, replace the tile button’s
hover fill with `t.Background` in a copy of `internal/app/insight_page.go`.
The hit target stays the same but the bottom pixel no longer changes.

Opening at minimum size and resizing an open palette are different cases.
Keep the palette open with a long capture path and an empty query. Shrink
from 1280 × 800 to 960 × 600, press ↓, then grow back to 1280 × 800.
Check all four keys' clipped bounds and ink at each size. The selection
must survive the resize, and ↑ then Enter must open Edit request. Typing
between resizes would rebuild the list and hide a stale height binding.
To reproduce the regression, replace `size.Get()` with `size.Peek()` in
`listHeight`: `Find` still locates ↑, but `AccessAll` reports a 0 × 0 box.
