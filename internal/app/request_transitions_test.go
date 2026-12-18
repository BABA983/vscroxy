package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSchemaLabelFollowsEndpoint(t *testing.T) {
	a, d := graphQLDraft(t)
	d.graphql.Schema, d.graphql.SchemaSource = appGraphQLSchema, d.composeURL
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click(locales.Url()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.RefreshSchema()) {
		t.Fatal("current endpoint should offer schema refresh")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.test/other")
	tt.Frame()
	if !tt.HasText(locales.FetchSchema()) || tt.HasText(locales.RefreshSchema()) {
		t.Fatal("new endpoint still offers refresh for previous schema")
	}
}

func TestOriginalTabFollowsMethodEdit(t *testing.T) {
	a := workspaceApp()
	d := a.editCapture(a.flows[0])
	tt := newTester(t, a.view, 2400, 900)
	if err := tt.Click(locales.Method()); err != nil {
		t.Fatal(err)
	}
	if d.dirty() || tt.HasText(locales.OriginalTab()) {
		t.Fatal("expected an untouched capture")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("PATCH")
	tt.Frame()
	if !d.dirty() || !tt.HasText(locales.OriginalTab()) {
		t.Fatal("method edit did not reveal Original")
	}
}

func TestURLUndoRestoresParameterDescriptions(t *testing.T) {
	a := libraryApp(t)
	const url = "https://example.test/items?tag=one&tag=two"
	descriptions := []string{"First", "Second"}
	a.addDocument(savedRequest{Name: "Test", Method: "GET", URL: url, QueryDescriptions: descriptions}, "")
	d := a.requestDocument
	if !a.saveDocument(d) {
		t.Fatal("initial save failed")
	}
	d.composeTab = composeTabBody
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click(locales.Url()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.test/items")
	tt.Frame()
	if !d.dirty() || len(d.value().QueryDescriptions) != 0 {
		t.Fatal("deleted parameters still in draft")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if d.composeURL != url || d.dirty() || !a.saveDocument(d) {
		t.Fatal("undo did not restore the saved draft")
	}
	rows, _, _, err := loadLibrary(a.library.root)
	if err != nil || len(rows) != 1 || !slices.Equal(rows[0].QueryDescriptions, descriptions) {
		t.Fatal("saving after undo lost duplicate parameter descriptions")
	}
}

func TestInlineSaveKeepsDocument(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click(locales.EditRequest()); err != nil {
		t.Fatal(err)
	}
	d := a.requestDocument
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	tt.Frame()
	if d == nil || !a.renameOpen || a.requestDocument != d || !tt.HasText(locales.Name()) {
		t.Fatal("deferred save lost the inline draft or its name field")
	}
}

func TestQueuedSendAfterCaptureSelection(t *testing.T) {
	a := workspaceApp()
	a.menu()
	tt := newTester(t, a.view, 1280, 800)
	for _, label := range []string{locales.EditRequest(), locales.Url()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	step(tt)
	if !a.workbench.menuItems["request.send"].IsEnabled() {
		t.Fatal("send was not initially available")
	}
	a.workbench.menuAction = "request.send"
	a.picked = 1 - a.picked
	a.pickedID = a.flows[a.visible[a.picked]].id
	step(tt)
	if a.requestDocument != nil || a.workbench.menuAction != "" || len(a.notices) != 0 || a.workbench.menuItems["request.send"].IsEnabled() {
		t.Fatal("queued Send still targeted the previous inline draft")
	}
}

func TestQuitJoinsSendAfterReopen(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer s.Close()
	defer close(release)
	a := workspaceApp()
	a.srv = requestProxy(t)
	d := openCleanTab(a, "Slow", s.URL)
	if !a.sendComposed() {
		t.Fatal("send did not start")
	}
	awaitChan(t, started, "request never started")
	done := d.sendDone
	a.closeDocument(d)
	if !slices.Contains(a.closingWorkers, (<-chan struct{})(done)) {
		t.Fatal("closed tab lost its send worker")
	}
	if !a.reopenClosedDocument() || a.requestDocument == d || a.requestDocument.sendDone != nil || a.requestDocument.composeWaiting {
		t.Fatal("reopened tab inherited a pending send")
	}
	a.stopDocuments()
	select {
	case <-done:
	default:
		t.Fatal("quit returned before the closed tab's send finished")
	}
}

func TestPasteCurlRetiresInflightSend(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer s.Close()
	a, d, tt := pastedURLApp(t)
	a.srv = requestProxy(t)
	d.setURL(s.URL)
	step(tt)
	if !a.sendComposed() {
		t.Fatal("send did not start")
	}
	run, cancel := d.sentRun, d.sendCancel
	cancelled := false
	d.sendCancel = func() { cancelled = true; cancel() }
	func() {
		defer close(release)
		awaitChan(t, started, "request never started")
		step(tt)
		pasteURL(t, tt, "curl 'https://example.test/new'")
	}()
	if !cancelled {
		t.Fatal("replacement did not cancel the old send")
	}
	a.mu.Lock()
	a.requestResults = append(a.requestResults, requestResult{document: d, run: run, summary: "stale"})
	a.mu.Unlock()
	step(tt)
	if d.composeURL != "https://example.test/new" || d.composeWaiting || d.sendCancel != nil || d.response != nil || d.sentRun != "" || d.composeResult == "stale" {
		t.Fatal("old send still owns the replacement")
	}
}
