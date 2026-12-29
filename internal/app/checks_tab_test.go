package app

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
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
			tt := newTester(t, a.view, float32(width), 800)
			tt.Frame()
			checks, ok := tt.Find("Response pane: Checks")
			if !ok {
				t.Fatalf("Checks is not a response tab: %v", tt.Texts())
			}
			if !tt.HasText("1/2") {
				t.Fatalf("Checks count missing: %v", tt.Texts())
			}
			if width == 1280 {
				if _, ok := tt.Find("Response pane: Insights"); !ok {
					t.Fatalf("Checks displaced Insights: %v", tt.Texts())
				}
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

// TestChecksEditorStacksInANarrowPane keeps the Checks form readable when
// the request is beside the response and the right sidebar takes its width:
// each title and hint sit above a full-width control, while a wide pane keeps
// the setting row's title and control side by side.
func TestChecksEditorStacksInANarrowPane(t *testing.T) {
	render := func(width int, rightSidebar bool) *ui.Tester {
		t.Helper()
		a := workspaceApp()
		a.rightSidebar.open = rightSidebar
		if rightSidebar {
			a.rightSidebar.width = 280
		}
		openCleanTab(a, "Checks layout", "https://api.example.com/projects").composeTab = composeTabChecks
		tt := newTester(t, a.view, float32(width), 800)
		setLocale(t, tt, "en-US")
		tt.Frame()
		tt.Frame()
		return tt
	}
	narrow, wide := render(1280, true), render(1600, false)
	rows := []struct{ title, hint, control string }{
		{locales.ExpectedStatus(), locales.EmptyNoStatusAssertion(), locales.ExpectedStatus()},
		{locales.ResponseHeaders(), locales.ResponseHeadersExactValueAny(), locales.ExpectedResponseHeaders()},
		{locales.JsonScalarFields(), locales.JsonScalarFieldsRfc6901(), locales.JsonResponseChecks()},
	}
	for _, row := range rows {
		nTitle, ok := narrow.Find(row.title)
		if !ok {
			t.Fatalf("narrow pane has no %q title: %v", row.title, narrow.Texts())
		}
		nHint, ok := narrow.Find(row.hint)
		if !ok {
			t.Fatalf("narrow pane has no %q hint: %v", row.hint, narrow.Texts())
		}
		nControl, ok := narrow.AccessByRole(ui.RoleTextField, row.control)
		if !ok {
			t.Fatalf("narrow pane has no %q control: %v", row.control, narrow.Texts())
		}
		wTitle, ok := wide.Find(row.title)
		if !ok {
			t.Fatalf("wide pane has no %q title: %v", row.title, wide.Texts())
		}
		wControl, ok := wide.AccessByRole(ui.RoleTextField, row.control)
		if !ok {
			t.Fatalf("wide pane has no %q control: %v", row.control, wide.Texts())
		}
		if nTitle.Y+nTitle.H > nControl.Bounds.Y || nHint.Y+nHint.H > nControl.Bounds.Y {
			t.Errorf("%q in the narrow pane is not above its control: title %v, hint %v, control %v", row.title, nTitle, nHint, nControl.Bounds)
		}
		if nTitle.H > wTitle.H+0.5 || nTitle.W < uikit.WidthField {
			t.Errorf("%q wrapped or too narrow in the narrow pane: narrow %v, wide %v", row.title, nTitle, wTitle)
		}
		if nControl.Bounds.W <= wControl.Bounds.W {
			t.Errorf("%q control in the narrow pane is not full width: narrow %v, wide %v", row.title, nControl.Bounds, wControl.Bounds)
		}
		if wTitle.Y >= wControl.Bounds.Y+wControl.Bounds.H || wControl.Bounds.Y >= wTitle.Y+wTitle.H {
			t.Errorf("%q in the wide pane is not beside its control: title %v, control %v", row.title, wTitle, wControl.Bounds)
		}
	}
}

func TestResponseWithoutChecksHasNoChecksTab(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: `{}`}
	d.sendOutcome = "Response received"
	d.responseArrived()
	tt := newTester(t, a.view, 1280, 800)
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
	tt := newTester(t, a.view, 1280, 800)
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
	d.publishSend()
	step(tt)
	if err := tt.Click("Failed 0"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("No failed checks") {
		t.Fatalf("an empty failed filter has no hint: %v", tt.Texts())
	}
}

func TestChecksSearchAndPreviewKeepTheRecordedResults(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1440, 900)
	openEditorResponse(t, tt, a)
	d := a.requestDocument
	d.composeTests = []request.TestResult{{Name: "Created", Pass: true}, {Name: "Title", Error: "missing field"}, {Name: "Optional", Pass: true, Skipped: true}}
	d.sendOutcome = "Checks failed"
	d.checks.Status = "200"
	d.publishSend()
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	if !tt.HasText("1/3") {
		t.Fatal("skipped test counted as a pass")
	}
	click(locales.RunnerFailureChecks())
	if !tt.HasText("✗ Title") || tt.HasText("✓ Created") {
		t.Fatal("failure link did not isolate the failed check")
	}
	click(locales.AllChecks(3))
	click(locales.SearchCheckResults())
	tt.Type("MISSING")
	step(tt)
	if !tt.HasText("✗ Title") || tt.HasText("✓ Created") {
		t.Fatal("search did not match the error alone")
	}
	click(locales.PassedChecks(1))
	if !tt.HasText(locales.NoMatches()) {
		t.Fatal("status filter ignored search")
	}
	click(locales.EditChecks())
	click(locales.PreviewLastResponse())
	if !tt.HasText("✗ Status equals 200 (received 201)") || !tt.HasText("1/3") || d.composeWaiting || len(d.composeTests) != 3 {
		t.Fatal("preview did not stay separate from the last run")
	}
	d.checks.Status = "201"
	step(tt)
	if tt.HasText(locales.PreviewChecksOnly()) {
		t.Fatal("stale preview survived an edit")
	}
	click(locales.PreviewLastResponse())
	if !tt.HasText("✓ Status equals 201 (received 201)") {
		t.Fatal("preview ignored revised status")
	}
	click(locales.PostResponseScript())
	click(locales.InsertSnippet())
	if err := chooseMenu(tt, locales.SnippetCheckStatus()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if d.composePost != "pm.test(\"Status code\", () => {\n  pm.response.to.have.status(200);\n});\n" || d.composePre != a.requests[0].Pre {
		t.Fatalf("snippet insertion: phase %d, post length %d, buffer length %d, pre unchanged %t", d.scriptTab, len(d.composePost), len(d.postEditor.Buffer.String()), d.composePre == a.requests[0].Pre)
	}
	click(locales.PreRequest())
	click(locales.InsertSnippet())
	if tt.HasText(locales.SnippetCheckStatus()) || !tt.HasText(locales.SnippetAddRequestHeader()) {
		t.Fatal("pre-request menu offered the wrong phase")
	}
}

// A failed check says what it wanted and what came back, beneath its name.
// The line is for failures only; a passing or skipped result stays one line.
// An empty actual value reads as missing, and a JSON check keeps its Show
// diff link.
func TestFailedChecksShowExpectedAndActual(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/users/1"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 404, ResponseHeader: http.Header{"X-Mode": {"sent"}},
		ResponseBody: `{"name":"Ada"}`, ResponseBodySize: len(`{"name":"Ada"}`)}
	d.sendOutcome = "Response received"
	d.composeTests = (request.Checks{Status: "200", Headers: "X-Mode: expected", JSON: `/name = "Grace"`}).Evaluate(capture.Flow{
		Status: 404, ResponseHeader: http.Header{"X-Mode": {"sent"}}, ResponseBody: `{"name":"Ada"}`, ResponseBodySize: len(`{"name":"Ada"}`),
	})
	d.composeTests = append(d.composeTests, (request.Checks{Headers: "X-Gone: wanted", JSON: `/missing = 1`}).Evaluate(capture.Flow{
		ResponseBody: `{}`, ResponseBodySize: len(`{}`),
	})...)
	d.composeTests = append(d.composeTests,
		request.TestResult{Name: "Passing check", Pass: true, Expected: "204", Actual: "204"},
		request.TestResult{Name: "Skipped check", Pass: true, Skipped: true, Expected: "never", Actual: "never"},
		request.TestResult{Name: "Multiline check", Expected: "first\nsecond", Actual: "ok"},
		request.TestResult{Name: "Empty value", Expected: "x"},
		request.TestResult{Name: "Empty Chai value", Expected: "chai", Error: "expected 'chai' to equal ''", HasDiff: true},
	)
	d.responseArrived()
	d.responseTab = resViewTests
	tt := newTester(t, a.view, 1280, 900)
	tt.Frame()
	for _, want := range []string{
		"Expected 200 · Received 404",
		"Expected expected · Received sent",
		`Expected "Grace" · Received "Ada"`,
		"Expected wanted · Received missing",
		`Expected x · Received ""`,
		`Expected chai · Received ""`,
		"Expected first⏎second · Received ok",
		"field not found",
		"✓ Passing check",
		"– Skipped check · skipped",
	} {
		if !tt.HasText(want) {
			t.Errorf("the Checks view lacks %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Expected 204") || tt.HasText("Expected never") {
		t.Fatalf("a passing or skipped check gained an expected/actual line: %v", tt.Texts())
	}
	if _, ok := tt.Find(locales.ShowDiff()); !ok {
		t.Fatalf("the failed JSON check has no Show diff link: %v", tt.Texts())
	}
	if err := tt.Click(locales.ShowDiff()); err != nil {
		t.Fatal(err)
	}
	if !a.testDiffOpen || a.testDiff == nil {
		t.Fatal("Show diff did not open the check's comparison")
	}
}

// The labels around the two values are localized too, including the word for
// an empty actual value.
func TestFailedChecksShowExpectedAndActualInChinese(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/users/1"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 500}
	d.sendOutcome = "Response received"
	d.composeTests = (request.Checks{Status: "200", Headers: "X-Mode: wanted"}).Evaluate(capture.Flow{Status: 500})
	d.responseArrived()
	d.responseTab = resViewTests
	tt := newTester(t, a.view, 1280, 900)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	for _, want := range []string{"期望 200 · 实际 500", "期望 wanted · 实际 缺失"} {
		if !tt.HasText(want) {
			t.Errorf("the Chinese Checks view lacks %q: %v", want, tt.Texts())
		}
	}
}
