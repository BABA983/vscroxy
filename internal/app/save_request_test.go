package app

import (
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// A captured flow's Save as request asks where to put it, preselected with
// the root when this session has not saved a request yet.
func TestSaveAsRequestOpensTheCollectionPicker(t *testing.T) {
	a := libraryApp(t)
	a.flows = []flow{{id: 1, method: "GET", scheme: "https", host: "api.example.com", path: "/projects", url: "https://api.example.com/projects", status: 200}}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.SaveAsRequest()); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if !a.bulkSaveUI.open {
		t.Fatal("Save as request did not open the collection picker")
	}
	if len(a.requests) != 0 {
		t.Fatalf("Save as request saved before a collection was chosen: %+v", a.requests)
	}
	if a.bulkSaveUI.name != "" {
		t.Fatalf("the picker starts at %q, want the root", a.bulkSaveUI.name)
	}
	if err := tt.Click(locales.SaveRequests()); err != nil {
		t.Fatalf("save at the root: %v", err)
	}
	if len(a.requests) != 1 || a.requests[0].Collection != "" {
		t.Fatalf("saved requests = %+v, want the request outside a collection", a.requests)
	}
}

// The picker's collection path is a path, not one escaped name, and the
// request lands in that folder.
func TestSaveAsRequestSavesIntoTheChosenCollection(t *testing.T) {
	a := libraryApp(t)
	f := flow{id: 1, method: "GET", scheme: "https", host: "api.example.com", path: "/projects", url: "https://api.example.com/projects", status: 200}
	a.flows = []flow{f}
	a.recount()
	a.applyFilter()
	a.openCollectionSave([]flow{f})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.CollectionName()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Sample API/Basics")
	if err := tt.Click(locales.SaveRequests()); err != nil {
		t.Fatal(err)
	}
	if len(a.requests) != 1 || a.requests[0].Collection != "Sample API/Basics" {
		t.Fatalf("saved requests = %+v, want the request in Sample API/Basics", a.requests)
	}
}

// The next Save as request starts in the collection the last save used.
func TestSaveAsRequestPreselectsTheLastCollection(t *testing.T) {
	a := libraryApp(t)
	first := flow{id: 1, method: "GET", scheme: "https", host: "one.example", path: "/a", url: "https://one.example/a", status: 200}
	if _, skipped := collectionRequest(first); skipped != "" {
		t.Fatal(skipped)
	}
	a.saveFlowsToCollection([]flow{first}, "Sample API/Basics", false)
	if len(a.requests) != 1 || a.requests[0].Collection != "Sample API/Basics" {
		t.Fatalf("first save = %+v", a.requests)
	}
	second := flow{id: 2, method: "GET", scheme: "https", host: "two.example", path: "/b", url: "https://two.example/b", status: 200}
	a.openCollectionSave([]flow{second})
	if a.bulkSaveUI.name != "Sample API/Basics" {
		t.Fatalf("the picker starts at %q, want the last collection", a.bulkSaveUI.name)
	}
}
