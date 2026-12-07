package app

import "github.com/egoist/mygo/ui"

// clickVisible scrolls the pane at (x, y) from its top until name has a
// visible area, then clicks it. Forms and Settings are taller than the
// tester in some cases; a fixed scroll distance depends on unrelated rows.
func clickVisible(tt *ui.Tester, x, y float32, name string) error {
	tt.Scroll(ui.Point{X: x, Y: y}, 0, -1e6)
	tt.Frame()
	var err error
	for range 40 {
		if err = tt.Click(name); err == nil {
			return nil
		}
		tt.Scroll(ui.Point{X: x, Y: y}, 0, 120)
		tt.Frame()
	}
	return err
}
