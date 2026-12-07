package uikit

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A code block's Copy action confirms with a check for a moment and keeps its
// accessible name; the timer it sets takes the check away.
func TestCodeBlockCopyShowsCheckThenReturns(t *testing.T) {
	var flash CopyFlash
	clicks := 0
	tt := ui.NewTester(func() {
		CodeBlock("go build ./...", func() { clicks++ }, &flash)
	}, 420, 120)
	tt.SetLocale("en-US")
	tt.Frame()
	before := tt.Image()
	if err := tt.Click("Copy"); err != nil {
		t.Fatalf("click Copy: %v", err)
	}
	if clicks != 1 {
		t.Fatalf("Copy ran %d times", clicks)
	}
	if !flash.shown().Peek() {
		t.Fatal("the copied check did not show")
	}
	if _, ok := tt.AccessNamed("Copy"); !ok {
		t.Fatal("the copy button lost its accessible name")
	}
	checked := tt.Image()
	tt.Advance(2 * time.Second)
	if flash.shown().Peek() {
		t.Fatal("the copied check stayed after its moment")
	}
	if tt.Timers() != 0 {
		t.Fatalf("%d timers still set", tt.Timers())
	}
	// The check draws something else than the copy icon, which comes back.
	r, _ := tt.Find("Copy")
	if samePixels(before, checked, r) {
		t.Fatal("the button looks the same with its check")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// samePixels reports whether a and b are alike inside r.
func samePixels(a, b *image.RGBA, r ui.Rect) bool {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}
