package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// openInspectorWindow moves the capture inspector into its own window. The
// inspector keeps the same state as the docked one, so the table's selection,
// its tabs and the body readers stay in step. Without a main window (headless
// tests) the detached state is enough to exercise the layout.
func (a *app) openInspectorWindow() {
	if a.inspectorWin != nil {
		a.inspectorWin.Focus()
		return
	}
	a.inspectorDetached = true
	a.workbench.focused = false
	if a.win == nil {
		a.invalidate()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.RequestInspector(),
		Width:           900,
		Height:          700,
		MinWidth:        600,
		MinHeight:       420,
		StateKey:        "inspector",
		AutoHideMenuBar: true,
		Content:         ui.View(a.inspectorWindowView),
	})
	a.inspectorWin, a.inspectorFocused = w, true
	w.OnFocus(func() { w.Update(func() { a.inspectorFocused = true }) })
	w.OnBlur(func() { w.Update(func() { a.inspectorFocused = false }) })
	w.OnClosed(func() {
		if a.win != nil {
			a.win.Update(func() {
				if a.inspectorWin == w {
					a.dockInspector()
				}
			})
			return
		}
		if a.inspectorWin == w {
			a.dockInspector()
		}
	})
	a.invalidate()
}

// closeInspectorWindow is the Dock action: the inspector returns to the main
// window, and its window closes through OnClosed.
func (a *app) closeInspectorWindow() {
	if a.inspectorWin != nil {
		a.inspectorWin.Close()
		return
	}
	a.dockInspector()
}

func (a *app) dockInspector() {
	a.inspectorWin, a.inspectorDetached, a.inspectorFocused = nil, false, false
	a.invalidate()
}

// inspectorWindowView is the detached inspector: the same panes as the docked
// one, with its own Dock action in the header.
func (a *app) inspectorWindowView() {
	c := ui.Current()
	a.applyZoom()
	dark := a.appearance == "dark" || a.appearance == "" && c.Theme().Dark
	c.SetTheme(uikit.Theme(dark))
	c.SetMenuPresentation(ui.PopoverMenus)
	t := c.Theme()
	a.inspectorInWindow = true
	defer func() { a.inspectorInWindow = false }()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Role(ui.RoleMain).Label(locales.RequestInspector()).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(uikit.HeightBar), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			uikit.Glyph(detachIcon)
			uikit.Body(locales.RequestInspector()).Grow(1)
			if uikit.Tip(uikit.SecondaryButton(locales.DockInspector()).Label(locales.DockInspector()), locales.DockInspectorHint()).Clicked() {
				a.closeInspectorWindow()
			}
		})
		ui.Divider()
		a.detailInWindow()
	})
}
