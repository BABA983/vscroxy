package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSmallWindowReachesEverything presses Tab through every scene in the
// smallest window. Whatever takes the keyboard has to show: a part squeezed to
// nothing by the rows above it can be neither read nor scrolled to, and only a
// short window tells. uikit.FillScroll is the layout that keeps such a part.
// It has to be read out too.
func TestSmallWindowReachesEverything(t *testing.T) {
	snapshotUTC(t)
	for _, state := range snapshotStates(t) {
		t.Run(state.name, func(t *testing.T) {
			tt := snapshotTester(t, state, false, mainWindowMinWidth, mainWindowMinHeight, "right")
			for _, hidden := range unreachable(tt) {
				t.Error(hidden)
			}
		})
	}
}

// unreachable lists what Tab focuses in tt without bringing it into view or
// without assistive technology being told.
func unreachable(tt *ui.Tester) []string {
	type stop struct {
		role  ui.AccessRole
		name  string
		place int
	}
	focused := func() (ui.AccessInfo, []ui.AccessInfo) {
		all := tt.AccessAll()
		for i, a := range all {
			if a.Focused {
				return a, all[i+1:]
			}
		}
		return ui.AccessInfo{}, nil
	}
	stopOf := func(a ui.AccessInfo) stop { return stop{a.Role, a.Name, a.PosInSet} }
	seen := map[stop]int{}
	var last stop
	var hidden []string
	for range 200 {
		tt.Key(0, ui.KeyTab)
		tt.Frame() // A row's actions show once one of them has the focus.
		a, after := focused()
		if stopOf(a) == (stop{}) {
			// A button, a tab or a tree's row is read as one, so a control
			// inside it takes the focus in silence: TabStop(false) leaves
			// such a control to the pointer.
			unread := fmt.Sprintf("what Tab focuses after %q is not read to assistive technology", last.name)
			if !slices.Contains(hidden, unread) {
				hidden = append(hidden, unread)
			}
			continue
		}
		if stopOf(a) == last {
			// A code editor keeps Tab for its text. Step over it, and come
			// back to what follows with the keyboard, which scrolls to it.
			for _, next := range after {
				if next.Focusable && !next.Disabled && next.Name != "" && next.Name != a.Name && tt.Focus(next.Name) == nil {
					tt.Key(0, ui.KeyTab)
					tt.Key(ui.Shift, ui.KeyTab)
					break
				}
			}
			tt.Frame()
			if a, _ = focused(); stopOf(a) == last {
				break
			}
		}
		last = stopOf(a)
		seen[last]++
		if seen[last] > 3 {
			break // Tab has been round the window.
		}
		if seen[last] > 1 || a.Role == ui.RoleSplitter || shows(tt, a) {
			continue
		}
		hidden = append(hidden, fmt.Sprintf("%q (role %v) takes the focus but shows only %.0f by %.0f points", a.Name, a.Role, a.Bounds.W, a.Bounds.H))
	}
	return hidden
}

// shows reports whether enough of the focused element can be brought into view
// to use it: a line of small text for a button or a link, and nearly the height
// of the smallest field for what holds text, a choice or rows. Focus brings a
// field into view by its caret's line, so the rest of it may need the wheel.
func shows(tt *ui.Tester, a ui.AccessInfo) bool {
	const line, field = 12, 20
	if a.Bounds.W < line || a.Bounds.H < line {
		return false
	}
	switch a.Role {
	case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleList:
	default:
		return true
	}
	at := ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2}
	for scrolled := 0; a.Bounds.H < field && scrolled < field; scrolled += 4 {
		tt.Scroll(at, 0, 4)
		tt.Frame()
		for _, now := range tt.AccessAll() {
			if now.Focused {
				a = now
			}
		}
	}
	return a.Bounds.H >= field
}
