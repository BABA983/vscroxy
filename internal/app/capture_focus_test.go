package app

import (
	"net/http"
	"slices"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestCaptureFocusStackAndIndependentView(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	a.query = "api"
	a.filterAny = true
	a.filterStatus = "401"
	a.filterTriage.Method = "GET"
	a.views.sync(a)
	original := a.views.activeView().savedFilter()
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	focus := func(label string) {
		t.Helper()
		if err := tt.RightClick("api.example.com/projects"); err != nil {
			t.Fatal(err)
		}
		if err := pickMenu(tt, locales.CaptureFocus(), label); err != nil {
			t.Fatal(err)
		}
	}
	focus(locales.ChipApp("Browser"))
	focus("GET api.example.com/projects")
	if !slices.Equal(visibleIDs(a), []int{1}) || len(a.views.activeView().focus) != 2 {
		t.Fatal(visibleIDs(a), a.views.activeView().focus)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !slices.Equal(visibleIDs(a), []int{1, 2}) || len(a.views.activeView().focus) != 1 {
		t.Fatal("Escape did not pop just the endpoint")
	}
	focus("GET api.example.com/projects")
	if err := tt.Click(locales.FocusIntoView()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.views.active != 1 || !slices.Equal(visibleIDs(a), []int{1}) {
		t.Fatal("promoted scope lost", visibleIDs(a))
	}
	a.views.activate(a, 0)
	if a.views.activeView().savedFilter() != original || len(a.views.activeView().focus) != 0 || !slices.Equal(visibleIDs(a), []int{1, 2}) {
		t.Fatal("source conditions changed", visibleIDs(a))
	}
}

func TestCaptureFocusSplitAndArrivals(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 0, "errors", "")
	a.views.focusCaptureGroup(a, 1)
	mode := trafficMode{group: trafficDomain, waterfall: true}
	a.views.activeView().traffic.mode = mode
	a.focusAction(focusStep{kind: focusFolder, host: "api.example.com", value: "/v1/"}).run()
	if len(a.visible) != 0 {
		t.Fatal("expected empty scope")
	}
	for i, path := range []string{"/v10/item", "/v1", "/v1/item?q=x", "/v1/"} {
		a.flows = append(a.flows, flow{id: i + 5, host: "api.example.com", path: path, method: "GET", status: 200})
	}
	a.recount()
	a.showArrivals([]int{4, 5, 6, 7})
	if !slices.Equal(groupIDs(a, 1), []int{7, 8}) || !slices.Equal(groupIDs(a, 0), []int{2, 3}) {
		t.Fatal(groupIDs(a, 1), groupIDs(a, 0))
	}
	a.focusAction(focusStep{kind: focusPath, host: "api.example.com", value: "/v1/item"}).run()
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	if err := tt.Click(locales.FocusIntoView()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.views.activeView().list.Valid() || tt.HasText(locales.FocusIntoView()) {
		t.Fatal("split still bound to original view")
	}
	if a.views.activeView().traffic.mode != mode {
		t.Fatal("promotion reset grouping or waterfall")
	}
	if !slices.Equal(groupIDs(a, 1), []int{7}) || !slices.Equal(groupIDs(a, 0), []int{2, 3}) {
		t.Fatal("promotion changed sibling", groupIDs(a, 1), groupIDs(a, 0))
	}
}

func TestCaptureFocusOperationWithoutColumn(t *testing.T) {
	a := workspaceApp()
	t.Cleanup(a.columnRead.stop)
	for i, name := range []string{"Orders", "orders"} {
		f := &a.flows[i]
		f.method = "POST"
		f.reqHeader = http.Header{"Content-Type": {"application/json"}}
		f.reqBody = `{"query":"query Orders { a } query orders { b }","operationName":"` + name + `"}`
	}
	tt := newTester(t, a.view, 980, 760)
	tt.Frame()
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.CaptureFocus(), "GraphQL · Orders"); err != nil {
		t.Fatal(err)
	}
	waitInspection(t, tt, func() bool { return a.columnRead.answers == nil && len(a.columnRead.queue) == 0 && !a.columnRead.dirty })
	if !slices.Equal(visibleIDs(a), []int{1}) {
		t.Fatal(visibleIDs(a))
	}
	if items := a.focusMenu(flow{kind: "connect", host: "api.test", path: "/"}).items; len(items) != 1 || items[0].label != locales.ChipHost("api.test") {
		t.Fatal("tunnel offered a path or app")
	}
}
