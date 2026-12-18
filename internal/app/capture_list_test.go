package app

import (
	"fmt"
	"testing"
)

func TestCaptureTableLastRowClick(t *testing.T) {
	a := workspaceApp()
	a.flows = make([]flow, 5000)
	for i := range a.flows {
		path := fmt.Sprintf("/capture/%04d", i+1)
		a.flows[i] = flow{id: i + 1, method: "GET", scheme: "https", host: "api.example.com", path: path, url: "https://api.example.com" + path, status: 200}
	}
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	// A row can be laid out behind the footer and still be found by label.
	if err := clickLabel(tt, "api.example.com/capture/5000"); err != nil {
		t.Fatal(err)
	}
	if a.pickedID != 5000 {
		t.Fatalf("clicking the last row selected #%d, want #5000", a.pickedID)
	}
}
