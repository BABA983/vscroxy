package app

import "github.com/egoist/mygo/ui"

// zoomLevels are the sizes View › Zoom In steps through, from 80% to 200%:
// the release gate's seven sizes around the actual size.
var zoomLevels = []float32{0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

// zoomFactor is the zoom to show: zero has never been set, and is 100%.
func (a *app) zoomFactor() float32 {
	if a.zoom <= 0 {
		return 1
	}
	return a.zoom
}

// applyZoom gives the window's content the saved zoom. A window that never
// chose one keeps what it has, so a Tester's SetZoom still measures a layout
// no command has touched.
func (a *app) applyZoom(c *ui.Context) {
	if a.zoom > 0 {
		c.SetZoom(a.zoom)
	}
}

// setZoom saves and shows a zoom level. The settings file keeps it for the
// next launch, as every other layout choice is kept.
func (a *app) setZoom(level float32) {
	if level == a.zoomFactor() && a.zoom > 0 {
		return
	}
	a.zoom = level
	a.bypassSettingsSave()
	_ = a.persistSettings()
	a.invalidate()
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}

// stepZoom moves to the next or previous level, and stops at either end:
// Zoom In at 200% stays there, as a browser's does.
func (a *app) stepZoom(delta int) {
	at := 0
	for i, level := range zoomLevels {
		if level <= a.zoomFactor() {
			at = i
		}
	}
	a.setZoom(zoomLevels[min(max(at+delta, 0), len(zoomLevels)-1)])
}
