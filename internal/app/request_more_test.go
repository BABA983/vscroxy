package app

import (
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// More is a word in the pane's header row, and its whole row height takes
// the click: a pointer near the top or bottom edge of the header opens it,
// as the tabs beside it do.
func TestMoreClickAreaFillsTheHeader(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Name: "One", Method: "GET", URL: "https://api.example.com/one"}, "")
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	more, ok := tt.Find(locales.More())
	if !ok {
		t.Fatalf("no More tab: %v", tt.Texts())
	}
	// The text sits in the header's middle; a point near the header's top
	// is outside the old 22-point control but inside the 32-point row.
	tt.ClickAt(ui.Point{X: more.X + more.W/2, Y: more.Y + more.H/2 - 14})
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.Checks()); !ok {
		t.Fatalf("a click at the header's edge did not open More: %v", tt.Texts())
	}
}

// One click on More from a request opened in the Collections tree opens its
// menu, as the first thing the reader does in the editor.
func TestMoreOpensOnTheFirstClickAfterOpeningARequest(t *testing.T) {
	a := workspaceApp()
	a.sidebarMode = sidebarCollections
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("Collections"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("List projects"); err != nil {
		t.Fatal(err)
	}
	// The editor lays its panes out in the frame after the one that opened
	// it; the reader's next click comes after that frame.
	tt.Frame()
	if err := tt.Click(locales.More()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.Checks()); !ok {
		t.Fatalf("the first More click did not open the menu: %v", tt.Texts())
	}
}
