package app

import "github.com/egoist/mygo/ui"

// step is how a test shows a change it made to the model by hand: it ticks
// the model's clock, as a handler does, and draws the next frame. A test
// that only drives the window through tt (clicks, keys, typing) needs
// tt.Frame alone; the handlers tick the clock themselves.
func step(tt *ui.Tester) {
	changed()
	tt.Frame()
}
