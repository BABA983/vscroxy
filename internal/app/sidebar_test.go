package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

func TestSidebarRelatedSources(t *testing.T) {
	a := galleryApp()
	a.savedHeights = map[string]float32{"sources": 320}
	tt := newLayoutTester(t, a.view, 1280, 900)
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Favorite cdn.example.com")
	saved := a.currentSettings()
	if !slices.Equal(saved.FavoriteDomains, []string{"cdn.example.com"}) || a.sourceMatches("")[0].name != "cdn.example.com" || a.sourceMatches("example")[0].name != "api.example.com" {
		t.Fatal("favorites should move to the top only outside search")
	}
	click("Unfavorite cdn.example.com")
	if len(a.favoriteDomains) != 0 || len(saved.FavoriteDomains) != 1 || saved.FavoriteDomains[0] != "cdn.example.com" {
		t.Fatal("removing a favorite changed the saved snapshot")
	}
	click("Show apps and paths for api.example.com")
	if !slices.Equal(a.relatedClients, []domain{{"Safari", 2}, {"curl", 2}}) || len(a.visible) != 6 {
		t.Fatalf("expanded host: %v, %v", a.relatedClients, a.visible)
	}
	click("curl")
	if !slices.Equal(a.visible, []int{3, 5}) {
		t.Fatalf("host → app: %v", a.visible)
	}
	click("Apps")
	for _, size := range [][2]float32{{1280, 900}, {mainWindowMinWidth, mainWindowMinHeight}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
		toggle := layoutRect(t, tt, tt.Image(), "Show domains for Safari")
		if toggle.X < 6 || toggle.X+toggle.W > a.sidebarWidth {
			t.Fatalf("%v: source disclosure needs a sidebar inset: %+v", size, toggle)
		}
	}
	click("Show domains for Safari")
	if len(a.relatedHosts) != 3 || !slices.Equal(a.visible, []int{3, 5}) {
		t.Fatalf("expanded app: %v, %v", a.relatedHosts, a.visible)
	}
	click("img.example.com")
	if !slices.Equal(a.visible, []int{4}) || a.filterTriage.Client != "Safari" {
		t.Fatalf("app → host: %v", a.visible)
	}
}

func TestSidebarSourceSearch(t *testing.T) {
	a := workspaceApp()
	for i := range sourcesShown + 1 {
		f := a.flows[0]
		f.id, f.debugKey, f.host = i+3, "", fmt.Sprintf("site%d.test", i)
		a.flows = append(a.flows, f)
	}
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if err := tt.Click("Search sources"); err != nil {
		t.Fatal(err)
	}
	tt.Type("SITE5")
	step(tt)
	if len(a.visible) != len(a.flows) || a.sourcesAll {
		t.Fatal("typing changed traffic or expanded the list")
	}
	tt.Key(0, ui.KeyEnter)
	step(tt)
	if a.filterTriage.Host != "site5.test" || len(a.visible) != 1 {
		t.Fatalf("did not select hidden host: %q, %v", a.filterTriage.Host, a.visible)
	}
	tt.Key(0, ui.KeyEscape)
	step(tt)
	if _, ok := tt.Find("Clear source search"); ok || len(a.visible) != 1 {
		t.Fatal("Escape should clear only the source query")
	}
}

func TestSidebarSourcePathTree(t *testing.T) {
	deep := strings.Repeat("/x", 10000) + "/end"
	paths := []domain{{"/foo", 5}, {"/foo/", 4}, {"/foo/bar", 3}, {"/foo//a%2Fb", 2}, {"/foo//../x", 1}, {deep, 1}}
	rows := sourcePathTree(paths).rows(10, func(string) bool { return true })
	want := []sourcePathRow{
		{domain: paths[0], label: "/foo"},
		{domain: domain{"/foo/", 10}, label: "/foo/", folder: true, open: true},
		{domain: paths[1], label: "/", depth: 1},
		{domain: paths[2], label: "/bar", depth: 1},
		{domain: domain{"/foo//", 3}, label: "//", depth: 1, folder: true, open: true},
		{domain: paths[3], label: "/a%2Fb", depth: 2},
		{domain: paths[4], label: "/../x", depth: 2},
		{domain: paths[5], label: deep},
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("unexpected path tree: %.500v", rows)
	}
}

func TestSidebarSourcePathFolders(t *testing.T) {
	a := workspaceApp()
	const host = "api.example.com"
	a.flows = nil
	for i, path := range []string{"/foo", "/foo/", "/foo/bar", "/foo/a/1", "/foo/a/2", "/foo/b/3", "/foo/b/4", "/foo/b/5", "/foo/b/6"} {
		a.flows = append(a.flows, flow{id: i + 1, host: host, path: path})
	}
	a.applyFilter()
	a.toggleSourcePaths(host)
	tt := newTester(t, func() { a.sourcesPane(ui.Current().Theme()) }, 220, 800)
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("/foo/")
	click("/foo/a/")
	click("Filter by folder: api.example.com/foo/a/")
	if !slices.Equal(visibleIDs(a), []int{4, 5}) || !tt.HasText("/1") {
		t.Fatalf("folder filter changed expansion or missed children: %v", visibleIDs(a))
	}
	click("Remove folder filter: api.example.com/foo/a/")
	click("/foo/b/")
	click("Show more paths")
	if !tt.HasText("/1") || !tt.HasText("/6") || len(a.visible) != len(a.flows) {
		t.Fatal("opening siblings should show both without filtering traffic")
	}
	click("/foo/b/")
	click("Search paths")
	tt.Type("b/6")
	tt.Frame()
	a.flows = append(a.flows, flow{id: 10, host: host, path: "/foo/b/6"})
	a.applyFilter()
	step(tt)
	if !tt.HasText("/foo/b/6") {
		t.Fatal("search lost a collapsed path as traffic arrived")
	}
	click("Clear source search")
	if !tt.HasText("/1") || tt.HasText("/3") {
		t.Fatal("search changed expansion")
	}
	click("/foo/b/")
	if !tt.HasText("/bar") || !tt.HasText("/6") {
		t.Fatal("clearing the search lost the previously loaded page")
	}
	for label, path := range map[string]string{"/foo": "/foo", "/": "/foo/", "/bar": "/foo/bar"} {
		click(label)
		if a.filterTriage.Endpoint != host+path || len(a.visible) != 1 {
			t.Fatalf("%s chose %q, %v", label, a.filterTriage.Endpoint, a.visible)
		}
	}
}

func TestSidebarSourcePathSearch(t *testing.T) {
	a := workspaceApp()
	for i := range 9 {
		f := a.flows[0]
		f.id, f.debugKey, f.path = i+3, "", fmt.Sprintf("/v1/Items/%d", i)
		f.url = "https://" + f.host + f.path
		a.flows = append(a.flows, f)
	}
	a.applyFilter()
	a.toggleSourcePaths("api.example.com")
	tt := newTester(t, func() { a.sourcesPane(ui.Current().Theme()) }, 300, 800)
	step(tt)
	for _, label := range []string{"Search sources", "Search paths"} {
		if field, ok := tt.Find(label); !ok || field.H != uikit.HeightPaneSearch {
			t.Fatalf("%s should be a pane search: %+v", label, field)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	check := func(label string, want bool) {
		t.Helper()
		if _, ok := tt.Find(label); ok != want {
			t.Fatalf("%q present = %v, want %v", label, ok, want)
		}
	}
	click("Search paths")
	tt.Type("iTEM")
	tt.Frame()
	check("/login", false)
	check("/v1/Items/7", true)
	check("/v1/Items/8", false)
	click("Show more paths")
	check("/v1/Items/8", true)
	check("Show more paths", false)
	click("Clear source search")
	check("/login", true)
	check("/v1/Items/8", false)
	tt.Type("missing")
	tt.Frame()
	check("No matching paths", true)
	check("Show more paths", false)
	paths := a.sourcePaths
	a.sourcePaths = paths[:8]
	step(tt)
	check("Search paths", true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	check("Search paths", false)
	a.sourcePaths = paths
	step(tt)
	click("Search paths")
	tt.Type("items/8")
	tt.Frame()
	if len(a.visible) != len(a.flows) {
		t.Fatal("path search changed traffic")
	}
	tt.Key(0, ui.KeyEnter)
	step(tt)
	if a.filterTriage.Endpoint != "api.example.com/v1/Items/8" || len(a.visible) != 1 {
		t.Fatalf("selected endpoint: %q, %v", a.filterTriage.Endpoint, a.visible)
	}
}

// The sidebar shows one half at a time. Traffic folds like a pane view: a
// folded region keeps its heading and is remembered. Collections has the
// sidebar to itself, so a long tree is on screen without the traffic's
// regions above it.
func TestSidebarHalvesShareTheMiddle(t *testing.T) {
	a := workspaceApp()
	for i := range 20 {
		a.requests = append(a.requests, savedRequest{
			Name:       fmt.Sprintf("Request %02d", i+2),
			Collection: "Workspace/API",
			Method:     "GET",
			URL:        fmt.Sprintf("https://api.example.com/projects/%d", i+2),
		})
	}
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if _, ok := tt.Find("Search collections"); ok {
		t.Fatal("the Traffic half shows the collections")
	}
	for _, heading := range []string{"Sources", "Sessions"} {
		if err := tt.Click(heading); err != nil {
			t.Fatalf("fold %s: %v", heading, err)
		}
		tt.Frame()
	}
	if a.regionOpen("sources").Get() || a.regionOpen("sessions").Get() {
		t.Fatal("clicking a heading did not fold its region")
	}
	if !slices.Contains(a.closedRegions(), "sources") || !slices.Contains(a.closedRegions(), "sessions") {
		t.Fatalf("folded regions are not remembered: %v", a.closedRegions())
	}

	showCollections(t, tt)
	for _, gone := range []string{"Sources", "Sessions", "All requests"} {
		if row, ok := tt.Find(gone); ok && row.H > 0 {
			t.Fatalf("the Collections half still shows %q: %+v", gone, row)
		}
	}
	if row, ok := tt.Find("Request 21"); !ok || row.H == 0 || row.Y+row.H > 800 {
		t.Fatalf("the tree did not take the whole middle: Request 21 %+v", row)
	}
	// Switching back finds the traffic as it was left.
	if err := tt.Click("Traffic"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.regionOpen("sources").Get() {
		t.Fatal("switching halves reopened a folded region")
	}
}

// A short window takes its room from the middle, not from Traffic: every
// scope and view in the fixed top stays visible, as does the footer's layout
// switch, while Sources and Sessions give way first. Collections keeps its
// heading, search and rows in the same window.
func TestSidebarTrafficStaysVisibleInShortWindow(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 960, 600)
	step(tt)
	tt.Frame()
	for _, label := range []string{"All requests", "Errors", "Slow", "Pinned", "Overview"} {
		row, ok := tt.Find(label)
		if !ok || row.H == 0 || row.Y < 0 || row.Y+row.H > 600 {
			t.Fatalf("traffic row %q is not visible in a 600-high window: %+v", label, row)
		}
	}
	if row, ok := tt.Find("Stacked layout"); !ok || row.H == 0 || row.Y+row.H > 600 {
		t.Fatalf("the footer's layout switch is not visible in a 600-high window: %+v", row)
	}
	showCollections(t, tt)
	collections, ok := tt.Find("Collections")
	if !ok || collections.H == 0 {
		t.Fatalf("Collections heading is not visible: %+v", collections)
	}
	search, ok := tt.Find("Search collections")
	if !ok || search.H == 0 {
		t.Fatalf("Collections search is not visible: %+v", search)
	}
	if search.Y < collections.Y+collections.H {
		t.Fatalf("search sits above the Collections heading: heading %+v, search %+v", collections, search)
	}
	if row, ok := tt.Find("List projects"); !ok || row.H == 0 || row.Y+row.H > 600 {
		t.Fatalf("Collections has no request row in a 600-high window: %+v", row)
	}
}
