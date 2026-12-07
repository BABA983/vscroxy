package app

import "github.com/egoist/mygo/ui"

// step is how a test shows a change it made to the model by hand: it ticks
// the model's clock, as a handler does, and draws the next frame. A test
// that only drives the window through tt (clicks, keys, typing) needs
// tt.Frame alone; the handlers tick the clock themselves.
//
// The tick is posted to the window last mounted, so it runs as a handler
// does: with the window current, its writes batched, and what they wake
// settled before the frame draws.
func step(tt *ui.Tester) {
	if c := lastWindow.Load(); c != nil {
		c.Post(changed)
	} else {
		changed()
	}
	tt.Frame()
}

// pickMenu chooses an item of the menu showing, after the submenus it is
// in. The app draws its menus in the window (ui.PopoverMenus), which
// tt.ChooseMenuItem does not reach: it reads the system's menu only.
func pickMenu(tt *ui.Tester, path ...string) error {
	for _, label := range path {
		if err := tt.Click(label); err != nil {
			return err
		}
		tt.Frame()
	}
	return nil
}
