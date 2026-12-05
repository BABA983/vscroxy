package app

import (
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// A click on Save arrives before the text just typed has been published to
// the field's bound value. Save waits for the build after the click, so the
// last keystroke in every tab is part of what it writes.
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

			var late func()
			view := func(c *ui.Context) {
				a.view(c)
				if late != nil {
					late()
					late = nil
				}
			}
			tt := ui.NewTester(view, 1280, 800)
			tt.Frame()
			save, ok := tt.Find(locales.Save())
			if !ok {
				t.Fatalf("no Save button: %v", tt.Texts())
			}
			x, y := save.X+save.W/2, save.Y+save.H/2
			tt.Press(x, y)
			// The last keystroke reaches the bound field in the build after
			// the click, as the native text input publishes it.
			late = func() { tc.set(d) }
			tt.Release(x, y)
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

// Save is scheduled for the document that asked for it. Ctrl+S followed by a
// switch to another request in the same input batch must save A with the text
// typed there, and must not write B's unsaved edit.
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

	var switchToB func()
	view := func(c *ui.Context) {
		app.view(c)
		// Switch in the same input batch, right after Ctrl+S scheduled the
		// save and before the deferred build runs it.
		if switchToB != nil && app.requestSavePending > 0 {
			f := switchToB
			switchToB = nil
			f()
		}
	}
	tt := ui.NewTester(view, 1280, 800)
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, locales.ExpectedStatus())
	if !ok {
		t.Fatalf("no status field: %v", tt.Texts())
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type("200")
	// Ctrl+S and the switch belong to one input batch: the deferred save
	// must still target A after B becomes the open tab.
	switchToB = func() { app.openRequestTab(second, tabOpen{}) }
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()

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
