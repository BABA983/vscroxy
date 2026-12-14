package app

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestTabPickerDistinguishesSameNameByCollectionAndMethod(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Name: "Orders", Collection: "Warehouse", Method: "PATCH", URL: "https://example.test/orders"}, "")
	want := a.requestDocument
	a.addDocument(savedRequest{Name: "Orders", Collection: "Shop", Method: "GET", URL: "https://example.test/orders"}, "")
	other := a.requestDocument
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	for _, query := range []string{"Warehouse", "PATCH"} {
		a.activateDocument(other)
		step(tt)
		open := fmt.Sprintf("%s (%d)", locales.SearchOpenTabs(), len(a.tabsGroup().tabs()))
		if err := tt.Click(open); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Type(query)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if a.requestDocument != want {
			t.Fatalf("%q did not select the Warehouse tab", query)
		}
	}
}

// The tab picker keeps one highlight: the row the keyboard is on. The pointer
// brings its close button, never a second wash, which made two rows look
// chosen at once.
func TestTabPickerHighlightsOnlyTheKeyboardSelection(t *testing.T) {
	a := workspaceApp()
	for i := range 30 {
		a.addDocument(savedRequest{Name: fmt.Sprintf("Tab %d", i), Method: "POST",
			URL: fmt.Sprintf("https://api.example.com/item/%d", i)}, "")
	}
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	open := fmt.Sprintf("%s (%d)", locales.SearchOpenTabs(), len(a.tabsGroup().tabs()))
	if err := tt.Click(open); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// The strip repeats the tab's name, clipped; the row's label is the
	// first one with room.
	visible := func(name string) ui.Rect {
		for _, info := range tt.AccessAll() {
			if info.Name == name && info.Bounds.W > 0 && info.Bounds.Y > 100 {
				return info.Bounds
			}
		}
		t.Fatalf("%q is not drawn in the list: %v", name, tt.Texts())
		return ui.Rect{}
	}
	first, second := visible("Tab 29"), visible("Tab 28")
	rowColor := func(label ui.Rect) color.RGBA {
		return tt.Image().RGBAAt(int(label.X)-4, int(label.Y+label.H/2))
	}
	selected := rowColor(first)
	rest := rowColor(second)
	if selected == rest {
		t.Fatalf("the keyboard's row is not highlighted: both read %v", selected)
	}

	tt.MoveTo(ui.Point{X: second.X + 20, Y: second.Y + second.H/2})
	tt.Frame()
	tt.Frame()
	if got := rowColor(second); got != rest {
		t.Fatalf("hover paints a second highlight: %v, the unhighlighted row is %v", got, rest)
	}
	if got := rowColor(first); got != selected {
		t.Fatalf("hovering another row moved the highlight: %v, want %v", got, selected)
	}
	if !tt.HasText("Close tab: Tab 28") {
		t.Fatalf("hovering does not show the row's close button: %v", tt.Texts())
	}
	// The overlay bar takes a 12-point track, 4 points in from the list's
	// edge, and the close button gives it that room.
	var list ui.Rect
	for _, info := range tt.AccessAll() {
		if r := info.Bounds; info.Role == ui.RoleScroll && r.Y <= first.Y && first.Y+first.H <= r.Y+r.H {
			list = r
		}
	}
	close, ok := tt.AccessByRole(ui.RoleButton, "Close tab: Tab 28")
	if !ok {
		t.Fatalf("the hovered row's close button is not drawn: %v", tt.Texts())
	}
	if right := close.Bounds.X + close.Bounds.W; right > list.X+list.W-16 {
		t.Fatalf("the close button ends at %.1f, under the scroll bar of a list ending at %.1f", right, list.X+list.W)
	}
}
