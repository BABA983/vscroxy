package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The capture table's cells show the row's card, not a tip that repeats the
// cell: the method, status, host and path are all ways into the full URL,
// status and client that a narrow column cannot hold.
func TestCaptureCellsShowTheRowCard(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	cell, ok := tt.Find("GET")
	if !ok {
		t.Fatalf("no GET cell: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: cell.X + cell.W/2, Y: cell.Y + cell.H/2})
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("URL") || !tt.HasText("200 OK") {
		t.Fatalf("the method cell did not explain the HTTP status: %v", tt.Texts())
	}
	// A URL in a tip carries zero-width breaks after its slashes, so it can
	// wrap; take them out before checking that the card has the whole URL.
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool {
		return strings.Contains(strings.ReplaceAll(s, "\u200b", ""), "https://api.example.com/projects")
	}) {
		t.Fatalf("the card does not carry the full URL: %v", tt.Texts())
	}
}
