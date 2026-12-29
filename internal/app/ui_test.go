package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"image"
	"image/png"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"
)

// openResponseBody makes the response pane's body the visible inspector tab, as
// a person gets it by choosing Body.
func openResponseBody(a *app) {
	a.inspect.tab[1] = resViewBody
	a.inspect.ready = true
}

// clickLabel clicks the center of the text or label s without MyGo's
// target check. A field's label can overlap the control it names, and the
// click is the label's activation either way.
func clickLabel(tt *ui.Tester, s string) error {
	r, ok := tt.Find(s)
	if !ok {
		return fmt.Errorf("no element shows %q", s)
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	return nil
}

// App menus are drawn in the window, including each opened submenu.
// saveAsExample opens the response header's Save Response menu, where the
// action lives, or the pane's ⋯ when a narrow row keeps it there.
func saveAsExample(t *testing.T, tt *ui.Tester) {
	t.Helper()
	// A response the test put on screen gives its pane the divider's room on
	// one frame and the pane lays its header out on the next.
	tt.Frame()
	if err := tt.Click(locales.SaveResponse()); err == nil {
		tt.Frame()
		if err := tt.Click("Save as example"); err == nil {
			return
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save as example"); err != nil {
		t.Fatal(err)
	}
}

// dismissToasts clears the notifications over the pane a test works on. A
// toast on its way out still shows its text but takes no input, so one that
// will not take the click is waited for instead.
func dismissToasts(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for range 3 {
		if _, ok := tt.Find("Dismiss notification"); !ok {
			return
		}
		if err := tt.Click("Dismiss notification"); err == nil {
			tt.Advance(250 * time.Millisecond)
			continue
		}
		tt.Advance(250 * time.Millisecond)
	}
}

func chooseMenu(tt *ui.Tester, path ...string) error {
	// The app draws its menus in the window, a frame after the click that
	// opens them, one level per step of the path: click the item itself.
	for _, label := range path {
		// A menu is made the frame it opens and sized the one after: the
		// item is found and can be clicked a frame later.
		tt.Frame()
		tt.Frame()
		if _, found := tt.Find(label); !found {
			return fmt.Errorf("menu item %q is not shown", label)
		}
		if err := tt.Click(label); err == nil {
			continue
		}
		// A menu taller than the window scrolls: bring the item into the
		// window and click it there, as the wheel would.
		if err := scrollMenuItem(tt, label); err != nil {
			return err
		}
	}
	return nil
}

// clickInPage clicks a control of a scrolling page, turning the page toward
// it when it sits past the window's edge.
func clickInPage(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err == nil {
		return
	}
	root, ok := tt.Find("Main window")
	if !ok {
		t.Fatalf("no window to scroll %q in", label)
	}
	bottom := root.Y + root.H
	for range 10 {
		r, found := tt.Find(label)
		if !found {
			t.Fatalf("%q is not shown", label)
		}
		dy := float32(200)
		if r.Y < root.Y {
			dy = -200
		}
		// A point above (or below) the control, inside the page and window.
		y := min(max(r.Y-40, root.Y+10), bottom-30)
		tt.Scroll(ui.Point{X: r.X + 10, Y: y}, 0, dy)
		tt.Frame()
		if err := tt.Click(label); err == nil {
			return
		}
	}
	t.Fatalf("%q cannot be reached", label)
}

// clickChip clicks a condition chip, scrolling the strip inside the search
// field when the chip sits past its edge, as the wheel would.
func clickChip(tt *ui.Tester, label string) error {
	if err := tt.Click(label); err == nil {
		return nil
	}
	for range 10 {
		r, found := tt.Find(label)
		if !found {
			return fmt.Errorf("no chip %q", label)
		}
		shown, _ := tt.AccessNamed(label)
		// Clicking presses the chip's middle: it is enough that the middle
		// shows, not the whole chip.
		center := r.X + r.W/2
		if shown.Bounds.W > 0 && center >= shown.Bounds.X && center <= shown.Bounds.X+shown.Bounds.W {
			if err := tt.Click(label); err == nil {
				return nil
			}
		}
		// Turn the strip toward the middle: a chip added later leaves the
		// earlier ones behind its start.
		dx := float32(60)
		if center < shown.Bounds.X {
			dx = -60
		}
		// The strip ends where the search input begins: a point just before
		// the input is inside the strip, however far the chip sits past it.
		x := max(0, r.X-20)
		if input, found := tt.Find("Search traffic"); found {
			x = max(0, input.X-10)
		}
		tt.Scroll(ui.Point{X: x, Y: r.Y + r.H/2}, dx, 0)
		tt.Frame()
	}
	return tt.Click(label)
}

// scrollMenuItem scrolls the drawn menu showing label until the item is
// inside the window, then clicks it.
func scrollMenuItem(tt *ui.Tester, label string) error {
	root, ok := tt.Find("Main window")
	if !ok {
		return fmt.Errorf("no window to scroll %q in", label)
	}
	bottom := root.Y + root.H
	for range 12 {
		r, found := tt.Find(label)
		if !found {
			return fmt.Errorf("menu item %q is not shown", label)
		}
		if r.H > 0 && r.Y >= root.Y && r.Y+r.H <= bottom {
			return tt.Click(label)
		}
		// A point inside the panel above the item: the panel is the top
		// layer, so the wheel there turns its own scroll.
		y := min(max(r.Y-40, root.Y+8), bottom-20)
		tt.Scroll(ui.Point{X: r.X + 8, Y: y}, 0, 120)
		tt.Frame()
	}
	return tt.Click(label)
}

// choosePaneView picks a view from a pane's row when it fits there, else
// opens More and picks it from the views the row keeps out.
func choosePaneView(t *testing.T, tt *ui.Tester, pane, label string) {
	t.Helper()
	dismissToasts(t, tt)
	if err := tt.Click(pane + ": " + label); err == nil {
		return
	}
	if i := strings.LastIndexByte(label, ' '); i > 0 {
		if err := tt.Click(pane + ": " + label[:i]); err == nil {
			return
		}
	}
	if err := tt.Click(pane + " options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The pointer stays where the More button was, and a submenu item can
	// open under it. Move onto a top-level item before choosing by label, so
	// the submenu closes and the top-level menu is current.
	for _, anchor := range []string{"Scripts", "Decode…", "Open request runs", "Cookies"} {
		if r, ok := tt.Find(anchor); ok {
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			break
		}
	}
	tt.Frame()
	if err := pickMenu(tt, menuLabel(tt, label)); err != nil {
		t.Fatal(err)
	}
}

// menuLabel is the label as the menu shows it: a view with a count of its
// own says "Examples 2". Look only at the menu, not at page text that happens
// to start with the same word, such as a request named "Console request".
func menuLabel(tt *ui.Tester, label string) string {
	// The app draws its menus in the window: an item that carries a count,
	// as "Examples 2", is found among what the window shows. A name that
	// is the label itself wins over one that only starts with it.
	if _, ok := tt.Find(label); ok {
		return label
	}
	for _, info := range tt.AccessAll() {
		if s := info.Name; strings.HasPrefix(s, label+" ") {
			return s
		}
	}
	return label
}

// chooseBodyFormat picks a representation from the pane's format menu.
func chooseBodyFormat(t *testing.T, tt *ui.Tester, side, mode string) {
	t.Helper()
	label := "Response body format"
	if side == "request" {
		label = "Request body format"
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, mode); err != nil {
		t.Fatal(err)
	}
}

// The shell paints every part of the window, title bar and the gutters between
// the cards included: a clear root let the desktop's wallpaper through them,
// which read as a different color on the top of the window.
func TestShellPaintsItsOwnSurfaceOverTheWindowMaterial(t *testing.T) {
	for _, material := range []bool{false, true} {
		a := workspaceApp()
		tt := newTester(t, a.view, 1280, 800)
		tt.SetVibrancy(material)
		im := tt.Image()
		for _, at := range []struct {
			name string
			x, y int
		}{{"title bar", 640, 10}, {"sidebar", 200, 30}, {"gutter", 221, 400}, {"content", 900, 700}} {
			if alpha := im.RGBAAt(at.x, at.y).A; alpha != 255 {
				t.Fatalf("material=%t: %s alpha %d, want an opaque surface", material, at.name, alpha)
			}
		}
	}
}

func TestShellKeepsItsControlsInsideTheWindow(t *testing.T) {
	for _, width := range []int{960, 1280} {
		for _, scale := range []float32{1, 2} {
			for _, bar := range []ui.TitleBar{{}, {Height: 48, Left: 76}, {Height: 44, Right: 192}} {
				a := workspaceApp()
				tt := newTester(t, a.view, float32(width), 800)
				tt.SetScale(scale)
				tt.SetTitleBar(bar)
				// Live state is in the footer: the proxy at its start, the
				// notifications at its end. The title bar carries the
				// sidebar switch, the search, the layout and Settings,
				// clear of the window's own controls on either side.
				status, ok := tt.Find("Proxy status")
				if !ok {
					t.Fatal("the proxy lamp is missing")
				}
				bell, ok := tt.Find("Notifications")
				if !ok {
					t.Fatal("the notifications button is missing")
				}
				// The way to every command is a button with the
				// shortcut, not a field.
				field, ok := tt.Find("Search requests, traffic and commands")
				if !ok || !tt.HasText(commandShortcut()) {
					t.Fatalf("the command button is missing its shortcut: %v", field)
				}
				toggle, _ := tt.Find("Hide sidebar")
				settings, _ := tt.Find("Settings")
				// One button switches the layout; its label names the
				// layout a click goes to.
				layout, ok := tt.Find("Stacked layout")
				if !ok {
					layout, _ = tt.Find("Side by side layout")
				}
				footer := float32(800 - uikit.HeightFooter)
				if status.X < 0 || status.Y < footer || bell.Y < footer || bell.X+bell.W > float32(width) || bell.X < status.X {
					t.Fatalf("the proxy and the notifications are not at the footer's ends: %v %v", status, bell)
				}
				if toggle.X < bar.Left || field.X < toggle.X+toggle.W || field.X+field.W > layout.X {
					t.Fatalf("the title bar's start overlaps at width=%d: %v %v %v", width, toggle, field, layout)
				}
				if layout.Y > float32(uikit.HeightBar) || settings.X+settings.W > float32(width)-bar.Right {
					t.Fatalf("the layout and Settings are not inside the title bar's end at width=%d: %v %v", width, layout, settings)
				}
				if field.W < 48 {
					t.Fatalf("the command button is squeezed to %g at width=%d", field.W, width)
				}
			}
		}
	}
}

func TestActiveToolChipsChangeConfigurationInBothWorkspaces(t *testing.T) {
	for _, page := range []page{pageLive, pageRequest} {
		t.Run(fmt.Sprint(page), func(t *testing.T) {
			a := workspaceApp()
			a.page = page
			var err error
			a.srv, err = capture.New("127.0.0.1:0", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = a.srv.Close() })
			a.breakOn, a.throttle, a.upstream = true, presetNamed("3G"), "http://127.0.0.1:8081"
			a.srv.SetBreak(true)
			a.srv.SetThrottle(a.throttle)
			a.srv.SetNoCaching(true)
			if err := a.srv.SetUpstreamConfig(upstream.Settings{Default: a.upstream}, nil); err != nil {
				t.Fatal(err)
			}
			a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "/test", Scenario: "Offline", ScenarioActive: true}}
			if err := a.srv.SetRules(a.rules); err != nil {
				t.Fatal(err)
			}
			a.rulesPath = t.TempDir() // A directory makes saving fail, on every platform.
			// Wide enough for every chip at once: the title bar scrolls
			// them rather than wrapping when more are on than fit.
			tt := newTester(t, a.view, 1440, 800)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click("Active tool: Breakpoints")
			if !a.toolsOpen || a.toolsPage != "rules" {
				t.Fatal("breakpoint chip did not open the rules")
			}
			// The tab strip takes its size on the frame the page opens.
			tt.Frame()
			click("Close tab: Settings")
			click("Disable Scenario: Offline")
			if capture.ActiveScenario(a.rules) != "Offline" || capture.ActiveScenario(a.srv.Rules()) != "Offline" || !tt.HasText("Could not disable scenario") {
				t.Fatal("failed save hid or deactivated the active scenario")
			}
			a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
			click("Disable Scenario: Offline")
			stored, err := capture.LoadRules(a.rulesPath)
			if err != nil || capture.ActiveScenario(stored) != "" || capture.ActiveScenario(a.srv.Rules()) != "" {
				t.Fatalf("scenario chip did not persist the inactive configuration: %v", err)
			}
			for _, label := range []string{"Breakpoints", "3G", "No Caching", "Upstream"} {
				click("Disable " + label)
				if _, found := tt.Find("Active tool: " + label); found {
					t.Fatalf("disabled tool %q still appears active", label)
				}
			}
			if a.breakOn || a.srv.Breaking() || a.throttle.Name != "Off" || a.srv.Throttle().Name != "Off" || a.srv.NoCaching() || a.upstream != "" || a.srv.UpstreamConfig().Default != "" {
				t.Fatal("chip close only hid the tool instead of disabling it")
			}
			// Disappearing and returning chips retain independent identities.
			click("Manage")
			if err := chooseMenu(tt, "Network", "No Caching"); err != nil {
				t.Fatal(err)
			}
			if !a.srv.NoCaching() || !tt.HasText("Active tool: No Caching") {
				t.Fatal("Tools menu could not re-enable caching control")
			}
			click("Disable No Caching")
		})
	}
}

// openDraft opens a captured request as a new request tab linked to it, as
// a tab in COLLECTIONS rather than the capture's document in LIVE.
func openDraft(a *app, f flow) {
	r, err := f.requestDraft()
	if err != nil {
		panic(err)
	}
	r.Source = newDebugSource(f)
	a.addDocument(r, "")
}

// appearanceOf is the explicit appearance a test draws in, whatever the
// system's.
func appearanceOf(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// openSettingsFromBar opens Settings the way the window offers it: the ⋯ menu
// at the title bar's end, which carries it beside the app menu's ⌘, rather
// than a button of its own.
func openSettingsFromBar(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click(locales.Manage()); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, "Open settings…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// The title bar pairs the layout switches across it: the sidebar's at its
// start, the screen's split at its end with one gear, as VS Code's Manage.
// Live state and notifications are the footer's, and the brand is not
// repeated in the chrome. The gear's menu opens Settings and the debugging
// tools, which share one window.
func TestTitleBarKeepsGlobalControlsBehindOneGear(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	gear, ok := tt.Find(locales.Manage())
	if !ok || gear.Y > float32(uikit.HeightBar) {
		t.Fatalf("the title bar has no gear: %+v", gear)
	}
	if wrench, ok := tt.Find("Tools"); ok && wrench.Y < float32(uikit.HeightBar) {
		t.Fatalf("the title bar still has a separate Tools button: %+v", wrench)
	}
	if layout, ok := tt.Find("Stacked layout"); !ok || layout.Y > float32(uikit.HeightBar) || layout.X > gear.X {
		t.Fatalf("the layout switch is not before the gear in the title bar: %+v", layout)
	}
	if bell, ok := tt.Find("Notifications"); !ok || bell.Y < 700 {
		t.Fatalf("the notifications are not in the footer: %+v", bell)
	}
	toggle, ok := tt.Find("Hide sidebar")
	if !ok {
		t.Fatal("the title bar has no sidebar switch")
	}
	if toggle.X >= gear.X {
		t.Fatalf("the sidebar switch sits at %v, not at the bar's start before the gear at %v", toggle.X, gear.X)
	}
	if _, ok := tt.Find("vscroxy"); ok {
		t.Fatal("the title bar repeats the vscroxy brand")
	}
	// Live state is the footer's, not a second thing in the title bar.
	status, ok := tt.Find(locales.ProxyStopped())
	if !ok || status.Y < 700 {
		t.Fatalf("the proxy state is not in the footer: %v (found %t)", status, ok)
	}
	// The menu is drawn in the window: check that it adds each action the
	// gear offers, rather than reading the system's menu, which is empty.
	before := map[string]int{}
	for _, s := range tt.Texts() {
		before[s]++
	}
	if err := tt.Click(locales.Manage()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	shown := map[string]int{}
	for _, s := range tt.Texts() {
		shown[s]++
	}
	for _, label := range []string{locales.CommandPalette(), locales.OpenSettings(), locales.ToolsEllipsis(), locales.DebuggingRules2(), locales.Cookies(), locales.Vault(), locales.ClientSetup(), locales.HttpsDecryption(), locales.Diagnostics()} {
		if shown[label] <= before[label] {
			t.Fatalf("the gear's menu is missing %q: %q", label, tt.Texts())
		}
	}
	// Debugging rules open in the Settings window, on Rules.
	if err := pickMenu(tt, locales.DebuggingRules2()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || !a.toolsOpen || a.toolsPage != "rules" || !tt.HasText(locales.Tools()) {
		t.Fatalf("Debugging rules did not open Settings on Rules: settings=%t tools=%t page=%q", a.settingsOpen, a.toolsOpen, a.toolsPage)
	}
	if tt.HasText(locales.DebuggingTools()) {
		t.Fatal("the tool pages heading still says Debugging tools")
	}
	// A settings category leaves the tool, in the same window.
	if err := tt.Click(locales.SettingsCategory(locales.Proxy())); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.toolsOpen || a.settingsTab != 1 {
		t.Fatalf("choosing Proxy did not show the setting: settings=%t tools=%t tab=%d", a.settingsOpen, a.toolsOpen, a.settingsTab)
	}
}

// The window controls and the shell share one grid, whatever the desktop puts
// where: the title bar is HeightBar tall, every control on its centre line,
// the sidebar switch over the sidebar's first activity icon, the gear clear of
// the window controls, and the footer on the same two columns. The footer has
// no window controls, so its ends never move for them.
func TestTitleBarAndFooterShareOneGrid(t *testing.T) {
	const width, height = 1400, 860
	cases := []struct {
		name string
		bar  ui.TitleBar
	}{
		{"windows", ui.TitleBar{Height: 40, Right: 138, Bottom: 40}},
		{"linux right", ui.TitleBar{Height: 40, Right: 120, Bottom: 40}},
		{"linux left", ui.TitleBar{Height: 40, Left: 100, Bottom: 40}},
		{"macos", ui.TitleBar{Height: 40, Left: 78, Bottom: 27}},
		{"full screen", ui.TitleBar{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			tt := newTester(t, a.view, width, height)
			tt.SetTitleBar(tc.bar)
			tt.Frame()

			toggle, ok := tt.Find(locales.HideSidebar())
			if !ok {
				t.Fatal("the title bar has no sidebar switch")
			}
			activity, ok := tt.Find(locales.Traffic())
			if !ok {
				t.Fatal("the sidebar has no Traffic activity icon")
			}
			search, ok := tt.Find("Search requests, traffic and commands")
			if !ok {
				t.Fatal("the title bar has no command button")
			}
			right, ok := tt.Find(locales.ShowRightSidebar())
			if !ok {
				t.Fatal("the title bar has no right sidebar switch")
			}
			layout, ok := tt.Find(locales.StackedLayout())
			if !ok {
				t.Fatal("the title bar has no layout switch")
			}
			gear, ok := tt.Find(locales.Manage())
			if !ok {
				t.Fatal("the title bar has no gear")
			}
			proxy, ok := tt.Find(locales.ProxyStatus())
			if !ok {
				t.Fatal("the footer has no proxy status")
			}
			bell, ok := tt.Find(locales.Notifications())
			if !ok {
				t.Fatal("the footer has no notifications")
			}

			// HeightBar's centre line: the window controls fill this bar on
			// Windows and centre in it on Linux and macOS.
			for name, r := range map[string]ui.Rect{
				"sidebar switch": toggle, "command button": search,
				"right sidebar switch": right, "layout switch": layout, "gear": gear,
			} {
				if got := r.Y + r.H/2; got != uikit.HeightBar/2 {
					t.Errorf("%s's centre y = %g, want %g on the %d-high bar", name, got, float32(uikit.HeightBar/2), uikit.HeightBar)
				}
			}

			// One left column: the sidebar's activity icon is the reference.
			if tc.bar.Left == 0 {
				if got := toggle.X + toggle.W/2; got != activity.X+activity.W/2 {
					t.Errorf("sidebar switch centre x = %g, want the activity icon's %g", got, activity.X+activity.W/2)
				}
			} else if want := tc.bar.Left + 8; toggle.X != want {
				t.Errorf("sidebar switch starts at x = %g, want %g after the %g window controls", toggle.X, want, tc.bar.Left)
			}

			// The right end clears the window controls by SpaceM, and keeps
			// SpaceL from the window edge when there are none.
			wantGearRight := float32(width) - 12
			if tc.bar.Right > 0 {
				wantGearRight = float32(width) - tc.bar.Right - 8
			}
			if got := gear.X + gear.W; got != wantGearRight {
				t.Errorf("gear's right edge = %g, want %g", got, wantGearRight)
			}
			// The gaps among the right-hand icons stay equal.
			if gap := layout.X - (right.X + right.W); gap != 2 {
				t.Errorf("gap before the layout switch = %g, want 2", gap)
			}
			if gap := gear.X - (layout.X + layout.W); gap != 2 {
				t.Errorf("gap before the gear = %g, want 2", gap)
			}

			// The footer has no window controls: its ends stay on the same
			// columns as the sidebar's icons and the window edge.
			if proxy.X != activity.X {
				t.Errorf("footer's first item starts at x = %g, want the activity icon's %g", proxy.X, activity.X)
			}
			if got := bell.X + bell.W; got != float32(width)-12 {
				t.Errorf("footer's last item ends at x = %g, want %d", got, width-12)
			}
		})
	}
}

// The gear's Tools… item opens the tool pages again, on the last page used,
// and falls back to Rules when no tool has been opened.
func TestGearToolsOpensTheLastToolPage(t *testing.T) {
	a := workspaceApp()
	a.openTools("hosts")
	a.settingsOpen, a.toolsOpen = false, false
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.Manage()); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.ToolsEllipsis()); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || !a.toolsOpen || a.toolsPage != "hosts" {
		t.Fatalf("Tools… opened settings=%t tools=%t page=%q, want Hosts", a.settingsOpen, a.toolsOpen, a.toolsPage)
	}
	a = workspaceApp()
	tt = newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.Manage()); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.ToolsEllipsis()); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || !a.toolsOpen || a.toolsPage != "rules" {
		t.Fatalf("Tools… with no previous page opened settings=%t tools=%t page=%q, want Rules", a.settingsOpen, a.toolsOpen, a.toolsPage)
	}
}

// One search finds settings, the debugging tools and the rules, scripts and
// Host profiles in them by name, and a result opens what it names.
func TestSettingsSearchFindsToolsAndTheirItems(t *testing.T) {
	a := workspaceApp()
	a.rules = []capture.Rule{{Name: "Block admin", Type: capture.RuleBlock, Match: "/admin"}, {Name: "Slow checkout", Type: capture.RuleBlock, Match: "/checkout"}}
	a.openSettings(0)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	a.settingsQuery = "checkout"
	step(tt)
	if _, ok := tt.Find(locales.Rules() + ": Slow checkout"); !ok {
		t.Fatalf("the rule is not a search result: %q", tt.Texts())
	}
	if _, ok := tt.Find(locales.Rules() + ": Block admin"); ok {
		t.Fatal("a rule that does not match is a result")
	}
	if err := tt.Click(locales.Rules() + ": Slow checkout"); err != nil {
		t.Fatal(err)
	}
	if !a.toolsOpen || a.toolsPage != "rules" || !a.ruleUI.open || a.ruleUI.index != 1 || a.settingsQuery != "" {
		t.Fatalf("the result did not open the rule: tools=%t page=%q editing=%d query=%q", a.toolsOpen, a.toolsPage, a.ruleUI.index, a.settingsQuery)
	}
	// A tool's own page is found by its name, beside the settings.
	a.settingsQuery = "host prof"
	step(tt)
	if err := tt.Click(locales.Tools() + ": " + locales.HostProfiles()); err != nil {
		t.Fatalf("Host profiles is not a result: %v %q", err, tt.Texts())
	}
	if !a.toolsOpen || a.toolsPage != "hosts" {
		t.Fatalf("the page result did not open Host profiles: %q", a.toolsPage)
	}
}

// HTTPS reads as encrypted tunnels until this system trusts the CA, and the
// capture screen says so once, under the filter bar, with the certificate to
// install. Putting it away keeps it away.
func TestCaptureSaysHttpsStaysEncryptedUntilTheCertificateIsTrusted(t *testing.T) {
	const banner = "This computer doesn't trust the certificate yet; HTTPS from apps that use the system's trust stays encrypted"
	encryptedOnly := func() *app {
		a := workspaceApp()
		a.flows = []flow{{id: 1, kind: "connect", method: "CONNECT", scheme: "https", host: "api.example.com:443", url: "https://api.example.com:443", status: 200}}
		a.recomputeDecryptedHTTPS()
		a.recount()
		a.applyFilter()
		a.certificate.checked, a.certificate.cert, a.certificate.err = true, nil, errors.New("not trusted")
		return a
	}
	a := encryptedOnly()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText(banner) {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	if err := tt.Click("Install certificate"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.settingsTab != 2 {
		t.Fatalf("Install certificate opened settings page %d, want the HTTPS page", a.settingsTab)
	}
	a.closeSettings()
	step(tt)
	if err := tt.Click("Dismiss the certificate banner"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(banner) || !a.certBannerOff {
		t.Fatal("the banner came back after it was put away")
	}
	// A system that trusts the CA has nothing to say.
	trusted := encryptedOnly()
	trusted.certificate.cert, trusted.certificate.err = &x509.Certificate{}, nil
	tt = newTester(t, trusted.view, 1280, 800)
	tt.Frame()
	if tt.HasText(banner) {
		t.Fatal("a trusted certificate still shows the banner")
	}
}

// A decrypted HTTPS exchange means the proxy is reading HTTPS for the client
// on screen, even when this system does not trust the CA: the banner would be
// false there. It returns when a capture holds no decrypted HTTPS exchange.
func TestCaptureHidesTheCertificateBannerForDecryptedHttps(t *testing.T) {
	banner := func(tt *ui.Tester) bool {
		return tt.HasText("This computer doesn't trust the certificate yet; HTTPS from apps that use the system's trust stays encrypted")
	}
	a := workspaceApp()
	a.certificate.checked, a.certificate.cert, a.certificate.err = true, nil, errors.New("not trusted")
	a.flows = []flow{{id: 1, method: "GET", scheme: "https", host: "httpbin.org", path: "/json", url: "https://httpbin.org/json", status: 200}}
	a.recomputeDecryptedHTTPS()
	a.recount()
	a.applyFilter()
	if !a.hasDecryptedHTTPS {
		t.Fatal("a decrypted HTTPS flow did not set the capture flag")
	}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if banner(tt) {
		t.Fatalf("a decrypted HTTPS flow still shows the certificate banner: %q", tt.Texts())
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	setLocale(t, tt, "zh-Hans")
	a.flows = []flow{{id: 1, kind: "connect", method: "CONNECT", scheme: "https", host: "httpbin.org:443", url: "https://httpbin.org:443", status: 200}}
	a.recomputeDecryptedHTTPS()
	a.recount()
	a.applyFilter()
	step(tt)
	if !tt.HasText("这台电脑尚未信任此证书；使用系统信任的应用，其 HTTPS 流量仍保持加密。") {
		t.Fatalf("no Chinese banner: %q", tt.Texts())
	}
	a.flows = append(a.flows, flow{id: 2, method: "GET", scheme: "https", host: "httpbin.org", path: "/json", url: "https://httpbin.org/json", status: 200})
	a.recomputeDecryptedHTTPS()
	a.recount()
	a.applyFilter()
	step(tt)
	if tt.HasText("这台电脑尚未信任此证书；使用系统信任的应用，其 HTTPS 流量仍保持加密。") {
		t.Fatalf("the banner returned beside a decrypted flow: %q", tt.Texts())
	}
}

// The banner reads the capture's decrypted-HTTPS flag: clearing the capture
// resets it, and the untrusted-certificate banner comes back without a frame
// walking the flows.
func TestCertificateBannerFollowsTheDecryptedFlagAfterClear(t *testing.T) {
	const banner = "This computer doesn't trust the certificate yet; HTTPS from apps that use the system's trust stays encrypted"
	a := workspaceApp()
	a.certificate.checked, a.certificate.cert, a.certificate.err = true, nil, errors.New("not trusted")
	a.flows = []flow{{id: 1, method: "GET", scheme: "https", host: "httpbin.org", path: "/json", url: "https://httpbin.org/json", status: 200}}
	a.recomputeDecryptedHTTPS()
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !a.hasDecryptedHTTPS || tt.HasText(banner) {
		t.Fatalf("the decrypted flag is %v, banner %v", a.hasDecryptedHTTPS, tt.HasText(banner))
	}
	a.clearCaptured()
	step(tt)
	if a.hasDecryptedHTTPS {
		t.Fatal("Clear left the decrypted HTTPS flag set")
	}
	if !tt.HasText(banner) {
		t.Fatalf("the banner did not return after Clear: %q", tt.Texts())
	}
}

func workspaceApp() *app {
	a := &app{chosen: ui.NewSet[int](),
		filter: "all", sidebarWidth: 220, tablePercent: 56,
		// Tester builds have no native main loop for MyGo.RunOnMain to
		// dispatch to; run the deferred work here instead of stranding it.
		quitOnMain:     func(fn func()) { fn() },
		collectionOpen: make(map[string]*ui.Signal[bool]), icons: make(map[string]ui.ImageSource),
		detailFor: -1, frames: make(map[int][]frame), workbench: desktopWorkbench{layout: "right"},
		flows: []flow{
			{id: 1, method: "GET", scheme: "https", host: "api.example.com", path: "/projects", url: "https://api.example.com/projects", status: 200, process: "Browser", reqHeader: http.Header{"Accept": {"application/json"}}, respHeader: http.Header{"Content-Type": {"application/json"}}, resBody: `{"projects":[]}`},
			{id: 2, method: "POST", scheme: "https", host: "api.example.com", path: "/login", url: "https://api.example.com/login", status: 401, process: "Browser"},
		},
		requests: []savedRequest{{Name: "List projects", Collection: "Workspace/API", Method: "GET", URL: "https://api.example.com/projects", Pre: `pm.request.headers.upsert("Accept", "application/json")`}},
	}
	watchApp(a)
	// A tester has no desktop to ask for an app's icon, and a flow with an
	// executable path would block waiting for the main loop. Tests that check
	// icons set their own lookup.
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.initProblems()
	a.recount()
	a.applyFilter()
	return a
}

func TestBreakpointDialogValidatesEditsAndKeepsOriginalActionReachable(t *testing.T) {
	a := workspaceApp()
	a.bp = &capture.Breakpoint{ID: 1, Method: "POST", URL: "https://api.example.com/login"}
	a.bpOpen, a.bpMethod, a.bpURL = true, "POST", a.bp.URL
	a.bpHeaders, a.bpAbort = "Authorization: Bearer old", "502 Bad Gateway"
	a.inform("Previous breakpoint continued")
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Breakpoint headers"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("Breakpoint headers") {
		t.Fatal("Escape took focus from the paused request's headers")
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("broken header")
	if !tt.HasText("Header line 1 must be a valid Name: Value pair.") {
		t.Fatalf("missing validation: %q", tt.Texts())
	}
	if err := tt.Click("Apply & continue"); err != nil {
		t.Fatal(err)
	}
	if a.bp == nil {
		t.Fatal("invalid headers were silently applied")
	}
	tt.Key(0, ui.KeyEscape)
	if a.bp == nil || !a.bpOpen {
		t.Fatal("Escape aborted a live request")
	}
	if err := tt.Click("Continue original"); err != nil {
		t.Fatal(err)
	}
	if a.bp != nil {
		t.Fatal("could not discard invalid edits and continue original")
	}
}

func TestBreakpointQueryFormAndRawTextWriteBackToTheSameMessage(t *testing.T) {
	rowText := func(rows []request.Field) string {
		var parts []string
		for _, r := range rows {
			parts = append(parts, r.Name+"="+r.Value)
		}
		return strings.Join(parts, ";")
	}
	base, rows, ok := splitQuery("https://api.example.com/search?q=a+b&tag=x%26y&tag=2&empty=")
	if !ok || base != "https://api.example.com/search" || rowText(rows) != "q=a b;tag=x&y;tag=2;empty=" {
		t.Fatalf("query split into %q %q, ok %v", base, rowText(rows), ok)
	}
	if got := encodeRows(rows); got != "q=a+b&tag=x%26y&tag=2&empty=" {
		t.Fatalf("query written back as %q", got)
	}
	if _, _, ok := splitQuery("https://api.example.com/?a=%zz"); ok {
		t.Fatal("an invalid escape should stay as text")
	}
	if got := encodeRows([]request.Field{{Name: "off", Value: "1", Disabled: true}, {}, {Name: "on", Value: "1"}}); got != "on=1" {
		t.Fatalf("unchecked and empty rows should not be sent: %q", got)
	}

	a := workspaceApp()
	a.bp = &capture.Breakpoint{Phase: capture.PhaseRequest, Method: "POST", URL: "https://api.example.com/search?q=a+b", Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: "name=a+b&x=1"}
	a.bpMethod, a.bpURL, a.bpHeaders, a.bpBody = a.bp.Method, a.bp.URL, request.HeaderBlock(a.bp.Header), a.bp.Body
	a.splitTables()
	if a.bpURL != "https://api.example.com/search" || len(a.bpQuery) != 1 || !a.bpFormRows || rowText(a.bpForm) != "name=a b;x=1" {
		t.Fatalf("tables: url %q query %q form %q", a.bpURL, rowText(a.bpQuery), rowText(a.bpForm))
	}
	if a.composedURL() != "https://api.example.com/search?q=a+b" || a.composedBody() != "name=a+b&x=1" {
		t.Fatalf("composed %q %q", a.composedURL(), a.composedBody())
	}

	a.bpRawMode, a.bpRaw = true, a.rawMessage()
	if want := "POST https://api.example.com/search?q=a+b HTTP/1.1\nContent-Type: application/x-www-form-urlencoded\n\nname=a+b&x=1"; a.bpRaw != want {
		t.Fatalf("raw message = %q, want %q", a.bpRaw, want)
	}
	a.bpRaw = "POST https://api.example.com/search?q=new HTTP/1.1\nContent-Type: application/x-www-form-urlencoded\n\nname=b"
	a.syncRaw()
	if a.bpRawNote != "" || a.composedURL() != "https://api.example.com/search?q=new" || a.composedBody() != "name=b" {
		t.Fatalf("raw edit read as %q %q, note %q", a.composedURL(), a.composedBody(), a.bpRawNote)
	}

	a.bpRaw = "POST\n\nbody"
	a.syncRaw()
	if a.bpRawNote == "" || a.breakpointError() != a.bpRawNote || a.bpMethod != "POST" || a.composedURL() != "https://api.example.com/search?q=new" {
		t.Fatalf("a malformed start line should keep the last fields and say why: note %q, url %q", a.bpRawNote, a.composedURL())
	}
}

func TestBreakpointPreservesUneditedTablesAndAppliesFormTemplates(t *testing.T) {
	a := workspaceApp()
	a.bpTemplatesPath = filepath.Join(t.TempDir(), "breakpoint-templates.json")
	const url = "https://example.com/?flag&sig=a%2Fb+c%20d~*(x)"
	const body = `{"a":1,"b":"x&y"}`
	bp := capture.Breakpoint{Method: "POST", URL: url, Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: body}
	a.showBreakpoint(&bp)
	a.bpQuery[0].Value = "yes"
	if a.composedBody() != body || !strings.Contains(a.composedURL(), "?flag=yes&") {
		t.Fatal("editing the query should only re-encode the query")
	}
	a.showBreakpoint(&bp)
	a.bpForm = []request.Field{{Name: "fruit", Value: "red apple"}}
	a.saveBreakTemplate("fruit")
	list, err := a.readBreakTemplates()
	if err != nil || len(list) != 1 {
		t.Fatal(err, a.bpNote)
	}
	for _, raw := range []bool{false, true} {
		a.showBreakpoint(&bp)
		if raw {
			a.toggleRaw()
		}
		a.applyBreakTemplate(list[0])
		a.syncRaw()
		if a.composedURL() != url || a.composedBody() != "fruit=red+apple" {
			t.Fatalf("raw=%t: %s %s", raw, a.composedURL(), a.composedBody())
		}
	}
}

func TestBreakpointRawSplitKeepsTheBodyByteForByte(t *testing.T) {
	head, body := splitRawMessage("GET / HTTP/1.1\r\nHost: a\r\n\r\nbody\r\n\r\nend")
	if head != "GET / HTTP/1.1\r\nHost: a" || body != "body\r\n\r\nend" {
		t.Fatalf("CRLF split = %q, %q", head, body)
	}
	head, body = splitRawMessage("POST /x HTTP/1.1\nHost: a\n\n{\"a\":1}")
	if head != "POST /x HTTP/1.1\nHost: a" || body != `{"a":1}` {
		t.Fatalf("LF split = %q, %q", head, body)
	}
	f, problem := parseRawMessage("HTTP/1.1 503 Service Unavailable\nX-A: 1\n\nbody", true)
	if problem != "" || f.status != "503" || f.headers != "X-A: 1" || f.body != "body" {
		t.Fatalf("response = %+v, %q", f, problem)
	}
	if _, problem := parseRawMessage("GET\n\n", false); problem == "" {
		t.Fatal("a request line without a URL should be refused")
	}
}

func TestBreakpointWaitChoiceIsSavedAndApplied(t *testing.T) {
	a := workspaceApp()
	if got := a.breakWait(); got != 2*time.Minute {
		t.Fatalf("default wait = %v", got)
	}
	a.bpWait = breakWaitLabel(600)
	a.setBreakWait()
	if a.breakWaitSeconds != 600 || a.breakWait() != 10*time.Minute {
		t.Fatalf("saved %d, wait %v", a.breakWaitSeconds, a.breakWait())
	}
}

func TestWebSocketBreakpointOverSessionAndPayloadValidation(t *testing.T) {
	for _, kind := range []string{"text", "binary", "read-only"} {
		t.Run(kind, func(t *testing.T) {
			a := workspaceApp()
			a.socket.open = true
			done := make(chan struct{})
			a.bp = &capture.Breakpoint{ID: 1, Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket", Direction: "out", MessageType: kind, Done: done, BodyReadOnly: kind == "read-only"}
			a.bpOpen, a.bpBody = true, "original"
			tt := newTester(t, a.view, 960, 600)
			for _, label := range []string{"Breakpoint headers", "Abort status", "Save as template…"} {
				if _, ok := tt.Find(label); ok {
					t.Fatalf("HTTP-only control in message pause: %s", label)
				}
			}
			if kind == "read-only" {
				if _, ok := tt.Find("Message payload"); ok {
					t.Fatal("large message offered an editable payload")
				}
				if err := tt.Click("Drop message"); err != nil {
					t.Fatal(err)
				}
				if a.bp != nil || !a.socket.open {
					t.Fatal("dropping dismissed the underlying session")
				}
				return
			}
			if err := tt.Click("Message payload"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("AP6AAQ==")
			if a.bpBody != "AP6AAQ==" || a.breakpointError() != "" {
				t.Fatal("valid edit not accepted over session panel")
			}
			if kind == "binary" {
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("AA\n==")
				if !tt.HasText("Enter canonical padded base64 for the binary message.") {
					t.Fatalf("invalid base64 not explained: %v", tt.Texts())
				}
				if err := tt.Click("Apply & continue"); err != nil {
					t.Fatal(err)
				}
				if a.bp == nil {
					t.Fatal("invalid base64 continued")
				}
			}
			tt.Key(0, ui.KeyEscape)
			if a.bp == nil || !a.socket.open {
				t.Fatal("Escape closed a live pause or its underlying session")
			}
			// The proxy answering or expiring the pause is a model change
			// from outside a handler: tick the clock so the dialog settles.
			close(done)
			step(tt)
			if a.bp != nil || a.bpOpen {
				t.Fatal("expired message pause remains actionable")
			}
		})
	}
}

func TestWebSocketBreakpointDirectionSavedFromEditor(t *testing.T) {
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.openRules()
	a.editRule(-1, capture.Rule{Type: capture.RuleBreakMessage, Match: "/socket"})
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("Client → server"); err != nil {
		t.Fatal(err)
	}
	if a.ruleUI.draft.Direction != "out" {
		t.Fatal("direction selection lost its bound value")
	}
	if err := tt.Click("Save rule"); err != nil {
		t.Fatal(err)
	}
	loaded, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(loaded) != 1 || loaded[0].Type != capture.RuleBreakMessage || loaded[0].Direction != "out" {
		t.Fatalf("saved rule: %+v %v", loaded, err)
	}
}

func TestBreakpointTemplatesSaveAMessageAndApplyItAtALaterPauseOfThatPhase(t *testing.T) {
	a := workspaceApp()
	a.bpTemplatesPath = filepath.Join(t.TempDir(), "breakpoint-templates.json")
	pause := func(bp capture.Breakpoint) {
		a.bp = &bp
		a.bpOpen, a.bpMethod, a.bpURL, a.bpBody = true, bp.Method, bp.URL, bp.Body
		a.bpHeaders = request.HeaderBlock(bp.Header)
		a.bpTemplate, a.bpSaving = "", false
	}
	pause(capture.Breakpoint{ID: 1, Method: "POST", URL: "https://api.example.com/login", Body: `{"user":"a"}`})
	a.bpMethod, a.bpHeaders, a.bpBody = "PUT", "Authorization: Bearer test\nX-Debug: 1", `{"user":"admin"}`
	tt := newTester(t, a.view, 960, 600)
	if tt.HasText("No template") {
		t.Fatal("template menu shown with nothing saved")
	}
	if err := tt.Click("Save as template…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Template name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Admin login")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	// A fresh launch reads the template back from disk.
	a.bpTemplates = nil
	a.reloadConfig()
	if len(a.bpTemplates) != 1 || a.bpTemplates[0].Name != "Admin login" {
		t.Fatalf("templates on disk = %+v", a.bpTemplates)
	}
	// A response template must not be offered at a request pause.
	a.bpTemplates = append(a.bpTemplates, bpTemplate{Name: "Outage", Phase: "response", Status: 503})

	pause(capture.Breakpoint{ID: 2, Method: "GET", URL: "https://api.example.com/other", Body: "x", Header: http.Header{"Accept": {"*/*"}}})
	step(tt)
	if err := tt.Click("Breakpoint template"); err != nil {
		t.Fatal(err)
	}
	if _, found := tt.Find("Outage"); found {
		t.Fatal("response template offered at a request pause")
	}
	if err := chooseMenu(tt, "Admin login"); err != nil {
		t.Fatal(err)
	}
	if a.bpMethod != "PUT" || a.bpBody != `{"user":"admin"}` || a.bpHeaders != "Authorization: Bearer test\nX-Debug: 1" {
		t.Fatalf("applied = %q %q %q", a.bpMethod, a.bpHeaders, a.bpBody)
	}
	if a.bpURL != "https://api.example.com/other" {
		t.Fatalf("template replaced the paused URL: %q", a.bpURL)
	}
	if a.bp == nil {
		t.Fatal("applying a template continued the request")
	}
	if !tt.HasText("Template: Admin login") {
		t.Fatalf("applied template not named: %q", tt.Texts())
	}

	// The select now reads the template it applied; its old label is gone.
	if err := tt.Click("Template: Admin login"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Delete", "Admin login"); err != nil {
		t.Fatal(err)
	}
	a.bpTemplates = nil
	a.reloadConfig()
	if len(a.bpTemplates) != 1 || a.bpTemplates[0].Name != "Outage" {
		t.Fatalf("after delete = %+v", a.bpTemplates)
	}
}

func TestConnectionFailureCanBeFoundAndCopiedWithoutInventingAnHTTPError(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 10, method: "CONNECT", scheme: "https", host: "api.example.com:443", url: "https://api.example.com:443", status: 200, kind: "connect", conn: conn{error: "remote error: tls: unknown certificate authority", errorStage: "TLS client", log: "CONNECT succeeded\n[TLS client] FAILED: remote error: tls: unknown certificate authority\n"}}}
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	if !tt.HasText("Failed") {
		t.Fatalf("failure hidden behind CONNECT 200: %q", tt.Texts())
	}
	if err := tt.Click("Connection"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("TLS client failed") {
		t.Fatal("missing TLS side")
	}
	if err := tt.Click("Copy connection log"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != a.flows[0].conn.log {
		t.Fatalf("clipboard = %q", tt.Clipboard())
	}
	if err := tt.Click("Inspector options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Diagnose this connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame() // the failure scrolls into view
	if !tt.HasText("Client TLS handshake failed") || !tt.HasText("Possible causes · not confirmed") {
		t.Fatal("missing stage-specific explanation or uncertainty")
	}
	clickInPage(t, tt, "Copy diagnostics")
	for _, want := range []string{"CONNECT https://api.example.com:443", "Recorded status: 200", "Failed stage: TLS client", "Raw error: remote error: tls: unknown certificate authority", "CONNECT 200 acknowledges tunnel setup", "What to try", a.flows[0].conn.log} {
		if !strings.Contains(tt.Clipboard(), want) {
			t.Fatalf("diagnostics missing %q: %s", want, tt.Clipboard())
		}
	}
	if a.page != pageDiagnostics || a.diagnostics.flowID != 10 || a.diagnostics.target != "https://api.example.com:443" {
		t.Fatalf("Explain did not open diagnostics on #10: page %v, %+v", a.page, a.diagnostics)
	}
	a.pending = []capture.Flow{{ID: 11, Method: "GET", Scheme: "https", Host: "other.example.com", Path: "/gateway", Status: 502, Kind: "http"}}
	step(tt)
	if !tt.HasText("Client TLS handshake failed") {
		t.Fatal("new traffic replaced the explanation for the inspected request")
	}
	if err := tt.Click("Errors"); err != nil {
		t.Fatal(err)
	}
	if len(a.visible) != 2 {
		t.Fatal("TLS failure missing from Errors filter")
	}
	if err := tt.Click("11"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Client TLS handshake failed") || tt.HasText("Explain") || !tt.HasText("GET https://other.example.com/gateway") {
		t.Fatalf("a real HTTP 502 inherited the previous transport failure: %q", tt.Texts())
	}
}

func TestConnectionExplanationsUseCapturedStageWithoutNeedingALog(t *testing.T) {
	for _, tc := range []struct{ stage, title, advice string }{
		{"DNS", "DNS lookup failed", "DNS mappings"},
		{"TCP", "Could not establish a connection", "host and port"},
		{"TLS client", "Client TLS handshake failed", "specific client's CA trust"},
		{"TLS upstream", "Upstream TLS handshake failed", "client-certificate requirement"},
		{"CONNECT", "Tunnel setup failed", "tunnel permissions"},
		{"HTTP", "HTTP exchange failed", "safe to repeat"},
		{"", "Connection failed", "does not establish a specific cause"},
		{"future stage", "Connection failed", "does not establish a specific cause"},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			a := workspaceApp()
			// Identical TLS-looking text must not override the captured stage.
			const raw = "fixture failure: tls: unknown certificate authority"
			a.flows = []flow{{id: 10, method: "GET", scheme: "https", host: "example.test", path: "/failure", status: 502, conn: conn{errorStage: tc.stage, error: raw}}}
			a.applyFilter()
			tt := newTester(t, a.view, 960, 600)
			if err := tt.Click("Explain"); err != nil {
				t.Fatal(err)
			}
			tt.Frame() // the failure scrolls into view
			if !tt.HasText(tc.title) || !tt.HasText(raw) {
				t.Fatalf("wrong explanation for stage %q: %q", tc.stage, tt.Texts())
			}
			if box, ok := tt.Find("Possible causes · not confirmed"); !ok || box.H <= 0 {
				t.Fatal("explanation content is clipped")
			}
			clickInPage(t, tt, "Copy diagnostics")
			for _, want := range []string{"GET https://example.test/failure", raw, tc.advice, "Possible causes (not confirmed)", "No connection history was recorded."} {
				if !strings.Contains(tt.Clipboard(), want) {
					t.Fatalf("diagnostics missing %q: %s", want, tt.Clipboard())
				}
			}
		})
	}
}

func TestConnectionExplanationScrollsLongErrorsWithoutTruncatingDiagnostics(t *testing.T) {
	a := workspaceApp()
	raw := strings.Repeat("upstream.example.test: connect: connection refused; ", 60)
	a.flows = []flow{{id: 10, method: "CONNECT", scheme: "https", host: "example.test:443", status: 502, kind: "connect", conn: conn{errorStage: "TCP", error: raw}}}
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Inspector options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Diagnose this connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame() // the failure scrolls into view
	box, ok := tt.Find("Observed failure · TCP")
	if !ok || box.H <= 0 {
		t.Fatal("failure evidence is not visible")
	}
	tt.Scroll(ui.Point{X: box.X + 20, Y: box.Y + 20}, 0, 1e6)
	if box, ok := tt.Find("What to try"); !ok || box.H <= 0 {
		t.Fatal("cannot scroll past a long error to reach the advice")
	}
	clickInPage(t, tt, "Copy diagnostics")
	if !strings.Contains(tt.Clipboard(), raw) {
		t.Fatal("copied diagnostics truncated the original error")
	}
}

func TestCaptureTableScrollsAndKeepsEachViewsPlace(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	for i := range defaultFlowLimit {
		path := fmt.Sprintf("/capture/%04d", i+1)
		a.flows = append(a.flows, flow{id: i + 1, method: "GET", scheme: "https", host: "api.example.com", path: path, url: "https://api.example.com" + path, status: 200})
	}
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	row := "api.example.com/capture/0001"
	// Side by side by default: the newest row is inside the table, not laid
	// out past the footer.
	tt.Frame()
	newest, ok := tt.Find("api.example.com/capture/5000")
	table, _ := tt.Find("Captured requests")
	if !ok || newest.H == 0 || newest.Y+newest.H > table.Y+table.H {
		t.Fatalf("a capture view must start with the latest request in view: %v, table %v", newest, table)
	}
	x, y := table.X+table.W/2, table.Y+table.H/2
	tt.Scroll(ui.Point{X: x, Y: y}, 0, -1e6)
	first, _ := tt.Find("api.example.com/capture/0001")
	second, _ := tt.Find("api.example.com/capture/0002")
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 20*(second.Y-first.Y))
	if !tt.HasText("api.example.com/capture/0021") {
		t.Fatalf("scrolling did not reveal later requests: %q", tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("api.example.com/capture/0021") {
		t.Fatal("a redraw reset the scroll position")
	}
	if err := tt.Click("api.example.com/capture/0021"); err != nil {
		t.Fatal(err)
	}
	// Editing happens in place: the list keeps its position and follow state.
	if err := tt.Click("Edit request"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Type("?edited=1")
	if !tt.HasText("api.example.com/capture/0021") || !tt.HasText("GET https://api.example.com/capture/0021") || a.following() || !tt.HasText("Edited") {
		t.Fatal("editing the capture changed the list position, follow state or inspected request")
	}
	if err := tt.Click("New view"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("api.example.com/capture/5000") || tt.HasText("api.example.com/capture/0021") {
		t.Fatal("a new capture view must follow latest without inheriting another view's position")
	}
	if err := tt.Click("Capture view: " + a.views.label(0)); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("api.example.com/capture/0021") {
		t.Fatal("returning to a capture view lost its scroll position")
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 1e6)
	if !tt.HasText("api.example.com/capture/5000") {
		t.Fatal("cannot reach the final retained request")
	}
	tt.Wheel(ui.Point{X: x, Y: y}, 0, -1e6, false, 0)
	tt.Advance(time.Second)
	if !tt.HasText(row) {
		t.Fatal("mouse wheel cannot return to the first request")
	}
	appendFlow := func(id int) {
		t.Helper()
		path := fmt.Sprintf("/capture/%04d", id)
		a.flows = append(a.flows, flow{id: id, method: "GET", scheme: "https", host: "api.example.com", path: path, url: "https://api.example.com" + path, status: 200})
		a.applyFilter()
		step(tt)
	}
	appendFlow(5001)
	if !tt.HasText(row) || tt.HasText("api.example.com/capture/5001") {
		t.Fatal("new traffic pulled the reader away from older requests")
	}
	// Following is the footer's Auto-select button, so its state is the
	// app's: new traffic must not have put the list back on the end.
	if a.following() {
		t.Fatalf("new traffic pulled the reader to the end: %q", tt.Texts())
	}
	if err := tt.Click(row); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Follow new requests"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("api.example.com/capture/5001") {
		t.Fatal("Latest must scroll, not only change the selection")
	}
	if f, ok := a.current(); !ok || f.id != 5001 || !a.chosen.Has(5001) || a.chosen.Len() != 1 {
		t.Fatal("Auto-select did not inspect and choose the newest request")
	}
	appendFlow(5002)
	if !tt.HasText("api.example.com/capture/5002") {
		t.Fatal("Latest did not resume following new traffic")
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, -1e6)
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 1e6)
	appendFlow(5003)
	if !tt.HasText("api.example.com/capture/5003") {
		t.Fatal("scrolling back to the bottom did not resume following")
	}
	// The capture cap drops the oldest row even when the row count stays fixed.
	a.flows = a.flows[1:]
	appendFlow(5004)
	if !tt.HasText("api.example.com/capture/5004") {
		t.Fatal("following stopped when an old row was evicted")
	}
}

func TestWorkspaceKeepsCaptureAndDraftIndependent(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	value := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	click("Errors")
	if !tt.HasText("401") || tt.HasText("200") {
		t.Fatal("Errors should show the filtered traffic")
	}
	if err := tt.RightClick("api.example.com/login"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Edit request"); err != nil {
		t.Fatal(err)
	}
	if a.page != pageRequest || value("URL") != "https://api.example.com/login" || !tt.HasText("Save to collection") || a.response != nil {
		t.Fatal("edit did not activate an unsent capture draft")
	}
	click("Collections")
	click("List projects")
	if value("URL") != "https://api.example.com/projects" || tt.HasText("Captured requests") {
		t.Fatal("a saved request should replace the traffic list with its draft")
	}
	click("URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://api.example.com/projects?limit=7")
	click("Method")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	choosePaneView(t, tt, "Request pane", "Scripts")
	click("Pre-request")
	tt.Key(ui.Cmd, ui.Key1)
	if !tt.HasText("401") || tt.HasText("200") {
		t.Fatal("switching workspaces lost the error filter")
	}
	tt.Key(ui.Cmd, ui.Key2)
	if url, script := value("URL"), value("Pre-request script"); url != "https://api.example.com/projects?limit=7" || a.composeMethod != "" || script != `pm.request.headers.upsert("Accept", "application/json")` {
		t.Fatalf("switching workspaces changed the draft: URL %q, method %q, script %q", url, a.composeMethod, script)
	}
}

func TestRequestResourcesPreserveDraftAndTreeExpansion(t *testing.T) {
	a := workspaceApp()
	a.page = pageRequest
	a.requests = append(a.requests, savedRequest{Name: "Other request", Collection: "Other/API", Method: "POST", URL: "https://other.test"})
	tt := newTester(t, a.view, 960, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Collection: Workspace")
	tt.Key(0, ui.KeyLeft)
	if tt.HasText("GET  List projects") || !tt.HasText("POST  Other request") {
		t.Fatal("collapsing one collection affected the wrong branch")
	}
	click("Search collections")
	tt.Type("projects")
	if !tt.HasText("GET  List projects") || tt.HasText("POST  Other request") {
		t.Fatal("search did not reveal only matching ancestors and requests")
	}
	click("List projects")
	tt.Frame()
	click("URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://api.example.com/unsent")
	tt.Key(ui.Cmd, ui.KeyB)
	if tt.HasText("GET  List projects") || tt.HasText("Search collections") {
		t.Fatal("sidebar remained visible")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	if !tt.HasText("GET  List projects") || tt.HasText("POST  Other request") {
		t.Fatal("restoring the sidebar lost its search")
	}
	// Other places in the window never replace the draft.
	tt.Key(ui.Cmd, ui.Key1)
	click("Collections")
	click("Collection options")
	if err := chooseMenu(tt, "Runs"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "https://api.example.com/unsent" {
		t.Fatal("resource navigation discarded the unsent draft")
	}
	click("Search collections")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if tt.HasText("GET  List projects") || !tt.HasText("POST  Other request") {
		t.Fatal("search rewrote the collection expansion state")
	}
	click("Collection: Workspace")
	tt.Key(0, ui.KeyRight)
	if !tt.HasText("GET  List projects") {
		t.Fatal("collection cannot be expanded again with the keyboard")
	}
}

func TestCaptureUIUsesOnlyTheRunningListener(t *testing.T) {
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := workspaceApp()
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyOff}}
	a.systemProxy.read = fake.read
	a.srv, a.flows, a.visible = srv, nil, nil
	tt := newTester(t, a.view, 1240, 800)
	if !tt.HasText(locales.ProxyStopped()) || tt.HasText(srv.Addr()) {
		t.Fatal("an unstarted server must not appear live")
	}
	if tt.HasText(locales.PauseCapture()) || tt.HasText(locales.ResumeCapture()) {
		t.Fatal("a stopped capture still shows the record button")
	}
	a.setSystemProxy(true)
	if a.message != "System proxy: start capture successfully first" {
		t.Fatal("an unstarted proxy must not change system settings")
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Recording") || !tt.HasText(locales.ListeningNoRequests(srv.Addr())) {
		t.Fatalf("capture must show its actual bound address, texts: %q", tt.Texts())
	}
	if !tt.HasText(locales.PauseCapture()) {
		t.Fatal("a running capture lost its record button")
	}
	// The footer says only that it records; where it listens waits under
	// the pointer.
	status, _ := tt.Find("Proxy status")
	_, port, _ := net.SplitHostPort(srv.Addr())
	if tt.HasText(locales.ProxyTipOn()) {
		t.Fatal("the proxy card shows before hover")
	}
	tt.MoveTo(ui.Point{X: status.X + status.W/2, Y: status.Y + status.H/2})
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(locales.ProxyTipOn()) || !tt.HasText(port) || !tt.HasText("Devices") {
		t.Fatalf("the proxy card lacks the address, port or device access: %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	// Paused, the proxy still forwards but keeps only what the app itself
	// sent; resuming keeps ambient traffic again.
	if err := tt.Click("Pause capture"); err != nil {
		t.Fatal(err)
	}
	a.pending = []capture.Flow{{ID: 1, Method: "GET", Host: "ambient.test"}, {ID: 2, Method: "GET", Host: "editor.test", DebugRun: "run"}}
	step(tt)
	if !tt.HasText(locales.RecordingPaused()) || len(a.flows) != 1 || a.flows[0].id != 2 {
		t.Fatalf("paused recording kept %d flows, want only the editor's send", len(a.flows))
	}
	if err := tt.Click("Resume capture"); err != nil {
		t.Fatal(err)
	}
	a.pending = []capture.Flow{{ID: 3, Method: "GET", Host: "ambient.test"}}
	step(tt)
	if !tt.HasText("Recording") || len(a.flows) != 2 || a.flows[1].id != 3 {
		t.Fatalf("resumed recording kept %d flows, want the ambient one too", len(a.flows))
	}
	openSettingsFromBar(t, tt)
	if err := tt.Click("Proxy"); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if _, found := tt.Find(srv.Addr()); !found {
		t.Fatal("settings did not use the actual bound address")
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	// Closing the listener is a change outside a handler: tick the model so
	// the settings read the proxy state again.
	step(tt)
	// Match the Listener's address itself, not the System proxy explanation
	// of the address it checked, which remains valid after capture stops.
	_, listenerAddress := tt.Find(srv.Addr())
	if !tt.HasText("Capture is not running") || listenerAddress {
		t.Fatal("closed proxy must not advertise its old address")
	}
}

func TestSettingsOpensExistingEditors(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	tt := newTester(t, a.view, 1280, 900)
	openSettingsFromBar(t, tt)
	if err := tt.Click("Proxy"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 480, Y: 300}, 0, 500)
	// The default upstream is edited in place and saved with the rest of the
	// upstream settings; clearing it connects directly again.
	scrollTo := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no element shows %q", label)
		}
		tt.Scroll(ui.Point{X: 480, Y: 300}, 0, r.Y-300)
		tt.Frame()
	}
	upstream := func(value string) {
		t.Helper()
		tt.Scroll(ui.Point{X: 480, Y: 300}, 0, -2000)
		tt.Frame()
		scrollTo("Default upstream")
		if err := tt.Click("Default upstream"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
		tt.Type(value)
		scrollTo("Save upstream")
		if err := tt.Click("Save upstream"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	upstream("http://127.0.0.1:9")
	if a.upstream != "http://127.0.0.1:9" || a.srv.UpstreamConfig().Default != a.upstream {
		t.Fatalf("upstream not applied: %q", a.upstream)
	}
	upstream("")
	if a.upstream != "" || a.srv.UpstreamConfig().Default != "" {
		t.Fatalf("clearing kept the upstream: %q", a.upstream)
	}
	if err := tt.Click("Settings category: Proxy"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown) // HTTPS category, not Capture's HTTPS filter chip.
	tt.Scroll(ui.Point{X: 480, Y: 300}, 0, 500)
	if err := tt.Click("TLS key log…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("TLS key log") {
		t.Fatal("settings did not open the TLS key log editor")
	}
}

func TestSettingsSwitchesApplyAtOnce(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.settingsOpen = true
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Settings category: Capture")
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Disable caching")
	if !ok {
		t.Fatal("no Disable caching switch")
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	if !a.srv.NoCaching() {
		t.Fatal("Disable caching did not turn on")
	}
	// The toolbar now shows a "No Caching" chip too; click the switch where it was.
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	if a.srv.NoCaching() {
		t.Fatal("No Caching did not turn off")
	}
	click("Settings category: HTTPS decryption")
	// The HTTPS page starts a certificate check. Its result adds or removes
	// certificate text above the switch, so a press and release can land on
	// different layouts if the worker finishes between them. Wait for the
	// result and apply it before looking for the switch.
	if a.certificate.checking {
		select {
		case result := <-a.certificate.pending:
			a.certificate.pending <- result
			step(tt)
		case <-t.Context().Done():
			t.Fatal("certificate check did not finish")
		}
	}
	click("Decrypt every domain")
	if !a.sslAll || !a.inspectionConfig().All {
		t.Fatal("every domain was not enabled")
	}
	click("Decrypt every domain")
	if a.sslAll {
		t.Fatal("every domain stayed enabled")
	}
}

func TestAllowListFromSettingsAndToolbar(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.settingsOpen = true
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Settings category: Capture")
	click("Only show allowed traffic")
	if l := a.srv.Allow(); !l.On || len(l.Hosts) != 0 {
		t.Fatalf("allow list = %+v, want on and empty", l)
	}
	if !tt.HasText("Nothing is shown until you add a host or an app.") {
		t.Fatal("an empty allow list was not flagged")
	}
	a.lastSave = time.Time{} // past the write debounce
	if err := a.persistSettings(); err != nil || !a.saved.AllowList {
		t.Fatalf("the allow list switch was not saved: %v", err)
	}
	click("Allowed hosts…")
	a.allowText = "api.example.com\n# a comment"
	step(tt)
	click("Save")
	if l := a.srv.Allow(); !l.On || len(l.Hosts) != 1 || l.Hosts[0] != "api.example.com" {
		t.Fatalf("allow list = %+v, want api.example.com", l)
	}
	click("Disable Allow list")
	if a.allowOn || a.srv.Allow().On {
		t.Fatal("the toolbar chip did not turn the allow list off")
	}
}

func TestRetentionDropsOldestUnpinnedFlowsPastEitherLimit(t *testing.T) {
	a := workspaceApp()
	body := strings.Repeat("x", 300<<10)
	a.flows = []flow{
		{id: 1, method: "GET", host: "a.test", path: "/1", resBody: body, pinned: true},
		{id: 2, method: "GET", host: "a.test", path: "/2", resBody: body},
		{id: 3, method: "GET", host: "a.test", path: "/3", resBody: body},
	}
	a.memoryLimit = 1 // MB: three bodies of 300 KiB fit, four do not
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	a.pending = []capture.Flow{{ID: 4, Method: "GET", Scheme: "https", Host: "a.test", Path: "/4", Status: 200, Kind: "http", ResponseBody: body}}
	step(tt)
	ids := func() (out []int) {
		for _, f := range a.flows {
			out = append(out, f.id)
		}
		return out
	}
	if got := fmt.Sprint(ids()); got != "[1 3 4]" {
		t.Fatalf("past the memory limit kept %s, want the pinned 1 and the newest 3 4", got)
	}
	a.flowLimit = 2
	a.trimFlows()
	a.applyFilter()
	if got := fmt.Sprint(ids()); got != "[1 4]" {
		t.Fatalf("past the request limit kept %s, want the pinned 1 and the newest 4", got)
	}
	// Spilled bodies count against the disk limit at their full size, though
	// memory holds only their heads: 400 MB each, 1 GB fits two of them.
	spill := func(id int, pinned bool) flow {
		return flow{id: id, method: "GET", host: "a.test", resFile: fmt.Sprintf("res-%d.bin", id), resSize: 400 << 20, pinned: pinned}
	}
	a.flows = []flow{spill(1, true), spill(2, false), spill(3, false)}
	a.flowLimit, a.diskLimit = 0, 1
	a.trimFlows()
	if got := fmt.Sprint(ids()); got != "[1 3]" {
		t.Fatalf("past the disk limit kept %s, want the pinned 1 and the newest 3", got)
	}
	a.flows = []flow{{id: 1, method: "GET", host: "a.test", path: "/1", resBody: body, pinned: true}, {id: 4, method: "GET", host: "a.test", path: "/4", resBody: body}}
	a.flowLimit, a.diskLimit = 2, 0
	a.applyFilter()

	a.settingsOpen = true
	step(tt)
	for i, label := range []string{"Settings category: Capture", "2 requests", "1,000 requests"} {
		if i == 1 {
			tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 1000) // Memory is the last group
			tt.Frame()
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if a.flowLimit != 1000 || !tt.HasText("2 requests") {
		t.Fatalf("request limit = %d, want 1000 from Settings, with the usage shown", a.flowLimit)
	}
}

func TestSettingsCategoriesKeepNativeNavigationAndEditorRoutes(t *testing.T) {
	a := workspaceApp()
	a.settingsOpen = true
	tt := newTester(t, a.view, 960, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Settings category: Appearance")
	click("Dark")
	if a.appearance != "dark" || !a.dark {
		t.Fatal("Appearance did not switch to dark")
	}
	click("System")
	// The tester's appearance is its theme's: say the computer is light, as
	// the tester started, after the app had forced dark.
	tt.SetDark(false)
	if a.appearance != "" || a.dark {
		t.Fatal("System did not follow the light system appearance")
	}
	click("Settings category: Appearance")
	tt.Key(0, ui.KeyEnd)
	// The debugging tools follow the settings in the same list: End goes
	// to the last of them.
	if !a.toolsOpen || a.toolsPage != "git" {
		t.Fatalf("native End navigation did not select Git: open=%t page=%q", a.toolsOpen, a.toolsPage)
	}
	click("Settings category: Capture")
	tt.Scroll(ui.Point{X: 600, Y: 300}, 0, 200) // the Ignored group is below the search bar and fold
	tt.Frame()
	click("Ignored hosts…")
	if !tt.HasText("Ignored hosts") {
		t.Fatal("Capture did not hand off to the existing ignored-host editor")
	}
	click("Cancel")
	click("Close tab: Settings")
	if a.settingsOpen {
		t.Fatal("the Settings tab's close button was not reachable")
	}
}

func TestProxyPillMenuRestoresVisibleKeyboardFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := workspaceApp()
			a.appearance = appearanceOf(dark)
			tt := newTester(t, a.view, 960, 800)
			// The traffic list takes the keys on launch, and its split keeps
			// Tab within the panes: start at the footer's next control and
			// Shift+Tab back onto the pill.
			if err := tt.Focus("Console"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Shift, ui.KeyTab)
			hasRing := func() bool {
				bounds, ok := tt.Find("Proxy status")
				if !ok {
					return false
				}
				im, ink := tt.Image(), uikit.Theme(dark).Focus
				for y := int(bounds.Y) - 4; y < int(bounds.Y+bounds.H)+4; y++ {
					for x := int(bounds.X) - 4; x < int(bounds.X+bounds.W)+4; x++ {
						p := im.RGBAAt(x, y)
						if p.R == ink.R && p.G == ink.G && p.B == ink.B && p.A == ink.A {
							return true
						}
					}
				}
				return false
			}
			if !tt.Focused("Proxy status") || tt.Focused("Manage") || !hasRing() {
				t.Fatal("Tab did not visibly focus the Settings opener")
			}
			tt.Key(0, ui.KeyEnter)
			if !tt.HasText("Start capture") && !tt.HasText("Stop capture") {
				t.Fatal("Enter did not open the capture menu")
			}
			if !tt.HasText(locales.SystemProxy()+" · "+locales.NotCheckedYet()) || !tt.HasText(locales.CaptureHttpsUnseen()) {
				t.Fatal("the listener alone must not imply OS routing or decrypted traffic")
			}
			// Inspect before key release or another input can request an
			// unrelated frame and hide a missing dismissal repaint.
			tt.KeyPress(0, ui.KeyEscape)
			if !tt.Focused("Proxy status") || tt.Focused("Manage") || !hasRing() {
				t.Fatal("Escape did not restore a visible focus ring to the proxy pill")
			}
			tt.KeyRelease(0, ui.KeyEscape)
		})
	}
}

func TestLongImportReportKeepsFooterReachable(t *testing.T) {
	a := workspaceApp()
	a.importReport = importReport{open: true, title: "Import review"}
	for i := range 40 {
		a.importReport.lines = append(a.importReport.lines, fmt.Sprintf("Request %d: unsupported option omitted", i+1))
	}
	tt := newTester(t, a.view, 960, 600)
	before, ok := tt.Find("OK")
	if !ok || before.Y < 0 || before.Y+before.H > 600 {
		t.Fatalf("footer is outside the short window: %v", before)
	}
	tt.Scroll(ui.Point{X: 480, Y: 300}, 0, 3000)
	after, _ := tt.Find("OK")
	last, _ := tt.Find("• Request 40: unsupported option omitted")
	if after != before || last.Y < 0 || last.Y+last.H > after.Y {
		t.Fatalf("report did not scroll independently of its footer: last=%v, footer=%v → %v", last, before, after)
	}
	if err := tt.Click("OK"); err != nil || a.importReport.open {
		t.Fatalf("report footer did not dismiss the dialog: %v", err)
	}
}

func TestHTTPSSetupExplainsTunnelsAndEnablesOnlyTheSelectedDomain(t *testing.T) {
	dir := t.TempDir()
	srv, err := capture.New("127.0.0.1:0", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv, a.caPath, a.sslPath = srv, filepath.Join(dir, "vscroxy-ca-cert.pem"), filepath.Join(dir, "ssl.json")
	a.flows = []flow{{id: 1, method: "CONNECT", scheme: "https", host: "dc.example.cn:18443", url: "https://dc.example.cn:18443", kind: "connect", status: 200}}
	a.flows[0].conn.savedHello = &capture.Hello{Name: "dc.example.cn"}
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	// Wait for the real, read-only system check, not for an arbitrary delay.
	// The window starts the check at launch; an app built by a test starts it
	// here, so the assertions never read a check still in flight.
	waitCertificate := func() {
		t.Helper()
		if !a.certificate.checked {
			a.checkCertificate(false)
		}
		if a.certificate.checking {
			select {
			case result := <-a.certificate.pending:
				a.certificate.pending <- result
			case <-t.Context().Done():
				t.Fatal("certificate check did not complete")
			}
		}
		step(tt)
	}
	waitCertificate()
	if !tt.HasText("Encrypted, not decrypted — not individual requests") || !tt.HasText("Decrypt dc.example.cn:18443") {
		t.Fatalf("tunnel setup missing: %q", tt.Texts())
	}
	click("Connection")
	if !tt.HasText("Off for dc.example.cn") || !tt.HasText("Trust not verified on this system") {
		t.Fatalf("the rules that would decrypt it are not in the Connection tab, or an uninstalled CA was reported trusted: %q", tt.Texts())
	}
	click("HTTPS setup")
	click("Decrypt dc.example.cn:18443")
	if !tt.HasText("Encrypted, not decrypted — not individual requests") {
		t.Fatalf("enabling a domain must not make the old CONNECT appear decrypted: %q", tt.Texts())
	}
	click("Connection")
	if !tt.HasText("On for dc.example.cn") {
		t.Fatalf("the domain rule did not reach the Connection tab: %q", tt.Texts())
	}
	click("HTTPS setup")
	cfg, err := a.readSSL()
	if err != nil || !cfg.Decrypts("api.dc.example.cn") || cfg.Decrypts("other.example.cn") || cfg.All || !srv.SSL().Decrypts("dc.example.cn") || srv.SSL().All {
		t.Fatalf("domain selection was not saved with the correct scope: %+v, %v", cfg, err)
	}
	click("Install certificate")
	waitCertificate()
	if !tt.HasText("Trust not verified on this system") || !tt.HasText("dc.example.cn") {
		t.Fatalf("settings did not show scoped trust and domain state: %q", tt.Texts())
	}
	// A missing/replaced certificate must not leave the previous result cached.
	if err := os.Remove(a.caPath); err != nil {
		t.Fatal(err)
	}
	a.certificate.installErr = errors.New("authorization could not finish")
	step(tt)
	click("Check again")
	waitCertificate()
	if !tt.HasText("Local CA unavailable") || !tt.HasText("CA file not found. Start capture, then check again.") || !tt.HasText("Installation failed: authorization could not finish") {
		t.Fatalf("checking again must refresh trust without hiding an unresolved installation error: %q", tt.Texts())
	}
	click("Manage domains…")
	if !tt.HasText("HTTPS decryption") {
		t.Fatal("HTTPS settings did not open the domain editor")
	}
	click("Add domain")
	tt.Type("example.cn")
	tt.Key(0, ui.KeyEnter)
	click("Save")
	cfg, err = a.readSSL()
	if err != nil || !cfg.Decrypts("other.example.cn") || cfg.Decrypts("notexample.cn") {
		t.Fatal("a parent-domain rule must enable its subdomains")
	}
}

func TestHTTPSAppRuleCanBeScopedEditedAndCancelled(t *testing.T) {
	a := workspaceApp()
	a.sslPath = filepath.Join(t.TempDir(), "ssl.json")
	a.sslHosts = "existing.test"
	a.certificate.checked = true
	path := filepath.Join(t.TempDir(), "client")
	// The desktop's icon lookup needs the running loop; the badge stands in.
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.flows = []flow{
		{id: 1, method: "CONNECT", scheme: "https", host: "one.test:8443", kind: "connect", status: 200, process: "client", processPath: path},
		{id: 2, method: "CONNECT", scheme: "https", host: "two.test:443", kind: "connect", status: 200, process: "client"},
	}
	a.flows[0].conn.savedHello = &capture.Hello{Name: "one.test"}
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	load := func() capture.SSLConfig {
		t.Helper()
		cfg, err := a.readSSL()
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	click("Inspector options")
	if err := chooseMenu(tt, "Enable HTTPS for client"); err != nil {
		t.Fatal(err)
	}
	cfg := load()
	if cfg.All || len(cfg.Apps) != 1 || cfg.Apps[0].Path != path || !cfg.Decrypts("existing.test") || !cfg.DecryptsProcess("another.test:9443", path) || cfg.DecryptsProcess("another.test", "") {
		t.Fatalf("app rule changed domain/global scope or lost its executable: %+v", cfg)
	}
	click("Connection")
	if !tt.HasText("On for client") {
		t.Fatalf("the app rule did not reach the Connection tab: %q", tt.Texts())
	}
	click("HTTPS setup")
	if !tt.HasText("Encrypted, not decrypted — not individual requests") {
		t.Fatalf("enabling an app claimed this historical tunnel was decrypted: %q", tt.Texts())
	}
	click(locales.Manage())
	if err := chooseMenu(tt, locales.HttpsDecryption()); err != nil {
		t.Fatal(err)
	}
	click("Remove domain: existing.test")
	click("Add domain")
	tt.Type("edited.test")
	tt.Key(0, ui.KeyEnter)
	click("Save")
	cfg = load()
	if !cfg.Decrypts("edited.test") || cfg.Decrypts("existing.test") || len(cfg.Apps) != 1 || cfg.Apps[0].Path != path {
		t.Fatalf("editing domains lost the independent app rule: %+v", cfg)
	}
	click(locales.Manage())
	if err := chooseMenu(tt, locales.HttpsDecryption()); err != nil {
		t.Fatal(err)
	}
	box, ok := tt.Find("Decryption domains")
	if !ok {
		t.Fatal("rule editor did not open")
	}
	tt.Scroll(ui.Point{X: box.X + 10, Y: box.Y + 10}, 0, 1e6)
	click("Remove HTTPS app: " + path)
	click("Cancel")
	click(locales.Manage())
	if err := chooseMenu(tt, locales.HttpsDecryption()); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: box.X + 10, Y: box.Y + 10}, 0, 1e6)
	if !tt.HasText(path) || len(load().Apps) != 1 {
		t.Fatal("cancelling a removal changed the enabled app rule")
	}
	click("Remove HTTPS app: " + path)
	click("Save")
	if len(load().Apps) != 0 || !load().Decrypts("edited.test") {
		t.Fatal("saving an app removal affected the independent domain rule")
	}
	tt.Advance(time.Second) // The notices read before the dialogs fade out.
	click("two.test:443")
	click("Inspector options")
	if tt.HasText("Enable HTTPS for client") {
		t.Fatal("an unidentified client was offered a same-name app permission")
	}
	tt.Key(0, ui.KeyEscape)
	click("Connection")
	if !tt.HasText("No local executable was recorded") {
		t.Fatalf("the Connection tab does not say the app is unknown: %q", tt.Texts())
	}
}

func TestCaptureSearchAndFilterFailuresAreRecoverable(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("no-such-host")
	if !tt.HasText("No matching requests") || tt.HasText("Waiting for traffic") {
		t.Fatalf("search hid captured traffic without explaining why: %q", tt.Texts())
	}
	if err := tt.Click("Show all requests"); err != nil {
		t.Fatal(err)
	}
	if a.footerCountsText() != "" || len(a.visible) != 2 {
		t.Fatalf("reset did not restore the captured requests: %q", a.footerCountsText())
	}
	a.openFilter()
	step(tt)
	if err := tt.Click("Filter status"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4xx, nonsense")
	if err := tt.Click("Apply"); err == nil && !a.views.filterOpen {
		t.Fatal("invalid status expression silently applied")
	}
	if !tt.HasText("Use HTTP status codes (100–599), ranges, comparisons or comma-separated alternatives.") {
		t.Fatal("invalid status expression has no visible validation")
	}
	tt.Click("Filter status")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("4xx, 5xx")
	if err := tt.Click("Apply"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1 of 2") {
		t.Fatalf("comma-separated alternatives did not match the 401 response: %q", tt.Texts())
	}
}

func TestRequestBodyEditPreservesLineEndings(t *testing.T) {
	a := workspaceApp()
	a.openCompose()
	d := a.requestDocument
	d.composeTab, d.composeBody = composeTabBody, "猫\r\nZ\nend"
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("Request body"); err != nil {
		t.Fatal(err)
	}
	d.bodyEditor.Select(len("猫\n"), len("猫\nZ"))
	tt.SetClipboard("犬")
	tt.Key(ui.Cmd, ui.KeyV)
	if d.composeBody != "猫\r\n犬\nend" {
		t.Fatalf("paste changed unrelated bytes: %q", d.composeBody)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.composeBody != "猫\r\nZ\nend" {
		t.Fatalf("undo restored %q", d.composeBody)
	}
}

func TestRequestBodyEditorKeepsTheDraftInSync(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	// The first frame lays the window out; the body tab below is built by a
	// tick after it, with a window to subscribe in.
	tt.Frame()
	a.openCompose()
	d := a.requestDocument
	d.composeTab = composeTabBody
	step(tt)
	// The tab's editor is laid out on the frame after it appears.
	tt.Frame()
	if err := tt.Click("Request body"); err != nil {
		t.Fatal(err)
	}
	// The body choices are radios while the whole tools row fits, and one
	// select otherwise. Both switch the mode.
	setMode := func(label string) {
		t.Helper()
		if _, ok := tt.AccessByRole(ui.RoleRadio, label); ok {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := tt.Click(locales.RequestBodyType()); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`{"quantity": 2}`)
	if d.composeBody != `{"quantity": 2}` {
		t.Fatalf("the editor did not write the draft: %q", d.composeBody)
	}
	// A draft restored from elsewhere replaces the editor instead of being
	// overwritten by it.
	d.bodyTextField().replace(`{"quantity": 0}`)
	tt.Frame()
	if d.composeBody != `{"quantity": 0}` || d.bodyEditor.Buffer.String() != `{"quantity": 0}` {
		t.Fatalf("an external body change was lost: %q / %q", d.composeBody, d.bodyEditor.Buffer.String())
	}
	setMode("Binary")
	if err := tt.Click("Binary body file"); err != nil {
		t.Fatal(err)
	}
	tt.Type("{{upload_path}}")
	if d.value().BodyFile != "{{upload_path}}" || d.value().BodyMode != "Binary" || !tt.HasText("Choose binary body file") {
		t.Fatal("the binary file editor did not update the draft")
	}
	for _, mode := range []string{"Raw", "Binary"} {
		setMode(mode)
	}
	if d.composeBody != `{"quantity": 0}` || d.bodyFile != "{{upload_path}}" {
		t.Fatal("switching body types lost the raw body or binary file path")
	}
	setMode("GraphQL")
	if err := tt.Click("GraphQL query"); err != nil {
		t.Fatal(err)
	}
	tt.Type(`query Search($q: String!) { search(q: $q) { id } }`)
	if err := tt.Click("Variables"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("GraphQL variables"); err != nil {
		t.Fatal(err)
	}
	tt.Type(`{"q":"{{term}}","limit":3}`)
	if err := tt.Click("Format GraphQL variables"); err != nil {
		t.Fatal(err)
	}
	wantVariables := "{\n  \"q\": \"{{term}}\",\n  \"limit\": 3\n}"
	if d.value().GraphQL.Query != `query Search($q: String!) { search(q: $q) { id } }` || d.value().GraphQL.Variables != wantVariables || d.composeBody != `{"quantity": 0}` {
		t.Fatalf("GraphQL editor changed another body or lost edits: %+v", d.value())
	}
	setMode("Raw")
	setMode("GraphQL")
	for _, label := range []string{"Query", "GraphQL query"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`mutation { createItem { id } }`)
	if d.graphql.Variables != wantVariables || d.value().GraphQL.Query != `mutation { createItem { id } }` {
		t.Fatal("GraphQL editors share text or switching modes discarded edits")
	}
	// Loading another draft must replace each editor's old text when shown.
	d.graphql = request.GraphQLBody{Query: `{ viewer { name } }`, Variables: `{"id":19}`}
	step(tt)
	if err := tt.Click("Variables"); err != nil {
		t.Fatal(err)
	}
	if d.queryEditor.Buffer.String() != `{ viewer { name } }` || d.varsEditor.Buffer.String() != `{"id":19}` {
		t.Fatal("restored GraphQL text was overwritten by stale editor buffers")
	}
	if err := tt.Click("Query"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Format GraphQL query"); err != nil {
		t.Fatal(err)
	}
	wantQuery := "query {\n  viewer {\n    name\n  }\n}\n"
	if d.value().GraphQL.Query != wantQuery || d.queryEditor.Buffer.String() != wantQuery || d.graphql.Variables != `{"id":19}` || d.composeBody != `{"quantity": 0}` {
		t.Fatal("query formatting changed variables/raw body or was overwritten by the editor: ", d.value())
	}
	// Formatting failure leaves authored templates untouched, never expands them.
	d.graphql.Query = `query { viewer(id: {{id}}) { name } }`
	step(tt)
	if err := tt.Click("Format GraphQL query"); err != nil {
		t.Fatal(err)
	}
	if d.value().GraphQL.Query != `query { viewer(id: {{id}}) { name } }` || !tt.HasText("Format GraphQL query") {
		t.Fatal("invalid/template query was silently changed")
	}
}

func TestCredentialsAreMaskedUntilRevealed(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader.Set("Authorization", "Bearer super-secret-token")
	// The reader prints header values, so masking is visible in its text;
	// trailers keep this capture out of the editor, which masks in a field.
	a.flows[0].reqTrailer = http.Header{"X-Done": {"1"}}
	a.inspect.tab[0], a.inspect.ready = composeTabHeaders, true
	tt := newTester(t, a.view, 1280, 800)
	if tt.HasText("Bearer super-secret-token") || !tt.HasText("••••••••  masked") {
		t.Fatalf("a credential was readable before it was revealed: %q", tt.Texts())
	}
	if err := tt.Click("Reveal credentials"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Bearer super-secret-token") {
		t.Fatal("reveal did not show the captured header")
	}
	// Another exchange masks its own credentials again.
	a.picked = 1
	step(tt)
	if tt.HasText("Bearer super-secret-token") {
		t.Fatal("the previous exchange's reveal carried over")
	}
}

func TestBodyAutomaticallyChoosesAUsableMode(t *testing.T) {
	a := workspaceApp()
	// Wide enough for the panes' own rows: the format menu of a narrow
	// pane is in its ⋯ menu, which is another test.
	a.workbench.sidePercent = 40
	a.flows[0].respHeader.Set("Content-Type", "application/octet-stream")
	a.flows[0].resBody = "\x00\xffbinary"
	openResponseBody(a)
	tt := newTester(t, a.view, 1280, 800)
	if !tt.HasText("Hex") {
		t.Fatal("binary body must not default to text")
	}
	chooseBodyFormat(t, tt, "response", "Hex")
	a.flows[1].respHeader = http.Header{"Content-Type": {"application/json"}}
	a.flows[1].resBody = `{"answer":42}`
	a.picked = 1
	step(tt)
	if !tt.HasText("Pretty") || tt.HasText("Hex") {
		t.Fatal("switching requests kept an unusable body mode")
	}
}

func TestBodyTextFindKeepsContextAndCannotEditCapture(t *testing.T) {
	a := workspaceApp()
	a.tablePercent = 25
	openResponseBody(a)
	body := "before\nneedle first\nbetween\nneedle last\nafter"
	a.flows[0].resBody = body
	a.flows[0].respHeader.Set("Content-Type", "text/plain")
	tt := newTester(t, a.view, 960, 700)
	tt.Frame() // Resolve the measured layout before using the reader's coordinates.
	bodyText, ok := tt.Find("Body text")
	if !ok {
		t.Fatal("no body text reader")
	}
	// The reader is taller than the text: click its first line so the find
	// bar counts from the first match, not whichever line the center reaches.
	tt.ClickAt(ui.Point{X: bodyText.X + bodyText.W/2, Y: bodyText.Y + 8})
	tt.Key(ui.Cmd, ui.KeyF)
	if !tt.Focused("Search body") {
		t.Fatal("Find in the body reader searched traffic instead")
	}
	tt.Type("needle")
	tt.Frame()
	if !tt.HasText("1 of 2") {
		t.Fatalf("search did not count matches: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("2 of 2") {
		t.Fatal("Enter did not move to the next body match")
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	if !tt.HasText("1 of 2") {
		t.Fatal("Shift+Enter did not move to the previous body match")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("absent")
	tt.Frame()
	if !tt.HasText("No results") {
		t.Fatal("an empty search failed to explain no matches")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("must not overwrite the capture")
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != body {
		t.Fatalf("read-only reader changed or lost body bytes: %q", tt.Clipboard())
	}
}

func TestBodyWarningsStayOutsideStructuredPayloadAndClipboard(t *testing.T) {
	a := workspaceApp()
	a.tablePercent = 25
	openResponseBody(a)
	a.flows[0].resBody, a.flows[0].resError = `{"z":9007199254740993,"a":false}`, "transfer stopped"
	tt := newTester(t, a.view, 960, 600)
	tt.Frame() // Let the measured inspector choose its compact layout.
	if !tt.HasText("… incomplete body: transfer stopped") {
		t.Fatal("capture error was hidden")
	}
	chooseBodyFormat(t, tt, "response", "Pretty")
	chooseBodyFormat(t, tt, "response", "JSON")
	if tt.HasText("Body is not JSON; showing it as text") || !tt.HasText("9007199254740993") {
		t.Fatal("warning text corrupted the JSON reader or it rounded the captured ID")
	}
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Copy shown body"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != `{"z":9007199254740993,"a":false}` {
		t.Fatal("copy included display warnings or reformatted the captured bytes")
	}
	// The warning belongs to the response pane; the request pane beside it
	// must not inherit it.
	shown := 0
	for _, text := range tt.Texts() {
		if strings.Contains(text, "… incomplete body: transfer stopped") {
			shown++
		}
	}
	if shown != 1 {
		t.Fatalf("the response warning appeared %d times beside the request", shown)
	}
}

func TestBodyModeSurvivesIncomingTraffic(t *testing.T) {
	a := workspaceApp()
	// Wide enough for the panes' own rows: the format menu of a narrow
	// pane is in its ⋯ menu, which is another test.
	a.workbench.sidePercent = 40
	// Each side's representation is the reader's: trailers keep the request
	// out of the editor, which has one representation of its own.
	a.flows[0].reqTrailer = http.Header{"X-Done": {"1"}}
	openResponseBody(a)
	tt := newTester(t, a.view, 1280, 800)
	// Hex renders differently from Auto's Pretty, so a reset is observable.
	chooseBodyFormat(t, tt, "response", "Hex")
	if !tt.HasText("Hex") {
		t.Fatal("manual body mode was not selected")
	}
	a.pending = []capture.Flow{{ID: 3, Method: "GET", Scheme: "https", Host: "other.example.com", Path: "/new", Status: 200, Kind: "http"}}
	step(tt)
	if !tt.HasText("Hex") {
		t.Fatal("new traffic reset the manually selected body mode")
	}
	a.pending = []capture.Flow{{ID: 4, Method: "GET", Scheme: "https", Host: "other.example.com", Path: "/another", Status: 200, Kind: "http"}}
	step(tt)
	if !tt.HasText("Hex") {
		t.Fatal("new traffic changed the body mode while inspecting the same request")
	}
	// Each side keeps its own representation: the request still reads as
	// Pretty while the response stays in the hex dump the reader chose.
	a.inspect.tab[0] = composeTabBody
	step(tt)
	if !tt.HasText("Pretty") || !tt.HasText("Hex") {
		t.Fatalf("the two sides did not keep independent representations: %q", tt.Texts())
	}
}

func TestJSONExpansionSurvivesIncomingTraffic(t *testing.T) {
	a := workspaceApp()
	// Wide enough for the panes' own rows: the format menu of a narrow
	// pane is in its ⋯ menu, which is another test.
	a.workbench.sidePercent = 40
	openResponseBody(a)
	// Keep the nested disclosure in the visible detail pane. Tester.Click
	// cannot expand an offscreen row without scrolling it into view first.
	a.tablePercent = 25
	a.flows[0].resBody = `{"collapsed":{"hidden":"hidden-value"},"data":{"nested":{"leaf":"expanded-value"}}}`
	tt := newTester(t, a.view, 1280, 800)
	chooseBodyFormat(t, tt, "response", "JSON") // Body's JSON mode, not Capture's JSON filter.
	if !tt.HasText("collapsed") {
		t.Fatal("JSON mode was not selected")
	}
	if err := tt.Click("Expand response JSON /data/nested"); err != nil {
		t.Fatal(err)
	}
	// Named disclosures are native buttons: keyboard activation must keep
	// the same per-node expansion behavior as the pointer.
	tt.Key(0, ui.KeySpace)
	if tt.HasText(`"expanded-value"`) {
		t.Fatal("Space did not collapse the focused JSON node")
	}
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("Collapse response JSON /collapsed"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(`"expanded-value"`) || tt.HasText(`"hidden-value"`) {
		t.Fatal("JSON nodes did not expand and collapse")
	}
	// Editing the request keeps the captured response's reader as it was.
	if err := tt.Click("Edit request"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Type("?edited=1")
	if !tt.HasText(`"expanded-value"`) || tt.HasText(`"hidden-value"`) || !tt.HasText("collapsed") {
		t.Fatal("editing the request lost the reader's mode or expanded JSON nodes")
	}
	for _, id := range []int{3, 4} {
		a.pending = []capture.Flow{{ID: id, Method: "GET", Scheme: "https", Host: "other.example.com", Path: "/new", Status: 200, Kind: "http"}}
		step(tt)
		if !tt.HasText(`"expanded-value"`) || tt.HasText(`"hidden-value"`) {
			t.Fatal("incoming traffic reset the JSON expansion state")
		}
	}
	// Replacing a session can reuse a flow ID with different content. It must
	// refresh the tree rather than preserving stale parsed values.
	a.flows[0].resBody = `{"replacement":"new-value"}`
	a.replaceSession(a.flows, a.frames)
	step(tt)
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Copy shown body"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != `{"replacement":"new-value"}` || tt.HasText(`"expanded-value"`) {
		t.Fatal("changed body content did not refresh the JSON tree")
	}
}

func TestResponseDurationHoverSplitsItIntoPhases(t *testing.T) {
	a := snapshotApp()
	f := &a.flows[0]
	f.millis, f.wait, f.download = 300, 240, 60
	f.conn = conn{resolved: "203.0.113.7", lookupMs: 25, dnsFresh: true, flows: 1, tls: "TLS 1.3"}
	// The numbers, and the card on them, need a pane wide enough to print
	// them beside the tabs.
	a.workbench.sidePercent = 40
	tt := newTester(t, a.view, 1280, 800)
	r, ok := tt.Find(locales.ResponseTimeValue("300 ms"))
	if !ok {
		t.Fatalf("no duration in the status row: %q", tt.Texts())
	}
	if tt.HasText("DNS lookup") || tt.HasText("Waiting (TTFB)") {
		t.Fatal("the phases showed before hovering")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	// The lookup is part of the wait: listed apart, the phases add up to
	// the server's time rather than counting it twice. The total is in the
	// card's header, not a row of its own.
	for _, want := range []string{"300 ms", "DNS lookup", "25 ms", "Waiting (TTFB)", "215 ms", "Download", "60 ms", "connect and TLS are inside the wait"} {
		if !tt.HasText(want) {
			t.Fatalf("hover card lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Total") {
		t.Fatal("the card kept a separate total row")
	}
	if tt.HasText("The DNS lookup is the first part of the wait.") {
		t.Fatal("the card repeated the lookup in its note")
	}
}

func TestResponseHeaderShowsTheExchangeWithoutInventingAStatus(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		status      int
		failure     string
	}{
		{"success", "200 OK", 200, ""},
		{"http-error", "500 Internal Server Error", 500, ""},
		{"no-response", "No response", 0, ""},
		{"transport-error", "", 502, "connection refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := snapshotApp()
			a.flows[0].status, a.flows[0].conn.error = tc.status, tc.failure
			a.flows[0].millis, a.flows[0].bytes = 1242, 1843
			// The full-width response has room for the reason, time and size.
			tt := newTester(t, a.view, 880, 800)
			step(tt)
			if tc.title != "" {
				if _, ok := tt.Find("Response result"); !ok || !tt.HasText("1.24 s") || !tt.HasText("1.80 KB") {
					t.Fatalf("missing response header: %q", tt.Texts())
				}
				if !tt.HasText(tc.title) {
					t.Fatalf("missing response status %q: %q", tc.title, tt.Texts())
				}
			} else if _, ok := tt.Find("Response result"); ok {
				t.Fatalf("a failed send kept a status row: %q", tt.Texts())
			}
			if tc.failure != "" {
				if tt.HasText("502 Bad Gateway") {
					t.Fatal("a transport failure was presented as an upstream status")
				}
				if err := tt.Click("Explain"); err != nil {
					t.Fatal(err)
				}
				tt.Frame() // the failure scrolls into view
				if !tt.HasText("Possible causes · not confirmed") {
					t.Fatal("the response header removed connection diagnostics")
				}
			} else if tc.status != 0 {
				count := 0
				for _, text := range tt.Texts() {
					if text == tc.title {
						count++
					}
				}
				if count != 1 {
					t.Fatalf("response status repeated %d times", count)
				}
			}
		})
	}
}

func TestCapturedRequestOpensInItsOwnTabsAndKeepsItsOriginal(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	// The inspector's panes take their sizes on the first frame: click the
	// row the frame after it.
	tt.Frame()
	if err := tt.Click("Edit request"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !tt.HasText("Request pane: Headers") || !tt.HasText("Request pane: Auth") {
		t.Fatalf("a capture did not open in the request's tabs: %q", tt.Texts())
	}
	if err := tt.Click("Request pane options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "Original") {
		t.Fatal("an unchanged capture offered its own original")
	}
	tt.Key(0, ui.KeyEscape)
	// Edited, the capture is what the draft came from, and More says so.
	a.composeURL += "?page=2"
	step(tt)
	// The edited document replaces the capture's panes: they size on its
	// first frame, so the row is clicked the frame after.
	tt.Frame()
	if err := tt.Click("Request pane options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "Original") {
		t.Fatalf("an edited capture has no way back to it: %q", tt.Texts())
	}
	if err := chooseMenu(tt, "Original"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("GET /projects") || tt.HasText("?page=2") {
		t.Fatalf("the original is not the capture as recorded: %q", tt.Texts())
	}
}

func TestSourcesListsTheBusiestAndShowsTheRest(t *testing.T) {
	a := workspaceApp()
	snapshotSidebar(a, 8, 0, 0)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	// The five busiest hosts, and one row for the three the region keeps.
	// The traffic table lists the same hosts: only what is left of the
	// sidebar's edge counts.
	listed := func(name string) bool {
		r, ok := tt.Find(name)
		return ok && r.X < a.sidebarWidth
	}
	for i := 1; i <= 5; i++ {
		if host := fmt.Sprintf("service-%02d.example.com", i); !listed(host) {
			t.Fatalf("%s is not listed", host)
		}
	}
	if listed("service-06.example.com") {
		t.Fatal("Sources listed more than its first five")
	}
	if err := tt.Click("Show all domains"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !listed("service-08.example.com") {
		t.Fatal("Show all domains did not list the rest")
	}
	// The switch above the list shows the other one.
	if err := tt.Click("Apps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !listed("Browser") {
		t.Fatalf("the Apps list did not show: %q", tt.Texts())
	}
	if listed("service-01.example.com") {
		t.Fatal("the host list stayed beside the app list")
	}
}

// TestCaptureStartsBelowFourBars pins the chrome above the traffic list: the
// title bar 40, the filter bar 32, the activity row 24 and the head 24, so the
// first request starts below them all.
func TestSidebarQuietRowsShowNoZeroCount(t *testing.T) {
	a := workspaceApp()
	// Two requests, and nothing failed, nothing was slow, nothing pinned.
	tt := newTester(t, a.view, 1280, 800)
	if _, ok := tt.AccessNamed("All requests 2"); !ok {
		t.Fatalf("the traffic count is missing: %v", tt.Texts())
	}
	// One request failed, so Errors keeps its count; nothing was slow or
	// pinned, so those rows are their names alone.
	if _, ok := tt.AccessNamed("Errors 1"); !ok {
		t.Fatal("a count of one is missing")
	}
	for _, row := range []string{"Slow", "Pinned"} {
		if _, ok := tt.AccessNamed(row + " 0"); ok {
			t.Fatalf("%s shows a count of nothing", row)
		}
		if _, ok := tt.AccessNamed(row); !ok {
			t.Fatalf("%s is not listed", row)
		}
	}
}

func TestSidebarRegionsFoldAndRememberIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a := workspaceApp()
	a.settingsPath = path
	tt := newTester(t, a.view, 1280, 800)
	inSidebar := func(name string) bool {
		r, ok := tt.Find(name)
		return ok && r.X < a.sidebarWidth
	}
	if !inSidebar("api.example.com") {
		t.Fatal("Sources does not list its hosts")
	}
	clickHeading := func(tt *ui.Tester, title string) {
		t.Helper()
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("%s has no heading", title)
		}
		// The title, not the heading's middle: Sources has its switch there.
		tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
		tt.Frame()
	}
	clickHeading(tt, "Sources")
	if a.regionOpen("sources").Peek() || inSidebar("api.example.com") {
		t.Fatal("the heading did not fold its region away")
	}
	// The choice is the person's: it survives the next launch.
	a.lastSave = time.Time{}
	if err := a.persistSettings(); err != nil {
		t.Fatal(err)
	}
	saved, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.SidebarClosed, []string{"sources"}) {
		t.Fatalf("saved regions = %v", saved.SidebarClosed)
	}
	b := workspaceApp()
	b.shutRegions = slices.Clone(saved.SidebarClosed)
	if b.regionOpen("sources").Peek() {
		t.Fatal("the folded region opened again on the next launch")
	}
	if !b.regionOpen("traffic").Peek() || !b.regionOpen("collections").Peek() {
		t.Fatal("an open region started folded")
	}
	tt2 := newTester(t, b.view, 1280, 800)
	if r, ok := tt2.Find("api.example.com"); ok && r.X < b.sidebarWidth {
		t.Fatal("a folded Sources region still lists its hosts")
	}
	clickHeading(tt, "Sources")
	if !a.regionOpen("sources").Peek() || !inSidebar("api.example.com") {
		t.Fatal("the heading did not bring its region back")
	}
}

func TestSidebarHidesAndComesBack(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	if !a.sidebarShown() {
		t.Fatal("the sidebar starts shown")
	}
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sidebarShown() {
		t.Fatal("the title bar's switch did not hide the sidebar")
	}
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sidebarShown() {
		t.Fatal("the title bar's switch did not bring the sidebar back")
	}
	// A window too narrow for the sidebar puts it aside by itself, and the
	// choice it was left with comes back when there is room again.
	tt.Resize(sidebarMinWidth-1, 800)
	tt.Frame()
	if a.sidebarShown() {
		t.Fatalf("the sidebar stayed beside a %d point window", sidebarMinWidth-1)
	}
	tt.Resize(1280, 800)
	tt.Frame()
	if !a.sidebarShown() {
		t.Fatal("the sidebar did not come back with the window")
	}
	// Hidden by hand, it stays hidden.
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Resize(sidebarMinWidth-1, 800)
	tt.Frame()
	tt.Resize(1280, 800)
	tt.Frame()
	if a.sidebarShown() {
		t.Fatal("a hidden sidebar came back on its own")
	}
}

func TestEmptyCaptureOffersTheProxyAndClientSetup(t *testing.T) {
	a := workspaceApp()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	a.srv = srv
	a.flows = nil
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	if !tt.HasText("Capture is stopped") {
		t.Fatalf("the empty list says something else: %v", tt.Texts())
	}
	// Setting up a client is the first thing a capture needs.
	if err := tt.Click("Set up a client…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.clientUI.open {
		t.Fatal("the empty list did not open Client setup")
	}
	a.clientUI.open = false
	step(tt)
	// A listener that is not running can be started from here.
	if srv.Running() {
		t.Fatal("the fixture listener started on its own")
	}
	if err := tt.Click("Start capture"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitAppSignal(t, a, srv.Running, tt.Frame, func() string { return "the empty list did not start the proxy" })
	a.setRecordingPaused(true)
	step(tt)
	if !tt.HasText(locales.PausedCaptureHint()) || tt.HasText(locales.ConnectClientToCapture()) {
		t.Fatal("paused capture still asks for client setup")
	}
	if err := tt.Click(locales.ResumeCapture()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if a.recordingPaused || !tt.HasText(locales.ConnectClientToCapture()) {
		t.Fatal("resuming did not return to the waiting state")
	}
}

func TestCaptureStartsBelowThreeBars(t *testing.T) {
	a := workspaceApp()
	// The timeline shares the toolbar's row once two buckets have traffic.
	a.flows[0].at = time.Now()
	a.flows[1].at = a.flows[0].at.Add(-activityStep)
	a.recount()
	a.applyFilter()
	const height = 800
	tt := newTester(t, a.view, 1600, height)
	tt.Frame() // Let the measured table width replace the initial estimate.
	search, ok := tt.Find("Search traffic")
	if !ok || search.H != uikit.HeightPaneSearch || search.Y < uikit.HeightBar {
		t.Fatalf("the filter bar's field is not a control under the title bar: %v", search)
	}
	activity, ok := tt.Find("Activity strip")
	if !ok || activity.H < uikit.HeightStatus || activity.H > uikit.HeightTabs {
		t.Fatalf("the activity plot is not the toolbar's height: %v", activity)
	}
	head, ok := tt.Find("#")
	if !ok || head.H != uikit.HeightRow {
		t.Fatalf("the table's head is not 24 high: %v", head)
	}
	want := float32(uikit.HeightBar + uikit.HeightTabs + uikit.HeightRow)
	if top := head.Y + head.H; top < want {
		t.Fatalf("the first request row starts at %g, above the %g the three bars take", top, want)
	}
	if activity.Y+activity.H > head.Y {
		t.Fatalf("the bars overlap the table: activity %v, head %v", activity, head)
	}
	if row, ok := tt.Find("api.example.com/projects"); !ok || row.Y < head.Y+head.H {
		t.Fatalf("the first request is not below the head: %v", row)
	}
	// The status bar closes the window; its buttons are the small control
	// height inside the 28-point footer.
	if footer, ok := tt.Find("Proxy status"); !ok || footer.Y < height-uikit.HeightFooter || footer.Y+footer.H > height {
		t.Fatalf("the status bar is not the last row of the window: %v", footer)
	}
}

func TestSidebarRegionsScrollApart(t *testing.T) {
	a := workspaceApp()
	// Twenty hosts above the sessions: Sources cannot show all it holds, and
	// scrolling it may not push the sessions away.
	snapshotSidebar(a, 20, 3, 14)
	a.sourcesAll = true
	tt := newTester(t, a.view, 1280, 800)
	// The sidebar's regions take the room the window leaves once the first
	// layout has measured it; a second frame settles their heights.
	tt.Frame()
	sessions, ok := tt.Find("Sessions")
	if !ok {
		t.Fatal("the sessions region is not on screen beside a long list of hosts")
	}
	first, ok := tt.Find("service-01.example.com")
	if !ok {
		t.Fatal("the traffic region is not on screen")
	}
	search, ok := tt.Find("Search sources")
	if !ok || search.Y+search.H > first.Y {
		t.Fatal("source search should sit above the first host")
	}
	tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 120)
	tt.Frame()
	host, ok := tt.Find("service-01.example.com")
	if !ok || host.Y >= first.Y {
		t.Fatalf("the traffic region did not scroll: %v → %v", first.Y, host.Y)
	}
	if after, ok := tt.Find("Search sources"); !ok || after.Y != search.Y {
		t.Fatal("scrolling the hosts moved the source search")
	}
	if after, ok := tt.Find("Sessions"); !ok || after.Y != sessions.Y {
		t.Fatalf("scrolling the hosts moved the sessions: %v → %v", sessions.Y, after.Y)
	}
}

func TestNarrowResponsePaneKeepsItsTabsAndNumbers(t *testing.T) {
	a := workspaceApp()
	a.flows[0].millis, a.flows[0].bytes = 1242, 1843
	// The inspector beside the list is narrow: the body view switcher and
	// the tabs still fit, and the status, duration and size stay on the row.
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("Response pane: Body"); err != nil {
		t.Fatalf("Body tab is not wholly visible: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Response body format") {
		t.Fatalf("the body view switcher is missing: %q", tt.Texts())
	}
	for _, tab := range []string{"Headers", "Cookies", "Timing", "Body"} {
		if err := tt.Click("Response pane: " + tab); err != nil {
			t.Fatalf("%s tab is not wholly visible: %v", tab, err)
		}
		tt.Frame()
		if tab == "Body" && !tt.HasText("Response body format") {
			t.Fatalf("the Body tab lost its view switcher: %q", tt.Texts())
		}
		if tab != "Body" && tt.HasText("Response body format") {
			t.Fatalf("the %s tab kept the Body view's second row: %q", tab, tt.Texts())
		}
	}
	if !tt.HasText("200 OK") {
		t.Fatalf("the response bar lost its status: %q", tt.Texts())
	}
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("1.80 KB") {
		t.Fatalf("the pane's menu does not report the hidden size: %q", tt.Texts())
	}
}

// openEditorResponse opens the saved request in the editor and gives it a
// response, the way a send does.
func openEditorResponse(t *testing.T, tt *ui.Tester, a *app) {
	t.Helper()
	tt.Key(ui.Cmd, ui.Key2)
	if err := tt.Click("List projects"); err != nil {
		t.Fatalf("the saved request is not reachable: %v", err)
	}
	d := a.requestDocument
	if d == nil {
		t.Fatal("the saved request did not open")
	}
	d.response = &capture.Flow{Status: 201, Millis: 1242, Bytes: 1843,
		ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: `{"id":73}`}
	// A fixture is put on screen; it did not arrive from a send, so it
	// leaves the divider where the reader has it.
	d.responseShown()
	step(tt)
}

func TestResponseToolsFollowVisibleText(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	openEditorResponse(t, tt, a)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.FindInText())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("73")
	step(tt)
	if n, _ := a.requestDocument.responseEditor.FindMatches(); n != 1 {
		t.Fatal("find did not search the first response")
	}
	click(locales.CloseBodySearch())
	click(locales.CopyShownBody())
	if tt.Clipboard() != "{\n  \"id\": 73\n}" {
		t.Fatal("copy lost the pretty formatting")
	}
	click(locales.ResponseBodyFormatLabel())
	click("Raw")
	click(locales.CopyShownBody())
	if tt.Clipboard() != `{"id":73}` {
		t.Fatal("copy kept the previous formatting")
	}
	click("1.24 s")
	if !tt.HasText(locales.InspectTimingInCapture()) {
		t.Fatal("duration did not open timing")
	}
}

func TestResponseHeaderSearchOnlyMatchesVisibleValues(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	openEditorResponse(t, tt, a)
	d := a.requestDocument
	d.response.ResponseHeader["X-Repeat"] = []string{"North", "South"}
	d.response.ResponseHeader.Set("Set-Cookie", "sample=north")
	for _, label := range []string{"Response pane: Headers", locales.SearchResponseHeaders()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Type("NORTH")
	tt.Frame()
	if !tt.HasText("North") || tt.HasText("South") || tt.HasText("Set-Cookie") || !tt.HasText(locales.ResponseHeadersCount(1)) {
		t.Fatal("filter did not isolate the matching visible line")
	}
	if err := tt.Click(locales.RevealCredentials()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("sample=north") || !tt.HasText(locales.ResponseHeadersCount(2)) {
		t.Fatal("revealing did not update the filtered rows")
	}
	d.responseArrived()
	step(tt)
	if tt.HasText("sample=north") || d.headerReveal {
		t.Fatal("next response inherited the reveal")
	}
}

// The editor's response pane carries the body's view switcher and its five
// compact body tools beside its tabs; the numbers stay on the row, and the
// rarer actions are in the pane's menu.
func TestEditorResponsePaneKeepsItsTabsBesideTheRequest(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	openEditorResponse(t, tt, a)
	for _, tab := range []string{"Body", "Headers", "Cookies", "Timing"} {
		if err := tt.Click("Response pane: " + tab); err != nil {
			t.Fatalf("%s tab is not wholly visible in the editor: %v", tab, err)
		}
		tt.Frame()
	}
	if err := tt.Click("Response pane: Body"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("1.24 s") || !tt.HasText("1.80 KB") {
		t.Fatalf("the response lost its duration and size: %q", tt.Texts())
	}
	if !tt.HasText("Response body format") {
		t.Fatalf("the body view switcher is missing: %q", tt.Texts())
	}
	if tt.HasText("Decode…") {
		t.Fatalf("Decode took the tabs' room: %q", tt.Texts())
	}
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Decode…") {
		t.Fatalf("the pane's menu does not offer Decode: %q", tt.Texts())
	}
	// The status has its own slot: the last tab ends before it begins.
	status, ok := tt.Find("201 Created")
	timing, found := tt.Find("Response pane: Timing")
	if !ok || !found || timing.X+timing.W > status.X {
		t.Fatalf("the status overlaps the tabs: status %v, Timing %v", status, timing)
	}
}

// Without the sidebar the list is wider, and the inspector beside it narrower.
// The tabs keep the row there too, and the duration column stays inside the
// list rather than losing its last letter to the edge.
func TestInspectorWithoutTheSidebarKeepsItsTabsAndDuration(t *testing.T) {
	a := workspaceApp()
	a.workbench.sidebarHidden = true
	tt := newTester(t, a.view, 1280, 800)
	for _, tab := range []string{"Body", "Headers", "Cookies", "Timing"} {
		if err := tt.Click("Response pane: " + tab); err != nil {
			t.Fatalf("%s tab is not wholly visible without the sidebar: %v", tab, err)
		}
		tt.Frame()
	}
	table, ok := tt.Find("Captured requests")
	duration, found := tt.Find("Duration")
	if !ok || !found {
		t.Fatal("the duration column left the list")
	}
	// The right edge must leave the entire timing column visible.
	if duration.W != uikit.Scaled(92) || duration.X+duration.W > table.X+table.W {
		t.Fatalf("the duration column was cut to %.0f wide at %.0f, the list ends at %.0f",
			duration.W, duration.X, table.X+table.W)
	}
}

// A header value reads whole when it is a common media type: the key column
// gives way to it, and a longer value still reads in full on hover.
func TestHeaderValueColumnFitsACommonMediaType(t *testing.T) {
	a := workspaceApp()
	needed := ui.ShapeText("application/json", style.Of(style.FontSize(uikit.TextBody), style.Font(uikit.FontMono)), 0).Width
	tt := newTester(t, a.view, 1280, 800)
	tt.Key(ui.Cmd, ui.Key2)
	if err := tt.Click("List projects"); err != nil {
		t.Fatal(err)
	}
	a.requestDocument.loadHeaders("Accept: application/json\nContent-Type: application/json", nil)
	step(tt)
	cell, ok := tt.Find("header value 2")
	if !ok {
		t.Fatalf("the second header value is not on screen: %q", tt.Texts())
	}
	if cell.W < needed+8 {
		t.Fatalf("the value cell is %.0f wide, %q needs %.0f plus its padding", cell.W, "application/json", needed)
	}
}

// The URL field teaches the paste shortcut in both languages; a cURL command
// pasted there is already imported by pasteURLImport.
func TestRequestURLPlaceholderMentionsCurl(t *testing.T) {
	for _, tc := range []struct{ locale, want string }{
		{"en", "Enter a URL or paste a cURL command (Ctrl/Cmd+L to focus)"},
		{"zh-Hans", "输入 URL 或粘贴 cURL 命令（Ctrl/Cmd+L 聚焦）"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			useMessagesLocale(t, tc.locale)
			a := workspaceApp()
			a.openCompose()
			tt := newTester(t, a.view, 960, 700)
			setLocale(t, tt, tc.locale)
			tt.Frame()
			field, ok := tt.AccessByRole(ui.RoleTextField, locales.Url())
			if !ok || field.Placeholder != tc.want {
				t.Fatalf("URL placeholder = %q (found %v), want %q", field.Placeholder, ok, tc.want)
			}
		})
	}
}

// The search field names the operators while it has room for the whole
// sentence, and only what it searches when it does not. At 1600 the toolbar
// can hold the timeline, the protocol filters and the whole sentence. At 480
// the field is about 100 points short of it on every platform's text
// measurement; 600 sat within a few points of the threshold and flipped with
// Pango's narrower glyphs on Linux.
func TestSearchPlaceholderYieldsToANarrowField(t *testing.T) {
	for _, tc := range []struct {
		width int
		want  string
	}{{1600, locales.SearchPlaceholder()}, {480, locales.SearchHostOrPath()}} {
		a := workspaceApp()
		tt := newTester(t, a.view, float32(tc.width), 800)
		tt.Frame()
		tt.Frame()
		field := a.search.Bounds()
		got := searchPlaceholder(field.W)
		if got != tc.want {
			t.Errorf("width %d: placeholder %q, want %q (field %+v)", tc.width, got, tc.want, field)
		}
	}
}

// With no traffic in the activity window the sparkline draws nothing, so the
// search field reaches the type chips instead of leaving its slot empty.
func TestSearchFieldFillsAnEmptyActivitySlot(t *testing.T) {
	a := workspaceApp() // its flows are outside the five-minute window
	tt := newTester(t, a.view, 1500, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()
	field := a.search.Bounds()
	chip, ok := tt.Find(locales.ProtocolAndContentType("HTML"))
	if media, shown := tt.Find(locales.ProtocolAndContentType("Media")); shown {
		chip = media
	}
	follow, ok2 := tt.Find(locales.AutoSelect())
	if !ok || !ok2 {
		t.Fatalf("the resource strip or Auto-select is not drawn: %v", tt.Texts())
	}
	if gap := follow.X - (chip.X + chip.W); gap > 24 {
		t.Errorf("%g points of empty room between the type chips and Auto-select (field %+v); the search field should take it", gap, field)
	}
}

// The window is one chrome surface: the title bar, the sidebar and the footer
// are the same color, and the screen floats on them as a canvas panel with a
// gutter at the window's right edge (and at its left while the sidebar is
// away).
func TestShellIsOneSurfaceAroundTheRaisedPanel(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		a := workspaceApp()
		a.workbench.sidebarHidden = hidden
		tt := newTester(t, a.view, 1280, 800)
		im := tt.Image()
		// The bar's own surface, clear of the search field at its middle
		// and of the controls at either end.
		chrome := im.RGBAAt(1000, 20)
		for _, at := range []struct {
			name string
			x, y int
		}{{"title bar", 1000, 20}, {"footer", 640, 790}} {
			if got := im.RGBAAt(at.x, at.y); got != chrome {
				t.Fatalf("sidebarHidden=%t: the %s is %v, not the shell's %v", hidden, at.name, got, chrome)
			}
		}
		if !hidden {
			// The sidebar is part of the shell: the brand's row, the sidebar
			// and the footer are one surface, with no seam at the top left.
			// Probe below the last row and its controls: rows, the Sources
			// segmented control and the collection tree move with the sidebar's
			// content and the window's text scale, and a control's face is not
			// a seam.
			if got := im.RGBAAt(100, 600); got != chrome {
				t.Fatalf("the sidebar is %v, not the shell's %v", got, chrome)
			}
		}
		canvas := im.RGBAAt(640, 300)
		if canvas == chrome {
			t.Fatalf("sidebarHidden=%t: the panel is the shell's own color", hidden)
		}
		// The panel runs to the window's right edge; its left edge is the
		// sidebar, or the shell once the sidebar is away.
		if got := im.RGBAAt(1276, 300); got == chrome {
			t.Fatalf("the panel stops short of the window's right edge: %v", got)
		}
		if hidden {
			if got := im.RGBAAt(4, 300); got != chrome {
				t.Fatalf("the panel runs to the window's left edge: %v", got)
			}
		}
	}
}

// The title bar's layout button pins a request's two panes either way,
// instead of only following the width.
func TestRequestLayoutTogglePinsTheSplit(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("Stacked layout"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := a.requestDocument; d.split == nil || *d.split {
		t.Fatal("the request did not stack")
	}
	if err := tt.Click("Side by side layout"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := a.requestDocument; d.split == nil || !*d.split {
		t.Fatal("the request did not go side by side")
	}
}

// The breadcrumb's request name edits in place, as Postman's does. Clicking
// it does not open the rename dialog, Enter writes the draft's name, and the
// change stays unsaved until Save.
func TestRequestNameEditsInline(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	tt := newTester(t, a.view, 1440, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	d := a.requestDocument
	if err := tt.Click(locales.RenameRequest()); err != nil {
		t.Fatalf("click the breadcrumb name: %v", err)
	}
	tt.Frame()
	if a.renameOpen {
		t.Fatal("clicking the name opened the rename dialog")
	}
	if a.titleEdit.id != d.id {
		t.Fatalf("the name did not become an inline input: %+v", a.titleEdit)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed inline")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.composeName != "Renamed inline" {
		t.Fatalf("name after Enter = %q", d.composeName)
	}
	if !d.dirty() {
		t.Fatal("an inline rename must stay a draft change until Save")
	}
	if a.titleEdit.id != 0 {
		t.Fatal("the inline editor stayed open after Enter")
	}
}

// A breadcrumb segment is a link back to its folder: clicking one reveals
// that path in the sidebar, expanding the ancestors it needs. Each segment
// names its own folder, so the first leaves the deeper folder closed.
func TestBreadcrumbSegmentRevealsItsFolder(t *testing.T) {
	a := workspaceApp()
	a.addDocument(a.requests[0], "")
	a.collectionShown("Workspace").Set(false)
	a.collectionShown("Workspace/API").Set(false)
	a.workbench.sidebarHidden, a.requestQuery = true, "hello"
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("Workspace"); err != nil {
		t.Fatalf("click the first breadcrumb segment: %v", err)
	}
	tt.Frame()
	if !a.collectionShown("Workspace").Peek() {
		t.Fatal("the first segment did not expand Workspace")
	}
	if a.collectionShown("Workspace/API").Peek() {
		t.Fatal("the first segment expanded a folder it does not name")
	}
	if a.workbench.sidebarHidden || a.requestQuery != "" {
		t.Fatalf("the sidebar stayed hidden (%t) or filtered (%q)", a.workbench.sidebarHidden, a.requestQuery)
	}
	if err := tt.Click("Workspace/API"); err != nil {
		t.Fatalf("click the second breadcrumb segment: %v", err)
	}
	tt.Frame()
	if !a.collectionShown("Workspace").Peek() || !a.collectionShown("Workspace/API").Peek() {
		t.Fatalf("the second segment left its path closed: %v", a.collectionOpen)
	}
}

// The inspector's own shortcut detaches and docks it, without opening the
// command palette.
func TestInspectorShortcutDetaches(t *testing.T) {
	a := workspaceApp()
	a.picked = 0
	tt := newTester(t, a.view, 1280, 800)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	tt.Frame()
	if !a.inspectorDetached {
		t.Fatal("Cmd+Shift+I did not detach the inspector")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	tt.Frame()
	if a.inspectorDetached {
		t.Fatal("Cmd+Shift+I did not dock the inspector")
	}
}

func TestDockFromDetachedWindow(t *testing.T) {
	a := workspaceApp()
	a.picked = 0
	a.inspectorDetached = true
	tt := newTester(t, a.inspectorWindowView, 900, 700)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.inspectorDetached {
		t.Fatal("Escape did not dock the newly opened window")
	}
	a.inspectorDetached = true
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	tt.Frame()
	if a.inspectorDetached {
		t.Fatal("Cmd+Shift+I did not dock from the window header")
	}
}

// Detaching the inspector leaves the table with the whole window, and docking
// it puts the same panes back without losing the selection.
func TestDetachedInspectorLeavesTheTableTheWholeWindow(t *testing.T) {
	a := workspaceApp()
	a.picked = 0
	tt := newTester(t, a.view, 1280, 800)
	if !tt.HasText("Request inspector") {
		t.Fatal("the docked inspector is missing")
	}
	a.openInspectorWindow()
	step(tt)
	if !a.inspectorDetached {
		t.Fatal("the inspector did not detach")
	}
	if tt.HasText("Request inspector") {
		t.Fatal("the main window still draws the detached inspector")
	}
	a.closeInspectorWindow()
	step(tt)
	if a.inspectorDetached {
		t.Fatal("the inspector did not dock")
	}
	if !tt.HasText("Request inspector") {
		t.Fatal("the docked inspector did not come back")
	}
}

// The footer carries the list's own actions: Clear asks before it removes
// anything, Filter opens the filters, and Auto-follow puts the list back on
// the newest request.
func TestFooterActionsClearFilterAndFollow(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		tt.Frame()
	}
	click("Filters…")
	if !a.views.filterOpen {
		t.Fatal("the search field's funnel did not open the filters")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("Clear")
	if !a.clearOpen || len(a.flows) != 2 {
		t.Fatal("the footer's Clear removed traffic without asking")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// A manual pick turns Auto-select off; its button brings it back.
	for i := range 60 {
		a.flows = append(a.flows, flow{id: 100 + i, method: "GET", scheme: "https", host: "api.example.com", path: fmt.Sprintf("/more/%d", i), url: fmt.Sprintf("https://api.example.com/more/%d", i), status: 200})
	}
	a.applyFilter()
	step(tt)
	table, _ := tt.Find("Captured requests")
	tt.Scroll(ui.Point{X: table.X + table.W/2, Y: table.Y + table.H/2}, 0, -1e6)
	tt.Frame()
	click("api.example.com/projects")
	if a.autoSelect {
		t.Fatal("a manual pick left Auto-select on")
	}
	click("Follow new requests")
	if !a.following() || a.picked != len(a.visible)-1 {
		t.Fatal("the toolbar's Auto-select did not select the newest request")
	}
	click("Clear")
	click("Clear unpinned requests")
	if a.clearOpen || len(a.flows) != 0 {
		t.Fatalf("after confirming, the question is open: %v, with %d requests left", a.clearOpen, len(a.flows))
	}
}

// The response pane's own status row names the last result, so the footer does
// not repeat it while that pane is on screen. A custom protocol's pane has no
// such row, so the footer keeps the result there.
func TestFooterDoesNotRepeatTheResponsePaneResult(t *testing.T) {
	a := workspaceApp()
	a.page = pageRequest
	if got := a.footerCountsText(); got != "" {
		t.Fatalf("footer says %q before a send, want nothing", got)
	}
	a.requestDocument = a.newDocument(savedRequest{Method: "POST", URL: "https://api.example.com/projects"}, "")
	a.requestDocument.response = &capture.Flow{Status: 201, Millis: 47, Bytes: 43}
	if got := a.footerCountsText(); got != "" {
		t.Fatalf("footer repeats the response pane's result: %q", got)
	}
	a.requestDocument.protocol = "gRPC"
	if got, want := a.footerCountsText(), "201 Created · 47 ms · 43 B"; got != want {
		t.Fatalf("footer says %q, want %q for a pane without a status row", got, want)
	}
}

func TestFooterTrafficTotalsAndRates(t *testing.T) {
	a := workspaceApp()
	now := time.Now()
	a.flows = []flow{
		{reqSize: 100, bytes: 200, resSize: 200, at: now.Add(-time.Second)},
		{reqSize: 50, bytes: 50, resSize: 50, at: now.Add(-time.Minute)},
	}
	sent, received, sentRate, receivedRate := a.trafficTotals(now)
	if sent != 150 || received != 250 {
		t.Fatalf("totals sent %d received %d, want 150/250", sent, received)
	}
	if sentRate != 10 || receivedRate != 20 {
		t.Fatalf("rates sent %d/s received %d/s, want 10/20 over the window", sentRate, receivedRate)
	}
	if got := a.footerTrafficText(); got != "↓ 20 B/s ↑ 10 B/s · 400 B" {
		t.Fatalf("traffic text %q", got)
	}
}

// The activity strip is a timeline of what is in its window: it is not drawn
// before the first request, and Clear takes the empty row away with the
// traffic rather than leaving a timestamp above the table.
func TestActivityStripShowsOnlyATimeline(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 800)
	tt.Frame()
	if _, ok := tt.Find("Activity time range"); ok {
		t.Fatal("the strip is drawn before anything was captured")
	}
	now := time.Now().Truncate(activityStep)
	a.pending = []capture.Flow{{ID: 1, Method: "GET", Host: "example.test", Path: "/one", Kind: "http", Status: 200, At: now}}
	a.drain()
	step(tt)
	if _, ok := tt.Find("Activity time range"); ok {
		t.Fatal("a single bucket displaced the filters")
	}
	a.pending = []capture.Flow{{ID: 2, Method: "GET", Host: "example.test", Path: "/two", Kind: "http", Status: 200, At: now.Add(activityStep)}}
	a.drain()
	step(tt)
	if _, ok := tt.Find("Activity time range"); !ok {
		t.Fatalf("two occupied buckets did not bring the strip: %q", tt.Texts())
	}
	a.clearCaptured()
	step(tt)
	if len(a.flows) != 0 {
		t.Fatalf("%d flows survived Clear", len(a.flows))
	}
	if _, ok := tt.Find("Activity time range"); ok {
		t.Fatal("an empty timeline still takes a row above the table")
	}
}

// The capture's clock is the footer count's tip: the timeline row shows it
// only while there is a timeline to show.
func TestCaptureTimeLivesInTheFooterCountTip(t *testing.T) {
	a := workspaceApp()
	a.flows[0].at = time.Now()
	a.recount()
	a.applyFilter()
	if tip := a.footerCountsTip(); !strings.HasPrefix(tip, "Captured through ") {
		t.Fatalf("the footer count's tip = %q, want the capture's clock", tip)
	}
}

func TestToolbarFollowIsIndependentOfRecording(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	a.srv = requestProxy(t)
	a.autoSelect = true
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	plain, ok := tt.Find("Follow new requests")
	if !ok || !tt.Checked("Follow new requests") || !tt.HasText(locales.AutoSelectOn()) {
		t.Fatalf("no Auto-select button: %q", tt.Texts())
	}
	if err := tt.Click("Follow new requests"); err != nil {
		t.Fatal(err)
	}
	if tt.Checked("Follow new requests") || !tt.HasText(locales.AutoSelectOff()) || !tt.HasText(locales.RecordingState()) {
		t.Fatalf("stopping follow should leave recording on: %q", tt.Texts())
	}
	for _, tc := range []struct {
		count int
		label string
	}{{6, "Follow +6"}, {99, "Follow +99"}, {100, "Follow 99+"}} {
		a.newRows = tc.count
		step(tt)
		if button, ok := tt.Find("Follow new requests"); !ok || button != plain || !tt.HasText(tc.label) {
			t.Fatalf("%d arrivals: want %q at %v, got %v", tc.count, tc.label, plain, button)
		}
	}
	if err := tt.Click(locales.PauseCapture()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if err := tt.Click("Follow new requests"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !tt.Checked("Follow new requests") || !tt.HasText(locales.RecordingPaused()) || a.pickedID != 2 {
		t.Fatal("following should select the latest request without resuming recording")
	}
}

// Auto-select at rest, under the pointer and on are three faces: on is the
// toggle's selected face, which does not read as hover.
func TestAutoSelectFacesAreDistinct(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	button, ok := tt.Find("Follow new requests")
	if !ok {
		t.Fatalf("no Auto-select button: %q", tt.Texts())
	}
	// The button's padding, left of the label's first glyph.
	face := func() (r, g, b uint8) {
		c := tt.Image().RGBAAt(int(button.X)+3, int(button.Y+button.H/2))
		return c.R, c.G, c.B
	}
	a.autoSelect = false
	step(tt)
	tt.Advance(400 * time.Millisecond)
	restR, restG, restB := face()
	a.autoSelect = true
	step(tt)
	tt.Advance(400 * time.Millisecond)
	onR, onG, onB := face()
	tt.MoveTo(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	hoverR, hoverG, hoverB := face()
	if restR == onR && restG == onG && restB == onB || restR == hoverR && restG == hoverG && restB == hoverB || onR == hoverR && onG == hoverG && onB == hoverB {
		t.Fatalf("faces read alike: rest (%d,%d,%d), on (%d,%d,%d), hover (%d,%d,%d)", restR, restG, restB, onR, onG, onB, hoverR, hoverG, hoverB)
	}
}

// Breakpoints is a switch on the toolbar: while it is on its icon sits on the
// selected face, not the bare toolbar the off state shows.
func TestBreakpointsToolbarShowsItsOnFace(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	face := func() (r, g, b uint8) {
		t.Helper()
		button, ok := tt.Find(locales.Breakpoints())
		if !ok {
			t.Fatalf("no Breakpoints button: %q", tt.Texts())
		}
		c := tt.Image().RGBAAt(int(button.X)+3, int(button.Y+button.H/2))
		return c.R, c.G, c.B
	}
	offR, offG, offB := face()
	a.breakOn = true
	a.srv.SetBreak(true)
	step(tt)
	onR, onG, onB := face()
	if offR == onR && offG == onG && offB == onB {
		t.Fatalf("Breakpoints on looks like off: (%d,%d,%d)", onR, onG, onB)
	}
}

// Tools that are on sit at the footer's end; the ones the window has no room
// for fold into a count that lists them, rather than running under the edge.
func TestFooterToolChipsFoldIntoACount(t *testing.T) {
	a := workspaceApp()
	// Every tool that can be on, so the bar has to fold at the window's
	// narrowest: the footer's own Filter and counts no longer take room.
	a.breakOn, a.throttle, a.allowOn, a.upstream = true, capture.Presets[1], true, "http://127.0.0.1:9"
	a.srv = requestProxy(t)
	a.srv.SetNoCaching(true)
	snapshotProfiles(a)
	// A long profile name is what makes a bar of tools run out of room at
	// the window's narrowest.
	a.profiles.set.Profiles[0].Name = "Staging and the pre-release cluster of the platform team"
	tt := newTester(t, a.view, 960, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	folded := ""
	for _, text := range tt.Texts() {
		if len(text) > 1 && text[0] == '+' {
			folded = text
		}
	}
	if folded == "" {
		t.Fatalf("the footer did not fold its chips: %q", tt.Texts())
	}
	// Every chip that stayed is inside the window, and none runs under the
	// count of the rest.
	if r, ok := tt.Find("Active tool: Breakpoints"); ok && r.X+r.W > 900 {
		t.Fatalf("a chip runs past the window's edge: %v", r)
	}
	if err := tt.Click(folded); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("No Caching") {
		t.Fatalf("the folded chips are not in the count's list: %q", tt.Texts())
	}
}

// A request's runs and examples live in the right sidebar with Variables,
// Code and Info, not in a column of the response: the response keeps its tabs
// and numbers at the widths where the old column took half of them.
func TestRequestRunsOpenInTheRightSidebar(t *testing.T) {
	for _, width := range []int{1280, 1600} {
		a := workspaceApp()
		a.page = pageRequest
		a.library.root = t.TempDir()
		tt := newTester(t, a.view, float32(width), 800)
		setLocale(t, tt, "en-US")
		if err := tt.Click("List projects"); err != nil {
			t.Fatal(err)
		}
		d := a.requestDocument
		d.response = &capture.Flow{Status: 200, Millis: 12, ResponseBody: `{}`}
		d.responseArrived()
		step(tt)
		tt.Frame()
		if a.rightSidebar.open || tt.HasText("Request runs") {
			t.Fatalf("width %d: the right sidebar opened without the reader asking", width)
		}
		if err := tt.Click("Open request runs"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.rightSidebar.open || a.rightSidebar.tab != rightRuns {
			t.Fatalf("width %d: Open request runs did not choose the sidebar's Runs panel (open %t, tab %d)",
				width, a.rightSidebar.open, a.rightSidebar.tab)
		}
		if !tt.HasText(locales.NotSentYet()) {
			t.Fatalf("width %d: the empty Runs panel has no hint: %q", width, tt.Texts())
		}
		if _, ok := tt.Find("Response pane: Body"); !ok {
			t.Fatalf("width %d: the response lost its tabs beside the sidebar: %q", width, tt.Texts())
		}
	}
}

func TestEnvironmentSelectSitsInTheDocumentStrip(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Name: "Create project", Method: "POST", URL: "https://api.example.com/projects", Body: `{"name":"Demo project"}`}, "")
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	env, ok := tt.Find("Active environment")
	if !ok {
		t.Fatalf("the request has no environment select: %q", tt.Texts())
	}
	save, ok := tt.AccessByRole(ui.RoleButton, locales.Save())
	if !ok {
		t.Fatal("the breadcrumb row lost Save")
	}
	if env.Y < uikit.HeightBar || env.Y+env.H > save.Bounds.Y {
		t.Fatalf("environment %v is not in the document strip above the breadcrumb %v", env, save.Bounds)
	}
	// Live is the traffic, not a request: it has no request environment.
	a.activateDocument(nil)
	step(tt)
	if _, ok := tt.Find("Active environment"); ok {
		t.Fatal("Live kept the request environment select")
	}
	a.openSaved(a.requests[0].key())
	step(tt)
	if _, ok := tt.Find("Active environment"); !ok {
		t.Fatal("a request tab lost its environment select")
	}
}

// The Body tab's tools put the type control first, then the content type,
// the view select for Raw and Format, 4 points apart, as one toolbar row. The
// row never wraps into a second line.
func TestRequestBodyToolsLayout(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{{"wide", 1800}, {"narrow", 1280}} {
		t.Run(tc.name, func(t *testing.T) {
			a := snapshotApp()
			a.addDocument(savedRequest{Name: "Create project", Method: "POST", URL: "https://api.example.com/projects", Body: `{"name":"Demo project"}`}, "")
			a.composeTab = composeTabBody
			tt := newTester(t, a.view, float32(tc.width), 800)
			tt.Frame()
			bodyType, ok := tt.AccessNamed(locales.RequestBodyType())
			if !ok {
				t.Fatal("the body type control is missing")
			}
			reader, ok := tt.AccessNamed(locales.ReadBodyAs())
			if !ok {
				t.Fatal("the body reader select is missing")
			}
			format, ok := tt.AccessNamed(locales.FormatBody())
			if !ok {
				t.Fatal("the body format action is missing")
			}
			center := func(r ui.Rect) float32 { return r.Y + r.H/2 }
			if center(bodyType.Bounds) != center(reader.Bounds) || center(reader.Bounds) != center(format.Bounds) {
				t.Fatalf("body tools are not one row: type %v, reader %v, format %v", bodyType.Bounds, reader.Bounds, format.Bounds)
			}
			if bodyType.Bounds.X >= reader.Bounds.X {
				t.Fatalf("body type is not left of the reader: %v, %v", bodyType.Bounds, reader.Bounds)
			}
			content, ok := tt.AccessNamed(locales.ContentType())
			if !ok {
				t.Fatal("the Raw body's format select is missing")
			}
			if content.Bounds.X <= bodyType.Bounds.X+bodyType.Bounds.W || content.Bounds.X >= reader.Bounds.X {
				t.Fatalf("body format is not between type and view: type %v, format %v, view %v", bodyType.Bounds, content.Bounds, reader.Bounds)
			}
			if gap := format.Bounds.X - (reader.Bounds.X + reader.Bounds.W); gap < 3.9 || gap > 4.1 {
				t.Fatalf("format is %.1f from the view select, want 4: reader %v, format %v", gap, reader.Bounds, format.Bounds)
			}
		})
	}
}

// Every tab on the request pane's row is a whole word: a pane too narrow for
// all of them moves the last ones into More instead of fading or clipping.
func TestEditorRequestTabsStayWholeWords(t *testing.T) {
	a := workspaceApp()
	labelWidth := map[string]float32{}
	tt := newTester(t, func() {
		a.view()
		for _, label := range []string{"Headers", "Params", "Body", "Auth"} {
			labelWidth[label] = paneTextWidth(label, uikit.TextSmall, 400) + 2*uikit.SpaceS
		}
	}, 1280, 800)
	openEditorResponse(t, tt, a)
	for label, want := range labelWidth {
		r, ok := tt.Find("Request pane: " + label)
		if !ok {
			continue // It is in More.
		}
		if r.W < want-1 {
			t.Fatalf("the %s tab is cut to %.0f of %.0f", label, r.W, want)
		}
	}
	params, ok := tt.Find("Request pane: Params")
	if !ok {
		t.Fatal("the request pane lost its first tab")
	}
	headers, ok := tt.Find("Request pane: Headers")
	if !ok {
		t.Fatal("the request pane lost its headers tab")
	}
	if params.X >= headers.X {
		t.Fatalf("request tabs are not Params then Headers: Params %v, Headers %v", params, headers)
	}
	if _, ok := tt.Find("Request pane: Auth"); !ok {
		if err := tt.Click("Request pane options"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("Auth") {
			t.Fatalf("the tab that left the row is not in More: %q", tt.Texts())
		}
	}
}

// The row fills with the full ordered set, and More appears only when a view
// does not fit or the row has extra actions of its own.
func TestRequestTabsFillTheRowAndHideMoreWhenTheyFit(t *testing.T) {
	g := NewGallery("editor-http-response")
	d := g.a.requestDocument
	d.composeTab = composeTabSettings
	tt := newTester(t, g.View, 960, 800)
	tt.Frame()
	for _, label := range []string{"Params", "Headers", "Body", "Auth", "Scripts", "Settings", "Checks", "Examples", "Docs", "Cookies"} {
		if _, ok := tt.Find("Request pane: " + label); !ok {
			t.Fatalf("%s is not in the filled row: %q", label, tt.Texts())
		}
	}
	if _, ok := tt.Find("Request pane options"); ok {
		t.Fatal("More is shown although every view fits")
	}
	d.composeTab = composeTabBody
	step(tt)
	if _, ok := tt.Find("Request pane options"); !ok {
		t.Fatal("the body's own actions have no More menu")
	}
	g.Close()
}

func TestCaptureOrdersRequestsByNumberAndCaptureTime(t *testing.T) {
	a := workspaceApp()
	start := time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)
	a.flows = []flow{
		{id: 41, method: "GET", scheme: "https", host: "api.example.com", path: "/first", status: 200, at: start, millis: 90},
		{id: 7, method: "GET", scheme: "https", host: "api.example.com", path: "/last", status: 200, at: start.Add(2 * time.Second), millis: 40},
		{id: 19, method: "GET", scheme: "https", host: "api.example.com", path: "/middle", status: 200, at: start.Add(time.Second), millis: 10},
	}
	a.workbench.layout = "bottom" // Time is past the side by side table's edge.
	a.applyFilter()
	tt := newTester(t, a.view, 1440, 860)
	for _, order := range []struct {
		column string
		paths  []string
	}{
		{"#", []string{"/last", "/middle", "/first"}},
		{"Time", []string{"/first", "/middle", "/last"}},
		{"Time", []string{"/last", "/middle", "/first"}},
	} {
		if err := tt.Click(order.column); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		previous := float32(-1)
		for _, path := range order.paths {
			row, ok := tt.Find("api.example.com" + path)
			if !ok || row.Y <= previous {
				t.Fatalf("%s did not order rows as %v", order.column, order.paths)
			}
			previous = row.Y
		}
		if !tt.HasText("GET https://api.example.com/first") {
			t.Fatal("sorting changed the inspected request")
		}
	}
}

func TestCaptureKeepsSelectionAcrossListChanges(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	for id := 1; id <= defaultFlowLimit; id++ {
		path := fmt.Sprintf("/capture/%04d", id)
		a.flows = append(a.flows, flow{id: id, method: "GET", scheme: "https", host: "api.example.com", path: path, status: 200})
	}
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("api.example.com/capture/4998"); err != nil {
		t.Fatal(err)
	}
	selected := "GET https://api.example.com/capture/4998"
	if !tt.HasText(selected) {
		t.Fatal("request was not selected")
	}
	a.pending = []capture.Flow{{ID: 5001, Method: "GET", Scheme: "https", Host: "api.example.com", Path: "/capture/5001", Status: 200, Kind: "http"}}
	step(tt)
	if !tt.HasText(selected) {
		t.Fatal("evicting the oldest request changed the inspected request")
	}
	if err := tt.Click("Path"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Path"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(selected) {
		t.Fatal("sorting changed the inspected request")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("/capture/499")
	if !tt.HasText(selected) {
		t.Fatal("filtering preceding rows changed the inspected request")
	}
	if err := tt.Click("New view"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Capture view: " + a.views.label(0)); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(selected) {
		t.Fatal("returning to a view lost its selected request")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("/capture/4997")
	if !tt.HasText("GET https://api.example.com/capture/4997") {
		t.Fatal("hiding the selected request did not choose a surviving row")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("no-match")
	if tt.HasText("GET https://api.example.com/capture/4997") || !tt.HasText("No matching requests") {
		t.Fatal("an empty list still inspected a removed request")
	}
	// A replacement dataset may reuse an ID remembered by an inactive view.
	// Equal URLs keep the sort stable, so the first new request is unambiguous.
	a.replaceSession([]flow{
		{id: 1, method: "POST", scheme: "https", host: "api.example.com", path: "/replacement", status: 200},
		{id: 5001, method: "GET", scheme: "https", host: "api.example.com", path: "/replacement", status: 200},
	}, nil)
	tt.Frame()
	if err := tt.Click("Capture view: " + a.views.label(1)); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("POST https://api.example.com/replacement") {
		t.Fatal("an inactive view restored a selection from the replaced session")
	}
}

func TestDiffSplitRemembersWidth(t *testing.T) {
	a := workspaceApp()
	a.diffSplit = 61
	a.detailFor = -1
	a.syncDetail()
	if a.diff == nil || a.diff.SplitPercent != 61 {
		t.Fatalf("new diff split = %+v, want 61", a.diff)
	}
	a.diffBaseline = true
	tt := newTester(t, func() { a.diffPane(flow{}) }, 900, 600)
	tt.Frame()
	// The reader drags the line between the sides. The diff keeps the share
	// it shows, and the app keeps it once the view moves again.
	divider, ok := tt.AccessByRole(ui.RoleSplitter, "")
	if !ok {
		t.Fatalf("no divider: %q", tt.Texts())
	}
	at := ui.Point{X: divider.Bounds.X + divider.Bounds.W/2, Y: divider.Bounds.Y + divider.Bounds.H/2}
	tt.Press(at, 0)
	tt.MoveTo(ui.Point{X: at.X + 40, Y: at.Y})
	tt.Release(ui.Point{X: at.X + 40, Y: at.Y})
	dragged := a.diff.SplitPercent
	if dragged <= 61 {
		t.Fatalf("the drag left the diff split at %v, want more than 61", dragged)
	}
	tt.Resize(900, 500)
	tt.Frame()
	if a.diffSplit != dragged {
		t.Fatalf("saved diff split = %v, want the diff's %v", a.diffSplit, dragged)
	}
}

func TestCaptureDetailSurvivesUnrelatedTraffic(t *testing.T) {
	a := workspaceApp()
	var before, after strings.Builder
	for line := range 60 {
		fmt.Fprintf(&before, "line %02d\n", line)
		if line == 2 || line == 50 {
			fmt.Fprintf(&after, "changed %02d\n", line)
		} else {
			fmt.Fprintf(&after, "line %02d\n", line)
		}
	}
	first := a.flows[0]
	first.resBody = before.String()
	second := first
	second.id, second.resBody, second.conn.proto = 3, after.String(), "HTTP/2"
	a.flows = []flow{first, second}
	a.inspect.pane, a.inspect.ready = inspectorDiff, true
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	a.diff.GoToHunk(1)
	tt.Frame()
	position := a.diff.CursorPos()
	if position.Line < 40 {
		t.Fatal("diff did not move to the later change")
	}
	appendFlow := func(id int) {
		t.Helper()
		a.pending = []capture.Flow{{ID: id, Method: "GET", Host: "other.example.com", Path: "/new", Kind: "http"}}
		step(tt)
	}
	appendFlow(4)
	if a.diff.CursorPos() != position {
		t.Fatal("incoming traffic reset the diff reading position")
	}
	if err := tt.Click("Connection details"); err != nil {
		t.Fatal(err)
	}
	appendFlow(5)
	if !tt.HasText("HTTP/2") {
		t.Fatal("incoming traffic closed the connection popover")
	}
	if err := tt.Click("Connection details"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Back to request and response"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Response pane: Body"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Find in text…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Search body"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA) // replace the word prefilled by the editor's Find
	tt.Type("changed")
	appendFlow(6)
	if !tt.Focused("Search body") {
		t.Fatal("incoming traffic took focus from the body search")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "changed" {
		t.Fatalf("incoming traffic reset the body search text: %q", tt.Clipboard())
	}
}

func TestCaptureFeedbackIsTransientAndComplete(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	message := "Copied cURL command; review credentials before sharing it with another person or service."
	a.done(message)
	// Two notices in one frame both show; an error keeps its raw detail.
	a.fail("Save session", errors.New("disk full"))
	step(tt)
	if !tt.HasText(message) || !tt.HasText("Save session") || !tt.HasText("disk full") {
		t.Fatalf("feedback was truncated or overwritten: %q", tt.Texts())
	}
	tt.Advance(6 * time.Second)
	if tt.HasText(message) {
		t.Fatal("feedback stayed visible after its timeout")
	}
	if !tt.HasText("disk full") {
		t.Fatal("an error closed by itself before the user saw it")
	}
}

func TestCaptureSourcePathScope(t *testing.T) {
	a := workspaceApp()
	const host = "api.example.com:8080"
	a.flows = []flow{
		{id: 1, host: host, path: "/items?page=1", method: "GET"},
		{id: 2, host: host, path: "/items?page=2", method: "POST"},
		{id: 3, host: host, path: "/items/"},
		{id: 4, host: host, path: "/Items"},
		{id: 5, host: "api.example.com:8081", path: "/items"},
	}
	a.recount()
	a.toggleSourcePaths(host)
	if len(a.sourcePaths) != 3 || a.sourcePaths[0] != (domain{name: "/items", n: 2}) {
		t.Fatalf("grouped paths: %v", a.sourcePaths)
	}
	a.filterAny, a.filterTriage.Host = true, "other.example.com"
	a.goTo("endpoint:" + host + "/items")
	if !slices.Equal(a.visible, []int{0, 1}) || a.filterTriage.Host != "" {
		t.Fatalf("path scope: %v, filters: %+v", a.visible, a.filterTriage)
	}
	file := a.file(filepath.Join(t.TempDir(), "capture-filters.json"))
	view := captureView{triage: a.filterTriage}
	if err := writeCaptureFilters(file, []savedCaptureFilter{view.saved("Items")}); err != nil {
		t.Fatal(err)
	}
	filters, err := loadCaptureFilters(file)
	if err != nil || len(filters) != 1 || filters[0].Triage.Endpoint != host+"/items" {
		t.Fatalf("saved path scope: %v, %v", filters, err)
	}
	a.goTo("host:api.example.com:8081")
	if !slices.Equal(a.visible, []int{4}) {
		t.Fatalf("switching hosts left the path active: %v", a.visible)
	}
}

func TestCaptureBulkFocusSurvivesFiltering(t *testing.T) {
	a := workspaceApp()
	a.flows = append(a.flows, flow{id: 3, path: "/third"}, flow{id: 4, path: "/fourth"})
	a.chosen.Replace(1, 3, 4)
	a.picked, a.pickedID = 0, 1
	a.visible = []int{1, 2, 3}
	a.restoreSelection()
	a.pruneChosen()
	a.choosePicked()
	if a.pickedID != 3 || a.chosen.Len() != 2 || !a.chosen.Has(3) || !a.chosen.Has(4) {
		t.Fatalf("focus %d, selected %v", a.pickedID, a.chosen.Keys())
	}
	menu := a.flowActions(a.flows[2])
	if !pick(menu, "flow.save-chosen").enabled || pick(menu, "flow.save-request").id != "" || pick(menu, "flow.edit").id != "" {
		t.Fatal("multi-selection menu must only offer actions for the whole selection")
	}
}

func TestCaptureSelectionFollowsKeysAndExcludesHiddenRows(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if f, ok := a.current(); !ok || f.id != 2 || !a.chosen.Has(2) || a.chosen.Has(1) {
		t.Fatal("keyboard navigation left a different request selected for export")
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyC)
	if !strings.HasPrefix(tt.Clipboard(), "curl ") || !strings.Contains(tt.Clipboard(), "https://api.example.com/login") {
		t.Fatal("copy cURL shortcut did not copy the focused request")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("projects")
	if a.chosen.Len() != 1 || !a.chosen.Has(1) || a.chosen.Has(2) {
		t.Fatalf("filtered-out requests remained chosen for bulk export: %d chosen, holds 1: %v, holds 2: %v",
			a.chosen.Len(), a.chosen.Has(1), a.chosen.Has(2))
	}
	dismissToasts(t, tt) // a copied request's notice sits over the menu
	if err := tt.Click("More capture options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Clear unpinned requests…"); err != nil {
		t.Fatal(err)
	}
	if len(a.flows) != 2 || !tt.HasText("Clear captured requests?") {
		t.Fatal("Clear removed traffic before confirmation")
	}
	tt.Click("Cancel")
	if len(a.flows) != 2 {
		t.Fatal("Cancel removed captured traffic")
	}
}

func TestReplayResultDoesNotStealFocusAndKeepsItsSource(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "result of this replay")
	}))
	defer upstream.Close()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv = srv
	source := a.flows[0]
	source.url = upstream.URL + "/replay"
	if _, err := a.replayFlow(t.Context(), source, true); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1280, 800)
	if !a.page.capture() || !tt.HasText("Inspect replay") {
		t.Fatal("replay stole focus or gave no route to its result")
	}
	if err := tt.Click("Inspect replay"); err != nil {
		t.Fatal(err)
	}
	// The replay's response shows on its source capture's document, in place.
	d := a.flowDrafts[1]
	if d == nil || a.requestDocument != d || d.sourceFlow != 1 || d.response == nil || d.response.Status != 201 ||
		d.response.ResponseBody != "result of this replay" || !tt.HasText("201 Created") {
		t.Fatal("inspect did not retain the exact replay response and source")
	}
}

func TestDiffDistinguishesAnEmptyBaselineFromNoBaseline(t *testing.T) {
	a := workspaceApp()
	a.inspect.pane, a.inspect.ready = inspectorDiff, true
	tt := newTester(t, a.view, 960, 600)
	missing := "No previous response for this method and URL. Replay the request to compare responses."
	if !tt.HasText(missing) {
		t.Fatal("first response was presented as a meaningful diff")
	}
	a.flows = []flow{a.flows[0], a.flows[0]}
	a.flows[0].resBody, a.flows[0].status = "", 204
	a.flows[1].id = 3
	a.applyFilter()
	a.picked = 1
	step(tt)
	if tt.HasText(missing) || !tt.HasText("Previous response (left)") || !tt.HasText("Current response (right)") {
		t.Fatal("an empty HTTP response was incorrectly treated as no baseline")
	}
}

func TestHTTPSInstallationShowsAuthorizationAndVerifiedOutcome(t *testing.T) {
	untrusted := errors.New("test CA is not trusted")
	for _, tc := range []struct {
		name       string
		trustError error
		installErr error
		want       string
	}{
		{"trusted", nil, nil, "Trusted by this system"},
		{"not-yet-trusted", untrusted, nil, "Trust not verified on this system"},
		{"cancelled", untrusted, system.ErrInstallCancelled, "Installation cancelled. You can try again when ready."},
		{"failed", untrusted, errors.New("authorization unavailable"), "Installation failed: authorization unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.settingsOpen, a.settingsTab = true, 2
			a.certificate = certificateSetup{
				cert: &x509.Certificate{}, err: untrusted,
				checked: true, checking: true, installing: true,
				pending: make(chan certificateResult, 1),
			}
			tt := newTester(t, a.view, 1280, 800)
			if !tt.HasText("Installing certificate…") || !tt.HasText("Trust will be checked afterwards.") {
				t.Fatal("pending installation must explain the system authorization step")
			}
			a.certificate.pending <- certificateResult{cert: &x509.Certificate{}, err: tc.trustError, installErr: tc.installErr}
			a.workerReady(certificateReady)
			tt.Frame()
			if !tt.HasText(tc.want) || tt.HasText("Installing certificate…") {
				t.Fatalf("wrong installation outcome: %q", tt.Texts())
			}
			if tc.trustError != nil && tt.HasText("Trusted by this system") {
				t.Fatal("completing installation without verified trust must not report success")
			}
			if tc.trustError == nil {
				_ = tt.Click("Install & Trust…")
				if a.certificate.checking {
					t.Fatal("an already trusted CA must not request installation again")
				}
			}
		})
	}
}

func TestProxyPortEditorSavesWithoutInterruptingCapture(t *testing.T) {
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	addr := srv.Addr()
	a := workspaceApp()
	a.srv, a.settingsPath = srv, filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(t, a.view, 960, 600)
	openSettingsFromBar(t, tt)
	if err := tt.Click("Proxy"); err != nil {
		t.Fatal(err)
	}
	edit := func(value string) {
		t.Helper()
		if err := tt.Click("Proxy port"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
		tt.Type(value)
		if err := tt.Click("Save for next launch"); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{"0", "80", "1023", "65536", "not a port"} {
		edit(invalid)
		got, err := loadSettings(a.settingsPath)
		if err != nil || got.ProxyPort != 0 || !tt.HasText("Enter a port from 1024 to 65535, or leave empty for automatic selection") {
			t.Fatalf("invalid input %q was not rejected: saved %+v, error %v", invalid, got, err)
		}
	}
	for _, port := range []int{1024, 65535, 9091} {
		edit(fmt.Sprint(port))
		got, err := loadSettings(a.settingsPath)
		if err != nil || got.ProxyPort != port || !tt.HasText("Restart to apply") {
			t.Fatalf("port %d not saved: %+v, error %v", port, got, err)
		}
		if !srv.Running() || srv.Addr() != addr || !tt.HasText(addr) {
			t.Fatal("saving next launch's port interrupted the current capture")
		}
	}
	// Other settings must not overwrite the newly saved port.
	a.appearance, a.lastSave = "dark", time.Time{}
	step(tt)
	got, err := loadSettings(a.settingsPath)
	if err != nil || got.Appearance != "dark" || got.ProxyPort != 9091 {
		t.Fatalf("subsequent settings save lost the port: %+v, %v", got, err)
	}
	path := a.settingsPath
	a.settingsPath = t.TempDir() // a directory cannot be replaced by the settings file
	edit("9092")
	if a.proxyPort != 9091 || !strings.Contains(a.proxyPortProblem, "Port was not saved") {
		t.Fatal("write failure must not claim that the new port was saved")
	}
	a.settingsPath = path
	edit("")
	got, err = loadSettings(path)
	// Back to what this run started with: nothing waits for a restart.
	if err != nil || got.ProxyPort != 0 || tt.HasText("Restart to apply") {
		t.Fatalf("clearing the port must restore automatic selection: %+v, %v", got, err)
	}
}

// A saved request's History lists only the runs linked to it, newest first;
// choosing one shows its result read-only where the response goes, without
// touching the draft or its own response, and opening it never sends.
func TestSavedRequestHistoryShowsLinkedRunsReadOnly(t *testing.T) {
	a := workspaceApp()
	a.requests[0].ID = "list"
	a.requests[0].Examples = []request.Example{{ID: "ok", Name: "Two projects", Status: 200, Body: `{"total":2}`}}
	saved := a.requests[0]
	unlinked := saved
	unlinked.ID = "" // Same method and URL, never sent from this request.
	for i, run := range []struct {
		draft  savedRequest
		status int
		body   string
	}{{saved, 201, `{"run":"first"}`}, {unlinked, 500, `{"run":"other"}`}, {saved, 404, `{"run":"latest"}`}} {
		r := snapshotExperiment(i+1, run.draft, "", request.Execution{
			Response: &capture.Flow{Method: "GET", URL: saved.URL, Status: run.status, Millis: 12, ResponseBody: run.body},
		})
		if i == 2 {
			r.Source = newDebugSource(a.flows[0])
		}
		r.At = time.Now().Add(time.Duration(i) * time.Minute)
		if err := a.experiments.log.retain(r, experimentLimits{}); err != nil {
			t.Fatal(err)
		}
	}
	tt := newTester(t, a.view, 1600, 800)
	showCollections(t, tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("List projects")
	a.rightSidebar.open, a.rightSidebar.tab = true, rightRuns
	step(tt)
	latest, ok3 := tt.Find("Run #3")
	first, ok1 := tt.Find("Run #1")
	if _, other := tt.Find("Run #2"); !ok1 || !ok3 || other || latest.Y >= first.Y {
		t.Fatalf("history is not the linked runs, newest first: #3 %v, #1 %v, unlinked shown %t", latest, first, other)
	}
	click("Run source")
	click("Capture-linked")
	if _, first := tt.Find("Run #1"); first || !tt.HasText("Run #3") {
		t.Fatal("capture source filter mixed authored attempts")
	}
	click("Run status")
	click("2xx")
	if tt.HasText("Run #3") || tt.HasText("Run #1") {
		t.Fatal("status and source filters did not intersect")
	}
	if !tt.HasText(locales.NoRunsMatchFilters()) || tt.HasText(locales.NotSentYet()) {
		t.Fatal("filtered history should explain the empty result")
	}
	click(locales.ClearFilters())
	if !tt.HasText("Run #1") || !tt.HasText("Run #3") || !tt.HasText(locales.AllStatuses()) || !tt.HasText(locales.AllSources()) {
		t.Fatal("clearing history filters did not restore both runs and filter labels")
	}
	click("Run source")
	click("Capture-linked")
	click("Run status")
	click("4xx")
	if !tt.HasText("Run #3") || tt.HasText("Run #2") {
		t.Fatal("status filter lost a match or admitted an unrelated request")
	}
	click("Run status")
	click("All statuses")
	click("Run source")
	click("All sources")
	click("Run #1")
	click(locales.FindInText())
	click(locales.SearchBody())
	tt.Type("first")
	tt.Frame()
	if count, _ := a.requestDocument.historyReader.FindMatches(); count == 0 {
		t.Fatal("find did not search the selected run")
	}
	click(locales.CloseBodySearch())
	click("Run #1 result")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !strings.Contains(tt.Clipboard(), `{"run":"first"}`) || !tt.HasText("Read-only") {
		t.Fatalf("the chosen run is not shown read-only: %q", tt.Clipboard())
	}
	d := a.requestDocument
	if d.response != nil || d.composeURL != saved.URL || len(a.documents) != 1 {
		t.Fatal("reading a run changed the draft or its response")
	}
	click("Show latest response")
	// The empty response offers the next step: send.
	if !tt.HasText(locales.ResponseEmptySend()) {
		t.Fatalf("the request's own response did not come back: %q", tt.Texts())
	}
	click("Run #3")
	click("Open as draft")
	if a.requestDocument == d || a.requestDocument.assetID != "" || a.requestDocument.response == nil || a.requestDocument.response.Status != 404 {
		t.Fatal("Open as draft did not open an unsaved copy with that run's result")
	}
	click("GET  List projects") // The saved one; its copy waits under Unsaved.
	a.rightSidebar.open, a.rightSidebar.tab = true, rightExamples
	step(tt)
	click("Open example: Two projects")
	if !tt.HasText("Example name") {
		t.Fatal("choosing an example did not open it in the Examples tab")
	}
}

func TestOpenRequestsKeepDraftsAndConfirmClose(t *testing.T) {
	a := workspaceApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	tt := newTester(t, a.view, 960, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, text string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(text)
	}
	copyURL := func() string {
		t.Helper()
		click("URL")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("Create request")
	click("Rename request")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Draft A")
	tt.Key(0, ui.KeyEnter)
	edit("URL", "https://example.test/a?limit=7")
	click("Body")
	edit("Request body", `{"side":"A"}`)
	// One request shows at a time; a new one waits under Unsaved.
	click("New request")
	click("Rename request")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Draft B")
	tt.Key(0, ui.KeyEnter)
	edit("URL", "https://example.test/b")
	if !tt.HasText("Unsaved: Draft A") || !tt.HasText("Unsaved: Draft B") {
		t.Fatal("new requests are not listed under Unsaved")
	}
	click("Unsaved: Draft A")
	if copyURL() != "https://example.test/a?limit=7" {
		t.Fatal("switching requests lost Draft A's URL")
	}
	click("Request body")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != `{"side":"A"}` {
		t.Fatal("switching requests lost Draft A's body or editor selection")
	}
	click("Close tab: Draft A")
	if !tt.HasText(locales.DraftUnsavedTitle("Draft A")) {
		t.Fatal("dirty request closed without confirmation")
	}
	click("Cancel")
	click("Close tab: Draft A")
	// A failed save must not silently close or mark the draft as saved.
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a.library.root = filepath.Join(blocked, "collections")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText(locales.DraftUnsavedTitle("Draft A")) {
		t.Fatal("failed save discarded the draft")
	}
	a.library.root = filepath.Join(t.TempDir(), "collections")
	tt.Key(0, ui.KeyEnter)
	list, err := loadLibraryRequests(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range list {
		if r.Name == "Draft A" && r.Body == `{"side":"A"}` && r.URL == "https://example.test/a?limit=7" {
			found = true
		}
	}
	if !found || tt.HasText("Unsaved: Draft A") || !tt.HasText("Draft A") {
		t.Fatal("save-and-close failed to persist Draft A or move it into its collection")
	}
	click("Unsaved: Draft B")
	click("Close tab: Draft B")
	click(locales.DontSave())
	if !tt.HasText("Captured requests") || tt.HasText("Unsaved requests") {
		t.Fatal("closing the last request did not return to LIVE")
	}
	click("Draft A")
	if tt.HasText("Unsaved changes") {
		t.Fatal("saved request reopened dirty")
	}
	// An edited saved request stays open, marked in its collection.
	edit("URL", "https://example.test/edited")
	click("New request")
	if !tt.HasText("Unsaved changes") {
		t.Fatal("the collection did not mark the edited request")
	}
	click("Draft A")
	if copyURL() != "https://example.test/edited" {
		t.Fatal("reopening a saved request replaced its unsaved edits")
	}
}

func TestCaptureDraftComparisonKeepsTheTrafficContextAndLastSend(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "variant=%s; marker=%s; body=%s", r.URL.Query().Get("variant"), r.Header.Get("X-Marker"), body)
	}))
	defer upstream.Close()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv = srv
	a.flows[0] = flow{id: 1, method: "POST", scheme: "http", host: strings.TrimPrefix(upstream.URL, "http://"), path: "/items?variant=original", url: upstream.URL + "/items?variant=original", status: 503,
		reqBody: "original-body", reqHeader: http.Header{"X-Marker": {"before"}}, reqHeaders: "X-Marker: before", resBody: "original response"}
	a.views.init(a, "")
	a.query, a.filterStatus, a.chip, a.tablePercent = "original", "503", 1, 35
	a.applyFilter()
	tt := newTester(t, a.view, 960, 1100)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	copyText := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	compareWithSource := func() {
		t.Helper()
		click("Response pane options")
		if err := chooseMenu(tt, "Compare with source"); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	waitForResponse := func() {
		t.Helper()
		done := func() bool {
			d := a.requestDocument
			return d != nil && d.response != nil && !d.composeWaiting
		}
		waitAppSignal(t, a, done, tt.Frame, func() string { return fmt.Sprintf("send did not complete: %v", tt.Texts()) })
	}
	click("Edit request")
	edit("URL", upstream.URL+"/items?variant=edited")
	choosePaneView(t, tt, "Request pane", "Scripts")
	edit("Pre-request script", `pm.request.headers.upsert("X-Marker", "from-script"); pm.request.body.raw = "sent-body"`)
	click("Post-response")
	edit("Post-response script", `pm.request.headers.upsert("X-Marker", "after-send"); pm.request.body.raw = "after-send"`)
	click("Send")
	waitForResponse()
	// Later edits must not change what the last send actually compared.
	edit("URL", upstream.URL+"/items?variant=not-sent")
	compareWithSource()
	if got := copyText("Old text"); got != "original response" {
		t.Fatalf("source baseline = %q", got)
	}
	if got := copyText("New text"); got != "variant=edited; marker=from-script; body=sent-body" {
		t.Fatalf("comparison did not use this send: %q", got)
	}
	click("Compare content")
	click("Request body")
	if got := copyText("New text"); got != "sent-body" {
		t.Fatalf("compared current draft or post-response script instead of sent body: %q", got)
	}
	click("Compare content")
	click("Request headers")
	if got := copyText("New text"); !strings.Contains(got, "X-Marker: from-script") || strings.Contains(got, "after-send") {
		t.Fatalf("compared mutated headers: %q", got)
	}
	if a.query != "original" || !tt.HasText("Remove condition: response.status:503") || !tt.HasText("Remove condition: HTTP") || !tt.HasText("POST http://"+a.flows[0].host+"/items?variant=original") || !tt.HasText("Edited") {
		t.Fatalf("editing changed capture conditions or the inspected source: %v", tt.Texts())
	}
	// Returning to Live restores both original panes, without losing the comparison.
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.Key1)
	step(tt)
	// In the narrow column the status pill shows only the code. Check the
	// response result specifically, since the traffic table also says 503.
	if a.requestDocument != nil || !tt.HasText("Original capture") || !strings.Contains(strings.Join(tt.Texts(), " "), "Response result 503 ") || !tt.HasText("Last sent 200") || tt.HasText("Back to response") {
		t.Fatalf("Live did not return to the original: %v", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyU)
	if got := tt.Clipboard(); got != upstream.URL+"/items?variant=original" {
		t.Fatalf("copied URL did not come from the capture: %q", got)
	}
	click("Compare")
	step(tt)
	if !tt.HasText("Back to response") || !strings.Contains(copyText("New text"), "X-Marker: from-script") {
		t.Fatal("reopening the comparison lost the sent request")
	}
	tt.Key(ui.Cmd, ui.Key1)
	step(tt)
	click("Last sent 200")
	step(tt)
	if a.page != pageRequest || a.comparing || a.sent.URL != upstream.URL+"/items?variant=edited" {
		t.Fatal("last send followed the unsent edit")
	}
	if got := copyText("URL"); got != upstream.URL+"/items?variant=not-sent" {
		t.Fatalf("leaving the capture lost unsent edits: %q", got)
	}
	click("Send")
	waitForResponse()
	compareWithSource()
	click("Compare content")
	click("Response body")
	if got := copyText("New text"); got != "variant=not-sent; marker=from-script; body=sent-body" {
		t.Fatalf("second send kept a stale comparison: %q", got)
	}
	tt.Key(ui.Cmd, ui.Key1)
	step(tt)
	if a.query != "original" || !tt.HasText("Remove condition: response.status:503") {
		t.Fatal("sending reset the live view")
	}
}

func TestConcurrentRequestTabsOwnTheirResponses(t *testing.T) {
	slowStarted, releaseSlow := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		owner := r.Header.Get("X-Owner")
		if owner == "slow" {
			close(slowStarted)
			select {
			case <-releaseSlow:
			case <-r.Context().Done():
				return
			}
		} else {
			w.WriteHeader(http.StatusCreated)
		}
		fmt.Fprintf(w, `{"owner":%q}`, owner)
	}))
	defer upstream.Close()
	defer close(releaseSlow)
	// Port zero lets Start bind an ephemeral port; closing a reserved listener
	// first would leave a window for another process to take it.
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := workspaceApp()
	a.srv = srv
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"keep": "original"}}, {Name: "Staging", Vars: map[string]string{"keep": "staging"}}}
	a.activeEnv = "Local"
	a.requests = []savedRequest{
		{Name: "Slow request", Method: "GET", URL: upstream.URL, Headers: "X-Owner: slow", Post: `pm.test("slow owns response", function () { pm.expect(pm.response.json().owner).to.equal("slow") }); pm.environment.set("slowDone", "yes")`},
		{Name: "Fast request", Method: "GET", URL: upstream.URL, Headers: "X-Owner: fast", Post: `pm.test("fast owns response", function () { pm.expect(pm.response.json().owner).to.equal("fast") }); pm.environment.set("fastDone", "yes")`},
	}
	tt := newTester(t, a.view, 1100, 650)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(label string) {
		t.Helper()
		waitAppSignal(t, a, func() bool { return tt.HasText(label) }, tt.Frame,
			func() string { return fmt.Sprintf("did not show %q: %v", label, tt.Texts()) })
	}
	// The response header can appear before its post-response script has
	// produced the Checks view; wait for that result, not for a fixed delay.
	waitForChecks := func() {
		t.Helper()
		checks := func() bool {
			d := a.requestDocument
			return d != nil && len(d.composeTests) > 0
		}
		waitAppSignal(t, a, checks, tt.Frame, func() string { return "response checks never arrived" })
		// Build the frame that carries the checks into the response pane's
		// menu; the last frame predates them.
		tt.Frame()
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("Slow request")
	click("Send")
	select {
	case <-slowStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("slow request never reached the proxy")
	}
	// Editing a script during a send must not change that send's assertions.
	choosePaneView(t, tt, "Request pane", "Scripts")
	click("Post-response")
	click("Post-response script")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`pm.test("wrong script", function () { pm.expect(false).to.be.true })`)
	click("Fast request")
	click("Send")
	waitFor("201 Created")
	waitForChecks()
	choosePaneView(t, tt, "Response pane", "Checks")
	if !tt.HasText("✓ fast owns response") {
		t.Fatal("fast request ran another tab's script or saw its response")
	}
	click("Active environment")
	click("Staging")
	releaseSlow <- struct{}{}
	click("Slow request")
	waitFor("200 OK")
	waitForChecks()
	choosePaneView(t, tt, "Response pane", "Checks")
	if !tt.HasText("✓ slow owns response") || tt.HasText("wrong script") {
		t.Fatal("slow result used the active tab or a script edited after sending")
	}
	click("Response pane: Body")
	click("Response body")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !strings.Contains(tt.Clipboard(), `"slow"`) {
		t.Fatal("slow response body was not retained")
	}
	click("Fast request")
	if !tt.HasText("201 Created") || tt.HasText("200 OK") || !tt.HasText("✓ fast owns response") {
		t.Fatal("slow completion overwrote the fast tab")
	}
	click("Request options")
	if err := chooseMenu(tt, "Manage environments…"); err != nil {
		t.Fatal(err)
	}
	click("Variable initial value 1")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "staging" {
		t.Fatal("completion wrote variables to the newly selected environment")
	}
	click("Cancel")
	click("Active environment")
	click("Local")
	click("Request options")
	if err := chooseMenu(tt, "Manage environments…"); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"yes", "original", "yes"} {
		column := "Variable initial value %d"
		if i != 1 {
			column = "Variable current value %d"
		}
		click(fmt.Sprintf(column, i+1))
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		if tt.Clipboard() != want {
			t.Fatalf("concurrent script updates lost variable %d: %q", i, tt.Clipboard())
		}
	}
	click("Cancel")
	choosePaneView(t, tt, "Request pane", "Scripts")
	click("Pre-request")
	click("Pre-request script")
	tt.Type(`throw new Error("cannot send")`)
	click("Send")
	waitFor("cannot send")
	if tt.HasText("201 Created") {
		t.Fatal("a failed send hid its error behind an old response")
	}
	// The failure card names the script's own error; the Console keeps the
	// stack for the full technical detail.
	click("Open Console")
	waitFor("Pre-request script:")
	if !tt.HasText("cannot send") {
		t.Fatal("the console lost the script's error")
	}
}

func TestAPIWorkflowPreservesIndependentContracts(t *testing.T) {
	a := workspaceApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	a.apisPath = filepath.Join(t.TempDir(), "apis.json")
	tt := newTester(t, a.view, 1100, 860)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.SetClipboard(value)
		tt.Key(ui.Cmd, ui.KeyV)
	}
	read := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Edit request"); err != nil {
		t.Fatal(err)
	}
	click("Save to collection")
	edit("Collection", "Captured API")
	edit("Name", "Captured projects")
	click("Save")
	tt.Key(ui.Cmd, ui.Key2)
	click("Collection options")
	if err := chooseMenu(tt, "Generate API from collection…"); err != nil {
		t.Fatal(err)
	}
	click("Generate draft")
	if !tt.HasText("Unsaved draft") || !tt.HasText("Endpoint: GET /projects") {
		t.Fatal("saved capture did not generate an API endpoint")
	}
	click("Review notes")
	if !tt.HasText("not a verified contract") {
		t.Fatal("generation concealed its contract limitations")
	}
	click("OpenAPI")
	source := read("OpenAPI source")
	click("Save API")
	if !tt.HasText("Saved locally") {
		t.Fatal("API did not persist")
	}
	edit("OpenAPI source", "{")
	click("Save API")
	if !tt.HasText("Validation failed") {
		t.Fatal("invalid source was reported as saved")
	}
	click("Collection options")
	if err := chooseMenu(tt, "New API contract"); err != nil {
		t.Fatal(err)
	}
	importedSource := strings.Replace(referencedOpenAPI, "    post:\n", "    get:\n      summary: Read widget\n      responses: {'200': {description: Read}}\n    post:\n", 1)
	edit("OpenAPI source", importedSource)
	click("Save API")
	stored, err := loadAPIs(a.file(a.apisPath))
	if err != nil || len(stored) != 2 || stored[0].Source != source || stored[1].Source != importedSource {
		t.Fatalf("saving another API wrote an invalid draft or normalized YAML: %v (%v)", stored, err)
	}
	click("API: Captured API")
	if read("OpenAPI source") != "{" {
		t.Fatal("switching specifications discarded an unsaved edit")
	}
	manual := strings.Replace(source, `"version": "1.0.0"`, `"version": "2.0.0"`, 1)
	edit("OpenAPI source", manual)
	click("Save API")
	click("Endpoints")
	click("Open in Requests")
	if read("URL") != "https://api.example.com/projects" || !tt.HasText("Source API") {
		t.Fatal("endpoint did not open as a linked, unsent request draft")
	}
	click("Captured projects")
	edit("URL", "https://api.example.com/projects-v2")
	click("Save")
	click("API: Captured API")
	if !tt.HasText("Source collection changed") {
		t.Fatal("changed requests silently diverged from their generated contract")
	}
	click("Generate new draft")
	if !tt.HasText("Endpoint: GET /projects-v2") || !tt.HasText("Unsaved draft") {
		t.Fatal("regeneration did not create a fresh draft from the saved collection")
	}
	stored, err = loadAPIs(a.file(a.apisPath))
	if err != nil || len(stored) != 2 || stored[0].Source != manual {
		t.Fatal("regeneration overwrote the hand-edited, saved specification")
	}
	click("API: Referenced API")
	click("Endpoints")
	click("Endpoint: POST /widgets/{id}")
	click("API endpoint: Raw")
	if operation := read("Operation schema"); !strings.Contains(operation, `"requestBody"`) {
		t.Fatal("POST operation did not show its request body")
	}
	click("Endpoint: GET /widgets/{id}")
	if operation := read("Operation schema"); strings.Contains(operation, `"requestBody"`) || !strings.Contains(operation, "Read widget") {
		t.Fatal("switching endpoints left another operation's schema visible")
	}
	click("Endpoint: POST /widgets/{id}")
	click("Open in Requests")
	if read("URL") != "https://eu.example.test/v2/widgets/{{id}}?limit={{limit}}" {
		t.Fatal("imported YAML did not create the expected request")
	}
	click("Source API")
	click("OpenAPI")
	if read("OpenAPI source") != importedSource {
		t.Fatal("following the source link changed the original YAML")
	}
}

func TestImportCenterKeepsPreviewOnlyUntilClosed(t *testing.T) {
	a := workspaceApp()
	a.openImportSource(importCollectionText)
	tt := newTester(t, a.view, 960, 640)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	before := len(a.requests)
	click(locales.PasteCollection())
	tt.SetClipboard("GET https://shop.example.test/catalog")
	tt.Key(ui.Cmd, ui.KeyV)
	click("Preview")
	if !tt.HasText("https://shop.example.test/catalog") {
		t.Fatal("missing request in preview")
	}
	click("Import center: Import from URL")
	click("Import center: Collection text")
	tt.Frame()
	if !tt.HasText("https://shop.example.test/catalog") || len(a.requests) != before {
		t.Fatal("changing tabs discarded the preview or imported it")
	}
	click("Cancel")
	tt.Key(ui.Cmd, ui.KeyO)
	click("Import center: Collection text")
	if tt.HasText("https://shop.example.test/catalog") || len(a.requests) != before {
		t.Fatal("a cancelled preview survived closing the center")
	}
}

func TestCurlImportOpensOnlySelectedDrafts(t *testing.T) {
	a := workspaceApp()
	a.openCurlImport()
	tt := newTester(t, a.view, 960, 800)
	if err := tt.Click(locales.CurlCommand()); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboard("curl https://example.test/skip\ncurl -X POST https://example.test/orders?page=2")
	tt.Key(ui.Cmd, ui.KeyV)
	for _, label := range []string{locales.ClearSelection(), "POST https://example.test/orders?page=2", "Import center: Collection text", "Import center: Import cURL", locales.ImportRequest()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.documents) != 1 || a.composeMethod != "POST" || a.composeURL != "https://example.test/orders?page=2" || a.draft().Name != "/orders" || a.composeWaiting || a.sentSet {
		t.Fatal("expected only the selected, unsent POST draft with a query-free tab name")
	}
}

func TestCurlImportAndCopyKeepExistingDrafts(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 800) // Room for the collections below Unsaved.
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	read := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	paste := func(command string) {
		t.Helper()
		click("cURL command")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.SetClipboard(command)
		tt.Key(ui.Cmd, ui.KeyV)
		click("Import request")
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Collection options")
	if err := chooseMenu(tt, "Import…"); err != nil {
		t.Fatal(err)
	}
	click("Import center: Import cURL")
	paste("curl https://example.test --data @private.txt")
	if !tt.HasText("@files and stdin are not read") {
		t.Fatal("file-backed input was not explained or was imported")
	}
	click("Cancel")
	if read("URL") != "https://api.example.com/projects" {
		t.Fatal("failed import replaced the existing draft")
	}
	click("Collection options")
	if err := chooseMenu(tt, "Import…"); err != nil {
		t.Fatal(err)
	}
	click("Import center: Import cURL")
	paste(`curl --location --request POST 'https://example.test/api?x=7' -H 'X-Count: 19' --json '{"name":"it'\''s","count":7}'`)
	if a.requestDocument.composeMethod != "POST" || read("URL") != "https://example.test/api?x=7" {
		t.Fatal("imported request fields were not shown in a new tab")
	}
	if s := a.draft().Settings; s.FollowRedirects == nil || !*s.FollowRedirects || s.RedirectMode != capture.RedirectCurl || !s.KeepMethod || a.composeWaiting || a.sentSet {
		t.Fatal("import lost redirect behavior or sent the request automatically")
	}
	click("Request pane: Headers")
	rows := a.requestDocument.headerRows
	imported := false
	for _, row := range rows {
		if row.Name == "X-Count" && row.Value == "19" {
			imported = true
		}
	}
	if !imported || len(rows) != 3 {
		t.Fatalf("imported headers were not shown as table rows: %+v", rows)
	}
	dismissToasts(t, tt) // the import's notice is over the pane
	click("Bulk edit")
	if !strings.Contains(read("Request headers"), "X-Count: 19") {
		t.Fatal("bulk edit did not show the imported header block")
	}
	click("Request pane: Body")
	if read("Request body") != `{"name":"it's","count":7}` {
		t.Fatal("import changed the body quoting")
	}
	click("Request options")
	if err := chooseMenu(tt, "Copy as cURL"); err != nil {
		t.Fatal(err)
	}
	command := tt.Clipboard()
	if !strings.Contains(command, "--data-raw") || !strings.Contains(command, "X-Count: 19") {
		t.Fatal("copy did not use the active draft")
	}
	click("List projects")
	if read("URL") != "https://api.example.com/projects" {
		t.Fatal("successful import overwrote another document")
	}
	tt.Key(ui.Cmd, ui.KeyO)
	click("Import center: Import cURL")
	paste(command)
	click("Body")
	if read("Request body") != `{"name":"it's","count":7}` || read("URL") != "https://example.test/api?x=7" {
		t.Fatal("copied cURL did not round-trip through the import UI")
	}
}

func TestBodyTabFormatIndentsTheDraftBody(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 700)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	read := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Body")
	click("Request body")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`{"b":1,"a":[2,3]}`)
	if got := read("Request body"); got != `{"b":1,"a":[2,3]}` {
		t.Fatalf("typing into the body editor changed the bytes: %q", got)
	}
	click("Format body")
	formatted := read("Request body")
	if !strings.Contains(formatted, "\n  \"b\": 1") || a.requestDocument.composeBody != formatted {
		t.Fatalf("Format did not indent the draft body: %q", formatted)
	}
	// The body type is a radio row when it fits and one select when it does
	// not; both still switch what is edited.
	setType := func(label string) {
		t.Helper()
		if _, ok := tt.Find(label); ok {
			click(label)
			return
		}
		click(locales.RequestBodyType())
		// The select's popup options are click targets; chooseMenu's type-ahead
		// does not drive this popup.
		click(label)
	}
	setType("Multipart")
	if !tt.HasText("Form Data") || a.requestDocument.bodyMode != "Multipart" {
		t.Fatalf("body type did not switch to form fields: %v", tt.Texts())
	}
}

func TestHeaderCellsLineUpWithRows(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 1000)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Headers")
	header, ok := tt.Find("Key")
	if !ok {
		t.Fatal("the header table has no Key title")
	}
	cell, ok := tt.Find("header key 1")
	if !ok {
		t.Fatal("the header table has no first key cell")
	}
	// The title and the cell end at the same column line. A cell's border
	// leaves it a pixel inside the title, which has no inner input border.
	checkRight := func(title, cell string) {
		t.Helper()
		h, ok := tt.Find(title)
		if !ok {
			t.Fatalf("the table has no %q title", title)
		}
		c, ok := tt.Find(cell)
		if !ok {
			t.Fatalf("the table has no %q cell", cell)
		}
		if d := h.X + h.W - c.X - c.W; d < -1 || d > 1 {
			t.Errorf("the %s title ends %vpx from its cell's right edge", title, d)
		}
	}
	// The title and the cell end at the same column line. The header keeps
	// the cell's own text inset, so its label ends GridCellPadding short of
	// the line, exactly where the cell's text stops.
	pad := float32(uikit.GridCellPadding)
	if d := header.X + header.W - (cell.X + cell.W - pad); d < -1 || d > 1 {
		t.Fatalf("the Key title ends %vpx from the first cell's text edge", d)
	}

	a.envs = []environment{{Name: "Local", Vars: map[string]string{"baseUrl": "https://api.example.com"}}}
	a.activeEnv = "Local"
	a.openVars()
	step(tt)
	checkRight("Name", "Variable name 1")
	checkRight("Initial", "Variable initial value 1")
	checkRight("Current", "Variable current value 1")

	a.varsOpen = false
	a.vault.open, a.vault.loaded = true, true
	a.vault.rows = []vaultRow{{name: "demo_token", value: "secret", domains: "api.example.com"}}
	step(tt)
	checkRight("NAME", "Secret name 1")
	checkRight("VALUE", "Secret value 1")
	checkRight("ALLOWED DOMAINS", "Allowed domains 1")
}

func TestEmptyTableRowAddsARow(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Headers")
	edit("header key 1", "X-New")
	d := a.requestDocument
	if len(d.headerRows) != 1 || d.headerRows[0].Name != "X-New" {
		t.Fatalf("typing in the empty row did not add a header: %+v", d.headerRows)
	}
	edit("header value 1", "one")
	if d.composeHeaders != "X-New: one" {
		t.Fatalf("the added header did not reach the block: %q", d.composeHeaders)
	}
	click("Request pane: Params")
	edit("parameter key 1", "page")
	edit("parameter value 1", "2")
	if !strings.HasSuffix(d.composeURL, "?page=2") {
		t.Fatalf("typing in the empty query row did not update the URL: %q", d.composeURL)
	}
}

func TestRowDescriptionColumnEditsAndSaves(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{URL: "https://example.com/items?q=1",
		HeaderList: []request.Field{{Name: "X-One", Value: "1"}}}, "")
	tt := newTester(t, a.view, 1600, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	click("Request pane: Params")
	edit("parameter description 1", "What q means")
	d := a.requestDocument
	if d.queryRows[0].Description != "What q means" || !slices.Equal(d.value().QueryDescriptions, []string{"What q means"}) {
		t.Fatalf("query description = %+v / %q", d.queryRows, d.value().QueryDescriptions)
	}
	click("Request pane: Headers")
	edit("header description 1", "Trace the call")
	if d.headerRows[0].Description != "Trace the call" || d.value().HeaderList[0].Description != "Trace the call" {
		t.Fatalf("header description = %+v / %+v", d.headerRows, d.value().HeaderList)
	}
	// A narrow pane hides the column without dropping the descriptions.
	d.composeTab = composeTabParams
	d.requestPercent = responsePercent
	narrow := newTester(t, a.view, 1280, 900)
	narrow.Frame()
	if _, ok := narrow.Find("parameter description 1"); ok {
		t.Fatal("the Description column stayed visible in a narrow pane")
	}
	if d.queryRows[0].Description != "What q means" || d.headerRows[0].Description != "Trace the call" {
		t.Fatalf("narrow pane dropped descriptions: %+v / %+v", d.queryRows, d.headerRows)
	}
}

func TestDescriptionColumnFollowsTheRequestPaneWidth(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{URL: "https://example.com/items?q=1",
		QueryDescriptions: []string{"What q means"}}, "")
	d := a.requestDocument
	d.requestPercent = responsePercent
	d.composeTab = composeTabParams
	tt := newTester(t, a.view, 1280, 900)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("parameter description 1"); ok {
		t.Fatal("the default split showed Description before the request pane had room")
	}
	// A fixed window, wider request pane: the measured table width, not the
	// window, must bring the column back.
	d.requestPercent = 60
	step(tt)
	tt.Frame()
	if _, ok := tt.Find("parameter description 1"); !ok {
		t.Fatalf("dragging the divider to 60%% did not show Description: %q", tt.Texts())
	}
}

// A form body keeps one column budget across its modes. The File toggle's
// room is reserved in both, and the last measured width survives the Binary
// mode's missing table, so switching modes cannot grow or drop Description at
// the same pane size.
func TestFormBodyModesKeepTheDescriptionColumn(t *testing.T) {
	g := NewGallery("editor-http-response")
	d := g.a.requestDocument
	d.composeTab, d.bodyMode = composeTabBody, "Multipart"
	d.formFields = []request.Field{{Name: "project", Value: "Demo", Description: "Project name", File: true}}
	d.requestPercent, d.splitTouched = 25, true
	tt := newTester(t, g.View, 1600, 900)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()
	setType := func(label string) {
		t.Helper()
		if _, ok := tt.Find(label); ok {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := tt.Click(locales.RequestBodyType()); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := tt.Find("field description 1"); ok {
		t.Fatal("the narrow request pane kept Description before any mode switch")
	}
	setType("Binary")
	setType("Multipart")
	if _, ok := tt.Find("field description 1"); ok {
		t.Fatal("coming back from Binary grew a Description column the narrow pane cannot fit")
	}
	// The other form mode uses the same budget at this width.
	setType("URL encoded")
	if _, ok := tt.Find("field description 1"); ok {
		t.Fatal("URL encoded and Multipart disagreed about Description at the same width")
	}
	// A wider request pane brings it back, and the modes still agree.
	d.requestPercent = 60
	step(tt)
	tt.Frame()
	if _, ok := tt.Find("field description 1"); !ok {
		t.Fatalf("the wider pane did not bring Description back: %q", tt.Texts())
	}
	setType("Multipart")
	if _, ok := tt.Find("field description 1"); !ok {
		t.Fatalf("Multipart dropped Description the wide pane fits: %q", tt.Texts())
	}
}

func TestHeaderTableKeepsOrderDuplicatesAndDisabledRows(t *testing.T) {
	a := workspaceApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	tt := newTester(t, a.view, 1200, 1000)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	read := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Headers")
	edit("header key 1", "X-Tag")
	edit("header value 1", "first")
	edit("header key 2", "X-Tag")
	edit("header value 2", "second")
	edit("header key 3", "X-Skip")
	edit("header value 3", "not sent")
	click("Enable header 3")
	d := a.requestDocument
	if d.composeHeaders != "X-Tag: first\nX-Tag: second" {
		t.Fatalf("the header block lost order, duplicates or kept a disabled row: %q", d.composeHeaders)
	}
	kept := d.value().HeaderList
	if len(kept) != 3 || kept[2].Name != "X-Skip" || !kept[2].Disabled {
		t.Fatalf("a disabled row was dropped from the saved request: %+v", kept)
	}
	// Bulk edit shows what is sent, and its text replaces the table.
	d.headerRows[1].Description = "Second tag"
	click("Bulk edit")
	if got := read("Request headers"); got != "X-Tag: first\nX-Tag: second" {
		t.Fatalf("bulk edit did not show the enabled rows: %q", got)
	}
	edit("Request headers", "X-Tag: one\nX-Tag: two")
	if rows := d.value().HeaderList; len(rows) != 3 || rows[1].Description != "Second tag" || rows[1].Value != "two" {
		t.Fatal("editing duplicate headers lost the second row's description")
	}
	edit("Request headers", "Accept: text/plain")
	if rows := d.value().HeaderList; len(rows) != 2 || !rows[1].Disabled || rows[0].Name != "Accept" {
		t.Fatal("saving from bulk mode would lose the disabled header or the edit")
	}
	click(locales.KeyValueEdit())
	if d.composeHeaders != "Accept: text/plain" || len(d.headerRows) != 2 || !d.headerRows[1].Disabled || d.headerRows[1].Name != "X-Skip" {
		t.Fatalf("bulk text replaced the table but lost a switched-off row: %q %+v", d.composeHeaders, d.headerRows)
	}
	// Saving keeps both the block and the rows, disabled ones included.
	click("Save")
	if _, err := os.Stat(a.library.root); err != nil {
		t.Fatal(err)
	}
	stored, err := loadLibraryRequests(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	var saved *savedRequest
	for i := range stored {
		if stored[i].Name == "List projects" {
			saved = &stored[i]
		}
	}
	if saved == nil || saved.Headers != "Accept: text/plain" || len(saved.HeaderList) != 2 || !saved.HeaderList[1].Disabled {
		t.Fatalf("saved headers lost their block, rows or a switched-off row: %+v", stored)
	}
}

func TestHeaderRowKeyboardRevealAndCustomMethod(t *testing.T) {
	a := workspaceApp()
	a.requests[0].Headers = "Authorization: Bearer sk_live_123\nX-Trace: 9f2c"
	tt := newTester(t, a.view, 1200, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Headers")
	// Ordinary and credential values occupy the same columns, including
	// after resizing; the reveal control must not move the value's start.
	for _, width := range []int{1200, 960} {
		tt.Resize(float32(width), 900)
		tt.Frame()
		secret, secretOK := tt.Find("header value 1")
		ordinary, ordinaryOK := tt.Find("header value 2")
		if !secretOK || !ordinaryOK || secret.X < ordinary.X-2 || secret.X > ordinary.X+2 {
			t.Fatalf("header columns diverge at width %d: %v %v", width, secret, ordinary)
		}
	}
	// The resized table lays its rows out a frame after the pane it remade.
	tt.Frame()
	click("header key 1")
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("header value 1") {
		t.Fatal("Tab did not reach the credential value")
	}
	if _, ok := tt.Find("Hide header 1"); ok {
		t.Fatal("keyboard focus revealed a credential")
	}
	// Tab reaches a header key and then its value, so a row is edited from
	// the keyboard alone.
	click("header key 2")
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("header value 2") {
		t.Fatalf("Tab from a header key did not reach its value: %q", tt.Texts())
	}
	// A credential is masked until the reader reveals that row.
	click("Reveal header 1")
	if _, ok := tt.Find("Hide header 1"); !ok {
		t.Fatal("revealing a credential row left it masked")
	}
	if got := readField(t, tt, "header value 1"); got != "Bearer sk_live_123" {
		t.Fatalf("revealed value changed: %q", got)
	}
	// The method is a field with a list: clicking it and typing applies a
	// method the built-ins lack, in capitals.
	click("Method")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("purge")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.requestDocument.composeMethod != "PURGE" {
		t.Fatalf("a typed method was reverted: %q", a.requestDocument.composeMethod)
	}
}

// The chevron is part of the field's press target: clicking it opens
// the list and focuses the field, as clicking the method text does.
func TestMethodChevronOpensList(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 900)
	a.openCompose()
	step(tt)
	field, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method())
	if !ok {
		t.Fatalf("no method combobox: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W - 16, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
	if after, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || !after.Expanded {
		t.Fatalf("clicking the chevron did not open the list: %+v", after)
	}
	if !tt.Focused(locales.Method()) {
		t.Fatalf("clicking the chevron did not focus the method field")
	}
	// The blank middle of the segment is part of the press target too:
	// in the real renderer it lands on the segment row, not the input.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
	if after, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || !after.Expanded {
		t.Fatalf("clicking the field's blank middle did not open the list: %+v", after)
	}
}

// The method field is a combobox: clicking it shows the methods, typing
// filters them, and Enter applies the typed method and remembers it. A
// remembered method has a trash, and Escape puts back the method from before
// the edit.
func TestMethodMenuTypesACustomMethod(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 900)
	a.openCompose()
	d := a.requestDocument
	step(tt)
	field, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method())
	if !ok {
		t.Fatalf("no method combobox: %v", tt.Texts())
	}
	if field.Value != "GET" {
		t.Fatalf("method field shows %q, want GET", field.Value)
	}
	width := field.Bounds.W
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if field, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || !field.Expanded {
		t.Fatalf("the method field did not show its list: %v", tt.Texts())
	}
	for _, method := range requestMethods {
		if _, ok := tt.AccessByRole(ui.RoleListItem, method); !ok {
			t.Fatalf("%s is not in the method list: %v", method, tt.Texts())
		}
	}
	if !tt.HasText(locales.TypeANewMethod()) {
		t.Fatalf("the list has no new-method hint: %v", tt.Texts())
	}
	// The options are reachable from the keyboard: Down highlights the
	// first, which is the combo box's active descendant.
	tt.Key(0, ui.KeyDown)
	if first, ok := tt.AccessByRole(ui.RoleListItem, "GET"); !ok || !first.Selected {
		t.Fatalf("Down did not highlight GET: %+v", first)
	}
	// Typing filters the list to what matches, and a lowercase method is
	// written in capitals.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("purge")
	tt.Frame()
	// The field follows the typed method's length: PURGE is wider than
	// GET, and never wider than the longest built-in.
	typedWidth := width
	if after, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || after.Bounds.W <= width {
		t.Fatalf("typing PURGE did not widen the method field from %v to %v", width, after.Bounds)
	} else {
		typedWidth = after.Bounds.W
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "POST"); ok {
		t.Fatalf("POST stayed in a list filtered to purge: %v", tt.Texts())
	}
	if !tt.HasText(locales.TypeANewMethod()) {
		t.Fatalf("typing a new method hid its hint: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.composeMethod != "PURGE" {
		t.Fatalf("typed method became %q", d.composeMethod)
	}
	if after, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || after.Bounds.W != typedWidth {
		t.Fatalf("applying PURGE moved the method field from %v to %v", typedWidth, after.Bounds)
	}
	if !slices.Contains(a.customMethods, "PURGE") {
		t.Fatalf("typed method was not remembered: %v", a.customMethods)
	}
	// The next time the list opens, the remembered method is in it.
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "PURGE"); !ok {
		t.Fatalf("PURGE is not listed after it was typed: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.RemoveMethodNamed("GET")); ok {
		t.Fatal("a built-in method offers a trash")
	}
	// The custom row's trash removes it from the list, not the built-ins.
	if err := tt.Hover(locales.RemoveMethodNamed("PURGE")); err != nil {
		t.Fatalf("the custom row has no trash: %v", err)
	}
	if err := tt.Click(locales.RemoveMethodNamed("PURGE")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if fields, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || !fields.Expanded {
		t.Fatalf("the trash closed the method list: %v", tt.Texts())
	}
	if slices.Contains(a.customMethods, "PURGE") {
		t.Fatalf("the trash did not forget PURGE: %v", a.customMethods)
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "PURGE"); ok {
		t.Fatalf("PURGE stayed in the list after its trash: %v", tt.Texts())
	}
	// Choosing a built-in applies it, so there is a method to put back.
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("GET"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.composeMethod != "GET" {
		t.Fatalf("choosing GET left the method %q", d.composeMethod)
	}
	// Escape restores the method from before editing, and does not
	// remember the abandoned text.
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("brew")
	tt.Frame()
	if d.composeMethod != "BREW" {
		t.Fatalf("typing did not edit the method: %q", d.composeMethod)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.composeMethod != "GET" {
		t.Fatalf("Escape left the method %q, want GET", d.composeMethod)
	}
	if field, ok := tt.AccessByRole(ui.RoleComboBox, locales.Method()); !ok || field.Expanded {
		t.Fatalf("Escape left the method list open: %v", tt.Texts())
	}
	if slices.Contains(a.customMethods, "BREW") {
		t.Fatalf("Escape remembered BREW: %v", a.customMethods)
	}
	// Leaving the field applies the typed method too.
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "POST"); !ok {
		t.Fatalf("the list did not reopen at rest after Escape: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("propfind")
	tt.Frame()
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.composeMethod != "PROPFIND" || !slices.Contains(a.customMethods, "PROPFIND") {
		t.Fatalf("leaving the field left %q, remembered %v", d.composeMethod, a.customMethods)
	}
}

func TestFirstResponseMovesOnlyAnUntouchedDivider(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	d := a.requestDocument
	if d.requestPercent != draftPercent {
		t.Fatalf("an unsent draft opened with %v%% for the request", d.requestPercent)
	}
	// Untouched: the first response takes the room back.
	d.responseArrived()
	if d.requestPercent != responsePercent {
		t.Fatalf("the first response left the request %v%%", d.requestPercent)
	}
	// A divider the reader moved stays where they put it.
	d.requestPercent = 70
	step(tt) // the model tick brings the new share to the split
	d.responseArrived()
	if d.requestPercent != 70 || !d.splitTouched {
		t.Fatalf("a moved divider was reset to %v%% (touched %t)", d.requestPercent, d.splitTouched)
	}
}

func TestBulkEditAsksBeforeShowingCredentials(t *testing.T) {
	a := workspaceApp()
	a.requests[0].Headers = "Authorization: Bearer sk_live_123"
	tt := newTester(t, a.view, 1200, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	click("List projects")
	tt.Frame()
	click("Request pane: Headers")
	click("Bulk edit")
	if !tt.HasText("Bulk edit shows credentials") {
		t.Fatalf("bulk edit opened without warning about credentials: %q", tt.Texts())
	}
	click("Cancel")
	if a.requestDocument.headerBulk || !tt.HasText("header value 1") {
		t.Fatal("cancelling the warning still switched to the block")
	}
	click("Bulk edit")
	click("Show values")
	if !a.requestDocument.headerBulk {
		t.Fatal("confirming the warning did not switch to the block")
	}
	click("Request headers")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !strings.Contains(tt.Clipboard(), "Authorization: Bearer sk_live_123") {
		t.Fatalf("the block did not show the values it warned about: %q", tt.Clipboard())
	}
}

// readField copies a text input's value.
func readField(t *testing.T, tt *ui.Tester, label string) string {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	return tt.Clipboard()
}

func TestGraphQLRuleEditorPersistsAndPreviewsSelection(t *testing.T) {
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.openTools("rules")
	a.editRule(-1, capture.Rule{Name: "Search only", Type: capture.RuleBlock, Match: "/graphql"})
	tt := newTester(t, a.view, 1280, 800)
	edit := func(label, value string) {
		t.Helper()
		if err := clickVisible(tt, 850, 400, label); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Add condition")
	if err := chooseMenu(tt, "GraphQL operation"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	edit("Match GraphQL operation", "Search*")
	if err := tt.Click("Save rule"); err != nil {
		t.Fatal(err)
	}
	if len(a.rules) != 0 || !strings.Contains(a.ruleUI.problem, "exact name") {
		t.Fatal("invalid operation rule saved: ", a.ruleUI.problem)
	}
	edit("Match GraphQL operation", "Search")
	if err := tt.Click("Save rule"); err != nil {
		t.Fatal(err)
	}
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil || len(saved) != 1 || saved[0].Operation != "Search" {
		t.Fatalf("operation lost: %+v, %v", saved, err)
	}
	click("Test a request")
	edit("Test a request", "POST https://api.example.com/graphql")
	edit("Test GraphQL body", `{"query":"query Search { a } query Other { b }","operationName":"Other"}`)
	if !tt.HasText("No rule acts · it goes upstream unchanged") {
		t.Fatal("unselected operation preview matched", tt.Texts())
	}
	edit("Test GraphQL body", `{"query":"query Search { a } query Other { b }","operationName":"Search"}`)
	if !tt.HasText("1 rule acts, in the order numbered") {
		t.Fatal("selected operation preview did not match", tt.Texts())
	}
	edit("Test GraphQL body", `{"query":"query Search { a } query Other { b }"}`)
	if !tt.HasText("No rule acts · it goes upstream unchanged") || !tt.HasText("GraphQL not verified:") {
		t.Fatal("ambiguous document retained stale preview", tt.Texts())
	}
}

func TestRuleEditorPersistsOrderingTogglesAndCapturedMock(t *testing.T) {
	a := workspaceApp()
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	tt := newTester(t, a.view, 1100, 650)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(label, value string) {
		t.Helper()
		// A long form scrolls: turn it until the field takes a click.
		for range 12 {
			if err := tt.Click(label); err == nil {
				break
			}
			tt.Scroll(ui.Point{X: 900, Y: 400}, 0, 120)
			tt.Frame()
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	choose := func(button, item string) {
		t.Helper()
		click(button)
		if err := chooseMenu(tt, item); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	load := func() []capture.Rule {
		t.Helper()
		rules, err := capture.LoadRules(a.rulesPath)
		if err != nil {
			t.Fatal(err)
		}
		return rules
	}
	click("Manage")
	if err := chooseMenu(tt, "Debugging rules…"); err != nil {
		t.Fatal(err)
	}
	choose("New rule", "Forward…")
	tt.Resize(960, 600)
	tt.Frame()
	for _, label := range []string{"Close tab: Settings", "Save rule"} {
		bounds, ok := tt.Find(label)
		if !ok || bounds.Y < 20 || bounds.Y+bounds.H > 580 {
			t.Fatalf("rule action %q outside the compact window: %v", label, bounds)
		}
	}
	tt.Resize(1100, 650)
	tt.Frame()
	click("Save rule")
	if !tt.HasText("Enter a URL to match.") || len(load()) != 0 {
		t.Fatal("invalid rule was saved or validation was hidden")
	}
	edit("Match URL", "/projects")
	edit("Target base URL", "127.0.0.1:8081")
	choose("Rule actions", "Rewrite path")
	edit("Rewrite path from", "/v1/")
	choose("Rule actions", "Rule name")
	edit("Rule name", "Development API")
	click("Save rule")
	if !strings.Contains(a.ruleUI.problem, "a path rewrite goes from") || len(load()) != 0 {
		t.Fatalf("a rewrite without a destination was saved: %q", a.ruleUI.problem)
	}
	edit("Rewrite path to", "/api/v1/")
	click("Save rule")
	if r := load(); len(r) != 1 || r[0].Target != "http://127.0.0.1:8081" || r[0].PathFrom != "/v1/" || r[0].PathTo != "/api/v1/" || !r[0].KeepHost {
		t.Fatalf("Map Remote options not persisted: %+v", r)
	}
	choose("New rule", "Block…")
	choose("Rule actions", "Rule name")
	edit("Rule name", "Block projects")
	choose("Add condition", "URL match")
	click("Regex")
	edit("Match URL", "(projects")
	click("Save rule")
	if !strings.Contains(a.ruleUI.problem, "URL regex") || len(load()) != 1 {
		t.Fatalf("an invalid regex was saved or not explained: %q", a.ruleUI.problem)
	}
	choose("Block action", "Drop connection")
	click("Wildcard")
	edit("Match URL", "*/projects*")
	choose("Add condition", "Apps")
	edit("Match apps", "curl, Google Chrome*")
	choose("Add condition", "Headers")
	click("Add header condition")
	edit("Header 1 name", "X-Env")
	edit("Header 1 value", "staging")
	click("Save rule")
	if a.ruleUI.open {
		t.Fatal("saving left the editor open")
	}
	click("Rule 2: Block projects")
	step(tt)
	choose("Rule actions", "Move up")
	if a.ruleUI.index != 0 || a.ruleUI.draft.Name != "Block projects" {
		t.Fatal("the moved rule left the editor")
	}
	click("Enable rule 1")
	rules := load()
	if len(rules) != 2 || rules[0].Type != capture.RuleBlock || !rules[0].Disabled || rules[1].Name != "Development API" {
		t.Fatalf("order/toggle not persisted: %+v", rules)
	}
	if r := rules[0]; r.Block != capture.BlockDrop || r.MatchMode != "wildcard" || r.Match != "*/projects*" || !slices.Equal(r.Apps, []string{"curl", "Google Chrome*"}) ||
		len(r.When) != 1 || r.When[0].Name != "X-Env" || r.When[0].Op != "equals" || r.When[0].Value != "staging" {
		t.Fatalf("match conditions not persisted: %+v", r)
	}
	choose("Rule actions", "Delete rule…")
	click("Delete")
	if rules = load(); len(rules) != 1 || rules[0].Name != "Development API" {
		t.Fatalf("delete not persisted: %+v", rules)
	}
	click("Close tab: Settings")
	dismissToasts(t, tt) // the saved rule's notice sits over the menu's lower items
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Tools", "Mock this response…"); err != nil {
		t.Fatal(err)
	}
	// The form scrolls: bring a field into view before using it, as a user does.
	reveal := func(label string) {
		t.Helper()
		dismissToasts(t, tt) // a save's toast stacks over the form's bottom
		for _, dy := range []float32{120, 120, 120, 120, -120, -120, -120, -120, -120, -120, -120, -120} {
			if b, ok := tt.Find(label); ok && b.H > 0 {
				return
			}
			tt.Scroll(ui.Point{X: 900, Y: 400}, 0, dy)
		}
		t.Fatalf("%q never scrolled into view", label)
	}
	edit("Response status", "201")
	click("Save rule")
	rules = load()
	if len(rules) != 2 || rules[1].Type != capture.RuleMapLocal || rules[1].Status != 201 || rules[1].Method != "GET" || rules[1].Headers.Get("Content-Type") != "application/json" {
		t.Fatalf("captured mock was not saved faithfully: %+v", rules)
	}
	body, err := os.ReadFile(rules[1].Target)
	if err != nil || string(body) != `{"projects":[]}` {
		t.Fatalf("mock body %q: %v", body, err)
	}
	// The body is edited in place and saved to the rule's file.
	a.editRule(1, a.rules[1])
	step(tt)
	reveal("Response body")
	edit("Response body", `{"projects":[{"id":1}]}`)
	click("Save rule")
	if body, err := os.ReadFile(rules[1].Target); err != nil || string(body) != `{"projects":[{"id":1}]}` {
		t.Fatalf("edited body %q: %v", body, err)
	}
	// A rule with a body but no file gets one in the mocks folder.
	choose("New rule", "Return a local file…")
	edit("Match URL", "/typed")
	reveal("Response body")
	edit("Response body", "typed")
	click("Save rule")
	rules = load()
	if len(rules) != 3 || filepath.Dir(rules[2].Target) != filepath.Join(filepath.Dir(a.rulesPath), "mocks") {
		t.Fatalf("typed body rule: %+v", rules)
	}
	if body, err := os.ReadFile(rules[2].Target); err != nil || string(body) != "typed" {
		t.Fatalf("typed body %q: %v", body, err)
	}
	click("Close tab: Settings")
	click("Manage")
	if err := chooseMenu(tt, "Debugging rules…"); err != nil {
		t.Fatal(err)
	}
	click("Rule 1: Development API")
	step(tt)
	edit("Rule name", "Should not apply")
	a.rulesPath = t.TempDir() // a directory cannot be replaced by a rule file
	click("Save rule")
	if a.rules[0].Name != "Development API" || a.ruleUI.problem == "" {
		t.Fatal("failed persistence changed the active rules or hid the error")
	}
}

func TestDeviceOnboardingCertificateHTTPSAndLiveTunnelRevocation(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/socket" {
			fmt.Fprint(w, `{"source":"real TLS upstream","count":19}`)
			return
		}
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			kind, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if err := ws.WriteMessage(kind, data); err != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	// The pinned MITM engine issues DNS SANs, not IP SANs. Keep certificate
	// verification on and exercise a DNS hostname, as a real API would use.
	target, _ := url.Parse(upstream.URL)
	target.Host = net.JoinHostPort("localhost", target.Port())
	// Port zero lets Start bind an ephemeral port; closing a reserved listener
	// first would leave a window for another process to take it.
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetSSL(capture.SSLConfig{All: true, AllowUntrusted: []string{"localhost"}})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := workspaceApp()
	a.srv = srv
	defer a.disableDevices()
	tt := newTester(t, a.view, 1100, 650)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	openSettingsFromBar(t, tt)
	click("Settings category: Devices")
	tt.Frame() // the page is made on the frame after the category moves
	click("Connect a device…")
	if !tt.HasText("LAN off") {
		t.Fatal("LAN access was not off by default")
	}
	// The gateway needs an explicit proxy port and the certificate service uses
	// the next one. A pair reserved and closed is only a suggestion: another
	// process can take it before the gateway binds, so the test picks a new pair
	// when it loses that race instead of failing on the shared machine.
	adjacentPort := func() int {
		t.Helper()
		for range 32 {
			first, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			p := first.Addr().(*net.TCPAddr).Port
			second, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p+1))
			first.Close()
			if err == nil {
				second.Close()
				return p
			}
		}
		t.Fatal("no adjacent ports available")
		return 0
	}
	a.deviceUI.ips, a.deviceUI.ip = []string{"127.0.0.1"}, "127.0.0.1"
	a.deviceUI.port = fmt.Sprint(adjacentPort())
	step(tt)
	click("Enable device access")
	if !tt.HasText("LAN off") {
		t.Fatal("access was enabled without an allowlist and consent")
	}
	click("Allowed device addresses")
	tt.Type("127.0.0.1")
	click("I trust this network and the allowed devices")
	for range 8 {
		click("Enable device access")
		if a.deviceUI.gateway != nil {
			break
		}
		if problem := a.deviceUI.problem; !strings.Contains(problem, "address already in use") {
			t.Fatalf("enable failed: %s", problem)
		}
		a.deviceUI.port = fmt.Sprint(adjacentPort())
		step(tt)
	}
	if !tt.HasText("LAN enabled") {
		t.Fatalf("enable failed after retries: %s", a.deviceUI.problem)
	}
	click("Copy proxy address")
	gatewayURL, _ := url.Parse("http://" + tt.Clipboard())
	click("Copy certificate URL")
	certificateURL := tt.Clipboard()
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(certificateURL)
	if err != nil {
		t.Fatal(err)
	}
	der, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("certificate download: status %d: %v", resp.StatusCode, err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil || !ca.IsCA {
		t.Fatalf("download was not a public CA: %v", err)
	}
	a.deviceUI.open = false
	a.openDiagnostics(nil, diagnoseDevice)
	step(tt)
	click("Copy CA fingerprint")
	if tt.Clipboard() != fmt.Sprintf("%X", sha256.Sum256(der)) {
		t.Fatal("displayed fingerprint does not match the downloaded certificate")
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(gatewayURL), TLSClientConfig: &tls.Config{RootCAs: pool}}}
	defer client.CloseIdleConnections()
	resp, err = client.Get(target.String() + "/projects?limit=7")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != `{"source":"real TLS upstream","count":19}` {
		t.Fatalf("HTTPS through device gateway: %q: %v", body, err)
	}
	dial := func(proxyURL *url.URL) *websocket.Conn {
		t.Helper()
		d := websocket.Dialer{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: pool}, HandshakeTimeout: 5 * time.Second}
		ws, _, err := d.DialContext(t.Context(), "wss"+strings.TrimPrefix(target.String(), "https")+"/socket", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.Close() })
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		return ws
	}
	localURL, _ := url.Parse("http://" + srv.Addr())
	local, mobile := dial(localURL), dial(gatewayURL)
	echo := func(ws *websocket.Conn, message string) {
		t.Helper()
		if err := ws.WriteMessage(websocket.TextMessage, []byte(message)); err != nil {
			t.Fatal(err)
		}
		_, data, err := ws.ReadMessage()
		if err != nil || string(data) != message {
			t.Fatalf("WebSocket echo %q: %v", data, err)
		}
	}
	echo(mobile, "device tunnel before disable")
	dismissToasts(t, tt) // the device's notices sit over the menu
	click("Manage")
	if err := chooseMenu(tt, "Network", "Connect a device…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("LAN enabled") {
		t.Fatal("closing the guide unexpectedly disabled access")
	}
	click("Android")
	if !tt.HasText("Set up Android") {
		t.Fatal("platform instructions did not switch")
	}
	click("Disable device access")
	if !tt.HasText("LAN off") {
		t.Fatal("disable did not update the guide")
	}
	_, _, err = mobile.ReadMessage()
	if err == nil {
		t.Fatal("existing device tunnel survived disabling access")
	}
	if networkErr, ok := errors.AsType[net.Error](err); ok && networkErr.Timeout() {
		t.Fatal("device tunnel timed out instead of being revoked")
	}
	if _, err := (&http.Client{Timeout: 5 * time.Second}).Get(certificateURL); err == nil {
		t.Fatal("certificate endpoint survived disabling access")
	}
	echo(local, "local tunnel survives LAN revocation")
	reply, err := srv.Replay(t.Context(), capture.Flow{Method: "GET", URL: target.String() + "/after-disable"})
	if err != nil || reply.Status != 200 || reply.ResponseBody != `{"source":"real TLS upstream","count":19}` {
		t.Fatalf("local proxy cannot send a new request after LAN revocation: %+v: %v", reply, err)
	}
}

func TestCaptureRetestSavesCheckedDraftAndKeepsOriginal(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/products?page=3" {
			t.Error("unexpected request target")
		}
		if calls.Add(1) == 3 {
			w.WriteHeader(201) // A successful response that violates the saved check.
		}
		fmt.Fprint(w, "products")
	}))
	defer upstream.Close()
	a := workspaceApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	a.srv = requestProxy(t)
	a.flows = []flow{{id: 1, method: "GET", scheme: "http", host: strings.TrimPrefix(upstream.URL, "http://"), path: "/orders", url: upstream.URL + "/orders", status: 503}}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
	}
	target := upstream.URL + "/products?page=3"
	click("Edit request")
	edit("URL", target)
	click("Send")
	waitAppSignal(t, a, func() bool { return a.response != nil && !a.composeWaiting }, tt.Frame, func() string { return "retest did not finish" })
	edit("URL", target+"0")
	if !tt.HasText(locales.LastSend()+" · GET /products?page=3") || !tt.HasText(locales.DraftChangedNotSent()) {
		t.Fatal("the last attempt no longer identifies page 3")
	}
	click("Save to collection")
	if !tt.HasText("GET "+target+"0") || !tt.HasText(locales.DraftCheckUnavailable()) {
		t.Fatal("save did not distinguish page 30 from the last response")
	}
	if tt.HasText(locales.SaveDraftStatusCheck("200")) {
		t.Fatal("an unsent edit offered the previous response as its check")
	}
	edit("Name", "Cancelled")
	click("Cancel")
	if a.composeName != "/orders" {
		t.Fatal("cancelling the save renamed the draft")
	}
	edit("URL", target)
	click("Save to collection")
	if !tt.HasText("GET "+target) || tt.HasText(locales.SaveDraftStatusCheck("503")) {
		t.Fatal("the original capture supplied the retest name or check")
	}
	click(locales.SaveDraftStatusCheck("200"))
	edit("Collection", "Shop")
	click("Save")
	loaded, err := loadLibraryRequests(a.library.root)
	if err != nil || len(loaded) != 2 {
		t.Fatal("saved draft missing", err)
	}
	if !slices.ContainsFunc(loaded, func(r savedRequest) bool {
		return r.Name == "/products" && r.URL == target && r.Checks.Status == "200"
	}) {
		t.Fatal("the saved request did not keep the edited URL and its status check")
	}
	a.requests = loaded
	for want := range 2 {
		a.openRunnerFor("Shop")
		a.startRunner()
		waitRunner(t, a)
		if a.runner.completed != 1 || a.runner.failures != want {
			t.Fatalf("run %d: completed %d, failed %d", want+1, a.runner.completed, a.runner.failures)
		}
	}
	path := filepath.Join(t.TempDir(), "original.json")
	if err := writeSession(path, a.flows, nil); err != nil {
		t.Fatal(err)
	}
	flows, _, err := readSession(path)
	if err != nil || len(flows) == 0 || flows[0].status != 503 || flows[0].url != upstream.URL+"/orders" {
		t.Fatal("reopening the session lost the original order failure", err)
	}
}

func TestCaptureRegressionIsAnOrdinarySavedRequestWithChecks(t *testing.T) {
	a := workspaceApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	tt := newTester(t, a.view, 960, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Save as regression…"); err != nil {
		t.Fatal(err)
	}
	if a.page.capture() || a.requestDocument.composeTab != composeTabChecks || a.sourceFlow != 1 || a.composeWaiting {
		t.Fatal("capture did not become an unsent regression draft")
	}
	click("Save")
	loaded, err := loadLibraryRequests(a.library.root)
	if err != nil || len(loaded) != 2 || loaded[0].Checks.Status != "200" {
		t.Fatalf("checks not saved: %+v %v", loaded, err)
	}
}

func TestCaptureSelectionSummarizesAndComparesArbitraryRequests(t *testing.T) {
	a := workspaceApp()
	a.tablePercent = 45 // Keep three rows visible below both capture toolbar rows.
	a.flows[0].bytes, a.flows[0].millis = 11, 10
	a.flows[0].reqHeaders, a.flows[0].resBody = "X-Case: first", "first response"
	a.flows[1].bytes, a.flows[1].millis, a.flows[1].status = 37, 90, 500
	third := a.flows[0]
	third.id, third.path, third.url = 3, "/other", "https://api.example.com/other"
	third.bytes, third.millis, third.resError = 5, 30, "transfer stopped"
	third.reqHeaders, third.resBody = "X-Case: third", "third response"
	a.flows = append(a.flows, third)
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("api.example.com/projects")
	tt.HoldModifiers(ui.Shift)
	err := tt.Click("api.example.com/other")
	tt.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"3 requests selected", "Response bytes: 53 B", "Errors: 2", "Incomplete bodies: 1", "Average: 43.3 ms · P50: 30 ms · Max: 90 ms"} {
		if !tt.HasText(want) {
			t.Fatalf("missing summary %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("Compare (2)") || !tt.HasText("Copy (3)") || tt.HasText("Replay selected (3)…") {
		t.Fatal("bulk actions do not reflect the three selected requests")
	}
	tt.HoldModifiers(ui.Cmd)
	click("api.example.com/login")
	tt.HoldModifiers(0)
	if a.chosen.Len() != 2 || !a.chosen.Has(1) || !a.chosen.Has(3) {
		t.Fatalf("Ctrl-click should remove only the middle row: %v", a.chosen.Keys())
	}
	if !tt.HasText("Average: 20.0 ms · P50: 10 ms · Max: 30 ms") {
		t.Fatal("two-item P50 was not nearest rank")
	}
	click("Compare two")
	if !tt.HasText("Left #1 · GET /projects · 200 · 10 ms") || !tt.HasText("Right #3 · GET /other · 200 · 30 ms") {
		t.Fatalf("different URLs could not be compared: %q", tt.Texts())
	}
	copySide := func(side string) string {
		t.Helper()
		click(side)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	if got := copySide("Old text"); got != "first response" {
		t.Fatalf("wrong left body: %q", got)
	}
	if got := copySide("New text"); got != "third response\n\n… incomplete body: transfer stopped" {
		t.Fatalf("incomplete body was presented as complete: %q", got)
	}
	click("Compare content")
	click("Request headers")
	if got := copySide("New text"); got != "X-Case: third" {
		t.Fatalf("wrong request header comparison: %q", got)
	}
	click("Swap sides")
	click("Unified")
	if !tt.HasText("Left #3 · GET /other · 200 · 30 ms") || copySide("New text") != "X-Case: first" {
		t.Fatal("swap/unified lost comparison direction")
	}
	a.pending = []capture.Flow{{ID: 4, Method: "GET", Host: "new.example.com", Path: "/incoming", Kind: "http"}}
	step(tt)
	if !tt.HasText("2 requests selected") || copySide("New text") != "X-Case: first" {
		t.Fatal("incoming traffic changed the comparison")
	}
	click("Inspect focused")
	if tt.HasText("2 requests selected") {
		t.Fatal("could not return from summary to one request")
	}
}

func TestReplayLinksRevealFilteredSourceAndCompareWithoutGuessingURL(t *testing.T) {
	a := workspaceApp()
	a.tablePercent = 35
	replay := a.flows[0]
	replay.id, replay.replayOf, replay.path, replay.url = 3, 1, "/redirected", "https://api.example.com/redirected"
	a.flows = append(a.flows, replay)
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("redirected")
	if !tt.HasText("Replay of #1") {
		t.Fatalf("replay source link missing: %q", tt.Texts())
	}
	if err := tt.Click("Compare with source"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 requests selected") || !tt.HasText("Left #1 · GET /projects · 200 · 0 ms") {
		t.Fatalf("hidden source was not revealed for comparison: %q", tt.Texts())
	}
	if err := tt.Click("Summary"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Inspect #1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Replays (1)"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "#3 · /redirected · 200 · 0 ms"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Replay of #1") {
		t.Fatal("could not navigate back to replay")
	}
	if err := tt.Click("Capture view: " + a.views.label(0)); err != nil {
		t.Fatal(err)
	}
	if a.query != "redirected" || !tt.HasText("Replay of #1") {
		t.Fatal("following a hidden relationship erased the original view")
	}
}

func TestBatchReplaySendsChosenRequestsInOrder(t *testing.T) {
	paths := make(chan string, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.Method + " " + r.URL.Path
		io.WriteString(w, "replayed")
	}))
	defer upstream.Close()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv = srv
	a.flows[0].url, a.flows[1].url = upstream.URL+"/first", upstream.URL+"/second"
	a.chosen.Add(1)
	a.chosen.Add(2)
	tt := newTester(t, a.view, 960, 600)
	tt.Click("Manage")
	if err := chooseMenu(tt, "Session", "Replay chosen…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Replay 2 requests") {
		t.Fatal("chosen requests were not snapshotted")
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 selected") {
		t.Fatal("bulk actions are not visible beside the table selection")
	}
	if err := tt.Click(locales.CaptureSelectionActions()); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Replay selected (2)…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Replay 2 requests") {
		t.Fatal("contextual replay did not snapshot the full selection")
	}
	tt.Click("Replay timeout")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("0")
	if err := tt.Click("Send replays"); err != nil {
		t.Fatal(err)
	}
	waitAppSignal(t, a, func() bool { return a.replayUI.updates == nil }, tt.Frame,
		func() string { return "the batch replay did not finish" })
	if !tt.HasText("2/2 started · 2 succeeded · 0 failed") || !a.page.capture() {
		t.Fatalf("batch incomplete or stole focus: %v", tt.Texts())
	}
	if first, second := <-paths, <-paths; first != "GET /first" || second != "POST /second" {
		t.Fatalf("replay order: %q %q", first, second)
	}
}

func TestTriageFiltersAndQuickPresetsStayWithTheirView(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, filepath.Join(t.TempDir(), "views.json"))
	base := flow{id: 1, method: "POST", status: 503, millis: 501, resSize: 99, color: "Red", note: "Checkout regression"}
	a.flows = []flow{base}
	for i := range 5 {
		other := base
		other.id = i + 2
		switch i {
		case 0:
			other.method = "GET"
		case 1:
			other.millis = 500
		case 2:
			other.resSize = 100
		case 3:
			other.color = "Blue"
		case 4:
			other.note = "Unrelated"
		}
		a.flows = append(a.flows, other)
	}
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	tt.Click("Filters…")
	for _, field := range []struct{ label, value string }{
		{"Filter method", "post, put"}, {"Duration (ms)", ">500"}, {"Response size (bytes)", "<100"}, {"Filter note", "CHECKOUT"},
	} {
		if err := clickLabel(tt, field.label); err != nil {
			t.Fatal(err)
		}
		tt.Type(field.value)
	}
	tt.Click("Filter color")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter) // Any → Marked → Red
	tt.Click("Apply")
	if len(a.visible) != 1 || a.flows[a.visible[0]].id != 1 {
		t.Fatalf("AND conditions or strict boundaries are wrong: %v", visibleIDs(a))
	}
	a.views.openSaved(a)
	step(tt)
	tt.Click("Filter name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Checkout failures")
	tt.Click("Save filter")
	tt.Click("Close")
	filters, err := loadCaptureFilters(&store.File{Path: a.views.path})
	if err != nil || len(filters) != 1 || filters[0].Triage.Color != "Red" || filters[0].Triage.Duration != ">500" {
		t.Fatalf("triage conditions not saved: %+v %v", filters, err)
	}
	tt.Click("New view")
	tt.Frame()
	if len(a.visible) != 6 {
		t.Fatal("new view inherited triage")
	}
	// The quick filter is under the views in the traffic list; a short
	// window scrolls that list rather than growing it over the collections.
	tt.Scroll(ui.Point{X: 110, Y: 90}, 0, 400)
	tt.Frame()
	if err := tt.Click("Quick filter: Checkout failures"); err != nil {
		t.Fatalf("%v; texts %q; filters %+v", err, tt.Texts(), a.views.filters)
	}
	tt.Frame()
	if len(a.visible) != 1 {
		t.Fatal("one-click filter not applied")
	}
	tt.Scroll(ui.Point{X: 110, Y: 90}, 0, 400)
	tt.Frame()
	tt.Click("Quick filter: Checkout failures")
	tt.Frame()
	if len(a.visible) != 6 {
		t.Fatal("one-click filter could not be toggled off")
	}
	a.views.activate(a, 0)
	if len(a.visible) != 1 || a.filterTriage.Color != "Red" {
		t.Fatalf("the quick filter altered the other view: %v, %+v", visibleIDs(a), a.filterTriage)
	}
}

func TestClientSetupCopiedCommandProducesLiveDecryptionEvidence(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "verified setup result")
	}))
	defer upstream.Close()
	dir := t.TempDir()
	srv, err := capture.New("127.0.0.1:0", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.SetSSL(capture.SSLConfig{All: true, AllowUntrusted: []string{"127.0.0.1"}})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv, a.caPath, a.sslAll = srv, filepath.Join(dir, "vscroxy-ca-cert.pem"), true
	a.openClientSetup()
	a.clientUI.tab, a.clientUI.url = 1, upstream.URL
	// An imported capture with the same URL must never prove live setup.
	a.flows = []flow{{id: 9, scheme: "https", url: upstream.URL, at: time.Now(), reqHeaders: "GET /"}}
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Copy client example"); err != nil {
		t.Fatal(err)
	}
	output, err := exec.CommandContext(t.Context(), "sh", "-c", tt.Clipboard()).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "verified setup result") {
		t.Fatalf("copied example did not make a trusted HTTPS request: %s %v", output, err)
	}
	select {
	case f := <-srv.Flows():
		a.pending = append(a.pending, f)
	case <-time.After(5 * time.Second):
		t.Fatal("example was not captured")
	}
	tt.Frame()
	if err := tt.Click("Diagnose…"); err != nil {
		t.Fatal(err)
	}
	// The live request (#1) is the evidence; the imported one (#9) is not.
	if !tt.HasText("#1 · GET / · 200") || tt.HasText("#9") || !tt.HasText("Trust on the client can't be checked from here; Actual traffic shows the outcome") {
		t.Fatalf("capture evidence missing or overstated trust: %v", tt.Texts())
	}
}

func TestSettingsTabChangesSharedState(t *testing.T) {
	a := workspaceApp()
	a.settingsOpen = true
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Settings category: Appearance"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.appearance != "dark" || a.settingsTab != 3 {
		t.Fatalf("appearance %q, tab %d", a.appearance, a.settingsTab)
	}
	// The main window draws from the same state.
	main := newTester(t, a.view, 1280, 800)
	main.Frame()
	if !a.dark {
		t.Fatal("the main window kept the light theme")
	}
}

// With nothing saved, each empty state still offers a way to a request; the
// Playground is the one that needs no import file or proxy setup.
func TestEmptyStatesOfferThePlayground(t *testing.T) {
	t.Run("collections", func(t *testing.T) {
		a := workspaceApp()
		a.requests, a.folders = nil, nil
		a.sidebarMode = sidebarCollections
		tt := newTester(t, a.view, 1280, 800)
		tt.Frame()
		for _, want := range []string{"No saved requests yet.", "New request", "Import…", "Paste cURL…", "Open the Playground"} {
			if !tt.HasText(want) {
				t.Fatalf("Collections empty state lacks %q: %q", want, tt.Texts())
			}
		}
		a.requestQuery = "typing"
		step(tt)
		if tt.HasText("No saved requests yet.") {
			t.Fatal("the empty state stayed while the search was not empty")
		}
	})
	t.Run("request page", func(t *testing.T) {
		a := workspaceApp()
		a.page, a.requestDocument = pageRequest, nil
		tt := newTester(t, a.view, 1280, 800)
		tt.Frame()
		for _, want := range []string{"Create request", "Paste cURL…", "Open the Playground"} {
			if !tt.HasText(want) {
				t.Fatalf("request empty state lacks %q: %q", want, tt.Texts())
			}
		}
	})
	t.Run("runner", func(t *testing.T) {
		a := workspaceApp()
		a.requests = nil
		a.runner.open = true
		a.runner.load(nil)
		tt := newTester(t, a.view, 1280, 800)
		tt.Frame()
		if !tt.HasText("Open the Playground") {
			t.Fatalf("runner empty state lacks the Playground: %q", tt.Texts())
		}
	})
	t.Run("live", func(t *testing.T) {
		a := workspaceApp()
		a.flows, a.pending = nil, nil
		a.applyFilter()
		a.guide = false
		a.srv = requestProxy(t)
		tt := newTester(t, a.view, 1280, 800)
		tt.Frame()
		if !tt.HasText(locales.OpenPlayground()) {
			t.Fatalf("Live empty state lacks the Playground link: %q", tt.Texts())
		}
	})
}

func TestSetupGuideAdvancesFromWhatTheAppObserves(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.applyFilter()
	a.srv = requestProxy(t)
	a.guide = true
	// Never read or change this machine's proxy or trust store.
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.certificate.checked = true
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("Listening at") || !tt.HasText(a.srv.Addr()) || !tt.HasText("Turn on system proxy") || tt.HasText("Install and trust") {
		t.Fatalf("step 1 is not the open step: %q", tt.Texts())
	}
	// Any captured traffic shows a client reaches the proxy, however set up.
	a.flows = []flow{{id: 1, live: true, kind: "connect", method: "CONNECT", host: "api.example.com:443", process: "Browser"}}
	a.recount()
	a.applyFilter()
	step(tt)
	if !tt.HasText("Step 2: Trust the certificate") || !tt.HasText("Install and trust") || tt.HasText("Turn on system proxy") {
		t.Fatalf("captured traffic did not finish step 1 or draw its banner: %q", tt.Texts())
	}
	// Traffic no longer hides behind the guide: the table is on screen while
	// the banner carries the current step.
	if !tt.HasText("Captured requests") {
		t.Fatal("the guide banner still hides the traffic table")
	}
	a.certificate.cert = &x509.Certificate{}
	step(tt)
	if err := tt.Click("Show steps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickDomain := func() {
		t.Helper()
		box, ok := tt.AccessByRole(ui.RoleCheckBox, "api.example.com")
		if !ok {
			t.Fatalf("no domain check box: %q", tt.Texts())
		}
		tt.ClickAt(ui.Point{X: box.Bounds.X + box.Bounds.W/2, Y: box.Bounds.Y + box.Bounds.H/2})
		tt.Frame()
	}
	clickDomain()
	if a.sslHosts != "api.example.com" {
		t.Fatalf("ticking a domain did not add its rule: %q", a.sslHosts)
	}
	// Waiting for the request, the choices stay open for more ticks.
	if !tt.HasText("Rules apply to new connections") || !tt.HasText("api.example.com") {
		t.Fatal("step 4 hid the choices or its hint")
	}
	clickDomain()
	if a.sslHosts != "" {
		t.Fatalf("unticking kept the rule: %q", a.sslHosts)
	}
	tt.Frame()
	clickDomain()
	// The first decrypted request ends the guide and opens its details.
	a.flows = append(a.flows, flow{id: 2, live: true, method: "GET", scheme: "https", host: "api.example.com", path: "/projects", status: 200})
	a.applyFilter()
	step(tt)
	tt.Frame()
	if f, ok := a.current(); a.guide || !ok || f.id != 2 || !tt.HasText("Request inspector") {
		t.Fatalf("guide %v, current %v %v", a.guide, f.id, ok)
	}
}

func TestSetupGuideUsesChineseMessages(t *testing.T) {
	useMessagesLocale(t, "zh-Hans")
	a := workspaceApp()
	a.flows = nil
	a.applyFilter()
	a.srv = requestProxy(t)
	a.guide = true
	// Never read or change this machine's proxy.
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.certificate.checked = true
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	for _, want := range []string{"开始抓包", "信任证书", "选择要解密的内容", "完成", "将客户端指向本应用的代理。"} {
		if !tt.HasText(want) {
			t.Fatalf("Chinese guide is missing %q: %v", want, tt.Texts())
		}
	}
	for _, english := range []string{"Start capturing", "Trust the certificate", "Choose what to decrypt", "Point clients at this app's proxy."} {
		if tt.HasText(english) {
			t.Fatalf("Chinese guide still shows %q: %v", english, tt.Texts())
		}
	}
}

func TestSetupGuideOpensBlankRequestWithoutCaptureSetup(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.applyFilter()
	a.guide, a.certificate.checked, a.systemProxy.checked = true, true, true
	a.systemProxy.check = system.ProxyCheck{Status: system.ProxyOff}
	tt := newTester(t, a.view, 960, 600)
	tt.Frame()
	if err := tt.Click(locales.NewRequest()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageRequest || !a.composeStartAvailable(a.requestDocument) || !tt.HasText(locales.Url()) {
		t.Fatalf("guide did not open an empty request: %v", tt.Texts())
	}
	if !a.guide || a.systemProxy.check.Status != system.ProxyOff || len(a.flows) != 0 {
		t.Fatal("opening a draft should leave capture setup untouched")
	}
}

func TestSetupGuideHidesTrafficChromeAndStartsCapture(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.applyFilter()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	a.srv = srv
	a.guide = true
	a.certificate.checked = true
	a.systemProxy.checked = true
	a.systemProxy.check = system.ProxyCheck{Status: system.ProxyOff}
	tt := newTester(t, a.view, 960, 600)
	tt.Frame()
	// The guide is the page, not a card laid over the traffic list.
	for _, chrome := range []string{"Captured requests", "Protocol and content type", "Search URLs, headers and bodies…"} {
		if tt.HasText(chrome) {
			t.Fatalf("the guide still shows the traffic list chrome %q: %v", chrome, tt.Texts())
		}
	}
	if !tt.HasText("Start capture") || !tt.HasText("Diagnose capture…") {
		t.Fatalf("the stopped first step lacks its actions: %v", tt.Texts())
	}
	for _, want := range []string{"Send your first request", "Open the Playground", "Capture this computer's traffic"} {
		if !tt.HasText(want) {
			t.Fatalf("the full-page guide lacks %q: %v", want, tt.Texts())
		}
	}
	watchApp(a)
	if err := tt.Click("Start capture"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, a, tt, "Listening at")
	if !srv.Running() {
		t.Fatal("the guide advanced without a running listener")
	}
}

// The compact banner is the guide once traffic exists; the first decrypted
// request still closes it and selects that row, exactly as the full page did.
func TestSetupGuideBannerClosesOnTheFirstDecryptedRequest(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.flows = []flow{{id: 1, live: true, kind: "connect", method: "CONNECT", host: "api.example.com:443", process: "Browser"}}
	a.recount()
	a.applyFilter()
	a.guide = true
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.certificate.checked = true
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("Show steps") || !tt.HasText("Captured requests") {
		t.Fatalf("the guide is not a banner over the table: %q", tt.Texts())
	}
	a.flows = append(a.flows, flow{id: 2, live: true, method: "GET", scheme: "https", host: "api.example.com", path: "/projects", status: 200})
	a.applyFilter()
	step(tt)
	if a.guide || a.pickedID != 2 {
		t.Fatalf("banner completion left guide %v and picked %d", a.guide, a.pickedID)
	}
	if f, ok := a.current(); !ok || f.id != 2 {
		t.Fatalf("the first decrypted request is not selected: %+v %v", f, ok)
	}
}

// The banner is the only guide visible once traffic exists; it must start the
// certificate and system-proxy checks, or steps 1 and 2 can never complete.
func TestSetupGuideBannerStartsChecks(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 1, live: true, method: "GET", scheme: "http", host: "example.com", path: "/", status: 200, process: "curl"}}
	a.recount()
	a.applyFilter()
	a.guide = true
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !a.certificate.checking && !a.certificate.checked {
		t.Fatal("the guide banner did not start the certificate check")
	}
	if !a.systemProxy.checking && !a.systemProxy.checked {
		t.Fatal("the guide banner did not start the system-proxy check")
	}
}

func TestSetupGuideTrustStepOffersDiagnosticsUntilTrusted(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 1, live: true, kind: "connect", method: "CONNECT", host: "api.example.com:443", process: "Browser"}}
	a.applyFilter()
	a.srv = requestProxy(t)
	a.guide = true
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.certificate.checked = true
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("Step 2: Trust the certificate") || !tt.HasText("Install and trust") {
		t.Fatalf("untrusted CA banner lacks its step or action: %q", tt.Texts())
	}
	if err := tt.Click("Show steps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Diagnose…") {
		t.Fatalf("untrusted CA step lacks Diagnostics: %q", tt.Texts())
	}
	if err := tt.Click("Diagnose…"); err != nil {
		t.Fatal(err)
	}
	if a.page != pageDiagnostics {
		t.Fatalf("Diagnose did not open Diagnostics: page %v", a.page)
	}
	// Opening Diagnostics starts a real trust check on this machine; replace
	// its result with the trusted state this test needs.
	a.page, a.guide = pageLive, true
	a.certificate = certificateSetup{checked: true, cert: &x509.Certificate{}}
	step(tt)
	if tt.HasText("Diagnose…") {
		t.Fatal("trusted CA still offers Diagnostics in the guide")
	}
}

func TestSetupGuideCertificateTargetsOpenExistingSetups(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 1, live: true, kind: "connect", method: "CONNECT", host: "api.example.com:443", process: "Browser"}}
	a.applyFilter()
	a.srv = requestProxy(t)
	a.guide = true
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.certificate.checked = true
	tt := newTester(t, a.view, 1280, 900)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if !tt.HasText(locales.InstallAndTrust()) || tt.HasText(locales.Simulator()) {
		t.Fatalf("the collapsed banner should keep only the primary action: %v", tt.Texts())
	}
	if err := tt.Click("Show steps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{
		locales.ThisComputer(), locales.Ios(), locales.DeviceEllipsis(),
		locales.Android(), locales.DeviceOrEmulatorEllipsis(), locales.Firefox(), locales.SetUpEllipsis(),
		locales.DeveloperTools(), locales.NodeJs(), locales.Python(), locales.Curl(), locales.Java(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("step 2 is missing %q: %v", want, tt.Texts())
		}
	}
	closeSetup := func() {
		a.clientUI.open, a.deviceUI.open = false, false
		step(tt)
	}
	simulator, ok := tt.AccessByRole(ui.RoleButton, locales.Simulator())
	if runtime.GOOS == "darwin" {
		if !ok || simulator.Disabled {
			t.Fatal("the Simulator action is disabled on macOS")
		}
		if err := tt.Click(locales.Simulator()); err != nil {
			t.Fatal(err)
		}
		if !a.clientUI.open || a.clientUI.target != clientTargetIOS || a.clientUI.tab != 0 {
			t.Fatalf("Simulator opened %+v, want the iOS target", a.clientUI)
		}
		closeSetup()
	} else if ok {
		t.Fatalf("Simulator should only be listed on macOS: %+v", simulator)
	}

	if err := tt.Click(locales.DeviceEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.deviceUI.open || a.deviceUI.platform != 0 {
		t.Fatalf("Device… opened device setup %+v, want the iOS tab", a.deviceUI)
	}
	closeSetup()

	a.clientUI.androidLoaded = true // keep the routing test off adb
	if err := tt.Click(locales.DeviceOrEmulatorEllipsis()); err != nil {
		t.Fatal(err)
	}
	if !a.clientUI.open || a.clientUI.target != clientTargetAndroid || a.clientUI.tab != 0 {
		t.Fatalf("Android opened %+v, want the Android target", a.clientUI)
	}
	closeSetup()

	if err := tt.Click(locales.SetUpEllipsis()); err != nil {
		t.Fatal(err)
	}
	if !a.clientUI.open || a.clientUI.target != clientTargetFirefox || a.clientUI.tab != 0 {
		t.Fatalf("Firefox opened %+v, want the Firefox target", a.clientUI)
	}
	closeSetup()

	for _, tool := range []struct{ label, runtime string }{
		{locales.NodeJs(), "Node.js"},
		{locales.Python(), "Python"},
		{locales.Curl(), "cURL"},
	} {
		if err := tt.Click(tool.label); err != nil {
			t.Fatal(err)
		}
		if !a.clientUI.open || a.clientUI.tab != 1 || a.clientUI.runtime != tool.runtime {
			t.Fatalf("%s opened %+v, want the Examples tab on %s", tool.label, a.clientUI, tool.runtime)
		}
		closeSetup()
	}
	if err := tt.Click(locales.Java()); err != nil {
		t.Fatal(err)
	}
	if !a.clientUI.open || a.clientUI.target != clientTargetJava || a.clientUI.tab != 0 {
		t.Fatalf("Java opened %+v, want the Java target", a.clientUI)
	}
}

func TestCaptureEmptyStateOffersSetupWithoutConfusingFilteredTraffic(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	if !tt.HasText("Capture is stopped") {
		t.Fatal("stopped listener presented as waiting for clients")
	}
	if tt.HasText("Turn on system proxy") {
		t.Fatal("stopped listener offered the system proxy")
	}
	// A stopped listener is one click from running, beside the way to set a
	// client up.
	if !tt.HasText("Start capture") || !tt.HasText("Set up a client…") {
		t.Fatalf("empty state lost its setup actions: %v", tt.Texts())
	}
	a.srv = requestProxy(t)
	step(tt)
	if !tt.HasText(locales.ListeningNoRequests(a.srv.Addr())) {
		t.Fatal("empty state omitted the actual bound address")
	}
	if tt.HasText("Start capture") || !tt.HasText("Set up a client…") || !tt.HasText("Diagnose capture…") {
		t.Fatal("a running listener offered the wrong two actions")
	}
	a.flows = []flow{{id: 1, method: "GET", url: "http://example.test/"}}
	a.query = "no-match"
	a.applyFilter()
	step(tt)
	if !tt.HasText("No matching requests") || tt.HasText(locales.ConnectClientToCapture()) {
		t.Fatal("filtered traffic was presented as a client setup problem")
	}
}

func TestDesktopLayoutDefaultsSideBySideAndSwitchesWithoutLosingCaptureContext(t *testing.T) {
	a := workspaceApp()
	a.columns.Order = []string{"method", "url", "id"}
	tt := newTester(t, a.view, 1440, 860)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("api.example.com/login")
	click("Body")
	check := func(right bool) {
		t.Helper()
		table, ok := tt.Find("Captured requests")
		title, found := tt.Find("POST https://api.example.com/login")
		if !ok || !found || title.H == 0 || title.Y >= 600 || (title.X >= table.X+table.W) != right {
			t.Fatalf("inspector not reachable in expected layout: table %v, title %v, right %t", table, title, right)
		}
		if f, ok := a.current(); !ok || f.id != 2 || !a.chosen.Has(2) || a.inspect.tab[1] != resViewBody {
			t.Fatal("layout transition lost the inspected request, selection or Body tab")
		}
	}
	check(true) // Side by side is the default on wide windows.
	tt.Resize(960, 600)
	tt.Frame()
	check(false) // Too narrow: stacked, without changing the choice.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if !tt.HasText("Back to list") || tt.HasText("All requests") {
		t.Fatal("focus did not give the inspector the content area")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	check(false)
	tt.Resize(1440, 860)
	tt.Frame()
	check(true)
	// One button, labelled with the layout it switches to.
	click("Stacked layout")
	check(false)
	click("Side by side layout")
	check(true)
	click("Manage")
	if err := chooseMenu(tt, "View", "Layout: Stacked"); err != nil {
		t.Fatal(err)
	}
	check(false)
	tt.Key(ui.Cmd, ui.KeyB)
	if tt.HasText("All requests") {
		t.Fatal("sidebar shortcut did not hide the sidebar")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	if !tt.HasText("All requests") {
		t.Fatal("sidebar shortcut did not restore the sidebar")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Reset desktop layout")
	tt.Key(0, ui.KeyEnter)
	check(true)
	number, _ := tt.Find("#")
	status, _ := tt.Find("Status")
	method, _ := tt.Find("Method")
	host, _ := tt.Find("Host")
	path, _ := tt.Find("Path")
	if number.X >= status.X || status.X >= method.X || method.X >= host.X || host.X >= path.X {
		t.Fatal("reset layout did not restore status, method, host and path columns")
	}
}

func TestSplitDoubleClickRestoresSidebarWidth(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	tt.Press(ui.Point{X: 221, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: 301, Y: 400})
	tt.Release(ui.Point{X: 301, Y: 400})
	if a.sidebarWidth != 300 {
		t.Fatalf("sidebar width after drag = %v, want 300", a.sidebarWidth)
	}
	tt.ClickCount(ui.Point{X: 301, Y: 400}, 2)
	if a.sidebarWidth != 220 {
		t.Fatalf("sidebar width after double click = %v, want 220", a.sidebarWidth)
	}
}

// The gutter between the sidebar card and the content card is 2 DIPs, and the
// pointer finds its handle without aiming at it: a press a few DIPs into the
// content resizes the sidebar, where a divider one DIP thick would miss.
func TestSidebarDividerIsAGutterWithAWideHandle(t *testing.T) {
	if columnGutter != 2 {
		t.Fatalf("sidebar gutter = %v, want 2", columnGutter)
	}
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	edge := a.sidebarWidth
	tt.Press(ui.Point{X: edge + 3, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: edge + 43, Y: 400})
	tt.Release(ui.Point{X: edge + 43, Y: 400})
	if a.sidebarWidth != edge+40 {
		t.Fatalf("sidebar width after a drag from inside the handle = %v, want %v", a.sidebarWidth, edge+40)
	}
	// The handle reaches the other side of the gutter too, and a double click
	// there puts the sidebar back.
	tt.ClickCount(ui.Point{X: a.sidebarWidth - 2, Y: 400}, 2)
	if a.sidebarWidth != 220 {
		t.Fatalf("sidebar width after double click = %v, want 220", a.sidebarWidth)
	}
}

func TestSplitDoubleClickRestoresInspectorSplitters(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 860)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("api.example.com/login")
	click("Body")

	// Side by side: the table takes 64% of the content beside the inspector.
	table, _ := tt.Find("Captured requests")
	x := table.X + table.W
	tt.Press(ui.Point{X: x, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: x + 100, Y: 400})
	tt.Release(ui.Point{X: x + 100, Y: 400})
	if a.workbench.sidePercent == 64 {
		t.Fatal("drag did not move the side-by-side split")
	}
	tt.ClickCount(ui.Point{X: x + 100, Y: 400}, 2)
	if a.workbench.sidePercent != 64 {
		t.Fatalf("side percent after double click = %v, want 64", a.workbench.sidePercent)
	}

	// Stacked: the fixture starts at 56%, while the app's default is 44%.
	click("Stacked layout")
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("the stacked divider is not drawn")
	}
	y := divider.Y + divider.H/2
	tt.Press(ui.Point{X: 400, Y: y}, 0)
	tt.MoveTo(ui.Point{X: 400, Y: y + 100})
	tt.Release(ui.Point{X: 400, Y: y + 100})
	if a.tablePercent == 44 {
		t.Fatal("drag did not move the stacked split")
	}
	tt.ClickCount(ui.Point{X: 400, Y: y + 100}, 2)
	if a.tablePercent != 44 {
		t.Fatalf("table percent after double click = %v, want 44", a.tablePercent)
	}
}

func TestShortInspectorShowsResponseAndRestoresSplit(t *testing.T) {
	a := workspaceApp()
	a.tablePercent, a.inspect.percent = 44, 41
	a.flows[1].status, a.flows[1].resBody = 503, `{"status":503,"path":"/login"}`
	tt := newTester(t, a.view, 1460, 974)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click("api.example.com/login")
	click("Stacked layout")
	checkColumns := func() {
		t.Helper()
		req, resp := a.inspectorReqPane.Bounds(), a.inspectorRespPane.Bounds()
		if req.W <= 0 || resp.W <= 0 || req.X+req.W > resp.X || req.Y != resp.Y || tt.HasText("Request and response") {
			t.Fatalf("bottom inspector should show both sides in columns: request %v, response %v", req, resp)
		}
	}
	checkColumns()
	click("Side by side layout")
	tt.Resize(960, 800)
	step(tt)
	checkColumns()
	tt.Resize(880, 800)
	step(tt)
	if !tt.HasText("Response pane: Body") || tt.HasText("Request pane: Headers") || a.inspectorRespPane.Bounds().H < 5*uikit.HeightRow {
		t.Fatalf("short inspector left too little room for the response: %v", a.inspectorRespPane.Bounds())
	}
	click("Request")
	if !tt.HasText("Request pane: Headers") || tt.HasText("Response pane: Body") {
		t.Fatal("switching to the request did not replace the response")
	}
	click("Response")
	click("Response pane: Timing")
	click("Edit request")
	if !tt.HasText("Request pane: Auth") || !tt.HasText("Send") {
		t.Fatal("compact edit mode did not open the request fields")
	}
	click("Original capture")
	if !tt.HasText("Response pane: Timing") || a.inspect.tab[1] != resViewTiming || tt.HasText("Send") {
		t.Fatal("returning to the compact reader lost Timing or kept the editor")
	}
	click("Focus inspector")
	click("Back to list")
	tt.Resize(1460, 974)
	step(tt)
	if !tt.HasText("Request pane: Headers") || !tt.HasText("Response pane: Timing") || a.inspect.tab[1] != resViewTiming || a.pickedID != 2 || a.inspect.percent != 41 || a.tablePercent != 44 {
		t.Fatal("returning to the wide split lost the selected exchange, tab or divider")
	}
}

// A response moves the divider up to read it, but in the smallest window, where
// the panes are stacked, the request keeps enough height to be edited. Over the
// bottom panel there is less room than both panes need: they scroll, and the end
// of a send shows its response.
func TestStackedRequestKeepsItsHeight(t *testing.T) {
	for _, console := range []bool{false, true} {
		a := workspaceApp()
		a.addDocument(savedRequest{URL: "https://example.com/items?q=1"}, "")
		d := a.requestDocument
		d.requestPercent = responsePercent
		if console {
			a.toggleConsole()
		}
		tt := newTester(t, a.view, mainWindowMinWidth, mainWindowMinHeight)
		setLocale(t, tt, "en-US")
		step(tt)
		tt.Frame()
		if !a.requestSidesStacked() {
			t.Fatal("the panes are side by side")
		}
		top := a.editorReqPane.Bounds()
		if top.H < requestPaneMinHeight {
			t.Errorf("console %v: the request is %.0f high, want at least %d", console, top.H, requestPaneMinHeight)
		}
		d.composeWaiting = true
		step(tt)
		d.composeWaiting = false
		step(tt)
		tt.Frame()
		if moved := a.editorReqPane.Bounds().Y < top.Y; moved != console {
			t.Errorf("console %v: the end of a send scrolled the panes: %v", console, moved)
		}
	}
}

// The stacked inspector keeps its draggable divider, but the request side
// stops at the height its header, tab row and one row need. The split clamps
// the stored share every frame, whichever edge it is dragged toward.
func TestStackedInspectorSplitStopsAtTheRequestMinimum(t *testing.T) {
	a := workspaceApp()
	a.tablePercent = 44 // Leave enough height for both panes and the divider.
	a.picked = 0
	tt := newTester(t, a.view, 880, 1100)
	tt.Frame()
	tt.Frame()
	height := func() float32 {
		t.Helper()
		var top, divider ui.AccessInfo
		for _, info := range tt.AccessAll() {
			if info.Role != ui.RoleSplitter || info.Bounds.W <= 400 || info.Bounds.H > 6.5 {
				// A laid-out 6 pt divider can measure 6.00006.
				continue
			}
			if top.Bounds.H == 0 || info.Bounds.Y < top.Bounds.Y {
				top = info
			}
			if info.Bounds.Y > divider.Bounds.Y {
				divider = info
			}
		}
		if top.Bounds.H == 0 || divider.Bounds.H == 0 || top.Bounds.Y == divider.Bounds.Y {
			t.Fatalf("the stacked inspector has no request divider: %v", tt.Texts())
		}
		return divider.Bounds.Y - top.Bounds.Y
	}
	// The request's content sets a floor even when the share asks for less.
	a.inspect.percent = 1
	step(tt)
	tt.Frame()
	minimum := height()
	if minimum < requestPaneMinHeight {
		t.Fatalf("the request side is %.0f, below its %d pt minimum", minimum, requestPaneMinHeight)
	}
	// A larger share gives it more room, and returning to the smaller share
	// stops at the same floor rather than cutting its header or table.
	a.inspect.percent = 85
	step(tt)
	tt.Frame()
	if got := height(); got <= minimum+2 {
		t.Fatalf("a larger split share left the request at %.0f, want more than %.0f", got, minimum)
	}
	a.inspect.percent = 1
	step(tt)
	tt.Frame()
	if got := height(); got < minimum-1 || got > minimum+1 {
		t.Fatalf("the request returned to %.0f, want its %.0f pt minimum", got, minimum)
	}
}

func TestCaptureSelectionShowsListAndWindowFocus(t *testing.T) {
	// Expected colors are the design's Light/Dark values, not read from
	// uikit: the selected row is a wash of ink, 6% without the focus and 9%
	// with it. No bar marks its leading edge.
	looks := map[bool][2][3]int{
		false: {{233, 237, 232}, {226, 230, 225}},
		true:  {{30, 36, 32}, {37, 43, 38}},
	}
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := workspaceApp()
			a.appearance = appearanceOf(dark)
			tt := newTester(t, a.view, 1280, 800)
			if err := tt.Click("api.example.com/projects"); err != nil {
				t.Fatal(err)
			}
			check := func(focused bool) {
				t.Helper()
				table, ok := tt.Find("Captured requests")
				row, found := tt.Find("api.example.com/projects")
				if !ok || !found {
					t.Fatal("selected traffic row disappeared")
				}
				want := looks[dark][0]
				if focused {
					want = looks[dark][1]
				}
				im := tt.Image()
				y := int(row.Y + row.H/2)
				// Sample empty space at the row's end and its leading edge:
				// the selection is the same wash from edge to edge, not a
				// caret bar at the left.
				for _, sample := range []struct {
					name string
					x    int
				}{{"fill", int(table.X + table.W - 5)}, {"edge", int(table.X + 1)}} {
					pixel := im.RGBAAt(sample.x, y)
					for i, got := range [3]int{int(pixel.R), int(pixel.G), int(pixel.B)} {
						if got < want[i]-2 || got > want[i]+2 {
							t.Fatalf("focused=%t: %s pixel %v, want RGB %v", focused, sample.name, pixel, want)
						}
					}
				}
			}
			check(true)
			tt.SetFocused(false)
			check(false)
			tt.SetFocused(true)
			check(true)
			tt.Key(ui.Cmd, ui.KeyF)
			if !tt.Focused("Search traffic") {
				t.Fatal("search shortcut did not move focus out of the list")
			}
			check(false)
		})
	}
}

func TestCommandPaletteKeyboardAndDisabledActions(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	tt.Key(ui.Cmd, ui.KeyK)
	if !tt.Focused("Find command") {
		t.Fatal("palette search did not take focus")
	}
	tt.Type("Layout:")
	// Find the ranked position of the command, then navigate to it with
	// arrow keys: this proves Down picks a lower row, not just the top hit.
	ranked := a.paletteRankedResults("Layout:", a.actions())
	target := slices.IndexFunc(ranked.entries, func(entry paletteEntry) bool { return entry.label == "Layout: Stacked" })
	if target < 0 {
		t.Fatalf("Layout: Stacked is not ranked: %+v", paletteLabels(ranked.entries))
	}
	a.workbench.command = 0
	step(tt)
	for range target {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	if tt.HasText("Find command") {
		t.Fatal("executing a command did not close the palette")
	}
	// Check the visible effect on a wide window, not the command's storage.
	tt.Resize(1440, 860)
	tt.Frame()
	method, _ := tt.Find("Method")
	title, _ := tt.Find("Saved: List projects")
	if title.Y <= method.Y+100 {
		t.Fatalf("arrow navigation did not choose Layout: Stacked: layout %q, command %d, method %v, title %v", a.workbench.layout, a.workbench.command, method, title)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("not a command")
	if !tt.HasText("No matching commands") {
		t.Fatal("empty command results were not explained")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Advanced replay")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Find command") || tt.HasText("Replay requests") {
		t.Fatal("unavailable capture action executed in Requests workspace")
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Find command") {
		t.Fatal("Escape did not dismiss the palette")
	}
}

func TestCommandPaletteBreakActionAndCaptureContext(t *testing.T) {
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv = srv
	a.picked, a.pickedID = 0, a.flows[0].id
	a.restoreSelection()
	tt := newTester(t, a.view, 1280, 800)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Pause")
	a.workbench.command = 0
	tt.Frame()
	if !tt.HasText(locales.PauseOnMatchingRequests()) || tt.HasText("Break requests") {
		t.Fatalf("the palette did not name the break action: %q", tt.Texts())
	}
	if !tt.HasText("Capture #") || !tt.HasText("GET /projects") {
		t.Fatalf("the palette footer lost its capture context: %q", tt.Texts())
	}
	if !tt.HasText(locales.SelectHint()) || tt.HasText(locales.ChooseCommand()) {
		t.Fatalf("the palette footer still reads like a menu item: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	a.breakOn = true
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Stop")
	if !tt.HasText(locales.StopPausingRequests()) {
		t.Fatalf("the palette did not name the next break action: %q", tt.Texts())
	}
}

func TestKeyboardDebuggingLoopDoesNotSendThroughDialogsOrRepeatWhileWaiting(t *testing.T) {
	var sends atomic.Int32
	started, release := make(chan string, 2), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		started <- r.Method + " " + r.URL.Path
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "keyboard response")
	}))
	defer upstream.Close()
	defer close(release)
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.srv = srv
	a.flows[1].reqHeader = http.Header{"Accept": {"application/json"}}
	tt := newTester(t, a.view, 1100, 720)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("api.example.com")
	tt.Key(0, ui.KeyEnter)
	if !tt.Focused("Captured requests") {
		t.Fatal("search submission did not move focus to the request list")
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !tt.Focused("Request inspector") || !tt.HasText("POST https://api.example.com/login") {
		t.Fatal("list Enter did not inspect the focused request")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("Captured requests") {
		t.Fatal("inspector Escape did not restore list focus")
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	if !tt.Focused("URL") {
		t.Fatal("editing a capture did not focus the draft URL")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(upstream.URL + "/keyboard")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Compare with source")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Send a draft opened from Capture before comparing it with its source") {
		t.Fatal("unavailable comparison did not explain its prerequisite")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if sends.Load() != 0 || !tt.Focused("Find command") {
		t.Fatal("Enter or a shortcut through the palette sent a request")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("URL") {
		t.Fatal("dismissing the palette lost the editor's focus")
	}
	// The capture's tabs are one Tab stop away, and the arrows choose among
	// them.
	tab := func(label string) {
		t.Helper()
		for range 20 {
			if tt.Focused(label) {
				return
			}
			tt.Key(0, ui.KeyTab)
		}
		t.Fatalf("%s was not keyboard accessible", label)
	}
	tab("Request pane: Headers")
	tab("header key 1")
	tt.Key(ui.Cmd, ui.KeyEnter)
	select {
	case got := <-started:
		if got != "POST /keyboard" {
			t.Fatalf("sent the wrong draft: %s", got)
		}
	case <-time.After(time.Minute):
		t.Fatal("send never reached the server")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if !tt.HasText("Sending…") || sends.Load() != 1 {
		t.Fatal("in-flight send could be repeated")
	}
	release <- struct{}{}
	done := func() bool {
		return !tt.HasText("Sending…") && tt.HasText("Last sent · POST /keyboard") && tt.HasText(locales.DraftMatchesLastAttempt())
	}
	waitAppSignal(t, a, done, tt.Frame, func() string { return fmt.Sprintf("send did not complete once: %v", tt.Texts()) })
	if sends.Load() != 1 {
		t.Fatalf("send did not complete once: %v", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	if !tt.HasText("Left Capture #2") || !tt.HasText("Right Last sent") {
		t.Fatal("keyboard comparison did not show the exact source and send")
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.page != pageLive || a.query != "api.example.com" || !tt.HasText("POST https://api.example.com/login") || !tt.HasText("Original capture") {
		t.Fatal("keyboard return lost capture selection, filter or the original source")
	}
	tt.Key(ui.Cmd, ui.Key2)
	if !tt.HasText("Right Last sent") {
		t.Fatal("returning to the draft lost its comparison")
	}
}

func TestReplayTargetsAndUnavailableActionsAreConsistentAcrossEntries(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1100, 720)
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Shift, ui.KeyDown)
	tt.Key(ui.Cmd, ui.KeyR)
	if tt.HasText("Replay 2 requests") {
		t.Fatal("Cmd+R opened the advanced dialog instead of replaying once")
	}
	open := func(entry string) {
		t.Helper()
		switch entry {
		case "palette":
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Type("Advanced replay")
			tt.Key(0, ui.KeyEnter)
		case "row":
			if err := tt.RightClick("api.example.com/projects"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, "Advanced replay (2)…"); err != nil {
				t.Fatal(err)
			}
		case "toolbar":
			if err := tt.Click(locales.CaptureSelectionActions()); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, "Replay selected (2)…"); err != nil {
				t.Fatal(err)
			}
		}
		if !tt.HasText("Replay 2 requests") {
			t.Fatalf("%s did not target the whole selection: %v", entry, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
	}
	for _, entry := range []string{"palette", "row", "toolbar"} {
		open(entry)
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	if tt.HasText("Source: Capture") {
		t.Fatal("bulk edit silently chose a single request")
	}
	a.flows[1].kind = "connect"
	step(tt)
	tt.Key(ui.Cmd, ui.KeyR)
	if tt.HasText("Replay 2 requests") {
		t.Fatal("mixed tunnel selection silently replayed only the HTTP subset")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Advanced replay")
	if !tt.HasText("Choose HTTP requests only; tunnels and streams cannot be replayed") {
		t.Fatal("mixed selection did not explain why replay is unavailable")
	}
}

func TestNativeCommandsRespectModalScopeAndDraftCloseProtection(t *testing.T) {
	a := workspaceApp()
	menu := a.menu()
	tt := newTester(t, a.view, 1100, 720)
	// The menu's commands follow the model's clock: the first tick enables
	// them for the focus the window settled on.
	step(tt)
	choose := func(id string) {
		t.Helper()
		item := menu.ItemByID(id)
		if item == nil || !item.IsEnabled() {
			t.Fatalf("native command %s unavailable", id)
		}
		item.Click(item, nil)
		tt.Frame()
	}
	choose("flow.edit")
	if !tt.Focused("URL") {
		t.Fatal("native edit did not open the focused capture")
	}
	step(tt) // Publish the active tab's commands to the native menu.
	if item := menu.ItemByID("request.close"); !item.IsEnabled() {
		t.Fatal("the active capture draft should be closable")
	}
	choose("request.new")
	tt.Type("https://draft.example.com")
	choose("request.close")
	if !tt.HasText(locales.DontSave()) {
		t.Fatal("native close bypassed unsaved draft protection")
	}
	// A native callback queued before the focus changed must be rejected too.
	item := menu.ItemByID("request.new")
	item.Click(item, nil)
	tt.Frame()
	if len(a.documents) != 2 || !tt.HasText(locales.DontSave()) {
		t.Fatal("native command escaped the modal scope")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("URL") {
		t.Fatal("native close cancellation did not restore draft focus")
	}
}

func TestCaptureHostColumnSortsByHostNotScheme(t *testing.T) {
	a := workspaceApp()
	a.flows[0].host, a.flows[0].url = "a.test", "https://a.test/projects"
	a.flows[1].host, a.flows[1].url, a.flows[1].scheme = "z.test", "http://z.test/login", "http"
	tt := newTester(t, a.view, 1280, 800)
	for _, descending := range []bool{false, true} {
		if err := tt.Click("Host"); err != nil {
			t.Fatal(err)
		}
		first, ok := tt.Find("a.test/projects")
		second, found := tt.Find("z.test/login")
		if !ok || !found || (first.Y > second.Y) != descending {
			t.Fatalf("Host used URL scheme order: %v, %v; descending %t", first, second, descending)
		}
	}
}

func TestCaptureCompactLayoutKeepsSearchUsableAcrossEmptyResults(t *testing.T) {
	for _, width := range []int{960, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := workspaceApp()
			tt := newTester(t, a.view, float32(width), 800)
			first, _ := tt.Find("api.example.com/projects")
			second, _ := tt.Find("api.example.com/login")
			if second.Y-first.Y != 24 {
				t.Fatalf("traffic rows are not 24px: %v, %v", first, second)
			}
			search, _ := tt.Find("Search traffic")
			for _, label := range []string{"Protocol and content type: All", "Filters…", "Breakpoints", "More capture options"} {
				control, ok := tt.Find(label)
				if !ok || control.Y >= search.Y+search.H || control.Y+control.H <= search.Y {
					t.Fatalf("%s escaped the single toolbar row: %v", label, control)
				}
			}
			if err := tt.Click("Search traffic"); err != nil {
				t.Fatal(err)
			}
			tt.Type("no-match")
			if !tt.Focused("Search traffic") || !tt.HasText("No matching requests") || tt.HasText("Request inspector") {
				t.Fatal("empty results lost input focus or left the full inspector open")
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("login")
			if !tt.Focused("Search traffic") || len(a.visible) != 1 || !tt.HasText("POST https://api.example.com/login") {
				t.Fatal("search could not restore the table and matching inspector")
			}
			if err := tt.Click("More capture options"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, "Images"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("Remove condition: Images") || len(a.visible) != 0 {
				t.Fatal("the segmented control overwrote the menu-only Images condition")
			}
		})
	}
}

// The type chips must show their whole labels at the width the inspector
// leaves. A chip cut at the strip's edge is narrower than the same chip in a
// window with room for every type, which is how the JSON chip used to end in
// a sliver.
func TestCaptureTypeFilterIsNotCutOffByTheInspector(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !a.workbench.sideBySide {
		t.Fatal("the default 1280x800 window does not put the inspector beside the list")
	}
	strip, ok := tt.Find("Protocol and content type")
	if !ok {
		t.Fatal("the type filter is missing")
	}
	// A wider window draws the same chips whole: its width is what each one
	// needs, without measuring fonts by hand.
	wide := newTester(t, a.view, 1600, 800)
	wide.Frame()
	for _, name := range captureProtocols {
		label := "Protocol and content type: " + name
		chip, shown := tt.Find(label)
		full, whole := wide.Find(label)
		if !shown || !whole {
			t.Fatalf("type %s has no chip and no reachable control: %v", name, tt.Texts())
		}
		if chip.W < full.W-0.5 {
			t.Errorf("%s chip is %.1f px wide, needs %.1f for its label: %v", name, chip.W, full.W, chip)
		}
		if chip.X < strip.X || chip.X+chip.W > strip.X+strip.W {
			t.Errorf("%s chip %v is outside the type strip %v", name, chip, strip)
		}
	}
	// A list too narrow for the six chips folds them into one control. Every
	// kind stays reachable, including the ones the strip never showed.
	narrow := newTester(t, a.view, 520, 800)
	narrow.Frame()
	if narrow.HasText("Protocol and content type: JSON") {
		t.Fatal("a narrow list still draws the chip strip it cannot fit")
	}
	if err := narrow.Click("Protocol and content type: All"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(narrow, "Images"); err != nil {
		t.Fatal(err)
	}
	if want := slices.Index(captureKinds, "Images"); a.chip != want {
		t.Fatalf("compact type control chose %d, want %d", a.chip, want)
	}
}

func TestRequestCompactControlsKeepTemplateEditingAndCounts(t *testing.T) {
	for _, width := range []int{960, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := snapshotApp()
			a.addDocument(savedRequest{Method: "PATCH", URL: "https://例.test/{{path}}?tag=a&tag=b", HeaderList: []request.Field{
				{Name: "X-Tag", Value: "one"}, {Name: "X-Tag", Value: "two"}, {Name: "Accept", Value: "text/plain"},
				{Name: "X-Off", Value: "ignored", Disabled: true},
			}, Checks: request.Checks{Status: "201", Headers: "X-One: one\nX-Two: two", JSON: "/ok = true"}}, "")
			a.composeTab = composeTabHeaders
			tt := newTester(t, a.view, float32(width), 800)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			method, _ := tt.Find("Method")
			urlBox, _ := tt.Find("URL")
			send, _ := tt.Find("Send")
			if method.Y >= urlBox.Y+urlBox.H || send.Y >= urlBox.Y+urlBox.H {
				t.Fatal("method, URL and Send no longer share one row")
			}
			tab, ok := tt.Find("Request pane: Headers")
			number, found := tt.Find("3")
			if !ok || !found || number.X < tab.X || number.X+number.W > tab.X+tab.W || number.Y < tab.Y || number.Y+number.H > tab.Y+tab.H {
				t.Fatalf("Headers did not show its configured count: tab %v, number %v", tab, number)
			}
			// Checks is a view from More, and its count goes with it.
			choosePaneView(t, tt, "Request pane", "Checks 4")
			if a.composeTab != composeTabChecks {
				t.Fatal("the Checks view is not reachable from More")
			}
			click("Request pane: Headers")
			click("URL")
			tt.Key(ui.Cmd, ui.KeyA)
			raw := "https://例.test/中文/{{path}}?secret={{vault:token}}&unfinished={{name"
			tt.Type(raw)
			// Blur shows chips without replacing the input; the first
			// tab stays clear of the URL completion popup.
			click("Request pane: Params")
			click("URL")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(ui.Cmd, ui.KeyC)
			if tt.Clipboard() != raw {
				t.Fatal("URL chips changed Unicode, reference braces or incomplete input")
			}
			tt.Key(0, ui.KeyEnd)
			tt.Type("z")
			click("Active environment")
			click("Staging")
			click("URL")
			tt.Key(ui.Cmd, ui.KeyZ)
			if a.composeURL != raw || a.activeEnv != "Staging" || !tt.Focused("URL") {
				t.Fatal("environment selection or chip rendering lost native undo/focus")
			}
			a.requestDocument.setDebugSource(newDebugSource(a.flows[0]))
			a.response = &capture.Flow{Status: 201, Millis: 47, Bytes: 43, ResponseHeader: http.Header{"Content-Type": {"application/json"}, "X-Tag": {"first", "second"}}, ResponseBody: `{"id":73}`}
			a.composeTests = []request.TestResult{{Name: "Created", Pass: true}, {Name: "Active", Pass: false}}
			a.responseArrived()
			step(tt)
			// The response pane takes the room the divider gives up on the
			// next frame; its header is laid out in the one after that.
			tt.Frame()
			if _, ok := tt.Find("Response result"); !ok || !tt.HasText("201 Created") || !tt.HasText("47 ms") || !tt.HasText("43 B") {
				t.Fatalf("sent response lost its status or metadata: %q", tt.Texts())
			}
			choosePaneView(t, tt, "Response pane", "Console")
			if a.responseTab != resViewConsole {
				t.Fatal("the console view is not reachable from More")
			}
		})
	}
}

func TestRestoreLastMatchingCaptureFilters(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, filepath.Join(t.TempDir(), "views.json"))
	a.flows = nil
	for i := range 8 {
		f := flow{id: i + 1, method: "GET", host: "shop.test", path: "/items", status: 200}
		if i < 6 {
			f.respHeader = http.Header{"Content-Type": {"application/json"}}
		}
		if i < 2 {
			f.path = "/orders"
		}
		if i == 1 {
			f.host = "other.test"
		}
		a.flows = append(a.flows, f)
	}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1460, 974)
	check := func(want int) {
		t.Helper()
		step(tt)
		if len(a.visible) != want || want < 8 && !tt.HasText(locales.ShownOfCaptured(want, 8)) {
			t.Fatalf("want %d matches, got %d (%s)", want, len(a.visible), a.footerCountsText())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	check(8)
	click("JSON")
	check(6)
	click("Search traffic")
	tt.Type("orders")
	tt.Key(0, ui.KeyEnter)
	check(2)
	click("shop.test")
	check(1)
	click("Search traffic")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("request.path:orders AND response.status = 404")
	tt.Key(0, ui.KeyEnter)
	check(0)
	click(locales.RestoreMatchingFilters())
	check(1)
	if a.query != "orders" || a.filterStatus != "" || a.flows[a.visible[0]].id != 1 || !tt.HasText(locales.SourceCountScope()) {
		t.Fatal("restoring left a pending token or lost the matching scope")
	}
	click(locales.SaveFilter())
	step(tt)
	if !a.views.savedOpen || !strings.Contains(a.views.savedName, "orders") {
		t.Fatal("the sidebar did not offer to save the restored conditions")
	}
}

func TestFilterTokensRemoveOnlyTheirOwnCondition(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	a.query, a.filterStatus = "login", "4xx"
	a.filterTriage.Method = "POST"
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Remove condition: response.status:4xx"); err != nil {
		t.Fatal(err)
	}
	if a.query != "login" || !tt.HasText("Remove condition: request.method:POST") || tt.HasText("response.status:4xx") || len(a.visible) != 1 {
		t.Fatal("removing status cleared other conditions or left a stale token")
	}
	if err := tt.Click("Reset all"); err != nil {
		t.Fatal(err)
	}
	if len(a.visible) != 2 || a.query != "" || tt.HasText("request.method:POST") {
		t.Fatal("reset did not remove all capture conditions")
	}
	// Full-body conditions live on the view, not the URL search model.
	a.views.activeView().body = "projects"
	a.views.applyFilter(a)
	settle(t, a, &a.views)
	step(tt)
	if len(a.visible) != 1 {
		t.Fatal("body fixture did not narrow the view")
	}
	if err := tt.Click("Remove condition: body:projects"); err != nil {
		t.Fatal(err)
	}
	if len(a.visible) != 2 || a.filtersActive() {
		t.Fatal("body token did not remove the full-body search condition")
	}
}

// A pattern is written where the text is: slashes make a regular expression
// and * or ? a wildcard, so the field needs no mode to say which it is.
func TestCapturePatternSearchSyntax(t *testing.T) {
	for _, width := range []int{960, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := workspaceApp()
			tt := newTester(t, a.view, float32(width), 600)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			edit := func(text string) {
				t.Helper()
				click("Search traffic")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(text)
				tt.Frame()
			}
			edit(`/(projects|LOGIN)$/`)
			if len(a.visible) != 2 {
				t.Fatal("a case-insensitive regular expression did not apply")
			}
			edit(`response.status >= 400`)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			edit(`/projects/`)
			if a.query != "/projects/" || a.filterTriage.Expression != "response.status >= 400" || len(a.visible) != 0 {
				t.Fatalf("a pattern beside a chip: query %q, status %q", a.query, a.filterStatus)
			}
			click("Reset all")
			edit("/[/")
			tt.Key(0, ui.KeyEnter)
			if !tt.HasText("Invalid search pattern") || len(a.visible) != 0 || !tt.Focused("Search traffic") {
				t.Fatal("an invalid regular expression was not explained or stole editing focus")
			}
			edit("/LOGIN$/")
			if a.searchProblem != "" || len(a.visible) != 1 {
				t.Fatal("correcting the regular expression left a stale error or matcher")
			}
			edit("*/login")
			if len(a.visible) != 1 {
				t.Fatal("a wildcard did not match the whole host and path")
			}
			a.filterStatus = "4xx"
			step(tt)
			// A dialog chip must not overwrite the pattern.
			if err := clickChip(tt, "Edit condition: response.status:4xx"); err != nil {
				t.Fatal(err)
			}
			if !a.views.filterOpen || a.filterStatus != "4xx" || a.query != "*/login" {
				t.Fatalf("editing a condition: dialog %t, status %q, query %q", a.views.filterOpen, a.filterStatus, a.query)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			click("Reset all")
			if a.query != "" || a.filtersActive() || len(a.visible) != 2 {
				t.Fatal("reset did not clear the field")
			}
			a.flows = nil
			a.query = "/[/"
			a.applyFilter()
			step(tt)
			if !tt.HasText("Invalid search pattern") {
				t.Fatal("empty captures hid pattern validation behind the setup prompt")
			}
		})
	}
}

func TestQueryCommitsWholeExpression(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	tt.Type("response.status >= abc")
	tt.Frame()
	if a.queryProblem == "" || a.filterTriage.Expression != "" {
		t.Fatal("invalid input must stay editable")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	const source = `(request.method = GET OR request.method = POST) AND NOT request.path = /health AND response.status >= 400`
	tt.Type(source)
	tt.Frame()
	if a.query != source || fmt.Sprint(visibleIDs(a)) != "[2]" {
		t.Fatalf("preview: %q %v", a.query, visibleIDs(a))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.query != "" || conditionsOf(a).ruleExpression("") != source || conditionsOf(a).ruleExpression("extra") != "" || !tt.HasText("Remove condition: "+source) {
		t.Fatalf("query %q, triage %+v", a.query, a.filterTriage)
	}
	// A chip's text comes back exactly, ready to change and commit again.
	if err := clickChip(tt, "Edit condition: "+source); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.filterTriage.Expression != "" || a.query != source || !tt.Focused("Search traffic") {
		t.Fatalf("edit: status %q, query %q", a.filterStatus, a.query)
	}
}

func TestQueryResponseHeaderShortcut(t *testing.T) {
	a := workspaceApp()
	a.flows[0].respHeader.Set("Content-Type", "application/x-IMAGE")
	a.flows[1].reqHeader = http.Header{"Content-Type": {"image/jpeg"}}
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	const imageFilter = "response.header.Content-Type:image"
	tt.Frame()
	if !tt.HasText(imageFilter) {
		t.Fatal("missing image shortcut on open")
	}
	tt.Type("im")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("Remove condition: "+imageFilter) || fmt.Sprint(visibleIDs(a)) != "[1]" {
		t.Fatalf("query %q, header %q, visible %v", a.query, a.filterHeader, visibleIDs(a))
	}
}

func TestQueryExactHeaderCompletion(t *testing.T) {
	a := workspaceApp()
	a.flows[0].respHeader.Set("Content-Type", "application/json; charset=utf-8")
	a.flows[1].respHeader = http.Header{"Content-Type": {"application/json"}}
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	if err := tt.Click("Search traffic"); err != nil {
		t.Fatal(err)
	}
	tt.Type("response.header.Content-Type = js")
	tt.Frame()
	if err := tt.Click("response.header.Content-Type = application/json"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if fmt.Sprint(visibleIDs(a)) != "[2]" {
		t.Fatalf("exact completion matched %v", visibleIDs(a))
	}
}

func TestQueryRequestHeaderCompletion(t *testing.T) {
	a := workspaceApp()
	a.flows[1].reqHeader = http.Header{"Content-Type": {"application/json"}}
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	for _, label := range []string{"Search traffic", "request.header.", "request.header.Content-Type:", "request.header.Content-Type:json"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !tt.HasText("Remove condition: request.header.Content-Type:json") || fmt.Sprint(visibleIDs(a)) != "[2]" {
		t.Fatalf("query %q, header %q, visible %v", a.query, a.filterHeader, visibleIDs(a))
	}
}

func TestQueryAutocompleteCompletesKeysAndValuesWithoutTakingEnterOrDown(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	tt := newTester(t, a.view, 1280, 700)
	search := func() {
		t.Helper()
		if err := tt.Click("Search traffic"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
		tt.Frame()
	}
	// Enter must keep the original text even when it matches a shortcut.
	search()
	tt.Type("json")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.query != "json" || a.filterHeader != "" || !tt.Focused("Captured requests") {
		t.Fatalf("Enter after free text: query %q", a.query)
	}
	// Down chooses a field instead; its values follow immediately.
	search()
	tt.Type("sta")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.query != "response.status = " || !tt.HasText("response.status = 401") {
		t.Fatalf("key completion: query %q", a.query)
	}
	tt.Type("401")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.query != "" || a.filterTriage.Expression != "response.status = 401" {
		t.Fatalf("value completion: query %q, status %q", a.query, a.filterStatus)
	}
	// Values come from the capture, and a click takes one.
	search()
	tt.Type("client.app:b")
	tt.Frame()
	if err := tt.Click("client.app:Browser"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	const combined = "(response.status = 401) AND (client.app:Browser)"
	if a.query != "" || a.filterTriage.Expression != combined || fmt.Sprint(visibleIDs(a)) != "[2]" {
		t.Fatalf("clicked value: query %q, app %q, visible %v", a.query, a.filterTriage.Client, visibleIDs(a))
	}
	// A chip turned back into text leaves the caret after it.
	if err := clickChip(tt, "Edit condition: "+combined); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type(" AND request.path:login")
	tt.Frame()
	if a.query != combined+" AND request.path:login" || a.filterTriage.Expression != "" {
		t.Fatalf("edited chip: query %q, status %q", a.query, a.filterStatus)
	}
	// With no suggestions showing, Down still moves to the requests.
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("Captured requests") {
		t.Fatal("Down did not move to the requests")
	}
}

func TestConnectionDiagnosticsMatchTheTargetOriginAndKeepFilters(t *testing.T) {
	fake := &fakeSystemProxy{check: system.ProxyCheck{Status: system.ProxyMatches}}
	a := proxyTestApp(t, fake)
	a.diagnostics.demoRunning, a.diagnostics.demoAddr = true, "127.0.0.1:7890"
	a.flows = []flow{
		{id: 1, live: true, method: "CONNECT", scheme: "https", url: "https://API.example.com:443/", kind: "connect", status: 200},
		{id: 2, live: true, method: "GET", scheme: "https", url: "https://api.example.com/items", kind: "http", status: 502, reqHeaders: "Accept: */*", conn: conn{errorStage: "TCP", error: "fixture connection refused"}},
		{id: 3, live: false, method: "GET", scheme: "https", url: "https://api.example.com/imported", status: 200, reqHeaders: "Accept: */*"},
		{id: 4, live: true, method: "GET", scheme: "https", url: "https://api.example.com:8443/other-port", status: 200, reqHeaders: "Accept: */*"},
		{id: 5, live: true, method: "GET", scheme: "http", url: "http://api.example.com:443/other-scheme", status: 200},
	}
	a.views.init(a, "")
	a.query = "no-match"
	a.views.applyFilter(a)
	tt := newTester(t, a.view, 960, 600)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Connection diagnostics")
	tt.Key(0, ui.KeyEnter)
	settleProxy(t, a, tt)
	if err := tt.Click("Target URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("https://api.example.com/")
	// Imported (#3), other-port (#4) and other-scheme (#5) records are not
	// this origin's evidence; the latest live one (#2) is.
	if !tt.HasText("HTTP and HTTPS point at this app") || !tt.HasText("#2 · TCP failed") || tt.HasText("Waiting for a request") {
		t.Fatalf("wrong evidence: %q", tt.Texts())
	}
	clickInPage(t, tt, "Actual traffic")
	tt.Frame() // the step scrolls into view
	if !tt.HasText("fixture connection refused") || !tt.HasText("Possible causes · not confirmed") {
		t.Fatalf("failure not explained in place: %q", tt.Texts())
	}
	if status, ok := tt.Find("#2 · TCP failed"); ok {
		tt.MoveTo(ui.Point{X: status.X + status.W/2, Y: status.Y + status.H/2})
		tt.Advance(time.Second)
	}
	if !tt.HasText("2 live records for this origin, from any client.") {
		t.Fatalf("the status tip lost the origin count: %q", tt.Texts())
	}
	if fake.writes != 0 || a.deviceUI.gateway != nil {
		t.Fatal("opening diagnostics changed the proxy or exposed a device gateway")
	}
	// Inspecting hidden evidence must preserve the original filter tab.
	if err := tt.Click("Inspect #2"); err != nil {
		t.Fatal(err)
	}
	if a.pickedID != 2 || len(a.views.views) != 2 || a.views.views[0].query != "no-match" || a.page != pageLive {
		t.Fatal("inspecting evidence lost the old filter or selected other-origin traffic")
	}
}

func TestConnectionDiagnosticsEmptyAndInvalidTargetsDoNotClaimProxyFailure(t *testing.T) {
	a := workspaceApp()
	a.flows, a.visible = nil, nil
	a.systemProxy.read = func(target string) system.ProxyCheck {
		return system.ProxyCheck{Target: target, Status: system.ProxyOff}
	}
	tt := newTester(t, a.view, 960, 600)
	// Diagnostics is in Tools with the other setup entries.
	if err := tt.Click(locales.Manage()); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.Diagnostics()); err != nil {
		t.Fatal(err)
	}
	settleProxy(t, a, tt)
	if !tt.HasText("No system proxy is set") || !tt.HasText("Waiting for capture to start") {
		t.Fatalf("no-traffic state not explained: %q", tt.Texts())
	}
	for _, target := range []string{"not a URL", "ftp://example.com", "https://user:secret@example.com"} {
		if err := tt.Click("Target URL"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type(target)
		if !tt.HasText("Enter an HTTP or HTTPS URL without embedded credentials.") || tt.HasText("Actual traffic") {
			t.Fatalf("invalid target %q received a diagnosis", target)
		}
	}
	if err := tt.Click("All requests"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Target URL") || !tt.HasText("Capture is stopped") {
		t.Fatal("the sidebar did not return to the unchanged capture view")
	}
}

func TestExperimentWorkbenchComparesIndependentRunsAndReopensWithoutSending(t *testing.T) {
	a := workspaceApp()
	draft := savedRequest{Method: "POST", URL: "https://example.test/items", Body: "original"}
	for i, body := range []string{`{"value":1,"timestamp":10}`, `{"value":2,"timestamp":20}`} {
		draft.Body = fmt.Sprintf("attempt %d", i+1)
		if err := a.experiments.log.retain(snapshotExperiment(0, draft, "staging", request.Execution{Response: &capture.Flow{Method: "POST", URL: draft.URL, Status: 200, RequestBody: draft.Body, ResponseBody: body}}), experimentLimits{}); err != nil {
			t.Fatal(err)
		}
	}
	tt := newTester(t, a.view, 1440, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	copyText := func(label string) string {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Runs")
	tt.Key(0, ui.KeyEnter)
	click("Experiment #1")
	click("Set baseline")
	click("Experiment #2")
	click("Run actions")
	if err := chooseMenu(tt, "Compare with left"); err != nil {
		t.Fatal(err)
	}
	if got := copyText("Old text"); got != `{"value":1,"timestamp":10}` {
		t.Fatalf("old run = %q", got)
	}
	if got := copyText("New text"); got != `{"value":2,"timestamp":20}` {
		t.Fatalf("new run = %q", got)
	}
	click("Ignore JSON keys")
	tt.Type("timestamp")
	if got := copyText("Old text"); got != `{"value":1}` {
		t.Fatalf("filtered old run = %q", got)
	}
	if got := copyText("New text"); got != `{"value":2}` {
		t.Fatalf("filtered new run = %q", got)
	}
	click("Experiment #1")
	click("Recorded result")
	if got := copyText("Experiment result"); !strings.Contains(got, `"timestamp":10`) {
		t.Fatal("comparison rewrote the original snapshot")
	}
	click("Open as draft")
	if !tt.HasText("Recorded run #1") || a.composeWaiting || a.composeBody != "attempt 1" || a.response.ResponseBody != `{"value":1,"timestamp":10}` {
		t.Fatal("opening a historical run sent it, chose the wrong snapshot, or lost its result")
	}
}

func TestRunRecordTabsRemainReadableAtMinimumWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := snapshotApp()
		a.appearance = appearanceOf(dark)
		snapshotRuns(a)
		wide := newTester(t, a.view, 1280, 800)
		full, ok := wide.Find("Variables")
		if !ok {
			t.Fatal("missing variables tab")
		}
		tt := newTester(t, a.view, 960, 800)
		for _, label := range []string{"Run status", "Run source"} {
			bounds, ok := tt.Find(label)
			if !ok || bounds.W < 24 || bounds.X < 0 || bounds.X+bounds.W > 960 {
				t.Fatalf("dark=%t: history filter unavailable at minimum width: %s %v", dark, label, bounds)
			}
		}
		last, ok := tt.Find("Variables")
		if !ok || last.W < full.W || last.X+last.W > 948 {
			t.Fatalf("dark=%t: final tab clipped at minimum width: %v, full=%v", dark, last, full)
		}
		if err := tt.Click("Variables"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText("baseUrl") || len(a.documents) != 0 {
			t.Fatal("variables tab lost its snapshot or opened a draft")
		}
		if err := tt.Click("Console"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText("Created project 73") {
			t.Fatal("console tab lost retained output")
		}
	}
}

func TestExperimentDraftCheckpointRestoresUnsavedEditsAndCloseFlushes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "experiments.json")
	a := workspaceApp()
	a.loadExperiments(path)
	a.addDocument(savedRequest{Name: "Draft A", Method: "POST", URL: "https://example.test/a", Body: "unsaved body"}, "")
	a.addDocument(savedRequest{Name: "Draft B", Method: "GET", URL: "https://example.test/b"}, "")
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.test/edited")
	// Closing immediately, without waiting for the debounce, must save the last edit.
	a.experiments.close()
	b := workspaceApp()
	b.loadExperiments(path)
	defer b.experiments.close()
	if len(b.documents) != 2 || b.documents[0].composeBody != "unsaved body" || b.composeURL != "https://example.test/edited" || !b.documents[0].dirty() || b.composeWaiting {
		t.Fatal("restart lost drafts/active tab/dirty state or sent a request")
	}
	if len(b.experiments.log.Records) != 0 {
		t.Fatal("restoring drafts invented an experiment")
	}
}

func TestCaptureFacetsIntersectAndResetOnlyTheActiveView(t *testing.T) {
	a := workspaceApp()
	a.flows = append(a.flows,
		flow{id: 3, method: "GET", host: "other.test", path: "/other", process: "Browser", status: 401},
		flow{id: 4, method: "GET", host: "api.example.com", path: "/cli", process: "CLI", status: 401},
	)
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	// Sources shows one of the two lists at a time: the switch above it
	// chooses which.
	a.sourcesApps = true
	step(tt)
	click("Browser")
	a.sourcesApps = false
	step(tt)
	click("api.example.com")
	if got := fmt.Sprint(visibleIDs(a)); got != "[1 2]" {
		t.Fatalf("app and host did not intersect: %s", got)
	}
	if err := tt.RightClick("api.example.com/login"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Filter captures", "Status: 401"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(visibleIDs(a)); got != "[2]" {
		t.Fatalf("row filter replaced a facet: %s", got)
	}
	if err := clickChip(tt, "Remove condition: client.app:Browser"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(visibleIDs(a)); got != "[2 4]" || a.filterTriage.Host != "api.example.com" || a.filterStatus != "401" {
		t.Fatalf("removing app changed other conditions: %s", got)
	}
	click("New view")
	// A URL-only condition must also make the overflow reset available.
	a.query = "other"
	step(tt)
	click("More capture options")
	if err := chooseMenu(tt, "Reset all conditions"); err != nil {
		t.Fatal(err)
	}
	if len(a.visible) != 4 || a.filtersActive() {
		t.Fatal("overflow reset did not clear the URL-only condition")
	}
	click("Capture view: " + a.views.label(0))
	if got := fmt.Sprint(visibleIDs(a)); got != "[2 4]" {
		t.Fatalf("reset modified the other view: %s", got)
	}
	a.filterStatus = "503"
	step(tt)
	if !tt.HasText("No matching requests") {
		t.Fatal("empty intersection has no filter recovery state")
	}
	click("Show all requests")
	if len(a.visible) != 4 || a.filtersActive() {
		t.Fatal("empty-result reset left hidden conditions")
	}
}

func TestHeaderContextFilterUsesEitherSideContainsWithoutLeakingCredentials(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader = http.Header{"X-Format": {"text", "JSON"}, "X-Api-Key": {"private-fixture"}}
	a.flows[1].respHeader = http.Header{"X-Format": {"application/json; charset=utf-8"}}
	a.flows = append(a.flows, flow{id: 3, host: "other.test", respHeader: http.Header{"X-Format": {"text/plain"}}})
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	// The inspector's panes take their widths from the first layout; a
	// second frame lays the header cells out to click.
	tt.Frame()
	if err := tt.RightClick("X-Api-Key"); err != nil {
		t.Fatal(err)
	}
	// Inspect only the menu overlay, not the header value behind it.
	_, menu, found := strings.Cut(strings.Join(tt.Texts(), "\n"), "Matches request or response headers\n")
	if !found || !strings.Contains(menu, "Credential values are not added to filters") {
		t.Fatalf("credential filter menu did not open: %s", menu)
	}
	if strings.Contains(menu, "private-fixture") || strings.Contains(menu, "Contains value") {
		t.Fatalf("credential escaped into the filter menu: %s", menu)
	}
	if err := chooseMenu(tt, "Header exists: X-Api-Key"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(visibleIDs(a)); got != "[1]" || a.filterHeader != "X-Api-Key" {
		t.Fatalf("header existence filter = %q, rows %s", a.filterHeader, got)
	}
	a.filterHeader = ""
	a.applyFilter()
	step(tt)
	if err := tt.RightClick("X-Format"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Contains value 2: JSON"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(visibleIDs(a)); got != "[1 2]" {
		t.Fatalf("header condition did not use case-insensitive contains on both sides: %s", got)
	}
}

func TestSendCancellationKeepsTheSentSnapshotAndDoesNotRetry(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
		}
		fmt.Fprint(w, "finished")
	}))
	defer upstream.Close()
	defer close(release)
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.addDocument(savedRequest{Name: "Slow checkout", Method: "POST", URL: upstream.URL + "/checkout", Body: "original"}, "")
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Minute):
		t.Fatal("send never reached upstream")
	}
	// Editing is allowed while sending; cancellation belongs to the snapshot,
	// not these new edits, and repeated shortcuts must not send a second POST.
	if err := tt.Click("URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(upstream.URL + "/unsent")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if err := tt.Click("Cancel send"); err != nil {
		t.Fatal(err)
	}
	guard := time.NewTimer(time.Minute)
	defer guard.Stop()
	for a.composeWaiting {
		select {
		case <-guard.C:
			t.Fatal("cancel did not finish")
		default:
		}
		tt.Frame()
		runtime.Gosched()
	}
	if !tt.HasText("Cancelled") || tt.HasText("Not sent yet") || hits.Load() != 1 {
		t.Fatalf("cancel state or duplicate-send protection failed: %v; hits %d", tt.Texts(), hits.Load())
	}
	if tt.HasText("Edit the draft and send again.") || tt.HasText("context canceled") || !tt.HasText("The server may still be processing") {
		t.Fatalf("cancellation was presented as an editable request failure: %q", tt.Texts())
	}
	if err := tt.Click("Technical details"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("context canceled") {
		t.Fatal("cancellation technical evidence was lost")
	}
	if a.composeURL != upstream.URL+"/unsent" {
		t.Fatal("cancelling overwrote in-flight edits")
	}
	a.openSendHistory(a.requestDocument)
	step(tt)
	if !tt.HasText("Cancelled") || !tt.HasText("Experiment #1") {
		t.Fatal("a sourceless cancelled send was not retained in send history")
	}
	if err := tt.Click("Open as draft"); err != nil {
		t.Fatal(err)
	}
	if a.composeURL != upstream.URL+"/checkout" || a.documents[0].composeURL != upstream.URL+"/unsent" || !tt.HasText("Cancelled") || tt.HasText("Not sent yet") || hits.Load() != 1 {
		t.Fatalf("history restoration sent or replaced edits: %v", tt.Texts())
	}
	// An independent draft using the identical URL must not inherit this
	// cancelled attempt. A pre-script failure records it without another POST.
	a.addDocument(savedRequest{Name: "Independent checkout", Method: "POST", URL: upstream.URL + "/checkout", Pre: `throw new Error("not ready")`}, "")
	step(tt)
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	for a.composeWaiting {
		select {
		case <-guard.C:
			t.Fatal("independent attempt did not finish")
		default:
		}
		tt.Frame()
		runtime.Gosched()
	}
	a.openSendHistory(a.requestDocument)
	step(tt)
	if _, found := tt.Find("Experiment #1"); found || !tt.HasText("Pre-request script failed") || hits.Load() != 1 {
		t.Fatal("same URL mixed independent send histories")
	}
}

func TestRequestsWorkspaceDoesNotCreateUnrequestedDrafts(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd, ui.Key2)
	if !tt.HasText("Open a saved request or create a new one") {
		t.Fatal("the workspace shortcut silently created an empty draft")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Key(ui.Cmd, ui.Key2)
	if !tt.HasText("Open a saved request or create a new one") {
		t.Fatal("entering Requests silently created an empty draft")
	}
	click("List projects")
	if tt.HasText("Unsaved requests") {
		t.Fatal("opening a saved request left an automatic blank draft")
	}
	click("New request")
	click("List projects")
	tt.Frame()
	click("Unsaved: Untitled request")
	if readField(t, tt, "URL") != "https://" {
		t.Fatal("opening a saved request discarded a user-created blank draft")
	}
	click("URL")
	tt.Key(0, ui.KeyEnd)
	tt.Type("http://localhost:8081/typed")
	if got := readField(t, tt, "URL"); got != "http://localhost:8081/typed" {
		t.Fatalf("typing a full URL after the prefilled scheme gave %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.test/unsaved")
	tt.Key(ui.Cmd, ui.Key1)
	tt.Key(ui.Cmd, ui.Key2)
	if readField(t, tt, "URL") != "https://example.test/unsaved" {
		t.Fatal("workspace shortcut lost the edited draft")
	}
}

func TestSendResultsSeparateFailuresAndLinkTheExactAttempt(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/502" {
			w.WriteHeader(502)
		}
		fmt.Fprint(w, "vscroxy: fixture response, not evidence of a network error")
	}))
	defer upstream.Close()
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadURL := "http://" + dead.Addr().String()
	dead.Close()
	for _, tc := range []struct {
		name, outcome  string
		request        savedRequest
		wire, snapshot bool
	}{
		{"setup", "Request setup failed", savedRequest{Method: "GET", URL: "bad-url"}, false, false},
		{"pre-script", "Pre-request script failed", savedRequest{Method: "GET", URL: upstream.URL, Pre: `throw new Error("before sending")`}, false, false},
		{"http", "HTTP error response", savedRequest{Method: "GET", URL: upstream.URL + "/502"}, true, false},
		{"network", "Network error", savedRequest{Method: "GET", URL: deadURL}, true, false},
		{"checks", "Checks failed", savedRequest{Method: "POST", URL: upstream.URL, Body: "draft-only-body", Pre: `pm.request.body.raw = "actual-sent-body"; pm.request.headers.upsert("X-Prepared", "yes")`, Checks: request.Checks{Status: "201"}}, true, true},
		{"post-script", "Post-response script failed", savedRequest{Method: "GET", URL: upstream.URL, Post: `throw new Error("after response")`}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.flows = []flow{{id: 900, method: "GET", url: tc.request.URL, host: "source.test", status: 200}}
			a.applyFilter()
			a.srv = requestProxy(t)
			a.addDocument(tc.request, "")
			tt := newTester(t, a.view, 960, 600)
			if err := tt.Click("Send"); err != nil {
				t.Fatal(err)
			}
			guard := time.NewTimer(time.Minute)
			defer guard.Stop()
			for a.composeWaiting {
				select {
				case <-guard.C:
					t.Fatal("send did not finish")
				default:
				}
				tt.Frame()
				runtime.Gosched()
			}
			if tc.wire {
				select {
				case f := <-a.srv.Flows():
					a.pending = append(a.pending, f)
				case <-guard.C:
					t.Fatal("missing wire evidence")
				}
				tt.Frame()
			}
			if !tt.HasText(tc.outcome) || tt.HasText("Not sent yet") {
				t.Fatalf("wrong attempt state: %q", tt.Texts())
			}
			if tc.name == "http" && tt.HasText("Network error") || tc.name == "network" && tt.HasText("HTTP error response") {
				t.Fatalf("network and upstream HTTP502 mixed: %q", tt.Texts())
			}
			if tc.name == "network" && tt.HasText("502 · proxy response") || tc.name == "http" && !tt.HasText("502 Bad Gateway") {
				t.Fatalf("response origin is ambiguous: %q", tt.Texts())
			}
			a.openSendHistory(a.requestDocument)
			step(tt)
			if !tt.HasText(tc.outcome) {
				t.Fatal("history lost the outcome")
			}
			if !tc.snapshot {
				return
			}
			if err := tt.Click("Sent request"); err != nil {
				t.Fatal(err)
			}
			text := readField(t, tt, "Sent request snapshot")
			if !strings.Contains(text, "actual-sent-body") || !strings.Contains(text, "X-Prepared: yes") || strings.Contains(text, "draft-only-body") {
				t.Fatalf("history confused editable draft and prepared request: %s", text)
			}
			if err := tt.Click("Close"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("URL"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(upstream.URL + "/unsent")
			if !tt.HasText("Draft changed · not sent") {
				t.Fatal("old response was attributed to current edits")
			}
			if err := tt.Click("Last send details"); err != nil {
				t.Fatal(err)
			}
			if readField(t, tt, "Last sent draft URL") != "POST "+upstream.URL || !tt.HasText("Draft changed · not sent") {
				t.Fatalf("expanded provenance lost the original URL or the unsent warning: %q", tt.Texts())
			}
			if err := tt.Click("Last send details"); err != nil {
				t.Fatal(err)
			}
			if tt.HasText("Last sent draft URL") || readField(t, tt, "URL") != upstream.URL+"/unsent" {
				t.Fatal("collapsing provenance changed the draft or left the detail open")
			}
			if err := tt.Click("Response pane: Timing"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("Timing waterfall") {
				t.Fatal("this send's request-local timing was not shown inline: ", tt.Texts())
			}
			if err := tt.Click("Inspect timing in Capture"); err != nil {
				t.Fatal(err)
			}
			if !a.page.capture() || a.pickedID == 900 || !tt.HasText("Timing waterfall") {
				t.Fatalf("timing target: page %d, capture %d, tab %d", a.page, a.pickedID, a.inspect.tab[1])
			}
		})
	}
}

// The collection's menu opens its read-only documentation with the folder's
// Markdown and each request's method, URL and description.
func TestCollectionDocumentationView(t *testing.T) {
	a := workspaceApp()
	a.folders = []request.Folder{{Path: "Workspace/API", Description: "## Workspace API\n\nEndpoints for **projects**."}}
	a.requests[0].Description = "Lists projects."
	tt := newTester(t, a.view, 960, 600)
	showCollections(t, tt)
	if err := tt.Click("Collection actions: Workspace/API"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "View documentation…"); err != nil {
		t.Fatal(err)
	}
	if !a.docsOpen || a.docsPath != "Workspace/API" {
		t.Fatalf("documentation = %v %q", a.docsOpen, a.docsPath)
	}
	if !tt.HasText("Documentation · Workspace/API") || !tt.HasText("Lists projects.") || !tt.HasText("https://api.example.com/projects") {
		t.Fatalf("documentation view lacks its content: %v", tt.Texts())
	}
	tt.Click("Close")
	if a.docsOpen {
		t.Fatal("Close left the documentation view open")
	}
}

// The Docs and Settings tabs edit the request itself, and Save writes both to
// the library.
func TestRequestDocsAndSettingsSave(t *testing.T) {
	a := libraryApp(t)
	a.requests = []savedRequest{{ID: "one", Name: "One", Collection: "Docs", Method: "GET", URL: "https://example.com"}}
	a.openSaved(a.requests[0].key())
	a.composeTab = composeTabDocs
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Request description"); err != nil {
		t.Fatal(err)
	}
	tt.Type("## Notes\n\nWhat it does.")
	choosePaneView(t, tt, "Request pane", "Settings")
	if err := tt.Click("Verify TLS certificate"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Follow redirects"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if a.requests[0].Description != "## Notes\n\nWhat it does." {
		t.Fatalf("description = %q", a.requests[0].Description)
	}
	if p := a.requests[0].Settings.VerifyTLS; p == nil || *p {
		t.Fatalf("verify TLS = %v, want off", p)
	}
	if p := a.requests[0].Settings.FollowRedirects; p == nil || *p {
		t.Fatalf("follow redirects = %v, want off", p)
	}
	loaded, err := loadLibraryRequests(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Description != a.requests[0].Description || loaded[0].Settings.VerifyTLS == nil || *loaded[0].Settings.VerifyTLS {
		t.Fatalf("saved request = %+v", loaded)
	}
}

// A collection's Request defaults tab saves the transport values requests
// under it inherit.
func TestFolderRequestDefaultsSave(t *testing.T) {
	a := libraryApp(t)
	a.folders = []request.Folder{{Path: "Docs"}}
	a.openFolder("Docs")
	a.folderUI.tab = 4
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Verify TLS certificate"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	if len(a.folders) != 1 || a.folders[0].Settings.VerifyTLS == nil || *a.folders[0].Settings.VerifyTLS {
		t.Fatalf("folders = %+v, want TLS verification off", a.folders)
	}
}

// A change made inside the write gap is not dropped: the app asks for a frame
// once the gap passes, and writes it then. Before, the change waited for
// something else to move the window and was lost when nothing did.
func TestSettingsChangeInsideTheWriteGapIsWrittenLater(t *testing.T) {
	a := workspaceApp()
	a.quitOnMain = func(fn func()) { fn() }
	clock := async.NewFakeClock()
	a.settingsClock = clock
	dir := t.TempDir()
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.saved = a.currentSettings()
	// A write just went out, on the clock the gap and the scheduler share.
	a.lastSave = clock.Now()
	a.sidebarWidth = 300
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	data, err := os.ReadFile(a.settingsPath)
	if err == nil && strings.Contains(string(data), "\"sidebarWidth\":300") {
		t.Fatal("the change was written inside the gap")
	}
	// The remaining gap passes: the scheduler asks the app for the frame that
	// writes the change, as the window's own Update does in the app.
	a.lastSave = clock.Now().Add(-time.Second)
	watchApp(a)
	clock.Advance(settingsWriteGap + time.Second)
	waitAppSignal(t, a, func() bool {
		data, err := os.ReadFile(a.settingsPath)
		return err == nil && strings.Contains(string(data), "\"sidebarWidth\":300")
	}, tt.Frame, func() string { return "the change inside the gap never reached the file" })
}

func TestFlushSettingsWritesWhatTheGapHeldBack(t *testing.T) {
	a := workspaceApp()
	a.quitOnMain = func(fn func()) { fn() }
	clock := async.NewFakeClock()
	a.settingsClock = clock
	dir := t.TempDir()
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.saved = a.currentSettings()
	a.lastSave = clock.Now()
	a.sidebarWidth = 310
	a.persistSettings()
	if _, err := os.Stat(a.settingsPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the change was written inside the gap")
	}
	a.flushSettings()
	data, err := os.ReadFile(a.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\"sidebarWidth\":310") {
		t.Fatalf("quitting lost the change the gap held back: %s", data)
	}
}

// Text that carries a credential goes to the clipboard as concealed, so a
// clipboard manager keeps it out of its history; ordinary text does not.
func TestCopyConcealsWhatCarriesACredential(t *testing.T) {
	for text, want := range map[string]bool{
		"GET / HTTP/1.1\r\nAuthorization: Bearer abc\r\n\r\n": true,
		"GET / HTTP/1.1\r\nCookie: sid=1\r\n\r\n":             true,
		`{"access_token":"abc"}`:                              true,
		"-----BEGIN PRIVATE KEY-----\nabc\n":                  true,
		"GET / HTTP/1.1\r\nAccept: */*\r\n\r\n":               false,
		`{"name":"example"}`:                                  false,
	} {
		if got := looksSecret(text); got != want {
			t.Fatalf("looksSecret(%q) = %t, want %t", text, got, want)
		}
	}
}

// A selected event that the ring drops comes back as -1 from the list: the
// detail goes to the newest event still there, not back to the oldest one.
func TestAnEvictedEventSelectsTheNewestOneLeft(t *testing.T) {
	for _, c := range []struct {
		selected, n, want int
	}{
		{-1, 4, 3}, // the selected key went away
		{0, 4, 0},  // the first event stays chosen
		{3, 4, 3},  // the last event stays chosen
		{4, 4, 3},  // past the end
	} {
		selected := c.selected
		settleEvent(&selected, c.n)
		if selected != c.want {
			t.Fatalf("settleEvent(%d, %d) = %d, want %d", c.selected, c.n, selected, c.want)
		}
	}
}

// Dragging a column and letting go writes the layout without anything else
// happening: the table reports the change, the app copies it back then, and the
// settings are written even though no other frame follows.
func TestColumnDragIsSavedWithoutAnotherEvent(t *testing.T) {
	a := workspaceApp()
	a.quitOnMain = func(fn func()) { fn() }
	clock := async.NewFakeClock()
	a.settingsClock = clock
	dir := t.TempDir()
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.saved = a.currentSettings()
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	if len(a.columns.Widths) != 0 {
		t.Fatalf("layout before the drag = %+v", a.columns)
	}
	// Drag the Status column's right edge, as the pointer does.
	header, ok := tt.Find("Status")
	if !ok {
		t.Fatal(tt.Texts())
	}
	x, y := header.X+header.W-1, header.Y+header.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 30, Y: y})
	tt.Release(ui.Point{X: x + 30, Y: y})
	tt.Frame()
	if got := a.columns.Widths["status"]; got <= header.W {
		t.Fatalf("the dragged width was not copied back: %v (was %v)", a.columns.Widths, header.W)
	}
	// The scheduled write runs once the write gap passes; the scheduler wakes
	// the app for the frame that does it, with no further event.
	a.lastSave = clock.Now().Add(-time.Second)
	watchApp(a)
	clock.Advance(settingsWriteGap + time.Second)
	waitAppSignal(t, a, func() bool {
		data, err := os.ReadFile(a.settingsPath)
		return err == nil && strings.Contains(string(data), `"status":`)
	}, tt.Frame, func() string { return "the dragged width never reached the file" })
}

// A pointer move costs one frame and no more: the tester draws a frame for
// it, and a hover over the sidebar or the toolbar costs that frame plus the
// tip it may reveal. What this catches is a hover that asks for frames of its
// own, as an animation would.
func TestAPointerMoveCostsOneFrame(t *testing.T) {
	a := workspaceApp()
	for i := range 1000 {
		a.flows = append(a.flows, flow{id: 100 + i, at: time.Now().Add(time.Duration(i) * time.Millisecond), host: "example.test", method: "GET", status: 200, path: "/x"})
	}
	a.recount()
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	before := tt.Stats()
	moved := 0
	for _, label := range []string{"All requests", "Errors", "Slow", "Pinned"} {
		if r, ok := tt.Find(label); ok {
			tt.MoveTo(ui.Point{X: r.X + 10, Y: r.Y + r.H/2})
			moved++
		}
	}
	if moved == 0 {
		t.Fatal(tt.Texts())
	}
	// A hover may also lay out the tip it reveals, one frame more than the
	// hover's own.
	if got := tt.Stats().Frames - before.Frames; got > 2*moved {
		t.Fatalf("%d hovers ran %d frames, more than the %d a hover and its tip cost", moved, got, 2*moved)
	}
}

// The icon cache asks the desktop once per path: a table of a thousand rows
// from one app must not read the file icon a thousand times.
func TestAppIconsAreLookedUpOncePerPath(t *testing.T) {
	a := workspaceApp()
	lookups := 0
	a.iconLookup = func(string) ([]byte, bool) { lookups++; return nil, false }
	a.clientIcon("curl", "/usr/bin/curl")
	a.clientIcon("curl", "/usr/bin/curl")
	a.clientIcon("curl", "/usr/bin/curl")
	if lookups != 1 {
		t.Fatalf("the icon was looked up %d times for one path, want once", lookups)
	}
}

// rowCenter is where a table row is drawn: the header sits above the rows, and
// every row is one line high.
func rowCenter(table ui.Rect, row int) (float32, float32) {
	// The 32-point header, then the middle of each 24-point row: a click on
	// the boundary between two rows belongs to neither.
	return table.X + 300, table.Y + 32 + float32(row)*24 + 12
}

// The row the inspector shows is the row a person is reading, so the table
// draws it as chosen. MyGo paints a table's chosen rows from the selection set
// it is given, not from the row the keys move from, and the app picks the first
// arrival itself: without the two in step, the inspected row looked like every
// other one.
func TestTheInspectedRowIsTheChosenRow(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if writes := tt.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("writes while building the table: %v", writes)
	}
	table, ok := tt.Find("Captured requests")
	if !ok {
		t.Fatal("no table")
	}
	if !a.chosen.Has(a.pickedID) {
		t.Fatalf("the inspected row %d is not chosen: %d chosen", a.pickedID, a.chosen.Len())
	}
	im := tt.Image()
	x, picked := rowCenter(table, 0)
	_, other := rowCenter(table, 1)
	if im.RGBAAt(int(x), int(picked)) == im.RGBAAt(int(x), int(other)) {
		t.Fatal("the inspected row is drawn like the one below it")
	}
}

func TestInspectorFollowsSameSizeSelection(t *testing.T) {
	a := workspaceApp()
	a.flows = append(a.flows, flow{id: 3, status: 200, method: "GET", host: "example.com", path: "/third"})
	galleryAnalysis(a)
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if _, ok := tt.Find(locales.ErrorsCount(1)); !ok {
		t.Fatal("expected the summary to include the failed login")
	}
	a.chosen.Replace(1, 3)
	tt.Frame()
	if _, ok := tt.Find(locales.ErrorsCount(0)); !ok {
		t.Fatal("the summary still shows the previous selection")
	}
}

// A filter that hides the chosen row leaves the inspector on a neighbour, and
// the table marks that neighbour: the choice follows the row.
func TestAFilterMovesTheChoiceToTheRowLeft(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("login")
	tt.Key(0, ui.KeyEnter)
	if a.pickedID != 2 {
		t.Fatalf("the filter left the inspector on %d, want the surviving request", a.pickedID)
	}
	if !a.chosen.Has(2) || a.chosen.Len() != 1 {
		t.Fatalf("the choice did not follow the row: %d chosen, holds 2: %v", a.chosen.Len(), a.chosen.Has(2))
	}
}

// A choice the user widened is what bulk actions see, and the footer says so
// only then: one chosen row is the row being read, not a bulk choice.
func TestAWidenedChoiceStaysChosen(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	table, ok := tt.Find("Captured requests")
	if !ok {
		t.Fatal("no table")
	}
	x, first := rowCenter(table, 0)
	_, second := rowCenter(table, 1)
	tt.ClickAt(ui.Point{X: x, Y: first})
	tt.Frame()
	if got := a.footerCountsText(); got != "" {
		t.Fatalf("one chosen row reads as a bulk choice: %q", got)
	}
	tt.HoldModifiers(ui.Shift)
	tt.ClickAt(ui.Point{X: x, Y: second})
	tt.HoldModifiers(0)
	tt.Frame()
	if a.chosen.Len() != 2 || !a.chosen.Has(1) || !a.chosen.Has(2) {
		t.Fatalf("Shift-click chose %d rows, holds 1 and 2: %v %v", a.chosen.Len(), a.chosen.Has(1), a.chosen.Has(2))
	}
	if !tt.HasText("2 of 2 selected") {
		t.Fatalf("the footer does not count a bulk choice: %q", tt.Texts())
	}
}

// The traffic list is where the keys go in LIVE: the window's own column takes
// the focus on launch, and the arrows did nothing until the list was clicked.
func TestTheTrafficListTakesTheKeysOnLaunch(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.Focused("Captured requests") {
		t.Fatal("the traffic list does not have the keys on launch")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if f, ok := a.current(); !ok || f.id != 2 {
		t.Fatalf("the arrow key did not move the inspector: %+v", f)
	}
	if !a.chosen.Has(2) || a.chosen.Len() != 1 {
		t.Fatalf("the moved row is not the choice: %d chosen", a.chosen.Len())
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if f, ok := a.current(); !ok || f.id != 1 {
		t.Fatalf("the arrow key did not move back: %+v", f)
	}
}

// Escape in the search field takes back what was typed, as in a filter field
// elsewhere: the chips, the view and the focus stay.
func TestEscapeClearsTheSearchText(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("login")
	tt.Frame()
	if a.query != "login" || !tt.HasText("1 of 2") {
		t.Fatalf("the search did not narrow the list: %q", a.query)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query != "" || a.footerCountsText() != "" {
		t.Fatalf("Escape left the search in place: %q", a.query)
	}
	if !tt.Focused("Search traffic") {
		t.Fatal("Escape moved the keys out of the search field")
	}
}

// ⌘D opens a copy of the request being edited, as the ⋯ menu's Duplicate does.
func TestDuplicateOpensACopyOfTheRequest(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	showCollections(t, tt)
	tt.Frame()
	if err := tt.Click("List projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	opened := a.requestDocument
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	d := a.requestDocument
	if d == nil || d == opened || a.page != pageRequest {
		t.Fatal("⌘D did not open a copy of the request")
	}
	if d.savedKey != "" || !strings.HasSuffix(d.value().Name, " copy") {
		t.Fatalf("the copy is not a new unsaved request: %q %q", d.savedKey, d.value().Name)
	}
	if d.value().URL != "https://api.example.com/projects" {
		t.Fatalf("the copy has another URL: %q", d.value().URL)
	}
}

// Narrowing has one entry: the search field, with the dialog's own fields at
// its end. The footer and the sidebar keep no filter of their own, and the
// field has no mode to pick: /regex/ and * wildcards are written in it.
func TestFilteringHasOneEntry(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if tt.HasText("Capture search mode") {
		t.Fatal("the search field still offers a mode")
	}
	for _, text := range tt.Texts() {
		if text == "Filter" {
			t.Fatal("the footer still offers a Filter of its own")
		}
	}
	field, ok := tt.Find("Search traffic")
	funnel, found := tt.Find("Filters…")
	tabs, tabsFound := tt.Find("Protocol and content type")
	if !ok || !found || !tabsFound {
		t.Fatalf("the field, its funnel or the protocol tabs is missing: %v %v %v", ok, found, tabsFound)
	}
	// The funnel sits past the input's text and before the protocol tabs:
	// inside the field, not in a row of its own.
	if funnel.X < field.X || funnel.X+funnel.W > tabs.X {
		t.Fatalf("the funnel is not at the field's end: funnel %v, field %v, tabs %v", funnel, field, tabs)
	}
	if err := tt.Click("Filters…"); err != nil {
		t.Fatal(err)
	}
	if !a.views.filterOpen {
		t.Fatal("the field's funnel did not open the filters")
	}
}

// A count is said once: the sidebar counts the capture, so the footer only
// says how much of it the view hides, and the activity strip is the plot and
// the time it ends at.
func TestCountsAreSaidOnce(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if got := a.footerCountsText(); got != "" {
		t.Fatalf("the footer counts what the sidebar already does: %q", got)
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "requests") && strings.Contains(text, "min") {
			t.Fatalf("the activity strip still counts: %q", text)
		}
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("login")
	tt.Frame()
	if !tt.HasText("1 of 2") {
		t.Fatalf("the footer does not say how much the view hides: %q", tt.Texts())
	}
	if a.footerCountsText() != "1 of 2" {
		t.Fatalf("footer counts %q", a.footerCountsText())
	}
}

// tunnelApp is the window with one CONNECT row: a client that asked for TLS
// and nothing that can be read inside it.
func tunnelApp() *app {
	a := workspaceApp()
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.flows = []flow{{
		id: 1, kind: "connect", method: "CONNECT", scheme: "https",
		host: "api.github.com:443", url: "https://api.github.com:443", status: 200,
		process: "Safari", processPath: "/Applications/Safari.app/Contents/MacOS/Safari",
		conn: conn{proto: "HTTP/1.1", client: "Safari", remote: "140.82.121.6", log: "CONNECT api.github.com:443\n  tunnel established"},
	}}
	a.flows[0].conn.savedHello = &capture.Hello{Name: "api.github.com", Protocols: "h2, http/1.1"}
	a.recount()
	a.applyFilter()
	return a
}

// A tunnel says what it is in one line and offers the way out of it. The rules
// that would decrypt the next connection are the Connection tab's.
func TestTunnelDetailSaysOneThingAndOffersDecrypting(t *testing.T) {
	a := tunnelApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("Encrypted, not decrypted") {
		t.Fatalf("the tunnel does not say what it is: %q", tt.Texts())
	}
	for _, gone := range []string{
		"This connection is encrypted. CONNECT is not a decrypted HTTP response.",
		"Known configuration",
		"Domain decryption disabled",
	} {
		if tt.HasText(gone) {
			t.Fatalf("the tunnel still explains itself: %q", gone)
		}
	}
	if !tt.HasText("Decrypt api.github.com") {
		t.Fatalf("the tunnel offers no way to decrypt it: %q", tt.Texts())
	}
	if more, ok := tt.Find(locales.InspectorOptions()); !ok || more.W == 0 {
		t.Fatalf("the tunnel's pane header has no menu to click: %+v", more)
	}
	if err := tt.Click("Connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Decryption") || !tt.HasText("App rule") || !tt.HasText("Trust") {
		t.Fatalf("the rules that would decrypt it are not in the Connection tab: %q", tt.Texts())
	}
}

// A tunnel row is a lock in Status and nothing in Path: "Tunnel" and a lock
// before a "/" read as data that is not there.
func TestTunnelRowsReadAsTunnels(t *testing.T) {
	a := tunnelApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if tt.HasText("Tunnel") {
		t.Fatalf("a tunnel row spells its status: %q", tt.Texts())
	}
	if !tt.HasText("CONNECT") || !tt.HasText("api.github.com:443") {
		t.Fatalf("the tunnel row lost its request line: %q", tt.Texts())
	}
	if _, ok := tt.Find("api.github.com:443/"); ok {
		t.Fatal("the tunnel row still shows a path")
	}
	status, ok := tt.Find(locales.TunnelTooltip(200))
	if !ok {
		t.Fatalf("the lock in Status says nothing: %q", tt.Texts())
	}
	table, _ := tt.Find("Captured requests")
	if status.Y < table.Y || status.Y > table.Y+80 {
		t.Fatalf("the lock is not in the row: %v in %v", status, table)
	}
}

// The list's actions are actions: at rest Clear is an icon on the toolbar's
// own surface, the pointer gives it a face, and a Host profile that is off is
// not a footer chip at all.
func TestCaptureToolbarActionsReadAsActions(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if tt.HasText("Off") {
		t.Fatalf("the footer offers a Hosts switch that is off: %q", tt.Texts())
	}
	clear, ok := tt.Find("Clear")
	if !ok || clear.Y > float32(uikit.HeightBar+uikit.HeightTabs*2) {
		t.Fatalf("the capture toolbar has no Clear: %v", clear)
	}
	at := func() style.Color {
		p := tt.Image().RGBAAt(int(clear.X+2), int(clear.Y+2))
		return style.RGB(p.R, p.G, p.B)
	}
	// The toolbar's own surface, just outside the button.
	p := tt.Image().RGBAAt(int(clear.X-1), int(clear.Y+clear.H/2))
	chrome := style.RGB(p.R, p.G, p.B)
	if at() != chrome {
		t.Fatalf("Clear wears a face at rest: %v, want the bar's %v", at(), chrome)
	}
	tt.MoveTo(ui.Point{X: clear.X + clear.W/2, Y: clear.Y + clear.H/2})
	tt.Frame()
	if at() == chrome {
		t.Fatal("Clear shows no face under the pointer")
	}
}

// The capture screen says what it is, not how it works: no sentence explains
// how conditions combine or where a link is kept, and the buttons are verbs.
func TestCaptureScreenKeepsExplanationsOut(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("no-such-host")
	tt.Frame()
	if !tt.HasText("No matching requests") || !tt.HasText("Show all requests") || !tt.HasText("Edit filters…") {
		t.Fatalf("the empty list lost its title or its actions: %q", tt.Texts())
	}
	if tt.HasText("All conditions must match") {
		t.Fatalf("the empty list explains how conditions combine: %q", tt.Texts())
	}
	a.views.resetFilters(a)
	// A replay names its source; the row does not also explain that links
	// stay with saved sessions.
	a.flows[0].replayOf = 2
	a.tally.known[2] = 1
	a.applyFilter()
	step(tt)
	if !tt.HasText("Replay of #2") {
		t.Fatalf("the replay row lost its source: %q", tt.Texts())
	}
	if tt.HasText("Links stay with saved sessions") {
		t.Fatal("the replay row still explains itself")
	}
	a.flows = nil
	a.applyFilter()
	step(tt)
	if !tt.HasText("Capture is stopped") || !tt.HasText("Start capture") || !tt.HasText("Set up a client…") {
		t.Fatalf("the empty capture does not offer what it can do: %q", tt.Texts())
	}
}

// The sidebar's own list is a source list: one row chosen, the keys moving the
// choice, the rows read as a tree, and the region around it scrolling on its
// own rather than the list.
func TestSidebarListChoosesWithTheKeysAndReadsAsATree(t *testing.T) {
	a := workspaceApp()
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("Errors"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sidebarChoice != "errors" {
		t.Fatalf("a click chose %q", a.sidebarChoice)
	}
	// The rows are one list: the arrows move from the chosen one, whatever
	// section it is in.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.sidebarChoice != "slow" {
		t.Fatalf("Down chose %q, want the row after Errors", a.sidebarChoice)
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if a.sidebarChoice != "all" {
		t.Fatalf("Home chose %q", a.sidebarChoice)
	}
	// Assistive technology reads the rows as items of a tree.
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "All requests 2"); !ok {
		t.Fatalf("the rows are not tree items: %v", tt.Texts())
	}
	// A row's label brightens under the pointer without moving.
	label, ok := tt.Find("Pinned")
	if !ok {
		t.Fatal("no Pinned row")
	}
	before := tt.Image().RGBAAt(int(label.X+2), int(label.Y+label.H/2))
	tt.MoveTo(ui.Point{X: label.X + label.W/2, Y: label.Y + label.H/2})
	tt.Frame()
	after := tt.Image().RGBAAt(int(label.X+2), int(label.Y+label.H/2))
	if before == after {
		t.Fatalf("the row did not brighten under the pointer: %v", before)
	}
	if moved, ok := tt.Find("Pinned"); !ok || moved != label {
		t.Fatalf("the hover moved the row: %v → %v", label, moved)
	}
}

// An app's row shows the app's own icon, where a host has its dot.
func TestAppsRowsShowTheAppIcon(t *testing.T) {
	a := workspaceApp()
	a.sourcesApps = true
	a.clients = []domain{{name: "Safari", n: 3}}
	a.clientApps["Safari"] = []capture.SSLApp{{Name: "Safari", Path: "/Applications/Safari.app/Contents/MacOS/Safari"}}
	a.iconLookup = func(path string) ([]byte, bool) {
		if !strings.Contains(path, "Safari.app") {
			return nil, false
		}
		img := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for i := range img.Pix {
			img.Pix[i] = 0xff
		}
		var buf bytes.Buffer
		png.Encode(&buf, img)
		return buf.Bytes(), true
	}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	row, ok := tt.Find("Safari")
	if !ok {
		t.Fatalf("no Safari row: %q", tt.Texts())
	}
	// The icon sits in the row's slot, left of the name.
	im := tt.Image()
	pixel := im.RGBAAt(int(row.X-16), int(row.Y+row.H/2))
	if pixel.R < 0xf0 || pixel.G < 0xf0 || pixel.B < 0xf0 {
		t.Fatalf("the app icon is not drawn in the row: %v at %v", pixel, row)
	}
}

// Sessions are the capture's history, not a collection: they are rows of the
// traffic region, above the collections, and one click opens the session.
func TestSessionsLiveWithTheTraffic(t *testing.T) {
	a := workspaceApp()
	a.sessions.items = []*savedSession{{key: "k1", data: sessionFile{Title: "Morning evidence"}, count: 3, loaded: true}}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if _, ok := tt.Find("Morning evidence"); !ok {
		t.Fatalf("the session is not in the sidebar: %q", tt.Texts())
	}
	// Sessions are kept traffic: they share the Traffic half, not the tree's.
	if _, ok := tt.Find("Search collections"); ok {
		t.Fatal("the session's half also shows the collections")
	}
	if err := tt.Click("Morning evidence"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageSession || a.sessions.active != "k1" {
		t.Fatalf("the session row opened page %v, active %q", a.page, a.sessions.active)
	}
	// The footer's rows open windows and pages, not sections: no disclosure
	// arrows, unlike the rows above them.
	if _, ok := tt.Find("›"); ok {
		t.Fatal("the sidebar's footer still carries disclosure arrows")
	}
}

func TestCollectionSearchAndReveal(t *testing.T) {
	a := workspaceApp()
	a.requests[0].Collection = "Workspace/Team/API"
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.CollectionOptions())
	if err := chooseMenu(tt, locales.CollapseAll()); err != nil {
		t.Fatal(err)
	}
	click(locales.SearchCollections())
	tt.Type("zzzzzz")
	tt.Frame()
	if !tt.HasText(locales.NoMatches()) {
		t.Fatal("empty search gave no feedback")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.requestQuery != "" || a.collectionShown("Workspace").Peek() {
		t.Fatal("Escape changed the original folds or left the filter applied")
	}
	tt.Type("projects")
	tt.Frame()
	if !tt.HasText(locales.SearchResultCount(1)) {
		t.Fatal("count should exclude implicit ancestors")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.requestDocument == nil || a.requestDocument.savedKey != a.requests[0].key() {
		t.Fatal("Enter did not open the matching request")
	}
	click(locales.ClearFilters())
	if a.collectionShown("Workspace/Team").Peek() {
		t.Fatal("search permanently expanded an implicit folder")
	}
	click(locales.RevealInSidebar())
	if !a.collectionShown("Workspace/Team").Peek() || a.treeRevealID != "" {
		t.Fatal("reveal did not reach the saved row")
	}
}

// An empty Collections tree offers a request rather than a sentence about
// where one would go, and the header does not offer the same thing twice: with
// nothing saved the row in the tree is the way in, and a saved request puts the
// search row's button back.
func TestEmptyCollectionsOfferARequestRow(t *testing.T) {
	a := workspaceApp()
	a.requests, a.folders, a.documents = nil, nil, nil
	tt := newTester(t, a.view, 1280, 800)
	showCollections(t, tt)
	tt.Frame()
	row, ok := tt.Find("New request")
	search, okSearch := tt.Find("Search collections")
	if !ok || !okSearch {
		t.Fatalf("no New request row: %q", tt.Texts())
	}
	if row.Y <= search.Y {
		t.Fatalf("New request is at %v, not in the tree below the search field at %v", row.Y, search.Y)
	}
	if err := tt.Click("New request"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageRequest || a.requestDocument == nil {
		t.Fatalf("the row opened page %v with document %v", a.page, a.requestDocument != nil)
	}
	a.requests = []savedRequest{{Name: "One", Collection: "Workspace", Method: "GET", URL: "https://example.test"}}
	a.page = pageLive
	step(tt)
	row, ok = tt.Find("New request")
	search, _ = tt.Find("Search collections")
	if !ok || row.Y >= search.Y+search.H || row.Y+row.H <= search.Y {
		t.Fatalf("with a collection saved, New request is at %v,%v, not beside the search field at %v,%v", row.Y, row.H, search.Y, search.H)
	}
}

// A host has no icon of its own, so its row shows a globe where an app shows
// its icon. A letter block said nothing about the row.
func TestHostRowsShowAGlobe(t *testing.T) {
	a := workspaceApp()
	a.domains = []domain{{name: "api.example.com", n: 2}, {name: "uploads.example.com", n: 1}}
	a.sourcesApps = false
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	for _, letter := range []string{"A", "U"} {
		if _, ok := tt.Find(letter); ok {
			t.Fatalf("a %q letter block still stands beside a host: %q", letter, tt.Texts())
		}
	}
	for _, name := range []string{"api.example.com", "uploads.example.com"} {
		if _, ok := tt.Find(name); !ok {
			t.Fatalf("the host %q lost its name", name)
		}
	}
}

// A process inside an app shows that app's icon: the outermost .app, so a
// helper or an XPC service nested in it does not fall back to a generic tile.
// A daemon outside every bundle gets none, rather than the desktop's black
// "exec" square.
func TestClientIconTargetsTheOutermostApp(t *testing.T) {
	for _, tc := range []struct {
		path, want string
		ok         bool
	}{
		{"/Applications/Safari.app/Contents/MacOS/Safari", "/Applications/Safari.app", true},
		{"/Applications/Safari.app/Contents/XPCServices/com.apple.WebKit.Networking.xpc/Contents/MacOS/com.apple.WebKit.Networking", "/Applications/Safari.app", true},
		{"/Applications/Foo.app/Contents/Helpers/Bar.app/Contents/MacOS/bar", "/Applications/Foo.app", true},
		{"/Applications/Safari.app", "/Applications/Safari.app", true},
		{"/usr/libexec/nsurlsessiond", "", false},
		{"/System/Library/PrivateFrameworks/CloudKitDaemon.framework/Support/cloudd", "", false},
		{"", "", false},
	} {
		got, ok := iconTarget(tc.path)
		if runtime.GOOS != "darwin" {
			// Elsewhere the executable itself is the icon's subject.
			want := tc.path
			if tc.path == "" {
				want = ""
			}
			if ok != (want != "") || got != want {
				t.Fatalf("%q: iconTarget = %q, %t; want %q", tc.path, got, ok, want)
			}
			continue
		}
		if got != tc.want || ok != tc.ok {
			t.Fatalf("%q: iconTarget = %q, %t; want %q, %t", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}

// A tunnel that opened shows the lock; one the proxy refused keeps its 502,
// so a failed tunnel never reads as a working one. A tunnel saved by an older
// build with status 0 keeps the same lock.
func TestTunnelStatusSeparatesOpenedFromRefused(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{
		{id: 1, method: "CONNECT", host: "gateway.icloud.com.cn", kind: "connect", status: 200, process: "cloudd"},
		{id: 2, method: "CONNECT", host: "refused.test", kind: "connect", status: 502, process: "cloudd"},
		{id: 3, method: "CONNECT", host: "legacy.test", kind: "connect", status: 0, process: "cloudd"},
	}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText(locales.TunnelTooltip(200)) || !tt.HasText(locales.TunnelTooltip(0)) {
		t.Fatalf("an opened tunnel has no lock: %q", tt.Texts())
	}
	if !tt.HasText("502") {
		t.Fatalf("a refused tunnel lost its status: %q", tt.Texts())
	}
	if tt.HasText(locales.TunnelTooltip(502)) {
		t.Fatal("a refused tunnel reads as an opened one")
	}
	if a.tally.errors != 1 {
		t.Fatalf("errors = %d, want only the refused tunnel", a.tally.errors)
	}
}

// An app the system cannot name or picture gets a neutral initial block, the
// same one a host row uses, not a color of its own.
func TestUnknownClientBadgeIsNeutral(t *testing.T) {
	a := workspaceApp()
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	a.flows = []flow{{id: 1, method: "GET", scheme: "https", host: "example.test", path: "/", status: 200}}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1600, 900)
	tt.Frame()
	badge, ok := tt.Find(locales.UnknownClient())
	if !ok {
		t.Fatalf("no client badge: %q", tt.Texts())
	}
	im := tt.Image()
	p := im.RGBAAt(int(badge.X)+2, int(badge.Y+badge.H/2))
	if spread := max(p.R, max(p.G, p.B)) - min(p.R, min(p.G, p.B)); spread > 8 {
		t.Fatalf("the badge is colored: %v", p)
	}
}

// showCollections turns the sidebar to its Collections half, where the tree
// is: a window opens on Live, and Live shows the traffic.
func showCollections(t testing.TB, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Collections"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// The banner reads the capture's flag, not the current flow list: a
// decrypted exchange anywhere in the capture suppresses it, and clearing the
// flag brings it back without a per-frame scan.
func TestCertificateBannerReadsTheDecryptedFlag(t *testing.T) {
	const banner = "This computer doesn't trust the certificate yet; HTTPS from apps that use the system's trust stays encrypted"
	a := workspaceApp()
	a.certificate.checked, a.certificate.cert, a.certificate.err = true, nil, errors.New("not trusted")
	a.flows = nil
	a.recount()
	a.applyFilter()
	a.hasDecryptedHTTPS = true
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if tt.HasText(banner) {
		t.Fatal("a set decrypted flag did not suppress the banner")
	}
	a.hasDecryptedHTTPS = false
	step(tt)
	if !tt.HasText(banner) {
		t.Fatalf("a cleared decrypted flag did not bring the banner back: %q", tt.Texts())
	}
}
