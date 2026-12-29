package app

import (
	"encoding/json/v2"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// playgroundApp is an app with a private library, environments file and
// settings path, so seeding and the address writes touch no real data.
func playgroundApp(t *testing.T) *app {
	t.Helper()
	a := workspaceApp()
	a.requests, a.folders = nil, nil
	a.flows, a.pending = nil, nil
	a.responseRefs = &request.Responses{}
	a.library.root = filepath.Join(t.TempDir(), "collections")
	a.library.backupDir = t.TempDir()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(a.stopPlayground)
	return a
}

func playgroundRequestByID(t *testing.T, a *app, id string) savedRequest {
	t.Helper()
	at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id })
	if at < 0 {
		t.Fatalf("no Playground request %q in %d requests", id, len(a.requests))
	}
	return a.requests[at]
}

func TestPlaygroundLeavesExistingRequestFilesAlone(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	if err := os.MkdirAll(a.library.root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.library.root, "Ping.request.json")
	original := `{"name":"Ping","method":"GET","url":"https://example.test/"}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	if got, err := os.ReadFile(path); err != nil || string(got) != original {
		t.Fatalf("Playground changed an existing request: %v", err)
	}
	a.loadRequestAssets()
	if len(a.requests) != len(playgroundOrder())+1 {
		t.Fatalf("reloaded %d requests, want Playground and Ping", len(a.requests))
	}
}

// A first launch seeds the Playground through the library files, and every
// request survives them unchanged; a launch with settings already written
// leaves the library alone.
func TestFirstLaunchSeedsThePlayground(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	seeded := slices.Clone(a.requests)
	if len(seeded) != len(playgroundOrder()) {
		t.Fatalf("first launch seeded %d requests, want all %d", len(seeded), len(playgroundOrder()))
	}
	for _, protocol := range []string{"", "gRPC", "Socket.IO", "MQTT", "MCP"} {
		if !slices.ContainsFunc(seeded, func(r savedRequest) bool { return r.Protocol == protocol }) {
			t.Fatalf("the Playground has no %q request", protocol)
		}
	}
	if !slices.ContainsFunc(a.folders, func(f request.Folder) bool {
		return f.Path == "Playground" && slices.ContainsFunc(f.Variables, func(v request.Variable) bool { return v.Name == "baseUrl" && v.Initial == "" })
	}) {
		t.Fatalf("Playground collection settings = %+v", a.folders[0])
	}
	if got := a.library.folderOrder["Playground"]; len(got) < 14 || got[0] != "Learn" || got[1] != "Request methods" {
		t.Fatalf("top-level folder order = %q", got)
	}
	// The seed is the normal request/folder formats, not an in-memory shortcut.
	requests, folders, _, err := loadLibrary(a.library.root)
	if err != nil || len(folders) != len(a.folders) {
		t.Fatalf("library on disk = %d requests, %d folders, %v", len(requests), len(folders), err)
	}
	for _, want := range seeded {
		at := slices.IndexFunc(requests, func(r savedRequest) bool { return r.ID == want.ID })
		if at < 0 {
			t.Fatalf("%s is not on disk", want.ID)
		}
		got, _ := json.Marshal(requests[at])
		wantJSON, _ := json.Marshal(want)
		if string(got) != string(wantJSON) {
			t.Fatalf("%s changed on disk:\n got %s\nwant %s", want.ID, got, wantJSON)
		}
	}

	b := playgroundApp(t)
	if err := os.WriteFile(b.settingsPath, []byte("{\"version\":1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.firstRun = false
	b.loadRequestAssets()
	b.seedPlaygroundOnFirstLaunch()
	if len(b.requests) != 0 {
		t.Fatalf("an existing settings file still seeded %d requests", len(b.requests))
	}
}

// The settings file is the launch's own switch: a fresh data root seeds the
// Playground, while a root that already has settings leaves its library alone.
func TestNewAppSeedsThePlaygroundOnlyOnAFirstLaunch(t *testing.T) {
	t.Run("first launch", func(t *testing.T) {
		root, home := t.TempDir(), t.TempDir()
		datadir.Reset()
		t.Cleanup(datadir.Reset)
		t.Setenv(datadir.Env, root)
		useTempHome(t, home)
		a := newApp()
		t.Cleanup(a.views.stopSearch)
		t.Cleanup(a.stopPlayground)
		if a.srv != nil {
			t.Cleanup(func() { _ = a.srv.Close() })
		}
		if got := len(a.playgroundRequests()); got != len(playgroundOrder()) {
			t.Fatalf("a first launch loaded %d Playground requests, want %d", got, len(playgroundOrder()))
		}
	})
	t.Run("existing settings", func(t *testing.T) {
		root, home := t.TempDir(), t.TempDir()
		datadir.Reset()
		t.Cleanup(datadir.Reset)
		t.Setenv(datadir.Env, root)
		useTempHome(t, home)
		if err := writeSettings(filepath.Join(root, "settings.json"), settings{}, ""); err != nil {
			t.Fatal(err)
		}
		a := newApp()
		t.Cleanup(a.views.stopSearch)
		t.Cleanup(a.stopPlayground)
		if a.srv != nil {
			t.Cleanup(func() { _ = a.srv.Close() })
		}
		if got := len(a.playgroundRequests()); got != 0 {
			t.Fatalf("an existing settings file still seeded %d Playground requests", got)
		}
	})
}

// drainPlaygroundFlows waits for the sends' flows, then hands them to the
// Live table.
func drainPlaygroundFlows(t *testing.T, a *app, want int) []capture.Flow {
	t.Helper()
	var got []capture.Flow
	deadline := time.After(3 * time.Second)
	for len(got) < want {
		select {
		case f := <-a.srv.Flows():
			got = append(got, f)
		case <-deadline:
			t.Fatalf("only %d of %d flows arrived", len(got), want)
		}
	}
	for {
		select {
		case f := <-a.srv.Flows():
			got = append(got, f)
		default:
			a.pending = append(a.pending, got...)
			a.drain()
			return got
		}
	}
}

func executePlayground(t *testing.T, a *app, id string) request.Execution {
	t.Helper()
	r := playgroundRequestByID(t, a, id)
	return r.Execute(t.Context(), a.srv, a.sendContext(r.Request), a.activeVars(), nil)
}

// Sends from the seeded collection reach the Playground's server through the
// capture proxy with the app's own variable scopes and auth, their tests
// pass, and each lands in Live.
func TestPlaygroundRunsThroughCaptureAndLive(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	a.srv = requestProxy(t)
	path, ok := a.playgroundPath()
	if !ok {
		t.Fatal("seeded library has no Playground collection path")
	}
	if err := a.startPlayground(path); err != nil {
		t.Fatal(err)
	}
	for name, value := range a.playground.Variables() {
		if current := a.folderCurrent[path][name]; current != value {
			t.Fatalf("%s Current = %q, want %q", name, current, value)
		}
	}
	for _, id := range []string{"playground-get-query", "playground-collection-variable", "playground-inherited", "playground-oauth2"} {
		got := executePlayground(t, a, id)
		if got.Err != nil || got.Response == nil || len(got.Tests) == 0 {
			t.Fatalf("%s = %+v", id, got)
		}
		for _, test := range got.Tests {
			if !test.Pass {
				t.Fatalf("%s: %q failed: %s", id, test.Name, test.Error)
			}
		}
	}
	flows := drainPlaygroundFlows(t, a, 5) // OAuth 2.0 fetches its token first
	for _, path := range []string{"/get", "/users/1", "/basic-auth/playground/secret", "/oauth/token", "/oauth/me"} {
		if !slices.ContainsFunc(flows, func(f capture.Flow) bool { p, _, _ := strings.Cut(f.Path, "?"); return p == path }) {
			t.Fatalf("%s did not go through the proxy: %+v", path, flows)
		}
		if !slices.ContainsFunc(a.flows, func(f flow) bool { p, _, _ := strings.Cut(f.path, "?"); return p == path }) {
			t.Fatalf("%s is not in Live", path)
		}
	}
}

// The palette action restores a deleted Playground instead of leaving the
// user with an empty library, and starts its server.
func TestOpenPlaygroundRestoresADeletedCollection(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	if err := a.writeLibrary(nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(a.requests) != 0 {
		t.Fatalf("delete left %d requests", len(a.requests))
	}
	a.openPlayground()
	if len(a.playgroundRequests()) != len(playgroundOrder()) {
		t.Fatalf("Open the Playground restored %d requests, want %d", len(a.playgroundRequests()), len(playgroundOrder()))
	}
	if a.requestDocument == nil || a.requestDocument.assetID != playgroundOrder()[0] {
		t.Fatalf("the action opened %+v, want %s", a.requestDocument, playgroundOrder()[0])
	}
	if a.requestDocument.composeTab != composeTabDocs || a.requestDocument.description == "" {
		t.Fatal("opening the first lesson should show its instructions")
	}
	path, _ := a.playgroundPath()
	if a.playground == nil || !strings.HasPrefix(a.folderCurrent[path]["baseUrl"], "http://127.0.0.1:") {
		t.Fatalf("restored Playground has no server/baseUrl: %+v current %q", a.playground, a.folderCurrent[path]["baseUrl"])
	}
}

// Deleting the Playground stops its server; Undo starts it again and points
// the collection at its new ports, and Redo stops it once more.
func TestPlaygroundServerFollowsADeletionAndItsUndo(t *testing.T) {
	a := playgroundApp(t)
	a.openPlayground()
	path, ok := a.playgroundPath()
	if !ok || a.playground == nil {
		t.Fatal("Open the Playground started no server")
	}
	first := a.playground.HTTP
	keys := func() (out []string) {
		for _, r := range a.requests {
			out = append(out, r.key())
		}
		return out
	}
	order := keys()
	folderOrder := cloneFolderOrder(a.library.folderOrder)
	a.confirmDeleteFolder(path)
	if _, err := a.deleteAssets(a.deleting); err != nil {
		t.Fatal(err)
	}
	stopped := func(step, addr string) {
		t.Helper()
		if a.playground != nil {
			t.Fatalf("%s left the server running", step)
		}
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			_ = c.Close()
			t.Fatalf("%s: %s still answers", step, addr)
		}
	}
	stopped("delete", first)
	for range 2 {
		a.undo()
		if a.playground == nil {
			t.Fatal("Undo did not start the server again")
		}
		second := a.playground.HTTP
		if got := keys(); !slices.Equal(got, order) {
			t.Fatalf("Undo changed the order of the requests: %q, want %q", got, order)
		}
		_, _, files, err := loadLibrary(a.library.root)
		if err != nil {
			t.Fatal(err)
		}
		if got := readFolderOrder(files); !reflect.DeepEqual(got, folderOrder) {
			t.Fatalf("folder order on disk after Undo = %q, want %q", got, folderOrder)
		}
		if got := a.folderCurrent[path]["baseUrl"]; got != "http://"+second {
			t.Fatalf("after Undo baseUrl is %q, want the server at %s", got, second)
		}
		c, err := net.DialTimeout("tcp", second, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		a.redo()
		stopped("redo", second)
		if len(a.requests) != 0 {
			t.Fatalf("Redo left %d requests", len(a.requests))
		}
	}
}

// The Collections menu offers to remove the Playground only while there is
// one, and says that a request being edited stays.
func TestCollectionsMenuRemovesThePlayground(t *testing.T) {
	a := playgroundApp(t)
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	showCollections(t, tt)
	if err := tt.Click(locales.CollectionOptions()); err != nil {
		t.Fatal(err)
	}
	if menu := drawnMenu(tt); slices.Contains(menu, locales.RemovePlayground()) {
		t.Fatalf("the menu offers to remove a Playground that is not there: %q", menu)
	}
	tt.Key(0, ui.KeyEscape)
	a.openPlayground()
	a.requestDocument.composeURL += "&edited=1"
	tt.Frame()
	if err := tt.Click(locales.CollectionOptions()); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.RemovePlayground()); err != nil {
		t.Fatal(err)
	}
	want := locales.DeleteCanBeUndone(locales.DeleteKeepsEdited(locales.DeleteDetail(len(playgroundOrder())), 1))
	if !tt.HasText(want) {
		t.Fatalf("the confirmation does not say %q: %q", want, tt.Texts())
	}
}

// Running the Playground checks every request a run can send and leaves the
// MQTT and MCP documents, which only their interactive clients open, unchecked.
func TestRunnerLeavesInteractiveOnlyDocumentsUnchecked(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	path, _ := a.playgroundPath()
	a.openRunnerFor(path)
	if len(a.runner.steps) != len(playgroundOrder()) {
		t.Fatalf("the Runner lists %d steps, want %d", len(a.runner.steps), len(playgroundOrder()))
	}
	for _, step := range a.runner.steps {
		interactive := step.request.Protocol == "MQTT" || step.request.Protocol == "MCP"
		if step.enabled == interactive {
			t.Fatalf("%s (%q) enabled = %v", step.request.ID, step.request.Protocol, step.enabled)
		}
	}
}

// A WebSocket whose scheme comes from a variable, as the Playground's
// {{wsUrl}}/ws/echo, opens with its saved messages in the editor and sends
// them all, as one written ws:// does.
func TestWebSocketWithAVariableSchemeKeepsItsMessages(t *testing.T) {
	a := playgroundApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	a.srv = requestProxy(t)
	path, _ := a.playgroundPath()
	if err := a.startPlayground(path); err != nil {
		t.Fatal(err)
	}
	a.openSaved(playgroundRequestByID(t, a, "playground-ws-echo").key())
	d := a.requestDocument
	if !a.isWebSocket(d) {
		t.Fatalf("%q is not a WebSocket", d.composeURL)
	}
	a.openSocket()
	if want := a.playground.Variables()["wsUrl"] + "/ws/echo"; a.socket.url != want {
		t.Fatalf("WebSocket session URL = %q, want %q", a.socket.url, want)
	}
	r := d.value()
	if len(r.WebSocket.Messages) != 3 || r.WebSocket.WaitMS != 1000 {
		t.Fatalf("the draft keeps %+v", r.WebSocket)
	}
	got := r.Execute(t.Context(), a.srv, a.sendContext(r.Request), a.activeVars(), nil)
	if got.Err != nil || len(got.Replies) != 3 {
		t.Fatalf("send = %v, replies %q", got.Err, got.Replies)
	}
	a.openSaved(playgroundRequestByID(t, a, "playground-sse").key())
	a.openSSE()
	if want := a.playground.Variables()["baseUrl"] + "/sse?count=5&interval=500"; a.sse.url != want {
		t.Fatalf("SSE session URL = %q, want %q", a.sse.url, want)
	}
}
