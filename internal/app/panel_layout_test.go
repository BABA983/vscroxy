package app

import (
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestRequestSplitDragKeepsLayoutUntilRelease(t *testing.T) {
	for _, grip := range []string{"sidebar", "editor", "right"} {
		t.Run(grip, func(t *testing.T) {
			a := workspaceApp()
			a.addDocument(a.requests[0], "")
			a.rightSidebar.open = grip == "right"
			tt := newTester(t, a.view, 1660, 940)
			tt.Frame()
			tt.Frame()
			pane := a.editorReqPane
			start := pane.Bounds()
			p := ui.Point{X: start.X + start.W, Y: start.Y + start.H/2}
			dx := float32(-220)
			switch grip {
			case "sidebar":
				p.X, dx = a.sidebarWidth+1, 230
			case "right":
				p.X = 1660 - a.rightSidebar.width
			}
			tt.Press(p, 0)
			rev := a.builds
			for range 5 {
				p.X += dx / 5
				tt.MoveTo(p)
				tt.Frame()
				if !pane.Valid() || a.builds != rev || !a.workbench.resizing.Peek() {
					t.Fatal("drag lost its pane or published an intermediate layout")
				}
			}
			if pane.Bounds().W >= start.W-40 {
				t.Fatalf("pane did not follow the pointer: %v → %v", start, pane.Bounds())
			}
			tt.Release(p)
			tt.Frame()
			if a.workbench.resizing.Peek() || a.builds == rev {
				t.Fatal("release did not publish the new layout")
			}
		})
	}
}

func TestPanelCommandsStayLocal(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	tt.Frame()
	before := a.builds
	a.toggleConsole()
	tt.Frame()
	if !tt.HasText(locales.MaximizeBottomPanel()) {
		t.Fatal("console did not open")
	}
	a.togglePanelSize()
	tt.Frame()
	if !tt.HasText(locales.RestoreBottomPanel()) {
		t.Fatal("maximize did not update the panel actions")
	}
	a.toggleConsole()
	tt.Frame()
	if tt.HasText(locales.RestoreBottomPanel()) || a.bottom.maximized.Peek() || a.builds != before {
		t.Fatalf("closing should reset only panel state: workspace updates %d", a.builds-before)
	}
}

func TestPanelLayoutBottomJunction(t *testing.T) {
	for _, name := range []string{"capture", "request"} {
		t.Run(name, func(t *testing.T) {
			a := workspaceApp()
			if name == "request" {
				a.addDocument(a.requests[0], "")
			}
			a.toggleConsole()
			tt := newTester(t, a.view, 1560, 1000)
			setLocale(t, tt, "en-US")
			joint := func() ui.Point {
				t.Helper()
				tt.Frame()
				tt.Frame()
				for _, node := range tt.AccessAll() {
					r := node.Bounds
					if node.Name == "Divider" && r.H > r.W {
						return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H}
					}
				}
				t.Fatal("no vertical divider")
				return ui.Point{}
			}
			drag := func(p ui.Point) ui.Point {
				tt.MoveTo(p)
				tt.Press(p, 0)
				rev := a.builds
				p.X += 62
				p.Y -= 41
				tt.MoveTo(p)
				tt.Frame()
				if a.builds != rev {
					t.Fatal("moving the bottom edge invalidated the workspace")
				}
				return p
			}
			start := joint()
			drag(start)
			tt.CancelPress()
			if got := joint(); got != start || a.workbench.resizing.Peek() {
				t.Fatalf("cancel left junction at %v, want %v and no active drag", got, start)
			}
			tt.Release(drag(ui.Point{X: start.X + 100, Y: start.Y}))
			if got := joint(); got.X != start.X || got.Y != start.Y-41 {
				t.Fatalf("plain edge moved %v to %v", start, got)
			}
			tt.Release(drag(joint()))
			got := joint()
			if got.X < start.X+61 || got.X > start.X+63 || got.Y != start.Y-82 {
				t.Fatalf("junction moved %v to %v", start, got)
			}
			tt.ClickCount(got, 2)
			if reset := joint(); reset != start {
				t.Fatalf("double click restored %v, want %v", reset, start)
			}
		})
	}
}

func TestPanelAlignmentPreservesPreferredSize(t *testing.T) {
	a := workspaceApp()
	a.restorePanelLayout(settings{PanelHeight: 382})
	a.openProblems()
	tt := newTester(t, a.view, 1560, 1000)
	setLocale(t, tt, "en-US")
	panel := func() ui.Rect {
		t.Helper()
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find(locales.BottomPanelName() + ": " + locales.Problems())
		if !ok {
			t.Fatal("missing Problems tab")
		}
		return r
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	center := panel()
	click(locales.WideBottomPanel())
	wide := panel()
	if wide.X >= center.X || wide.Y != center.Y {
		t.Fatalf("center %v, wide %v", center, wide)
	}
	click(locales.MaximizeBottomPanel())
	if full := panel(); full.Y >= wide.Y {
		t.Fatalf("maximized %v, wide %v", full, wide)
	}
	click(locales.RestoreBottomPanel())
	tt.Resize(1100, 540)
	panel()
	if v := a.currentSettings(); !v.PanelWide || v.PanelHeight != 382 {
		t.Fatalf("saved wide=%v height=%v", v.PanelWide, v.PanelHeight)
	}
	tt.Resize(1560, 1000)
	if got := panel(); got != wide {
		t.Fatalf("restored %v, want %v", got, wide)
	}
	click(locales.CenterBottomPanel())
	if got := panel(); got != center {
		t.Fatalf("recentered %v, want %v", got, center)
	}
	title := ui.Point{X: 700, Y: center.Y + center.H/2}
	tt.ClickAt(title)
	tt.ClickCount(title, 2)
	if got := panel(); got.Y >= center.Y {
		t.Fatal("double-clicking the title did not maximize")
	}
	click(locales.Close())
	a.openProblems()
	step(tt)
	if got := panel(); got != center {
		t.Fatalf("reopened %v, want %v", got, center)
	}
}

func TestPanelLayoutSidebarJunctionLimits(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	a.rightSidebar.open = true
	a.toggleConsole()
	// Under 884 points the page is narrower than its minimum.
	tt := newTester(t, a.view, 870, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()
	if grip, ok := tt.Find(locales.ResizeBottomPanel()); !ok || grip.W != 870 || a.bottom.wide.Peek() {
		t.Fatalf("narrow panel %v, saved wide=%v", grip, a.bottom.wide.Peek())
	}
	tt.Resize(1560, 1000)
	tt.Frame()
	tt.Frame()
	for _, wide := range []bool{false, true} {
		if wide {
			if err := tt.Click(locales.WideBottomPanel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		for _, x := range []float32{221, 1280} {
			grip, ok := tt.Find(locales.ResizeBottomPanel())
			if !ok {
				t.Fatal("missing grip")
			}
			p := ui.Point{X: x, Y: grip.Y + grip.H/2}
			tt.Press(p, 0)
			p.X += 100
			p.Y -= 33
			tt.MoveTo(p)
			tt.Release(p)
			tt.Frame()
			if a.bottom.height != 333 || x == 221 && a.sidebarWidth != 320 || x == 1280 && a.rightSidebar.width != 220 {
				t.Fatalf("wide=%v x=%v: left=%v right=%v height=%v", wide, x, a.sidebarWidth, a.rightSidebar.width, a.bottom.height)
			}
			if x == 1280 {
				p.X = 1340
			}
			tt.ClickCount(p, 2)
			tt.Frame()
			if a.bottom.height != 0 || a.sidebarWidth != 220 || a.rightSidebar.width != 280 {
				t.Fatalf("failed to reset junction at %v", p)
			}
		}
	}
}
