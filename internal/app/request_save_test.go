package app

import (
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestDraftTargetShowsPageWithoutCredentials(t *testing.T) {
	const raw = "https://user:pass@shop.test/items/{{uid}}?page=3&%74oken=hidden&page=4&code=private#fragment"
	const path = "/items/{{uid}}?page=3&%74oken=•••&page=4&code=•••"
	if draftTarget(raw, "https://shop.test/orders") != path || draftTarget(raw, "https://shop.test:8443/orders") != "https://shop.test"+path {
		t.Fatal("draft target lost query context, exposed credentials or hid the host change")
	}
}

func TestSavingFirstRequestKeepsLastAttemptMatched(t *testing.T) {
	a := libraryApp(t)
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/items"}, "")
	d := a.requestDocument
	d.sent, d.sentSet = d.draft(), true
	d.response = &capture.Flow{Status: 200, ResponseBody: "ok"}
	a.requestQuery = "unrelated"
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !a.saveComposed() {
		t.Fatal("could not save draft")
	}
	step(tt)
	if tt.HasText(locales.UntitledRequest()) || !tt.HasText("/items") || d.composeName != "/items" || a.requestQuery != "" {
		t.Fatalf("the editor did not adopt the saved title: %v", tt.Texts())
	}
	if !tt.HasText(locales.DraftMatchesLastAttempt()) {
		t.Fatalf("saving changed the last attempt: %v", tt.Texts())
	}
	d.composeURL += "?page=2"
	step(tt)
	if !tt.HasText(locales.DraftChangedNotSent()) {
		t.Fatal("editing the URL did not mark the draft as changed")
	}
	if !a.dirtyRequests.PeekHas(d.savedKey) {
		t.Fatal("saved row did not reflect the edit")
	}
	a.saveRequestSoon(d)
	step(tt)
	step(tt)
	if d.dirty() || a.dirtyRequests.PeekHas(d.savedKey) {
		t.Fatal("deferred save left the saved row dirty")
	}
}

// A click on Save can arrive in the same input batch as the last keystroke.
// Releasing the button asks for the save, and every field that batch wrote
// is part of what it writes.
func TestRequestSavePicksUpEveryTabsPendingEdit(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*requestDocument)
		want func(*testing.T, savedRequest)
	}{
		{
			name: "checks status",
			set:  func(d *requestDocument) { d.checks.Status = "200" },
			want: func(t *testing.T, r savedRequest) {
				if r.Checks.Status != "200" {
					t.Errorf("checks status %q, want 200", r.Checks.Status)
				}
			},
		},
		{
			name: "params",
			set: func(d *requestDocument) {
				d.composeURL = "https://api.example.com/projects?q=one"
				d.querySource, d.queryRows = d.composeURL, []request.Field{{Name: "q", Value: "one"}}
			},
			want: func(t *testing.T, r savedRequest) {
				if r.URL != "https://api.example.com/projects?q=one" {
					t.Errorf("URL %q, want the typed query", r.URL)
				}
			},
		},
		{
			name: "headers",
			set: func(d *requestDocument) {
				d.headerRows = []request.Field{{Name: "X-Test", Value: "yes"}}
			},
			want: func(t *testing.T, r savedRequest) {
				if !strings.Contains(r.Headers, "X-Test: yes") {
					t.Errorf("headers %q, want X-Test: yes", r.Headers)
				}
			},
		},
		{
			name: "auth",
			set: func(d *requestDocument) {
				d.auth = request.Auth{Type: "Bearer", Token: "typed-token"}
			},
			want: func(t *testing.T, r savedRequest) {
				if r.Auth.Token != "typed-token" {
					t.Errorf("auth token %q, want the typed one", r.Auth.Token)
				}
			},
		},
		{
			name: "settings",
			set: func(d *requestDocument) {
				timeout := 7
				d.settings.TimeoutSeconds = &timeout
			},
			want: func(t *testing.T, r savedRequest) {
				if r.Settings.TimeoutSeconds == nil || *r.Settings.TimeoutSeconds != 7 {
					t.Errorf("timeout %v, want the typed 7", r.Settings.TimeoutSeconds)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := libraryApp(t)
			a.addDocument(savedRequest{Name: "Saved", Method: "GET", URL: "https://api.example.com/projects"}, "")
			d := a.requestDocument
			d.baseline = d.value()

			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			save, ok := tt.Find(locales.Save())
			if !ok {
				t.Fatalf("no Save button: %v", tt.Texts())
			}
			at := ui.Point{X: save.X + save.W/2, Y: save.Y + save.H/2}
			tt.Press(at, 0)
			// The last keystroke reaches the document while the click is
			// in the same input batch, before the release asks for the
			// save.
			tc.set(d)
			tt.Release(at)
			tt.Frame()
			loaded, err := loadLibraryRequests(a.library.root)
			if err != nil {
				t.Fatal(err)
			}
			if len(loaded) != 1 {
				t.Fatalf("saved %d requests, want 1", len(loaded))
			}
			tc.want(t, loaded[0])
		})
	}
}

// Save is scheduled for the document that asked for it. The save command
// followed by a switch to another request in the same input batch must save A
// with the text typed there, and must not write B's unsaved edit.
func TestRequestSaveKeepsTheDocumentItWasRequestedFor(t *testing.T) {
	app := libraryApp(t)
	app.requests = []savedRequest{
		{ID: "a", Name: "A", Method: "GET", URL: "https://a.example/"},
		{ID: "b", Name: "B", Method: "GET", URL: "https://b.example/"},
	}
	if err := app.persistRequests(app.requests); err != nil {
		t.Fatal(err)
	}
	app.openSaved("saved:a")
	first := app.requestDocument
	first.composeTab = composeTabChecks
	app.openSaved("saved:b")
	second := app.requestDocument
	second.checks.Status = "500" // an unsaved edit that must stay in B
	app.openSaved("saved:a")

	tt := newTester(t, app.view, 1280, 800)
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, locales.ExpectedStatus())
	if !ok {
		t.Fatalf("no status field: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Type("200")
	// The save Ctrl+S queues and the switch belong to one input batch: no
	// change of the model runs between them, and the deferred save must
	// still target A after B becomes the open tab.
	save := pick(actionsInWindow(t, app, tt), "request.save")
	if save.id == "" || !save.enabled {
		t.Fatalf("Save is unavailable: %+v", save)
	}
	save.run()
	app.openRequestTab(second, tabOpen{})
	step(tt)

	loaded, err := loadLibraryRequests(app.library.root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]savedRequest{}
	for _, r := range loaded {
		byID[r.ID] = r
	}
	if got := byID["a"].Checks.Status; got != "200" {
		t.Errorf("A was saved with checks status %q, want the typed 200", got)
	}
	if got := byID["b"].Checks.Status; got != "" {
		t.Errorf("B was written with %q; the save belonged to A", got)
	}
}
