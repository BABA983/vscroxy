package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// Deleting a folder takes its requests, subfolders and their settings, and
// nothing that only shares a name prefix; a clean tab closes with its
// request, an edited one stays open as a new draft.
func TestDeletingAFolderRemovesItsTreeOnly(t *testing.T) {
	a := libraryApp(t)
	a.page = pageRequest
	requests := []savedRequest{
		{ID: "a", Name: "List", Collection: "Shop/Orders", Method: "GET"},
		{ID: "b", Name: "Refund", Collection: "Shop/Orders/Refunds", Method: "POST"},
		{ID: "c", Name: "Archive", Collection: "Shop/Orders archive", Method: "GET"},
		{ID: "d", Name: "Home", Collection: "Shop", Method: "GET"},
	}
	folders := []request.Folder{{Path: "Shop", Pre: "1"}, {Path: "Shop/Orders", Pre: "2"}, {Path: "Shop/Orders/Refunds", Pre: "3"}, {Path: "Shop/Orders archive", Pre: "4"}}
	if err := a.writeLibrary(requests, folders); err != nil {
		t.Fatal(err)
	}
	a.addDocument(requests[0], requests[0].key())
	a.addDocument(requests[1], requests[1].key())
	edited := a.requestDocument
	edited.composeURL = "https://shop.example/refunds"
	tt := newTester(t, a.view, 1280, 760)

	// The tree row, not the breadcrumb of the open request that names the
	// same collection.
	if err := tt.RightClick("Collection: Shop/Orders"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, "Delete “Shop/Orders”…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Delete folder “Shop/Orders”?") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if err := tt.Click("Delete folder"); err != nil {
		t.Fatal(err)
	}

	got, err := loadLibraryRequests(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.Collection+"/"+r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"Shop/Home", "Shop/Orders archive/Archive"}) {
		t.Fatalf("left after delete: %q", names)
	}
	var paths []string
	for _, f := range a.folders {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"Shop", "Shop/Orders archive"}) {
		t.Fatalf("folder settings left: %q", paths)
	}
	if len(a.documents) != 1 || a.documents[0] != edited || edited.savedKey != "" || edited.assetID != "" {
		t.Fatalf("tabs after delete: %d, edited = %q/%q", len(a.documents), edited.savedKey, edited.assetID)
	}
}

// Undo puts a deleted request back where it was, not at the end of its folder.
// Deleting asks nothing, so several in a row must all come back, also with
// local variables in the environments file.
func TestUndoPutsBackConsecutiveDeletes(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.folderCurrent = map[string]map[string]string{"Shop": {}}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		a.folderCurrent["Shop"][name] = "value"
	}
	if err := a.saveLocalEnvs(); err != nil {
		t.Fatal(err)
	}
	requests := []savedRequest{{ID: "a", Name: "a", Collection: "Shop"}, {ID: "b", Name: "b", Collection: "Shop"}, {ID: "c", Name: "c", Collection: "Shop"}}
	if err := a.writeLibrary(requests, nil); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	for _, r := range requests[:2] {
		if !a.deleteRequest(r.key(), r.Name) {
			t.Fatal("the delete failed")
		}
		step(tt)
	}
	if len(a.requests) != 1 {
		t.Fatalf("two deletes left %d requests", len(a.requests))
	}
	tt.Advance(time.Second)
	if first, second := locales.DeletedQuoted(locales.RequestQuoted("a")), locales.DeletedQuoted(locales.RequestQuoted("b")); tt.HasText(first) || !tt.HasText(second) {
		t.Errorf("only the latest delete should offer Undo; first shown: %v, second shown: %v", tt.HasText(first), tt.HasText(second))
	}
	a.undo()
	a.undo()
	if len(a.requests) != 3 {
		t.Fatalf("two undos left %d requests: %s", len(a.requests), a.notices[len(a.notices)-1].line())
	}
}

func TestUndoPutsADeletedRequestBackInPlace(t *testing.T) {
	a := libraryApp(t)
	b := savedRequest{ID: "b", Name: "b", Examples: []request.Example{{ID: "ok", Name: "OK", Status: 200, Body: "saved"}}}
	if err := a.writeLibrary([]savedRequest{{ID: "a", Name: "a"}, b, {ID: "c", Name: "c"}}, nil); err != nil {
		t.Fatal(err)
	}
	a.addDocument(b, b.key())
	a.requestDocument.composeURL = "https://edited.test"
	a.deleteRequest(b.key(), b.Name)
	if len(a.requests) != 2 || a.requestDocument.savedKey != "" || a.requestDocument.composeURL != "https://edited.test" {
		t.Fatal("delete should remove the saved request immediately and keep its edits open")
	}
	n := a.notices[len(a.notices)-1]
	if n.action != "Undo" || n.text != "Request deleted. Your edits stay open under Unsaved." {
		t.Fatalf("unexpected notice: %q (%s)", n.text, n.action)
	}
	n.run()
	var got string
	for _, r := range a.requests {
		got += r.Name
	}
	if got != "abc" {
		t.Fatalf("after Undo the requests are in the order %q", got)
	}
	if examples := a.requests[1].Examples; len(examples) != 1 || examples[0].Body != "saved" {
		t.Fatal("Undo did not restore the saved example")
	}
}
