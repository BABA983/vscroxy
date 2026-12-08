package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// newTester makes a window for a test and closes it when the test ends. A
// Tester's view reads signals that outlive the test, as the app's modelRev;
// MyGo keeps the window alive until Close, so without it every Tester of the
// package would keep waking its bindings, and its text system, for the rest
// of the run (docs/ui/testing.md, "Closing a tester").
func newTester(t testing.TB, view func(), width, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		// The window's own context, which step posts through: a view that
		// does not use a.view still has to be the one a tick reaches.
		lastWindow.Store(ui.Current())
		view()
	}, width, height)
	t.Cleanup(tt.Close)
	return tt
}

// setLocale sets tt's interface language until the test ends. A Tester's
// language is the process's for the app's catalogs (i18n.Locale) until
// SetLocale("") or the next Tester, so a test that sets one puts it back:
// a later test may read a catalog before it makes a Tester of its own.
func setLocale(t testing.TB, tt *ui.Tester, tag string) {
	t.Helper()
	tt.SetLocale(tag)
	t.Cleanup(func() { tt.SetLocale("") })
}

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
