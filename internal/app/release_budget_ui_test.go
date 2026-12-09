package app

import (
	"crypto/x509"
	"fmt"
	"testing"

	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestRunnerResultsListHasAnAccessibleName is the Linux reader finding: the
// Runner's results list is the one interactive control whose role had no
// name. DataList takes a Label like any other control.
func TestRunnerResultsListHasAnAccessibleName(t *testing.T) {
	a := workspaceApp()
	a.requests = nil
	a.runner.open = true
	a.runner.load(nil)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	label := locales.RunnerResults(0, 0)
	if _, ok := tt.AccessByRole(ui.RoleList, label); !ok {
		t.Fatalf("no list named %q; controls: %v", label, accessNames(tt))
	}
}

// TestSetupGuideExpandedLastStepClearsTheViewport is the macOS clipping: with
// the steps expanded and scrolled to the end, the last step's bottom sat on
// the viewport's edge, cut against the table header below. The scroll's
// bottom padding is content, so the last row can rest above the edge.
func TestSetupGuideExpandedLastStepClearsTheViewport(t *testing.T) {
	a := workspaceApp()
	a.flows = nil
	for i := range 20 {
		a.flows = append(a.flows, flow{id: i + 1, live: true, kind: "connect", method: "CONNECT",
			host:        fmt.Sprintf("host%d.example.com:443", i%8),
			process:     fmt.Sprintf("App%d", i%6),
			processPath: fmt.Sprintf("/Applications/App%d.app/Contents/MacOS/App%d", i%6, i%6)})
	}
	a.recount()
	a.applyFilter()
	a.guide, a.guideExpanded = true, true
	// Never read this machine's trust store or ask the desktop for an icon.
	a.certificate.checked = true
	a.certificate.cert = &x509.Certificate{}
	a.sslHosts = "host0.example.com"
	a.systemProxy.checked = true
	a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
	a.iconLookup = func(string) ([]byte, bool) { return nil, false }
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	first, ok := tt.Find("Step 1: Start capturing")
	if !ok {
		t.Fatalf("the expanded guide has no first step: %v", tt.Texts())
	}
	for range 4 {
		tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 10000)
		tt.Frame()
	}
	viewport, ok := tt.AccessNamed("Setup guide")
	if !ok || viewport.Bounds.H <= 0 {
		t.Fatalf("no guide viewport: %+v %v", viewport.Bounds, ok)
	}
	// The banner's own title may name the current step too ("Step 4: Done"),
	// so take the list row inside the scroll viewport, not the first match.
	var last ui.AccessInfo
	found := false
	for _, info := range tt.AccessAll() {
		y := info.Bounds.Y
		if info.Name == "Step 4: Done" && y >= viewport.Bounds.Y && y < viewport.Bounds.Y+viewport.Bounds.H {
			last, found = info, true
		}
	}
	if !found || last.Bounds.H <= 0 {
		t.Fatalf("the last step is not in view after scrolling to the end: %+v %v", last.Bounds, found)
	}
	viewportBottom := viewport.Bounds.Y + viewport.Bounds.H
	lastBottom := last.Bounds.Y + last.Bounds.H
	if gap := viewportBottom - lastBottom; gap < 4 {
		t.Fatalf("last step bottom %.1f is %.1f from the viewport bottom %.1f; want at least 4 clear",
			lastBottom, gap, viewportBottom)
	}
}

func accessNames(tt *ui.Tester) []string {
	var names []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleList || info.Role == ui.RoleTable {
			names = append(names, fmt.Sprintf("%v %q", info.Role, info.Name))
		}
	}
	return names
}
