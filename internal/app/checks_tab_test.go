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
