package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// A saved request's tree menu runs it without leaving the sidebar first: Send
// opens that request and sends it, Copy as cURL copies its prepared address,
// and Generate code opens the code dialog on it.
func TestCollectionRequestMenuSendsCopiesAndGeneratesCode(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/from-menu" {
			hits.Add(1)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.requests = []savedRequest{{Name: "Menu request", Collection: "Workspace/API", Method: "GET", URL: upstream.URL + "/from-menu"}}
	tt := newTester(t, a.view, 1440, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("Menu request"); err != nil {
		t.Fatalf("right-click: %v", err)
	}
	menu := drawnMenu(tt)
	for _, label := range []string{locales.SendRequest(), locales.CopyAsCurl(), locales.GenerateCode()} {
		if !slices.Contains(menu, label) {
			t.Fatalf("the request menu is missing %q: %q", label, menu)
		}
	}
	tt.Frame()
	if err := pickMenu(tt, locales.CopyAsCurl()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, upstream.URL+"/from-menu") {
		t.Fatalf("Copy as cURL copied %q", got)
	}
	showCollections(t, tt)
	if err := tt.RightClick("Menu request"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.GenerateCode()); err != nil {
		t.Fatal(err)
	}
	if !a.code.open {
		t.Fatal("Generate code did not open the code dialog")
	}
	a.code.open = false
	step(tt)
	showCollections(t, tt)
	if err := tt.RightClick("Menu request"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.SendRequest()); err != nil {
		t.Fatal(err)
	}
	waitAppSignal(t, a, func() bool { return !a.composeWaiting }, a.drain,
		func() string { return "the tree's Send did not finish" })
	if hits.Load() != 1 {
		t.Fatalf("Send reached the upstream %d times, want once", hits.Load())
	}
	if d := a.requestDocument; d == nil || d.composeURL != upstream.URL+"/from-menu" || d.savedKey == "" {
		t.Fatalf("Send did not open its saved request: %+v", d)
	}
}

// A collection or folder row runs only what is under it: the Runner opens
// with that path chosen and lists no request from a sibling folder.
func TestCollectionFolderMenuRunsThatFolder(t *testing.T) {
	a := workspaceApp()
	a.requests = []savedRequest{
		{Name: "In folder", Collection: "Workspace/API", Method: "GET", URL: "https://api.example.test/in"},
		{Name: "Sibling", Collection: "Workspace/Other", Method: "GET", URL: "https://api.example.test/sibling"},
		{Name: "Outside", Collection: "Elsewhere", Method: "GET", URL: "https://api.example.test/outside"},
	}
	tt := newTester(t, a.view, 1440, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("API"); err != nil {
		t.Fatalf("right-click the folder: %v", err)
	}
	if menu := drawnMenu(tt); !slices.Contains(menu, locales.RunEllipsis()) {
		t.Fatalf("the folder menu is missing %q: %q", locales.RunEllipsis(), menu)
	}
	if err := chooseMenu(tt, locales.RunEllipsis()); err != nil {
		t.Fatal(err)
	}
	if !a.runner.open || a.runner.collection != "Workspace/API" {
		t.Fatalf("Run… opened the Runner on %q, open %v", a.runner.collection, a.runner.open)
	}
	tt.Frame()
	if !tt.HasText(locales.ExecutionOrder()) || !tt.HasText(locales.RunRequest(1)) {
		t.Fatal("Run… did not display the Runner and its first request")
	}
	if len(a.runner.steps) != 1 || a.runner.steps[0].request.Name != "In folder" {
		t.Fatalf("Run… listed %+v, want the API folder's one request", a.runner.steps)
	}
}

func TestRunnerSelectionFollowsCollection(t *testing.T) {
	a := workspaceApp()
	a.requests = []savedRequest{
		{Name: "List", Method: "GET", Collection: "A"},
		{Name: "List", Method: "POST", Collection: "B"},
		{Name: "Stream", Protocol: "WebSocket", Collection: "B"},
	}
	a.openRunnerFor("A")
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	for _, label := range []string{"A", "B"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Frame()
	}
	if len(a.runner.steps) != 2 || a.runner.steps[0].request.Method != "POST" {
		t.Fatal("switching collections did not load B")
	}
	for _, label := range []string{locales.RunRequest(1), locales.SelectRunnable(), locales.ClearSelection()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.runner.steps[0].enabled != (label == locales.SelectRunnable()) || a.runner.steps[1].enabled {
			t.Fatalf("wrong selection after %q", label)
		}
	}
}

// Opening the Runner again from a draft keeps the collection last chosen; a
// draft has no collection of its own to replace it with.
func TestRunnerKeepsItsCollectionWhenOpenedFromADraft(t *testing.T) {
	a := workspaceApp()
	a.requests = []savedRequest{
		{Name: "In folder", Collection: "Workspace/API", Method: "GET", URL: "https://api.example.test/in"},
		{Name: "Sibling", Collection: "Workspace/Other", Method: "GET", URL: "https://api.example.test/sibling"},
	}
	tt := newTester(t, a.view, 1440, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("API"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.RunEllipsis()); err != nil {
		t.Fatal(err)
	}
	a.runner.open = false
	a.openCompose()
	step(tt)
	if err := tt.Click("Collection options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.Runner()); err != nil {
		t.Fatal(err)
	}
	if a.runner.collection != "Workspace/API" || len(a.runner.steps) != 1 {
		t.Fatalf("reopening from a draft chose %q with %+v", a.runner.collection, a.runner.steps)
	}
	// No open request at all is the same absence, not a reason to widen the
	// run to every collection.
	a.runner.open, a.requestDocument, a.documents = false, nil, nil
	a.openRunner()
	if a.runner.collection != "Workspace/API" || len(a.runner.steps) != 1 {
		t.Fatalf("reopening with no request chose %q with %+v", a.runner.collection, a.runner.steps)
	}
}

// A collection request's right-click menu and its ⋯ menu are one menu: the
// same actions, in the same order, wherever the pointer finds them.
func TestCollectionRequestMenusMatch(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 800)
	showCollections(t, tt)
	tt.Frame()
	row := "List projects"
	more := locales.RequestActionsPrefix(row)
	if err := tt.RightClick(row); err != nil {
		t.Fatalf("right-click: %v", err)
	}
	want := drawnMenu(tt)
	if len(want) == 0 {
		t.Fatal("the request's right-click menu is empty")
	}
	for _, label := range []string{locales.RenameRequest(), locales.DuplicateAsNewRequest()} {
		if !slices.Contains(want, label) {
			t.Fatalf("the request's right-click menu is missing %q: %q", label, want)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click(more); err != nil {
		t.Fatalf("open ⋯: %v", err)
	}
	got := drawnMenu(tt)
	if !slices.Equal(got, want) {
		t.Fatalf("⋯ menu %q, right-click menu %q", got, want)
	}
}

// The collection tree's folder menu offers the Postman-like creation and
// rename actions, not only the settings and export actions.
func TestCollectionFolderMenuCreatesRequestsAndFolders(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("API"); err != nil {
		t.Fatalf("right-click the API folder: %v", err)
	}
	menu := drawnMenu(tt)
	for _, label := range []string{locales.NewRequest(), locales.NewFolder(), locales.RenameNamed("API")} {
		if !slices.Contains(menu, label) {
			t.Fatalf("the folder menu is missing %q: %q", label, menu)
		}
	}
	if err := pickMenu(tt, locales.NewRequest()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := a.requestDocument; d == nil || d.composeCollection != "Workspace/API" {
		t.Fatalf("New request opened %+v, want the API folder", d)
	}

	// A new folder opens its editor on a free path; nothing is written until
	// the editor is saved.
	a = workspaceApp()
	tt = newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("API"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.NewFolder()); err != nil {
		t.Fatal(err)
	}
	if !a.folderUI.open || a.folderUI.draft.Path != "Workspace/API/New folder" {
		t.Fatalf("New folder opened %+v, want Workspace/API/New folder", a.folderUI)
	}
}

// The room under the tree has a menu of its own, for what goes at the top
// level; a row there keeps the row's menu. An open draft adds no New request
// row to the tree.
func TestBlankCollectionsMenuCreatesAtTheTopLevel(t *testing.T) {
	a := libraryApp(t)
	a.openCompose()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	inTree := 0
	for _, n := range tt.Access().Nodes {
		if n.Label == locales.NewRequest() && n.Bounds.X < 220 && n.Bounds.Y > 110 {
			inTree++
		}
	}
	if inTree != 0 {
		t.Fatalf("the tree still has %d New request rows", inTree)
	}
	blank := ui.Point{X: 100, Y: 600}
	tt.RightClickAt(blank)
	if menu, want := drawnMenu(tt), []string{locales.NewRequest(), locales.NewCollectionMenu()}; !slices.Equal(menu, want) {
		t.Fatalf("the blank part's menu is %q, want %q", menu, want)
	}
	if err := pickMenu(tt, locales.NewCollectionMenu()); err != nil {
		t.Fatal(err)
	}
	if !a.folderUI.open || a.folderUI.draft.Path != "New collection" || a.folderUI.draft.Auth.Type != "None" {
		t.Fatalf("New collection opened %+v", a.folderUI)
	}
}

// An API contract's row has its own actions: opening it, validating and
// saving its source, and exporting or creating a collection from it.
func TestAPIContractRowMenu(t *testing.T) {
	a := workspaceApp()
	a.addAPI(apiSpec{ID: "menu-api", Source: `{"openapi":"3.0.3","info":{"title":"Menu API","version":"1"},"paths":{}}`}, true)
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick(locales.ApiTitle("Menu API")); err != nil {
		t.Fatalf("right-click the API contract: %v", err)
	}
	menu := drawnMenu(tt)
	for _, label := range []string{locales.Open(), locales.Validate(), locales.SaveApi(), locales.ExportOpenapi(), locales.CreateCollectionFromOpenapi()} {
		if !slices.Contains(menu, label) {
			t.Fatalf("the API contract menu is missing %q: %q", label, menu)
		}
	}
}

// A collection or folder's name edits in place: Rename in its menu shows an
// input on the row, and Enter writes the name without opening the settings
// dialog.
func TestCollectionFolderRenamesInline(t *testing.T) {
	a := libraryApp(t)
	if err := a.writeLibrary(nil, []request.Folder{{Path: "Shop"}}); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	tt.Frame()
	if err := tt.RightClick("Shop"); err != nil {
		t.Fatalf("right-click the folder name: %v", err)
	}
	if err := pickMenu(tt, locales.RenameNamed("Shop")); err != nil {
		t.Fatalf("choose Rename: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Rename Shop"); !ok {
		t.Fatalf("the folder name did not become an input: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.folders) != 1 || a.folders[0].Path != "Renamed" {
		t.Fatalf("folders after inline rename = %+v", a.folders)
	}
	if _, ok := tt.Find("Rename Shop"); ok {
		t.Fatal("the inline editor stayed open after Enter")
	}
}

// A cell that shows no text of its own still opens the row's menu: a
// right-click anywhere on the row, here its Duration cell, names the same
// exchange actions as the path did, and chooses the row under the pointer.
func TestTableRowMenuOpensFromADurationCell(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	var rows []ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "0 ms" {
			rows = append(rows, info.Bounds)
		}
	}
	if len(rows) < 2 {
		t.Fatalf("the two rows' durations are not drawn: %v", tt.Texts())
	}
	// The second row, whose duration cell holds no menu of its own.
	target := rows[1]
	tt.RightClickAt(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H/2})
	tt.Frame()
	menu := drawnMenu(tt)
	if !slices.Contains(menu, locales.Replay()) {
		t.Fatalf("right-clicking Duration opened %q, want the row menu", menu)
	}
	if a.pickedID != 2 {
		t.Fatalf("right-clicking the second row chose id %d, want 2", a.pickedID)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// The empty part of the cell, beside its text, opens it too.
	tt.RightClickAt(ui.Point{X: target.X - 16, Y: target.Y + target.H/2})
	tt.Frame()
	if menu := drawnMenu(tt); !slices.Contains(menu, locales.Replay()) {
		t.Fatalf("right-clicking beside the Duration text opened %q, want the row menu", menu)
	}
}

// The table row's menu is the exchange menu the inspector offers: the
// inspector adds its own pane choices, but every row action is there in the
// same order.
func TestTableRowMenuIsInTheInspectorMenu(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 800)
	tt.Frame()
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatalf("select the row: %v", err)
	}
	tt.Frame()
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatalf("right-click: %v", err)
	}
	row := drawnMenu(tt)
	if len(row) == 0 {
		t.Fatal("the row's menu is empty")
	}
	items := slices.DeleteFunc(slices.Clone(row), func(label string) bool { return label == "-" })
	index := func(label string) int { return slices.Index(items, label) }
	if len(items) < 2 || items[0] != locales.CaptureNumberMethodURL(1, "GET", "/projects") || items[1] != locales.CopyUrl() {
		t.Fatalf("the row's menu should name the request then offer Copy URL: %q", items)
	}
	for _, pair := range [][2]string{
		{"Copy", "Filter captures"},
		{"Filter captures", locales.PinToTheTop()},
		{locales.PinToTheTop(), "Mark"},
		{"Mark", "Compare"},
		{locales.SaveAsRequest(), "Save as regression…"},
		{"Save as regression…", locales.SaveEvidenceToSessions()},
		{locales.SaveEvidenceToSessions(), "Create collection…"},
		{"Create collection…", "Tools"},
		{"Tools", "Replay"},
		{"Replay", "Advanced replay…"},
		{"Advanced replay…", "Delete"},
	} {
		if index(pair[0]) < 0 || index(pair[1]) < 0 || index(pair[0]) >= index(pair[1]) {
			t.Fatalf("%q does not come before %q: %q", pair[0], pair[1], items)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click(locales.InspectorOptions()); err != nil {
		t.Fatalf("open the inspector menu: %v", err)
	}
	inspector := drawnMenu(tt)
	next := 0
	for _, label := range inspector {
		if next < len(row) && label == row[next] {
			next++
		}
	}
	if next != len(row) {
		t.Fatalf("the inspector menu is missing row actions from %q: %q", row[next:], inspector)
	}
}

// A header's right-click menu changes the table: choosing a column hides it.
func TestTableHeaderMenuChoosesAColumn(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 800)
	tt.Frame()
	if !a.columnShown("status") {
		t.Fatal("the status column starts hidden")
	}
	if err := tt.RightClick("Status"); err != nil {
		t.Fatalf("right-click the header: %v", err)
	}
	if err := pickMenu(tt, "Status"); err != nil {
		t.Fatalf("choose the column: %v", err)
	}
	tt.Frame()
	if a.columnShown("status") {
		t.Fatal("choosing Status in the header menu left the column shown")
	}
}

// drawnMenu is the menu drawn in the window, as its item labels with "-"
// between groups. The app draws its menus in the window, where tt.Menu, the
// system's menu, sees nothing: the items are the menu rows' accessibility
// nodes, also those a short window clips.
func drawnMenu(tt *ui.Tester) []string {
	tree := tt.Access()
	menus := make(map[int]bool)
	for _, n := range tree.Nodes {
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			menus[n.Parent] = true
		}
	}
	var out []string
	for _, n := range tree.Nodes {
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			out = append(out, n.Label)
		case ui.RoleSeparator:
			if menus[n.Parent] {
				out = append(out, "-")
			}
		}
	}
	return out
}
