package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestInspectorStepsThroughFilteredGroup(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 0, "host:other.test", "")
	groupFilter(a, 1, "errors", "")
	a.workbench.layout = "bottom"
	tt := newTester(t, a.view, 1440, 900)
	step(tt)
	left := groupChosen(a, 0)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click(locales.NextCapture())
	if a.pickedID != 3 || !slices.Equal(groupChosen(a, 1), []int{3}) || !slices.Equal(groupChosen(a, 0), left) || !tt.HasText("2 / 2") {
		t.Fatalf("picked #%d, groups %v / %v", a.pickedID, groupChosen(a, 0), groupChosen(a, 1))
	}
	click(locales.PreviousCapture())
	if a.pickedID != 2 || !tt.HasText("1 / 2") {
		t.Fatalf("returned to #%d", a.pickedID)
	}
}

func TestCapturedHeaderSearchKeepsInspectorContext(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader.Set("X-Route", "Northbound")
	a.flows[0].respHeader["X-Edge"] = []string{"North", "South"}
	a.flows[0].respHeader.Set("Set-Cookie", "session=north")
	a.flows[0].resTrailer = http.Header{"X-End": {"Northern"}}
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	before := a.inspect.tab
	if err := tt.Click(locales.SearchCapturedHeaders()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	tt.Type("NORTH")
	step(tt)
	if !tt.HasText("Northbound") || !tt.HasText("North") || !tt.HasText("Northern") || tt.HasText("South") || tt.HasText("Set-Cookie") {
		t.Fatal("search must match individual visible lines across both sides and trailers")
	}
	tt.Type("zzz")
	step(tt)
	if !tt.HasText(locales.NoMatches()) {
		t.Fatal("no feedback for an empty search result")
	}
	tt.Key(0, ui.KeyEscape)
	step(tt)
	if tt.HasText(locales.NoMatches()) || a.inspect.tab != before || a.query != "" || len(a.visible) != 2 {
		t.Fatal("closing header search must leave both panes and the traffic filter alone")
	}
}

// A scrolling inspector pane ends where its pane ends: the Settings form's
// last row is reachable at the bottom of a focused inspector, not laid out
// below the window and clipped by it.
func TestSettingsScrollReachesItsLastRow(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatalf("select the capture: %v", err)
	}
	tt.Frame()
	a.workbench.focused = true
	step(tt)
	if err := tt.Click(locales.EditRequest()); err != nil {
		t.Fatal(err)
	}
	a.composeTab = composeTabSettings
	step(tt)
	tt.Frame()
	tt.Scroll(ui.Point{X: 300, Y: 500}, 0, 1e6)
	tt.Frame()

	title, ok := tt.Find(locales.SocketPath())
	if !ok || title.W <= 0 {
		t.Fatalf("the last Settings row is not drawn: %+v %v", title, ok)
	}
	hint, ok := tt.Find(locales.SocketPathHint())
	if !ok || hint.H < uikit.TextSmall*uikit.LineSmall {
		t.Fatalf("the last Settings row's description is clipped: %+v %v", hint, ok)
	}
	var scroll ui.Rect
	for _, info := range tt.AccessAll() {
		r := info.Bounds
		if info.Role == ui.RoleScroll && r.H > 100 && r.Y <= title.Y && title.Y < r.Y+r.H {
			scroll = r
		}
	}
	if scroll.H == 0 {
		t.Fatal("the Settings scroll is not drawn")
	}
	if bottom := max(title.Y+title.H, hint.Y+hint.H); bottom > scroll.Y+scroll.H+1 {
		t.Fatalf("the last Settings row ends at %.1f, below its scroll at %.1f: row %+v, hint %+v, scroll %+v",
			bottom, scroll.Y+scroll.H, title, hint, scroll)
	}
	// The pane itself must end above the window's footer: a scroll taller
	// than its pane runs under it and cuts its own last row.
	if footer, ok := tt.Find(locales.ProxyStatus()); ok && scroll.Y+scroll.H > footer.Y+1 {
		t.Fatalf("the Settings scroll ends at %.1f, past the footer at %.1f: %+v", scroll.Y+scroll.H, footer.Y, scroll)
	}
}

// A capture with no rows has no inspector to show, so nothing may keep a
// split's second pane beside the table: the table fills the window and its
// toolbar's last icon ends 12 points from the edge.
func TestEmptyCaptureFillsTheWindow(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	a.recount()
	a.applyFilter()
	const width = 1280
	tt := newTester(t, a.view, width, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()

	more, ok := tt.Find(locales.MoreCaptureOptions())
	if !ok || more.W == 0 {
		t.Fatalf("the toolbar's last button is not drawn: %v", tt.Texts())
	}
	if right := more.X + more.W; right != width-12 {
		t.Fatalf("the toolbar ends at %.1f, want %.1f: %+v", right, float32(width-12), more)
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleSplitter {
			t.Fatalf("a splitter keeps an empty column beside the table: %+v", info.Bounds)
		}
	}
}

// A captured header's value wraps inside its row: the next row starts below
// the wrapped text instead of drawing over it, as a fixed row height did.
func TestCapturedHeaderRowsStayOneLineWithTheWholeValueOnHover(t *testing.T) {
	a := workspaceApp()
	long := "authorization, content-type, x-request-id, x-trace-id, x-correlation-id, x-session-id, x-client-version, x-feature-flags, x-rate-limit"
	a.flows[0].respHeader.Set("Access-Control-Allow-Headers", long)
	a.flows[0].respHeader.Set("Access-Control-Expose-Headers", "x-request-id, x-trace-id, x-correlation-id, x-session-id, x-client-version, x-feature-flags, x-rate-limit")
	a.flows[0].respHeader.Set("Cache-Control", "no-store")

	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatalf("select the capture: %v", err)
	}
	tt.Frame()
	a.inspect.tab[0], a.inspect.tab[1] = composeTabRaw, resViewHeaders
	step(tt)
	tt.Frame()

	keyText, ok := tt.Find("Access-Control-Allow-Headers")
	if !ok {
		t.Fatalf("the first header key is not drawn: %v", tt.Texts())
	}
	value, ok := tt.Find(long)
	if !ok {
		t.Fatalf("the first header value is not drawn: %v", tt.Texts())
	}
	// The grid's cell keeps the inset from the divider, so the column
	// title's box and the row's text start at the same edge. Take the title
	// nearest above each cell: the request pane can hold a second table.
	titleAbove := func(name string, y float32) (ui.Rect, bool) {
		var found ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Name == name && info.Bounds.Y < y && (found.W == 0 || info.Bounds.Y > found.Y) {
				found = info.Bounds
			}
		}
		return found, found.W > 0
	}
	if keyTitle, ok := titleAbove("Key", keyText.Y); !ok {
		t.Fatalf("the Key column title is not drawn: %v", tt.Texts())
	} else if d := keyText.X - keyTitle.X; d < -1 || d > 1 {
		t.Fatalf("the header key starts %.1f from the column title: title %+v, key %+v", d, keyTitle, keyText)
	}
	if valueTitle, ok := titleAbove("Value", value.Y); !ok {
		t.Fatalf("the Value column title is not drawn: %v", tt.Texts())
	} else if d := value.X - valueTitle.X; d < -1 || d > 1 {
		t.Fatalf("the header value starts %.1f from the column title: title %+v, value %+v", d, valueTitle, value)
	}
	// A header row is one line: a long value ends in an ellipsis in its cell
	// and keeps the whole text for hover and selection.
	if value.H > uikit.HeightGridRow {
		t.Fatalf("the long header value grew its row to %+v", value)
	}
	next, ok := tt.Find("Access-Control-Expose-Headers")
	if !ok {
		t.Fatalf("the next header row is not drawn: %v", tt.Texts())
	}
	if next.Y < value.Y+value.H {
		t.Fatalf("the next header row starts at %.1f, above the value ending at %.1f: value %+v, next %+v",
			next.Y, value.Y+value.H, value, next)
	}
}

func TestCapturePaneLabelsYieldToTabs(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	tt := newTester(t, a.view, 1800, 900)
	step(tt)
	if texts := tt.Texts(); !slices.Contains(texts, locales.Request()) || !slices.Contains(texts, locales.Response()) {
		t.Fatal("wide panes should name both sides of the exchange")
	}
	tt.Resize(960, 800)
	step(tt)
	if texts := tt.Texts(); slices.Contains(texts, locales.Response()) || !slices.Contains(texts, locales.TimingTab()) {
		t.Fatal("the response title should give way before Timing")
	}
}

// The response row's tabs end inside the strip that holds them. A row fitted
// two points too wide looks whole but is not: the strip's trailing fade, which
// says it hides tabs, tints the last tab's letters, so "Timing" reads as cut
// off while the pane has room for it.
func TestResponseTabsFitTheirStrip(t *testing.T) {
	for _, width := range []int{1280, 960} {
		g := NewGallery("capture-traffic")
		tt := newTester(t, g.View, float32(width), 800)
		setLocale(t, tt, "en-US")
		tt.Frame()

		strip, ok := tt.Find(locales.ResponsePaneName())
		if !ok || strip.W <= 0 {
			t.Fatalf("%d wide: the response tab row is not drawn: %+v", width, strip)
		}
		prefix := locales.ResponsePaneName() + ": "
		var names []string
		for _, info := range tt.AccessAll() {
			name, ok := strings.CutPrefix(info.Name, prefix)
			if !ok || info.Bounds.H <= 0 {
				continue
			}
			b := info.Bounds
			names = append(names, name)
			if b.X < strip.X-0.5 || b.X+b.W > strip.X+strip.W+0.5 {
				t.Errorf("%d wide: the %s tab runs %.1f..%.1f, outside its strip %.1f..%.1f",
					width, name, b.X, b.X+b.W, strip.X, strip.X+strip.W)
			}
		}
		want := []string{locales.Body(), locales.Headers(), locales.Cookies2(), locales.TimingTab()}
		withRaw := append(slices.Clone(want), locales.Raw())
		if !slices.Equal(names, want) && !slices.Equal(names, withRaw) {
			t.Fatalf("%d wide: the response row shows %q, want %q, or Raw after it when the row has room", width, names, want)
		}
	}
}
