package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

var testWindows = make(map[*ui.Tester]*ui.Context)

// Standalone components get their own publication boundary. Full windows
// replace it with the workspace they belong to.
func newTester(t testing.TB, view func(), width, height float32) *ui.Tester {
	t.Helper()
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		new(workspaceUpdates).mount(nil)
		view()
	}, width, height)
	testWindows[tt] = c
	t.Cleanup(func() { delete(testWindows, tt) })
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
func step(tt *ui.Tester) {
	testWindows[tt].Post(changed)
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
