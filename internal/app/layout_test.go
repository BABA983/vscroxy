package app

import (
	"image"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func layoutSizes(t *testing.T, check func(t *testing.T, width, height float32)) {
	t.Helper()
	t.Run("standard", func(t *testing.T) { check(t, 1280, 800) })
	t.Run("minimum", func(t *testing.T) { check(t, mainWindowMinWidth, mainWindowMinHeight) })
}

// Only synthetic scenes opt in. Register after newTester so the failing
// frame is still available before Close, without advancing the window.
func newLayoutTester(t *testing.T, view func(), width, height float32) *ui.Tester {
	t.Helper()
	tt := newTester(t, view, width, height)
	if dir := os.Getenv("VSCROXY_UI_FAILURE_DIR"); dir != "" {
		t.Cleanup(func() {
			if !t.Failed() {
				return
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Errorf("creating UI failure directory: %v", err)
				return
			}
			out, err := os.MkdirTemp(dir, strings.ReplaceAll(t.Name(), "/", "-")+"-")
			if err != nil {
				t.Errorf("creating UI failure case: %v", err)
				return
			}
			writeFeatureScreenshot(t, out, "frame.png", tt.Image())
			t.Logf("UI failure: %s/frame.png", out)
		})
	}
	return tt
}

func layoutRect(t *testing.T, tt *ui.Tester, frame *image.RGBA, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(frame.Bounds().Dx()) || r.Y+r.H > float32(frame.Bounds().Dy()) {
		t.Fatalf("%q missing or outside %v: %+v", label, frame.Bounds(), r)
	}
	return r
}
