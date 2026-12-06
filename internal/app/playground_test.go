package app

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/request"
)

// sampleAPIApp is an app with a private library, environments file and
// settings path, so seeding and the mock URL write touch no real data.
func sampleAPIApp(t *testing.T) *app {
	t.Helper()
	a := workspaceApp()
	a.requests, a.folders = nil, nil
	a.flows, a.pending = nil, nil
	a.responseRefs = &request.Responses{}
	a.library.root = filepath.Join(t.TempDir(), "collections")
	a.library.backupDir = t.TempDir()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	return a
}

func sampleRequestByID(t *testing.T, a *app, id string) savedRequest {
	t.Helper()
	at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id })
	if at < 0 {
		t.Fatalf("no sample request %q in %d requests", id, len(a.requests))
	}
	return a.requests[at]
}

// A first launch seeds the sample collection through the library files; a
// launch with settings already written leaves the library alone.
func TestFirstLaunchSeedsTheSampleCollection(t *testing.T) {
	a := sampleAPIApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedSampleCollectionOnFirstLaunch()
	if len(a.requests) != len(sampleRequestOrder) {
		t.Fatalf("first launch seeded %d requests, want %d: %+v", len(a.requests), len(sampleRequestOrder), a.requests)
	}
	for _, id := range sampleRequestOrder {
		r := sampleRequestByID(t, a, id)
		if r.Name == "" || r.Description == "" || len(r.Examples) == 0 {
			t.Fatalf("sample request %q is incomplete: %+v", id, r)
		}
		if r.Method == "" || !strings.HasPrefix(r.URL, "{{baseUrl}}/") {
			t.Fatalf("sample request %q has %s %q", id, r.Method, r.URL)
		}
	}
	if r := sampleRequestByID(t, a, "sample-profile"); !strings.Contains(r.Headers, `{{response "Log in" "/access_token"}}`) {
		t.Fatalf("profile header = %q", r.Headers)
	}
	if !slices.ContainsFunc(a.folders, func(f request.Folder) bool {
		return f.Path == "Sample API" && len(f.Variables) == 1 && f.Variables[0].Name == "baseUrl" && f.Variables[0].Initial == ""
	}) {
		t.Fatalf("sample collection settings = %+v", a.folders)
	}
	// The seed is the normal request/folder formats, not an in-memory shortcut.
	requests, folders, _, err := loadLibrary(a.library.root)
	if err != nil || len(requests) != len(sampleRequestOrder) ||
		!slices.ContainsFunc(requests, func(r savedRequest) bool { return r.Collection == "Sample API/Basics" }) ||
		!slices.ContainsFunc(folders, func(f request.Folder) bool { return f.Path == "Sample API" }) {
		t.Fatalf("library on disk = %d requests, %d folders, %v", len(requests), len(folders), err)
	}

	b := sampleAPIApp(t)
	if err := os.WriteFile(b.settingsPath, []byte("{\"version\":1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.firstRun = false
	b.loadRequestAssets()
	b.seedSampleCollectionOnFirstLaunch()
	if len(b.requests) != 0 {
		t.Fatalf("an existing settings file still seeded %d requests", len(b.requests))
	}
}

// The settings file is the launch's own switch: a fresh data root seeds the
// sample, while a root that already has settings leaves its library alone.
func TestNewAppSeedsTheSampleOnlyOnAFirstLaunch(t *testing.T) {
	t.Run("first launch", func(t *testing.T) {
		root, home := t.TempDir(), t.TempDir()
		datadir.Reset()
		t.Cleanup(datadir.Reset)
		t.Setenv(datadir.Env, root)
		useTempHome(t, home)
		a := newApp()
		t.Cleanup(a.views.stopSearch)
		if a.srv != nil {
			t.Cleanup(func() { _ = a.srv.Close() })
		}
		if got := len(a.sampleRequests()); got != len(sampleRequestOrder) {
			t.Fatalf("a first launch loaded %d sample requests, want %d", got, len(sampleRequestOrder))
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
		if a.srv != nil {
			t.Cleanup(func() { _ = a.srv.Close() })
		}
		if got := len(a.sampleRequests()); got != 0 {
			t.Fatalf("an existing settings file still seeded %d sample requests", got)
		}
	})
}

// drainSampleFlows waits for the send's flow, then hands it to the Live table.
func drainSampleFlows(t *testing.T, a *app, want int) []capture.Flow {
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

func executeSample(t *testing.T, a *app, id string) request.Execution {
	t.Helper()
	r := sampleRequestByID(t, a, id)
	return r.Execute(t.Context(), a.srv, a.sendContext(r.Request), a.activeVars(), nil)
}

// The sample mock answers every request through the capture proxy, and each
// send lands in Live. The profile send resolves its Bearer token by sending
// Log in first.
func TestSampleAPIRunsThroughCaptureAndLive(t *testing.T) {
	a := sampleAPIApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedSampleCollectionOnFirstLaunch()
	a.srv = requestProxy(t)
	path, ok := a.sampleCollectionPath()
	if !ok {
		t.Fatal("seeded library has no sample collection path")
	}
	m, err := a.startSampleMock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.stopCollectionMocks)
	if current := a.folderCurrent[path]["baseUrl"]; current != m.url {
		t.Fatalf("baseUrl Current = %q, mock URL = %q", current, m.url)
	}

	list := executeSample(t, a, "sample-list-users")
	if list.Err != nil || list.Response == nil || list.Response.Status != 200 {
		t.Fatalf("List users = %+v, response %+v", list, list.Response)
	}
	var users []struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal([]byte(list.Response.ResponseBody), &users); err != nil || len(users) != 3 {
		t.Fatalf("List users body = %q (%v)", list.Response.ResponseBody, err)
	}
	drainSampleFlows(t, a, 1)
	if !slices.ContainsFunc(a.flows, func(f flow) bool { return f.path == "/users" && f.status == 200 }) {
		t.Fatalf("List users is not in Live: %+v", a.flows)
	}

	start := time.Now()
	slow := executeSample(t, a, "sample-slow-response")
	if slow.Response == nil || slow.Response.Status != 200 {
		t.Fatalf("Slow response = %+v, response %+v", slow, slow.Response)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond {
		t.Fatalf("Slow response took %v, want at least 1.5s", elapsed)
	}
	drainSampleFlows(t, a, 1)
	if !slices.ContainsFunc(a.flows, func(f flow) bool { return f.path == "/slow" }) {
		t.Fatalf("Slow response is not in Live: %+v", a.flows)
	}

	errorSend := executeSample(t, a, "sample-server-error")
	if errorSend.Response == nil || errorSend.Response.Status != 500 {
		t.Fatalf("Server error = %+v, response %+v", errorSend, errorSend.Response)
	}
	drainSampleFlows(t, a, 1)
	if !slices.ContainsFunc(a.flows, func(f flow) bool { return f.path == "/error" && f.status == 500 }) {
		t.Fatalf("Server error is not in Live: %+v", a.flows)
	}

	profile := executeSample(t, a, "sample-profile")
	if profile.Err != nil || profile.Response == nil || profile.Response.Status != 200 {
		t.Fatalf("Get my profile = %+v, response %+v", profile, profile.Response)
	}
	flows := drainSampleFlows(t, a, 2)
	if !slices.ContainsFunc(flows, func(f capture.Flow) bool {
		return f.Path == "/login" && f.Status == 200
	}) {
		t.Fatalf("Log in did not run for the profile reference: %+v", flows)
	}
	me := slices.IndexFunc(flows, func(f capture.Flow) bool { return f.Path == "/me" })
	if me < 0 || flows[me].RequestHeader.Get("Authorization") != "Bearer sample-token" {
		t.Fatalf("profile request did not carry the resolved token: %+v", flows)
	}
	if !slices.ContainsFunc(a.flows, func(f flow) bool { return f.path == "/me" }) {
		t.Fatalf("Get my profile is not in Live: %+v", a.flows)
	}
}

// The palette action restores a deleted sample collection instead of leaving
// the user with an empty library.
func TestTrySampleAPIRestoresADeletedCollection(t *testing.T) {
	a := sampleAPIApp(t)
	a.firstRun = true
	a.loadRequestAssets()
	a.seedSampleCollectionOnFirstLaunch()
	if err := a.writeLibrary(nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(a.requests) != 0 {
		t.Fatalf("delete left %d requests", len(a.requests))
	}
	a.trySampleAPI()
	t.Cleanup(a.stopCollectionMocks)
	if len(a.sampleRequests()) != len(sampleRequestOrder) {
		t.Fatalf("Try the sample API restored %d requests, want %d", len(a.sampleRequests()), len(sampleRequestOrder))
	}
	if a.requestDocument == nil || a.requestDocument.assetID != "sample-list-users" {
		t.Fatalf("the action opened %+v, want List users", a.requestDocument)
	}
	path, _ := a.sampleCollectionPath()
	if m := a.mocks[path]; m == nil || a.folderCurrent[path]["baseUrl"] != m.url {
		t.Fatalf("restored sample has no mock/baseUrl: mock %+v current %q", m, a.folderCurrent[path]["baseUrl"])
	}
}
