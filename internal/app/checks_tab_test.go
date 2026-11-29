package app

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/egoist/mygo/ui"
)

// A send that ran checks keeps them on the response's own tab row, with the
// passing count, and the fixed status slot still has its room at 960 and 1280.
func TestChecksTabShowsItsCountBesideTheStatusSlot(t *testing.T) {
	for _, width := range []int{960, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := snapshotApp()
			a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
			d := a.requestDocument
			d.response = &capture.Flow{Status: 201, Millis: 47, Bytes: 43,
				ResponseHeader: http.Header{
					"Content-Type": {"application/json"},
					"X-Tag":        {"first", "second"},
					"Set-Cookie":   {"a=1; Path=/", "b=2; Path=/"},
				},
				ResponseBody: `{"id":73}`}
			d.sendOutcome = "Response received"
			d.composeTests = []request.TestResult{{Name: "Created", Pass: true}, {Name: "Project active", Pass: false}}
			d.responseArrived()
			tt := ui.NewTester(a.view, width, 800)
			tt.Frame()
			checks, ok := tt.Find("Response pane: Checks")
			if !ok {
				t.Fatalf("Checks is not a response tab: %v", tt.Texts())
			}
			if !tt.HasText("1/2") {
				t.Fatalf("Checks count missing: %v", tt.Texts())
			}
			status, ok := tt.Find("201 Created")
			if !ok {
				t.Fatalf("status missing: %v", tt.Texts())
			}
			if checks.X+checks.W > status.X && checks.Y < status.Y+status.H && status.Y < checks.Y+checks.H {
				t.Fatalf("Checks tab overlaps the fixed status slot: tab %v, status %v", checks, status)
			}
			if err := tt.Click("Response pane: Checks"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("✗ Project active") || !tt.HasText("✓ Created") {
				t.Fatalf("Checks view did not show its results: %v", tt.Texts())
			}
		})
	}
}

func TestResponseWithoutChecksHasNoChecksTab(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: `{}`}
	d.sendOutcome = "Response received"
	d.responseArrived()
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if _, ok := tt.Find("Response pane: Checks"); ok {
		t.Fatalf("a response without checks has a Checks tab: %v", tt.Texts())
	}
}

// The Checks tab's counts are a filter: the tab shows only the chosen kind,
// and a kind with no results says so instead of showing an empty page.
func TestChecksTabFiltersTheResultsByKind(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: `{}`}
	d.sendOutcome = "Response received"
	d.composeTests = []request.TestResult{
		{Name: "Created", Pass: true},
		{Name: "Next page is empty", Pass: false},
		{Name: "Slow path", Pass: true, Skipped: true},
	}
	d.responseArrived()
	d.responseTab = resViewTests
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("All 3") || !tt.HasText("Passed 1") || !tt.HasText("Failed 1") || !tt.HasText("Skipped 1") {
		t.Fatalf("the counts row is incomplete: %v", tt.Texts())
	}
	if err := tt.Click("Failed 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("✗ Next page is empty") {
		t.Fatalf("the failed check is missing: %v", tt.Texts())
	}
	if tt.HasText("✓ Created") || tt.HasText("– Slow path · skipped") {
		t.Fatalf("a passing or skipped check survived the failed filter: %v", tt.Texts())
	}
	if err := tt.Click("Passed 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("✓ Created") || tt.HasText("✗ Next page is empty") {
		t.Fatalf("the passed filter shows the wrong rows: %v", tt.Texts())
	}
	if err := tt.Click("Skipped 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("– Slow path · skipped") || tt.HasText("✓ Created") {
		t.Fatalf("the skipped filter shows the wrong rows: %v", tt.Texts())
	}
	// A filter with no results says so rather than showing a blank page.
	d.composeTests = []request.TestResult{{Name: "Created", Pass: true}}
	tt.Frame()
	if err := tt.Click("Failed 0"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("No failed checks") {
		t.Fatalf("an empty failed filter has no hint: %v", tt.Texts())
	}
}
